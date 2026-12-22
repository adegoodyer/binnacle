// Command binnacle is a self-hosted start page: the server (binnacle serve) and, from a later release, the
// terminal search (bn). Wiring only - everything else lives under internal/.
package main

import (
	"os"

	"github.com/adegoodyer/binnacle/internal/cli"
	"github.com/adegoodyer/binnacle/internal/version"
)

// Set at build time: -ldflags "-X main.release=v0.1.0 -X main.commit=1a2b3c4d".
var (
	release = "dev"
	commit  = "unknown"
)

func main() {
	if err := cli.New(version.Info{Release: release, Commit: commit}).Execute(); err != nil {
		os.Exit(1)
	}
}
