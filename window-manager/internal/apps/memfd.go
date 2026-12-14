package apps

import (
	"os"
	"syscall"
	"unsafe"

	dl "goframework.io/system-native-dl"
)

// sealed puts data in memory that apps can read and nobody can change.
func sealed(name string, data []byte) (*os.File, error) {
	const closeOnExec, allowSealing, addSeals, allSeals = 1, 2, 1033, 1 | 2 | 4 | 8
	fd, _, e := syscall.Syscall(memfdCreate, uintptr(unsafe.Pointer(dl.CString(name))), closeOnExec|allowSealing, 0)
	if e != 0 {
		return nil, e
	}
	f := os.NewFile(fd, name)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return nil, err
	}
	if _, _, e := syscall.Syscall(syscall.SYS_FCNTL, fd, addSeals, allSeals); e != 0 {
		f.Close()
		return nil, e
	}
	return f, nil
}
