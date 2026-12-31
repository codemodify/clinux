package apps

import (
	"encoding/binary"
	"image"
	"slices"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/wire"
	wayland "goframework.io/system-wayland"
)

// What xdg_wm_base's, xdg_surface's and xdg_positioner's error events can say.
const (
	shellRole          = 0
	shellBadParent     = 3
	shellNoRole        = 1
	shellHasRole       = 2
	shellNotAsked      = 3 // a picture before the display gave a size
	shellBadSerial     = 4
	positionerBadInput = 0
)

type limits struct{ least, most image.Point }

// order is a size and place given to a window, in effect once the app has drawn it.
type order struct {
	serial uint32
	to     *target
}

// shell is what windows and menus have in common.
type shell struct {
	desk     *Desk
	surface  *Surface
	object   *wire.Object // xdg_surface
	geometry image.Rectangle
	whole    bool // the app has not said which part is the window
	asked    bool // it made its first commit
	answered bool // and took up a size
	orders   []order
	menus    []*Menu // bottom to top
	window   *Window // one of these
	menu     *Menu
	layer    *layer // only for the menus on it
}

func (d *Desk) bindShell(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		switch r.Name {
		case "create_positioner":
			newPositioner(r.Made(0))
		case "get_xdg_surface":
			s := surfaceOf(r.Other(1))
			if s.kind != "" && s.kind != "shell" || s.role != nil {
				o.Error(shellRole, "the surface has another use")
				return
			}
			if s.drawn() {
				r.Made(0).Error(shellNotAsked, "the surface has a picture already")
				return
			}
			s.kind = "shell"
			sh := &shell{desk: d, surface: s, object: r.Made(0), whole: true}
			sh.object.Data, sh.object.Handle = sh, sh.request
			sh.object.Gone = sh.surfaceGone
		}
	}
}

func (s *shell) request(r *wire.Request) {
	switch r.Name {
	case "get_toplevel", "get_popup":
		if s.window != nil || s.menu != nil {
			s.object.Error(shellHasRole, "the surface is a window or a menu already")
			return
		}
		if s.surface == nil {
			return
		}
		s.surface.role = s
		if r.Name == "get_toplevel" {
			s.desk.newWindow(s, r.Made(0))
		} else {
			s.desk.newMenu(s, r)
		}
	case "set_window_geometry":
		area := rect(r, 0)
		if s.surface != nil {
			s.surface.next.geometry = &area
		}
	case "ack_configure":
		if !slices.ContainsFunc(s.orders, func(o order) bool { return o.serial == r.Uint(0) }) {
			s.object.Error(shellBadSerial, "no size was given with number %d", r.Uint(0))
			return
		}
		s.answered = true
		if s.surface != nil {
			s.surface.next.answered = r.Uint(0)
		}
	}
}

func (s *shell) before(c *change) bool {
	if c.attached && c.buffer != nil && !s.answered {
		s.object.Error(shellNotAsked, "a picture before a size was given and answered")
		return false
	}
	return true
}

func (s *shell) after(c *change) {
	if s.window == nil && s.menu == nil {
		return
	}
	shown, size := s.shown(), s.geometry.Size()
	var arrived *target
	if c.answered != 0 {
		for i, o := range s.orders {
			if o.serial == c.answered {
				for _, o := range s.orders[:i+1] {
					if o.to != nil {
						arrived = o.to
					}
				}
				s.orders = append(s.orders[:0], s.orders[i+1:]...)
				break
			}
		}
	}
	if c.geometry != nil && !c.geometry.Empty() {
		s.whole = false
		if *c.geometry != s.geometry {
			s.desk.damageShell(s)
			s.geometry = *c.geometry
			s.desk.damageShell(s)
		}
	} else if s.whole {
		s.geometry = image.Rectangle{Max: s.surface.size}
	}
	if w := s.window; w != nil {
		if c.limits != nil {
			w.limits = *c.limits
		}
		if arrived != nil {
			s.desk.damageShell(s)
			w.place = arrived.at(s.geometry.Size())
			s.desk.rescreen()
			s.desk.damageShell(s)
		} else if s.geometry.Size() != size {
			w.sent = image.Point{} // the app has chosen another size by itself
		}
	}
	switch {
	case !s.surface.drawn() && shown:
		s.hide()
	case !s.surface.drawn() && !s.asked:
		s.asked = true
		if s.window != nil {
			s.window.first()
		} else {
			s.menu.configure()
		}
	case s.surface.drawn() && !shown:
		if s.window != nil {
			s.window.show()
		} else {
			s.menu.show()
		}
	case shown:
		if w := s.window; w != nil {
			if len(s.orders) == 0 && w.later != nil {
				w.put(*w.later)
			}
			w.report()
		}
		s.desk.locate(s.desk.point.time)
	}
}

