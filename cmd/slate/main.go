package main

import (
	"os"

	"github.com/shxms/slate/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		os.Exit(1)
	}
}
