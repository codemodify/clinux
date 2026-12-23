package apps

import (
	"github.com/codemodify/clinux/window-manager/internal/input"
	"github.com/codemodify/clinux/window-manager/internal/wire"
	wayland "goframework.io/system-wayland"
)

// Fingers on a touchscreen reach an app that asked for touches (wl_touch) as touches,
// each followed from where it came down until it is lifted, by its slot. Over any other
// app, and over what the display draws itself, as the title bars, the first finger is
// the mouse: it moves the pointer and holds the left button.
type touches struct {
	objects []*wire.Object // the apps' wl_touch
	fingers map[int]*finger
	mouse   int // the slot of the finger that is the mouse, or -1
}

// finger is one on the screen, and the surface it came down on.
type finger struct {
	on *Surface
}

func (d *Desk) newTouch(o *wire.Object) {
	t := &d.touch
	t.objects = append(t.objects, o)
	o.Gone = func() { t.objects = without(t.objects, o) }
	o.Handle = func(*wire.Request) {} // release
}

// touchOf are an app's wl_touch, none where it did not ask for touches.
func (t *touches) touchOf(s *Surface) []*wire.Object {
	var out []*wire.Object
	if s == nil || !s.object.Alive() {
		return nil
	}
	for _, o := range t.objects {
		if o.Client == s.object.Client && o.Alive() {
			out = append(out, o)
		}
	}
	return out
}

// Touch is a finger on a touchscreen, at x, y on the screens. It tells whether the finger
// is the mouse, for the caller to move the pointer and hold the left button with; a
// cancelled one that was lets the button go.
func (d *Desk) Touch(e input.Event, x, y float64) (mouse bool) {
	t := &d.touch
	if t.fingers == nil {
		t.fingers, t.mouse = map[int]*finger{}, -1
	}
	if e.Cancelled {
		mouse = t.mouse >= 0
		d.touchCancel()
		return mouse
	}
	f := t.fingers[e.Slot]
	if e.Phase == input.Begin {
		f = &finger{}
		if d.carry == nil && d.point.held == 0 && !d.dragging && t.mouse < 0 {
			if under := d.find(round(x, y)).surface; len(t.touchOf(under)) > 0 {
				f.on = under
			}
		}
		t.fingers[e.Slot] = f
		if f.on == nil && t.mouse < 0 {
			t.mouse = e.Slot
		}
	}
	if f == nil {
		return false
	}
	if e.Phase == input.End {
		delete(t.fingers, e.Slot)
	}
	if t.mouse == e.Slot {
		if e.Phase == input.End {
			t.mouse = -1
		}
		return true
	}
	if f.on == nil || !f.on.object.Alive() {
		return false
	}
	at, _ := d.position(f.on)
	fx, fy := wayland.FixedFrom(x-float64(at.X)), wayland.FixedFrom(y-float64(at.Y))
	for _, o := range t.touchOf(f.on) {
		switch e.Phase {
		case input.Begin:
			o.Send("down", d.Server.Serial(), e.Time, f.on.object, int32(e.Slot), fx, fy)
		case input.Update:
			o.Send("motion", e.Time, int32(e.Slot), fx, fy)
		case input.End:
			o.Send("up", d.Server.Serial(), e.Time, int32(e.Slot))
		}
		o.Send("frame")
	}
	if e.Phase == input.Begin {
		d.raiseUnder(f.on)
	}
	return false
}

// touchCancel tells the apps their touches are no longer theirs, as when a gesture
// takes them, and lets the mouse go.
func (d *Desk) touchCancel() {
	t := &d.touch
	told := map[*wire.Object]bool{}
	for _, f := range t.fingers {
		for _, o := range t.touchOf(f.on) {
			if !told[o] {
				told[o] = true
				o.Send("cancel")
			}
		}
	}
	t.fingers, t.mouse = map[int]*finger{}, -1
}
