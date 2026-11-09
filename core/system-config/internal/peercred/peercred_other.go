//go:build !linux

package peercred

import (
	"fmt"
	"net"
)

type Credentials struct{ PID, UID, GID int }

func Peer(net.Conn) (Credentials, error) {
	return Credentials{}, fmt.Errorf("peer authentication requires Linux")
}
func UID(c net.Conn) (int, error) { p, err := Peer(c); return p.UID, err }
