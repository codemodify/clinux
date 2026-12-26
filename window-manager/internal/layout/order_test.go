package layout

import (
	"github.com/codemodify/clinux/window-manager/internal/talk"

	"testing"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/link"
)

type memory map[string][]byte

func (m memory) Load(name string) []byte       { return m[name] }
func (m memory) Save(name string, data []byte) { m[name] = append([]byte(nil), data...) }

func withStore(m memory) *Layout {
	l := New()
	l.Store = m
	l.Now = func() time.Time { return time.Unix(1000, 0) }
	l.Handle(link.Report{Hello: &link.Hello{Screens: one}})
	return l
}

func (l *Layout) app(id uint32, app string) link.Scene {
	return *l.Handle(link.Report{Opened: &link.Window{ID: id, App: app, Place: link.Rect{W: 400, H: 300}}}).Scene
}

func TestSession(t *testing.T) {
	m := memory{}
	l := withStore(m)
	l.app(1, "clinux-terminal")
	l.app(2, "firefox")
	l.keys("Super+Left", "Super+Shift+3")
	if len(m["session"]) == 0 {
		t.Fatal("the session is not kept")
	}
	// The next session.
	again := New()
	again.Store, again.Now = m, l.Now
	a := again.Handle(link.Report{Hello: &link.Hello{Screens: one}})
	check(t, "started", a.Shell, []string{"start firefox", "start clinux-terminal"})
	s := again.app(7, "firefox")
	check(t, "on its workspace, not followed", s.Space, 1)
	check(t, "where it was", again.windows[7].Space, 2)
	check(t, "half", again.windows[7].Side, link.Left)
	again.app(8, "clinux-terminal")
	check(t, "the terminal where it was", again.windows[8].Normal, l.windows[1].Normal)
	// A window of the same app later gets no old place.
	again.app(9, "clinux-terminal")
	check(t, "a new one", again.windows[9].Normal != l.windows[1].Normal, true)
}

func TestRules(t *testing.T) {
	m := memory{"rules": []byte(`[{"App":"pavucontrol","Space":4,"Float":true,"Size":[600,400],"Corner":"top-right"}]`)}
	l := withStore(m)
	l.app(1, "clinux-terminal")
	s := l.app(2, "pavucontrol")
	check(t, "keyboard stays", s.Focus, uint32(1))
	w := l.windows[2]
	check(t, "workspace", w.Space, 3)
	check(t, "place", w.Normal, link.Rect{X: 1000 - 600 - 24, Y: 24, W: 600, H: 400})
	s = *l.Handle(link.Report{Opened: &link.Window{ID: 3, Title: "Picture-in-Picture", Place: link.Rect{W: 300, H: 200}}}).Scene
	p, _ := place(s, 3)
	check(t, "a video above", p.Over && p.All, true)
}

func TestDropDown(t *testing.T) {
	l := withStore(memory{})
	l.app(1, "clinux-terminal")
	a := l.Handle(link.Report{Key: "Super+grave"})
	check(t, "started", a.Run, [][]string{{talk.Terminal, "--app-id=clinux-drop", "--", "/bin/sh", "-c", `exec "${SHELL:-/bin/bash}"`}})
	s := l.app(2, dropApp)
	check(t, "at the top", rectOf(t, s, 2), link.Rect{W: 1000, H: 360})
	s = *l.Handle(link.Report{Changed: &link.Window{ID: 2, App: dropApp, Place: link.Rect{W: 400, H: 300}}}).Scene
	check(t, "the app's own size comes too late", rectOf(t, s, 2), link.Rect{W: 1000, H: 360})
	check(t, "keyboard", s.Focus, uint32(2))
	s = l.keys("Super+grave")
	check(t, "away", ids(s), []uint32{1})
	s = l.keys("Super+2", "Super+grave")
	check(t, "back, on another workspace", ids(s), []uint32{2})
}

