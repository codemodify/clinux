package main

import (
	"fmt"
	"os"

	"github.com/codemodify/codalinux/core/update/internal/engine"
)

func main() {
	if err := engine.Main(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "coda-update:", err)
		os.Exit(1)
	}
}
