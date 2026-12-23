package apps

import (
	"image"

	"github.com/codemodify/clinux/window-manager/internal/input"
	"github.com/codemodify/clinux/window-manager/internal/wire"
	wayland "goframework.io/system-wayland"
)

type pointer struct {
	objects []*wire.Object
	x, y    float64
	time    uint32
	over    *Surface
	from    image.Point // where over's corner was when the app last heard of the pointer
	entered uint32      // the number of the event that said so
	held    int         // buttons: until all are up, the surface under the first press gets all
	moved   bool        // and the app does not know yet
	lost    bool        // the press closed a menu, and goes to nobody

	look   *Surface // what the app under the pointer wants it to look like
	hot    image.Point
	hidden bool
	shape  uint32 // or which of ours it has chosen
}

func (d *Desk) bindSeat(o *wire.Object) {
	o.Send("capabilities", uint32(wayland.WlSeatCapabilityPointer|wayland.WlSeatCapabilityKeyboard|wayland.WlSeatCapabilityTouch))
	o.Send("name", "seat0")
	o.Handle = func(r *wire.Request) {
		switch r.Name {
		case "get_pointer":
			p := r.Made(0)
			d.point.objects = append(d.point.objects, p)
			p.Gone = func() { d.point.objects = without(d.point.objects, p) }
			p.Handle = d.setLook
			if s := d.point.over; s != nil && s.object.Client == p.Client {
				at, _ := d.position(s)
				p.Send("enter", d.point.entered, s.object, wayland.FixedFrom(d.point.x-float64(at.X)), wayland.FixedFrom(d.point.y-float64(at.Y)))
				p.Send("frame")
			}
		case "get_keyboard":
			d.newKeys(r.Made(0))
		case "get_touch":
			d.newTouch(r.Made(0))
		}
	}
}

func without(list []*wire.Object, o *wire.Object) []*wire.Object {
	for i, other := range list {
		if other == o {
			return append(list[:i:i], list[i+1:]...)
		}
	}
	return list
}

// setLook is an app choosing what the pointer looks like over its window.
func (d *Desk) setLook(r *wire.Request) {
	p := &d.point
	if r.Name != "set_cursor" || p.over == nil || p.over.object.Client != r.Object.Client || r.Uint(0) != p.entered {
		return
	}
	s := surfaceOf(r.Other(1))
	if s != nil && s.kind != "" && s.kind != "pointer" {
		r.Object.Error(wayland.WlPointerErrorRole, "the surface has another use")
		return
	}
	d.damagePointer()
	p.shape = 0
	p.look, p.hidden, p.hot = s, s == nil, image.Pt(r.Int(2), r.Int(3))
	if s != nil {
		s.kind, s.role, s.hot = "pointer", partRole{}, image.Point{}
	}
	d.damagePointer()
}

// lookArea is where the pointer is drawn.
func (d *Desk) lookArea() image.Rectangle {
	at := round(d.point.x, d.point.y)
	if s := d.point.look; s != nil {
		at = at.Sub(d.point.hot).Add(s.hot)
		return image.Rectangle{Min: at, Max: at.Add(s.size)}
	}
	return d.ownArea()
}

func (d *Desk) damagePointer() {
	d.hurtPointer()
	d.damage(d.lookArea())
	if d.carry != nil {
		d.damage(d.carry.iconArea())
	}
}

// Pointer is where the pointer is.
func (d *Desk) Pointer() (x, y float64) { return d.point.x, d.point.y }

// Point moves the pointer.
func (d *Desk) Point(time uint32, x, y float64) {
	p := &d.point
	x, y, _ = d.nearest(x, y)
	if x == p.x && y == p.y {
		return
	}
	d.damagePointer()
	p.x, p.y, p.time = x, y, time
	d.damagePointer()
	p.moved = true
	if d.dragging {
		d.dragged = true
		return
	}
	d.locate(time)
	d.pushed()
}

