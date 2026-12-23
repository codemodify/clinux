package layout

import (
	"testing"

	"github.com/codemodify/clinux/window-manager/internal/link"
)

func place(s link.Scene, id uint32) (link.Place, bool) {
	for _, p := range s.Windows {
		if p.ID == id {
			return p, true
		}
	}
	return link.Place{}, false
}

func rectOf(t *testing.T, s link.Scene, id uint32) link.Rect {
	t.Helper()
	p, ok := place(s, id)
	if !ok {
		t.Fatalf("window %d is not shown: %v", id, ids(s))
	}
	return p.Rect
}

func TestTile(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	s := l.keys("Super+t")
	check(t, "mode", s.Mode, "tile")
	check(t, "alone", rectOf(t, s, 1), link.Rect{X: 8, Y: 8, W: 984, H: 784})
	l.opened(2, 0)
	s = l.opened(3, 0)
	large := (1000 - 24) * 55 / 100
	check(t, "the large one", rectOf(t, s, 1), link.Rect{X: 8, Y: 8, W: large, H: 784})
	check(t, "beside it, above", rectOf(t, s, 2), link.Rect{X: 16 + large, Y: 8, W: 1000 - 24 - large, H: 388})
	check(t, "beside it, below", rectOf(t, s, 3), link.Rect{X: 16 + large, Y: 404, W: 1000 - 24 - large, H: 388})
	p, _ := place(s, 1)
	check(t, "square", p.Tiled, link.Top|link.Bottom|link.Left|link.Right)

	// Moving the keyboard and changing places.
	s = l.keys("Super+Left")
	check(t, "keyboard to the left", s.Focus, uint32(1))
	s = l.keys("Super+Ctrl+Right")
	check(t, "changed places", rectOf(t, s, 1).X, 16+large)
	check(t, "the other is large", rectOf(t, s, 2).W, large)

	// A dialog comes up over its window.
	s = *l.Handle(link.Report{Opened: &link.Window{ID: 4, Parent: 2, Place: link.Rect{W: 100, H: 100}}}).Scene
	over := rectOf(t, s, 2)
	check(t, "dialog", rectOf(t, s, 4), link.Rect{X: over.X + (over.W-100)/2, Y: over.Y + (over.H-100)/2, W: 100, H: 100})
	l.Handle(link.Report{Closed: 4})

	// A larger share, and one window out of the tiles.
	s = l.keys("Super+r")
	check(t, "larger", rectOf(t, s, 2).W, (1000-24)*66/100)
	l.Handle(link.Report{Wish: &link.Wish{Window: 3, What: "activate"}})
	s = l.keys("Super+Shift+t")
	check(t, "loose again", rectOf(t, s, 3), l.windows[3].Normal)
	check(t, "two tiles", rectOf(t, s, 1).H, 784)

	// Dragging one tile onto another.
	l.Handle(link.Report{Wish: &link.Wish{Window: 2, What: "activate"}})
	s = l.dragged("bar", 0, 100, 20, link.Point{X: 980, Y: 400})
	check(t, "dragged to the right of it", rectOf(t, s, 2).X, 16+(1000-24)*66/100)

	// The edge between them.
	s = l.dragged("edge", link.Left, 700, 300, link.Point{X: 500, Y: 300})
	check(t, "share from the edge", l.ratio[0], 50)

	s = l.keys("Super+t", "Super+t", "Super+t")
	check(t, "back to the stack", s.Mode, "")
	check(t, "where it was", rectOf(t, s, 1), l.windows[1].Normal)
}

