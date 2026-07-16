package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	ssoCookieName       = "tm_admin_sso"
	accessOTPRequest    = "/admin/access/otp/request"
	accessOTPVerify     = "/admin/access/otp/verify"
	mtlsIssuePath       = "/v1/ops/mtls/issue"
)

type ssoClient struct {
	baseURL string
	client  *http.Client
	token   string
}

func newSSOClient(baseURL string) *ssoClient {
	return &ssoClient{
		baseURL: normalizeGatewayURL(baseURL),
		client:  &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *ssoClient) loginInteractive(p prompter) error {
	email, err := p.ReadLine("Admin email: ")
	if err != nil {
		return err
	}
	email = strings.TrimSpace(email)
	if email == "" {
		return fmt.Errorf("email required")
	}

	if err := c.requestOTP(email); err != nil {
		return err
	}

	code, err := p.ReadLine("OTP code: ")
	if err != nil {
		return err
	}
	token, err := c.verifyOTP(email, strings.TrimSpace(code))
	if err != nil {
		return err
	}
	c.token = token
	return nil
}

func (c *ssoClient) requestOTP(email string) error {
	body, _ := json.Marshal(map[string]string{"email": email})
	req, err := http.NewRequest(http.MethodPost, c.baseURL+accessOTPRequest, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return gatewayError(resp.StatusCode, readBody(resp))
	}
	return nil
}

func (c *ssoClient) verifyOTP(email, code string) (string, error) {
	body, _ := json.Marshal(map[string]string{"email": email, "code": code})
	req, err := http.NewRequest(http.MethodPost, c.baseURL+accessOTPVerify, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", gatewayError(resp.StatusCode, readBody(resp))
	}
	token, err := parseSSOCookie(resp)
	if err != nil {
		return "", err
	}
	return token, nil
}

func (c *ssoClient) issueMTLS() (storedCredentials, error) {
	if strings.TrimSpace(c.token) == "" {
		return storedCredentials{}, fmt.Errorf("SSO token required")
	}

	req, err := http.NewRequest(http.MethodPost, c.baseURL+mtlsIssuePath, nil)
	if err != nil {
		return storedCredentials{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.client.Do(req)
	if err != nil {
		return storedCredentials{}, err
	}
	defer resp.Body.Close()
	body := readBody(resp)
	if resp.StatusCode != http.StatusOK {
		return storedCredentials{}, gatewayError(resp.StatusCode, body)
	}

	var envelope struct {
		Data struct {
			Email     string `json:"email"`
			CertPEM   string `json:"cert_pem"`
			KeyPEM    string `json:"key_pem"`
			CAPEM     string `json:"ca_pem"`
			ExpiresAt string `json:"expires_at"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return storedCredentials{}, err
	}
	expiresAt, err := time.Parse(time.RFC3339, envelope.Data.ExpiresAt)
	if err != nil {
		return storedCredentials{}, fmt.Errorf("invalid expires_at: %w", err)
	}

	return storedCredentials{
		GatewayURL: c.baseURL,
		SSOToken:   c.token,
		Email:      envelope.Data.Email,
		CertPEM:    []byte(envelope.Data.CertPEM),
		KeyPEM:     []byte(envelope.Data.KeyPEM),
		CACertPEM:  []byte(envelope.Data.CAPEM),
		ExpiresAt:  expiresAt,
	}, nil
}

func parseSSOCookie(resp *http.Response) (string, error) {
	for _, c := range resp.Cookies() {
		if c.Name == ssoCookieName && c.Value != "" {
			return c.Value, nil
		}
	}
	for _, line := range resp.Header.Values("Set-Cookie") {
		if !strings.HasPrefix(line, ssoCookieName+"=") {
			continue
		}
		value, _, ok := strings.Cut(strings.TrimPrefix(line, ssoCookieName+"="), ";")
		if ok && value != "" {
			return value, nil
		}
	}
	return "", fmt.Errorf("SSO cookie not returned")
}

func readBody(resp *http.Response) []byte {
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}
	return body
}

func normalizeGatewayURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}
