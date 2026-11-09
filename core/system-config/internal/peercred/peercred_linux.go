//go:build linux

package peercred

import (
	"fmt"
	"net"

	"golang.org/x/sys/unix"
)

// UID returns the peer uid of a Unix connection (SO_PEERCRED).
type Credentials struct{ PID, UID, GID int }

func Peer(c net.Conn) (Credentials, error) {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return Credentials{}, fmt.Errorf("not a unix connection")
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return Credentials{}, err
	}
	var (
		cred  *unix.Ucred
		opErr error
	)
	err = raw.Control(func(fd uintptr) {
		cred, opErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	})
	if err != nil {
		return Credentials{}, err
	}
	if opErr != nil {
		return Credentials{}, opErr
	}
	return Credentials{PID: int(cred.Pid), UID: int(cred.Uid), GID: int(cred.Gid)}, nil
}

func UID(c net.Conn) (int, error) { p, err := Peer(c); return p.UID, err }