// locate tells apps when the pointer comes over them or leaves.
func (d *Desk) locate(time uint32) {
	defer d.hold()
	p := &d.point
	if d.carry != nil {
		d.carry.move(time)
		return
	}
	s := p.over
	if p.held == 0 || s == nil {
		at := spot{}
		if !d.dragging {
			at = d.find(round(p.x, p.y))
		}
		s = at.surface
		if !d.dragging {
			d.setHover(at)
		}
	}
	if s == p.over {
		if s == nil {
			return
		}
		// The pointer moved, or the window did under it.
		if at, ok := d.position(s); ok && (p.moved || at != p.from) {
			p.from, p.moved = at, false
			d.tell(s, func(o *wire.Object) {
				o.Send("motion", time, wayland.FixedFrom(p.x-float64(at.X)), wayland.FixedFrom(p.y-float64(at.Y)))
				o.Send("frame")
			})
		}
		return
	}
	if old := p.over; old != nil {
		n := d.Server.Serial()
		d.tell(old, func(o *wire.Object) {
			o.Send("leave", n, old.object)
			o.Send("frame")
		})
	}
	same := s != nil && p.over != nil && s.object.Client == p.over.object.Client
	p.over = s
	if !same { // the next app has not said yet what it wants
		d.damagePointer()
		p.look, p.hidden, p.shape = nil, false, 0
		d.damagePointer()
	}
	if s != nil {
		p.entered = d.Server.Serial()
		at, _ := d.position(s)
		p.from, p.moved = at, false
		d.tell(s, func(o *wire.Object) {
			o.Send("enter", p.entered, s.object, wayland.FixedFrom(p.x-float64(at.X)), wayland.FixedFrom(p.y-float64(at.Y)))
			o.Send("frame")
		})
	}
}

// setHover shows what a press would do, on what we draw ourselves.
func (d *Desk) setHover(at spot) {
	at.surface = nil
	if at.button == 0 && at.edge == 0 && at.tab == 0 {
		at = spot{}
	}
	if old := d.hover; old != at {
		d.damagePointer()
		d.hover = at
		d.damagePointer()
		if old.button != 0 || old.tab != 0 {
			d.damageBar(old.window)
		}
		if at.button != 0 || at.tab != 0 {
			d.damageBar(at.window)
		}
	}
}

func (d *Desk) tell(s *Surface, fn func(o *wire.Object)) {
	for _, o := range d.point.objects {
		if o.Client == s.object.Client {
			fn(o)
		}
	}
}

// Button presses or releases a button of the mouse.
func (d *Desk) Button(time, code uint32, pressed bool) {
	p := &d.point
	if d.carry != nil {
		if pressed {
			p.held++
		} else if p.held = max(p.held-1, 0); p.held == 0 {
			d.carry.drop()
		}
		return
	}
	if !pressed {
		p.held = max(p.held-1, 0)
	} else if p.held++; p.held == 1 {
		p.lost, d.lone = false, false
		if d.keysAt != nil && d.lock == nil { // a press beside what has the keyboard takes it back
			if p.over == nil || !isLayer(p.over) {
				d.KeysAt(nil)
			}
		}
		if n := len(d.grabs); n > 0 && (p.over == nil || p.over.object.Client != d.grabs[n-1].object.Client) {
			for len(d.grabs) > 0 {
				d.grabs[len(d.grabs)-1].dismiss()
			}
			p.lost = true
		} else if d.press(time, code) {
			p.lost = true
		} else if d.Report != nil {
			// The logic decides what a press on a window means for the others.
		} else if p.over != nil {
			top, _ := p.over.top()
			if sh, ok := top.role.(*shell); ok && sh.window != nil && !sh.window.active {
				d.Activate(sh.window)
			}
		}
	}
	if s := p.over; s != nil && !p.lost {
		state, n := uint32(wayland.WlPointerButtonStateReleased), d.Server.Serial()
		if pressed {
			state = wayland.WlPointerButtonStatePressed
		}
		d.tell(s, func(o *wire.Object) {
			o.Send("button", n, time, code, state)
			o.Send("frame")
		})
	}
	if p.held == 0 {
		d.release()
		d.locate(time)
	}
}

// Scroll turns the wheel, or moves two fingers.
func (d *Desk) Scroll(e input.Event) {
	s := d.point.over
	if s == nil || d.carry != nil {
		return
	}
	source := []uint32{wayland.WlPointerAxisSourceWheel, wayland.WlPointerAxisSourceFinger, wayland.WlPointerAxisSourceContinuous}[e.Source]
	d.tell(s, func(o *wire.Object) {
		o.Send("axis_source", source)
		for _, a := range []struct {
			axis  uint32
			there bool
			value float64
		}{{wayland.WlPointerAxisVerticalScroll, e.Along, e.Y}, {wayland.WlPointerAxisHorizontalScroll, e.Across, e.X}} {
			switch {
			case !a.there:
			case e.Source != input.Wheel && a.value == 0:
				o.Send("axis_stop", e.Time, a.axis)
			case e.Source != input.Wheel:
				o.Send("axis", e.Time, a.axis, wayland.FixedFrom(a.value))
			default:
				if o.Version >= 8 {
					o.Send("axis_value120", a.axis, int32(a.value))
				} else if steps := int32(a.value / 120); steps != 0 {
					o.Send("axis_discrete", a.axis, steps)
				}
				o.Send("axis", e.Time, a.axis, wayland.FixedFrom(a.value/120*15))
			}
		}
		o.Send("frame")
	})
}

func isLayer(s *Surface) bool {
	top, _ := s.top()
	return layerOf(top.role) != nil
}
