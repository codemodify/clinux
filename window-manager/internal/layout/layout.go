// Package layout decides where windows go. It sees no screen and no app: reports come in,
// and the arrangement goes out.
package layout

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/codemodify/codalinux/window-manager/internal/link"
)

const (
	spaces    = 10
	leastW    = 160
	leastH    = 80
	barHeight = 32 // this much of a window always stays within reach
	magnet    = 10 // from here on a window sticks to the edge of the screen
	pull      = 8  // how far a full-size window is dragged before it comes loose
)

// window is a window and what was decided about it. The exported part outlives us, in the
// note that the display keeps.
type window struct {
	is link.Window

	Space      int
	Screen     string
	Normal     link.Rect // when it is neither of these:
	Maximized  bool
	Fullscreen bool
	Minimized  bool
	Side       int   // edges it is snapped to: one for a half, two for a quarter
	Away       *away `json:",omitempty"`
	Keep       int   // edges that stay when the app takes another size
}

func (w *window) loose() bool { return !w.Maximized && !w.Fullscreen && w.Side == 0 }

type drag struct {
	id     uint32
	edge   int // 0 moves the window
	x, y   int // where it began
	from   link.Rect
	stuck  bool        // it was full size, and is not loose yet
	side   int         // where it goes when let go; -1 for full size
	over   link.Screen // and on which screen
	guided bool
}

// Layout is the whole state.
type Layout struct {
	screens []link.Screen
	windows map[uint32]*window
	order   []uint32 // bottom to top
	recent  []uint32 // the last used first
	focus   uint32
	space   int

	drag   *drag
	choice []uint32
	at     int
}

// note is what the display keeps for us.
type note struct {
	Windows map[uint32]*window
	Recent  []uint32
	Space   int
	Screens []link.Screen
}

func New() *Layout { return &Layout{windows: map[uint32]*window{}} }

// Handle takes a report and gives the answer to it.
func (l *Layout) Handle(r link.Report) link.Answer {
	a := link.Answer{N: r.N}
	switch {
	case r.Hello != nil:
		l.hello(r.Hello)
		a.Shortcuts = shortcuts()
	case r.Opened != nil:
		l.open(*r.Opened, r.At)
	case r.Screens != nil:
		l.rescreen(r.Screens)
	case r.Changed != nil:
		l.change(*r.Changed)
	case r.Closed != 0:
		l.close(r.Closed)
	case r.Wish != nil:
		l.wish(*r.Wish)
	case r.Press != nil:
		l.press(*r.Press)
	case r.Drag != nil:
		l.move(r.Drag.X, r.Drag.Y)
	case r.Drop:
		l.drop()
	case r.Visit != 0:
		l.visit(r.Visit - 1)
	case r.Key != "":
		l.key(r.Key, &a)
	case r.Let:
		l.choose()
	}
	if w := l.windows[l.focus]; w != nil && !l.visible(w) {
		l.refocus() // nobody types into a window that is not there
	}
	a.Scene = l.scene()
	return a
}

func (l *Layout) hello(h *link.Hello) {
	*l = *New()
	l.screens = h.Screens
	var n note
	if json.Unmarshal(h.Note, &n) == nil {
		l.space = min(max(n.Space, 0), spaces-1)
	}
	for _, is := range h.Windows {
		w := n.Windows[is.ID]
		if w == nil && !is.Shown {
			l.open(is, nil) // it came while nobody was here
			continue
		}
		if w == nil {
			w = &window{Space: l.space, Normal: is.Place, Screen: l.screenOf(is.Place).Name}
		}
		w.is = l.checked(is)
		l.windows[is.ID] = w
		l.order = append(l.order, is.ID)
	}
	// Those the note does not know came last, so they were used last.
	for _, id := range slices.Backward(l.order) {
		if n.Windows[id] == nil && !slices.Contains(l.recent, id) {
			l.recent = append(l.recent, id)
		}
	}
	for _, id := range append(n.Recent, l.order...) {
		if l.windows[id] != nil && !slices.Contains(l.recent, id) {
			l.recent = append(l.recent, id)
		}
	}
	if len(n.Screens) > 0 { // they may have changed meanwhile
		l.screens = n.Screens
		l.rescreen(h.Screens)
	}
	l.refocus()
}