func (s *shell) shown() bool {
	return s.window != nil && s.window.shown || s.menu != nil && s.menu.shown
}

// hide takes the window or menu off the screen. The app may show it again, from the start.
func (s *shell) hide() {
	for len(s.menus) > 0 {
		s.menus[len(s.menus)-1].dismiss()
	}
	if s.shown() {
		if s.surface != nil {
			s.desk.damageShell(s)
		}
		if s.window != nil {
			s.window.shown, s.window.visible, s.window.placed, s.window.later = false, false, false, nil
			s.desk.windows = slices.DeleteFunc(s.desk.windows, func(w *Window) bool { return w == s.window })
			s.desk.closed(s.window)
		} else {
			s.menu.shown = false
		}
	}
	s.asked, s.answered, s.orders = false, false, nil
	s.desk.settle()
}

func (s *shell) surfaceGone() {
	if s.surface == nil {
		return
	}
	s.hide()
	if s.menu != nil {
		s.menu.leave()
	}
	s.surface.role, s.surface = nil, nil
}

// visible says whether it is on the screen now.
func (s *shell) visible() bool {
	if s.menu != nil {
		return s.menu.shown && s.menu.parent.visible()
	}
	if s.layer != nil {
		_, ok := s.layer.place()
		return ok
	}
	return s.window != nil && s.window.visible
}

// place is where the window's or menu's corner is on the screen.
func (s *shell) place() image.Point {
	if s.menu != nil {
		return s.menu.parent.place().Add(s.menu.area.Min)
	}
	if s.layer != nil {
		at, _ := s.layer.place()
		return at
	}
	return s.window.place
}

// origin is where the surface's corner is: further out, if the app draws a shadow.
func (s *shell) origin() image.Point { return s.place().Sub(s.geometry.Min) }

// each calls fn for all surfaces of the window or menu and the menus on it, bottom to top.
func (s *shell) each(fn func(*Surface, image.Point)) {
	if s.surface == nil {
		return
	}
	s.surface.each(s.origin(), fn)
	for _, m := range s.menus {
		if m.shown {
			m.shell.each(fn)
		}
	}
}

// at finds the surface at a place on the screen, and where in it.
func (s *shell) at(p image.Point) (*Surface, image.Point) {
	for _, m := range slices.Backward(s.menus) {
		if m.shown {
			if found, where := m.shell.at(p); found != nil {
				return found, where
			}
		}
	}
	if s.surface == nil {
		return nil, p
	}
	return s.surface.at(p.Sub(s.origin()))
}

func (s *shell) order(to *target) {
	serial := s.desk.Server.Serial()
	s.orders = append(s.orders, order{serial, to})
	s.object.Send("configure", serial)
}

// Window is a window of an app.
type Window struct {
	*shell
	object     *wire.Object // xdg_toplevel
	Title, App string
	parent     *Window
	place      image.Point
	limits     limits
	id         uint32
	shown      bool // the app has drawn it
	placed     bool // and it has been given a place
	visible    bool // it is on the screen: not minimized, nor on another workspace
	ours       bool // the title bar is drawn by us
	active     bool
	maximized  bool
	fullscreen bool
	tiled      int
	sent       image.Point     // the last size asked for
	later      *link.Place     // for when the app has drawn the last one
	told       link.Window     // what the logic knows
	normal     image.Rectangle // before it was maximized
	clip       image.Rectangle // where it may be seen, if not everywhere
	picture    *framePicture   // its frame in the look
	tabs       []uint32        // the windows that share its frame, itself too
	private    bool            // not shown in what is shared with others
	born       time.Time       // when it last came on the screen
	wob        *wobble         // the strips of a dragged window that lag behind it
}

