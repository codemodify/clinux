package main

import (
	"encoding/json"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	ui "goframework.io/desktop-ui"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// The dock (docs/dock-study.md): the apps kept and those open, one picture each, on an
// edge of its own, never the panel's. At first it is at the left, small and floating,
// and goes when a window covers it, as Plank and DockX are; a click on an app with
// several windows lists them with their pictures, as DockX does. The apps kept are the
// panel's: while the dock is there, the panel does not show them.

// dockPrefs are how the person wants the dock, in a file of its own that Settings writes.
type dockPrefs struct {
	// Off is no dock: the panel shows the apps.
	Off bool `json:"off,omitempty"`
	// Edge is "left", the default, "right", "bottom" or "top"; on the panel's edge, it is
	// on the one across from it.
	Edge string `json:"edge,omitempty"`
	// Hide is "covered", the default (it goes while a window covers it), or "never"
	// (windows leave it room).
	Hide string `json:"hide,omitempty"`
	// Size is that of the pictures, 48 at first.
	Size int `json:"size,omitempty"`
	// Parts are those turned off: "launcher", "trash".
	Parts []string `json:"partsOff,omitempty"`
	// Magnify has the pictures grow in a wave under the pointer, as macOS's do.
	Magnify bool `json:"magnify,omitempty"`
	// Recent is how many apps used lately stay after their windows closed: 3 at first,
	// below 0 none.
	Recent int `json:"recent,omitempty"`
	// Screens is "all", the default (a dock on each, with its own windows), or "main"
	// (on the first screen only, with all windows).
	Screens string `json:"screens,omitempty"`
	// Labels has the apps' names beside their pictures, as a taskbar has them.
	Labels bool `json:"labels,omitempty"`
	// Spaces is "all", the default (windows of every workspace), or "this" (only those of
	// the workspace shown).
	Spaces string `json:"spaces,omitempty"`
	// Buttons are what a click, a middle click, Shift with a click and the wheel do on an
	// app, where not as at first (dockButtons).
	Buttons map[string]string `json:"buttons,omitempty"`
	// Bar has the panel show the apps too, as when there is no dock; at first only the dock
	// shows them.
	Bar bool `json:"bar,omitempty"`
	// Groups are sub-docks: apps behind one picture.
	Groups []dockGroup `json:"groups,omitempty"`
	// Looks are reflections, glow and tint.
	Looks dockLooks `json:"looks,omitempty"`
}

// dockButtons are what each button can do on an app, the first as at first.
var dockButtons = map[string][]string{
	// "auto": start it, bring it forward or put it away, or list its windows.
	"click":  {"auto", "list", "expose", "new"},
	"middle": {"new", "close", "away", "expose", "none"},
	"shift":  {"new", "close", "away", "expose", "none"},
	"wheel":  {"cycle", "none"},
}

// button is what a button does on an app.
func (dp dockPrefs) button(name string) string {
	if v := dp.Buttons[name]; slices.Contains(dockButtons[name], v) {
		return v
	}
	return dockButtons[name][0]
}

func dockFile() string { return filepath.Join(filepath.Dir(panelFile()), "dock.json") }

func (dp dockPrefs) size() int {
	if dp.Size < 24 || dp.Size > 128 {
		return 48
	}
	return dp.Size
}

func (dp dockPrefs) hides() bool { return dp.Hide != "never" }

func (dp dockPrefs) shows(part string) bool { return !slices.Contains(dp.Parts, part) }

// edge is where it is: never where the panel is.
func (dp dockPrefs) edge(panel string) string {
	e := dp.Edge
	if !slices.Contains(panelEdges, e) {
		e = "left"
	}
	if e == panel {
		e = map[string]string{"top": "bottom", "bottom": "top", "left": "right", "right": "left"}[e]
	}
	return e
}

func (dp dockPrefs) equal(o dockPrefs) bool {
	return dp.Off == o.Off && dp.Edge == o.Edge && dp.Hide == o.Hide && dp.size() == o.size() && slices.Equal(dp.Parts, o.Parts) && dp.Magnify == o.Magnify && dp.Recent == o.Recent && dp.Screens == o.Screens && dp.Labels == o.Labels && dp.Spaces == o.Spaces && maps.Equal(dp.Buttons, o.Buttons) && sameGroups(dp.Groups, o.Groups) && dp.Looks == o.Looks && dp.Bar == o.Bar
}

func (s *shell) dockOn() bool { return !s.dockPrefs.Off }

// readDockPrefs takes in the file again if it changed.
func (s *shell) readDockPrefs() {
	st, err := os.Stat(dockFile())
	var at time.Time
	if err == nil {
		at = st.ModTime()
	}
	if at.Equal(s.dockAt) {
		return
	}
	s.dockAt = at
	var dp dockPrefs
	if data, err := os.ReadFile(dockFile()); err == nil {
		json.Unmarshal(data, &dp)
	}
	if !dp.equal(s.dockPrefs) {
		s.dockPrefs = dp
		s.layPanels()
	}
}

const (
	dockPad = 6 // around the pictures, inside the dock
	dockGap = 6 // between the dock and the edge
)

// dock is the dock of one screen.
type dock struct {
	s       *shell
	screen  talk.Screen
	prefs   dockPrefs
	edge    string
	thin    bool // only the line that brings it back
	hover   bool
	win     *ui.Window
	bar     *dockBar
	apps    map[string]*tile
	groups  map[string]*tile // the sub-docks' pictures, by "group " and name
	start   *tile            // opens the launcher
	trash   *tile
	stack   *tile    // the downloads
	ids     []string // the apps in their order, as shown
	walking bool     // it has the keyboard
	order   []string // while an app is dragged, the order it makes
	held    *time.Timer
}

// thickness is how far it reaches into the screen.
func (dp dockPrefs) thickness() int { return dp.size() + 12 + 2*dockPad }

// magnified is how much larger the picture under the pointer is.
const magnified = 0.7

// reach is how far its window reaches: further than the dock, where pictures grow.
func (dp dockPrefs) reach() int {
	if dp.Magnify {
		return dp.thickness() + int(float32(dp.size()+12)*magnified)
	}
	return dp.thickness()
}

// place is where the dock's window is: all along its edge, between the panel's ends;
// only the dock itself in the middle of it is there for the pointer.
func (s *shell) dockPlace(x talk.Screen, edge string, thin bool) link.Rect {
	pp := s.panelPrefs
	pp.Hide = false
	_, e := pp.place(x.Area, false)
	in := link.From(e.Inside(x.Area.Image()))
	t := s.dockPrefs.reach()
	if thin {
		t = panelThin
	}
	g := dockGap
	if thin {
		g = 0
	}
	switch edge {
	case "left":
		return link.Rect{X: in.X + g, Y: in.Y, W: t, H: in.H}
	case "right":
		return link.Rect{X: in.X + in.W - g - t, Y: in.Y, W: t, H: in.H}
	case "top":
		return link.Rect{X: in.X, Y: in.Y + g, W: in.W, H: t}
	}
	return link.Rect{X: in.X, Y: in.Y + in.H - g - t, W: in.W, H: t}
}

// layDocks has a dock on each screen, as the person wants it, and adds the room it keeps.
func (s *shell) layDocks(strips map[string]link.Edges) {
	dp := s.dockPrefs
	here := map[string]bool{}
	for i, x := range s.state.Screens {
		if dp.Off || s.state.Locked {
			break
		}
		if dp.Screens == "main" && i > 0 {
			break
		}
		here[x.Name] = true
		edge := dp.edge(s.panelPrefs.edge())
		old := s.docks[x.Name]
		full := s.dockPlace(x, edge, false)
		island := full
		if old != nil && !old.thin && !old.bar.island.Empty() {
			island = old.islandOnScreen()
		}
		thin := dp.hides() && s.covered(x.Name, island) && (old == nil || !old.hover)
		if !dp.hides() {
			e := strips[x.Name]
			room := dp.thickness() + dockGap
			switch edge {
			case "left":
				e.Left += room
			case "right":
				e.Right += room
			case "top":
				e.Top += room
			default:
				e.Bottom += room
			}
			strips[x.Name] = e
		}
		if d := old; d != nil {
			if d.screen == x && !d.win.Closed() && d.prefs.equal(dp) && d.edge == edge && d.thin == thin {
				d.update()
				continue
			}
			d.win.Close()
		}
		d, err := s.newDock(x, dp, edge, thin)
		if err != nil {
			log.Printf("the dock of %s: %v", x.Name, err)
			continue
		}
		s.docks[x.Name] = d
	}
	for name, d := range s.docks {
		if !here[name] {
			d.win.Close()
			delete(s.docks, name)
		}
	}
}

func (s *shell) newDock(x talk.Screen, dp dockPrefs, edge string, thin bool) (*dock, error) {
	d := &dock{s: s, screen: x, prefs: dp, edge: edge, thin: thin, apps: map[string]*tile{}, groups: map[string]*tile{}}
	d.bar = newDockBar(edge)
	d.bar.thin = thin
	d.bar.magnify, d.bar.shelf = dp.Magnify, float32(dp.thickness())
	d.bar.hovered = d.hovered
	at := s.dockPlace(x, edge, thin)
	if !thin {
		side := float32(dp.size())
		d.start = newTile(markApps, "", "Apps (Super)", func() { s.do("launcher") })
		d.trash = newTile(style.IconTrash, "", "Trash", func() { s.run("clinux-open", trashFolder()) })
		d.stack = newTile(style.IconDownload, "", "Downloads", nil)
		d.stack.do = func() { s.toggle("downloads", func() *card { return d.downloads() }) }
		d.stack.dropped = func(paths []string) { d.s.run(append([]string{"clinux-open"}, paths...)...) }
		for _, t := range []*tile{d.start, d.trash, d.stack} {
			t.side, t.width, t.height, t.docked = side*0.6, side+12, side+12, d.bar
		}
		d.update()
	}
	w, err := s.window("dock", at, d.bar, 0, false)
	if err != nil {
		return nil, err
	}
	d.win = w
	d.bar.later = func(after time.Duration, fn func()) { w.AfterFunc(after, fn) }
	d.bar.placed = func() { w.AfterFunc(0, s.tellDocked) }
	w.AfterFunc(0, s.tellDocked)
	if !thin {
		d.bar.shaped = func() {
			w.AfterFunc(0, func() {
				// The dock, and the pictures grown past it while the pointer is on it.
				boxes := []paint2d.Rect{d.bar.island}
				if d.bar.wide {
					boxes = append(boxes, d.bar.grown()...)
				}
				r := float32(14)
				w.SetShapeFunc(func(size paint2d.Point, scale float32) *platform.Shape {
					p := &paint2d.Path{}
					for _, b := range boxes {
						p.AddRoundRect(paint2d.XYWH(b.Min.X*scale, b.Min.Y*scale, b.Dx()*scale, b.Dy()*scale), r*scale, r*scale)
					}
					return platform.NewShape(p)
				})
			})
		}
	}
	return d, nil
}

func trashFolder() string {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		data = filepath.Join(os.Getenv("HOME"), ".local", "share")
	}
	return filepath.Join(data, "Trash", "files")
}

