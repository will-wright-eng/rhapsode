package main

import (
	"os"
	"runtime/debug"

	"github.com/will-wright-eng/rhapsode/internal/cli"
)

// Release builds set this with -ldflags "-X main.version=...".
var version string

func main() {
	if info, ok := debug.ReadBuildInfo(); ok && version == "" {
		version = info.Main.Version
	}
	if version != "" {
		cli.Version = version
	}
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
