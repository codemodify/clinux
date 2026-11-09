package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func cleanupFixture(t *testing.T) (Store, State, string, string, cleanupMounts) {
	t.Helper()
	root := t.TempDir()
	data := filepath.Join(root, "data")
	boot := filepath.Join(root, "boot")
	s := Store{filepath.Join(data, "coda/update")}
	confirmed := Deployment{Schema: Schema, ID: "confirmed", Core: "shared-core", State: "confirmed-state", Slot: "a", PartUUID: "uuid-a"}
	fallback := Deployment{Schema: Schema, ID: "fallback", Core: "shared-core", State: "fallback-state", Slot: "a", PartUUID: "uuid-a"}
	old := Deployment{Schema: Schema, ID: "obsolete", Core: "old-core", State: "old-state", Slot: "b", PartUUID: "uuid-b", Desktop: "old-desktop"}
	for _, d := range []Deployment{confirmed, fallback, old} {
		if err := s.put(d); err != nil {
			t.Fatal(err)
		}
	}
	st := State{Schema: Schema, Confirmed: confirmed.ID, Fallback: fallback.ID}
	if err := s.save(st); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(boot, "coda/shared-core/keep"),
		filepath.Join(boot, "coda/old-core/remove"),
		filepath.Join(boot, "loader/entries/coda-obsolete.conf"),
		filepath.Join(data, "state/cores/confirmed-state/keep"),
		filepath.Join(data, "state/cores/fallback-state/keep"),
		filepath.Join(data, "state/cores/old-state/remove"),
		filepath.Join(data, "desktop-generations/old-desktop/root/remove"),
		filepath.Join(data, "desktop-generations/old-desktop/accounts/remove"),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	desktop := Desktop{Schema: Schema, ID: "old-desktop", Managed: true, TreeHash: "fixture"}
	if err := writeJSON(filepath.Join(data, "desktop-generations/old-desktop/manifest.json"), desktop); err != nil {
		t.Fatal(err)
	}
	op := Operation{ID: "failed-operation", Intent: "system", Phase: "failed", Started: time.Now().UTC()}
	work := filepath.Join(s.Root, "operations", op.ID)
	if err := os.MkdirAll(filepath.Join(work, "verify"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := recordOperationWorkspace(work, op); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "verify/disk.raw"), []byte("remove"), 0600); err != nil {
		t.Fatal(err)
	}
	mounts := cleanupMounts{mounts: []cleanupMount{{device: "fixture", root: "/", point: "/"}}}
	return s, st, data, boot, mounts
}

func TestCleanupRemovesOnlyUnselectedManagedPayloads(t *testing.T) {
	s, st, data, boot, mounts := cleanupFixture(t)
	if err := cleanupArtifactsAt(s, st, st.Confirmed, data, boot, mounts); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(boot, "coda/shared-core/keep"),
		filepath.Join(data, "state/cores/confirmed-state/keep"),
		filepath.Join(data, "state/cores/fallback-state/keep"),
		filepath.Join(s.Root, "deployments/obsolete.json"),
		filepath.Join(data, "desktop-generations/old-desktop/manifest.json"),
		filepath.Join(s.Root, "operations/failed-operation/operation.json"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("protected/audit artifact %s was removed: %v", path, err)
		}
	}
	for _, path := range []string{
		filepath.Join(boot, "coda/old-core"),
		filepath.Join(boot, "loader/entries/coda-obsolete.conf"),
		filepath.Join(data, "state/cores/old-state"),
		filepath.Join(data, "desktop-generations/old-desktop/root"),
		filepath.Join(data, "desktop-generations/old-desktop/accounts"),
		filepath.Join(s.Root, "operations/failed-operation/verify/disk.raw"),
	} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("obsolete payload remains at %s: %v", path, err)
		}
	}
}

func TestCleanupSymlinkRefusalIsAtomic(t *testing.T) {
	s, st, data, boot, mounts := cleanupFixture(t)
	oldCore := filepath.Join(boot, "coda/old-core")
	if err := os.RemoveAll(oldCore); err != nil {
		t.Fatal(err)
	}
	external := t.TempDir()
	if err := os.Symlink(external, oldCore); err != nil {
		t.Fatal(err)
	}
	statePayload := filepath.Join(data, "state/cores/old-state/remove")
	if err := cleanupArtifactsAt(s, st, st.Confirmed, data, boot, mounts); err == nil {
		t.Fatal("cleanup followed or accepted an obsolete symlink")
	}
	if _, err := os.Stat(statePayload); err != nil {
		t.Fatalf("cleanup deleted another artifact before completing preflight: %v", err)
	}
	if info, err := os.Lstat(oldCore); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("refused symlink was changed: %v", err)
	}
}
