package apps

import (
	"math"

	"github.com/codemodify/codalinux/window-manager/internal/input"
	"github.com/codemodify/codalinux/window-manager/internal/link"
	"github.com/codemodify/codalinux/window-manager/internal/wire"
	wayland "goframework.io/system-wayland"
)

// A swipe of three fingers or more belongs to the desktop: sideways to the next or the
// last workspace, up to the overview, down out of it. Every other gesture goes to the app
// under the pointer, which keeps it until the fingers are lifted (zwp_pointer_gestures_v1).
type gestures struct {
	objects [3][]*wire.Object // the apps' own, by kind: swipe, pinch, hold
	kind    int
	to      *Surface // the app's, where the gesture began
	ours    bool
	x, y    float64 // how far the fingers went
}

// swipeFar is how far, in the touchpad's measure, a swipe of ours must go to count.
const swipeFar = 60

func (d *Desk) bindGestures(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		kind := map[string]int{"get_swipe_gesture": input.Swipe, "get_pinch_gesture": input.Pinch, "get_hold_gesture": input.Hold}
		k, ok := kind[r.Name]
		if !ok {
			return
		}
		g := r.Made(0)
		g.Handle = func(*wire.Request) {}
		d.gesture.objects[k] = append(d.gesture.objects[k], g)
		g.Gone = func() { d.gesture.objects[k] = without(d.gesture.objects[k], g) }
	}
}

// Gesture is a touchpad's gesture.
func (d *Desk) Gesture(e input.Event) {
	g := &d.gesture
	if e.Phase == input.Begin {
		g.kind, g.x, g.y, g.to = e.Gesture, 0, 0, nil
		g.ours = e.Gesture == input.Swipe && e.Fingers >= 3
		if !g.ours && d.carry == nil && d.point.held == 0 && d.point.over != nil {
			g.to = d.point.over
			n := d.Server.Serial()
			d.tellGesture(func(o *wire.Object) { o.Send("begin", n, e.Time, g.to.object, uint32(e.Fingers)) })
		}
		return
	}
	if e.Gesture != g.kind {
		return
	}
	if e.Phase == input.Update {
		g.x, g.y = g.x+e.X, g.y+e.Y
		d.tellGesture(func(o *wire.Object) {
			dx, dy := wayland.FixedFrom(e.X), wayland.FixedFrom(e.Y)
			if g.kind == input.Pinch {
				o.Send("update", e.Time, dx, dy, wayland.FixedFrom(e.Scale), wayland.FixedFrom(e.Angle))
			} else {
				o.Send("update", e.Time, dx, dy)
			}
		})
		return
	}
	if g.ours && !e.Cancelled && d.Report != nil && d.lock == nil {
		if name := swiped(g.x, g.y); name != "" {
			d.Report(link.Report{Key: name})
		}
	}
	cancelled := int32(0)
	if e.Cancelled {
		cancelled = 1
	}
	n := d.Server.Serial()
	d.tellGesture(func(o *wire.Object) { o.Send("end", n, e.Time, cancelled) })
	g.to, g.ours = nil, false
}

// swiped names the way the fingers went, or nothing where they went too little.
func swiped(x, y float64) string {
	switch {
	case math.Max(math.Abs(x), math.Abs(y)) < swipeFar:
		return ""
	case math.Abs(x) >= math.Abs(y) && x < 0:
		return "Swipe left"
	case math.Abs(x) >= math.Abs(y):
		return "Swipe right"
	case y < 0:
		return "Swipe up"
	}
	return "Swipe down"
}

// tellGesture tells the app the gesture is for, if it is still there.
func (d *Desk) tellGesture(fn func(o *wire.Object)) {
	g := &d.gesture
	if g.to == nil || !g.to.object.Alive() {
		return
	}
	for _, o := range g.objects[g.kind] {
		if o.Client == g.to.object.Client && (g.kind != input.Hold || o.Version >= 3) {
			fn(o)
		}
	}
}
