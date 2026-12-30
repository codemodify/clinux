package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/input"
	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/talk"
)

// shell is our program with the panel, the launcher and the notifications. Windows do
// without it: it is started again when it ends.
type shell struct {
	command  []string // nil if there is to be none
	ended    chan error
	timer    *time.Timer
	begun    time.Time
	failures int
	line     *line
	waiting  []string // asked for while it was not there yet
}

// line is the connection to a program of ours.
type line struct {
	orders chan talk.Order
	news   chan talk.News
	file   *os.File
}

// connect makes a line. The program gets the other end.
func connect() (*line, *os.File, error) {
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	syscall.SetNonblock(pair[0], true)
	ours, theirs := os.NewFile(uintptr(pair[0]), "program"), os.NewFile(uintptr(pair[1]), "display")
	l := &line{orders: make(chan talk.Order, 16), news: make(chan talk.News, 256), file: ours}
	conn := talk.New(ours)
	go func() { // it must never hold up the display
		for n := range l.news {
			if conn.Send(n) != nil {
				break
			}
		}
		for range l.news {
		}
	}()
	go func() {
		defer close(l.orders)
		for {
			var o talk.Order
			if conn.Receive(&o) != nil {
				return
			}
			l.orders <- o
		}
	}()
	return l, theirs, nil
}

// tell says something, unless the program hangs.
func (l *line) tell(n talk.News) {
	if l == nil {
		return
	}
	select {
	case l.news <- n:
	default:
	}
}

func (l *line) close() {
	close(l.news)
	l.file.Close()
}

// hear is where orders come from; nil, which never gives any, without a program.
func (l *line) hear() chan talk.Order {
	if l == nil {
		return nil
	}
	return l.orders
}

// beside is a program of ours: the one next to the display, or the one in PATH.
func beside(program string) string {
	if self, err := os.Executable(); err == nil {
		if path := filepath.Join(filepath.Dir(self), program); exec.Command(path).Err == nil {
			if _, err := os.Stat(path); err == nil {
				return path
			}
		}
	}
	return program
}

// own starts one of our programs, with a connection that others do not get, and a line.
func (d *display) own(command []string, locks bool) (*line, *exec.Cmd, error) {
	socket, err := d.desk.Trusted(locks)
	if err != nil {
		return nil, nil, err
	}
	defer socket.Close()
	l, theirs, err := connect()
	if err != nil {
		return nil, nil, err
	}
	defer theirs.Close()
	c := exec.Command(beside(command[0]), command[1:]...)
	c.Env = append(append(os.Environ(), d.helpers.env...), talk.Env+"=4")
	c.ExtraFiles = []*os.File{socket, theirs}
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		l.close()
		return nil, nil, err
	}
	return l, c, nil
}

func (d *display) startShell() {
	if d.shell.command == nil {
		return
	}
	d.shell.begun = time.Now()
	l, c, err := d.own(d.shell.command, false)
	if err != nil {
		d.shell.ended <- err
		return
	}
	d.shell.line = l
	d.desk.News = true
	for _, what := range d.shell.waiting {
		d.tellState()
		l.tell(talk.News{Do: what})
	}
	d.shell.waiting = nil
	go func() { d.shell.ended <- c.Wait() }()
}

// shellOver starts the shell again: at once the first time, then ever more slowly.
func (d *display) shellOver(err error) {
	s := &d.shell
	if s.line != nil {
		s.line.close()
		s.line = nil
	}
	if time.Since(s.begun) > healthy {
		s.failures = 0
	}
	s.failures++
	log.Printf("the shell has ended: %v", err)
	d.desk.KeysAt(nil)
	d.unshareAll() // the apps it shared with are told by the bus that the portal is gone
	s.timer.Reset(min(time.Duration(s.failures-1)*time.Second, 30*time.Second) + time.Millisecond)
}

// ask has the shell do what a shortcut of its own is for.
func (d *display) ask(what string) {
	switch {
	case what == "lock":
		d.lock()
	case d.shell.line == nil:
		// Apps of the session before, and one shortcut: pressed twice it is not meant twice.
		if !strings.HasPrefix(what, "start ") {
			d.shell.waiting = slices.DeleteFunc(d.shell.waiting, func(w string) bool { return !strings.HasPrefix(w, "start ") })
		}
		d.shell.waiting = append(d.shell.waiting, what)
	default:
		d.tellState()
		d.shell.line.tell(talk.News{Do: what})
	}
}

