package storj

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/thinkonmay/thinkshare-daemon/persistent"
	"storj.io/uplink"
	"storj.io/uplink/edge"

	"github.com/aws/aws-sdk-go-v2/aws"
	aconf "github.com/aws/aws-sdk-go-v2/config"
	awscred "github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

var config = edge.Config{
	AuthServiceAddress: "auth.storjshare.io:7777",
}

type S3Grantor struct {
	expiration time.Duration
	accessKey  string
	ctx        context.Context

	access   *uplink.Access
	project  *uplink.Project
	edgeconf *edge.Config
}

// StatBuckets implements app.StorageAnalytics.
func (grantor *S3Grantor) StatBuckets(bucketName string) (*persistent.S3Bucket, error) {
	if size, err := grantor.bucketSize(bucketName); err != nil {
		return nil, err
	} else {
		sizeuint64 := uint64(size)
		return &persistent.S3Bucket{
			Bucket: bucketName,
			Used:   &sizeuint64,
		}, err
	}
}

// MoveObject implements app.StorageAccessPoint.
func (grantor *S3Grantor) MoveObject(bucketName string, oldKey string, newKey string) error {
	keyDiff := []struct {
		old, new string
	}{}

	objs := grantor.project.ListObjects(grantor.ctx, bucketName, &uplink.ListObjectsOptions{
		Prefix:    oldKey,
		Recursive: true,
	})
	if err := objs.Err(); err != nil {
		return err
	}

	for objs.Next() {
		if obj := objs.Item(); obj != nil {
			if strings.HasPrefix(obj.Key, oldKey) {
				keyDiff = append(keyDiff, struct {
					old string
					new string
				}{
					new: strings.Replace(obj.Key, oldKey, newKey, 1),
					old: obj.Key,
				})
			}
		}
	}

	if len(keyDiff) == 0 {
		return fmt.Errorf("key %s not exists", oldKey)
	}

	for _, diff := range keyDiff {
		if err := grantor.project.MoveObject(context.Background(),
			bucketName, diff.old,
			bucketName, diff.new,
			&uplink.MoveObjectOptions{}); err != nil {
			return err
		}
	}

	return nil
}

// ListBuckets implements app.StorageAnalytics.
func (grantor *S3Grantor) ListBuckets() ([]*persistent.S3Bucket, error) {
	buckets := grantor.project.ListBuckets(context.Background(), &uplink.ListBucketsOptions{})
	if errr := buckets.Err(); errr != nil {
		return nil, errr
	}

	res := []*persistent.S3Bucket{}
	for buckets.Next() {
		name := buckets.Item().Name
		bucket := &persistent.S3Bucket{Bucket: name}
		res = append(res, bucket)
	}

	return res, nil
}

// UploadObject implements app.StorageGrantor.
func (grantor *S3Grantor) UploadObject(bucketName string, objectName string, content io.Reader) error {
	obj, err := grantor.project.UploadObject(context.TODO(), bucketName, objectName, nil)
	if err != nil {
		return err
	}

	if _, err := io.Copy(obj, content); err != nil {
		return err
	} else if err = obj.Commit(); err != nil {
		return err
	} else {
		return nil
	}
}

// DownloadObject implements app.StorageGrantor.
func (grantor *S3Grantor) DownloadObject(bucketName string, objectName string) (io.ReadCloser, error) {
	if inf, err := grantor.project.StatObject(context.TODO(), bucketName, objectName); err != nil {
		return nil, err
	} else if inf.System.ContentLength > 1*1024*1024 { // 10MB
		return nil, fmt.Errorf("file is too big, please mount to local folder")
	} else {
		return grantor.project.DownloadObject(context.TODO(), bucketName, objectName, nil)
	}
}

