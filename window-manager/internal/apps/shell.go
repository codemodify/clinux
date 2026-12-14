package apps

import (
	"encoding/binary"
	"image"
	"slices"

	"github.com/codemodify/codalinux/window-manager/internal/wire"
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
	place  *image.Point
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
	window   *Window // one of these two
	menu     *Menu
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
			if s.image != nil {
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
	shown := s.shown()
	if c.answered != 0 {
		for i, o := range s.orders {
			if o.serial == c.answered {
				if o.place != nil && s.window != nil {
					s.desk.damageShell(s)
					s.window.place = *o.place
					s.desk.damageShell(s)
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
	if c.limits != nil && s.window != nil {
		s.window.limits = *c.limits
	}
	switch {
	case s.surface.image == nil && shown:
		s.hide()
	case s.surface.image == nil && !s.asked:
		s.asked = true
		if s.window != nil {
			s.window.first()
		} else {
			s.menu.configure()
		}
	case s.surface.image != nil && !shown:
		if s.window != nil {
			s.window.show()
		} else {
			s.menu.show()
		}
	case shown:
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
			s.window.shown = false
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

// place is where the window's or menu's corner is on the screen.
func (s *shell) place() image.Point {
	if s.menu != nil {
		return s.menu.parent.place().Add(s.menu.area.Min)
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

func (s *shell) order(place *image.Point) {
	serial := s.desk.Server.Serial()
	s.orders = append(s.orders, order{serial, place})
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
	shown      bool
	active     bool
	maximized  bool
	fullscreen bool
	normal     image.Rectangle // before it was maximized
}

func (d *Desk) newWindow(s *shell, o *wire.Object) {
	w := &Window{shell: s, object: o}
	s.window = w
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
	case "set_app_id":
		w.App = r.Text(0)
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
	case "set_min_size":
		next().least = point32(r)
	case "set_max_size":
		next().most = point32(r)
	case "set_maximized", "unset_maximized":
		w.fill(r.Name == "set_maximized", w.fullscreen)
	case "set_fullscreen", "unset_fullscreen":
		w.fill(w.maximized, r.Name == "set_fullscreen")
	}
}

// first answers the app's first commit: it may choose its size.
func (w *Window) first() {
	w.object.Send("wm_capabilities", numbers(wayland.XdgToplevelWmCapabilitiesMaximize, wayland.XdgToplevelWmCapabilitiesFullscreen))
	w.object.Send("configure_bounds", int32(w.desk.Size.X), int32(w.desk.Size.Y))
	if w.maximized || w.fullscreen {
		w.resize(image.Rectangle{Max: w.desk.Size})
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
			w.normal = image.Rectangle{Min: w.place, Max: w.place.Add(w.geometry.Size())}
		}
		w.resize(image.Rectangle{Max: w.desk.Size})
	case was:
		w.resize(w.normal)
	default:
		w.configure(w.geometry.Size())
		w.order(nil)
	}
}

func (w *Window) resize(to image.Rectangle) {
	w.configure(to.Size())
	w.order(&to.Min)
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
	w.object.Send("configure", int32(size.X), int32(size.Y), numbers(states...))
}

func (w *Window) activate(on bool) {
	if w.active == on {
		return
	}
	w.active = on
	if w.asked {
		size := w.geometry.Size()
		if n := len(w.orders); n > 0 && w.orders[n-1].place != nil && (w.maximized || w.fullscreen) {
			size = w.desk.Size // it has not answered yet
		}
		w.configure(size)
		w.order(nil)
	}
}

// show puts a new window on the screen: over its parent, or in the middle.
func (w *Window) show() {
	d := w.desk
	w.shown = true
	size := w.geometry.Size()
	if !w.maximized && !w.fullscreen {
		over := image.Rectangle{Max: d.Size}
		if w.parent != nil && w.parent.shown {
			over = w.parent.geometry.Sub(w.parent.geometry.Min).Add(w.parent.place)
		}
		w.place = over.Min.Add(over.Size().Sub(size).Div(2))
		for slices.ContainsFunc(d.windows, func(o *Window) bool { return o.place == w.place }) && w.parent == nil {
			w.place = w.place.Add(image.Pt(32, 32))
		}
		w.place = image.Pt(max(min(w.place.X, d.Size.X-size.X), 0), max(min(w.place.Y, d.Size.Y-size.Y), 0))
	}
	d.windows = append(d.windows, w)
	d.damageShell(w.shell)
	w.surface.object.Send("preferred_buffer_scale", int32(1))
	for _, o := range d.outputs {
		if o.Client == w.object.Client {
			w.surface.object.Send("enter", o)
		}
	}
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
