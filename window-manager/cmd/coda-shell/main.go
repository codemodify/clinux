// Command coda-shell is what is on the screens besides windows: the panel, the launcher,
// the notifications, the quick settings. coda-display starts it, and starts it again
// should it end; nothing of the apps is in it. Its other uses talk to the one that runs.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/codalinux/window-manager/internal/own"
	"github.com/codemodify/codalinux/window-manager/internal/talk"
	ui "goframework.io/desktop-ui"
	_ "goframework.io/desktop-ui-platform-freedesktop"
	_ "goframework.io/desktop-ui-platform-wayland"
	_ "goframework.io/desktop-ui-themes-desktop"
	"goframework.io/desktop-ui/platform"
)

const usage = `Usage: coda-shell COMMAND

The shell is started by coda-display. These talk to the one that runs:

  coda-shell state       what it knows, as JSON
  coda-shell open NAME   launcher, clipboard, quick, notices, keys or leave
  coda-shell choose      ask which of the lines given is to be shared, and print it
  coda-shell key NAME    do what a shortcut does, as if it was pressed: "Super+t"
  coda-shell watch       the state as JSON, one line each time it changes

The portal runs this for an app's file dialog:

  coda-shell pick        a file dialog for what is given as JSON, and the paths chosen`

func main() {
	log.SetFlags(0)
	log.SetPrefix("coda-shell: ")
	var err error
	switch args := os.Args[1:]; {
	case len(args) == 0:
		err = run()
	case args[0] == "state" && len(args) == 1:
		var a answer
		if a, err = ask(request{Do: "state"}); err == nil {
			os.Stdout.Write(append(a.State, '\n'))
		}
	case args[0] == "open" && len(args) == 2:
		_, err = ask(request{Do: "open", Name: args[1]})
	case args[0] == "key" && len(args) == 2:
		_, err = ask(request{Do: "key", Name: args[1]})
	case args[0] == "pick" && len(args) == 1:
		err = choosePick()
	case args[0] == "watch" && len(args) == 1:
		err = watch()
	case args[0] == "choose" && len(args) == 1:
		var in []byte
		if in, err = io.ReadAll(io.LimitReader(os.Stdin, 1<<20)); err != nil {
			break
		}
		var a answer
		a, err = ask(request{Do: "choose", Lines: strings.Split(strings.TrimSpace(string(in)), "\n")})
		if err == nil && a.Line == "" {
			os.Exit(1)
		}
		if err == nil {
			fmt.Println(a.Line)
		}
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func run() error {
	if err := own.Connect(); err != nil {
		return err
	}
	conn, err := talk.Dial()
	if err != nil {
		return err
	}
	app := ui.New(ui.Options{AppID: "coda-shell"})
	s := newShell(app, func(o talk.Order) {
		if err := conn.Send(o); err != nil {
			app.Quit()
		}
	})
	// The shell goes on when there is no screen for a while, and its windows with it.
	if _, err := app.NewWindow(platform.WindowOptions{Title: "shell", Width: 1, Height: 1, Hidden: true}); err != nil {
		return err
	}
	own.Let()
	go func() {
		for {
			var n talk.News
			if conn.Receive(&n) != nil { // the display has ended
				os.Exit(0)
			}
			app.Post(func() { s.hear(n) })
		}
	}()
	s.refresh = func() { go s.findApps(false) }
	go s.machine.watch()
	go s.connectBus()
	go func() {
		s.findApps(true)
		for range time.Tick(10 * time.Minute) {
			s.findApps(true)
		}
	}()
	if err := s.serve(); err != nil {
		log.Printf("coda-shell open and choose do not work: %v", err)
	}
	return app.Run()
}

// request comes from another coda-shell.
type request struct {
	Do    string
	Name  string   `json:",omitempty"`
	Lines []string `json:",omitempty"`
}

type answer struct {
	State json.RawMessage `json:",omitempty"`
	Line  string          `json:",omitempty"`
	Error string          `json:",omitempty"`
}

func socket() string { return filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "coda-shell") }

func ask(r request) (answer, error) {
	var a answer
	c, err := net.Dial("unix", socket())
	if err != nil {
		return a, err
	}
	defer c.Close()
	if err := json.NewEncoder(c).Encode(r); err != nil {
		return a, err
	}
	if err := json.NewDecoder(c).Decode(&a); err != nil {
		return a, errors.New("no answer from the shell")
	}
	if a.Error != "" {
		return a, errors.New(a.Error)
	}
	return a, nil
}

// watch prints the state each time the shell hears of a change, until it stops.
func watch() error {
	c, err := net.Dial("unix", socket())
	if err != nil {
		return err
	}
	defer c.Close()
	if err := json.NewEncoder(c).Encode(request{Do: "watch"}); err != nil {
		return err
	}
	in := json.NewDecoder(c)
	for {
		var a answer
		if err := in.Decode(&a); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if a.Error != "" {
			return errors.New(a.Error)
		}
		if _, err := os.Stdout.Write(append(a.State, '\n')); err != nil {
			return nil
		}
	}
}

// serve answers other coda-shells.
func (s *shell) serve() error {
	os.Remove(socket())
	l, err := net.Listen("unix", socket())
	if err != nil {
		return err
	}
	if err := os.Chmod(socket(), 0o600); err != nil {
		return err
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var r request
				if json.NewDecoder(io.LimitReader(c, 2<<20)).Decode(&r) != nil {
					return
				}
				if r.Do == "watch" {
					s.watch(c)
					return
				}
				got := make(chan answer, 1)
				s.app.Post(func() { s.reply(r, func(a answer) { got <- a }) })
				json.NewEncoder(c).Encode(<-got)
			}()
		}
	}()
	return nil
}

