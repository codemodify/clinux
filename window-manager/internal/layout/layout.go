// Package layout decides where windows go. It sees no screen and no app: reports come in,
// and the arrangement goes out.
package layout

import (
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/link"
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

	Sticky bool     `json:",omitempty"` // on every workspace
	Above  bool     `json:",omitempty"` // kept above the others
	Float  bool     `json:",omitempty"` // loose where the others are tiled
	Group  uint32   `json:",omitempty"` // the first of the windows it shares a frame with, as tabs
	Tabs   []uint32 `json:",omitempty"` // of the first: all of them, in order
	Front  uint32   `json:",omitempty"` // of the first: the one that is shown
	Stage  int      `json:",omitempty"`
	Width  int      `json:",omitempty"` // in a strip, in hundredths of the screen
	Fixed  bool     `json:",omitempty"` // its size was given to it, and the app does not change it
	Secret bool     `json:",omitempty"` // not shown in what is shared with others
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

	zone  *link.Rect // where it goes in, while Ctrl is held
	tile  bool       // it is one of the tiles, and changes place with another
	now   link.Rect  // where a tile is while it is dragged
	swap  uint32     // the tile it goes beside, or in a strip changes place with
	onto  int        // the side of that tile it goes to, when tiled
	ratio bool       // the edge between the large tile and the others is dragged
	width bool       // the edge of a window in a strip
}

// Layout is the whole state.
type Layout struct {
	// bound is which shortcut each set of keys is, by the name it came with; own are the
	// person's own shortcuts, each a program to start. Both from Settings, through the
	// display.
	bound map[string]string
	own   map[string][]string

	screens []link.Screen
	windows map[uint32]*window
	order   []uint32 // bottom to top
	recent  []uint32 // the last used first
	focus   uint32
	space   int

	drag   *drag
	choice []uint32
	at     int

	modes    [spaces]string    // how each workspace is arranged
	arrange  string            // how a workspace is arranged at first
	ratio    [spaces]int       // how much of the screen the large tile has, in hundredths
	stage    [spaces]int       // the stage in front
	stages   int               // the last stage given
	line     []uint32          // the order of the tiles and of the strip
	trees    map[string]*split // how the tiles of a workspace on a screen split its room
	scroll   map[string]int    // how far each strip is moved along
	overview bool
	piled    bool   // the overview shows the windows one behind the other
	seen     int    // the window chosen in the overview
	search   string // typed in the overview
	oneApp   string // the only app the overview shows, when it was asked for one app's windows

	// Store keeps the session, the saved sets and the rules; Now says the time. Both may be nil.
	Store   Store
	Now     func() time.Time
	waiting []waiting // places for windows of apps that are being started again
	session []byte    // as it was last kept
	begun   bool
	undone  [][]byte // how the windows were, the last change last
	redone  [][]byte
	pressed []byte   // how they were when a drag began
	cleared []uint32 // moved out of the way to show the desktop
}

// note is what the display keeps for us.
type note struct {
	Windows map[uint32]*window
	Recent  []uint32
	Space   int
	Screens []link.Screen
	Modes   [spaces]string
	Ratio   [spaces]int
	Stage   [spaces]int
	Stages  int
	Line    []uint32
	Scroll  map[string]int
}

func New() *Layout {
	return &Layout{windows: map[uint32]*window{}, scroll: map[string]int{}, trees: map[string]*split{}}
}