// checked drops a parent that belongs to the window itself, so that going from parent to
// parent always ends.
func (l *Layout) checked(is link.Window) link.Window {
	for p := is.Parent; p != 0; {
		if p == is.ID {
			is.Parent = 0
			break
		}
		w := l.windows[p]
		if w == nil {
			break
		}
		p = w.is.Parent
	}
	return is
}

// visible says whether a window is on the screen now.
func (l *Layout) visible(w *window) bool {
	for p := w; p != nil; p = l.windows[p.is.Parent] {
		if p.Minimized {
			return false
		}
	}
	return w.Space == l.space
}

func (l *Layout) open(is link.Window, at *link.Point) {
	is = l.checked(is)
	w := &window{is: is, Space: l.space}
	// On the screen that is being used.
	if parent, f := l.windows[is.Parent], l.windows[l.focus]; parent != nil {
		w.Screen = parent.Screen
	} else if at != nil {
		w.Screen = l.screenAt(at.X, at.Y).Name
	} else if f != nil {
		w.Screen = f.Screen
	} else {
		w.Screen = l.screenAt(0, 0).Name
	}
	area, size := l.area(w.Screen), is.Place
	size.W, size.H = min(size.W, area.W), min(size.H, area.H)
	over := area
	parent := l.windows[is.Parent]
	if parent != nil {
		w.Space, over = parent.Space, l.rect(parent)
	}
	place := func(x, y int) link.Rect {
		return link.Rect{X: max(min(x, area.X+area.W-size.W), area.X), Y: max(min(y, area.Y+area.H-size.H), area.Y), W: size.W, H: size.H}
	}
	x, y := over.X+(over.W-size.W)/2, over.Y+(over.H-size.H)/2
	w.Normal = place(x, y)
	for range 20 {
		taken := parent == nil && slices.ContainsFunc(l.order, func(id uint32) bool {
			o := l.windows[id]
			return o.Space == w.Space && o.Normal.X == w.Normal.X && o.Normal.Y == w.Normal.Y
		})
		if !taken {
			break
		}
		x, y = x+barHeight, y+barHeight
		w.Normal = place(x, y)
	}
	l.windows[is.ID] = w
	l.order = append(l.order, is.ID)
	l.activate(is.ID)
}

// change takes up what the app has changed by itself: its size, its name.
func (l *Layout) change(is link.Window) {
	w := l.windows[is.ID]
	if w == nil {
		return
	}
	w.is = l.checked(is)
	if dragged := l.drag != nil && l.drag.id == is.ID; !w.loose() || dragged {
		return
	}
	if w.Keep&link.Right != 0 {
		w.Normal.X += w.Normal.W - is.Place.W
	}
	if w.Keep&link.Bottom != 0 {
		w.Normal.Y += w.Normal.H - is.Place.H
	}
	w.Normal.W, w.Normal.H = is.Place.W, is.Place.H
	w.Normal = l.reach(w.Normal)
	l.settle(w)
}

// reach keeps enough of a window on the screen to take hold of it.
func (l *Layout) reach(n link.Rect) link.Rect {
	s, some := l.screenOf(n).Area, 2*barHeight
	n.Y = max(min(n.Y, s.Y+s.H-barHeight), s.Y)
	n.X = max(min(n.X, s.X+s.W-some), s.X+min(some, n.W)-n.W)
	return n
}

func (l *Layout) close(id uint32) {
	w := l.windows[id]
	if w == nil {
		return
	}
	same := func(o uint32) bool { return o == id }
	delete(l.windows, id)
	l.order, l.recent = slices.DeleteFunc(l.order, same), slices.DeleteFunc(l.recent, same)
	if i := slices.Index(l.choice, id); i >= 0 {
		l.choice = slices.Delete(l.choice, i, i+1)
		if l.at > i || l.at == len(l.choice) {
			l.at = max(l.at-1, 0)
		}
	}
	if l.drag != nil && l.drag.id == id {
		l.drag = nil
	}
	if l.focus == id {
		l.focus = 0
		if p := l.windows[w.is.Parent]; p != nil && l.visible(p) {
			l.activate(w.is.Parent)
		} else {
			l.refocus()
		}
	}
}

// refocus gives the keyboard to the window used last, of those on the screen.
func (l *Layout) refocus() {
	for _, id := range l.recent {
		if l.visible(l.windows[id]) {
			l.activate(id)
			return
		}
	}
	l.focus = 0
}

