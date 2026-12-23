package apps

import (
	"encoding/json"
	"image"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/protocols"
	"github.com/codemodify/clinux/window-manager/internal/wire"
	wayland "goframework.io/system-wayland"
)

// target is where a window is to be, once the app has drawn it in the size asked.
type target struct {
	area image.Rectangle // without the title bar
	keep int             // edges that stay if the app chose another size
}

// at gives the corner of a window that turned out to be of this size.
func (t target) at(size image.Point) image.Point {
	p := t.area.Min
	if t.keep&link.Right != 0 {
		p.X = t.area.Max.X - size.X
	}
	if t.keep&link.Bottom != 0 {
		p.Y = t.area.Max.Y - size.Y
	}
	return p
}

// bindBars lets apps leave the title bar to us.
func (d *Desk) bindBars(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "get_toplevel_decoration" {
			return
		}
		made, w := r.Made(0), r.Other(1).Data.(*Window)
		ours := func(on bool) {
			mode := uint32(wayland.ZxdgToplevelDecorationV1ModeClientSide)
			if on {
				mode = wayland.ZxdgToplevelDecorationV1ModeServerSide
			}
			w.bars(on, func() { made.Send("configure", mode) })
		}
		made.Gone = func() {
			if w.ours {
				d.damageShell(w.shell)
				w.ours = false
			}
		}
		made.Handle = func(r *wire.Request) {
			switch r.Name {
			case "set_mode":
				ours(r.Uint(0) != wayland.ZxdgToplevelDecorationV1ModeClientSide)
			case "unset_mode":
				ours(true)
			}
		}
		ours(true)
	}
}

// bars says who draws the title bar, and lets tell say so to the app.
func (w *Window) bars(on bool, tell func()) {
	d := w.desk
	if w.ours != on {
		d.damageShell(w.shell)
		w.ours = on
		d.damageShell(w.shell)
	}
	tell()
	if w.asked && w.surface != nil {
		w.configure(w.sent)
		w.order(nil)
	}
	w.report()
}

// bindBarsKDE is the older way to leave the title bar to us, which GTK knows.
func (d *Desk) bindBarsKDE(o *wire.Object) {
	o.Send("default_mode", uint32(protocols.KdeModeServer))
	o.Handle = func(r *wire.Request) {
		if r.Name != "create" {
			return
		}
		made, s := r.Made(0), surfaceOf(r.Other(1))
		set := func(mode uint32) {
			on := mode == protocols.KdeModeServer
			if s.kde = nil; on {
				s.kde = made
			}
			if sh, ok := s.role.(*shell); ok && sh.window != nil {
				sh.window.bars(on, func() {})
			}
			made.Send("mode", mode)
		}
		made.Handle = func(r *wire.Request) {
			if r.Name == "request_mode" {
				set(min(r.Uint(0), protocols.KdeModeServer))
			}
		}
		made.Gone = func() {
			if s.kde == made {
				s.kde = nil
			}
		}
		set(protocols.KdeModeServer)
	}
}

// bindMenus hears where an app has the menus of a window, for the panel to show them.
func (d *Desk) bindMenus(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "create" {
			return
		}
		made, s := r.Made(0), surfaceOf(r.Other(1))
		made.Handle = func(r *wire.Request) {
			if r.Name != "set_address" {
				return
			}
			at := [2]string{r.Text(0), r.Text(1)}
			if len(at[0]) > 255 || len(at[1]) > 1024 || !strings.HasPrefix(at[1], "/") {
				at = [2]string{}
			}
			if s.menus != at {
				s.menus = at
				d.settle()
			}
		}
		made.Gone = func() {
			if s.menus != ([2]string{}) {
				s.menus = [2]string{}
				d.settle()
			}
		}
	}
}

// bar is the height of the title bar we draw.
func (w *Window) bar() int { return w.edges().top }

// content is where the app's part of the window is.
func (w *Window) content() image.Rectangle {
	return image.Rectangle{Min: w.place, Max: w.place.Add(w.geometry.Size())}
}

// frame is the whole window, with our title bar.
func (w *Window) frame() image.Rectangle {
	r, e := w.content(), w.edges()
	r.Min.X, r.Min.Y, r.Max.X, r.Max.Y = r.Min.X-e.left, r.Min.Y-e.top, r.Max.X+e.right, r.Max.Y+e.bottom
	return r
}