// Handle takes a report and gives the answer to it.
func (l *Layout) Handle(r link.Report) link.Answer {
	a := link.Answer{N: r.N}
	undoable := r.Key != "" && !l.overview && r.Key != "Super+z" && r.Key != "Super+Shift+z" ||
		r.Wish != nil && r.Wish.What != "activate" || r.Press != nil && r.Press.Twice
	var before []byte
	if undoable {
		before = l.mark()
	}
	switch {
	case r.Hello != nil:
		fresh := len(r.Hello.Windows) == 0 && len(r.Hello.Note) == 0
		l.hello(r.Hello)
		a.Shortcuts = l.shortcuts()
		if fresh {
			l.restore(&a)
		}
		l.begun = true
	case r.Keys != nil:
		l.setKeys(r.Keys)
		a.Shortcuts = l.shortcuts()
	case r.Arrange != nil:
		l.setArrange(*r.Arrange)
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
		l.pressed = l.mark()
		l.press(*r.Press)
	case r.Drag != nil:
		l.move(r.Drag.X, r.Drag.Y, r.Zones)
	case r.Pick != 0:
		l.overview = false
		l.activate(r.Pick)
	case r.Drop:
		l.drop()
		if l.pressed != nil {
			l.remember(l.pressed)
			l.pressed = nil
		}
	case r.Visit != 0:
		l.visit(r.Visit - 1)
	case r.Key != "":
		l.key(r.Key, &a)
	case r.Let:
		l.choose()
	}
	if l.keepStage() || l.windows[l.focus] != nil && !l.visible(l.windows[l.focus]) {
		l.refocus() // nobody types into a window that is not there
	}
	if before != nil {
		l.remember(before)
	}
	a.Scene = l.scene()
	l.keepSession()
	return a
}

