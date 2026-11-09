package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineAcquisitionUsesOnlyEmbeddedSignedArtifacts(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "iso")
	packages := filepath.Join(source, "packages")
	if err := os.MkdirAll(packages, 0755); err != nil {
		t.Fatal(err)
	}
	hashes := map[string]string{}
	for n := 1; n <= 5; n++ {
		name := fmt.Sprintf("fixture%d-1-1-x86_64.pkg.tar.zst", n)
		content := []byte(fmt.Sprintf("signed package %d", n))
		if err := os.WriteFile(filepath.Join(packages, name), content, 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(packages, name+".sig"), []byte("detached signature"), 0644); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(content)
		hashes[name] = hex.EncodeToString(sum[:])
	}
	if err := writeJSON(filepath.Join(source, "archives.json"), hashes); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"repositories.json", "package-urls.txt"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte("{}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cache := filepath.Join(dir, "data/cache")
	archives, err := acquireOffline(filepath.Join(dir, "work"), cache, source)
	if err != nil {
		t.Fatal(err)
	}
	if len(archives) != len(hashes) {
		t.Fatalf("copied %d archives, want %d", len(archives), len(hashes))
	}
	for _, archive := range archives {
		if !strings.HasPrefix(archive, cache+string(os.PathSeparator)) || !exists(archive+".sig") {
			t.Fatalf("archive was not copied with its signature to data: %s", archive)
		}
	}
	first := filepath.Base(archives[0])
	if err := os.WriteFile(filepath.Join(packages, first), []byte("corrupt"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := acquireOffline(filepath.Join(dir, "corrupt-work"), filepath.Join(dir, "corrupt-cache"), source); err == nil || !strings.Contains(err.Error(), "hash mismatch") {
		t.Fatalf("corrupt embedded package was accepted: %v", err)
	}
}

func TestAcquisitionRetriesFrozenPlanAndIgnoresUnrelatedCache(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	cache := filepath.Join(dir, "cache")
	for _, p := range []string{bin, cache} {
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CODA_PACKAGE_CACHE", cache)
	t.Setenv("CODA_ACQUIRE_TRACE", filepath.Join(dir, "trace"))
	t.Setenv("CODA_ACQUIRE_COUNT", filepath.Join(dir, "count"))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	script := `#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$CODA_ACQUIRE_TRACE"
db=""
mode=""
while [ "$#" -gt 0 ]; do
 case "$1" in --dbpath) db="$2"; shift;; -Sy|-Sp|-Sw) mode="$1";; esac
 shift
done
case "$mode" in
 -Sy) mkdir -p "$db/sync"; printf 'fixed-index' > "$db/sync/core.db";;
 -Sp) for n in 1 2 3 4 5; do printf 'https://mirror.example/pkg%s-1-1-x86_64.pkg.tar.zst\n' "$n"; done;;
 -Sw)
  count=0; [ ! -f "$CODA_ACQUIRE_COUNT" ] || count=$(cat "$CODA_ACQUIRE_COUNT")
  count=$((count+1)); printf '%s' "$count" > "$CODA_ACQUIRE_COUNT"
  [ "$count" -ge 3 ] || exit 42
  for n in 1 2 3 4 5; do printf 'authenticated-fixture' > "$CODA_PACKAGE_CACHE/pkg$n-1-1-x86_64.pkg.tar.zst"; printf 'fixture-signature' > "$CODA_PACKAGE_CACHE/pkg$n-1-1-x86_64.pkg.tar.zst.sig"; done
 ;;
 *) exit 99;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "pacman"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "obsolete-9-1-x86_64.pkg.tar.zst"), []byte("unrelated"), 0644); err != nil {
		t.Fatal(err)
	}
	archives, err := acquirePackages(filepath.Join(dir, "operation"), []string{"pkg1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(archives) != 5 {
		t.Fatalf("selected %d archives; unrelated cache entered plan", len(archives))
	}
	trace, err := os.ReadFile(filepath.Join(dir, "trace"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(trace)
	if strings.Count(text, " -Sy\n") != 1 || strings.Count(text, " -Sw pkg1\n") != 3 {
		t.Fatalf("metadata was refreshed during retry or retry count incorrect:\n%s", text)
	}
}

func TestRepositoryMetadataResolverFailureIsConcise(t *testing.T) {
	dir := t.TempDir()
	pacman := filepath.Join(dir, "pacman")
	script := `#!/bin/sh
for n in 1 2 3 4 5 6 7 8 9 10; do
  printf "error: failed retrieving core.db from mirror%s.example: Could not resolve host: mirror%s.example\n" "$n" "$n" >&2
done
exit 1
`
	if err := os.WriteFile(pacman, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	err := syncRepositoryMetadata([]string{"-Sy"})
	if err == nil {
		t.Fatal("resolver failure was accepted")
	}
	got := err.Error()
	if !strings.Contains(got, "network name resolution is unavailable") {
		t.Fatalf("missing actionable resolver diagnosis: %q", got)
	}
	if strings.Contains(got, "mirror1.example") || strings.Count(got, "\n") > 1 {
		t.Fatalf("per-mirror failure transcript escaped: %q", got)
	}
}

func TestDesktopPathsPreserveEmptyDirectoriesAndExcludeCoreFiles(t *testing.T) {
	root := t.TempDir()
	for name, paths := range map[string][]string{"base": {"usr/", "usr/lib/", "usr/lib/core.so"}, "desktop": {"usr/", "usr/lib/", "usr/lib/core.so", "usr/lib/desktop.so", "usr/share/empty-desktop/"}} {
		dir := filepath.Join(root, "var/lib/pacman/local", name+"-1")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "desc"), []byte("%NAME%\n"+name+"\n\n%VERSION%\n1\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "files"), []byte("%FILES%\n"+strings.Join(paths, "\n")+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
		for _, p := range paths {
			full := filepath.Join(root, p)
			if strings.HasSuffix(p, "/") {
				if err := os.MkdirAll(full, 0755); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte("file"), 0644); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	paths, err := desktopPaths(root, map[string]string{"base": "1"})
	if err != nil {
		t.Fatal(err)
	}
	set := map[string]bool{}
	for _, p := range paths {
		set[p] = true
	}
	if set["usr/lib/core.so"] || !set["usr/lib/desktop.so"] || !set["usr/share/empty-desktop"] {
		t.Fatalf("incorrect split: %v", paths)
	}
}