// about is what the logic should know of the window.
func (w *Window) about() link.Window {
	is := link.Window{ID: w.id, App: w.App, Title: w.Title, Place: link.From(w.frame()), Shown: w.placed}
	if w.parent != nil && w.parent.shown {
		is.Parent = w.parent.id
	}
	e := w.edges()
	grown := func(n, by int) int {
		if n > 0 {
			n += by
		}
		return n
	}
	is.LeastW, is.LeastH = grown(w.limits.least.X, e.left+e.right), grown(w.limits.least.Y, e.top+e.bottom)
	is.MostW, is.MostH = grown(w.limits.most.X, e.left+e.right), grown(w.limits.most.Y, e.top+e.bottom)
	return is
}

// report tells the logic when something about the window has changed.
func (w *Window) report() {
	if !w.shown || w.desk.Report == nil || w.surface == nil {
		return
	}
	is, told := w.about(), w.told
	is.Shown, told.Shown = true, true
	// Where it is comes from the logic itself.
	is.Place.X, is.Place.Y, told.Place.X, told.Place.Y = 0, 0, 0, 0
	if is == told {
		return
	}
	w.told = w.about()
	w.desk.Report(link.Report{Changed: &w.told})
}

// Attach gives the windows to a logic that has just started.
func (d *Desk) Attach(report func(link.Report)) {
	d.Report = report
	h := &link.Hello{Screens: d.about(), Note: d.note, Keys: d.bindings, Arrange: d.arrangeAs}
	for _, w := range d.windows {
		w.told = w.about()
		h.Windows = append(h.Windows, w.told)
	}
	d.Report(link.Report{Hello: h})
}

// SetShortcuts gives the window logic the shortcuts as Settings changed them; nil for
// the desktop's own.
func (d *Desk) SetShortcuts(k *link.Keys) {
	d.bindings = k
	if d.Report != nil {
		if k == nil {
			k = &link.Keys{}
		}
		d.Report(link.Report{Keys: k})
	}
}

// SetArrange is how workspaces arrange their windows at first: "" floating, "tile",
// "strip" or "stages".
func (d *Desk) SetArrange(mode string) {
	if mode == d.arrangeAs {
		return
	}
	d.arrangeAs = mode
	if d.Report != nil {
		d.Report(link.Report{Arrange: &mode})
	}
}

// Detach is called when the logic has ended. Windows stay where they are, and new ones are
// put in the middle.
func (d *Desk) Detach() {
	d.Report = nil
	d.endDrag()
	d.shortcuts, d.armed = nil, false
	d.setGuide(nil)
	d.setChoice(nil)
	d.setOverview(nil)
	d.setStages(nil)
	for _, w := range slices.Clone(d.windows) {
		if !w.placed {
			w.alone()
		}
	}
}

// Apply carries out what the logic answered. Starting programs is left to the caller.
func (d *Desk) Apply(a link.Answer) {
	if a.Shortcuts != nil {
		d.shortcuts = map[string]bool{}
		for _, s := range a.Shortcuts {
			d.shortcuts[s] = true
		}
	}
	for _, id := range a.Close {
		if w := d.window(id); w != nil {
			w.Close()
		}
	}
	if a.Scene != nil {
		d.arrange(a.Scene)
	}
	if a.Zoom != "" {
		d.setZoom(a.Zoom)
	}
}

func (d *Desk) window(id uint32) *Window {
	for _, w := range d.windows {
		if w.id == id {
			return w
		}
	}
	return nil
}

