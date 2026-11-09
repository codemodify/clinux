package sandbox

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func startProxy(runtime, socket string) (*exec.Cmd, <-chan error, error) {
	if runtime == "" || !filepath.IsAbs(runtime) {
		return nil, nil, errors.New("notification permission requires an active user session")
	}
	address := "unix:path=" + filepath.Join(runtime, "bus")
	c := exec.Command("xdg-dbus-proxy", address, socket, "--filter", "--talk=org.freedesktop.Notifications")
	c.Stdout = os.Stderr
	c.Stderr = os.Stderr
	if err := c.Start(); err != nil {
		return nil, nil, fmt.Errorf("mandatory session-bus filter: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if st, err := os.Stat(socket); err == nil && st.Mode()&os.ModeSocket != 0 {
			return c, done, nil
		}
		select {
		case err := <-done:
			return nil, nil, fmt.Errorf("D-Bus proxy failed: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			c.Process.Kill()
			<-done
			return nil, nil, errors.New("D-Bus proxy did not become ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
