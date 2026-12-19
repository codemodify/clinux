// Package seat takes over the screen, keyboard and mouse of the session this program
// runs in. systemd-logind opens the devices and lends them; it takes them back while
// another console is in front, and gives the console back when this program ends,
// however it ends.
package seat

import (
	"context"
	"fmt"
	"os"
	"sync"
	"syscall"
	"time"

	dbus "goframework.io/system-dbus"
)

const (
	login   = "org.freedesktop.login1"
	session = login + ".Session."
)

// Event says a device was taken away (File is nil) or lent again.
type Event struct {
	Major, Minor uint32
	File         *os.File
}

// Ask is something logind wants of the session, or has changed.
type Ask int

const (
	Lock  Ask = iota
	Sleep     // the machine is about to sleep, and waits while the file of Delay is open
	Wake
	Layout // is not of logind: the machine has another keyboard layout now
)

type Seat struct {
	conn    *dbus.Conn
	session dbus.Object
	seat    dbus.Object
	// Events are devices coming and going after Open.
	Events chan Event
	// Asks are what logind wants of the session.
	Asks chan Ask

	mu    sync.Mutex
	taken map[[2]uint32]bool
}

func call(o dbus.Object, method string, args ...any) dbus.Reply {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return o.Call(ctx, method, args...)
}

// Open takes control of the session named by XDG_SESSION_ID.
func Open() (*Seat, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := dbus.ConnectSystemBus(ctx)
	if err != nil {
		return nil, err
	}
	s := &Seat{conn: conn, Events: make(chan Event, 64), Asks: make(chan Ask, 16), taken: map[[2]uint32]bool{}}
	if err := s.open(ctx); err != nil {
		conn.Close()
		return nil, err
	}
	return s, nil
}

func (s *Seat) open(ctx context.Context) error {
	id := os.Getenv("XDG_SESSION_ID")
	if id == "" {
		id = "auto"
	}
	manager := s.conn.Object(login, "/org/freedesktop/login1")
	var path dbus.ObjectPath
	if err := call(manager, login+".Manager.GetSession", id).Store(&path); err != nil {
		return fmt.Errorf("find this session: %w", err)
	}
	s.session = s.conn.Object(login, path)
	s.seat = s.conn.Object(login, "/org/freedesktop/login1/seat/auto")
	// Listen before taking control, so that nothing is missed.
	_, err := s.conn.SubscribeFunc(ctx, s.signal,
		dbus.Match{Sender: login, Interface: login + ".Session", Path: path})
	if err != nil {
		return err
	}
	_, err = s.conn.SubscribeFunc(ctx, func(m *dbus.Message) {
		sleep := false
		if m.Member == "PrepareForSleep" && m.Store(&sleep) == nil {
			s.Asks <- map[bool]Ask{true: Sleep, false: Wake}[sleep]
		}
	}, dbus.Match{Sender: login, Interface: login + ".Manager", Path: "/org/freedesktop/login1"})
	if err != nil {
		return err
	}
	const locale = "org.freedesktop.locale1"
	_, err = s.conn.SubscribeFunc(ctx, func(m *dbus.Message) {
		if m.Member == "PropertiesChanged" {
			s.Asks <- Layout
		}
	}, dbus.Match{Sender: locale, Interface: "org.freedesktop.DBus.Properties", Path: "/org/freedesktop/locale1"})
	if err != nil {
		return err
	}
	if err := call(s.session, session+"TakeControl", false).Err; err != nil {
		return fmt.Errorf("take control of the session: %w", err)
	}
	// The login screen, as root, has put this session's console in front, and logind
	// makes the session there active by itself. Asking for it is for a start without
	// the login screen; logind lets only root do it unless polkit says otherwise.
	for wait := time.Now().Add(3 * time.Second); !s.active(); {
		err := call(s.session, session+"Activate").Err
		if err == nil || s.active() {
			break
		}
		if time.Now().After(wait) {
			return fmt.Errorf("bring the session to the front: %w", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

// active is whether logind has the session in front.
func (s *Seat) active() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	v, err := s.session.GetProperty(ctx, login+".Session.Active")
	var on bool
	return err == nil && v.Store(&on) == nil && on
}

func (s *Seat) signal(m *dbus.Message) {
	var major, minor uint32
	switch m.Member {
	case "Lock":
		s.Asks <- Lock
	case "PauseDevice":
		var kind string
		if m.Store(&major, &minor, &kind) != nil {
			return
		}
		s.Events <- Event{Major: major, Minor: minor}
		// "pause" waits for an answer; "force" and "gone" have already happened.
		if kind == "pause" {
			go call(s.session, session+"PauseDeviceComplete", major, minor)
		}
	case "ResumeDevice":
		var file *os.File
		if m.Store(&major, &minor, &file) != nil {
			return
		}
		s.Events <- Event{Major: major, Minor: minor, File: file}
	}
}

// Number is the device number of a device file.
func Number(path string) (major, minor uint32, err error) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return 0, 0, &os.PathError{Op: "stat", Path: path, Err: err}
	}
	dev := st.Rdev
	return uint32((dev>>8)&0xfff | (dev>>32)&^0xfff), uint32(dev&0xff | (dev>>12)&^0xff), nil
}

// Take borrows a device. While another console is in front it is lent but silent.
func (s *Seat) Take(path string) (file *os.File, active bool, err error) {
	major, minor, err := Number(path)
	if err != nil {
		return nil, false, err
	}
	var inactive bool
	if err := call(s.session, session+"TakeDevice", major, minor).Store(&file, &inactive); err != nil {
		return nil, false, fmt.Errorf("take %s: %w", path, err)
	}
	s.mu.Lock()
	s.taken[[2]uint32{major, minor}] = true
	s.mu.Unlock()
	return file, !inactive, nil
}

// Return gives a device back.
func (s *Seat) Return(major, minor uint32) error {
	s.mu.Lock()
	taken := s.taken[[2]uint32{major, minor}]
	delete(s.taken, [2]uint32{major, minor})
	s.mu.Unlock()
	if !taken {
		return nil
	}
	return call(s.session, session+"ReleaseDevice", major, minor).Err
}

// Delay makes the machine wait a little before it sleeps, until the file is closed.
func (s *Seat) Delay(why string) (*os.File, error) {
	var file *os.File
	err := call(s.conn.Object(login, "/org/freedesktop/login1"), login+".Manager.Inhibit", "sleep", "clinux", why, "delay").Store(&file)
	return file, err
}

// Locked tells logind, and those who ask it, whether the screens are locked.
func (s *Seat) Locked(yes bool) error { return call(s.session, session+"SetLockedHint", yes).Err }

// Switch brings another console to the front.
func (s *Seat) Switch(console uint32) error {
	return call(s.seat, login+".Seat.SwitchTo", console).Err
}

// Close gives everything back; the console shows text again.
func (s *Seat) Close() error {
	err := call(s.session, session+"ReleaseControl").Err
	s.conn.Close()
	return err
}
