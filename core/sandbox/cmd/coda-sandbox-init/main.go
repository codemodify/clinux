// A deliberately small static gate between namespace setup and application exec.
// Closing a bubblewrap block-fd releases its wait; it does not signify approval.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "sandbox init: missing command")
		os.Exit(125)
	}
	if err := os.WriteFile("/run/coda-namespace-ready", []byte("ready\n"), 0600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(125)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		b, err := os.ReadFile("/run/coda-start")
		if err == nil && strings.TrimSpace(string(b)) == "start" {
			break
		}
		if time.Now().After(deadline) {
			fmt.Fprintln(os.Stderr, "sandbox init: policy setup was not approved")
			os.Exit(125)
		}
		time.Sleep(10 * time.Millisecond)
	}
	program, err := exec.LookPath(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(127)
	}
	if err = syscall.Exec(program, os.Args[1:], os.Environ()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(126)
	}
}
