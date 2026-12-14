package main

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// helpers are programs that the display starts itself, each with a connection of its own.
// Through it they may do what no other app can: read the keys, or film the screen.
type helpers struct {
	env     []string
	sockets chan chan *os.File // asks the loop for a connection
}

// The portal's part for sharing the screen. Apps talk to the portal, which asks the person.
var portalProgram = []string{"/usr/lib/xdg-desktop-portal-wlr", "--config=/usr/share/codalinux/portal.conf"}

// keep runs a helper until ctx ends, again if it crashes. Without the program there is
// none.
func (h *helpers) keep(ctx context.Context, what string, command []string, env ...string) {
	for failures := 0; ctx.Err() == nil; {
		begun := time.Now()
		err := h.run(ctx, command, env)
		if ctx.Err() != nil {
			return
		}
		log.Printf("%s has ended: %v", what, err)
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			return
		}
		if failures++; time.Since(begun) > healthy {
			failures = 0
		}
		select {
		case <-ctx.Done():
		case <-time.After(min(time.Duration(failures)*time.Second, 30*time.Second)):
		}
	}
}

func (h *helpers) run(ctx context.Context, command, env []string) error {
	program, err := exec.LookPath(command[0])
	if err != nil {
		return err
	}
	answer := make(chan *os.File, 1)
	select {
	case h.sockets <- answer:
	case <-ctx.Done():
		return ctx.Err()
	}
	socket := <-answer
	if socket == nil {
		return errors.New("it cannot be connected")
	}
	defer socket.Close()
	c := exec.CommandContext(ctx, program, command[1:]...)
	c.Cancel = func() error { return c.Process.Signal(syscall.SIGTERM) }
	c.WaitDelay = 3 * time.Second
	c.Env = append(append(os.Environ(), h.env...), env...)
	c.ExtraFiles = []*os.File{socket}
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return c.Run()
}
