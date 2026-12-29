package main

import (
	"os"

	"github.com/will-wright-eng/rhapsode/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