// tabbed says whether it shares its frame with others, as tabs.
func (w *Window) tabbed() bool { return len(w.tabs) > 1 }

func (d *Desk) newWindow(s *shell, o *wire.Object) {
	d.ids++
	w := &Window{shell: s, object: o, id: d.ids}
	s.window = w
	if s.surface.kde != nil {
		w.ours = true
	}
	o.Data = w
	o.Gone = s.surfaceGone
	o.Handle = w.request
}

func point32(r *wire.Request) image.Point { return image.Pt(max(r.Int(0), 0), max(r.Int(1), 0)) }

func (w *Window) request(r *wire.Request) {
	if w.surface == nil {
		return
	}
	next := func() *limits {
		if w.surface.next.limits == nil {
			l := w.limits
			w.surface.next.limits = &l
		}
		return w.surface.next.limits
	}
	switch r.Name {
	case "set_title":
		w.Title = r.Text(0)
		w.desk.damageBar(w)
		w.desk.News = true
		w.report()
	case "set_app_id":
		w.App, w.desk.News = r.Text(0), true
		w.report()
	case "set_parent":
		w.parent = nil
		if o := r.Other(0); o != nil {
			w.parent = o.Data.(*Window)
			for p := w.parent; p != nil; p = p.parent {
				if p == w {
					w.parent = nil
					break
				}
			}
		}
		w.report()
	case "set_min_size":
		next().least = point32(r)
	case "set_max_size":
		next().most = point32(r)
	case "set_maximized", "unset_maximized":
		if w.desk.Report != nil && w.shown {
			w.desk.wish(w, "maximize", r.Name == "set_maximized")
		} else {
			w.fill(r.Name == "set_maximized", w.fullscreen)
		}
	case "set_fullscreen", "unset_fullscreen":
		if w.desk.Report != nil && w.shown {
			wish := link.Wish{Window: w.id, What: "fullscreen", On: r.Name == "set_fullscreen"}
			for _, s := range w.desk.screens {
				if wish.On && r.Other(0) != nil && slices.Contains(s.outputs, r.Other(0)) {
					wish.Screen = s.Name
				}
			}
			w.desk.Report(link.Report{Wish: &wish})
		} else {
			w.fill(w.maximized, r.Name == "set_fullscreen")
		}
	case "set_minimized":
		w.desk.wish(w, "minimize", true)
	case "move", "resize":
		d := w.desk
		if d.Report == nil || d.point.held == 0 || d.point.over == nil || d.point.over.object.Client != w.object.Client || !w.visible {
			return
		}
		if r.Name == "move" {
			d.begin(w, "bar", 0, false)
		} else if edge := r.Uint(2); edge != 0 && edge <= link.Right|link.Bottom {
			d.begin(w, "edge", int(edge), false)
		}
	}
}

// first answers the app's first commit: it may choose its size.
func (w *Window) first() {
	w.object.Send("wm_capabilities", numbers(wayland.XdgToplevelWmCapabilitiesMaximize, wayland.XdgToplevelWmCapabilitiesFullscreen, wayland.XdgToplevelWmCapabilitiesMinimize))
	w.object.Send("configure_bounds", int32(w.desk.used().area.Dx()-w.edges().left-w.edges().right), int32(w.desk.used().work().Dy()-w.bar()-w.edges().bottom))
	if w.maximized || w.fullscreen {
		w.resize(w.desk.home(w.surface).area)
		return
	}
	w.configure(image.Point{})
	w.order(nil)
}

