package layout

import (
	"math/rand"
	"reflect"
	"slices"
	"testing"

	"github.com/codemodify/clinux/window-manager/internal/link"
)

var (
	one = []link.Screen{{Name: "A", Area: link.Rect{W: 1000, H: 800}}}
	// Beside it a smaller one, a little lower, and one above.
	two   = append(one[:1:1], link.Screen{Name: "B", Area: link.Rect{X: 1000, Y: 100, W: 600, H: 500}})
	three = append(two[:2:2], link.Screen{Name: "C", Area: link.Rect{X: 200, Y: -900, W: 1200, H: 900}})
)

func begin() *Layout {
	l := New()
	l.Handle(link.Report{Hello: &link.Hello{Screens: one}})
	return l
}

func (l *Layout) opened(id, parent uint32) link.Scene {
	return *l.Handle(link.Report{Opened: &link.Window{ID: id, Parent: parent, Place: link.Rect{W: 400, H: 300}}}).Scene
}

func (l *Layout) keys(names ...string) link.Scene {
	var s link.Scene
	for _, n := range names {
		if n == "let" {
			s = *l.Handle(link.Report{Let: true}).Scene
		} else {
			s = *l.Handle(link.Report{Key: n}).Scene
		}
	}
	return s
}

func ids(s link.Scene) []uint32 {
	out := []uint32{}
	for _, p := range s.Windows {
		out = append(out, p.ID)
	}
	return out
}

