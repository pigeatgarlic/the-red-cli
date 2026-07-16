package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/thinkonmay/thinkshare-daemon/utils/vaultpki"
)

type gatewayStoreRepository struct {
	baseURL    string
	serverName string
	mtls       *vaultpki.Reloadable
	readClient *http.Client
}

func newGatewayStoreRepository(baseURL string, mtls *vaultpki.Reloadable) (*gatewayStoreRepository, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("gateway base URL required")
	}
	if mtls == nil {
		return nil, fmt.Errorf("vault mTLS material required")
	}
	u, err := url.Parse(baseURL)
	if err != nil || u.Hostname() == "" {
		return nil, fmt.Errorf("invalid gateway URL %q", baseURL)
	}
	return &gatewayStoreRepository{
		baseURL:    baseURL,
		serverName: u.Hostname(),
		mtls:       mtls,
		readClient: &http.Client{Timeout: 30 * time.Second},
	}, nil
}

func (r *gatewayStoreRepository) SearchStores(text string) ([]StoreInfo, error) {
	u := r.baseURL + "/v1/search/stores?q=" + url.QueryEscape(text)
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}

	resp, err := r.readClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, gatewayError(resp.StatusCode, body)
	}

	var envelope struct {
		Data []StoreInfo `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, err
	}
	return envelope.Data, nil
}

func (r *gatewayStoreRepository) EnsureStore(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("empty store id")
	}
	return r.doWrite(http.MethodPost, "/v1/catalog/stores/"+url.PathEscape(id), nil)
}

func (r *gatewayStoreRepository) UpdateDepotKey(appID string, depotKey map[string]string) error {
	id, err := strconv.ParseInt(strings.TrimSpace(appID), 10, 64)
	if err != nil || id <= 0 {
		return fmt.Errorf("invalid app id %q", appID)
	}

	payload, err := json.Marshal(map[string]any{"depotkey": depotKey})
	if err != nil {
		return err
	}

	path := "/v1/catalog/stores/" + url.PathEscape(strconv.FormatInt(id, 10)) + "/depot-keys"
	return r.doWrite(http.MethodPut, path, payload)
}

func (r *gatewayStoreRepository) UpdateDownloads(storeID string, downloads []DownloadEntry) error {
	storeID = strings.TrimSpace(storeID)
	if storeID == "" {
		return fmt.Errorf("empty store id")
	}

	payload, err := json.Marshal(map[string]any{"download": downloads})
	if err != nil {
		return err
	}

	path := "/v1/catalog/stores/" + url.PathEscape(storeID) + "/downloads"
	return r.doWrite(http.MethodPatch, path, payload)
}

func (r *gatewayStoreRepository) doWrite(method, path string, payload []byte) error {
	var body io.Reader
	if len(payload) > 0 {
		body = bytes.NewReader(payload)
	}

	req, err := http.NewRequest(method, r.baseURL+path, body)
	if err != nil {
		return err
	}
	if len(payload) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}

	client, err := r.writeClient()
	if err != nil {
		return err
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusNoContent {
		return gatewayError(resp.StatusCode, respBody)
	}
	return nil
}

func (r *gatewayStoreRepository) writeClient() (*http.Client, error) {
	tlsCfg, err := r.mtls.GatewayClientTLSConfig(r.serverName)
	if err != nil {
		return nil, err
	}
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: tlsCfg,
		},
	}, nil
}

func gatewayError(status int, body []byte) error {
	var envelope struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && envelope.Error != "" {
		return fmt.Errorf("gateway %d: %s", status, envelope.Error)
	}
	return fmt.Errorf("gateway %d: %s", status, strings.TrimSpace(string(body)))
}
