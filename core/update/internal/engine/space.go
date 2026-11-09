package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// requireSpace is an early capacity guard, not a reservation: other users and
// processes can still consume space after the check. Mutation remains journaled.
func requireSpace(path string, bytes, inodes uint64, purpose string) error {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(path, &fs); err != nil {
		return err
	}
	available := fs.Bavail * uint64(fs.Bsize)
	if available < bytes {
		return fmt.Errorf("insufficient free space for %s on %s: need at least %d MiB, have %d MiB; boot selection unchanged", purpose, path, (bytes+(1<<20)-1)>>20, available>>20)
	}
	if fs.Files != 0 && fs.Ffree < inodes {
		return fmt.Errorf("insufficient free inodes for %s on %s: need %d, have %d; boot selection unchanged", purpose, path, inodes, fs.Ffree)
	}
	return nil
}

func assemblySpace(root string, archives []string) error {
	var required uint64
	for _, archive := range archives {
		info, err := os.Stat(archive)
		if err != nil {
			return err
		}
		metadata, err := output("bsdtar", "-xOf", archive, ".PKGINFO")
		if err != nil {
			return err
		}
		var size uint64
		for _, line := range strings.Split(metadata, "\n") {
			if strings.HasPrefix(line, "size = ") {
				size, err = strconv.ParseUint(strings.TrimPrefix(line, "size = "), 10, 64)
				if err != nil {
					return err
				}
			}
		}
		if size > 1<<40 {
			return fmt.Errorf("unreasonable installed size for package %s", filepath.Base(archive))
		}
		required += size + uint64(info.Size()) // unpacked files plus offline archive copy
	}
	return requireSpace(root, required+required/5+(512<<20), 100000, "isolated package construction")
}

func bootPublicationSpace(source string) error {
	var bytes uint64 = 16 << 20
	for _, name := range []string{"vmlinuz-linux", "initramfs-linux.img"} {
		info, err := os.Stat(filepath.Join(source, name))
		if err != nil {
			return err
		}
		bytes += uint64(info.Size())
	}
	return requireSpace("/boot", bytes, 16, "candidate boot files")
}
