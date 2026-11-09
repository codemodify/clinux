//go:build linux

package applyexec

import (
	"github.com/codemodify/codalinux/core/system-config/internal/hyprsession"
	"github.com/codemodify/codalinux/core/system-config/internal/protocol"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestMachineWritePreservesDirectoryOwnerAndProtectsSecrets(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wifi.psk")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(dir)
	r := New()
	r.Discover = func() (hyprsession.Session, error) { return hyprsession.Session{UID: 12345, GID: 12346}, nil }
	if err := r.writeFile(path, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(dir)
	file, _ := os.Stat(path)
	if before.Sys().(*syscall.Stat_t).Uid != after.Sys().(*syscall.Stat_t).Uid || before.Mode() != after.Mode() {
		t.Fatal("machine directory ownership/mode changed")
	}
	if file.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || file.Mode().Perm() != 0o600 {
		t.Fatal("credential file inherited unsafe owner/mode")
	}
	b, _ := os.ReadFile(path)
	if string(b) != "new" {
		t.Fatal("write missing")
	}
}

func TestMachineWriteRejectsSymlinkAndLeavesTargetUntouched(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "unrelated")
	link := filepath.Join(dir, "credential")
	os.WriteFile(target, []byte("unchanged"), 0o600)
	os.Symlink(target, link)
	if err := atomicWrite(link, []byte("bad"), 0o600); err == nil {
		t.Fatal("symlink followed")
	}
	b, _ := os.ReadFile(target)
	if string(b) != "unchanged" {
		t.Fatal("symlink target modified")
	}
	parent := filepath.Join(dir, "alias")
	os.Symlink(dir, parent)
	if err := atomicWrite(filepath.Join(parent, "new"), []byte("bad"), 0o600); err == nil {
		t.Fatal("parent symlink followed")
	}
}

func TestWiFiSecretNeverInArgvAndProfileRoundTrip(t *testing.T) {
	r := New()
	r.IwdDir = t.TempDir()
	secret := " leading\\secret"
	r.WriteFile = atomicWrite
	r.Run = func(name string, args ...string) (string, error) {
		if strings.Contains(strings.Join(args, " "), secret) || strings.Contains(strings.Join(args, " "), "--passphrase") {
			t.Fatal("secret in argv")
		}
		return "", nil
	}
	p := protocol.Plan{Ops: []protocol.PlanOp{{Type: protocol.OpNetWiFiConnect, Device: "wlan0", SSID: "Café", PSK: secret}}}
	if err := r.Exec(p); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(r.IwdDir, "=436166c3a9.psk")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `Passphrase=\sleading\\secret`) {
		t.Fatalf("incorrect escaping %q", string(b))
	}
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0o600 {
		t.Fatal("unsafe profile mode")
	}
}

func TestValidateWholePlanBeforeAnyOperation(t *testing.T) {
	r := New()
	r.Run = func(string, ...string) (string, error) { t.Fatal("partial apply of invalid plan"); return "", nil }
	if err := r.Exec(protocol.Plan{Ops: []protocol.PlanOp{{Type: protocol.OpLocaleLang, Value: "C"}, {Type: "bad"}}}); err == nil {
		t.Fatal("invalid plan allowed")
	}
}
