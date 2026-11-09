package engine

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestSparseCoreCopyPreservesEveryByteAndPartitionPrefix(t *testing.T) {
	payload := make([]byte, 3<<20)
	payload[0], payload[len(payload)-1] = 42, 97
	f, err := os.CreateTemp(t.TempDir(), "disk")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	const offset = 4096
	if err = f.Truncate(int64(offset + len(payload))); err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteAt([]byte("GPT prefix"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Seek(offset, 0); err != nil {
		t.Fatal(err)
	}
	if err = copySparse(f, bytes.NewReader(payload)); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	if string(got[:10]) != "GPT prefix" || !bytes.Equal(got[offset:], payload) {
		t.Fatal("sparse copy changed core bytes or partition prefix")
	}
}

func TestStoragePreflightRefusesInsufficientBytesAndInodes(t *testing.T) {
	dir := t.TempDir()
	var fs syscall.Statfs_t
	if err := syscall.Statfs(dir, &fs); err != nil {
		t.Fatal(err)
	}
	if err := requireSpace(dir, fs.Bavail*uint64(fs.Bsize)+1, 0, "test candidate"); err == nil || !strings.Contains(err.Error(), "insufficient free space") {
		t.Fatalf("space exhaustion not refused: %v", err)
	}
	if fs.Files != 0 {
		if err := requireSpace(dir, 0, fs.Ffree+1, "test candidate"); err == nil || !strings.Contains(err.Error(), "inodes") {
			t.Fatalf("inode exhaustion not refused: %v", err)
		}
	}
}

func TestInitramfsAccountsPreserveCredentialsAndRefuseConflictsBeforeWriting(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "etc-overrides")
	newDir := filepath.Join(dir, "cores/candidate/account-additions")
	for _, p := range []string{old, newDir} {
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	values := map[string]string{"passwd": "root:x:0:0:root:/root:/bin/bash\nretained:x:70000:70000:User:/home/retained:/bin/bash\n", "group": "root:x:0:\nretained:x:70000:\n", "shadow": "root:!:0:0:99999:7:::\nretained:original-secret:0:0:99999:7:::\n", "gshadow": "root:!::\nretained:!::\n"}
	for name, value := range values {
		for _, p := range []string{filepath.Join(old, name), filepath.Join(newDir, name)} {
			if err := os.WriteFile(p, []byte(value), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	hook, err := filepath.Abs("../../initcpio/hooks/coda-state")
	if err != nil {
		t.Fatal(err)
	}
	merge := func() error {
		c := exec.Command("bash", "-c", `. "$1"; coda_state="$2"; coda_state_id=candidate; coda_merge_accounts`, "merge", hook, dir)
		out, err := c.CombinedOutput()
		if err != nil {
			t.Log(string(out))
		}
		return err
	}
	// No additions: inode stays unchanged, so a full filesystem needs no writes.
	before, _ := os.Stat(filepath.Join(old, "passwd"))
	if err = merge(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(filepath.Join(old, "passwd"))
	if !os.SameFile(before, after) {
		t.Fatal("unchanged boot replaced the account file")
	}
	if err = os.WriteFile(filepath.Join(newDir, "passwd"), []byte(values["passwd"]+"newservice:x:900:900:Service:/:/usr/bin/nologin\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// Conflict is in a later file: even passwd must remain wholly unchanged.
	if err = os.WriteFile(filepath.Join(newDir, "group"), []byte(values["group"]+"newservice:x:70000:\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = merge(); err == nil {
		t.Fatal("conflicting service GID accepted")
	}
	for name, want := range values {
		got, _ := os.ReadFile(filepath.Join(old, name))
		if string(got) != want {
			t.Fatalf("failed merge changed %s", name)
		}
	}
	for name, addition := range map[string]string{"group": "newservice:x:900:\n", "shadow": "newservice:!:0:0:99999:7:::\n", "gshadow": "newservice:!::\n"} {
		if err = os.WriteFile(filepath.Join(newDir, name), []byte(values[name]+addition), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = merge(); err != nil {
		t.Fatal(err)
	}
	if err = merge(); err != nil {
		t.Fatal("additive merge not idempotent:", err)
	}
	got, _ := os.ReadFile(filepath.Join(old, "shadow"))
	if !strings.Contains(string(got), "retained:original-secret:") || strings.Count(string(got), "newservice:") != 1 {
		t.Fatal("credentials changed or new identity duplicated")
	}
	mode, _ := os.Stat(filepath.Join(old, "shadow"))
	if mode.Mode().Perm() != 0600 {
		t.Fatal("shadow permissions changed")
	}
	// Full historical accounts may still name a login deleted after deployment.
	// Only explicit service additions are applied at boot, never that old list.
	full := filepath.Join(dir, "cores/candidate/accounts")
	if err = os.MkdirAll(full, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range accountFiles {
		content, err := os.ReadFile(filepath.Join(old, name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(full, name), content, 0600); err != nil {
			t.Fatal(err)
		}
		var retained, delta strings.Builder
		for _, line := range strings.Split(string(content), "\n") {
			if line != "" && !strings.HasPrefix(line, "retained:") {
				retained.WriteString(line + "\n")
			}
			if strings.HasPrefix(line, "newservice:") {
				delta.WriteString(line + "\n")
			}
		}
		if err = os.WriteFile(filepath.Join(old, name), []byte(retained.String()), 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(newDir, name), []byte(delta.String()), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = merge(); err != nil {
		t.Fatal(err)
	}
	for _, name := range accountFiles {
		content, _ := os.ReadFile(filepath.Join(old, name))
		if strings.Contains(string(content), "retained:") {
			t.Fatalf("deleted arbitrary-UID login reappeared in %s", name)
		}
	}
}

func TestSelectedPendingServiceIdentitiesSurviveDesktopConstruction(t *testing.T) {
	dir := t.TempDir()
	current, selected, work := filepath.Join(dir, "current"), filepath.Join(dir, "selected"), filepath.Join(dir, "work")
	for _, p := range []string{current, selected} {
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	baseline := map[string]string{"passwd": "root:x:0:0:root:/root:/bin/bash\nretained:x:70000:70000:User:/home/retained:/bin/bash\n", "group": "root:x:0:\nretained:x:70000:\n", "shadow": "root:!:::::::\nretained:current-password:::::::\n", "gshadow": "root:!::\nretained:!::\n"}
	service := map[string]string{"passwd": "pending-service:x:90000:90001:Service:/:/usr/bin/nologin\n", "group": "pending-service:x:90001:\n", "shadow": "pending-service:!:::::::\n", "gshadow": "pending-service:!::\n"}
	for name, value := range baseline {
		if err := os.WriteFile(filepath.Join(current, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(selected, name), []byte(service[name]), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := seedAccountFiles(current, selected, work); err != nil {
		t.Fatal(err)
	}
	passwd, _ := os.ReadFile(filepath.Join(work, "accounts/passwd"))
	if !strings.Contains(string(passwd), "pending-service:x:90000:90001:") || !strings.Contains(string(passwd), "retained:x:70000:70000:") {
		t.Fatal("next-core identities were renumbered")
	}
	delta := filepath.Join(dir, "delta")
	if err := writeAccountAdditions(filepath.Join(work, "account-baseline"), filepath.Join(work, "accounts"), delta); err != nil {
		t.Fatal(err)
	}
	for name, want := range service {
		got, _ := os.ReadFile(filepath.Join(delta, name))
		if string(got) != want {
			t.Fatalf("incorrect explicit service delta in %s: %q", name, got)
		}
	}
	conflict := baseline["passwd"] + "unrelated:x:90000:70000:User:/home/unrelated:/bin/bash\n"
	if _, err := mergeAccountRecords("passwd", conflict, service["passwd"]); err == nil {
		t.Fatal("pending service stole another account's numeric ID")
	}
}

func TestDesktopTreeHashIncludesAttributesWithoutFollowingSymlinks(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "payload")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "app")
	if err := os.WriteFile(file, []byte("payload"), 0755); err != nil {
		t.Fatal(err)
	}
	before, err := treeHash(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = syscall.Setxattr(file, "user.coda-test", []byte("first"), 0); err != nil {
		t.Fatal(err)
	}
	added, err := treeHash(root)
	if err != nil {
		t.Fatal(err)
	}
	if before == added {
		t.Fatal("new inode attribute not attested")
	}
	if err = syscall.Setxattr(file, "user.coda-test", []byte("other"), 0); err != nil {
		t.Fatal(err)
	}
	changed, err := treeHash(root)
	if err != nil {
		t.Fatal(err)
	}
	if changed == added {
		t.Fatal("changed attribute bytes not attested")
	}
	target := filepath.Join(dir, "outside")
	if err = os.WriteFile(target, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(target, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	before, err = treeHash(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = syscall.Setxattr(target, "user.coda-test", []byte("outside-change"), 0); err != nil {
		t.Fatal(err)
	}
	after, err := treeHash(root)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("hash followed a symlink outside the artifact")
	}
}
