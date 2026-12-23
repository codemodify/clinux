package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/entries"
	"github.com/codemodify/clinux/window-manager/internal/language"
	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/players"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	ui "goframework.io/desktop-ui"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
	dbus "goframework.io/system-dbus"
)

// shell is all that is on the screens besides windows. Only the thread of the windows
// touches it; others use app.Post.
type shell struct {
	app      *ui.Application
	send     func(talk.Order)
	headless bool
	refresh  func()        // looks for new apps
	watchers []chan []byte // clinux-shell watch, each waiting for the next state

	state    talk.State
	machine  *machine
	status   status
	bus      *dbus.Conn // the session's
	tray     *tray
	apps     []entries.App
	pictures pictures
	used     map[string]int    // how often each app was started
	names    map[string]string // of the languages

	applets    applets
	launchers  map[string]launcher // what apps tell of themselves, by app
	media      players.All         // players of music and video
	desk       deskWidgets         // the widgets on the desktop
	registered bool                // has the name of the registrar of menus
	exported   bool                // the registrar is on the bus
	previewing *preview            // a window's picture by the panel
	focus      *focus              // a time of work, if one runs

	panelPrefs panelPrefs
	panelAt    time.Time // when the file of the panel's settings was changed, as read

	panels map[string]*panel
	docks  map[string]*dock
	// peeking is the window shown alone while the pointer is on its picture, 0 for none.
	peeking uint32
	// dockPrefs are how the person wants the dock; dockAt is when its file changed.
	dockPrefs  dockPrefs
	dockAt     time.Time
	recentApps []string             // used lately, newest first, for the dock
	docked     map[uint32]link.Rect // told to the display: where windows go when put away
	strips     map[string]link.Edges

	card       *card // the one that is open
	keyboard   *screenKeys
	cardGone   string
	cardGoneAt time.Time

	notices    []*notice // the newest first
	lastNotice uint32
	quiet      bool // do not disturb
	prefs      noticePrefs
	prefsAt    time.Time // when the file of prefs was changed, as read
	shown      []*bubble
	level      *bubble // how loud or bright it is now

	copied []string // the newest first
	saved  []func(talk.Saved)
	shares map[uint32]func(talk.Shared) // screens shared for apps, by the ID the display knows
}

func newShell(app *ui.Application, send func(talk.Order)) *shell {
	s := &shell{media: players.All{}, app: app, send: send, headless: app.Headless(), panels: map[string]*panel{}, docks: map[string]*dock{}, used: map[string]int{}}
	s.status = status{Light: -1, Battery: -1}
	s.machine = &machine{again: make(chan string, 64), tell: func(st status) { app.Post(func() { s.status = st; s.statusChanged() }) }}
	if data, err := os.ReadFile(usedFile()); err == nil {
		if err := json.Unmarshal(data, &s.used); err != nil {
			log.Printf("%s: %v", usedFile(), err)
			s.used = map[string]int{}
		}
	}
	return s
}

func stateHome() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return d
	}
	return filepath.Join(os.Getenv("HOME"), ".local/state")
}

func usedFile() string { return filepath.Join(stateHome(), "clinux-shell/used.json") }

// findApps reads what is installed, beside all else.
func (s *shell) findApps(pictures bool) {
	apps := entries.Apps()
	var icons *entries.Icons
	names := map[string]string{}
	if pictures {
		icons = entries.FindIcons()
		for _, l := range language.All() {
			names[l.ID] = l.Name
		}
	}
	s.app.Post(func() {
		s.apps = apps
		if icons != nil {
			s.pictures.icons, s.pictures.kept, s.names = icons, nil, names
		}
		for _, p := range s.panels {
			p.update()
		}
	})
}

func (s *shell) languageName(id string) string {
	if n := s.names[id]; n != "" {
		return n
	}
	return id
}

func (s *shell) appOf(window string) *entries.App { return entries.Of(s.apps, window) }

// start starts an app.
func (s *shell) start(a entries.App) {
	s.used[a.ID]++
	if data, err := json.Marshal(s.used); err == nil {
		err = os.MkdirAll(filepath.Dir(usedFile()), 0o700)
		if err == nil {
			err = os.WriteFile(usedFile()+".new", data, 0o600)
		}
		if err == nil {
			err = os.Rename(usedFile()+".new", usedFile())
		}
		if err != nil {
			log.Printf("which apps are used most: %v", err)
		}
	}
	s.run(a.Command()...)
}