// islandOnScreen is where the dock itself is, on the screen.
func (d *dock) islandOnScreen() link.Rect {
	at := d.s.dockPlace(d.screen, d.edge, false)
	i := d.bar.island
	return link.Rect{X: at.X + int(i.Min.X), Y: at.Y + int(i.Min.Y), W: int(i.Dx()), H: int(i.Dy())}
}

// dockApps are the apps of the dock in their order: those kept first, then those with
// windows on its screen, each with them.
func (d *dock) dockApps() (ids []string, windows map[string][]talk.Window) {
	s := d.s
	windows = map[string][]talk.Window{}
	ids = slices.Clone(s.panelPrefs.Pinned)
	if d.order != nil {
		ids = slices.Clone(d.order)
	}
	for _, w := range s.state.Windows {
		if w.Screen != d.screen.Name && len(s.state.Screens) > 1 && d.prefs.Screens != "main" {
			continue
		}
		if d.prefs.Spaces == "this" && w.Space != s.state.Space {
			continue
		}
		id := s.appID(w)
		windows[id] = append(windows[id], w)
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, windows
}

// update brings the dock up to date; what has not changed is left as it is.
func (d *dock) update() {
	s := d.s
	if d.thin {
		return
	}
	ids, windows := d.dockApps()
	side := float32(d.prefs.size())
	var order []widget.Component
	if d.prefs.shows("launcher") {
		order = append(order, d.start)
	}
	var shown []string
	for _, id := range ids {
		if d.prefs.groupOf(id) >= 0 && len(windows[id]) == 0 {
			continue // behind its group's picture
		}
		shown = append(shown, id)
		t := d.apps[id]
		if t == nil {
			id := id
			t = newTile(style.IconWindows, "", id, func() { d.press(id, "click") })
			t.side, t.width, t.height, t.dotsAt, t.docked = side, side+12, side+12, d.edge, d.bar
			t.menu = func(at paint2d.Point) { d.menu(t, id, at) }
			t.dragged = func(at paint2d.Point, done bool) { d.drag(id, at, done) }
			t.dropped = func(paths []string) { d.open(id, paths) }
			t.dragOver = func(over bool) { d.hold(id, t, over) }
			t.middle = func() { d.press(id, "middle") }
			t.shift = func() { d.press(id, "shift") }
			t.wheel = func(up bool) {
				if d.prefs.button("wheel") == "cycle" {
					d.cycle(id, up)
				}
			}
			d.apps[id] = t
		}
		name, pic := id, s.pictures.of(id)
		if a := s.appByID(id); a != nil {
			name = a.Name
			if p := s.pictures.of(a.Icon); p != nil {
				pic = p
			}
		}
		list := windows[id]
		if pic == nil && len(list) > 0 {
			if a := s.appOf(list[0].App); a != nil {
				if p := s.pictures.of(a.Icon); p != nil {
					pic = p
				}
			}
			if name == id && list[0].Title != "" && s.appOf(list[0].App) == nil {
				name = list[0].App
			}
		}
		if t.picture != pic {
			t.picture = pic
			t.Invalidate()
		}
		t.looks = &d.prefs.Looks
		mark := style.IconWindows
		if pic != nil {
			mark = style.IconNone
		}
		label := ""
		if d.prefs.Labels && !d.bar.upright() {
			label, t.widest = name, 200
		}
		t.set(mark, label, name)
		active := slices.ContainsFunc(list, func(w talk.Window) bool { return w.Active })
		t.flag(&t.on, active)
		if t.dots != len(list) {
			t.dots = len(list)
			t.Invalidate()
		}
		info := s.launchers[id]
		badge, progress := "", float32(-1)
		if info.count > 0 {
			badge = itoa(info.count)
		}
		if info.progress >= 0 && info.showProgress {
			progress = float32(info.progress)
		}
		if t.badge != badge || t.progress != progress {
			t.badge, t.progress = badge, progress
			t.Invalidate()
		}
		if want := info.urgent && !active; want != t.asks {
			t.asks = want
			if want {
				d.flash(t, 6)
			} else {
				t.flag(&t.alert, false)
			}
		}
		order = append(order, t)
	}
	for id := range d.apps {
		if !slices.Contains(ids, id) && !strings.HasPrefix(id, "applet ") && !slices.Contains(s.recentApps, id) {
			delete(d.apps, id)
		}
	}
	d.ids = shown
	// The sub-docks.
	for i, g := range d.prefs.Groups {
		order = append(order, d.groupTile(i, g))
	}
	for key := range d.groups {
		if !slices.ContainsFunc(d.prefs.Groups, func(g dockGroup) bool { return "group "+g.Name == key }) {
			delete(d.groups, key)
		}
	}
	// Apps used lately, after their windows closed.
	if recent := d.recent(ids, windows); len(recent) > 0 {
		order = append(order, newDockSeparator(d.edge))
		for _, id := range recent {
			order = append(order, d.recentTile(id))
		}
	}
	if extra := d.dockApplets(); len(extra) > 0 {
		order = append(order, newDockSeparator(d.edge))
		for _, t := range extra {
			order = append(order, t)
		}
	}
	tail := false
	if d.prefs.shows("downloads") {
		order = append(order, newDockSeparator(d.edge), d.stack)
		tail = true
	}
	if d.prefs.shows("trash") {
		mark := style.IconTrash
		tip := "Trash: empty"
		if f, err := os.Open(trashFolder()); err == nil {
			if names, _ := f.Readdirnames(1); len(names) > 0 {
				tip = "Trash: has things in it"
			}
			f.Close()
		}
		d.trash.set(mark, "", tip)
		if !tail {
			order = append(order, newDockSeparator(d.edge))
		}
		order = append(order, d.trash)
	}
	for _, c := range order {
		if t, ok := c.(*tile); ok && t.walk == nil {
			t.walk = func(by int) { d.walk(t, by) }
		}
	}
	d.bar.set(order)
	if d.win != nil && !d.win.Closed() {
		d.win.AfterFunc(0, s.tellDocked)
	}
}

// click on an app: it starts; its one window comes forward, or goes away if it is in
// front; several windows are listed with their pictures.
func (d *dock) click(id string) {
	s := d.s
	_, windows := d.dockApps()
	list := windows[id]
	switch len(list) {
	case 0:
		d.launch(id)
	case 1:
		if list[0].Active && !list[0].Minimized {
			s.send(talk.Order{Minimize: list[0].ID})
		} else {
			s.send(talk.Order{Activate: list[0].ID})
		}
	default:
		s.toggle("windows "+id, func() *card { return d.windowList(id, list) })
	}
}

// press does what a button is set to do on an app.
func (d *dock) press(id, button string) {
	s := d.s
	_, windows := d.dockApps()
	list := windows[id]
	what := d.prefs.button(button)
	if len(list) == 0 && what != "none" {
		what = "auto" // nothing to act on: it starts
	}
	switch what {
	case "auto":
		d.click(id)
	case "list":
		if len(list) == 1 {
			d.click(id)
		} else {
			s.toggle("windows "+id, func() *card { return d.windowList(id, list) })
		}
	case "expose":
		s.send(talk.Order{Wish: &link.Wish{Window: list[0].ID, What: "expose"}})
	case "new":
		d.another(id)
	case "close":
		front := list[len(list)-1]
		for _, w := range list {
			if w.Active {
				front = w
			}
		}
		s.send(talk.Order{Close: front.ID})
	case "away":
		for _, w := range list {
			if !w.Minimized {
				s.send(talk.Order{Minimize: w.ID})
			}
		}
	}
}

// launch starts an app, and its picture says so until a window comes.
func (d *dock) launch(id string) {
	if a := d.s.appByID(id); a != nil {
		d.s.start(*a)
	} else {
		d.s.startWindowApp(id)
	}
	if t := d.apps[id]; t != nil {
		t.flag(&t.faded, true)
		d.win.AfterFunc(2*time.Second, func() { t.flag(&t.faded, false) })
	}
}

// another is a middle click: a new window of the app.
func (d *dock) another(id string) {
	if a := d.s.appByID(id); a != nil && len(d.s.windowsOf(id)) > 0 {
		d.s.run(a.NewWindowCommand()...)
		return
	}
	d.launch(id)
}

// cycle is the wheel on an app: its windows come forward one after the other.
func (d *dock) cycle(id string, up bool) {
	_, windows := d.dockApps()
	list := windows[id]
	if len(list) == 0 {
		return
	}
	i := slices.IndexFunc(list, func(w talk.Window) bool { return w.Active })
	if up {
		i--
	} else {
		i++
	}
	i = (i + len(list)) % len(list)
	d.s.send(talk.Order{Activate: list[i].ID})
}

func (d *dock) menu(t *tile, id string, at paint2d.Point) {
	if lines := d.s.appLines(id, 0); len(lines) > 0 {
		widgets.ShowContextMenu(t, widget.ToWindow(t, paint2d.RectPts(at, at)).Min, lines...)
	}
}

// hovered brings a hidden dock back when the pointer comes to its line, and hides it
// again once the pointer has left it.
func (d *dock) hovered(in bool) {
	if !in || !d.prefs.hides() || d.hover {
		return
	}
	s := d.s
	d.hover = true
	s.layPanels()
	var check func()
	check = func() {
		now := s.docks[d.screen.Name]
		if now == nil || now.win.Closed() {
			return
		}
		if hovered(now.bar) || s.card != nil {
			now.win.AfterFunc(time.Second, check)
			return
		}
		now.hover, d.hover = false, false
		s.layPanels()
	}
	if now := s.docks[d.screen.Name]; now != nil {
		now.hover = true
		now.win.AfterFunc(2*time.Second, check)
	}
}

// dockBar lays the dock out: its parts in a line in the middle of its edge.
type dockBar struct {
	widget.Base
	edge    string
	thin    bool
	line    *widgets.FlexBox
	island  paint2d.Rect // where the dock is drawn, in the window
	hovered func(in bool)
	shaped  func() // the dock changed its size, or the pointer came or went
	// magnify has pictures grow under the pointer, past the dock (its shelf, so deep)
	// while wide.
	magnify bool
	shelf   float32
	wide    bool
	centers []float32 // of the parts along the dock, as they are at rest
	later   func(time.Duration, func())
	// lastGrown are the grown pictures the window's shape has.
	lastGrown []paint2d.Rect
	placed    func() // the parts have their places
}

func newDockBar(edge string) *dockBar {
	b := &dockBar{edge: edge}
	// Grown pictures keep to the edge, and grow away from it.
	align := map[string]layout.Align{"left": layout.AlignStart, "top": layout.AlignStart, "right": layout.AlignEnd}[edge]
	if edge == "bottom" || edge == "" {
		align = layout.AlignEnd
	}
	if edge == "left" || edge == "right" {
		b.line = widgets.NewColumn().WithGap(4).WithAlign(align)
	} else {
		b.line = widgets.NewRow().WithGap(4).WithAlign(align)
	}
	b.Init(b)
	b.Add(b.line)
	return b
}

func (b *dockBar) upright() bool { return b.edge == "left" || b.edge == "right" }

// set puts the parts in, if they are others.
func (b *dockBar) set(parts []widget.Component) {
	kids := b.line.Children()
	if slices.Equal(kids, parts) {
		return
	}
	b.line.ClearChildren()
	for _, c := range parts {
		b.line.Add(c)
	}
	b.RequestLayout()
	b.Invalidate()
}

func (b *dockBar) Measure(c layout.Constraints) paint2d.Point {
	return c.Constrain(paint2d.Pt(c.MaxW, c.MaxH))
}

func (b *dockBar) Arrange(r paint2d.Rect) {
	b.SetBounds(r)
	if b.thin {
		return
	}
	pad := style.Dip(b.Look(), dockPad)
	shelf := style.Dip(b.Look(), b.shelf)
	want := b.line.Measure(layout.Constraints{MaxW: r.Dx(), MaxH: r.Dy()})
	var at, island paint2d.Rect
	if b.upright() {
		h := min(want.Y, r.Dy()-2*pad)
		x := pad
		if b.edge == "right" {
			x = r.Dx() - pad - want.X
		}
		at = paint2d.XYWH(x, (r.Dy()-h)/2, want.X, h)
		island = paint2d.XYWH(0, at.Min.Y-pad, min(shelf, r.Dx()), at.Dy()+2*pad)
		if b.edge == "right" {
			island.Min.X, island.Max.X = r.Dx()-island.Dx(), r.Dx()
		}
	} else {
		w := min(want.X, r.Dx()-2*pad)
		y := r.Dy() - pad - want.Y
		if b.edge == "top" {
			y = pad
		}
		at = paint2d.XYWH((r.Dx()-w)/2, y, w, want.Y)
		island = paint2d.XYWH(at.Min.X-pad, r.Dy()-min(shelf, r.Dy()), at.Dx()+2*pad, min(shelf, r.Dy()))
		if b.edge == "top" {
			island.Min.Y, island.Max.Y = 0, island.Dy()
		}
	}
	b.line.Arrange(at)
	if b.placed != nil && !b.wide {
		b.placed()
	}
	if g := b.grown(); b.wide && b.shaped != nil && !slices.Equal(g, b.lastGrown) {
		b.lastGrown = g
		b.shaped() // the grown pictures moved
	}
	if !b.wide { // where each part is at rest, for the wave
		b.centers = b.centers[:0]
		origin := widget.ToWindow(b, paint2d.Rect{}).Min
		for _, c := range b.line.Children() {
			cb := widget.ToWindow(c, c.LocalBounds())
			cb.Min, cb.Max = cb.Min.Sub(origin), cb.Max.Sub(origin)
			if b.upright() {
				b.centers = append(b.centers, (cb.Min.Y+cb.Max.Y)/2)
			} else {
				b.centers = append(b.centers, (cb.Min.X+cb.Max.X)/2)
			}
		}
	}
	if island != b.island {
		b.island = island
		if b.shaped != nil {
			b.shaped()
		}
	}
}

func (b *dockBar) Paint(ctx *paint2d.Context) {
	if b.thin || b.island.Empty() {
		return
	}
	lk := b.Look()
	r := style.Dip(lk, 14)
	ctx.DrawRoundRect(b.island, r, r, paint2d.StrokePaint(lk.Palette().Text.WithAlpha(0.12), style.Dip(lk, 1)))
}

// wave grows the pictures near the pointer, at a place along the dock in the bar's own
// terms; at rest is all of them at their size.
func (b *dockBar) wave(along float32, rest bool) {
	if !b.magnify || b.thin {
		return
	}
	if rest && !b.wide {
		return
	}
	reach := style.Dip(b.Look(), b.shelf) * 2.2
	changed := false
	for i, c := range b.line.Children() {
		t, ok := c.(*tile)
		if !ok || i >= len(b.centers) {
			continue
		}
		z := float32(1)
		if !rest {
			if d := abs32(along - b.centers[i]); d < reach {
				x := 1 - d/reach
				z = 1 + magnified*x*x*(3-2*x) // smooth at both ends
			}
		}
		if t.zoom != z {
			t.zoom, changed = z, true
		}
	}
	if b.wide != !rest {
		b.wide = !rest
		if b.shaped != nil {
			b.shaped()
		}
	}
	if changed {
		b.line.RequestLayout()
		b.RequestLayout()
		b.Invalidate()
	}
}

// grown are where the pictures grown past the dock are, in the bar's terms.
func (b *dockBar) grown() []paint2d.Rect {
	var out []paint2d.Rect
	origin := widget.ToWindow(b, paint2d.Rect{}).Min
	for _, c := range b.line.Children() {
		if t, ok := c.(*tile); ok && t.zoom > 1 {
			r := widget.ToWindow(t, t.LocalBounds())
			r.Min, r.Max = r.Min.Sub(origin), r.Max.Sub(origin)
			out = append(out, r)
		}
	}
	return out
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// moved is the pointer on the dock or on one of its parts, at a place of the window.
func (b *dockBar) moved(at paint2d.Point) {
	at = at.Sub(widget.ToWindow(b, paint2d.Rect{}).Min)
	if b.upright() {
		b.wave(at.Y, false)
	} else {
		b.wave(at.X, false)
	}
}

// left checks, a moment after the pointer left a part, whether it left the dock.
func (b *dockBar) left() {
	if !b.magnify {
		return
	}
	if b.later == nil {
		return
	}
	b.later(50*time.Millisecond, func() {
		if !hovered(b) {
			b.wave(0, true)
		}
	})
}

func (b *dockBar) MouseMove(e widget.MouseEvent) bool {
	b.moved(widget.ToWindow(b, paint2d.RectPts(e.Pos, e.Pos)).Min)
	return false
}

func (b *dockBar) MouseExit() {
	b.Base.MouseExit()
	b.left()
}

func (b *dockBar) MouseEnter() {
	b.Base.MouseEnter()
	if b.hovered != nil {
		b.hovered(true)
	}
}

// dockSeparator is a short line between parts of the dock.
type dockSeparator struct {
	widget.Base
	upright bool
}

func newDockSeparator(edge string) *dockSeparator {
	s := &dockSeparator{upright: edge == "left" || edge == "right"}
	s.Init(s)
	return s
}

func (s *dockSeparator) Measure(c layout.Constraints) paint2d.Point {
	d := style.Dip(s.Look(), 9)
	if s.upright {
		return c.Constrain(paint2d.Pt(style.Dip(s.Look(), 40), d))
	}
	return c.Constrain(paint2d.Pt(d, style.Dip(s.Look(), 40)))
}

func (s *dockSeparator) Paint(ctx *paint2d.Context) {
	b := s.LocalBounds()
	ink := paint2d.Fill(s.Look().Palette().Text.WithAlpha(0.2))
	one := style.Dip(s.Look(), 1)
	if s.upright {
		ctx.DrawRect(paint2d.XYWH(b.Dx()*0.2, b.Dy()/2, b.Dx()*0.6, one), ink)
	} else {
		ctx.DrawRect(paint2d.XYWH(b.Dx()/2, b.Dy()*0.2, one, b.Dy()*0.6), ink)
	}
}

// drag moves an app along the dock; let go there, it is kept there. Let go well off the
// dock, it is no longer kept.
func (d *dock) drag(id string, at paint2d.Point, done bool) {
	s := d.s
	ids, _ := d.dockApps()
	origin := widget.ToWindow(d.bar, paint2d.Rect{}).Min
	at = at.Sub(origin)
	along, across, far := at.X, at.Y, d.bar.Bounds().Dy()
	if d.bar.upright() {
		along, across, far = at.Y, at.X, d.bar.Bounds().Dx()
	}
	// Off the dock: across from its edge, further than the dock reaches.
	off := across < -style.Dip(d.bar.Look(), 40) || across > far+style.Dip(d.bar.Look(), 40)
	order := slices.DeleteFunc(slices.Clone(ids), func(x string) bool { return x == id })
	i := 0
	for _, other := range order {
		t := d.apps[other]
		if t == nil {
			continue
		}
		b := widget.ToWindow(t, t.LocalBounds())
		c := (b.Min.X+b.Max.X)/2 - origin.X
		if d.bar.upright() {
			c = (b.Min.Y+b.Max.Y)/2 - origin.Y
		}
		if along > c {
			i++
		}
	}
	order = slices.Insert(order, min(i, len(order)), id)
	if !done {
		if !slices.Equal(order, d.order) {
			d.order = order
			d.update()
		}
		return
	}
	d.order = nil
	pp := s.panelPrefs
	pp.Off = slices.Clone(pp.Off)
	var pinned []string
	for _, x := range order {
		if x == id && off {
			continue
		}
		if x == id || slices.Contains(pp.Pinned, x) {
			pinned = append(pinned, x)
		}
	}
	pp.Pinned = pinned
	if err := s.savePanelPrefs(pp); err != nil {
		log.Printf("the dock: %v", err)
	}
	d.update()
}

// open opens files dropped on an app with it.
func (d *dock) open(id string, paths []string) {
	a := d.s.appByID(id)
	if a == nil {
		return
	}
	d.s.run(a.OpenCommand(paths)...)
}

// hold is files held over an app: a moment later its window comes forward, to drop them
// there instead.
func (d *dock) hold(id string, t *tile, over bool) {
	t.flag(&t.raised, over)
	if d.held != nil {
		d.held.Stop()
		d.held = nil
	}
	if !over {
		return
	}
	d.held = time.AfterFunc(800*time.Millisecond, func() {
		d.s.app.Post(func() {
			if list := d.s.windowsOf(id); len(list) > 0 && t.raised {
				d.s.send(talk.Order{Activate: list[0].ID})
			}
		})
	})
}

// walkDock gives the dock the keyboard (Super+Alt+D): the arrows go along it, Enter opens,
// Escape gives the keyboard back. A dock that hid comes back for it.
func (s *shell) walkDock() {
	d := s.docks[s.screen().Name]
	if d == nil {
		for _, x := range s.docks {
			d = x
		}
	}
	if d == nil {
		return
	}
	if d.thin {
		d.hover = true
		s.layPanels()
		d = s.docks[d.screen.Name]
		d.hover = true
		var check func()
		check = func() {
			if now := s.docks[d.screen.Name]; now == d && !d.win.Closed() {
				if d.walking || hovered(d.bar) {
					d.win.AfterFunc(time.Second, check)
					return
				}
				d.hover = false
				s.layPanels()
			}
		}
		d.win.AfterFunc(2*time.Second, check)
	}
	kids := d.bar.line.Children()
	var first *tile
	for _, c := range kids {
		if t, ok := c.(*tile); ok && first == nil {
			first = t
		}
	}
	if first == nil {
		return
	}
	d.walking = true
	at := s.dockPlace(d.screen, d.edge, false)
	s.send(talk.Order{Keys: &link.Point{X: at.X + at.W/2, Y: at.Y + at.H/2}})
	d.win.SetInitialFocus(first)
	d.win.RequestFocus(first)
}

// walk moves the keyboard along the dock, or gives it back.
func (d *dock) walk(from *tile, by int) {
	var tiles []*tile
	for _, c := range d.bar.line.Children() {
		if t, ok := c.(*tile); ok {
			tiles = append(tiles, t)
		}
	}
	if by == 0 {
		d.walking = false
		d.s.send(talk.Order{NoKeys: true})
		return
	}
	i := slices.Index(tiles, from)
	if i < 0 || len(tiles) == 0 {
		return
	}
	d.win.RequestFocus(tiles[(i+by+len(tiles))%len(tiles)])
}

// tellDocked tells the display where each window's app is on the docks, for a window put
// away to go there.
func (s *shell) tellDocked() {
	at := map[uint32]link.Rect{}
	for _, d := range s.docks {
		if d.thin || d.win == nil || d.win.Closed() {
			continue
		}
		place := s.dockPlace(d.screen, d.edge, false)
		for _, w := range s.state.Windows {
			if own := s.docks[w.Screen]; own != nil && own != d && !own.thin && own.win != nil && !own.win.Closed() {
				continue // it goes into the dock on its own screen
			}
			if t := d.apps[s.appID(w)]; t != nil && t.Parent() != nil {
				r := widget.ToWindow(t, t.LocalBounds())
				at[w.ID] = link.Rect{X: place.X + int(r.Min.X), Y: place.Y + int(r.Min.Y), W: int(r.Dx()), H: int(r.Dy())}
			}
		}
	}
	if maps.Equal(at, s.docked) {
		return
	}
	s.docked = at
	s.send(talk.Order{Docked: at})
}
