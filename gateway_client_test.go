package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/thinkonmay/thinkshare-daemon/utils/vaultpki"
)

func testMTLS(t *testing.T) *vaultpki.Reloadable {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "the-red-test"},
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	mat := &vaultpki.Material{
		CertPEM:   pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		KeyPEM:    pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}),
		CACertPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
	}
	r := vaultpki.NewReloadable()
	if err := r.Store(mat); err != nil {
		t.Fatal(err)
	}
	return r
}

func mustGatewayRepo(t *testing.T, baseURL string) *gatewayStoreRepository {
	t.Helper()
	repo, err := newGatewayStoreRepository(baseURL, testMTLS(t))
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestGatewayStoreRepositorySearchStores(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/search/stores" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("q") != "half life" {
			t.Fatalf("q=%q", r.URL.Query().Get("q"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []StoreInfo{{ID: 70, Name: "Half-Life"}},
		})
	}))
	defer srv.Close()

	repo := mustGatewayRepo(t, srv.URL)
	stores, err := repo.SearchStores("half life")
	if err != nil {
		t.Fatal(err)
	}
	if len(stores) != 1 || stores[0].ID != 70 || stores[0].Name != "Half-Life" {
		t.Fatalf("stores: %+v", stores)
	}
}

func TestGatewayStoreRepositoryUpdateDepotKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/v1/catalog/stores/570/depot-keys" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("apikey") != "" || r.Header.Get("Authorization") != "" {
			t.Fatal("write requests must not send service keys")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	repo := mustGatewayRepo(t, srv.URL)
	if err := repo.UpdateDepotKey("570", map[string]string{"570": "key"}); err != nil {
		t.Fatal(err)
	}
}

func TestGatewayStoreRepositoryGatewayError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"client certificate required"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()

	repo := mustGatewayRepo(t, srv.URL)
	err := repo.EnsureStore("570")
	if err == nil {
		t.Fatal("expected error")
	}
	if got := err.Error(); got != "gateway 401: client certificate required" {
		t.Fatalf("err=%q", got)
	}
}

func TestGatewayErrorFallback(t *testing.T) {
	err := gatewayError(500, []byte("upstream failed"))
	if err.Error() != "gateway 500: upstream failed" {
		t.Fatalf("err=%q", err)
	}
}

func TestGatewayStoreRepositoryEnsureStoreEmptyID(t *testing.T) {
	repo := mustGatewayRepo(t, "http://example.com")
	if err := repo.EnsureStore("  "); err == nil {
		t.Fatal("expected error")
	} else if err.Error() != "empty store id" {
		t.Fatalf("err=%q", err)
	}
}

func TestGatewayStoreRepositoryUpdateDepotKeyInvalidID(t *testing.T) {
	repo := mustGatewayRepo(t, "http://example.com")
	err := repo.UpdateDepotKey("abc", map[string]string{"1": "k"})
	if err == nil {
		t.Fatal("expected error")
	}
	if got := err.Error(); got != `invalid app id "abc"` {
		t.Fatalf("err=%q", got)
	}
}

func TestNewGatewayStoreRepositoryRequiresMTLS(t *testing.T) {
	if _, err := newGatewayStoreRepository("https://gw.example", nil); err == nil {
		t.Fatal("expected error without mTLS material")
	}
}
