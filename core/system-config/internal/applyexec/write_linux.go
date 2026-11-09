//go:build linux

package applyexec

import (
	"crypto/rand"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"strings"
)

// atomicWrite never follows a user-controlled symlink or chowns a system
// directory. New file ownership is the executing identity, not a discovered seat.
func atomicWrite(path string, data []byte, perm os.FileMode) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	parts := strings.Split(strings.TrimPrefix(filepath.Clean(path), "/"), "/")
	if len(parts) == 0 || parts[len(parts)-1] == "" {
		return fmt.Errorf("invalid configuration path")
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	for _, part := range parts[:len(parts)-1] {
		next, err := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err == unix.ENOENT {
			if err = unix.Mkdirat(fd, part, 0o755); err != nil && err != unix.EEXIST {
				return err
			}
			next, err = unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		}
		if err != nil {
			return fmt.Errorf("unsafe configuration directory: %w", err)
		}
		_ = unix.Close(fd)
		fd = next
		var st unix.Stat_t
		if err := unix.Fstat(fd, &st); err != nil {
			return err
		}
		if st.Uid != 0 && int(st.Uid) != os.Geteuid() {
			return fmt.Errorf("configuration directory belongs to another user")
		}
		if st.Mode&0o022 != 0 && !(st.Uid == 0 && st.Mode&unix.S_ISVTX != 0) {
			return fmt.Errorf("configuration directory is group/world writable")
		}
	}
	base := parts[len(parts)-1]
	var old unix.Stat_t
	if err := unix.Fstatat(fd, base, &old, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		if old.Mode&unix.S_IFMT != unix.S_IFREG || int(old.Uid) != os.Geteuid() {
			return fmt.Errorf("unsafe existing configuration file")
		}
	} else if err != unix.ENOENT {
		return err
	}
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	tmp := fmt.Sprintf(".coda-%x", nonce)
	fileFD, err := unix.Openat(fd, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return err
	}
	defer unix.Unlinkat(fd, tmp, 0)
	f := os.NewFile(uintptr(fileFD), tmp)
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Chmod(perm); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := unix.Renameat(fd, tmp, fd, base); err != nil {
		return err
	}
	return unix.Fsync(fd)
}