// DownloadableURL implements app.StorageAccessPoint.
func (grantor *S3Grantor) DownloadableURL(bucketName string, objectName string, duration time.Duration) (string, error) {
	permission := uplink.Permission{
		NotAfter:      time.Now().Add(duration),
		AllowDownload: true, // Required for link sharing
		AllowList:     true, // Often required for browsing folders
		AllowUpload:   false,
		AllowDelete:   false,
	}

	sharePrefix := uplink.SharePrefix{
		Bucket: bucketName,
		Prefix: objectName, // Restrict strictly to this object/prefix
	}

	restrictedAccess, err := grantor.access.Share(permission, sharePrefix)
	if err != nil {
		return "", fmt.Errorf("could not restrict access: %v", err)
	}

	edgeConfig := edge.Config{
		AuthServiceAddress: "auth.storjshare.io:7777", // Standard public auth service
	}

	credentials, err := edgeConfig.RegisterAccess(grantor.ctx, restrictedAccess, &edge.RegisterAccessOptions{
		Public: true,
	})
	if err != nil {
		return "", fmt.Errorf("could not register access: %v", err)
	}

	linkSharingURL, err := edge.JoinShareURL("https://link.storjshare.io",
		credentials.AccessKeyID,
		bucketName,
		objectName,
		&edge.ShareURLOptions{
			Raw: true,
		})
	if err != nil {
		return "", fmt.Errorf("could not generate URL: %v", err)
	}

	return linkSharingURL, nil
}

// UploadableURL implements app.StorageAccessPoint.
func (grantor *S3Grantor) UploadableURL(bucketName string, objectName string, duration time.Duration) (string, error) {
	if objectName == "" || strings.HasSuffix(objectName, "/") {
		return "", fmt.Errorf("invalid object name")
	}

	if duration > 24*time.Hour {
		duration = 24 * time.Hour
	}

	permission := uplink.Permission{
		NotAfter:      time.Now().Add(duration),
		AllowDownload: false,
		AllowList:     false,
		AllowUpload:   true,
		AllowDelete:   false,
	}

	sharePrefix := uplink.SharePrefix{
		Bucket: bucketName,
		Prefix: objectName, // Restrict strictly to this object/prefix
	}

	restrictedAccess, err := grantor.access.Share(permission, sharePrefix)
	if err != nil {
		return "", fmt.Errorf("could not restrict access: %v", err)
	}

	credentials, err := grantor.edgeconf.RegisterAccess(grantor.ctx, restrictedAccess, &edge.RegisterAccessOptions{
		Public: false,
	})
	if err != nil {
		return "", fmt.Errorf("could not register access: %v", err)
	}

	cfg, err := aconf.LoadDefaultConfig(grantor.ctx,
		aconf.WithCredentialsProvider(awscred.NewStaticCredentialsProvider(credentials.AccessKeyID, credentials.SecretKey, "")),
		aconf.WithRegion("us-east-1"), // Gateway ignores region
	)
	if err != nil {
		return "", fmt.Errorf("could not load default config: %v", err)
	}

	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(credentials.Endpoint)
		o.UsePathStyle = true
	})

	presignClient := s3.NewPresignClient(client)
	req, err := presignClient.PresignPutObject(grantor.ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(objectName),
	}, s3.WithPresignExpires(duration))

	if err != nil {
		return "", fmt.Errorf("could not generate presigned URL: %v", err)
	}

	return req.URL, nil
}

// DownloadableBucket implements app.StorageAccessPoint.
func (grantor *S3Grantor) DownloadableBucket(bucketName string) (string, error) {
	permission := uplink.Permission{
		AllowDownload: true, // Required for link sharing
		AllowList:     true, // Often required for browsing folders
		AllowUpload:   false,
		AllowDelete:   false,
	}

	sharePrefix := uplink.SharePrefix{
		Bucket: bucketName,
	}

	restrictedAccess, err := grantor.access.Share(permission, sharePrefix)
	if err != nil {
		return "", fmt.Errorf("could not restrict access: %v", err)
	}

	edgeConfig := edge.Config{
		AuthServiceAddress: "auth.storjshare.io:7777", // Standard public auth service
	}

	credentials, err := edgeConfig.RegisterAccess(grantor.ctx, restrictedAccess, &edge.RegisterAccessOptions{
		Public: true,
	})
	if err != nil {
		return "", fmt.Errorf("could not register access: %v", err)
	}

	return fmt.Sprintf("https://link.storjshare.io/raw/%s/%s", credentials.AccessKeyID, bucketName), nil
}

