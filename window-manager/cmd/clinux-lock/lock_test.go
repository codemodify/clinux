package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/board"
	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/pin"
	"github.com/codemodify/clinux/window-manager/internal/players"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	ui "goframework.io/desktop-ui"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
)

func TestPeople(t *testing.T) {
	f := filepath.Join(t.TempDir(), "passwd")
	os.WriteFile(f, []byte("root:x:0:0::/root:/bin/bash\nann:x:1000:1000:Ann Lee,,:/home/ann:/bin/bash\nbob:x:1001:1001::/home/bob:/bin/zsh\nsvc:x:1002:1002::/:/usr/bin/nologin\nnobody:x:65534:65534::/:/bin/sh\nbad\n"), 0o644)
	all := people(f)
	if want := []person{{"ann", "Ann Lee"}, {"bob", "bob"}}; !slices.Equal(all, want) {
		t.Errorf("people %v, want %v", all, want)
	}
	if called(all, "bob").name != "bob" || called(all, "eve").login != "eve" {
		t.Error("called")
	}
}

// greetd answers as clinux-login does: its protocol.
func greetd(c net.Conn, password string, got chan<- map[string]any) {
	defer c.Close()
	for {
		var size [4]byte
		if _, err := io.ReadFull(c, size[:]); err != nil {
			return
		}
		in := make([]byte, binary.NativeEndian.Uint32(size[:]))
		io.ReadFull(c, in)
		var m map[string]any
		json.Unmarshal(in, &m)
		got <- m
		a := map[string]any{"type": "success"}
		switch m["type"] {
		case "create_session":
			a = map[string]any{"type": "auth_message", "auth_message_type": "info", "auth_message": "Welcome"}
		case "post_auth_message_response":
			switch r, ok := m["response"]; {
			case !ok:
				a = map[string]any{"type": "auth_message", "auth_message_type": "secret", "auth_message": "Password:"}
			case r != password:
				a = map[string]any{"type": "error", "error_type": "auth_error", "description": "no"}
			}
		}
		out, _ := json.Marshal(a)
		c.Write(append(binary.NativeEndian.AppendUint32(nil, uint32(len(out))), out...))
	}
}

func TestGreet(t *testing.T) {
	for password, want := range map[string][]string{
		"right": {"create_session", "post_auth_message_response", "post_auth_message_response", "start_session"},
		"wrong": {"create_session", "post_auth_message_response", "post_auth_message_response", "cancel_session"},
	} {
		a, b := net.Pipe()
		got := make(chan map[string]any, 10)
		go greetd(b, "right", got)
		said, err := greetOver(a, "ann", []byte(password), []string{"clinux-session"})
		a.Close()
		if said != "Welcome" || (password == "right") != (err == nil) || err != nil && !errors.Is(err, errWrong) {
			t.Errorf("%s: %q %v", password, said, err)
		}
		for _, w := range want {
			if m := <-got; m["type"] != w {
				t.Errorf("%s: %v, want %s", password, m, w)
			}
		}
	}
}

func TestScreen(t *testing.T) {
	app := ui.New(ui.Options{Headless: true, Theme: style.ThemeOverride{Pack: "breeze6-night"}})
	var orders []talk.Order
	answers := make(chan error, 2)
	s := &screen{app: app, headless: true, login: true, people: []person{{"ann", "Ann Lee"}, {"bob", "Bob"}}, send: func(o talk.Order) { orders = append(orders, o) }}
	s.who = s.people[0]
	var tried []string
	s.try = func(who string, password []byte) (string, error) {
		tried = append(tried, who+" "+string(password))
		return "", <-answers
	}
	st := talk.State{Screens: []talk.Screen{{Name: "A", Area: link.Rect{W: 1280, H: 800}, Scale: 1}}, Used: "A", Languages: []string{"us", "de"}, Language: 1, Locked: true}
	s.hear(st)
	wait := func(done func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("it takes too long")
			}
			app.PumpOnce()
		}
	}
	app.PumpOnce()
	shot := func(name string) {
		if to := os.Getenv("CLINUX_SHOTS"); to != "" {
			app.PumpOnce()
			s.win.WritePNG(filepath.Join(to, name+".png"))
		}
	}
	shot("login")
	s.win.Press(platform.KeyReturn) // nothing was typed
	s.win.Type("wrong")
	answers <- errWrong
	s.win.Press(platform.KeyReturn)
	if !s.field.Empty() || !s.busy {
		t.Error("what was typed is still there")
	}
	wait(func() bool { return !s.busy })
	shot("login-wrong")
	if s.said.Text == "" || len(orders) != 0 {
		t.Errorf("a wrong password: %q, %v", s.said.Text, orders)
	}
	s.be(s.people[1])
	s.win.Type("right")
	answers <- nil
	s.win.Press(platform.KeyReturn)
	wait(func() bool { return !s.busy })
	if len(orders) != 1 || !orders[0].Unlock || !slices.Equal(tried, []string{"ann wrong", "bob right"}) {
		t.Errorf("orders %+v, tried %q", orders, tried)
	}
	// The screen changes its size: the window is in the middle again.
	old := s.win
	st.Screens[0].Area = link.Rect{W: 800, H: 600}
	s.hear(st)
	if s.win == old || !old.Closed() || s.win.Closed() {
		t.Error("the window is not on the new screen")
	}
}

