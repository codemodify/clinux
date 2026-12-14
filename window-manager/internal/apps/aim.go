package apps

import (
	"image"
	"math"

	"github.com/codemodify/codalinux/window-manager/internal/protocols"
	"github.com/codemodify/codalinux/window-manager/internal/wire"
	wayland "goframework.io/system-wayland"
)

// hold keeps the pointer at its place or inside a window, as games want it. It is in
// effect while the window has both the pointer and the keyboard.
type hold struct {
	object  *wire.Object
	surface *Surface
	fixed   bool // at its place
	lasting bool // again each time the window is used, not only once
	region  *region
	on      bool
	over    bool // it was for one time, which has been
	hint    *[2]float64
}

// bindAim lets apps hear how far the mouse moved, wherever the pointer is.
func (d *Desk) bindAim(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "get_relative_pointer" {
			return
		}
		made := r.Made(0)
		d.aims = append(d.aims, made)
		made.Gone = func() { d.aims = without(d.aims, made) }
	}
}

func (d *Desk) bindHolds(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "lock_pointer" && r.Name != "confine_pointer" {
			return
		}
		s, made := surfaceOf(r.Other(1)), r.Made(0)
		if d.holds[s] != nil {
			o.Error(protocols.ZwpPointerConstraintsV1ErrorAlreadyConstrained, "the pointer is held for this surface already")
			return
		}
		h := &hold{object: made, surface: s, fixed: r.Name == "lock_pointer", region: regionOf(r.Other(3)),
			lasting: r.Uint(4) == protocols.ZwpPointerConstraintsV1LifetimePersistent}
		d.holds[s] = h
		made.Gone = func() {
			if d.holds[s] == h {
				delete(d.holds, s)
			}
			d.let(h)
		}
		made.Handle = func(r *wire.Request) {
			switch r.Name {
			case "set_region":
				h.region = regionOf(r.Other(0))
			case "set_cursor_position_hint":
				h.hint = &[2]float64{r.Fixed(0), r.Fixed(1)}
			}
		}
		d.hold()
	}
}

func regionOf(o *wire.Object) *region {
	if o == nil {
		return nil
	}
	in := o.Data.(region)
	return &in
}

// hold puts in effect what the window in use wants of the pointer, and ends the rest.
func (d *Desk) hold() {
	if d.holding {
		return
	}
	d.holding = true
	defer func() { d.holding = false }()
	for s, h := range d.holds {
		used := s == d.point.over && d.keys.focus != nil && !d.dragging && d.carry == nil
		if used {
			mine, _ := s.top()
			keys, _ := d.keys.focus.top()
			used = mine == keys
		}
		if h.on && !used {
			d.let(h)
			h.object.Send(map[bool]string{true: "unlocked", false: "unconfined"}[h.fixed])
		} else if !h.on && used && !h.over && h.allows(d, d.point.x, d.point.y) {
			h.on = true
			h.object.Send(map[bool]string{true: "locked", false: "confined"}[h.fixed])
		}
	}
}

// let ends what a hold does.
func (d *Desk) let(h *hold) {
	if !h.on {
		return
	}
	h.on, h.over = false, !h.lasting
	if at, ok := d.position(h.surface); ok && h.fixed && h.hint != nil {
		// Where the app has drawn a pointer of its own.
		x, y := float64(at.X)+h.hint[0], float64(at.Y)+h.hint[1]
		if h.allows(d, x, y) {
			d.Point(d.point.time, x, y)
		}
	}
}

// allows says whether a place is one where the pointer may be.
func (h *hold) allows(d *Desk, x, y float64) bool {
	at, ok := d.position(h.surface)
	p := round(x, y).Sub(at)
	return ok && p.In(image.Rectangle{Max: h.surface.size}) && (h.region == nil || h.region.has(p)) &&
		(h.surface.input == nil || h.surface.input.has(p))
}

// held is the hold in effect, or nil.
func (d *Desk) held() *hold {
	if s := d.point.over; s != nil {
		if h := d.holds[s]; h != nil && h.on {
			return h
		}
	}
	return nil
}

// Move moves the pointer by a distance. rawX and rawY are what the mouse itself moved,
// without its speed being adjusted; micros is the time in millionths of a second.
func (d *Desk) Move(micros uint64, x, y, rawX, rawY float64) {
	if s := d.point.over; s != nil && d.carry == nil && !d.dragging {
		for _, o := range d.aims {
			if o.Client == s.object.Client {
				o.Send("relative_motion", uint32(micros>>32), uint32(micros), wayland.FixedFrom(x), wayland.FixedFrom(y), wayland.FixedFrom(rawX), wayland.FixedFrom(rawY))
			}
		}
	}
	h, time := d.held(), uint32(micros/1000)
	if h != nil && h.fixed {
		d.tell(h.surface, func(o *wire.Object) { o.Send("frame") })
		return
	}
	toX, toY := d.point.x+x, d.point.y+y
	if h != nil {
		at, _ := d.position(h.surface)
		room := image.Rectangle{Max: h.surface.size}
		if h.region != nil {
			room = room.Intersect(h.region.bounds())
		}
		room = room.Add(at)
		toX = math.Min(math.Max(toX, float64(room.Min.X)), float64(room.Max.X)-.01)
		toY = math.Min(math.Max(toY, float64(room.Min.Y)), float64(room.Max.Y)-.01)
		if !h.allows(d, toX, toY) { // a corner that is cut out: along one side at least
			if h.allows(d, toX, d.point.y) {
				toY = d.point.y
			} else if h.allows(d, d.point.x, toY) {
				toX = d.point.x
			} else {
				toX, toY = d.point.x, d.point.y
			}
		}
	}
	d.Point(time, toX, toY)
}

// Held says whether an app keeps the pointer from moving freely.
func (d *Desk) Held() bool { return d.held() != nil }
