package sandbox

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testManager(t *testing.T) *Manager {
	t.Helper()
	p := filepath.Join(t.TempDir(), "store")
	m := &Manager{Store: p, In: strings.NewReader(""), Out: &bytes.Buffer{}}
	if err := m.init(); err != nil {
		t.Fatal(err)
	}
	return m
}
func TestStoreRejectsSymlinksAndLegacyMetadata(t *testing.T) {
	m := testManager(t)
	if err := os.Symlink(t.TempDir(), m.dir("alias")); err != nil {
		t.Fatal(err)
	}
	if _, err := m.read("alias"); err == nil {
		t.Fatal("followed sandbox directory symlink")
	}
	if err := os.Mkdir(m.dir("old"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(m.metaPath("old"), Metadata{Schema: 1, Name: "old", Generation: "123", Created: time.Now(), Permissions: freshPermissions()}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.read("old"); err == nil {
		t.Fatal("accepted unrecognized state schema")
	}
}
func TestLocksSerializePerSandbox(t *testing.T) {
	m := testManager(t)
	a, err := m.lock("demo")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock(a)
	if b, err := m.lock("demo"); err == nil {
		unlock(b)
		t.Fatal("concurrent operation acquired lock")
	}
	b, err := m.lock("other")
	if err != nil {
		t.Fatal(err)
	}
	unlock(b)
}
func TestApprovalIsExplicit(t *testing.T) {
	m := testManager(t)
	if err := m.confirm("Delete?"); err == nil {
		t.Fatal("EOF approved operation")
	}
	m.In = strings.NewReader("no\n")
	if err := m.confirm("Delete?"); err == nil {
		t.Fatal("negative answer approved operation")
	}
	m.In = strings.NewReader("yes\n")
	if err := m.confirm("Delete?"); err != nil {
		t.Fatal(err)
	}
}
func TestNamesAndPackageArguments(t *testing.T) {
	for _, name := range []string{"../outside", "/root", "..", "-f", "demo/name", "demo\nother"} {
		if validName(name) == nil {
			t.Errorf("accepted unsafe name %q", name)
		}
	}
	for _, name := range []string{"--root=/", "../pkg", "https://example.org/pkg"} {
		if packagePattern.MatchString(name) {
			t.Errorf("accepted package option/path %q", name)
		}
	}
}
func TestFolderGrantRejectsAmbiguousPaths(t *testing.T) {
	d := t.TempDir()
	real := filepath.Join(d, "real")
	os.Mkdir(real, 0700)
	os.Symlink(real, filepath.Join(d, "alias"))
	for _, g := range []Grant{{Source: real, Target: "/etc"}, {Source: real, Target: "/mnt/../etc"}, {Source: filepath.Join(d, "alias"), Target: "/mnt/data"}} {
		if validateGrant(g) == nil {
			t.Fatalf("accepted unsafe grant: %+v", g)
		}
	}
	if err := validateGrant(Grant{Source: real, Target: "/mnt/data"}); err != nil {
		t.Fatal(err)
	}
}
func TestPlanDigestIncludesRemovalAndReasons(t *testing.T) {
	p := Plan{Add: []Change{{Name: "app", New: "1"}}}
	a := planDigest(p)
	p.Remove = []Change{{Name: "other", Old: "1"}}
	if a == planDigest(p) {
		t.Fatal("removals absent from confirmed plan")
	}
	a = planDigest(p)
	p.Explicit = []string{"lib"}
	if a == planDigest(p) {
		t.Fatal("install reasons absent from confirmed plan")
	}
}