func (s *shell) run(command ...string) { s.send(talk.Order{Run: command}) }

// startWindowApp starts the app whose windows call themselves id, for a window that was
// open when the session ended.
func (s *shell) startWindowApp(id string) {
	go func() { // the apps may not have been read yet
		a := entries.Of(entries.Apps(), id)
		s.app.Post(func() {
			switch path, err := exec.LookPath(id); {
			case a != nil:
				s.run(a.Command()...)
			case err == nil:
				s.run(path)
			default:
				log.Printf("no app makes windows called %q", id)
			}
		})
	}()
}

// hear takes in what the display says.
func (s *shell) hear(n talk.News) {
	if n.State != nil {
		s.state = *n.State
		if s.state.Locked {
			s.close()
		}
		s.layPanels()
		if s.card != nil && s.card.update != nil {
			s.card.update()
		}
		s.tellWatchers()
	}
	if n.Copied != nil {
		s.remember(*n.Copied)
	}
	if n.Picture != nil && len(s.saved) > 0 {
		f := s.saved[0]
		s.saved = s.saved[1:]
		f(*n.Picture)
	}
	if n.Shared != nil {
		if f := s.shares[n.Shared.ID]; f != nil {
			f(*n.Shared)
		}
	}
	if n.Do != "" {
		s.do(n.Do)
	}
}

// do is what shortcuts, and clinux-shell open, are for.
func (s *shell) do(what string) bool {
	if id, ok := strings.CutPrefix(what, "start "); ok {
		s.startWindowApp(id)
		return true
	}
	if topic, ok := strings.CutPrefix(what, "quick "); ok {
		s.toggle("topic "+topic, func() *card { return s.topic(topic) })
		return true
	}
	if n, ok := strings.CutPrefix(what, "panel app "); ok {
		if i, err := strconv.Atoi(n); err == nil {
			s.panelApp(i)
		}
		return true
	}
	if at, ok := strings.CutPrefix(what, "desktop menu "); ok {
		var x, y int
		if _, err := fmt.Sscan(at, &x, &y); err == nil {
			s.close()
			s.toggle("desktop menu", func() *card { return s.desktopMenu(x, y) })
		}
		return true
	}
	switch what {
	case "launcher":
		s.toggle(what, s.launcher)
	case "clipboard":
		s.toggle(what, s.clipboard)
	case "emoji":
		s.toggle(what, s.emojiCard)
	case "widgets":
		s.toggle(what, s.board)
	case "dock":
		s.walkDock()
	case "quick":
		s.toggle(what, s.quick)
	case "notices":
		s.toggle(what, s.dayCard)
	case "keys":
		s.toggle(what, s.keys)
	case "leave":
		s.toggle(what, s.leave)
	case "picture screen":
		s.picture(talk.Picture{Screen: s.screen().Name})
	case "picture window":
		for _, w := range s.state.Windows {
			if w.Active {
				s.picture(talk.Picture{Window: w.ID})
			}
		}
	case "picture area":
		s.pictureArea()
	case "show volume", "show brightness":
		s.showLevel(what)
	case "show arrangement stack", "show arrangement tile", "show arrangement strip", "show arrangement stages":
		say := arrangements[strings.TrimPrefix(what, "show arrangement ")]
		s.sayBubble(say[0], say[1])
	case "show private on":
		s.sayBubble("Private", "Not shown when the screen is shared")
	case "show private off":
		s.sayBubble("Shared", "Shown again when the screen is shared")
	case "show saved set":
		s.sayBubble("Saved", "Super+Alt+R puts the windows of this workspace back like this")
	default:
		return false
	}
	return true
}

// screen is the one the person is at.
func (s *shell) screen() talk.Screen {
	for _, x := range s.state.Screens {
		if x.Name == s.state.Used {
			return x
		}
	}
	if len(s.state.Screens) > 0 {
		return s.state.Screens[0]
	}
	return talk.Screen{Area: link.Rect{W: 1280, H: 800}, Scale: 1}
}

// card is something opened for a moment: the launcher, the quick settings.
type card struct {
	name   string
	win    *ui.Window
	root   widget.Component
	had    bool   // it has had the keyboard
	update func() // the windows or the machine have changed
	closed func()
}