// ListObjects implements app.StorageGrantor.
func (grantor *S3Grantor) ListObjects(bucketName string, path string) ([]*persistent.S3Object, error) {
	result := []*persistent.S3Object{}
	objs := grantor.project.ListObjects(grantor.ctx, bucketName, &uplink.ListObjectsOptions{
		Prefix:    path,
		Recursive: false,
		System:    true,
	})
	if err := objs.Err(); err != nil {
		return nil, err
	}

	for objs.Next() {
		if obj := objs.Item(); obj != nil {
			a := &persistent.S3Object{Key: obj.Key}
			if !obj.IsPrefix {
				t := obj.System.Created.Format(time.RFC3339)
				a.Created = &t
				a.Size = &obj.System.ContentLength
			}
			result = append(result, a)
		}
	}
	return result, nil
}

func (grantor *S3Grantor) bucketSize(bucketName string) (int64, error) {
	objs := grantor.project.ListObjects(grantor.ctx, bucketName, &uplink.ListObjectsOptions{
		Prefix:    "",
		Recursive: true,
		System:    true,
	})
	if err := objs.Err(); err != nil {
		return -1, err
	}

	var sum int64 = 0
	for objs.Next() {
		if obj := objs.Item(); obj != nil {
			if !obj.IsPrefix {
				sum += obj.System.ContentLength
			}
		}
	}
	return sum, nil
}

// ReclaimCredential implements storage.StorageGrantor.
func (grantor *S3Grantor) ReclaimCredential(ss *persistent.S3Bucket) error {
	if access, err := uplink.ParseAccess(ss.Token); err != nil {
		return err
	} else {
		return grantor.project.RevokeAccess(grantor.ctx, access)
	}
}

func NewGrantor(accessGrant string, expiration time.Duration) (*S3Grantor, error) {
	ctx := context.Background()
	if access, err := uplink.ParseAccess(accessGrant); err != nil {
		return nil, fmt.Errorf("could not parse access grant: %v", err)
	} else if project, err := uplink.OpenProject(ctx, access); err != nil {
		return nil, fmt.Errorf("could not open project: %v", err)
	} else {
		return &S3Grantor{
			project:    project,
			expiration: expiration,
			access:     access,
			accessKey:  accessGrant,
			edgeconf:   &config,
			ctx:        ctx,
		}, nil
	}
}

func (grantor *S3Grantor) Close() {
	grantor.project.Close()
}

func (grantor *S3Grantor) GrantCredential(bucketName string) (*persistent.S3Bucket, error) {
	if _, err := grantor.project.StatBucket(grantor.ctx, bucketName); err != nil {
		return nil, err
	} else if restrictedAccess, err := grantor.access.Share(
		uplink.Permission{
			AllowDownload: true,
			AllowUpload:   true,
			AllowList:     true,
			AllowDelete:   true,

			NotAfter: time.Now().Add(grantor.expiration),
		}, uplink.SharePrefix{
			Bucket: bucketName,
			Prefix: "",
		}); err != nil {
		return nil, fmt.Errorf("could not restrict access grant: %w", err)
	} else if credentials, err := grantor.edgeconf.RegisterAccess(grantor.ctx, restrictedAccess, &edge.RegisterAccessOptions{
		Public: true,
	}); err != nil {
		return nil, fmt.Errorf("could not register access: %w", err)
	} else if token, err := restrictedAccess.Serialize(); err != nil {
		return nil, err
	} else {
		return &persistent.S3Bucket{
			Token:     token,
			AccessId:  credentials.AccessKeyID,
			AccessKey: credentials.SecretKey,
			Endpoint:  credentials.Endpoint,
			Bucket:    bucketName,
		}, nil
	}
}

func (grantor *S3Grantor) CreateBucket(bucketName string) error {
	if _, err := grantor.project.StatBucket(grantor.ctx, bucketName); err == nil {
		return nil
	} else {
		_, err = grantor.project.EnsureBucket(grantor.ctx, bucketName)
		return err
	}
}

func (grantor *S3Grantor) DeleteBucket(bucketName string) error {
	_, err := grantor.project.DeleteBucketWithObjects(grantor.ctx, bucketName)
	return err
}
