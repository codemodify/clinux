// Command clinux-lock asks for the password: on the lock screen, and with -login on the login
// screen, where it has clinux-login begin the session (as it would greetd). clinux-display starts it and keeps the
// screens locked until it says otherwise; should it end, another one is started.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"time"

	batteries "github.com/codemodify/clinux/window-manager/internal/battery"
	"github.com/codemodify/clinux/window-manager/internal/board"
	"github.com/codemodify/clinux/window-manager/internal/language"
	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/own"
	"github.com/codemodify/clinux/window-manager/internal/pin"
	"github.com/codemodify/clinux/window-manager/internal/players"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	ui "goframework.io/desktop-ui"
	_ "goframework.io/desktop-ui-platform-wayland"
	_ "goframework.io/desktop-ui-themes-desktop"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("clinux-lock: ")
	login := flag.Bool("login", false, "be the login screen")
	session := flag.String("session", "clinux-session", "`command` that begins a session, for -login")
	test := flag.Bool("test", false, "only say whether passwords can be checked")
	flag.Parse()
	if *test {
		if err := selfTest(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := run(*login, strings.Fields(*session)); err != nil {
		log.Fatal(err)
	}
}

func run(login bool, session []string) error {
	if err := own.Connect(); err != nil {
		return err
	}
	conn, err := talk.Dial()
	if err != nil {
		return err
	}
	theme := style.ThemeOverride{Pack: "breeze6-night"} // readable on any wallpaper
	app := ui.New(ui.Options{AppID: "clinux-lock", Theme: theme})
	s := &screen{app: app, login: login, people: people("/etc/passwd"), lockWidgets: lockWidgets{prefs: board.Read(), media: players.All{}, power: batteries.Folder}, send: func(o talk.Order) {
		if err := conn.Send(o); err != nil {
			log.Print(err)
		}
	}}
	if login {
		s.who = s.last()
		s.try = func(who string, password []byte) (string, error) {
			said, err := greet(who, password, session)
			if err == nil {
				s.keep(who)
			}
			return said, err
		}
	} else {
		me, err := user.Current()
		if err != nil {
			return err
		}
		s.who = called(s.people, me.Username)
		s.try = lockTry(me.Username, check)
		s.pin = pin.Usable()
		// A finger, where a reader's service is installed (our own is to come).
		if _, err := os.Stat("/usr/lib/pam.d/" + fingerService); err == nil {
			go s.finger(me.Username)
		}
	}
	// It goes on when there is no screen for a while, and its window with it.
	if _, err := app.NewWindow(platform.WindowOptions{Title: "lock", Width: 1, Height: 1, Hidden: true}); err != nil {
		return err
	}
	own.Let()
	s.follow()
	go func() {
		for {
			var n talk.News
			if conn.Receive(&n) != nil { // unlocked, or the display has ended
				os.Exit(0)
			}
			if n.State != nil {
				app.Post(func() { s.hear(*n.State) })
			}
		}
	}()
	return app.Run()
}

// screen is what is seen.
type screen struct {
	app      *ui.Application
	headless bool
	login    bool
	people   []person
	who      person
	try      func(who string, password []byte) (said string, err error)
	pin      bool   // a PIN can unlock it too
	hint     string // what the finger reader asks for
	send     func(talk.Order)

	state talk.State
	win   *ui.Window
	on    link.Rect // the screen it is on

	clock, day, name, said, tongue *widgets.Label
	field                          *widgets.SecretField
	enter                          *widgets.IconButton
	busy, done                     bool
	lockWidgets
}

const width, height = 420, 420

func (s *screen) hear(st talk.State) {
	s.state = st
	if s.done && !s.login && !st.Locked {
		os.Exit(0)
	}
	on := link.Rect{}
	for _, x := range st.Screens {
		if x.Name == st.Used || on.W == 0 {
			on = x.Area
		}
	}
	if on.W == 0 {
		return
	}
	// It stays where it is, unless that screen is gone or is another size now.
	here := slices.ContainsFunc(st.Screens, func(x talk.Screen) bool { return x.Area == s.on })
	if s.win == nil || s.win.Closed() || !here {
		if err := s.open(on); err != nil {
			log.Fatal(err) // another one is started
		}
	}
	s.languages()
}

func (s *screen) open(on link.Rect) error {
	old := s.win
	s.on = on
	height := height
	if s.shows(board.Media) {
		height += 48 // room for what plays
	}
	w, err := s.app.NewWindow(platform.WindowOptions{Title: "Password", X: on.X + (on.W-width)/2, Y: on.Y + (on.H-height)/2, Width: width, Height: height,
		MinWidth: 1, MinHeight: 1, Place: platform.PlaceAtScreen, Decorations: platform.DecorationsNone, Headless: s.headless})
	if err != nil {
		return err
	}
	w.SetFrameShadow(false)
	w.SetGlass(true)
	w.SetGlassTint(s.app.Look().Palette().Background.WithAlpha(0.72))
	w.SetShapeFunc(func(size paint2d.Point, scale float32) *platform.Shape {
		return platform.NewShape(paint2d.RoundRectPath(paint2d.XYWH(0, 0, size.X, size.Y), 20*scale, 20*scale))
	})
	s.win = w
	w.SetContent(s.content())
	w.SetInitialFocus(s.field)
	w.RequestFocus(s.field)
	s.tick(w)
	if old != nil {
		old.Close()
	}
	return nil
}

func (s *screen) content() widget.Component {
	words := func(text string, scale float32) *widgets.Label {
		l := widgets.NewLabel(text)
		l.Align, l.Scale = style.AlignCenter, scale
		return l
	}
	s.clock, s.day, s.name, s.said = words("", 4), words("", 1.15), words(s.who.name, 1.4), words("", 1)
	s.name.Bold, s.said.Wrap, s.said.MinLines = true, true, 2
	s.said.Text = s.hint
	s.field = widgets.NewSecretField("Password")
	s.field.OnSubmit = func(*widgets.SecretField) { s.check() }
	s.field.OnEscape = s.field.Wipe
	s.enter = widgets.NewIconButton(style.IconArrowRight, "Go on", s.check)
	password := widgets.NewRow().WithGap(6).WithAlign(layout.AlignCenter)
	password.AddFlex(s.field, 1)
	password.Add(s.enter)

	s.tongue = widgets.NewLabel("")
	s.tongue.Tone = widgets.ToneMuted
	last := widgets.NewRow().WithGap(4).WithAlign(layout.AlignCenter)
	next := widgets.NewFlatIconButton(style.IconGlobe, "Another language", func() {
		if n := len(s.state.Languages); n > 1 {
			i := (s.state.Language + 1) % n
			s.send(talk.Order{Language: &i})
		}
	})
	s.widgetRows()
	last.Add(next)
	last.Add(s.tongue)
	last.Add(widgets.NewSpacerSize(8, 1))
	last.Add(s.battery)
	last.AddFlex(widgets.NewSpacer(), 1)
	power := func(mark style.ToolIcon, name, what string) {
		last.Add(widgets.NewFlatIconButton(mark, name, func() {
			// Through system-config, which lets the person at the machine do it.
			if out, err := exec.Command("system-config", "--yes", "do", "power", what).CombinedOutput(); err != nil {
				s.say(strings.TrimSpace(string(out)), true)
			}
		}))
	}
	power(style.IconMoon, "Sleep", "sleep")
	if s.login {
		power(style.IconUpdate, "Restart", "restart")
		power(style.IconQuit, "Shut down", "off")
	}

	all := widgets.NewColumn(s.clock, s.day, widgets.NewSpacerSize(1, 8), s.name).WithGap(8).WithAlign(layout.AlignStretch)
	if s.login && len(s.people) > 1 {
		others := widgets.NewWrap()
		for _, p := range s.people {
			others.Add(widgets.NewButton(p.name, func() { s.be(p) }))
		}
		all.Add(others)
	}
	all.Add(password)
	all.AddFlex(s.said, 1)
	all.Add(s.playing)
	all.Add(last)
	return widgets.NewPad(28, all)
}

// be has another person log in.
func (s *screen) be(p person) {
	s.who, s.name.Text = p, p.name
	s.name.RequestLayout()
	s.say("", false)
	s.field.Wipe()
	s.field.RequestFocus()
}

func (s *screen) tick(w *ui.Window) {
	if s.win != w || w.Closed() {
		return
	}
	now := time.Now()
	s.clock.Text, s.day.Text = now.Format("15:04"), now.Format("Monday, 2 January")
	s.clock.RequestLayout()
	s.charge()
	w.AfterFunc(now.Truncate(time.Minute).Add(time.Minute+20*time.Millisecond).Sub(now), func() { s.tick(w) })
}

func (s *screen) languages() {
	text := ""
	if i := s.state.Language; len(s.state.Languages) > 1 && i >= 0 && i < len(s.state.Languages) {
		text = s.state.Languages[i]
		if m := language.Method(text); m != "" {
			text = m
		}
	}
	if s.tongue.Text != text {
		s.tongue.Text = text
		s.tongue.RequestLayout()
	}
}

func (s *screen) say(text string, bad bool) {
	s.said.Text, s.said.Tone = text, widgets.ToneNormal
	if bad {
		s.said.Tone = widgets.ToneDanger
	}
	s.said.RequestLayout()
	s.said.Invalidate()
}

// check tries what was typed.
func (s *screen) check() {
	if s.busy || s.done || s.field.Empty() {
		return
	}
	password := s.field.Bytes()
	s.field.Wipe()
	s.busy = true
	s.say("One moment…", false)
	who := s.who.login
	go func() {
		said, err := s.try(who, password)
		widgets.WipeBytes(password)
		s.app.Post(func() { s.tried(said, err) })
	}()
}

func (s *screen) tried(said string, err error) {
	s.busy = false
	if err == nil {
		s.done = true
		s.say("", false)
		s.send(talk.Order{Unlock: true}) // the display ends us
		return
	}
	log.Printf("not let in: %v", err)
	switch {
	case said != "": // PAM knows better: locked after too many tries
	case errors.Is(err, errWrong), strings.Contains(err.Error(), "uthentication failure"):
		said = "That is not the password. Try again."
		if s.pin {
			said = "That is not the PIN or the password. Try again."
			if !pin.Usable() {
				said = "Too many wrong PINs: type the password."
				s.pin = false
			}
		}
	default:
		said = fmt.Sprintf("That did not work: %v", err)
	}
	s.say(said, true)
	s.field.RequestFocus()
}

// remembered is who logged in last.
const remembered = "/var/lib/clinux-login/last"

func (s *screen) last() person {
	data, _ := os.ReadFile(remembered)
	login := strings.TrimSpace(string(data))
	for _, p := range s.people {
		if p.login == login {
			return p
		}
	}
	if len(s.people) > 0 {
		return s.people[0]
	}
	return person{"root", "root"}
}

func (s *screen) keep(login string) {
	if err := os.WriteFile(remembered+".new", []byte(login+"\n"), 0o600); err != nil {
		if _, e := os.Stat(filepath.Dir(remembered)); e == nil {
			log.Print(err)
		}
		return
	}
	if err := os.Rename(remembered+".new", remembered); err != nil {
		log.Print(err)
	}
}

// fingerService is the file in pam.d for a finger on the reader. None is installed now:
// fprintd brought polkit and udisks2 back, and our own reader service is to come (the
// owner, 2026-12-23).
const fingerService = "clinux-lock-finger"

// finger unlocks with a finger on the reader, while the password can be typed too. With
// no reader, or no finger enrolled, PAM says so at once and nothing shows.
func (s *screen) finger(login string) {
	tell := func(text string) {
		s.app.Post(func() {
			s.hint = text
			if !s.busy && !s.done && s.said != nil {
				s.say(text, false)
			}
		})
	}
	for wrong := 0; wrong < 3; {
		said, err := checkWith(fingerService, login, nil, tell)
		if err != nil && strings.Contains(strings.ToLower(said), "timed out") {
			continue // nobody touched it for a while: wait again
		}
		if err == nil {
			s.app.Post(func() {
				if !s.done {
					pin.Forgive()
					s.tried("", nil)
				}
			})
			return
		}
		if !strings.Contains(err.Error(), "uthentication failure") {
			tell("")
			return
		}
		wrong++
	}
	tell("The finger was not known: type the password.")
}

// lockTry checks what was typed at the lock: a PIN unlocks the screen of the person who
// set it; the password always does, and lets the PIN work again after too many wrong.
func lockTry(me string, password func(string, []byte) (string, error)) func(string, []byte) (string, error) {
	return func(who string, typed []byte) (string, error) {
		if who == me && pin.Usable() && pin.Valid(string(typed)) && pin.Check(typed) {
			return "", nil
		}
		said, err := password(who, typed)
		if err == nil && who == me {
			pin.Forgive()
		}
		return said, err
	}
}