func (l *Layout) hello(h *link.Hello) {
	store, now := l.Store, l.Now
	*l = *New()
	l.Store, l.Now = store, now
	l.setKeys(h.Keys)
	l.screens = h.Screens
	var n note
	l.setArrange(h.Arrange)
	if json.Unmarshal(h.Note, &n) == nil {
		l.space = min(max(n.Space, 0), spaces-1)
		l.modes, l.ratio, l.stage, l.stages = n.Modes, n.Ratio, n.Stage, n.Stages
		maps.Copy(l.scroll, n.Scroll)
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
	l.tidy()
	for _, id := range append(n.Line, l.order...) {
		w := l.windows[id]
		if w == nil || l.parent(w) != nil || w.Group != 0 && w.Group != id || slices.Contains(l.line, id) {
			continue // tabs have the place of their first
		}
		l.line = append(l.line, id)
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
	root := l.root(w)
	if g := l.windows[root.Group]; g != nil && g.Front != root.is.ID {
		return false // a tab behind another
	}
	if root.Sticky {
		return true
	}
	return w.Space == l.space && (l.modes[l.space] != "stages" || root.Stage == l.stage[l.space])
}

// root is the window that a dialog belongs to, or the window itself.
func (l *Layout) root(w *window) *window {
	for p := l.parent(w); p != nil; p = l.parent(w) {
		w = p
	}
	return w
}

func (l *Layout) parent(w *window) *window { return l.windows[w.is.Parent] }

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
	if parent != nil {
		w.Stage = parent.Stage
	} else {
		l.stages++
		w.Stage = l.stages
		at := len(l.line)
		if f := l.windows[l.focus]; f != nil && l.modes[w.Space] == "strip" {
			if i := slices.Index(l.line, l.slot(l.root(f))); i >= 0 {
				at = i + 1 // beside the one in use
			}
		}
		l.line = slices.Insert(l.line, at, is.ID)
	}
	l.windows[is.ID] = w
	l.order = append(l.order, is.ID)
	if l.arrive(w) {
		l.activate(is.ID)
	} else {
		l.recent = append(l.recent, is.ID) // on another workspace, where a rule put it
	}
}

// change takes up what the app has changed by itself: its size, its name.
func (l *Layout) change(is link.Window) {
	w := l.windows[is.ID]
	if w == nil {
		return
	}
	w.is = l.checked(is)
	// It may have become a dialog of another window, or stopped being one.
	if inLine := slices.Contains(l.line, is.ID); l.parent(w) != nil {
		l.part(w)
		l.line = slices.DeleteFunc(l.line, func(o uint32) bool { return o == is.ID })
	} else if !inLine && w.Group == 0 {
		l.line = append(l.line, is.ID)
	}
	// A tile has the size the tiles give it, and keeps its own for later.
	if dragged := l.drag != nil && l.drag.id == is.ID; !w.loose() || dragged || l.takesPart(w) {
		return
	}
	if w.Fixed {
		return // the app answers the size it was given in a moment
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
	l.part(w)
	delete(l.windows, id)
	l.line = slices.DeleteFunc(l.line, same)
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
	root := l.root(w)
	if g := l.windows[root.Group]; g != nil && g.Front != root.is.ID {
		l.show(g, root)
	}
	if !root.Sticky {
		l.space = w.Space
		if l.modes[w.Space] == "stages" {
			l.stage[w.Space] = root.Stage
		}
	}
	l.focus = id
	l.recent = append([]uint32{id}, slices.DeleteFunc(l.recent, func(o uint32) bool { return o == id })...)
	// The window it belongs to comes along, and everything that belongs to that.
	family := map[uint32]bool{root.is.ID: true}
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
	case "space":
		if wish.Space >= 1 && wish.Space <= spaces {
			l.sendWindow(w, wish.Space-1)
		}
	case "expose":
		if l.overview {
			l.showAll(false)
		}
		l.showAll(false)
		l.oneApp = w.is.App
		l.seen = 0
		for i, c := range l.cells() {
			if c.ID == l.root(w).is.ID {
				l.seen = i
			}
		}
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
	if d := l.drag; d != nil && d.tile && d.id == w.is.ID {
		return d.now
	}
	room := l.room(w.Space, w.Screen)
	switch {
	case w.Fullscreen:
		return l.full(w.Screen)
	case w.Maximized:
		return room
	}
	if t, ok := l.tiles()[w.is.ID]; ok {
		return t.Rect
	}
	if w.Side != 0 {
		return part(room, w.Side)
	}
	n := w.Normal
	if p := l.parent(w); p != nil && l.takesPart(l.root(p)) && w.loose() {
		over := l.rect(p) // its tiled window has moved: it comes along
		n.X, n.Y = over.X+(over.W-n.W)/2, over.Y+(over.H-n.H)/2
		return inside(n, room)
	}
	if n.X < room.X { // out of the way of the stages
		n.X = room.X
	}
	return n
}

func (l *Layout) scene() *link.Scene {
	l.reveal()
	s := &link.Scene{Focus: l.focus, Windows: []link.Place{}}
	tiles := l.tiles()
	var above []link.Place
	for _, id := range l.order {
		w := l.windows[id]
		if !l.visible(w) {
			continue
		}
		root := l.root(w)
		p := link.Place{ID: id, Rect: l.rect(w), Maximized: w.Maximized, Fullscreen: w.Fullscreen, Tiled: w.Side, Over: root.Above, All: root.Sticky, Private: root.Secret}
		t, tiled := tiles[id]
		if tiled && !w.Maximized && !w.Fullscreen {
			if t.out {
				continue // past the edge of the screen, in a strip
			}
			p.Tiled, p.Clip = link.Top|link.Bottom|link.Left|link.Right, t.clip
		} else if w.loose() {
			p.Keep = w.Keep
		}
		if g := l.windows[w.Group]; g != nil {
			p.Tabs = slices.Clone(g.Tabs)
		}
		if root.Above {
			above = append(above, p)
		} else {
			s.Windows = append(s.Windows, p)
		}
	}
	s.Windows = append(s.Windows, above...)
	if d := l.drag; d != nil && d.zone != nil {
		s.Guide = d.zone
	} else if d != nil && d.swap != 0 && l.windows[d.swap] != nil {
		r := l.rect(l.windows[d.swap])
		if d.onto != 0 {
			r = part(r, d.onto) // the half of it that the window takes
		}
		s.Guide = &r
	} else if d != nil && d.guided {
		r := part(d.over.Area, d.side)
		s.Guide = &r
	}
	s.Mode = l.modes[l.space]
	if l.overview {
		s.Overview = &link.Overview{Cells: l.cells(), Search: l.search, Depth: l.piled}
		l.seen = min(max(l.seen, 0), max(len(s.Overview.Cells)-1, 0))
		s.Overview.At = l.seen
	}
	s.Stages = l.cards()
	if len(l.choice) > 0 {
		s.Choice = &link.Choice{Windows: l.choice, At: l.at}
	}
	s.Space, s.All = l.space+1, []link.Where{}
	for _, id := range slices.Sorted(maps.Keys(l.windows)) {
		w := l.windows[id]
		space := w.Space + 1
		if l.root(w).Sticky {
			space = l.space + 1
		}
		s.All = append(s.All, link.Where{ID: id, Space: space, Screen: w.Screen, Minimized: w.Minimized})
	}
	s.Note, _ = json.Marshal(note{l.windows, l.recent, l.space, l.screens, l.modes, l.ratio, l.stage, l.stages, l.line, l.scroll})
	return s
}
