package kms

import (
	"bytes"
	"os"
	"syscall"
)

// Watch tells when screens may have been plugged in or unplugged, as the kernel says.
func Watch() (<-chan struct{}, error) {
	const uevents = 15
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, uevents)
	if err != nil {
		return nil, os.NewSyscallError("listen to the kernel", err)
	}
	if err := syscall.Bind(fd, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK, Groups: 1}); err != nil {
		syscall.Close(fd)
		return nil, os.NewSyscallError("listen to the kernel", err)
	}
	changes := make(chan struct{}, 1)
	go func() {
		defer syscall.Close(fd)
		buffer := make([]byte, 16<<10)
		for {
			n, from, err := syscall.Recvfrom(fd, buffer, 0)
			if err == syscall.EINTR {
				continue
			}
			// After too much at once, something may have been missed.
			if err != nil && err != syscall.ENOBUFS {
				return
			}
			if err == nil {
				if sender, ok := from.(*syscall.SockaddrNetlink); !ok || sender.Pid != 0 || !screenEvent(buffer[:n]) {
					continue // only the kernel is believed
				}
			}
			select {
			case changes <- struct{}{}:
			default: // told already
			}
		}
	}()
	return changes, nil
}

func screenEvent(b []byte) bool {
	drm := false
	for _, line := range bytes.Split(b, []byte{0}) {
		drm = drm || string(line) == "SUBSYSTEM=drm"
	}
	return drm
}
