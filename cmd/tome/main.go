package main

import (
	"fmt"
	"os"

	"tome/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "tome:", err)
		os.Exit(1)
	}
}