// The lock screen shows what plays, with its controls, and the battery, unless the person
// turned them off.
func TestLockWidgets(t *testing.T) {
	power := filepath.Join(t.TempDir(), "power")
	os.MkdirAll(filepath.Join(power, "BAT0"), 0o755)
	for name, text := range map[string]string{"type": "Battery", "capacity": "64", "status": "Discharging"} {
		os.WriteFile(filepath.Join(power, "BAT0", name), []byte(text+"\n"), 0o644)
	}
	app := ui.New(ui.Options{Headless: true, Theme: style.ThemeOverride{Pack: "breeze6-night"}})
	pl := &players.Player{Name: players.Prefix + "music", Status: "Playing", Title: "Blue in Green", Artist: "Miles Davis", Next: true}
	s := &screen{app: app, headless: true, people: []person{{"ann", "Ann Lee"}}, send: func(talk.Order) {},
		lockWidgets: lockWidgets{media: players.All{pl.Name: pl}, power: power}}
	s.who = s.people[0]
	s.hear(talk.State{Screens: []talk.Screen{{Name: "A", Area: link.Rect{W: 1280, H: 800}, Scale: 1}}, Used: "A", Locked: true})
	app.PumpOnce()
	if !s.playing.Visible() || s.what.Text != "Blue in Green — Miles Davis" || s.battery.Text != "64%" || !s.battery.Visible() {
		t.Fatalf("it shows %q and %q", s.what.Text, s.battery.Text)
	}
	if to := os.Getenv("CLINUX_SHOTS"); to != "" {
		app.PumpOnce()
		s.win.WritePNG(filepath.Join(to, "lock-widgets.png"))
	}
	delete(s.media, pl.Name)
	s.played()
	if s.playing.Visible() {
		t.Error("it shows a player that is gone")
	}
	s.prefs.LockOff = []string{board.Battery}
	s.charge()
	if s.battery.Visible() {
		t.Error("the battery shows though turned off")
	}
}

// At the lock, the PIN unlocks the screen of the person who set it, and only after too
// many wrong does it stop; the password always unlocks, and lets the PIN work again.
func TestLockPIN(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	asked := 0
	password := func(who string, typed []byte) (string, error) {
		asked++
		if string(typed) == "secret" {
			return "", nil
		}
		return "", errWrong
	}
	try := lockTry("ann", password)
	if _, err := try("ann", []byte("1357")); err == nil {
		t.Fatal("a PIN with none set")
	}
	if err := pin.Set("1357"); err != nil {
		t.Fatal(err)
	}
	asked = 0
	if _, err := try("ann", []byte("1357")); err != nil || asked != 0 {
		t.Fatal("the PIN did not unlock", err, asked)
	}
	if _, err := try("bob", []byte("1357")); err == nil {
		t.Fatal("ann's PIN unlocked bob")
	}
	asked = 0
	for range pin.MaxWrong {
		try("ann", []byte("0000"))
	}
	if asked != 0 {
		t.Fatal("wrong PINs were tried as the password, which PAM counts", asked)
	}
	if _, err := try("ann", []byte("1357")); err == nil {
		t.Fatal("the PIN still works after too many wrong")
	}
	if _, err := try("ann", []byte("secret")); err != nil {
		t.Fatal(err)
	}
	if _, err := try("ann", []byte("1357")); err != nil {
		t.Fatal("the password did not let the PIN work again")
	}
	// A password of digits works once the PIN no longer does.
	for range pin.MaxWrong {
		try("ann", []byte("0000"))
	}
	password = func(who string, typed []byte) (string, error) {
		if string(typed) == "24682468" {
			return "", nil
		}
		return "", errWrong
	}
	if _, err := lockTry("ann", password)("ann", []byte("24682468")); err != nil {
		t.Fatal("a password of digits after too many wrong PINs", err)
	}
}
