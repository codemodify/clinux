package main

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"slices"
	"syscall"
	"testing"
)

// fakeWorker stands for PAM: it asks for a password, says something, and lets "ann"
// in with "1".
func fakeWorker(t *testing.T, started chan<- order) func(name, service, class string, vt int) (*session, error) {
	return func(name, service, class string, vt int) (*session, error) {
		pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
		if err != nil {
			return nil, err
		}
		mine, theirs := os.NewFile(uintptr(pair[0]), "worker"), os.NewFile(uintptr(pair[1]), "service")
		s := &session{conn: mine, in: bufio.NewScanner(mine), out: json.NewEncoder(mine), done: make(chan struct{})}
		go func() {
			defer close(s.done)
			defer theirs.Close()
			l := link{in: bufio.NewScanner(theirs), out: json.NewEncoder(theirs)}
			first, err := l.read()
			if err != nil || first.Service != userService || first.Class != "user" || first.VT != 7 {
				t.Errorf("first order %+v, %v", first, err)
				return
			}
			l.send(news{Tell: "Welcome."})
			l.send(news{Ask: "Password:", Hidden: true})
			o, err := l.read()
			if err != nil || o.Cancel {
				return
			}
			if first.User != "ann" || string(o.Answer) != "1" {
				l.send(news{Refused: "Authentication failure", Wrong: true})
				return
			}
			l.send(news{Ready: true})
			if o, err = l.read(); err == nil {
				started <- o
			}
		}()
		return s, s.out.Encode(order{User: name, Service: service, Class: class, VT: vt})
	}
}

func exchange(t *testing.T, c net.Conn, q map[string]any) response {
	t.Helper()
	data, _ := json.Marshal(q)
	frame := append([]byte{0, 0, 0, 0}, data...)
	putLength(frame, len(data))
	if _, err := c.Write(frame); err != nil {
		t.Fatal(err)
	}
	var size [4]byte
	if _, err := c.Read(size[:]); err != nil {
		t.Fatal(err)
	}
	in := make([]byte, length(size[:]))
	if _, err := c.Read(in); err != nil {
		t.Fatal(err)
	}
	var a response
	if err := json.Unmarshal(in, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

// A greeter written for greetd logs somebody in: a wrong password first, then the
// right one, then the session is chosen to start.
func TestGreetd(t *testing.T) {
	started := make(chan order, 1)
	spawn = fakeWorker(t, started)
	defer func() { spawn = newSession }()
	here, there := net.Pipe()
	var chosen *session
	go talk(there, 7, func(s *session) { chosen = s })
	defer here.Close()

	steps := []struct {
		send map[string]any
		want response
	}{
		{map[string]any{"type": "create_session", "username": "ann"}, response{Type: "auth_message", MessageType: "info", Message: "Welcome."}},
		{map[string]any{"type": "post_auth_message_response"}, response{Type: "auth_message", MessageType: "secret", Message: "Password:"}},
		{map[string]any{"type": "post_auth_message_response", "response": "2"}, response{Type: "error", ErrorType: "auth_error", Description: "Authentication failure"}},
		{map[string]any{"type": "cancel_session"}, response{Type: "success"}},
		{map[string]any{"type": "create_session", "username": "ann"}, response{Type: "auth_message", MessageType: "info", Message: "Welcome."}},
		{map[string]any{"type": "post_auth_message_response"}, response{Type: "auth_message", MessageType: "secret", Message: "Password:"}},
		{map[string]any{"type": "post_auth_message_response", "response": "1"}, response{Type: "success"}},
		{map[string]any{"type": "start_session", "cmd": []string{"clinux-session"}, "env": []string{"A=b"}}, response{Type: "success"}},
	}
	for i, step := range steps {
		if got := exchange(t, here, step.send); got != step.want {
			t.Fatalf("step %d: %+v, want %+v", i, got, step.want)
		}
	}
	if chosen == nil {
		t.Fatal("no session chosen")
	}
	if err := chosen.begin(); err != nil {
		t.Fatal(err)
	}
	o := <-started
	if !slices.Equal(o.Start, []string{"clinux-session"}) || !slices.Equal(o.Env, []string{"A=b"}) {
		t.Fatalf("started %+v", o)
	}
}

func TestSplitWords(t *testing.T) {
	if got := splitWords("  systemd-cat --identifier=clinux-login  clinux-display -login "); !slices.Equal(got, []string{"systemd-cat", "--identifier=clinux-login", "clinux-display", "-login"}) {
		t.Fatal(got)
	}
}

func putLength(frame []byte, n int) { copy(frame, nativeLength(n)) }

func length(b []byte) int { return int(nativeUint32(b)) }

// The person named is signed in by itself once; after that, the login screen shows.
func TestAutomatic(t *testing.T) {
	dir := t.TempDir()
	file, done := dir+"/automatic", dir+"/done"
	if automatic(file, done) != "" {
		t.Fatal("signed in with no file")
	}
	os.WriteFile(file, []byte("ann\n"), 0o644)
	if who := automatic(file, done); who != "ann" {
		t.Fatalf("%q", who)
	}
	if who := automatic(file, done); who != "" {
		t.Fatalf("signed %q in twice", who)
	}
}
