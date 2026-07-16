package storj

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

const key = ""

func Test(t *testing.T) {
	grantor, err := NewGrantor(key, time.Hour)
	if err != nil {
		panic(err)
	}
	defer grantor.Close()

	name := uuid.NewString()
	err = grantor.CreateBucket(name)
	if err != nil {
		t.Fatal(err)
	}

	err = grantor.CreateBucket(name)
	if err != nil {
		t.Fatal(err)
	}

	_, err = grantor.GrantCredential(name)
	if err != nil {
		t.Fatal(err)
	}

	err = grantor.DeleteBucket(name)
	if err != nil {
		t.Fatal(err)
	}
}

func TestListBuckets(t *testing.T) {
	grantor, err := NewGrantor(key, time.Hour)
	if err != nil {
		panic(err)
	}
	defer grantor.Close()

	objs, err := grantor.ListBuckets()
	if err != nil {
		t.Fatal(err)
	}

	last := min(len(objs), 10)

	for _, in := range objs[:last] {
		bucket, err := grantor.StatBuckets(in.Bucket)
		if err != nil {
			t.Fatal(err)
		}

		fmt.Printf("%s : %dMB\n", bucket.Bucket, *bucket.Used/1024/1024)
	}
}

func TestListObj(t *testing.T) {
	grantor, err := NewGrantor(key, time.Hour)
	if err != nil {
		panic(err)
	}
	defer grantor.Close()

	objs, err := grantor.ListObjects("", "")
	if err != nil {
		t.Fatal(err)
	}

	for _, obj := range objs {
		fmt.Println(obj)
	}
}

func TestUpload(t *testing.T) {
	b, err := os.ReadFile("test.a")
	if err != nil {
		t.Fatal(err)
	}

	grantor, err := NewGrantor(key, time.Hour)
	if err != nil {
		panic(err)
	}
	defer grantor.Close()
	name := uuid.NewString()
	err = grantor.CreateBucket(name)
	if err != nil {
		t.Fatal(err)
	}

	err = grantor.CreateBucket(name)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		err = grantor.DeleteBucket(name)
		if err != nil {
			t.Fatal(err)
		}
	}()

	if err = grantor.UploadObject(name, "testObject", bytes.NewReader(b)); err != nil {
		t.Fatal(err)
	}

	contentRead, err := grantor.DownloadObject(name, "testObject")
	if err != nil {
		t.Fatal(err)
	}

	d, _ := io.ReadAll(contentRead)
	fmt.Printf("READ %s", string(d))
}

func TestS3Grantor_MoveObject(t *testing.T) {
	grantor, err := NewGrantor(key, time.Hour)
	if err != nil {
		panic(err)
	}
	defer grantor.Close()

	type args struct {
		bucketName string
		oldKey     string
		newKey     string
	}
	tests := []struct {
		name    string
		grantor *S3Grantor
		args    args
		wantErr bool
	}{{
		wantErr: false,
		grantor: grantor,
		args: args{
			bucketName: "",
			oldKey:     "gamebackup/",
			newKey:     "gamebackup2/",
		},
	}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.grantor.MoveObject(tt.args.bucketName, tt.args.oldKey, tt.args.newKey); (err != nil) != tt.wantErr {
				t.Errorf("S3Grantor.MoveObject() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err := tt.grantor.MoveObject(tt.args.bucketName, tt.args.newKey, tt.args.oldKey); (err != nil) != tt.wantErr {
				t.Errorf("S3Grantor.MoveObject() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestUploadableURL(t *testing.T) {
	grantor, err := NewGrantor(key, time.Hour)
	if err != nil {
		panic(err)
	}
	defer grantor.Close()

	name := uuid.NewString()
	err = grantor.CreateBucket(name)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		err = grantor.DeleteBucket(name)
		if err != nil {
			t.Fatal(err)
		}
	}()

	url, err := grantor.UploadableURL(name, "testUploadObject", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	if url == "" {
		t.Fatal("Expected URL, got empty string")
	}

	fmt.Printf("UPLOAD URL: %s\n", url)

	testData := []byte("hello world this is a test for md5sum verification via presigned URL upload")
	expectedHash := md5.Sum(testData)
	expectedMD5 := hex.EncodeToString(expectedHash[:])

	reqUpload, err := http.NewRequest("PUT", url, bytes.NewReader(testData))
	if err != nil {
		t.Fatalf("Failed to create upload request: %v", err)
	}
	reqUpload.ContentLength = int64(len(testData))

	client := &http.Client{}
	resp, err := client.Do(reqUpload)
	if err != nil {
		t.Fatalf("Failed to upload: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("Upload failed with status %d: %s", resp.StatusCode, string(body))
	}

	downloadReadCloser, err := grantor.DownloadObject(name, "testUploadObject")
	if err != nil {
		t.Fatalf("Failed to download object: %v", err)
	}
	defer downloadReadCloser.Close()

	downloadedData, err := io.ReadAll(downloadReadCloser)
	if err != nil {
		t.Fatalf("Failed to read downloaded data: %v", err)
	}

	actualHash := md5.Sum(downloadedData)
	actualMD5 := hex.EncodeToString(actualHash[:])

	if actualMD5 != expectedMD5 {
		t.Fatalf("MD5 mismatch: expected %s, got %s", expectedMD5, actualMD5)
	}

	fmt.Printf("Upload, download and MD5 verification (%s) successful!\n", actualMD5)
}