// tellState tells our programs what has changed about the windows.
func (d *display) tellState() {
	if films := d.desk.Films(); films != d.films {
		d.films, d.desk.News = films, true
	}
	if !d.desk.News {
		return
	}
	d.desk.News = false
	if d.shell.line == nil && d.lockLine == nil {
		return
	}
	s := d.desk.State()
	if d.recording != nil {
		s.Recording = d.recording.path
	}
	d.shell.line.tell(talk.News{State: &s})
	locked := s // the line sends it later: what it was given stays as it is
	locked.Windows = nil
	d.lockLine.tell(talk.News{State: &locked})
}

// obey carries out what the shell wants.
func (d *display) obey(o talk.Order) {
	if o.Peek != nil {
		d.desk.SetPeek(*o.Peek)
	}
	if o.Docked != nil {
		d.desk.SetDocked(o.Docked)
	}
	if o.Strips != nil {
		d.desk.SetStrips(o.Strips)
	}
	if o.Keys != nil {
		d.desk.KeysAt(&image.Point{X: o.Keys.X, Y: o.Keys.Y})
	}
	if o.NoKeys {
		d.desk.KeysAt(nil)
	}
	if d.desk.Report != nil {
		if o.Visit != 0 {
			d.desk.Report(link.Report{Visit: o.Visit})
		}
		if o.Activate != 0 {
			d.desk.Report(link.Report{Wish: &link.Wish{Window: o.Activate, What: "activate", On: true}})
		}
		if o.Minimize != 0 {
			d.desk.Report(link.Report{Wish: &link.Wish{Window: o.Minimize, What: "minimize", On: true}})
		}
		if o.Wish != nil {
			d.desk.Report(link.Report{Wish: o.Wish})
		}
		if o.Key != "" && !d.desk.Locked() {
			d.desk.Report(link.Report{Key: o.Key})
		}
	}
	if p := o.Press; p != nil && p.Code < 0x300 {
		d.key(input.Event{Kind: input.Key, Time: uint32(now() / 1000), Code: p.Code, Pressed: p.Down})
	}
	if o.End != 0 {
		d.desk.EndWindow(o.End)
	}
	if o.Close != 0 {
		d.desk.CloseWindow(o.Close)
	}
	if o.Language != nil {
		d.desk.UseLanguage(*o.Language)
	}
	if len(o.Run) > 0 {
		d.start(o.Run, nil)
	}
	if o.Copy != nil {
		d.desk.Copy(*o.Copy)
	}
	if o.Picture != nil {
		d.take(*o.Picture)
	}
	if o.Share != nil {
		d.shareScreen(*o.Share)
	}
	if o.Unshare != 0 {
		d.unshare(o.Unshare, false)
	}
	if o.Record != nil {
		d.record(*o.Record)
	}
	if o.StopRecording {
		d.stopRecording()
	}
	if o.Lock {
		d.lock()
	}
	if o.Leave {
		d.quit = true
	}
}

// take takes a picture of what is on the screens, and tells the shell when it is there.
func (d *display) take(p talk.Picture) {
	line := d.shell.line
	img, err := d.desk.Picture(p.Window, p.Area, p.Screen)
	go func() {
		var picture []byte
		if err == nil {
			picture, err = save(p.File, img)
		}
		s := talk.Saved{Path: p.File}
		if err != nil {
			s = talk.Saved{Error: err.Error()}
		}
		d.saved <- func() {
			if picture != nil {
				d.desk.CopyPicture(picture) // to paste at once, as on other desktops
			}
			if line == d.shell.line {
				line.tell(talk.News{Picture: &s})
			}
		}
	}()
}

func save(path string, img image.Image) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("a picture needs a place to go")
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, img); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	if _, err = f.Write(picture.Bytes()); err == nil {
		err = f.Close()
	} else {
		f.Close()
	}
	if err != nil {
		os.Remove(path)
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return picture.Bytes(), nil
}