// A tile let go over another goes beside it, above it or below it, on the side the
// pointer is nearest, in half of that one's room; while it is dragged, the guide shows
// that half.
func TestTileDrop(t *testing.T) {
	l := begin()
	l.keys("Super+t")
	l.opened(1, 0)
	l.opened(2, 0)
	s := l.opened(3, 0)
	below := rectOf(t, s, 3) // the lower of the two on the right
	check(t, "keyboard", s.Focus, uint32(3))

	// Over the large one, near its top: the guide is its upper half.
	l.Handle(link.Report{Press: &link.Press{Window: 3, On: "bar", X: below.X + 20, Y: below.Y + 10}})
	large := rectOf(t, s, 1)
	s = *l.Handle(link.Report{Drag: &link.Point{X: large.X + large.W/2, Y: large.Y + 40}}).Scene
	if s.Guide == nil {
		t.Fatal("no guide while dragged over a tile")
	}
	check(t, "guide", *s.Guide, link.Rect{X: large.X, Y: large.Y, W: large.W, H: large.H / 2})
	s = *l.Handle(link.Report{Drop: true}).Scene
	half := (large.H - 8) / 2
	check(t, "above it", rectOf(t, s, 3), link.Rect{X: large.X, Y: large.Y, W: large.W, H: half})
	check(t, "it below", rectOf(t, s, 1), link.Rect{X: large.X, Y: large.Y + half + 8, W: large.W, H: large.H - 8 - half})
	check(t, "the other alone on the right", rectOf(t, s, 2).H, 784)

	// Over the one on the right, near its left edge: the two share that room across.
	right := rectOf(t, s, 2)
	l.Handle(link.Report{Wish: &link.Wish{Window: 1, What: "activate"}})
	s = l.dragged("bar", 0, large.X+20, large.Y+half+20, link.Point{X: right.X + 10, Y: right.Y + right.H/2})
	w := (right.W - 8) / 2
	check(t, "left of it", rectOf(t, s, 1), link.Rect{X: right.X, Y: right.Y, W: w, H: right.H})
	check(t, "it to the right", rectOf(t, s, 2), link.Rect{X: right.X + w + 8, Y: right.Y, W: right.W - 8 - w, H: right.H})
	check(t, "the one above has the left alone", rectOf(t, s, 3).H, 784)

	// A window that closes gives its room back.
	s = *l.Handle(link.Report{Closed: 1}).Scene
	check(t, "room back", rectOf(t, s, 2).X, right.X)
	check(t, "room back, wide", rectOf(t, s, 2).W, right.W)
}

func TestStrip(t *testing.T) {
	l := begin()
	l.keys("Super+t", "Super+t")
	check(t, "mode", l.modes[0], "strip")
	l.opened(1, 0)
	l.opened(2, 0)
	s := l.opened(3, 0)
	// Half the screen each, and the last one is seen whole.
	w := (1000-8)*50/100 - 8
	check(t, "first", rectOf(t, s, 2).W, w)
	r3 := rectOf(t, s, 3)
	check(t, "the last is seen", r3.X+r3.W <= 1000 && r3.X >= 0, true)
	if _, ok := place(s, 1); ok {
		t.Errorf("the first should be past the edge: %v", s.Windows)
	}
	p, _ := place(s, 3)
	check(t, "clipped", *p.Clip, link.Rect{W: 1000, H: 800})
	s = l.keys("Super+Left", "Super+Left")
	check(t, "keyboard", s.Focus, uint32(1))
	check(t, "back at the start", rectOf(t, s, 1).X, 8)
	// A new one comes beside the one in use.
	s = l.opened(4, 0)
	check(t, "beside", rectOf(t, s, 4).X, 8+w+8)
	s = l.keys("Super+r")
	check(t, "wider", rectOf(t, s, 4).W, (1000-8)*66/100-8)
}

func TestZones(t *testing.T) {
	check(t, "a third", zoneAt(link.Rect{W: 1200, H: 800}, 500, 300), link.Rect{X: 400, W: 400, H: 800})
	check(t, "two thirds", zoneAt(link.Rect{W: 1200, H: 800}, 410, 300), link.Rect{W: 800, H: 800})
	check(t, "the last", zoneAt(link.Rect{W: 1200, H: 800}, 1190, 300), link.Rect{X: 800, W: 400, H: 800})
	check(t, "on its side", zoneAt(link.Rect{W: 800, H: 1200}, 300, 10), link.Rect{W: 800, H: 400})

	l := begin()
	l.opened(1, 0)
	l.Handle(link.Report{Press: &link.Press{Window: 1, On: "bar", X: 500, Y: 260}})
	s := *l.Handle(link.Report{Drag: &link.Point{X: 150, Y: 300}, Zones: true}).Scene
	check(t, "guide", *s.Guide, link.Rect{W: 333, H: 800})
	s = *l.Handle(link.Report{Drop: true}).Scene
	check(t, "in the zone", rectOf(t, s, 1), link.Rect{W: 333, H: 800})
}

