module github.com/thinkonmay/the-red-cli

go 1.22.4

require (
	github.com/google/uuid v1.6.0
	github.com/spf13/cobra v1.8.1
	github.com/thinkonmay/thinkshare-daemon v0.0.0
	gopkg.in/yaml.v2 v2.4.0
	storj.io/uplink v1.13.1
)

replace github.com/thinkonmay/thinkshare-daemon => ../worker/daemon
