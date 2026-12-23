package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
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
	return dp.Off == o.Off && dp.Edge == o.Edge && dp.Hide == o.Hide && dp.size() == o.size() && slices.Equal(dp.Parts, o.Parts)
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
	s      *shell
	screen talk.Screen
	prefs  dockPrefs
	edge   string
	thin   bool // only the line that brings it back
	hover  bool
	win    *ui.Window
	bar    *dockBar
	apps   map[string]*tile
	start  *tile // opens the launcher
	trash  *tile
	ids    []string // the apps in their order, as shown
}

// thickness is how far it reaches into the screen.
func (dp dockPrefs) thickness() int { return dp.size() + 12 + 2*dockPad }

// place is where the dock's window is: all along its edge, between the panel's ends;
// only the dock itself in the middle of it is there for the pointer.
func (s *shell) dockPlace(x talk.Screen, edge string, thin bool) link.Rect {
	pp := s.panelPrefs
	pp.Hide = false
	_, e := pp.place(x.Area, false)
	in := link.From(e.Inside(x.Area.Image()))
	t := s.dockPrefs.thickness()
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
	for _, x := range s.state.Screens {
		if dp.Off || s.state.Locked {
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
	d := &dock{s: s, screen: x, prefs: dp, edge: edge, thin: thin, apps: map[string]*tile{}}
	d.bar = newDockBar(edge)
	d.bar.thin = thin
	d.bar.hovered = d.hovered
	at := s.dockPlace(x, edge, thin)
	if !thin {
		side := float32(dp.size())
		d.start = newTile(markApps, "", "Apps (Super)", func() { s.do("launcher") })
		d.trash = newTile(style.IconTrash, "", "Trash", func() { s.run("clinux-open", trashFolder()) })
		for _, t := range []*tile{d.start, d.trash} {
			t.side, t.width, t.height = side*0.6, side+12, side+12
		}
		d.update()
	}
	w, err := s.window("dock", at, d.bar, 0, false)
	if err != nil {
		return nil, err
	}
	d.win = w
	if !thin {
		d.bar.shaped = func() {
			w.AfterFunc(0, func() {
				island := d.bar.island
				r := float32(14)
				w.SetShapeFunc(func(size paint2d.Point, scale float32) *platform.Shape {
					b := paint2d.XYWH(island.Min.X*scale, island.Min.Y*scale, island.Dx()*scale, island.Dy()*scale)
					return platform.NewShape(paint2d.RoundRectPath(b, r*scale, r*scale))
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
	for _, w := range s.state.Windows {
		if w.Screen != d.screen.Name && len(s.state.Screens) > 1 {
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
	for _, id := range ids {
		t := d.apps[id]
		if t == nil {
			id := id
			t = newTile(style.IconWindows, "", id, func() { d.click(id) })
			t.side, t.width, t.height, t.dotsAt = side, side+12, side+12, d.edge
			t.menu = func(at paint2d.Point) { d.menu(t, id, at) }
			t.middle = func() { d.another(id) }
			t.wheel = func(up bool) { d.cycle(id, up) }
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
		mark := style.IconWindows
		if pic != nil {
			mark = style.IconNone
		}
		t.set(mark, "", name)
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
		t.flag(&t.alert, info.urgent && !active)
		order = append(order, t)
	}
	for id := range d.apps {
		if !slices.Contains(ids, id) {
			delete(d.apps, id)
		}
	}
	d.ids = ids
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
		order = append(order, newDockSeparator(d.edge), d.trash)
	}
	d.bar.set(order)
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
	shaped  func() // the dock changed its size
}

func newDockBar(edge string) *dockBar {
	b := &dockBar{edge: edge}
	if edge == "left" || edge == "right" {
		b.line = widgets.NewColumn().WithGap(4).WithAlign(layout.AlignCenter)
	} else {
		b.line = widgets.NewRow().WithGap(4).WithAlign(layout.AlignCenter)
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
	want := b.line.Measure(layout.Constraints{MaxW: r.Dx(), MaxH: r.Dy()})
	var at paint2d.Rect
	if b.upright() {
		h := min(want.Y, r.Dy()-2*pad)
		at = paint2d.XYWH((r.Dx()-want.X)/2, (r.Dy()-h)/2, want.X, h)
	} else {
		w := min(want.X, r.Dx()-2*pad)
		at = paint2d.XYWH((r.Dx()-w)/2, (r.Dy()-want.Y)/2, w, want.Y)
	}
	b.line.Arrange(at)
	island := paint2d.XYWH(at.Min.X-pad, at.Min.Y-pad, at.Dx()+2*pad, at.Dy()+2*pad)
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
