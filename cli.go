package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/thinkonmay/thinkshare-daemon/persistent"
	"gopkg.in/yaml.v2"
)

var errAborted = errors.New("aborted")

type storageClient interface {
	ListObjects(bucketName, path string) ([]*persistent.S3Object, error)
	DownloadableURL(bucketName, objectName string, duration time.Duration) (string, error)
	DownloadableBucket(bucketName string) (string, error)
	Close()
}

type storageFactory func(credential string, expiration time.Duration) (storageClient, error)

type storeRepository interface {
	SearchStores(text string) ([]StoreInfo, error)
	EnsureStore(id string) error
	UpdateDepotKey(appID string, depotKey map[string]string) error
	UpdateDownloads(storeID string, downloads []DownloadEntry) error
}

type prompter interface {
	ReadLine(prompt string) (string, error)
	Select(prompt string, options []string) (int, error)
}

type dependencies struct {
	bucket             string
	credentialLifetime time.Duration
	downloadLifetime   time.Duration
	discoveryURLFormat string
	stores             storeRepository
	prompt             prompter
	newStorage         storageFactory
}

type cliApp struct {
	deps dependencies
}

type folderInfo struct {
	name string
	key  string
}

type StoreInfo struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

type DownloadEntry struct {
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
}

func (a *cliApp) importDepot(cmd *cobra.Command, file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}

	entries := map[string]map[string]string{}
	if err := json.Unmarshal(data, &entries); err != nil {
		return err
	}

	for appID, depotKey := range entries {
		cmd.Printf("found depotKey for app %s\n", appID)
		if err := a.deps.stores.UpdateDepotKey(appID, depotKey); err != nil {
			return err
		}
	}

	return nil
}

func (a *cliApp) listFolders(cmd *cobra.Command, args []string) error {
	return a.withStorage(cmd, func(storage storageClient) error {
		folders, err := a.topLevelFolders(storage)
		if err != nil {
			return err
		}

		names := make([]string, 0, len(folders))
		for _, folder := range folders {
			names = append(names, folder.name)
		}

		out, err := yaml.Marshal(names)
		if err != nil {
			return err
		}

		cmd.Printf("%s", out)
		return nil
	})
}

func (a *cliApp) listFiles(cmd *cobra.Command, args []string) error {
	return a.withStorage(cmd, func(storage storageClient) error {
		folder, err := a.requireFolder(storage, args[0])
		if err != nil {
			return err
		}

		files, err := a.folderFiles(storage, folder.name)
		if err != nil {
			return err
		}

		out, err := yaml.Marshal(files)
		if err != nil {
			return err
		}

		cmd.Printf("%s", out)
		return nil
	})
}

func (a *cliApp) indexSingle(cmd *cobra.Command, folderName string) error {
	return swallowAbort(a.withStorage(cmd, func(storage storageClient) error {
		folder, err := a.requireFolder(storage, folderName)
		if err != nil {
			return err
		}

		files, err := a.folderFiles(storage, folder.name)
		if err != nil {
			return err
		}

		selectedFile, err := a.selectFile(files)
		if err != nil {
			return err
		}

		store, err := a.resolveStore(cmd, folder.name, true)
		if err != nil {
			return err
		}

		url, err := storage.DownloadableURL(a.deps.bucket, selectedFile.Key, a.deps.downloadLifetime)
		if err != nil {
			return err
		}

		cmd.Printf("generated download URL for file %s : %s\n", selectedFile.Key, url)
		if err := a.confirmOrAbort(cmd, "Enter confirm to continue / abort to cancel: ", "confirm"); err != nil {
			return err
		}

		if err := a.deps.stores.UpdateDownloads(strconv.Itoa(int(store.ID)), []DownloadEntry{{URL: url}}); err != nil {
			return err
		}

		cmd.Printf("Indexed new downloadURL at %s\n", fmt.Sprintf(a.deps.discoveryURLFormat, store.ID, slugFromName(store.Name)))
		return nil
	}))
}

func (a *cliApp) indexMultiple(cmd *cobra.Command, folderName string) error {
	return swallowAbort(a.withStorage(cmd, func(storage storageClient) error {
		folder, err := a.requireFolder(storage, folderName)
		if err != nil {
			return err
		}

		files, err := a.folderFiles(storage, folder.name)
		if err != nil {
			return err
		}

		store, err := a.resolveStore(cmd, folder.name, true)
		if err != nil {
			return err
		}

		downloads := make([]DownloadEntry, 0, len(files))
		for _, selectedFile := range files {
			url, err := storage.DownloadableURL(a.deps.bucket, selectedFile.Key, a.deps.downloadLifetime)
			if err != nil {
				return err
			}

			cmd.Printf("generated download URL for file %s : %s\n", selectedFile.Key, url)
			description, err := a.deps.prompt.ReadLine("Enter description: ")
			if err != nil {
				return err
			}

			downloads = append(downloads, DownloadEntry{
				URL:         url,
				Description: description,
			})
		}

		if err := a.confirmOrAbort(cmd, "Enter confirm to continue / abort to cancel: ", "confirm"); err != nil {
			return err
		}

		if err := a.deps.stores.UpdateDownloads(strconv.Itoa(int(store.ID)), downloads); err != nil {
			return err
		}

		cmd.Printf("Indexed new downloadURL at %s\n", fmt.Sprintf(a.deps.discoveryURLFormat, store.ID, slugFromName(store.Name)))
		return nil
	}))
}