func (d *Desk) arrange(s *link.Scene) {
	d.note = append(json.RawMessage(nil), s.Note...)
	turning := d.space != s.Space
	if turning {
		d.beginTurn(d.space, s.Space)
	}
	d.all, d.space, d.mode, d.News = s.All, s.Space, s.Mode, true
	order := make([]*Window, 0, len(d.windows))
	for _, p := range s.Windows {
		if w := d.window(p.ID); w != nil && !slices.Contains(order, w) {
			order = append(order, w)
		}
	}
	for _, w := range d.windows {
		if w.visible && !slices.Contains(order, w) && !turning {
			d.goingAway(w, s.All)
		}
		if w.visible && !slices.Contains(order, w) {
			for len(w.menus) > 0 {
				w.menus[len(w.menus)-1].dismiss()
			}
			d.damageShell(w.shell)
			w.visible = false
		}
	}
	var before []*Window
	for _, w := range d.windows {
		if w.visible {
			before = append(before, w)
		}
	}
	for _, w := range d.windows { // the hidden ones go below
		if !slices.Contains(order, w) {
			order = append([]*Window{w}, order...)
		}
	}
	d.windows = order
	for _, p := range s.Windows {
		if w := d.window(p.ID); w != nil {
			w.put(p)
			if !w.visible {
				w.visible, w.placed = true, true
				if d.Effects.Fade && !(turning && d.turning != nil) {
					w.born = time.Now()
				}
				d.damageShell(w.shell)
			}
		}
	}
	var after []*Window
	for _, w := range d.windows {
		if w.visible {
			after = append(after, w)
		}
	}
	if !slices.Equal(before, after) {
		for i, w := range after {
			if i >= len(before) || before[i] != w {
				d.damageShell(w.shell)
			}
		}
	}
	for _, w := range d.windows {
		w.activate(w.id == s.Focus && w.visible)
	}
	d.rescreen()
	d.setGuide(s.Guide)
	d.setChoice(s.Choice)
	d.setOverview(s.Overview)
	d.setStages(s.Stages)
	if turning {
		d.endTurn()
	}
	d.settle()
}

// put brings the window to a place, after the app has drawn it in the new size if that
// differs.
func (w *Window) put(p link.Place) {
	w.private = p.Private
	clip := image.Rectangle{}
	if p.Clip != nil {
		clip = p.Clip.Image()
	}
	if clip != w.clip || !slices.Equal(p.Tabs, w.tabs) {
		w.desk.damageShell(w.shell)
		w.clip, w.tabs = clip, slices.Clone(p.Tabs)
		w.desk.damageShell(w.shell)
	}
	area := p.Image()
	e := w.edgesFor(p.Maximized, p.Fullscreen, p.Tiled, len(p.Tabs) > 1)
	area.Min.X, area.Min.Y, area.Max.X, area.Max.Y = area.Min.X+e.left, area.Min.Y+e.top, area.Max.X-e.right, area.Max.Y-e.bottom
	to := target{area, p.Keep}
	size := area.Size()
	changed := p.Maximized != w.maximized || p.Fullscreen != w.fullscreen || p.Tiled != w.tiled
	if !changed && (size == w.geometry.Size() && len(w.orders) == 0 || size == w.sent) {
		w.later = nil
		for i := len(w.orders) - 1; i >= 0; i-- {
			if w.orders[i].to != nil {
				w.orders[i].to = &to // an answer is on its way
				return
			}
		}
		if at := to.at(w.geometry.Size()); at != w.place {
			w.desk.damageShell(w.shell)
			if w.desk.dragging && w.visible {
				w.desk.pulled(w, at.Sub(w.place))
			}
			w.place = at
			w.desk.damageShell(w.shell)
		}
		return
	}
	if !changed && len(w.orders) > 0 {
		w.later = &p // one size at a time, at the pace of the app
		return
	}
	w.later = nil
	if changed {
		w.desk.damageShell(w.shell)
		w.maximized, w.fullscreen, w.tiled = p.Maximized, p.Fullscreen, p.Tiled
		w.desk.damageShell(w.shell)
	}
	w.configure(size)
	w.order(&to)
}

// begin hands the pointer to the logic, until the button is let go.
func (d *Desk) begin(w *Window, on string, edge int, twice bool) {
	p := round(d.point.x, d.point.y)
	d.Report(link.Report{Press: &link.Press{Window: w.id, On: on, Edge: edge, X: p.X, Y: p.Y, Twice: twice}})
	if on != "window" {
		d.dragging = true
		d.locate(d.point.time)
	}
}

func (d *Desk) endDrag() {
	if !d.dragging {
		return
	}
	if d.Report != nil {
		d.TellDrag()
		d.Report(link.Report{Drop: true})
	}
	d.dragging, d.dragged = false, false
	d.locate(d.point.time)
}

// TellDrag reports where the pointer is while it drags something. The display calls it
// when the logic has answered everything before.
func (d *Desk) TellDrag() {
	if d.dragged && d.Report != nil {
		d.dragged = false
		p := round(d.point.x, d.point.y)
		d.Report(link.Report{Drag: &link.Point{X: p.X, Y: p.Y}, Zones: d.keys.holds(modCtrl)})
	}
}

func (d *Desk) wish(w *Window, what string, on bool) {
	if d.Report != nil && w.shown {
		d.Report(link.Report{Wish: &link.Wish{Window: w.id, What: what, On: on}})
	}
}
