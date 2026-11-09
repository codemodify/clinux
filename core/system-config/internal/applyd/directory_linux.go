//go:build linux

package applyd

import (
	"fmt"
	"golang.org/x/sys/unix"
)

func checkRootDirectory(path string) error {
	fd, err := unix.Open(path, unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Uid != 0 || st.Mode&0o022 != 0 {
		return fmt.Errorf("privileged socket directory must be root owned and not group/world writable")
	}
	return nil
}
