// Package sockpath picks per-session Unix sockets (XDG runtime, else /tmp).
package sockpath

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	EnvD      = "CODA_SYSTEM_CONFIG_SOCKET"
	EnvApply  = "CODA_SYSTEM_CONFIG_APPLY_SOCKET"
	EnvReport = "CODA_SYSTEM_CONFIG_REPORT_SOCKET"
	EnvDir    = "CODA_SYSTEM_CONFIG_DIR"
)

func Dir() string {
	if d := os.Getenv(EnvDir); d != "" {
		return d
	}
	if x := os.Getenv("XDG_RUNTIME_DIR"); x != "" {
		return filepath.Join(x, "coda")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("coda-%d", os.Getuid()))
}

func Daemon() string {
	if s := os.Getenv(EnvD); s != "" {
		return s
	}
	return filepath.Join(Dir(), "system-configd.sock")
}

func Apply() string {
	if s := os.Getenv(EnvApply); s != "" {
		return s
	}
	return "/run/coda-system-config/apply.sock"
}

func Report() string {
	if s := os.Getenv(EnvReport); s != "" {
		return s
	}
	return filepath.Join(Dir(), "system-config-report.sock")
}

func EnsureDir(socket string) error {
	dir := filepath.Dir(socket)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("invalid user socket directory")
	}
	if err := checkOwner(dir); err != nil {
		return err
	}
	return os.Chmod(dir, 0o700)
}

// FixupSocket restricts a per-user socket to its creator. The privileged
// executor uses a separate root-owned runtime directory and explicit policy.
func FixupSocket(socket string) error {
	return os.Chmod(socket, 0o600)
}

func UID() int {
	return os.Getuid()
}
