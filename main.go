package main

import (
	"fmt"
	"os"
	"time"

	"github.com/thinkonmay/the-red-cli/storj"
)

const (
	bucketName         = "the-red-team"
	discoveryURLFormat = "https://thinkmay.net/discovery/%d/%s?ref=trt"
)

var (
	credentialLifetime = time.Hour
	downloadLifetime   = 365 * 24 * time.Hour
)

func main() {
	prompt := newPromptIO(os.Stdin, os.Stdout)
	stores, err := gatewaySetupFromEnv(prompt)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	deps := dependencies{
		bucket:             bucketName,
		credentialLifetime: credentialLifetime,
		downloadLifetime:   downloadLifetime,
		discoveryURLFormat: discoveryURLFormat,
		stores:             stores,
		prompt:             prompt,
		newStorage: func(credential string, expiration time.Duration) (storageClient, error) {
			return storj.NewGrantor(credential, expiration)
		},
	}

	if err := newRootCmd(deps).Execute(); err != nil {
		os.Exit(1)
	}
}