const round = 14 // the corners of cards

// window makes a window of the shell at a place on the desktop.
func (s *shell) window(title string, at link.Rect, content widget.Component, corner float32, fit bool) (*ui.Window, error) {
	return s.makeWindow(platform.WindowOptions{Title: title, X: at.X, Y: at.Y, Width: at.W, Height: at.H, FitContent: fit}, content, corner)
}

// layered makes a window of the shell on one of the desktop's layers, under the name the
// display knows it by. It is as tall as what it holds.
func (s *shell) layered(title string, at link.Rect, content widget.Component, layer platform.ScreenLayer, name string) (*ui.Window, error) {
	return s.makeWindow(platform.WindowOptions{Title: title, X: at.X, Y: at.Y, Width: at.W, Height: at.H, FitContent: true,
		Layer: layer, Namespace: name}, content, round)
}

func (s *shell) makeWindow(o platform.WindowOptions, content widget.Component, corner float32) (*ui.Window, error) {
	o.MinWidth, o.MinHeight = 1, 1
	o.Place, o.Decorations, o.SkipTaskbar, o.Headless = platform.PlaceAtScreen, platform.DecorationsNone, true, s.headless
	w, err := s.app.NewWindow(o)
	if err != nil {
		return nil, err
	}
	w.SetFrameShadow(false)
	w.SetGlass(true)
	tint := s.app.Look().Palette().Background
	w.SetGlassTint(tint.WithAlpha(glass))
	if corner > 0 {
		w.SetShapeFunc(func(size paint2d.Point, scale float32) *platform.Shape {
			return platform.NewShape(paint2d.RoundRectPath(paint2d.XYWH(0, 0, size.X, size.Y), corner*scale, corner*scale))
		})
	}
	w.SetContent(content)
	return w, nil
}

const glass = 0.80 // how solid what we draw is

// toggle opens a card, or closes it if it is the one that is open.
func (s *shell) toggle(name string, open func() *card) {
	if s.card != nil && s.card.name == name {
		s.close()
		return
	}
	// A press on the button that has opened it has closed it just now.
	if s.cardGone == name && time.Since(s.cardGoneAt) < 300*time.Millisecond {
		s.cardGone = ""
		return
	}
	s.close()
	if s.state.Locked {
		return
	}
	c := open()
	if c == nil {
		return
	}
	c.name, s.card = name, c
}

// show puts a card on the screen and gives it the keyboard. Its height is that of what is
// in it.
func (s *shell) show(width, height int, place func(screen link.Rect) (x, y int), root, focus widget.Component) *card {
	on := s.free()
	width = min(width, on.W-16)
	x, y := place(link.Rect{X: on.X, Y: on.Y, W: on.W - width, H: on.H - height})
	c := &card{root: root}
	w, err := s.window("card", link.Rect{X: x, Y: y, W: width, H: height}, s.frame(root, round), round, true)
	if err != nil {
		log.Printf("a window of the shell: %v", err)
		return nil
	}
	c.win = w
	if focus != nil {
		w.SetInitialFocus(focus)
		w.RequestFocus(focus)
	}
	w.OnActiveChange(func(active bool) {
		if active {
			c.had = true
		} else if c.had && s.card == c {
			s.cardGone, s.cardGoneAt = c.name, time.Now()
			s.close()
		}
	})
	w.SetOnCloseRequest(func() bool {
		if s.card == c {
			s.close()
		}
		return false
	})
	s.send(talk.Order{Keys: &link.Point{X: x + width/2, Y: y + 12}})
	return c
}

// close closes the card that is open.
func (s *shell) close() {
	c := s.card
	if c == nil {
		return
	}
	s.card = nil
	s.send(talk.Order{NoKeys: true})
	c.win.Close()
	if c.closed != nil {
		c.closed()
	}
}

func (s *shell) statusChanged() {
	for _, p := range s.panels {
		p.update()
	}
	if s.card != nil && s.card.update != nil {
		s.card.update()
	}
	s.layDeskWidgets()
}

func (s *shell) trayChanged() {
	for _, p := range s.panels {
		p.update()
	}
}

func (s *shell) noticesChanged() { s.statusChanged() }