func check(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

func (l *Layout) dragged(on string, edge, x, y int, to ...link.Point) link.Scene {
	l.Handle(link.Report{Press: &link.Press{Window: l.focus, On: on, Edge: edge, X: x, Y: y}})
	for _, p := range to {
		l.Handle(link.Report{Drag: &p})
	}
	return *l.Handle(link.Report{Drop: true}).Scene
}

func TestOpenAndClose(t *testing.T) {
	l := begin()
	s := l.opened(1, 0)
	check(t, "in the middle", s.Windows[0].Rect, link.Rect{X: 300, Y: 250, W: 400, H: 300})
	s = l.opened(2, 0)
	check(t, "beside it", s.Windows[1].Rect, link.Rect{X: 332, Y: 282, W: 400, H: 300})
	s = l.opened(3, 1) // a dialog of the first: both come up
	check(t, "order", ids(s), []uint32{2, 1, 3})
	check(t, "keyboard", s.Focus, uint32(3))
	s = *l.Handle(link.Report{Closed: 3}).Scene
	check(t, "keyboard after the dialog", s.Focus, uint32(1))
	s = *l.Handle(link.Report{Closed: 1}).Scene
	check(t, "keyboard after that", s.Focus, uint32(2))
}

func TestSnap(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	s := l.dragged("bar", 0, 400, 260, link.Point{X: 100, Y: 400}, link.Point{X: 0, Y: 400})
	check(t, "left half", s.Windows[0].Rect, link.Rect{W: 500, H: 800})
	s = l.dragged("bar", 0, 250, 10, link.Point{X: 600, Y: 300})
	check(t, "its own size again", s.Windows[0].Rect, link.Rect{X: 400, Y: 290, W: 400, H: 300})
	s = l.dragged("bar", 0, 500, 300, link.Point{X: 999, Y: 790})
	check(t, "a quarter", s.Windows[0].Rect, link.Rect{X: 500, Y: 400, W: 500, H: 400})
	s = l.dragged("bar", 0, 700, 410, link.Point{X: 700, Y: 0})
	check(t, "full size", s.Windows[0].Maximized, true)
	s = l.keys("Super+Down")
	if r := s.Windows[0].Rect; r.W != 400 || r.H != 300 || r.Y < 0 {
		t.Errorf("not as before: %v", r)
	}
	s = l.keys("Super+Left", "Super+Up")
	check(t, "quarter by keys", s.Windows[0].Rect, link.Rect{W: 500, H: 400})
}

func TestResize(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	s := l.dragged("edge", link.Left|link.Top, 300, 250, link.Point{X: 200, Y: 200})
	check(t, "larger", s.Windows[0].Rect, link.Rect{X: 200, Y: 200, W: 500, H: 350})
	check(t, "what stays", s.Windows[0].Keep, link.Right|link.Bottom)
	// The app took a little less: the far corner must not move.
	s = *l.Handle(link.Report{Changed: &link.Window{ID: 1, Place: link.Rect{W: 496, H: 340}}}).Scene
	check(t, "after the app's answer", s.Windows[0].Rect, link.Rect{X: 204, Y: 210, W: 496, H: 340})
	s = l.dragged("edge", link.Right, 700, 300, link.Point{X: 0, Y: 300})
	check(t, "not too small", s.Windows[0].W, leastW)
}

func TestWalk(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	l.opened(2, 0)
	l.opened(3, 0)
	s := l.keys("Alt+Tab")
	check(t, "list", *s.Choice, link.Choice{Windows: []uint32{3, 2, 1}, At: 1})
	s = l.keys("Alt+Tab", "let")
	check(t, "two back", s.Focus, uint32(1))
	if s.Choice != nil {
		t.Error("the list stays")
	}
	s = l.keys("Alt+Tab", "let")
	check(t, "and back", s.Focus, uint32(3))
	s = l.keys("Super+Down")
	check(t, "minimized", ids(s), []uint32{2, 1})
	s = l.keys("Alt+Shift+Tab", "Alt+Tab", "Alt+Tab", "let")
	if len(s.Windows) < 2 || s.Focus == 0 {
		t.Errorf("after walking with one minimized: %+v", s)
	}
}

func TestWorkspaces(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	l.opened(2, 0)
	s := l.keys("Super+Shift+3")
	check(t, "one left", ids(s), []uint32{1})
	s = l.keys("Super+3")
	check(t, "the other", ids(s), []uint32{2})
	check(t, "keyboard", s.Focus, uint32(2))
	s = l.keys("Super+n")
	check(t, "an empty one", ids(s), []uint32{})
	check(t, "nobody has the keyboard", s.Focus, uint32(0))
	s = l.keys("Super+minus")
	if len(s.Windows) != 1 {
		t.Errorf("did not go back: %v", ids(s))
	}
}

// After a crash everything is as it was, from the display's report alone.
func TestAgain(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	l.opened(2, 0)
	l.opened(3, 0)
	l.keys("Super+Shift+2", "Super+Left")
	before := l.keys("Super+2")
	hello := &link.Hello{Screens: l.screens, Note: before.Note}
	for _, id := range l.order {
		w := l.windows[id].is
		w.Shown = true
		hello.Windows = append(hello.Windows, w)
	}
	hello.Windows = append(hello.Windows, link.Window{ID: 9, Place: link.Rect{W: 100, H: 100}}) // came meanwhile
	again := New()
	again.Handle(link.Report{Hello: hello})
	s := *again.Handle(link.Report{Closed: 9}).Scene
	check(t, "windows", s.Windows, before.Windows)
	check(t, "keyboard", s.Focus, before.Focus)
	s = again.keys("Super+1")
	check(t, "the half", s.Windows[len(s.Windows)-1].Rect, link.Rect{W: 500, H: 800})
}

// Whatever happens in whatever order: what is shown is on the screen and known.
func TestAnything(t *testing.T) {
	all := append(New().shortcuts(), "Escape", "Return", "Left", "Right", "Up", "Down", "Tab")
	for seed := range int64(60) {
		r, l, next := rand.New(rand.NewSource(seed)), begin(), uint32(1)
		for range 400 {
			id := uint32(r.Intn(int(next) + 1))
			var p link.Report
			switch r.Intn(10) {
			case 0:
				p.Opened = &link.Window{ID: next, Parent: id % next, Place: link.Rect{W: r.Intn(1500), H: r.Intn(1000)}}
				next++
				if r.Intn(2) == 0 {
					p.At = &link.Point{X: r.Intn(3000) - 500, Y: r.Intn(3000) - 1000}
				}
			case 9:
				p.Screens = [][]link.Screen{one, two, three, two[1:], three[2:], {}}[r.Intn(6)]
			case 1:
				p.Closed = id
			case 2:
				p.Changed = &link.Window{ID: id, Parent: uint32(r.Intn(int(next))), Place: link.Rect{W: 1 + r.Intn(900), H: 1 + r.Intn(700)}}
			case 3:
				p.Wish = &link.Wish{Window: id, What: []string{"maximize", "fullscreen", "minimize", "turn", "activate"}[r.Intn(5)], On: r.Intn(2) == 0, Screen: []string{"", "B", "C"}[r.Intn(3)]}
			case 4:
				p.Press = &link.Press{Window: id, On: []string{"bar", "edge", "window"}[r.Intn(3)], Edge: r.Intn(11), X: r.Intn(2000) - 100, Y: r.Intn(1800) - 900, Twice: r.Intn(5) == 0}
			case 5, 6:
				p.Drag = &link.Point{X: r.Intn(2000) - 100, Y: r.Intn(1800) - 900}
				p.Zones = r.Intn(3) == 0
			case 7:
				p.Key = all[r.Intn(len(all))]
			case 8:
				p.Let, p.Drop = r.Intn(2) == 0, true
				if r.Intn(4) == 0 {
					p = link.Report{Pick: id}
				}
			}
			s := l.Handle(p).Scene
			shown := ids(*s)
			if s.Focus != 0 && !slices.Contains(shown, s.Focus) {
				t.Fatalf("seed %d: the keyboard is with a window nobody sees, after %+v", seed, p)
			}
			for _, w := range s.Windows {
				seen := false
				for _, s := range l.screens {
					seen = seen || w.Image().Overlaps(s.Area.Image())
				}
				if !l.has(l.windows[w.ID].Screen) {
					t.Fatalf("seed %d: window %d is on screen %q, which is not there", seed, w.ID, l.windows[w.ID].Screen)
				}
				if !seen && w.W > 0 && w.H > 0 {
					t.Fatalf("seed %d: window %d is out of sight at %v, after %+v", seed, w.ID, w.Rect, p)
				}
			}
		}
	}
}