func TestTabs(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	s := l.opened(2, 0)
	at := rectOf(t, s, 1)
	s = l.keys("Super+g")
	check(t, "one frame", ids(s), []uint32{2})
	check(t, "where the first was", rectOf(t, s, 2), at)
	p, _ := place(s, 2)
	check(t, "tabs", p.Tabs, []uint32{1, 2})
	s = l.keys("Super+bracketright")
	check(t, "the other tab", ids(s), []uint32{1})
	check(t, "keyboard", s.Focus, uint32(1))
	s = *l.Handle(link.Report{Wish: &link.Wish{Window: 2, What: "activate"}}).Scene
	check(t, "a press on a tab", ids(s), []uint32{2})
	l.opened(3, 0)
	l.Handle(link.Report{Wish: &link.Wish{Window: 2, What: "activate"}})
	s = l.keys("Super+g") // 2 goes over to 3
	p, _ = place(s, 2)
	check(t, "moved over", p.Tabs, []uint32{3, 2})
	check(t, "1 alone", l.windows[1].Group, uint32(0))
	s = *l.Handle(link.Report{Closed: 3}).Scene
	check(t, "the last tab", ids(s), []uint32{1, 2})
	check(t, "no tabs", l.windows[2].Group, uint32(0))
	l.opened(5, 0)
	l.keys("Super+g")
	s = l.keys("Super+Shift+g")
	check(t, "out again", len(s.Windows), 3)
}

func TestStick(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	l.opened(2, 0)
	s := l.keys("Super+p", "Super+2")
	check(t, "on every workspace", ids(s), []uint32{2})
	check(t, "keyboard", s.Focus, uint32(2))
	l.keys("Super+1")
	s = *l.Handle(link.Report{Wish: &link.Wish{Window: 1, What: "activate"}}).Scene
	check(t, "under", ids(s), []uint32{2, 1})
	l.Handle(link.Report{Wish: &link.Wish{Window: 2, What: "activate"}})
	l.keys("Super+o")
	s = *l.Handle(link.Report{Wish: &link.Wish{Window: 1, What: "activate"}}).Scene
	check(t, "kept above", ids(s), []uint32{1, 2})
}

func TestStages(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	l.opened(2, 0)
	s := l.keys("Super+t", "Super+t", "Super+t")
	check(t, "mode", s.Mode, "stages")
	check(t, "one in front", ids(s), []uint32{2})
	check(t, "the other waits", len(s.Stages), 1)
	check(t, "at the side", s.Stages[0].Windows, []uint32{1})
	check(t, "out of the way", rectOf(t, s, 2).X >= railWidth, true)
	s = *l.Handle(link.Report{Pick: 1}).Scene
	check(t, "picked", ids(s), []uint32{1})
	check(t, "and the other waits", s.Stages[0].Windows, []uint32{2})
	s = l.keys("Super+j")
	check(t, "together", ids(s), []uint32{2, 1})
	check(t, "nothing waits", len(s.Stages), 0)
	s = l.keys("Super+Shift+j")
	check(t, "alone again", ids(s), []uint32{1})
	s = *l.Handle(link.Report{Closed: 1}).Scene
	check(t, "the next stage comes", ids(s), []uint32{2})
	check(t, "keyboard", s.Focus, uint32(2))
}

func TestOverview(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	l.opened(2, 0)
	l.opened(3, 0)
	s := l.keys("Super+w")
	if s.Overview == nil || len(s.Overview.Cells) != 3 {
		t.Fatalf("overview: %+v", s.Overview)
	}
	check(t, "begins with the one in use", s.Overview.Cells[s.Overview.At].ID, uint32(3))
	for _, c := range s.Overview.Cells {
		if c.X < 0 || c.Y < 0 || c.X+c.W > 1000 || c.Y+c.H > 800 {
			t.Errorf("cell out of the screen: %v", c)
		}
	}
	s = l.keys("Left")
	check(t, "moved", s.Overview.Cells[s.Overview.At].ID != 3, true)
	chosen := s.Overview.Cells[s.Overview.At].ID
	s = l.keys("Return")
	check(t, "closed", s.Overview == nil, true)
	check(t, "chosen", s.Focus, chosen)
	l.keys("Super+w")
	s = *l.Handle(link.Report{Pick: 1}).Scene
	check(t, "picked", s.Focus, uint32(1))
	check(t, "and closed", s.Overview == nil, true)
	s = l.keys("Super+w", "Escape")
	check(t, "escape", s.Overview == nil, true)
	check(t, "keyboard stays", s.Focus, uint32(1))
}

// After a crash of the logic, every arrangement is as it was.
func TestArrangementAgain(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	l.opened(2, 0)
	l.opened(3, 0)
	l.keys("Super+g", "Super+t", "Super+r")
	before := l.keys("Super+p")
	hello := &link.Hello{Screens: l.screens, Note: before.Note}
	for _, id := range l.order {
		w := l.windows[id].is
		w.Shown = true
		hello.Windows = append(hello.Windows, w)
	}
	again := New()
	s := *again.Handle(link.Report{Hello: hello}).Scene
	check(t, "windows", s.Windows, before.Windows)
	check(t, "mode", s.Mode, before.Mode)
}

