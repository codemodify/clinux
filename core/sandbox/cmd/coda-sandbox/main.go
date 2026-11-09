package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/codemodify/codalinux/core/sandbox/internal/sandbox"
)

func main() {
	if err := sandbox.Main(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "coda-sandbox:", err)
		var status *exec.ExitError
		if errors.As(err, &status) && status.ExitCode() > 0 {
			os.Exit(status.ExitCode())
		}
		os.Exit(1)
	}
}