func TestSets(t *testing.T) {
	m := memory{}
	l := withStore(m)
	l.app(1, "clinux-terminal")
	l.app(2, "commander-gui")
	l.keys("Super+t")
	a := l.Handle(link.Report{Key: "Super+Alt+s"})
	check(t, "said", a.Shell, []string{"show saved set"})
	l.keys("Super+t", "Super+t", "Super+t")
	l.Handle(link.Report{Closed: 2})
	a = l.Handle(link.Report{Key: "Super+Alt+r"})
	check(t, "tiled again", a.Scene.Mode, "tile")
	check(t, "the missing one", a.Shell, []string{"start commander-gui"})
}

func TestUndo(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	at := l.windows[1].Normal
	l.keys("Super+Left")
	s := l.keys("Super+z")
	check(t, "undone", rectOf(t, s, 1), at)
	s = l.keys("Super+Shift+z")
	check(t, "redone", rectOf(t, s, 1), link.Rect{W: 500, H: 800})
	s = l.dragged("bar", 0, 500, 260, link.Point{X: 600, Y: 300})
	moved := rectOf(t, s, 1)
	check(t, "dragged", moved != link.Rect{W: 500, H: 800}, true)
	s = l.keys("Super+z")
	check(t, "drag undone", rectOf(t, s, 1), link.Rect{W: 500, H: 800})
	s = l.keys("Super+t", "Super+z")
	check(t, "mode undone", s.Mode, "")
}

func TestFind(t *testing.T) {
	l := begin()
	for i, title := range []string{"Mail", "Music", "Notes"} {
		l.Handle(link.Report{Opened: &link.Window{ID: uint32(i + 1), Title: title, Place: link.Rect{W: 400, H: 300}}})
	}
	s := l.keys("Super+w", "m", "u")
	check(t, "one left", len(s.Overview.Cells), 1)
	check(t, "searched", s.Overview.Search, "mu")
	s = l.keys("BackSpace")
	check(t, "two", len(s.Overview.Cells), 2)
	s = l.keys("Shift+A", "Return")
	check(t, "chosen", s.Focus, uint32(1))
}

func TestCornersAndKeys(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	l.opened(2, 0)
	s := l.keys("Corner bottom-right")
	check(t, "desktop", ids(s), []uint32{})
	s = l.keys("Corner bottom-right")
	check(t, "back", ids(s), []uint32{1, 2})
	s = l.keys("Corner bottom-left")
	check(t, "overview", s.Overview != nil, true)
	l.keys("Escape")
	at := l.windows[2].Normal
	s = l.keys("Super+Alt+Right", "Super+Alt+Down", "Super+Alt+Shift+Left")
	check(t, "moved and smaller", rectOf(t, s, 2), link.Rect{X: at.X + step, Y: at.Y + step, W: at.W - step, H: at.H})
	a := l.Handle(link.Report{Key: "Super+Alt+equal"})
	check(t, "zoom", a.Zoom, "in")
}

func TestPrivate(t *testing.T) {
	m := memory{"rules": []byte(`[{"App":"keepass","Private":true}]`)}
	l := withStore(m)
	l.app(1, "clinux-terminal")
	private := func(s link.Scene, id uint32) bool {
		for _, p := range s.Windows {
			if p.ID == id {
				return p.Private
			}
		}
		t.Fatalf("window %d is not shown", id)
		return false
	}
	s := l.app(2, "keepass")
	check(t, "by its rule", private(s, 2), true)
	check(t, "others are not", private(s, 1), false)
	a := l.Handle(link.Report{Key: "Super+Alt+p"})
	check(t, "by hand", private(*a.Scene, 2), false)
	check(t, "told", a.Shell, []string{"show private off"})
	l.keys("Super+Right") // focus moves nowhere; the window is still 2
	a = l.Handle(link.Report{Key: "Super+Alt+p"})
	check(t, "again", private(*a.Scene, 2), true)
	check(t, "told again", a.Shell, []string{"show private on"})
}