// Windows in depth: the one chosen in front, the others behind it, higher up and smaller.
func TestDepth(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	l.opened(2, 0)
	l.opened(3, 0)
	s := l.keys("Super+Shift+w")
	o := s.Overview
	if o == nil || !o.Depth || len(o.Cells) != 3 {
		t.Fatalf("in depth: %+v", o)
	}
	check(t, "the one in use in front", o.Cells[o.At].ID, uint32(3))
	front := o.Cells[o.At].Rect
	for i, c := range o.Cells {
		if c.X < 0 || c.Y < 0 || c.X+c.W > 1000 || c.Y+c.H > 800 {
			t.Errorf("cell out of the screen: %v", c)
		}
		if i != o.At && (c.Y+c.H >= front.Y+front.H || c.W >= front.W) {
			t.Errorf("%v is not behind %v", c, front)
		}
	}
	s = l.keys("Tab")
	check(t, "the next comes to the front", s.Overview.Cells[s.Overview.At].ID, uint32(2))
	check(t, "and is the largest", s.Overview.Cells[s.Overview.At].W > s.Overview.Cells[0].W, true)
	s = l.keys("Left", "Left")
	check(t, "around", s.Overview.Cells[s.Overview.At].ID, uint32(1))
	s = l.keys("Return")
	check(t, "chosen", s.Focus, uint32(1))
	s = l.keys("Super+w")
	check(t, "the other overview is side by side", s.Overview.Depth, false)
}

// Three fingers on a touchpad move between workspaces and in and out of the overview.
func TestSwipes(t *testing.T) {
	l := begin()
	l.opened(1, 0)
	s := l.keys("Swipe left")
	check(t, "next workspace", l.space, 1)
	s = l.keys("Swipe right", "Swipe right")
	check(t, "back, and no further", l.space, 0)
	s = l.keys("Swipe up")
	check(t, "overview", s.Overview != nil, true)
	s = l.keys("Swipe up")
	check(t, "stays", s.Overview != nil, true)
	s = l.keys("Swipe down")
	check(t, "gone", s.Overview == nil, true)
	s = l.keys("Swipe down")
	check(t, "still gone", s.Overview == nil, true)
}

// Workspaces arrange their windows as Settings says at first; one changed by hand stays.
func TestSetArrange(t *testing.T) {
	l := New()
	l.setArrange("tile")
	for i, m := range l.modes {
		if m != "tile" {
			t.Fatalf("workspace %d is %q", i, m)
		}
	}
	l.modes[2] = "strip"
	l.setArrange("")
	if l.modes[0] != "" || l.modes[2] != "strip" {
		t.Fatal(l.modes)
	}
	l.setArrange("sideways")
	if l.arrange != "" {
		t.Fatal("an unknown way was taken")
	}
}

// A window's menu on the dock moves it to another workspace, or shows its app's windows.
func TestSpaceAndExpose(t *testing.T) {
	l := withStore(memory{})
	l.app(1, "files")
	l.app(2, "terminal")
	l.app(3, "files")
	s := *l.Handle(link.Report{Wish: &link.Wish{Window: 3, What: "expose"}}).Scene
	if s.Overview == nil || len(s.Overview.Cells) != 2 {
		t.Fatalf("one app's windows: %+v", s.Overview)
	}
	for _, c := range s.Overview.Cells {
		check(t, "only files", c.ID == 1 || c.ID == 3, true)
	}
	check(t, "begins with it", s.Overview.Cells[s.Overview.At].ID, uint32(3))
	s = l.keys("Escape", "Super+w")
	check(t, "all again", len(s.Overview.Cells), 3)
	l.keys("Escape")
	s = *l.Handle(link.Report{Wish: &link.Wish{Window: 1, What: "space", Space: 3}}).Scene
	for _, w := range s.All {
		want := 1
		if w.ID == 1 {
			want = 3
		}
		check(t, "workspace", w.Space, want)
	}
	s = *l.Handle(link.Report{Wish: &link.Wish{Window: 2, What: "space", Space: 11}}).Scene
	for _, w := range s.All {
		if w.ID == 2 {
			check(t, "no such workspace", w.Space, 1)
		}
	}
}
