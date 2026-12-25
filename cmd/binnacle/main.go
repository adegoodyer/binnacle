// Command binnacle is a self-hosted start page: the server (binnacle serve) and, when it is called as bn, the
// terminal search. Wiring only - everything else lives under internal/.
package main

import (
	"os"
	"path/filepath"

	"github.com/adegoodyer/binnacle/internal/cli"
	"github.com/adegoodyer/binnacle/internal/version"
)

// Set at build time: -ldflags "-X main.release=v0.1.0 -X main.commit=1a2b3c4d".
var (
	release = "dev"
	commit  = "unknown"
)

func main() {
	v := version.Info{Release: release, Commit: commit}
	cmd := cli.New(v)
	if filepath.Base(os.Args[0]) == "bn" {
		cmd = cli.NewSearch(v)
	}
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
