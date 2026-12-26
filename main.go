package main

import (
	"os"

	"github.com/fubaobei73-tech/workbuddy-delivery-kit/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