func (s *shell) reply(r request, say func(answer)) {
	switch r.Do {
	case "state":
		data, err := json.Marshal(s.about())
		if err != nil {
			say(answer{Error: err.Error()})
			return
		}
		say(answer{State: data})
	case "open":
		if !s.do(r.Name) {
			say(answer{Error: "there is no " + r.Name})
			return
		}
		say(answer{})
	case "key":
		if s.state.Locked {
			say(answer{Error: "the screen is locked"})
			return
		}
		s.send(talk.Order{Key: r.Name})
		say(answer{})
	case "choose":
		say(answer{Line: s.pick(slices.DeleteFunc(r.Lines, func(l string) bool { return l == "" }))})
	default:
		say(answer{Error: "not understood"})
	}
}

// watch sends the state to c now and after each change, until c goes away. A watcher
// that reads slowly misses states in between, never the last one.
func (s *shell) watch(c net.Conn) {
	news := make(chan []byte, 1)
	s.app.Post(func() {
		s.watchers = append(s.watchers, news)
		s.tellWatchers()
	})
	defer s.app.Post(func() {
		for i, w := range s.watchers {
			if w == news {
				s.watchers = append(s.watchers[:i], s.watchers[i+1:]...)
				break
			}
		}
	})
	gone := make(chan struct{})
	go func() { io.Copy(io.Discard, c); close(gone) }()
	out := json.NewEncoder(c)
	for {
		select {
		case data := <-news:
			if out.Encode(answer{State: data}) != nil {
				return
			}
		case <-gone:
			return
		}
	}
}

// tellWatchers gives each watcher the state as it is now.
func (s *shell) tellWatchers() {
	if len(s.watchers) == 0 {
		return
	}
	data, err := json.Marshal(s.about())
	if err != nil {
		return
	}
	for _, w := range s.watchers {
		select {
		case <-w: // an older one not read yet
		default:
		}
		select {
		case w <- data:
		default:
		}
	}
}

// about is the state for people and for tests.
func (s *shell) about() any {
	type told struct{ App, Title, Body string }
	a := struct {
		talk.State
		Panels        int
		Open          string
		Machine       status
		Notifications []told
		Tray          []string
		Apps          int
	}{State: s.state, Panels: len(s.panels), Machine: s.status, Apps: len(s.apps)}
	if s.card != nil {
		a.Open = s.card.name
	}
	for _, n := range s.notices {
		a.Notifications = append(a.Notifications, told{n.app, n.title, n.body})
	}
	if s.tray != nil {
		for _, i := range s.tray.items {
			a.Tray = append(a.Tray, i.is.title)
		}
	}
	return a
}
