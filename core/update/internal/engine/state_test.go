package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func testStore(t *testing.T) (Store, State, Deployment) {
	t.Helper()
	s := Store{t.TempDir()}
	a := Deployment{Schema: Schema, ID: "deployment-a", Core: "core-a", Slot: "a", PartUUID: "uuid-a", PhysicalHealthy: true}
	if err := s.put(a); err != nil {
		t.Fatal(err)
	}
	st := State{Schema: Schema, Confirmed: a.ID}
	if err := s.save(st); err != nil {
		t.Fatal(err)
	}
	return s, st, a
}

func TestCoreTargetProtectsPendingCoreAndUnconfirmedBoot(t *testing.T) {
	s, st, a := testStore(t)
	b := Deployment{Schema: Schema, ID: "deployment-b", Core: "core-b", Slot: "b", PartUUID: "uuid-b"}
	if err := s.put(b); err != nil {
		t.Fatal(err)
	}
	if slot, err := s.coreTarget(st, a); err != nil || slot != "b" {
		t.Fatalf("initial build target %q %v", slot, err)
	}
	st.Pending = b.ID
	st.Fallback = a.ID
	if _, err := s.coreTarget(st, a); err == nil {
		t.Fatal("scheduled core was expendable")
	}
	if _, err := s.coreTarget(st, b); err == nil {
		t.Fatal("unconfirmed trial could overwrite its fallback")
	}
	st.Confirmed = b.ID
	st.Pending = ""
	if slot, err := s.coreTarget(st, b); err != nil || slot != "a" {
		t.Fatalf("confirmed next generation %q %v", slot, err)
	}
}

func TestPendingDesktopDoesNotPreventNextCoreBuild(t *testing.T) {
	s, st, a := testStore(t)
	desktop := a
	desktop.ID = "new-desktop"
	desktop.Desktop = "desktop-2"
	if err := s.put(desktop); err != nil {
		t.Fatal(err)
	}
	st.Pending = desktop.ID
	slot, err := s.coreTarget(st, a)
	if err != nil || slot != "b" {
		t.Fatalf("pending desktop ordering: %s %v", slot, err)
	}
}

func TestFailedOperationPreservesEarlierSelection(t *testing.T) {
	s, st, a := testStore(t)
	pending := a
	pending.ID = "pending-desktop"
	pending.Desktop = "desktop-2"
	if err := s.put(pending); err != nil {
		t.Fatal(err)
	}
	st.Pending = pending.ID
	st.Fallback = a.ID
	st.Operation = &Operation{ID: "failed-new-request", Phase: "failed", Error: "verification timed out"}
	if err := s.save(st); err != nil {
		t.Fatal(err)
	}
	got, err := s.state()
	if err != nil {
		t.Fatal(err)
	}
	if got.Confirmed != a.ID || got.Pending != pending.ID || got.Fallback != a.ID {
		t.Fatalf("failed request changed selections: %+v", got)
	}
}

func TestStoreRefusesCorruptAndTraversalState(t *testing.T) {
	s, _, _ := testStore(t)
	if _, err := s.deployment("../../passwd"); err == nil {
		t.Fatal("accepted path traversal")
	}
	if err := os.WriteFile(filepath.Join(s.Root, "state.json"), []byte(`{"schema":1,"confirmed":"safe"} garbage`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.state(); err == nil {
		t.Fatal("accepted partially corrupt state")
	}
}

func TestLockRejectsConcurrentWriter(t *testing.T) {
	s, _, _ := testStore(t)
	l, err := s.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if other, err := s.lock(); err == nil {
		other.Close()
		t.Fatal("concurrent lock accepted")
	}
}

func TestCoreDefaultsDoNotResetCredentials(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0755); err != nil {
		t.Fatal(err)
	}
	secret := "testuser:retainedhash:20000:0:99999:7:::\n"
	if err := os.WriteFile(filepath.Join(root, "etc/shadow"), []byte(secret), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeCoreConfiguration(root, Installation{ESP: "esp-id", Data: "data-id"}, "generation-a", "a"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "etc/shadow"))
	if err != nil || string(got) != secret {
		t.Fatal("core defaults replaced credentials")
	}
	link, err := os.Readlink(filepath.Join(root, "etc/resolv.conf"))
	if err != nil || link != "/run/systemd/resolve/stub-resolv.conf" {
		t.Fatalf("DNS default %q %v", link, err)
	}
	if !exists(filepath.Join(root, "etc/sudoers.d/coda-wheel")) {
		t.Fatal("admin sudo policy missing from candidate defaults")
	}
}

func TestTreeHashDetectsPermissionAndContentChanges(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "payload")
	if err := os.WriteFile(p, []byte("same bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	a, err := treeHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(p, 0755); err != nil {
		t.Fatal(err)
	}
	b, err := treeHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("executable mode change did not invalidate artifact")
	}
	if err = os.WriteFile(p, []byte("changed"), 0755); err != nil {
		t.Fatal(err)
	}
	c, err := treeHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c == b {
		t.Fatal("content change did not invalidate artifact")
	}
}