// activate brings a window to the front, wherever it is, and gives it the keyboard.
func (l *Layout) activate(id uint32) {
	w := l.windows[id]
	if w == nil {
		return
	}
	for p := w; p != nil; p = l.windows[p.is.Parent] {
		p.Minimized = false
	}
	l.space, l.focus = w.Space, id
	l.recent = append([]uint32{id}, slices.DeleteFunc(l.recent, func(o uint32) bool { return o == id })...)
	// The window it belongs to comes along, and everything that belongs to that.
	root := id
	for l.windows[l.windows[root].is.Parent] != nil {
		root = l.windows[root].is.Parent
	}
	family := map[uint32]bool{root: true}
	for grown := true; grown; {
		grown = false
		for _, o := range l.order {
			if !family[o] && family[l.windows[o].is.Parent] {
				family[o], grown = true, true
			}
		}
	}
	var below, above []uint32
	for _, o := range l.order {
		if family[o] {
			above = append(above, o)
		} else {
			below = append(below, o)
		}
	}
	// A window is never above its own dialogs.
	slices.SortStableFunc(above, func(a, b uint32) int { return l.depth(a) - l.depth(b) })
	l.order = append(below, above...)
}

func (l *Layout) depth(id uint32) int {
	n := 0
	for w := l.windows[id]; l.windows[w.is.Parent] != nil; n++ {
		w = l.windows[w.is.Parent]
	}
	return n
}

func (l *Layout) wish(wish link.Wish) {
	w := l.windows[wish.Window]
	if w == nil {
		return
	}
	switch wish.What {
	case "maximize":
		w.Maximized, w.Side = wish.On, 0
	case "turn":
		w.Maximized, w.Side = !w.Maximized, 0
	case "fullscreen":
		if w.Fullscreen = wish.On; wish.On && l.has(wish.Screen) {
			w.Screen = wish.Screen
		}
	case "minimize":
		l.minimize(w)
	case "activate":
		l.activate(wish.Window)
	}
}

func (l *Layout) minimize(w *window) {
	w.Minimized = true
	if f := l.windows[l.focus]; f == nil || !l.visible(f) {
		l.refocus()
	}
}

// part is the part of a screen at one or two edges; at -1, all of it.
func part(r link.Rect, side int) link.Rect {
	if side < 0 {
		return r
	}
	if side&(link.Left|link.Right) != 0 {
		half := r.W / 2
		if side&link.Right != 0 {
			r.X, r.W = r.X+half, r.W-half
		} else {
			r.W = half
		}
	}
	if side&(link.Top|link.Bottom) != 0 {
		half := r.H / 2
		if side&link.Bottom != 0 {
			r.Y, r.H = r.Y+half, r.H-half
		} else {
			r.H = half
		}
	}
	return r
}

func (l *Layout) rect(w *window) link.Rect {
	switch {
	case w.Fullscreen:
		return l.full(w.Screen)
	case w.Maximized:
		return l.area(w.Screen)
	case w.Side != 0:
		return part(l.area(w.Screen), w.Side)
	}
	return w.Normal
}

func (l *Layout) scene() *link.Scene {
	s := &link.Scene{Focus: l.focus, Windows: []link.Place{}}
	for _, id := range l.order {
		w := l.windows[id]
		if !l.visible(w) {
			continue
		}
		p := link.Place{ID: id, Rect: l.rect(w), Maximized: w.Maximized, Fullscreen: w.Fullscreen, Tiled: w.Side}
		if w.loose() {
			p.Keep = w.Keep
		}
		s.Windows = append(s.Windows, p)
	}
	if l.drag != nil && l.drag.guided {
		r := part(l.drag.over.Area, l.drag.side)
		s.Guide = &r
	}
	if len(l.choice) > 0 {
		s.Choice = &link.Choice{Windows: l.choice, At: l.at}
	}
	s.Space, s.All = l.space+1, []link.Where{}
	for _, id := range slices.Sorted(maps.Keys(l.windows)) {
		w := l.windows[id]
		s.All = append(s.All, link.Where{ID: id, Space: w.Space + 1, Screen: w.Screen, Minimized: w.Minimized})
	}
	s.Note, _ = json.Marshal(note{l.windows, l.recent, l.space, l.screens})
	return s
}
