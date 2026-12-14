package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/codemodify/codalinux/window-manager/internal/apps"
	"github.com/codemodify/codalinux/window-manager/internal/language"
	dbus "goframework.io/system-dbus"
)

// machineKeyboard is where system-config and systemd keep the machine's keyboard.
const machineKeyboard = "/etc/vconsole.conf"

// The input method for languages with more letters than keys. It runs only while the
// owner has chosen such a language.
const methodProgram = "fcitx5"

// typing is what can be typed in, and the input method.
type typing struct {
	methods    []string // that Fcitx was started with
	wantMethod chan string
	methodEnd  func()        // stops it
	methodDone chan struct{} // closed when it has ended
	// methodSockets asks the loop for a connection.
	methodSockets chan chan *os.File
}

// applyLanguages gives the keyboard the machine's layouts and those that the owner has
// added, and starts the input method if one of them needs it.
func (d *display) applyLanguages() {
	m := language.ReadMachine(machineKeyboard)
	ids := slices.Clone(m.Layouts)
	for _, id := range d.inputSettings().Languages {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	const most = 4 // layouts that a keymap can have
	keys := apps.Keymap{Model: m.Model, Options: m.Options}
	var list []apps.Language
	var methods []string
	for _, id := range ids {
		if name := language.Method(id); name != "" {
			list, methods = append(list, apps.Language{ID: id, Method: name}), append(methods, name) // typed on the machine's own layout
		} else if len(keys.Layouts) < most {
			list = append(list, apps.Language{ID: id, Layout: len(keys.Layouts)})
			keys.Layouts = append(keys.Layouts, id)
		}
	}
	d.desk.Speak = func(l apps.Language) {
		if l.Method != "" {
			d.speak(l.Method)
		}
	}
	d.runMethod(methods)
	if err := d.desk.SetLanguages(keys, list); err != nil {
		log.Printf("%v; the layout stays as it was", err)
	}
}

// runMethod has the input method run with these methods, or not at all.
func (d *display) runMethod(methods []string) {
	if slices.Equal(methods, d.methods) {
		return
	}
	if d.methodEnd != nil {
		d.methodEnd()
		d.methodEnd = nil
	}
	if d.methods = methods; len(methods) == 0 {
		return
	}
	ctx, end := context.WithCancel(context.Background())
	before, done := d.methodDone, make(chan struct{})
	d.methodEnd, d.methodDone, d.wantMethod = end, done, make(chan string, 8)
	go func(want <-chan string) {
		defer close(done)
		if before != nil {
			<-before // it keeps what it has learned
		}
		d.keepMethod(ctx, methods, want)
	}(d.wantMethod)
}

// speak tells the input method which of its methods is in use.
func (d *display) speak(name string) {
	select {
	case d.wantMethod <- name:
	default: // it hangs
	}
}

// keepMethod runs Fcitx until ctx ends, again if it crashes.
func (d *display) keepMethod(ctx context.Context, methods []string, want <-chan string) {
	home, err := stateFolder()
	if err == nil {
		err = language.Profile(filepath.Join(home, methodProgram), methods)
	}
	if err != nil {
		log.Printf("the input method: %v", err)
		return
	}
	go tellMethod(ctx, methods, want)
	for failures := 0; ctx.Err() == nil; {
		begun := time.Now()
		err := d.method(ctx, home)
		if ctx.Err() != nil {
			return
		}
		log.Printf("the input method has ended: %v", err)
		if errors.Is(err, exec.ErrNotFound) {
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

// method runs Fcitx once. Through its own connection it may read the keys, as no other
// app can.
func (d *display) method(ctx context.Context, home string) error {
	program, err := exec.LookPath(methodProgram)
	if err != nil {
		return err
	}
	answer := make(chan *os.File, 1)
	select {
	case d.methodSockets <- answer:
	case <-ctx.Done():
		return ctx.Err()
	}
	socket := <-answer
	if socket == nil {
		return errors.New("it cannot be connected")
	}
	defer socket.Close()
	c := exec.CommandContext(ctx, program, "--replace", "--disable=cloudpinyin", "--verbose=*=2") // which would send what is typed to others
	c.Cancel = func() error { return c.Process.Signal(syscall.SIGINT) }                           // it complains about others
	c.WaitDelay = 3 * time.Second
	c.Env = append(os.Environ(), "WAYLAND_DISPLAY="+d.desk.Server.Name, "WAYLAND_SOCKET=3", "XDG_SESSION_TYPE=wayland", "FCITX_CONFIG_HOME="+filepath.Join(home, methodProgram))
	if d.x11 != nil {
		c.Env = append(c.Env, "DISPLAY="+d.x11.name)
	}
	c.ExtraFiles = []*os.File{socket}
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return c.Run()
}

// tellMethod passes on which method is in use, also when Fcitx has been started again.
func tellMethod(ctx context.Context, methods []string, want <-chan string) {
	const name, control = "org.fcitx.Fcitx5", "org.fcitx.Fcitx.Controller1"
	conn, err := dbus.ConnectSessionBus(ctx)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		log.Printf("the input method can have only one language: %v", err)
		return
	}
	defer conn.Close()
	// Its name on the bus comes and goes with it.
	came := make(chan struct{}, 1)
	if _, err := conn.SubscribeFunc(ctx, func(*dbus.Message) {
		select {
		case came <- struct{}{}:
		default:
		}
	}, dbus.Match{Sender: dbus.BusName, Interface: dbus.BusInterface, Member: "NameOwnerChanged", Args: map[int]string{0: name}}); err != nil {
		log.Printf("the input method: %v", err)
	}
	now := methods[0]
	again := time.NewTimer(time.Second)
	for tries := 0; ; {
		select {
		case <-ctx.Done():
			return
		case now = <-want:
			tries = 0
		case <-came:
			tries = 0
		case <-again.C:
		}
		ask, end := context.WithTimeout(ctx, 2*time.Second)
		_, err := conn.GetNameOwner(ask, name) // else the bus would start one that cannot read the keys
		if err == nil {
			err = conn.Object(name, "/controller").Call(ask, control+".SetCurrentIM", now).Err
		}
		end()
		if tries++; err != nil && tries < 10 { // it is starting
			again.Reset(time.Second / 2)
		}
	}
}
