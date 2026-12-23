package applet

import (
	"encoding/json"
	"io"
	"log"
	"os"
	"os/exec"
	"sync"
	"time"
)

// Running is an applet kept running: started again when it ends, a little later each
// time it ends soon after it started.
type Running struct {
	m    Manifest
	show func(Look)

	mu   sync.Mutex
	in   io.WriteCloser
	cmd  *exec.Cmd
	done chan struct{}
}

// How long an applet waits before it is started again, at first and at most, and how
// long it must have run for the wait to start over.
var (
	firstWait = time.Second
	longWait  = time.Minute
	ranWell   = time.Minute
)

// Keep starts an applet and keeps it running until Stop. show is called with each look,
// from another goroutine, and with an empty, hidden one when it ends.
func Keep(m Manifest, show func(Look)) *Running {
	r := &Running{m: m, show: show, done: make(chan struct{})}
	go r.keep()
	return r
}

func (r *Running) keep() {
	wait := firstWait
	for {
		began := time.Now()
		err := r.once()
		r.show(Look{Hidden: true})
		if time.Since(began) > ranWell {
			wait = firstWait
		}
		log.Printf("the applet %s ended: %v; again in %s", r.m.Name, err, wait)
		select {
		case <-r.done:
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, longWait)
	}
}

func (r *Running) once() error {
	start := r.m.Start()
	c := exec.Command(start[0], start[1:]...)
	c.Stderr = os.Stderr
	orphanless(c)
	c.Env = append(os.Environ(), "CLINUX_APPLET="+r.m.Name)
	in, err := c.StdinPipe()
	if err != nil {
		return err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	r.mu.Lock()
	select {
	case <-r.done:
		r.mu.Unlock()
		return nil
	default:
	}
	if err := c.Start(); err != nil {
		r.mu.Unlock()
		return err
	}
	r.in, r.cmd = in, c
	r.mu.Unlock()
	Read(out, r.show)
	err = c.Wait()
	r.mu.Lock()
	r.in, r.cmd = nil, nil
	r.mu.Unlock()
	return err
}

// Send tells the applet what the person did; it is lost if the applet is not running.
func (r *Running) Send(e Event) {
	r.mu.Lock()
	in := r.in
	r.mu.Unlock()
	if in == nil {
		return
	}
	line, _ := json.Marshal(e)
	go in.Write(append(line, '\n')) // an applet that does not read must not hold the shell
}

// Stop ends the applet, and does not start it again.
func (r *Running) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	select {
	case <-r.done:
		return
	default:
	}
	close(r.done)
	if r.cmd != nil {
		r.in.Close()
		r.cmd.Process.Signal(os.Interrupt)
		c := r.cmd
		time.AfterFunc(5*time.Second, func() { c.Process.Kill() })
	}
}
