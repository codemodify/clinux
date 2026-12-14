package apps

import (
	"image"
	"slices"

	"github.com/codemodify/codalinux/window-manager/internal/wire"
)

// bindBehind lets apps ask for what is behind a part of their window to be blurred.
func (d *Desk) bindBehind(o *wire.Object) {
	o.Send("capabilities", uint32(1))
	o.Handle = func(r *wire.Request) {
		if r.Name != "get_background_effect" {
			return
		}
		s, made := surfaceOf(r.Other(1)), r.Made(0)
		made.Gone = func() { s.next.behind = &region{} }
		made.Handle = func(r *wire.Request) {
			if r.Name == "set_blur_region" {
				in := region{}
				if o := r.Other(0); o != nil {
					in = slices.Clone(o.Data.(region))
				}
				s.next.behind = &in
			}
		}
	}
}

// bounds is the rectangle around all that was put on.
func (r region) bounds() image.Rectangle {
	var all image.Rectangle
	for _, part := range r {
		if !part.cut {
			all = all.Union(part.Rectangle)
		}
	}
	return all
}

// full says whether the region surely has all of area.
func (r region) full(area image.Rectangle) bool {
	whole := false
	for _, part := range r {
		if !part.cut && area.In(part.Rectangle) {
			whole = true
		} else if part.cut && part.Overlaps(area) {
			whole = false
		}
	}
	return whole
}
