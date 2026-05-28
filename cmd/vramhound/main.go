package main

import (
	"os"

	"vramhound/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