func (a *cliApp) indexAll(cmd *cobra.Command, args []string) error {
	return a.withStorage(cmd, func(storage storageClient) error {
		folders, err := a.topLevelFolders(storage)
		if err != nil {
			return err
		}

		urlPrefix, err := storage.DownloadableBucket(a.deps.bucket)
		if err != nil {
			return err
		}

		for _, folder := range folders {
			files, err := storage.ListObjects(a.deps.bucket, folder.key)
			if err != nil {
				return err
			}
			if len(files) == 0 {
				continue
			}

			selectedFile := files[0]
			if len(files) > 1 {
				selectedFile, err = a.selectFile(files)
				if err != nil {
					cmd.PrintErr(err)
					continue
				}
			}

			store, err := a.resolveStore(cmd, folder.name, false)
			if err != nil {
				return err
			}

			url := fmt.Sprintf("%s/%s", urlPrefix, selectedFile.Key)
			cmd.Printf("generated download URL for file %s : %s\n", selectedFile.Key, url)
			if err := a.deps.stores.UpdateDownloads(strconv.Itoa(int(store.ID)), []DownloadEntry{{URL: url}}); err != nil {
				return err
			}

			cmd.Printf("Indexed new downloadURL at %s\n", fmt.Sprintf(a.deps.discoveryURLFormat, store.ID, slugFromName(store.Name)))
			cmd.Println("---------------")
		}

		return nil
	})
}

func (a *cliApp) withStorage(cmd *cobra.Command, run func(storage storageClient) error) error {
	credential, err := a.deps.prompt.ReadLine("Enter The RED team index credential: ")
	if err != nil {
		return err
	}

	storage, err := a.deps.newStorage(credential, a.deps.credentialLifetime)
	if err != nil {
		return fmt.Errorf("failed to authenticate %w", err)
	}
	defer storage.Close()

	cmd.Println("-----authenticated-----")
	return run(storage)
}

func (a *cliApp) topLevelFolders(storage storageClient) ([]folderInfo, error) {
	objects, err := storage.ListObjects(a.deps.bucket, "")
	if err != nil {
		return nil, err
	}

	folders := make([]folderInfo, 0, len(objects))
	for _, object := range objects {
		name := normalizeFolderName(object.Key)
		if name == "" {
			continue
		}

		folders = append(folders, folderInfo{
			name: name,
			key:  object.Key,
		})
	}

	return folders, nil
}

func (a *cliApp) requireFolder(storage storageClient, folderName string) (folderInfo, error) {
	folders, err := a.topLevelFolders(storage)
	if err != nil {
		return folderInfo{}, err
	}

	for _, folder := range folders {
		if folder.name == folderName {
			return folder, nil
		}
	}

	return folderInfo{}, fmt.Errorf("folder %s not exists", folderName)
}

func (a *cliApp) folderFiles(storage storageClient, folderName string) ([]*persistent.S3Object, error) {
	return storage.ListObjects(a.deps.bucket, folderName+"/")
}

func (a *cliApp) selectFile(files []*persistent.S3Object) (*persistent.S3Object, error) {
	options := make([]string, 0, len(files))
	for _, file := range files {
		options = append(options, file.Key)
	}

	index, err := a.deps.prompt.Select("Enter the file you want to get published:", options)
	if err != nil {
		return nil, err
	}

	return files[index], nil
}

func (a *cliApp) resolveStore(cmd *cobra.Command, folderName string, confirmMatch bool) (StoreInfo, error) {
	searchText := strings.Join(strings.Split(folderName, "-"), " & ")

	for {
		stores, err := a.deps.stores.SearchStores(searchText)
		if err != nil {
			return StoreInfo{}, err
		}
		if len(stores) == 0 {
			cmd.PrintErrf("empty stores search result, maybe this game is not available in db\n")
			storeID, err := a.deps.prompt.ReadLine("Enter Steam game ID: ")
			if err != nil {
				return StoreInfo{}, err
			}
			if err := a.deps.stores.EnsureStore(storeID); err != nil {
				return StoreInfo{}, err
			}
			continue
		}

		store := stores[0]
		cmd.Printf("found game id %d, game name %s\n", store.ID, store.Name)
		if !confirmMatch {
			return store, nil
		}

		option, err := a.deps.prompt.ReadLine("Enter confirm to continue / wrong to manually try app / abort to cancel: ")
		if err != nil {
			return StoreInfo{}, err
		}

		switch option {
		case "confirm":
			return store, nil
		case "wrong":
			storeID, err := a.deps.prompt.ReadLine("Enter Steam game ID: ")
			if err != nil {
				return StoreInfo{}, err
			}
			if err := a.deps.stores.EnsureStore(storeID); err != nil {
				return StoreInfo{}, err
			}
		case "abort":
			cmd.Println("Aborted")
			return StoreInfo{}, errAborted
		default:
			cmd.Println("Aborted")
			return StoreInfo{}, errAborted
		}
	}
}

func (a *cliApp) confirmOrAbort(cmd *cobra.Command, prompt string, accepted string) error {
	option, err := a.deps.prompt.ReadLine(prompt)
	if err != nil {
		return err
	}
	if option != accepted {
		cmd.Println("Aborted")
		return errAborted
	}

	return nil
}

func normalizeFolderName(key string) string {
	return strings.ReplaceAll(key, "/", "")
}

func swallowAbort(err error) error {
	if errors.Is(err, errAborted) {
		return nil
	}

	return err
}

func slugFromName(str string) string {
	if str == "" {
		return ""
	}
	str = strings.ToLower(strings.TrimSpace(str))

	var builder strings.Builder
	for _, r := range str {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			builder.WriteRune(r)
		} else {
			builder.WriteRune(' ')
		}
	}
	str = strings.TrimSpace(builder.String())

	var slug strings.Builder
	space := false
	for _, r := range str {
		if r == ' ' {
			if !space {
				slug.WriteRune('-')
				space = true
			}
		} else {
			slug.WriteRune(r)
			space = false
		}
	}
	return slug.String()
}
