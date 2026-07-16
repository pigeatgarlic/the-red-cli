package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/thinkonmay/thinkshare-daemon/utils/vaultpki"
)

const defaultGatewayURL = "https://saigon2.thinkmay.net"

func loadGatewayStoreRepository(gatewayURL string, prompt prompter) (storeRepository, error) {
	gatewayURL = normalizeGatewayURL(gatewayURL)
	if gatewayURL == "" {
		return nil, fmt.Errorf("gateway URL required")
	}

	mtls, err := ensureTheRedMTLS(gatewayURL, prompt)
	if err != nil {
		return nil, err
	}
	return newGatewayStoreRepository(gatewayURL, mtls)
}

func ensureTheRedMTLS(gatewayURL string, prompt prompter) (*vaultpki.Reloadable, error) {
	now := time.Now()
	if cred, err := loadStoredCredentials(); err == nil && cred.matchesGateway(gatewayURL) && cred.certValid(now) {
		return materialReloadable(cred)
	}

	sso := newSSOClient(gatewayURL)
	if cred, err := loadStoredCredentials(); err == nil && cred.matchesGateway(gatewayURL) && cred.SSOToken != "" {
		sso.token = cred.SSOToken
		if issued, err := sso.issueMTLS(); err == nil {
			if err := saveStoredCredentials(issued); err != nil {
				return nil, err
			}
			return materialReloadable(issued)
		}
	}

	if err := sso.loginInteractive(prompt); err != nil {
		return nil, fmt.Errorf("admin SSO login failed: %w", err)
	}
	issued, err := sso.issueMTLS()
	if err != nil {
		return nil, fmt.Errorf("mTLS issue failed: %w", err)
	}
	if err := saveStoredCredentials(issued); err != nil {
		return nil, err
	}
	return materialReloadable(issued)
}

func materialReloadable(cred storedCredentials) (*vaultpki.Reloadable, error) {
	mat, err := cred.material()
	if err != nil {
		return nil, err
	}
	reloadable := vaultpki.NewReloadable()
	if err := reloadable.Store(mat); err != nil {
		return nil, err
	}
	return reloadable, nil
}

func gatewaySetupFromEnv(prompt prompter) (storeRepository, error) {
	gatewayURL := strings.TrimSpace(os.Getenv("THINKMAY_GATEWAY_URL"))
	if gatewayURL == "" {
		gatewayURL = defaultGatewayURL
	}
	return loadGatewayStoreRepository(gatewayURL, prompt)
}
