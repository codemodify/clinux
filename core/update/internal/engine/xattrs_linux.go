package engine

import (
	"fmt"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

type extendedAttribute struct {
	name  string
	value []byte
}

// Read inode attributes without following symlinks. ACLs and file capabilities
// are xattrs too, so hashing only mode bits would not attest the copied payload.
func inodeAttributes(path string) ([]extendedAttribute, error) {
	p, err := syscall.BytePtrFromString(path)
	if err != nil {
		return nil, err
	}
	list := func(buf []byte) (int, error) {
		var ptr unsafe.Pointer
		if len(buf) > 0 {
			ptr = unsafe.Pointer(&buf[0])
		}
		n, _, errno := syscall.Syscall(syscall.SYS_LLISTXATTR, uintptr(unsafe.Pointer(p)), uintptr(ptr), uintptr(len(buf)))
		if errno != 0 {
			return 0, errno
		}
		return int(n), nil
	}
	n, err := list(nil)
	if err != nil {
		return nil, fmt.Errorf("list inode attributes %s: %w", path, err)
	}
	if n == 0 {
		return nil, nil
	}
	buf := make([]byte, n)
	actual, err := list(buf)
	if err != nil {
		return nil, err
	}
	if actual != n || buf[n-1] != 0 {
		return nil, fmt.Errorf("inode attributes changed while hashing %s", path)
	}
	names := strings.Split(string(buf[:n-1]), "\x00")
	sort.Strings(names)
	attrs := make([]extendedAttribute, 0, len(names))
	for _, name := range names {
		key, err := syscall.BytePtrFromString(name)
		if err != nil {
			return nil, err
		}
		get := func(value []byte) (int, error) {
			var ptr unsafe.Pointer
			if len(value) > 0 {
				ptr = unsafe.Pointer(&value[0])
			}
			n, _, errno := syscall.Syscall6(syscall.SYS_LGETXATTR, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(key)), uintptr(ptr), uintptr(len(value)), 0, 0)
			if errno != 0 {
				return 0, errno
			}
			return int(n), nil
		}
		n, err := get(nil)
		if err != nil {
			return nil, fmt.Errorf("read inode attribute %s on %s: %w", name, path, err)
		}
		value := make([]byte, n)
		actual, err := get(value)
		if err != nil {
			return nil, err
		}
		if actual != n {
			return nil, fmt.Errorf("inode attribute %s changed while hashing %s", name, path)
		}
		attrs = append(attrs, extendedAttribute{name, value})
	}
	return attrs, nil
}
