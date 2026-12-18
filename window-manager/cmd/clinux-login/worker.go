package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"syscall"
)

// A worker is one process of this program for each session: it speaks with PAM for
// one person, opens the session, starts its program as that person, and closes the
// session when the program ends. It talks with the service over its file 3, a line of
// JSON at a time.

// order is the service's word to a worker.
type order struct {
	// The first: whom to log in, with which service of pam.d.
	User    string `json:"user,omitempty"`
	Service string `json:"service,omitempty"`
	Class   string `json:"class,omitempty"` // user or greeter, for logind
	VT      int    `json:"vt,omitempty"`
	// An answer to a question.
	Answer []byte `json:"answer,omitempty"`
	Cancel bool   `json:"cancel,omitempty"`
	// Start the session with this program, and these more variables.
	Start []string `json:"start,omitempty"`
	Env   []string `json:"env,omitempty"`
}

// news is a worker's word to the service.
type news struct {
	Ask     string `json:"ask,omitempty"`
	Hidden  bool   `json:"hidden,omitempty"`
	Tell    string `json:"tell,omitempty"`
	Problem bool   `json:"problem,omitempty"`
	// Recognised: the session may start.
	Ready bool `json:"ready,omitempty"`
	// Refused, and why; Wrong when it was the password.
	Refused string `json:"refused,omitempty"`
	Wrong   bool   `json:"wrong,omitempty"`
	// The program of the session ended.
	Ended bool `json:"ended,omitempty"`
}

type link struct {
	in  *bufio.Scanner
	out *json.Encoder
}

func (l link) send(n news) error { return l.out.Encode(n) }

func (l link) read() (order, error) {
	var o order
	if !l.in.Scan() {
		if err := l.in.Err(); err != nil {
			return o, err
		}
		return o, io.EOF
	}
	return o, json.Unmarshal(l.in.Bytes(), &o)
}

// worker runs one session to its end.
func worker() error {
	f := os.NewFile(3, "service")
	in := bufio.NewScanner(f)
	in.Buffer(make([]byte, 64<<10), 1<<20)
	l := link{in: in, out: json.NewEncoder(f)}
	first, err := l.read()
	if err != nil {
		return err
	}
	who, err := user.Lookup(first.User)
	if err != nil {
		l.send(news{Refused: "there is nobody called " + first.User, Wrong: true})
		return err
	}
	ask := func(text string, hidden bool) ([]byte, bool) {
		if l.send(news{Ask: text, Hidden: hidden}) != nil {
			return nil, false
		}
		o, err := l.read()
		if err != nil || o.Cancel {
			return nil, false
		}
		return o.Answer, true
	}
	tell := func(text string, problem bool) { l.send(news{Tell: text, Problem: problem}) }
	p, err := startPAM(first.Service, first.User, ask, tell)
	if err != nil {
		l.send(news{Refused: err.Error()})
		return err
	}
	tty := "tty" + strconv.Itoa(first.VT)
	err = p.setTTY(tty)
	for _, v := range [][2]string{{"XDG_SEAT", "seat0"}, {"XDG_VTNR", strconv.Itoa(first.VT)},
		{"XDG_SESSION_CLASS", first.Class}, {"XDG_SESSION_TYPE", "wayland"}} {
		if err == nil {
			err = p.putenv(v[0], v[1])
		}
	}
	if err == nil {
		if err = p.do("pam_authenticate", 0); err == nil {
			err = p.do("pam_acct_mgmt", 0)
		}
		if err != nil {
			l.send(news{Refused: err.Error(), Wrong: true})
			p.end(err)
			return nil
		}
	}
	if err != nil {
		l.send(news{Refused: err.Error()})
		p.end(err)
		return err
	}
	if err = l.send(news{Ready: true}); err != nil {
		p.end(err)
		return err
	}
	o, err := l.read()
	if err != nil || len(o.Start) == 0 {
		p.end(errors.New("not started"))
		return nil
	}
	err = p.do("pam_setcred", pamEstablishCred)
	if err == nil {
		if err = p.do("pam_open_session", 0); err != nil {
			p.do("pam_setcred", pamDeleteCred)
		}
	}
	if err != nil {
		l.send(news{Refused: err.Error()})
		p.end(err)
		return err
	}
	err = run(who, tty, o.Start, append(p.env(), o.Env...))
	l.send(news{Ended: true})
	closed := p.do("pam_close_session", 0)
	p.do("pam_setcred", pamDeleteCred)
	p.end(closed)
	return err
}

// run starts the program of a session as its person, in a session of its own with
// the terminal, and waits for it.
func run(who *user.User, tty string, command, env []string) error {
	uid, _ := strconv.Atoi(who.Uid)
	gid, _ := strconv.Atoi(who.Gid)
	groups, err := memberOf(who.Username, gid)
	if err != nil {
		return err
	}
	shell := loginShell(who.Username)
	term, err := os.OpenFile("/dev/"+tty, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer term.Close()
	c := exec.Command(command[0], command[1:]...)
	c.Dir = who.HomeDir
	c.Env = append([]string{"HOME=" + who.HomeDir, "USER=" + who.Username, "LOGNAME=" + who.Username,
		"SHELL=" + shell, "PATH=/usr/local/sbin:/usr/local/bin:/usr/bin"}, env...)
	c.Stdin, c.Stdout, c.Stderr = term, os.Stderr, os.Stderr
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0,
		Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: groups}}
	if err := c.Run(); err != nil {
		var ended *exec.ExitError
		if !errors.As(err, &ended) {
			return fmt.Errorf("%s does not start: %w", command[0], err)
		}
	}
	return nil
}

// memberOf are the groups a person is in, as /etc/group says, and their own.
func memberOf(name string, gid int) ([]uint32, error) {
	data, err := os.ReadFile("/etc/group")
	if err != nil {
		return nil, err
	}
	groups := []uint32{uint32(gid)}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(line, ":")
		if len(f) != 4 {
			continue
		}
		for _, m := range strings.Split(f[3], ",") {
			if m == name {
				if id, err := strconv.Atoi(f[2]); err == nil && id != gid {
					groups = append(groups, uint32(id))
				}
			}
		}
	}
	return groups, nil
}

func loginShell(name string) string {
	data, _ := os.ReadFile("/etc/passwd")
	for _, line := range strings.Split(string(data), "\n") {
		if f := strings.Split(line, ":"); len(f) == 7 && f[0] == name && f[6] != "" {
			return f[6]
		}
	}
	return "/bin/sh"
}
