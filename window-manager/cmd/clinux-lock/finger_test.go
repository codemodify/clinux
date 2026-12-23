package main

import (
	"bufio"
	"context"
	"net"
	"path/filepath"
	"slices"
	"testing"
)

// The lock asks system-fingerprint (here a stand-in on a socket) for the person's finger:
// one not known is said and waited again; the next that matches unlocks; with no finger
// enrolled it stops at once, saying nothing.
func TestFingerLoop(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "socket")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	answers := make(chan string, 4)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(c).ReadString('\n')
			if line != `{"op":"verify"}`+"\n" {
				t.Errorf("asked %q", line)
			}
			c.Write([]byte(<-answers + "\n"))
			c.Close()
		}
	}()
	var told []string
	unlocked := 0
	answers <- `{"error":"the finger is not known","code":"no-match"}`
	answers <- `{"done":true,"finger":"right-index-finger"}`
	fingerLoop(context.Background(), sock, func(s string) { told = append(told, s) }, func() { unlocked++ })
	if unlocked != 1 || !slices.Contains(told, "That finger is not known: try again") || told[len(told)-1] != "" {
		t.Fatal(unlocked, told)
	}
	told, unlocked = nil, 0
	answers <- `{"error":"no finger is enrolled"}`
	fingerLoop(context.Background(), sock, func(s string) { told = append(told, s) }, func() { unlocked++ })
	if unlocked != 0 || told[len(told)-1] != "" {
		t.Fatal(unlocked, told)
	}
	// No service at all.
	told = nil
	fingerLoop(context.Background(), filepath.Join(t.TempDir(), "none"), func(s string) { told = append(told, s) }, func() { unlocked++ })
	if unlocked != 0 || told[len(told)-1] != "" {
		t.Fatal(unlocked, told)
	}
}
