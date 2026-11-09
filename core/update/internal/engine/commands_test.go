package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopyFilePreservesSymbolicLink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "libexample.so.1.0")
	link := filepath.Join(dir, "libexample.so.1")
	if err := os.WriteFile(real, []byte("library"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(real), link); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(dir, "candidate", filepath.Base(link))
	if err := copyFile(link, destination); err != nil {
		t.Fatal(err)
	}
	target, err := os.Readlink(destination)
	if err != nil {
		t.Fatalf("copied payload link became a regular file: %v", err)
	}
	if target != filepath.Base(real) {
		t.Fatalf("copied link target = %q, want %q", target, filepath.Base(real))
	}
}