// fill makes the window as large as the screen, or as it was.
func (w *Window) fill(maximized, fullscreen bool) {
	was := w.maximized || w.fullscreen
	w.maximized, w.fullscreen = maximized, fullscreen
	if !w.asked {
		return // the first answer says it
	}
	switch {
	case maximized || fullscreen:
		if !was && w.shown {
			w.normal = w.frame()
		}
		w.resize(w.desk.home(w.surface).area)
	case was:
		w.resize(w.normal)
	default:
		w.configure(w.geometry.Size())
		w.order(nil)
	}
}

func (w *Window) resize(to image.Rectangle) {
	e := w.edges()
	to.Min.X, to.Min.Y, to.Max.X, to.Max.Y = to.Min.X+e.left, to.Min.Y+e.top, to.Max.X-e.right, to.Max.Y-e.bottom
	w.configure(to.Size())
	w.order(&target{area: to})
}

func (w *Window) configure(size image.Point) {
	var states []uint32
	for _, s := range []struct {
		on    bool
		state uint32
	}{{w.maximized, wayland.XdgToplevelStateMaximized}, {w.fullscreen, wayland.XdgToplevelStateFullscreen}, {w.active, wayland.XdgToplevelStateActivated}} {
		if s.on {
			states = append(states, s.state)
		}
	}
	for edge, state := range map[int]uint32{link.Left: wayland.XdgToplevelStateTiledLeft, link.Right: wayland.XdgToplevelStateTiledRight,
		link.Top: wayland.XdgToplevelStateTiledTop, link.Bottom: wayland.XdgToplevelStateTiledBottom} {
		if w.tiled&edge != 0 && w.object.Version >= 2 {
			states = append(states, state)
		}
	}
	w.sent = size
	w.object.Send("configure", int32(size.X), int32(size.Y), numbers(states...))
}

func (w *Window) activate(on bool) {
	if w.active == on {
		return
	}
	w.active = on
	if w.asked {
		size := w.geometry.Size()
		if w.sent != (image.Point{}) {
			size = w.sent
		}
		w.desk.damageBar(w)
		w.configure(size)
		w.order(nil)
	}
}

// show is called when the app has drawn its window.
func (w *Window) show() {
	d := w.desk
	w.shown = true
	d.windows = append(d.windows, w)
	d.trace("window shown: %s", w.describe())
	if d.Report == nil {
		w.alone()
		return
	}
	w.told = w.about()
	at := round(d.point.x, d.point.y)
	d.Report(link.Report{Opened: &w.told, At: &link.Point{X: at.X, Y: at.Y}})
	if w.maximized {
		d.wish(w, "maximize", true)
	}
	if w.fullscreen {
		d.wish(w, "fullscreen", true)
	}
}

// alone puts a new window on the screen while there is no logic to do it: over its
// parent, or in the middle.
func (w *Window) alone() {
	d := w.desk
	size := w.frame().Size()
	if !w.maximized && !w.fullscreen {
		screen := d.used().work()
		over := screen
		if w.parent != nil && w.parent.shown {
			over = w.parent.frame()
			screen = d.home(w.parent.surface).work()
		}
		w.place = over.Min.Add(over.Size().Sub(size).Div(2))
		for slices.ContainsFunc(d.windows, func(o *Window) bool { return o != w && o.place == w.place }) && w.parent == nil {
			w.place = w.place.Add(image.Pt(32, 32))
		}
		w.place = image.Pt(max(min(w.place.X, screen.Max.X-size.X), screen.Min.X), max(min(w.place.Y, screen.Max.Y-size.Y), screen.Min.Y)+w.bar())
		w.place.X += w.edges().left
	}
	w.visible, w.placed = true, true
	d.rescreen()
	d.damageShell(w.shell)
	d.Activate(w)
}

// Close asks the app to close the window.
func (w *Window) Close() { w.object.Send("close") }

func numbers(list ...uint32) []byte {
	out := []byte{}
	for _, n := range list {
		out = binary.NativeEndian.AppendUint32(out, n)
	}
	return out
}
