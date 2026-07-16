package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/thinkonmay/thinkshare-daemon/utils/vaultpki"
)

type storedCredentials struct {
	GatewayURL string    `json:"gateway_url"`
	SSOToken   string    `json:"sso_token"`
	Email      string    `json:"email"`
	CertPEM    []byte    `json:"cert_pem"`
	KeyPEM     []byte    `json:"key_pem"`
	CACertPEM  []byte    `json:"ca_pem"`
	ExpiresAt  time.Time `json:"expires_at"`
}

func credentialsPath() string {
	if p := os.Getenv("THE_RED_CREDENTIALS"); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "the-red-credentials.json"
	}
	return filepath.Join(home, ".thinkmay", "the-red", "credentials.json")
}

func loadStoredCredentials() (storedCredentials, error) {
	path := credentialsPath()
	data, err := os.ReadFile(path)
	if err != nil {
		return storedCredentials{}, err
	}
	var cred storedCredentials
	if err := json.Unmarshal(data, &cred); err != nil {
		return storedCredentials{}, err
	}
	return cred, nil
}

func saveStoredCredentials(cred storedCredentials) error {
	path := credentialsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cred, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

func (c storedCredentials) material() (*vaultpki.Material, error) {
	if len(c.CertPEM) == 0 || len(c.KeyPEM) == 0 {
		return nil, fmt.Errorf("incomplete mTLS material")
	}
	return &vaultpki.Material{
		CertPEM:   append([]byte(nil), c.CertPEM...),
		KeyPEM:    append([]byte(nil), c.KeyPEM...),
		CACertPEM: append([]byte(nil), c.CACertPEM...),
	}, nil
}

func (c storedCredentials) certValid(now time.Time) bool {
	if c.ExpiresAt.IsZero() {
		return false
	}
	return now.Add(time.Hour).Before(c.ExpiresAt)
}

func (c storedCredentials) matchesGateway(gatewayURL string) bool {
	return normalizeGatewayURL(c.GatewayURL) == normalizeGatewayURL(gatewayURL)
}
