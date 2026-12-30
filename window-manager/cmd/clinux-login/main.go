// clinux-login logs people in to the desktop, in the place of greetd. It runs as root
// on one console: it starts the login screen as the greeter user, which asks who you
// are and checks your password through this service, and when the login screen ends,
// it starts your session and waits for it, then shows the login screen again.
//
// The login screen talks with it as with greetd, over the socket named in GREETD_SOCK
// (lengths and JSON: create_session, post_auth_message_response, start_session,
// cancel_session), so a greeter written for greetd works too.
//
// Each session, the login screen's too, is one worker: this program again, run with
// "worker", which speaks with PAM, opens the session as logind wants, starts the
// session's program as its person and closes the session after.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	userService    = "clinux-login"         // pam.d for people
	greeterService = "clinux-login-greeter" // pam.d for the login screen
	greeterUser    = "greeter"
	socketDir      = "/run/clinux-login"
	autoService    = "clinux-login-automatic" // pam.d for the one signed in by itself
	automaticFile  = "/etc/clinux-login/automatic"
	sessionProgram = "clinux-session"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "worker" {
		if err := worker(); err != nil {
			fmt.Fprintln(os.Stderr, "clinux-login worker:", err)
			os.Exit(1)
		}
		return
	}
	vt := flag.Int("vt", 7, "the console the login screen and the sessions are on")
	greeter := flag.String("greeter", "systemd-cat --identifier=clinux-login clinux-display -login", "the login screen's program")
	flag.Parse()
	log.SetFlags(0)
	if err := serve(*vt, splitWords(*greeter)); err != nil {
		log.Fatal("clinux-login: ", err)
	}
}

func splitWords(s string) []string {
	var out []string
	word := ""
	for _, r := range s {
		if r == ' ' {
			if word != "" {
				out = append(out, word)
			}
			word = ""
			continue
		}
		word += string(r)
	}
	if word != "" {
		out = append(out, word)
	}
	return out
}

// serve shows the login screen and the sessions it starts, one after the other, for ever.
func serve(vt int, greeter []string) error {
	g, err := user.Lookup(greeterUser)
	if err != nil {
		return err
	}
	uid, _ := strconv.Atoi(g.Uid)
	gid, _ := strconv.Atoi(g.Gid)
	if err := os.MkdirAll(socketDir, 0o755); err != nil {
		return err
	}
	if err := activate(vt); err != nil {
		log.Printf("clinux-login: console %d: %v", vt, err)
	}
	if who := automatic(automaticFile, socketDir+"/automatic-done"); who != "" {
		if err := signIn(who, vt); err != nil {
			log.Printf("clinux-login: signing %s in by itself: %v", who, err)
		}
	}
	var failed failures
	for {
		if err := activate(vt); err != nil {
			log.Printf("clinux-login: console %d: %v", vt, err)
		}
		began := time.Now()
		next, err := loginScreen(vt, greeter, uid, gid)
		if failed.ended(time.Since(began), next != nil, err) {
			giveUp()
		}
		if err == nil && next == nil && time.Since(began) < quickEnd {
			log.Printf("clinux-login: the login screen ended after %v", time.Since(began).Round(time.Millisecond))
			time.Sleep(time.Second)
		}
		if err != nil {
			log.Printf("clinux-login: the login screen: %v", err)
			time.Sleep(time.Second)
			continue
		}
		if next != nil {
			if err := next.begin(); err != nil {
				log.Printf("clinux-login: the session: %v", err)
			}
			next.wait()
		}
	}
}

