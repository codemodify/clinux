//go:build linux

package client

import (
	"fmt"
	"github.com/codemodify/codalinux/core/system-config/internal/peercred"
	"golang.org/x/sys/unix"
	"io"
	"os"
	"os/exec"
	"time"
)

// Start a fallback text agent for the actual client process, not the model
// daemon or root executor. A desktop's existing agent takes precedence.
func authenticationAgent() (func(), error) {
	noop := func() {}
	if _, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS); err != nil {
		return noop, nil
	}
	start, err := peercred.StartTime(os.Getpid())
	if err != nil {
		return noop, err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return noop, err
	}
	cmd := exec.Command("/usr/bin/pkttyagent", "--process", fmt.Sprintf("%d,%s", os.Getpid(), start), "--notify-fd", "3", "--fallback")
	cmd.ExtraFiles = []*os.File{w}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		r.Close()
		w.Close()
		return noop, fmt.Errorf("console authentication agent: %w", err)
	}
	w.Close()
	stop := func() { _ = cmd.Process.Kill(); _ = cmd.Wait(); _ = r.Close() }
	ready := make(chan error, 1)
	go func() { _, err := io.Copy(io.Discard, r); ready <- err }()
	select {
	case err := <-ready:
		if err != nil {
			stop()
			return noop, err
		}
		return stop, nil
	case <-time.After(5 * time.Second):
		stop()
		return noop, fmt.Errorf("console authentication agent did not register")
	}
}
