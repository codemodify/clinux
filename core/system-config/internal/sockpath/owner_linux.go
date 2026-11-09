//go:build linux

package sockpath

import (
	"fmt"
	"golang.org/x/sys/unix"
	"os"
)

func checkOwner(path string) error {
	var st unix.Stat_t
	if err := unix.Lstat(path, &st); err != nil {
		return err
	}
	if int(st.Uid) != os.Geteuid() {
		return fmt.Errorf("socket directory belongs to another user")
	}
	return nil
}