// automatic is the person to sign in by itself, the first time after the machine
// started: done, in /run, says it was. A restart of the service, or a logout, shows the
// login screen.
func automatic(file, done string) string {
	b, err := os.ReadFile(file)
	who := strings.TrimSpace(string(b))
	if err != nil || who == "" {
		return ""
	}
	if f, err := os.OpenFile(done, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err != nil {
		return ""
	} else {
		f.Close()
	}
	return who
}

// signIn runs a session for a person with no password, through its own pam.d service,
// and waits until it ends.
func signIn(who string, vt int) error {
	s, err := spawn(who, autoService, "user", vt)
	if err != nil {
		return err
	}
	if n, err := s.next(); err != nil || !n.Ready {
		s.stop()
		return fmt.Errorf("refused: %v %s", err, n.Refused)
	}
	s.start = []string{sessionProgram}
	if err := s.begin(); err != nil {
		return err
	}
	s.wait()
	return nil
}

// activate brings a console to the front, VT_ACTIVATE and VT_WAITACTIVE.
func activate(vt int) error {
	f, err := os.OpenFile("/dev/tty0", os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	for _, request := range []uintptr{0x5606, 0x5607} {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), request, uintptr(vt)); e != 0 {
			return e
		}
	}
	return nil
}

// loginScreen runs the login screen until it ends, and gives the session it chose to
// start, if any.
func loginScreen(vt int, greeter []string, uid, gid int) (*session, error) {
	path := fmt.Sprintf("%s/greeter-%d.sock", socketDir, os.Getpid())
	os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	defer os.Remove(path)
	defer l.Close()
	if err := errors.Join(os.Chown(path, uid, gid), os.Chmod(path, 0o600)); err != nil {
		return nil, err
	}
	screen, err := spawn(greeterUser, greeterService, "greeter", vt)
	if err != nil {
		return nil, err
	}
	if n, err := screen.next(); err != nil || !n.Ready {
		screen.stop()
		return nil, fmt.Errorf("the greeter user is refused: %v %s", err, n.Refused)
	}
	screen.start = greeter
	screen.env = []string{"GREETD_SOCK=" + path}
	if err := screen.begin(); err != nil {
		return nil, err
	}

	var mu sync.Mutex
	var chosen *session
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				// Only the login screen's user may log people in.
				if who, err := peerUID(c); err != nil || who != uid {
					return
				}
				talk(c, vt, func(s *session) {
					mu.Lock()
					defer mu.Unlock()
					if chosen != nil && chosen != s {
						chosen.stop()
					}
					chosen = s
				})
			}()
		}
	}()
	screen.wait()
	l.Close()
	mu.Lock()
	defer mu.Unlock()
	return chosen, nil
}

