package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Apps made for X11 talk to Xwayland, the X server that shows its windows here. Beside it
// xwayland-satellite makes each of them an ordinary window. Both start with the first app
// that needs them.
const x11Bridge = "xwayland-satellite"

type x11 struct {
	name    string // :1
	lock    string
	socket  string
	files   []*os.File // that apps connect to: one in the file system, one without a file
	wayland string

	mu      sync.Mutex
	process *os.Process
	closed  bool
}

// openX11 takes the first free display number. wayland is the name of our own socket.
func openX11(wayland string) (*x11, error) {
	program, err := exec.LookPath(x11Bridge)
	if err != nil {
		return nil, err
	}
	const folder = "/tmp/.X11-unix"
	os.Mkdir(folder, 0o1777)
	os.Chmod(folder, 0o1777) // if it is ours; normally the system has made it
	for n := range 50 {
		x := &x11{name: ":" + strconv.Itoa(n), lock: fmt.Sprintf("/tmp/.X%d-lock", n), socket: fmt.Sprintf("%s/X%d", folder, n), wayland: wayland}
		if !takeLock(x.lock) {
			continue
		}
		os.Remove(x.socket) // the lock was free, so nobody listens
		for _, name := range []string{x.socket, "@" + x.socket} {
			l, err := net.ListenUnix("unix", &net.UnixAddr{Name: name, Net: "unix"})
			if err != nil {
				continue
			}
			l.SetUnlinkOnClose(false)
			f, err := l.File()
			l.Close()
			if err == nil {
				x.files = append(x.files, f)
			}
		}
		if len(x.files) < 2 {
			x.close()
			continue
		}
		go x.run(program)
		return x, nil
	}
	return nil, errors.New("no free display number")
}

// takeLock makes a lock file with our process number, as X servers do. One that is left
// from a process that has ended is taken over.
func takeLock(path string) bool {
	for range 2 {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o444)
		if err == nil {
			_, err = fmt.Fprintf(f, "%10d\n", os.Getpid())
			f.Close()
			return err == nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return false
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return false
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(text)))
		if err != nil || n <= 0 || !errors.Is(syscall.Kill(n, 0), syscall.ESRCH) || os.Remove(path) != nil {
			return false
		}
	}
	return false
}

// run starts the bridge whenever an app has knocked.
func (x *x11) run(program string) {
	failures := 0
	for x.knocked() {
		c := exec.Command(program, x.name, "-listenfd", "3", "-listenfd", "4")
		c.Env = append(os.Environ(), "WAYLAND_DISPLAY="+x.wayland, "XDG_SESSION_TYPE=wayland")
		c.ExtraFiles = x.files
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		x.mu.Lock()
		if x.closed {
			x.mu.Unlock()
			return
		}
		err := c.Start()
		x.process = c.Process
		x.mu.Unlock()
		begun := time.Now()
		if err == nil {
			err = c.Wait()
		}
		x.mu.Lock()
		x.process = nil
		closed := x.closed
		x.mu.Unlock()
		if closed {
			return
		}
		log.Printf("the bridge for X11 apps has ended: %v", err)
		if failures++; time.Since(begun) > healthy {
			failures = 0
		}
		time.Sleep(min(time.Duration(failures)*time.Second, 30*time.Second))
	}
}

// knocked waits until an app connects. It is false when there is nothing to wait for.
func (x *x11) knocked() bool {
	for {
		x.mu.Lock()
		if x.closed {
			x.mu.Unlock()
			return false
		}
		const readable = 1
		type poll struct {
			fd              int32
			events, revents int16
		}
		list := []poll{{int32(x.files[0].Fd()), readable, 0}, {int32(x.files[1].Fd()), readable, 0}}
		x.mu.Unlock()
		wait := syscall.Timespec{Sec: 60}
		n, _, e := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&list[0])), 2, uintptr(unsafe.Pointer(&wait)), 0, 0, 0)
		if e != 0 && e != syscall.EINTR {
			return false
		}
		if e == 0 && n > 0 {
			return list[0].revents == readable || list[1].revents == readable
		}
	}
}

func (x *x11) close() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.closed = true
	if x.process != nil {
		x.process.Signal(syscall.SIGTERM)
	}
	for _, f := range x.files {
		f.Close()
	}
	os.Remove(x.socket)
	os.Remove(x.lock)
}
