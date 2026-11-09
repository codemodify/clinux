package rpc

import (
	"github.com/codemodify/codalinux/core/system-config/internal/peercred"
	"github.com/codemodify/codalinux/core/system-config/internal/protocol"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPeerIdentityAndRequestLimits(t *testing.T) {
	identities := make(chan peercred.Credentials, 1)
	s := &Server{Socket: t.TempDir() + "/rpc.sock", MaxRequestBytes: 128, ReadTimeout: 50 * time.Millisecond, HandlePeer: func(p peercred.Credentials, _ protocol.Request) protocol.Response {
		identities <- p
		return protocol.Response{OK: true}
	}}
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	go s.Serve()
	c, err := Dial(s.Socket)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Call(protocol.Request{Op: "test"}); err != nil {
		t.Fatal(err)
	}
	c.Close()
	p := <-identities
	if p.UID != os.Getuid() || p.GID != os.Getgid() || p.PID != os.Getpid() {
		t.Fatalf("wrong peer identity: %+v", p)
	}
	for _, payload := range []string{"", strings.Repeat("x", 129) + "\n"} {
		conn, err := net.Dial("unix", s.Socket)
		if err != nil {
			t.Fatal(err)
		}
		conn.SetDeadline(time.Now().Add(time.Second))
		if payload != "" {
			conn.Write([]byte(payload))
		}
		b := make([]byte, 1)
		if _, err = conn.Read(b); err == nil {
			t.Fatal("oversized/idle request not closed")
		}
		conn.Close()
	}
	select {
	case <-identities:
		t.Fatal("invalid request reached handler")
	default:
	}
}