func peerUID(c net.Conn) (int, error) {
	u, ok := c.(*net.UnixConn)
	if !ok {
		return -1, errors.New("not a local socket")
	}
	raw, err := u.SyscallConn()
	if err != nil {
		return -1, err
	}
	var cred *syscall.Ucred
	var credErr error
	err = raw.Control(func(fd uintptr) {
		cred, credErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	if err = errors.Join(err, credErr); err != nil {
		return -1, err
	}
	return int(cred.Uid), nil
}

// session is one worker and the program it runs.
type session struct {
	cmd   *exec.Cmd
	conn  *os.File
	in    *bufio.Scanner
	out   *json.Encoder
	start []string
	env   []string
	done  chan struct{}
}

// spawn starts a worker for a person; it first checks who they are. Tests replace it.
var spawn = newSession

func newSession(name, service, class string, vt int) (*session, error) {
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	mine, theirs := os.NewFile(uintptr(pair[0]), "worker"), os.NewFile(uintptr(pair[1]), "service")
	defer theirs.Close()
	self, err := os.Executable()
	if err != nil {
		mine.Close()
		return nil, err
	}
	c := exec.Command(self, "worker")
	c.Stdout, c.Stderr, c.ExtraFiles = os.Stderr, os.Stderr, []*os.File{theirs}
	if err := c.Start(); err != nil {
		mine.Close()
		return nil, err
	}
	s := &session{cmd: c, conn: mine, in: bufio.NewScanner(mine), out: json.NewEncoder(mine), done: make(chan struct{})}
	s.in.Buffer(make([]byte, 64<<10), 1<<20)
	go func() { c.Wait(); mine.Close(); close(s.done) }()
	if err := s.out.Encode(order{User: name, Service: service, Class: class, VT: vt}); err != nil {
		s.stop()
		return nil, err
	}
	return s, nil
}

// next is the worker's next word.
func (s *session) next() (news, error) {
	var n news
	if !s.in.Scan() {
		return n, errors.New("the worker ended")
	}
	return n, json.Unmarshal(s.in.Bytes(), &n)
}

func (s *session) answer(a []byte, cancel bool) error {
	err := s.out.Encode(order{Answer: a, Cancel: cancel})
	clear(a)
	return err
}

// begin starts the session's program.
func (s *session) begin() error {
	if len(s.start) == 0 {
		s.stop()
		return errors.New("nothing to start")
	}
	return s.out.Encode(order{Start: s.start, Env: s.env})
}

// wait waits until the worker has ended, the session closed.
func (s *session) wait() { <-s.done }

// stop ends a worker that has not started a session.
func (s *session) stop() {
	s.conn.Close()
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		if s.cmd != nil {
			s.cmd.Process.Kill()
		}
		<-s.done
	}
}

// What greetd's greeters send, and the answers.
type request struct {
	Type     string   `json:"type"`
	Username string   `json:"username,omitempty"`
	Response *string  `json:"response,omitempty"`
	Cmd      []string `json:"cmd,omitempty"`
	Env      []string `json:"env,omitempty"`
}

type response struct {
	Type        string `json:"type"`
	ErrorType   string `json:"error_type,omitempty"`
	Description string `json:"description,omitempty"`
	MessageType string `json:"auth_message_type,omitempty"`
	Message     string `json:"auth_message,omitempty"`
}

// talk answers one connection of the login screen, as greetd does. chose is told of
// the session that is to start when the login screen ends.
func talk(c io.ReadWriter, vt int, chose func(*session)) {
	var s *session // the person being logged in
	var started bool
	defer func() {
		if s != nil && !started {
			s.stop()
		}
	}()
	// relay passes the worker's words on until it asks something, is ready or refuses.
	relay := func() response {
		for {
			n, err := s.next()
			switch {
			case err != nil:
				s = nil
				return response{Type: "error", ErrorType: "error", Description: err.Error()}
			case n.Ask != "":
				kind := "visible"
				if n.Hidden {
					kind = "secret"
				}
				return response{Type: "auth_message", MessageType: kind, Message: n.Ask}
			case n.Tell != "":
				kind := "info"
				if n.Problem {
					kind = "error"
				}
				return response{Type: "auth_message", MessageType: kind, Message: n.Tell}
			case n.Ready:
				return response{Type: "success"}
			case n.Refused != "":
				s.stop()
				s = nil
				kind := "error"
				if n.Wrong {
					kind = "auth_error"
				}
				return response{Type: "error", ErrorType: kind, Description: n.Refused}
			}
		}
	}
	pendingInfo := false // the last message was only information, which needs no answer
	for {
		r, err := readMessage(c)
		if err != nil {
			return
		}
		var a response
		switch r.Type {
		case "create_session":
			if s != nil {
				a = response{Type: "error", ErrorType: "error", Description: "a session is already being made"}
				break
			}
			if s, err = spawn(r.Username, userService, "user", vt); err != nil {
				s, a = nil, response{Type: "error", ErrorType: "error", Description: err.Error()}
				break
			}
			a = relay()
		case "post_auth_message_response":
			if s == nil {
				a = response{Type: "error", ErrorType: "error", Description: "no session is being made"}
				break
			}
			if !pendingInfo {
				var answer []byte
				if r.Response != nil {
					answer = []byte(*r.Response)
				}
				if err := s.answer(answer, r.Response == nil); err != nil {
					a = response{Type: "error", ErrorType: "error", Description: err.Error()}
					break
				}
			}
			a = relay()
		case "start_session":
			if s == nil || len(r.Cmd) == 0 {
				a = response{Type: "error", ErrorType: "error", Description: "no session is ready"}
				break
			}
			s.start, s.env, started = r.Cmd, r.Env, true
			chose(s)
			a = response{Type: "success"}
		case "cancel_session":
			if s != nil && !started {
				s.stop()
			}
			s, started = nil, false
			a = response{Type: "success"}
		default:
			a = response{Type: "error", ErrorType: "error", Description: "unknown request " + r.Type}
		}
		pendingInfo = a.Type == "auth_message" && (a.MessageType == "info" || a.MessageType == "error")
		if writeMessage(c, a) != nil {
			return
		}
	}
}
