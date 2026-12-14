package apps

import (
	"image"
	"slices"

	"github.com/codemodify/codalinux/window-manager/internal/wire"
	wayland "goframework.io/system-wayland"
)

// positioner is how an app describes where a menu goes: beside a part of its parent, and
// what to do when there is no room.
type positioner struct {
	size    image.Point
	anchor  image.Rectangle
	edge    uint32 // the side or corner of anchor the menu is at
	gravity uint32 // the direction it goes from there
	adjust  uint32
	offset  image.Point
}

func newPositioner(o *wire.Object) {
	p := &positioner{}
	o.Data = p
	o.Handle = func(r *wire.Request) {
		switch r.Name {
		case "set_size":
			if r.Int(0) < 1 || r.Int(1) < 1 {
				o.Error(positionerBadInput, "a size of %dx%d", r.Int(0), r.Int(1))
				return
			}
			p.size = point32(r)
		case "set_anchor_rect":
			if r.Int(2) < 0 || r.Int(3) < 0 {
				o.Error(positionerBadInput, "a size of %dx%d", r.Int(2), r.Int(3))
				return
			}
			p.anchor = rect(r, 0)
		case "set_anchor":
			p.edge = r.Uint(0)
		case "set_gravity":
			p.gravity = r.Uint(0)
		case "set_constraint_adjustment":
			p.adjust = r.Uint(0)
		case "set_offset":
			p.offset = image.Pt(r.Int(0), r.Int(1))
		}
	}
}

// way splits a side or corner into left -1 or right 1, and up -1 or down 1.
func way(edge uint32) (x, y int) {
	switch edge {
	case wayland.XdgPositionerAnchorLeft, wayland.XdgPositionerAnchorTopLeft, wayland.XdgPositionerAnchorBottomLeft:
		x = -1
	case wayland.XdgPositionerAnchorRight, wayland.XdgPositionerAnchorTopRight, wayland.XdgPositionerAnchorBottomRight:
		x = 1
	}
	switch edge {
	case wayland.XdgPositionerAnchorTop, wayland.XdgPositionerAnchorTopLeft, wayland.XdgPositionerAnchorTopRight:
		y = -1
	case wayland.XdgPositionerAnchorBottom, wayland.XdgPositionerAnchorBottomLeft, wayland.XdgPositionerAnchorBottomRight:
		y = 1
	}
	return x, y
}

// span places a length along one direction, between low and high.
func span(from, to, edge, gravity, offset, length, low, high int, flip, slide, shrink bool) (int, int) {
	put := func(edge, gravity, offset int) int {
		at := (from+to)/2 + offset
		if edge < 0 {
			at = from + offset
		} else if edge > 0 {
			at = to + offset
		}
		if gravity < 0 {
			return at - length
		} else if gravity == 0 {
			return at - length/2
		}
		return at
	}
	fits := func(at int) bool { return at >= low && at+length <= high }
	at := put(edge, gravity, offset)
	if fits(at) {
		return at, length
	}
	if flip {
		if other := put(-edge, -gravity, -offset); fits(other) {
			return other, length
		}
	}
	if slide {
		if at+length > high {
			at = high - length
		}
		if at < low {
			at = low
		}
		if fits(at) {
			return at, length
		}
	}
	if shrink {
		end := min(at+length, high)
		if at = max(at, low); end-at > 0 {
			return at, end - at
		}
	}
	return at, length
}

// area is where the menu goes on the parent. room is the screen, as the parent measures it.
func (p *positioner) area(room image.Rectangle) image.Rectangle {
	ex, ey := way(p.edge)
	gx, gy := way(p.gravity)
	has := func(bit uint32) bool { return p.adjust&bit != 0 }
	x, w := span(p.anchor.Min.X, p.anchor.Max.X, ex, gx, p.offset.X, p.size.X, room.Min.X, room.Max.X,
		has(wayland.XdgPositionerConstraintAdjustmentFlipX), has(wayland.XdgPositionerConstraintAdjustmentSlideX), has(wayland.XdgPositionerConstraintAdjustmentResizeX))
	y, h := span(p.anchor.Min.Y, p.anchor.Max.Y, ey, gy, p.offset.Y, p.size.Y, room.Min.Y, room.Max.Y,
		has(wayland.XdgPositionerConstraintAdjustmentFlipY), has(wayland.XdgPositionerConstraintAdjustmentSlideY), has(wayland.XdgPositionerConstraintAdjustmentResizeY))
	return image.Rect(x, y, x+w, y+h)
}

// Menu is a menu, a list to choose from or a hint, on a window or another menu.
type Menu struct {
	*shell
	object  *wire.Object // xdg_popup
	parent  *shell
	area    image.Rectangle // on the parent
	shown   bool
	grabs   bool // a click elsewhere closes it
	rules   positioner
	isEnded bool
}

func (d *Desk) newMenu(s *shell, r *wire.Request) {
	m := &Menu{shell: s, object: r.Made(0)}
	m.rules = *r.Other(2).Data.(*positioner)
	s.menu = m
	m.object.Data, m.object.Gone, m.object.Handle = m, s.surfaceGone, m.request
	if o := r.Other(1); o != nil {
		m.parent = o.Data.(*shell)
	}
	if m.parent == nil && s.object.Client.Trusted() { // a layer will take it, see get_popup
		m.parent = &shell{desk: d, window: &Window{}}
		return
	}
	if p := m.parent; p == nil || p == s || p.surface == nil || p.window == nil && p.menu == nil || m.rules.size == (image.Point{}) {
		m.parent = &shell{desk: d, window: &Window{}} // the app is gone
		s.object.Error(shellBadParent, "a menu needs a window to be on, and a size")
		return
	}
	m.parent.menus = append(m.parent.menus, m)
	m.put()
}

func (m *Menu) put() {
	if m.parent.surface == nil { // it is on nothing yet, or any more
		return
	}
	room := m.desk.home(m.parent.surface).area
	m.area = m.rules.area(room.Sub(m.parent.place()))
}

func (m *Menu) configure() {
	m.object.Send("configure", int32(m.area.Min.X), int32(m.area.Min.Y), int32(m.area.Dx()), int32(m.area.Dy()))
	m.order(nil)
}

func (m *Menu) request(r *wire.Request) {
	if m.surface == nil || m.isEnded {
		return
	}
	switch r.Name {
	case "grab":
		m.grabs = true
		m.desk.grabs = append(m.desk.grabs, m)
	case "reposition":
		m.rules = *r.Other(0).Data.(*positioner)
		m.desk.damageShell(m.shell)
		m.put()
		m.desk.damageShell(m.shell)
		m.object.Send("repositioned", r.Uint(1))
		m.configure()
	}
}

func (m *Menu) show() {
	if m.isEnded {
		return
	}
	m.shown = true
	m.desk.rescreen()
	m.desk.damageShell(m.shell)
	m.desk.settle()
}

// dismiss closes the menu and those on it, and tells the app.
func (m *Menu) dismiss() {
	if m.isEnded {
		return
	}
	m.hide()
	m.object.Send("popup_done")
	m.leave()
}

// leave takes the menu off its parent.
func (m *Menu) leave() {
	m.isEnded = true
	same := func(o *Menu) bool { return o == m }
	m.parent.menus = slices.DeleteFunc(m.parent.menus, same)
	m.desk.grabs = slices.DeleteFunc(m.desk.grabs, same)
	m.desk.settle()
}
