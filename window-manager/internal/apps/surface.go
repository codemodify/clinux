package apps

import (
	"image"
	"math"
	"slices"

	"github.com/codemodify/clinux/window-manager/internal/wire"
	paint2d "goframework.io/graphics-paint2d"
)

// endless stands for "all of it" where an app sets no limit.
var endless = image.Rect(math.MinInt32/4, math.MinInt32/4, math.MaxInt32/4, math.MaxInt32/4)

// region is an area made of rectangles put on and cut out, in order.
type region []struct {
	image.Rectangle
	cut bool
}

func (r region) has(p image.Point) bool {
	for _, part := range slices.Backward(r) {
		if p.In(part.Rectangle) {
			return !part.cut
		}
	}
	return false
}

// rect is the rectangle at four places of a request. Sizes below nothing are nothing.
func rect(r *wire.Request, at int) image.Rectangle {
	x, y := r.Int(at), r.Int(at+1)
	return image.Rect(x, y, x+max(r.Int(at+2), 0), y+max(r.Int(at+3), 0)).Intersect(endless)
}

func newRegion(o *wire.Object) {
	o.Data = region(nil)
	o.Handle = func(r *wire.Request) {
		if r.Name == "add" || r.Name == "subtract" {
			part := append(slices.Clone(o.Data.(region)), struct {
				image.Rectangle
				cut bool
			}{rect(r, 0), r.Name == "subtract"})
			o.Data = part
		}
	}
}

// change is what an app has said about a surface and not yet put into effect.
type change struct {
	attached      bool
	buffer        *buffer // nil when attached: the surface is to vanish
	offset        image.Point
	damage        []image.Rectangle // in the surface's measure
	pictureDamage []image.Rectangle // in the picture's
	frames        []*wire.Object    // to be told when the next picture is shown
	moments       []*wire.Object    // to be told when it was seen
	input         *region
	opaque        *region
	behind        *region // to be blurred behind the surface
	scale         int
	source        *paint2d.Rect // the part of the picture to show; empty for all
	size          *image.Point  // shown at this size; zero for the picture's own
	children      []*Surface    // the new order, with the surface itself in its place
	places        map[*Surface]image.Point
	geometry      *image.Rectangle
	limits        *limits
	answered      uint32 // the last order for a size the app has taken up
}

// add puts a later change on top.
func (c *change) add(n change) {
	if n.attached {
		if c.attached && c.buffer != nil && c.buffer != n.buffer && c.buffer.uses < 2 {
			c.buffer.object.Send("release") // no surface shows it, nor will
		}
		c.attached, c.buffer = true, n.buffer
	}
	c.offset = c.offset.Add(n.offset)
	c.damage, c.pictureDamage, c.frames = append(c.damage, n.damage...), append(c.pictureDamage, n.pictureDamage...), append(c.frames, n.frames...)
	unseen(c.moments)
	c.moments = n.moments
	if n.input != nil {
		c.input = n.input
	}
	if n.opaque != nil {
		c.opaque = n.opaque
	}
	if n.behind != nil {
		c.behind = n.behind
	}
	if n.scale != 0 {
		c.scale = n.scale
	}
	if n.source != nil {
		c.source = n.source
	}
	if n.size != nil {
		c.size = n.size
	}
	if n.children != nil {
		c.children = n.children
	}
	for s, p := range n.places {
		if c.places == nil {
			c.places = map[*Surface]image.Point{}
		}
		c.places[s] = p
	}
	if n.geometry != nil {
		c.geometry = n.geometry
	}
	if n.limits != nil {
		c.limits = n.limits
	}
	if n.answered != 0 {
		c.answered = n.answered
	}
}

// role is what a surface is used for. Its functions are called around a change.
type role interface {
	// before may refuse a change.
	before(c *change) bool
	// after is called when the change is in effect.
	after(c *change)
}

// Surface is something an app draws: a window, a menu, the pointer, or a part of these.
type Surface struct {
	desk   *Desk
	object *wire.Object
	next   change // until the app commits
	held   change // committed, waiting for the parent

	image    *paint2d.Image // a copy of what the app drew
	shared   *buffer        // or what it drew, in the card's memory
	scale    int
	source   paint2d.Rect
	want     image.Point
	size     image.Point // as shown
	input    *region
	opaque   *region
	behind   *region     // nil for nothing
	plain    bool        // the picture has no transparency
	solid    bool        // nothing behind it can be seen
	hot      image.Point // moved by attaching at an offset
	frames   []*wire.Object
	moments  []*wire.Object
	kde      *wire.Object // asks us to draw the title bar
	menus    [2]string    // where its menus are: a name on the session bus, and a path
	on       []*Screen    // where it is seen, as the app knows
	told     float64      // the scale the app knows
	exact    *wire.Object // wp_fractional_scale_v1
	children []*Surface   // bottom to top, the surface itself among them
	role     role
	kind     string // the role's name, kept when the role ends

	// For a part of another surface:
	parent *Surface
	place  image.Point
	synced bool // changes only together with its parent
}

func surfaceOf(o *wire.Object) *Surface {
	if o == nil {
		return nil
	}
	return o.Data.(*Surface)
}

// What wl_surface's error event can say.
const (
	surfaceScale  = 0
	surfaceOffset = 3
)

func (d *Desk) newSurface(o *wire.Object) {
	s := &Surface{desk: d, object: o, scale: 1}
	s.children = []*Surface{s}
	o.Data, o.Handle, o.Gone = s, s.request, s.gone
}

func (s *Surface) request(r *wire.Request) {
	switch r.Name {
	case "attach":
		s.next.attached, s.next.buffer = true, nil
		if b := r.Other(0); b != nil {
			s.next.buffer, _ = b.Data.(*buffer)
		}
		offset := image.Pt(r.Int(1), r.Int(2))
		if s.object.Version >= 5 && offset != (image.Point{}) {
			s.object.Error(surfaceOffset, "attach has an offset")
			return
		}
		s.next.offset = offset
	case "offset":
		s.next.offset = image.Pt(r.Int(0), r.Int(1))
	case "damage":
		s.next.damage = append(s.next.damage, rect(r, 0))
	case "damage_buffer":
		s.next.pictureDamage = append(s.next.pictureDamage, rect(r, 0))
	case "frame":
		s.next.frames = append(s.next.frames, r.Made(0))
	case "set_input_region":
		in := region{{Rectangle: endless}}
		if o := r.Other(0); o != nil {
			in = o.Data.(region)
		}
		s.next.input = &in
	case "set_opaque_region":
		in := region{}
		if o := r.Other(0); o != nil {
			in = o.Data.(region)
		}
		s.next.opaque = &in
	case "set_buffer_scale":
		if r.Int(0) < 1 {
			s.object.Error(surfaceScale, "a scale of %d", r.Int(0))
			return
		}
		s.next.scale = r.Int(0)
	case "commit":
		s.commit()
	}
}

// waits says whether the surface changes only together with its parent.
func (s *Surface) waits() bool {
	for p := s; p.parent != nil; p = p.parent {
		if p.synced {
			return true
		}
	}
	return false
}

func (s *Surface) commit() {
	c := s.next
	s.next = change{}
	if s.waits() {
		s.held.add(c)
		return
	}
	s.held.add(c) // what it said while it still waited comes first
	c, s.held = s.held, change{}
	s.apply(c)
}

// apply puts a change into effect, and those of the parts that waited for it.
func (s *Surface) apply(c change) {
	if s.role != nil && !s.role.before(&c) {
		return
	}
	d, before := s.desk, s.size
	if c.scale != 0 {
		s.scale = c.scale
	}
	if c.source != nil {
		s.source = *c.source
	}
	if c.size != nil {
		s.want = *c.size
	}
	if c.input != nil {
		s.input = c.input
	}
	if c.opaque != nil {
		s.opaque = c.opaque
	}
	if c.behind != nil {
		if s.behind = c.behind; len(*s.behind) == 0 {
			s.behind = nil
		}
		d.damageTree(s)
	}
	s.hot = s.hot.Add(c.offset)
	s.frames = append(s.frames, c.frames...)
	unseen(s.moments)
	s.moments = c.moments
	if c.attached {
		if c.buffer == nil {
			d.damageTree(s)
		}
		if !s.take(&c) {
			return
		}
	}
	d.rescale(s)
	s.size = s.measure()
	s.solid = s.drawn() && (s.plain || s.opaque != nil && s.opaque.full(image.Rectangle{Max: s.size}))
	if now := s.size; now != before {
		defer d.rescreen()
		if top, _ := s.top(); top.role != nil { // the frame around it changes too
			if sh, ok := top.role.(*shell); ok {
				s.size = before
				d.damageShell(sh)
				s.size = now
				d.damageShell(sh)
			}
		}
	}
	if s.size != before || c.scale != 0 || c.source != nil {
		c.damage = []image.Rectangle{{Max: image.Pt(max(before.X, s.size.X), max(before.Y, s.size.Y))}}
	} else {
		for _, r := range c.pictureDamage {
			c.damage = append(c.damage, s.fromPicture(r))
		}
	}
	for _, r := range c.damage {
		d.damageSurface(s, r.Intersect(image.Rectangle{Max: image.Pt(max(before.X, s.size.X), max(before.Y, s.size.Y))}))
	}
	if c.children != nil || len(c.places) > 0 {
		d.damageTree(s)
		if c.children != nil {
			s.children = slices.DeleteFunc(c.children, func(p *Surface) bool { return p != s && p.parent != s })
		}
		for part, at := range c.places {
			part.place = at
		}
		d.damageTree(s)
	}
	for _, part := range slices.Clone(s.children) {
		if part != s && part.waits() {
			held := part.held
			part.held = change{}
			part.apply(held)
		}
	}
	if s.role != nil {
		s.role.after(&c)
	}
	if len(d.films) > 0 {
		if top, _ := s.top(); top.role != nil {
			if sh, ok := top.role.(*shell); ok {
				d.hurtFilm(sh)
			}
		}
	}
}

// take copies the new picture, and gives the app its memory back.
func (s *Surface) take(c *change) bool {
	b := c.buffer
	if b == nil {
		s.image = nil
		s.show(nil)
		return true
	}
	if !b.object.Alive() {
		return true // the app has thrown it away already; the old picture stays
	}
	if b.shared != nil {
		s.show(b)
		s.plain = b.opaque
		return true
	}
	s.show(nil)
	areas := slices.Clone(c.pictureDamage)
	for _, r := range c.damage {
		areas = append(areas, s.toPicture(r))
	}
	if s.image == nil || s.image.Width != b.width || s.image.Height != b.height {
		s.image = paint2d.NewImage(b.width, b.height)
		areas = []image.Rectangle{image.Rect(0, 0, b.width, b.height)}
	}
	if !b.copyTo(s.image, areas) {
		s.object.Error(shmFD, "the memory of a picture is gone")
		return false
	}
	s.plain = b.opaque
	b.object.Send("release")
	return true
}

// measure is the size the surface is shown at.
func (s *Surface) measure() image.Point {
	switch {
	case !s.drawn():
		return image.Point{}
	case s.want != image.Point{}:
		return s.want
	case !s.source.Empty():
		return image.Pt(int(s.source.Max.X-s.source.Min.X), int(s.source.Max.Y-s.source.Min.Y))
	}
	return s.pixels().Div(s.scale)
}

// part is the part of the picture that is shown.
func (s *Surface) part() paint2d.Rect {
	if s.source.Empty() {
		return paint2d.XYWH(0, 0, float32(s.pixels().X), float32(s.pixels().Y))
	}
	k := float32(s.scale)
	return paint2d.Rect{Min: paint2d.Pt(s.source.Min.X*k, s.source.Min.Y*k), Max: paint2d.Pt(s.source.Max.X*k, s.source.Max.Y*k)}
}

// toPicture gives the pixels under an area of the surface, rounded outwards.
func (s *Surface) toPicture(r image.Rectangle) image.Rectangle {
	if !s.drawn() || s.size.X == 0 || s.size.Y == 0 || !s.source.Empty() || s.want != (image.Point{}) {
		return endless
	}
	r = r.Intersect(image.Rectangle{Max: s.size})
	return image.Rectangle{Min: r.Min.Mul(s.scale), Max: r.Max.Mul(s.scale)}
}

func (s *Surface) fromPicture(r image.Rectangle) image.Rectangle {
	if !s.source.Empty() || s.want != (image.Point{}) {
		return endless
	}
	k := s.scale
	r = r.Intersect(endless)
	return image.Rect(r.Min.X/k-1, r.Min.Y/k-1, r.Max.X/k+1, r.Max.Y/k+1)
}

// takes says whether the surface wants the pointer at p, its own measure.
func (s *Surface) takes(p image.Point) bool {
	return s.drawn() && p.In(image.Rectangle{Max: s.size}) && (s.input == nil || s.input.has(p))
}

// at finds the part of s under p, and where in it.
func (s *Surface) at(p image.Point) (*Surface, image.Point) {
	if !s.drawn() {
		return nil, p // a surface without a picture hides its parts
	}
	for _, part := range slices.Backward(s.children) {
		if part == s {
			if s.takes(p) {
				return s, p
			}
		} else if found, where := part.at(p.Sub(part.place)); found != nil {
			return found, where
		}
	}
	return nil, p
}

// each calls fn for s and its parts, bottom to top, with their places.
func (s *Surface) each(at image.Point, fn func(*Surface, image.Point)) {
	if !s.drawn() {
		return
	}
	for _, part := range s.children {
		if part == s {
			fn(s, at)
		} else {
			part.each(at.Add(part.place), fn)
		}
	}
}

// top is the surface s is a part of, or s, and where s is in it.
func (s *Surface) top() (*Surface, image.Point) {
	at := image.Point{}
	for s.parent != nil {
		at, s = at.Add(s.place), s.parent
	}
	return s, at
}

func (s *Surface) gone() {
	s.desk.damageTree(s)
	s.desk.forget(s)
	unseen(s.moments)
	unseen(s.next.moments)
	unseen(s.held.moments)
	s.moments, s.next.moments, s.held.moments = nil, nil, nil
	s.image = nil
	s.show(nil)
	if s.parent != nil {
		s.parent.children = slices.DeleteFunc(s.parent.children, func(p *Surface) bool { return p == s })
		s.parent = nil
	}
	for _, part := range s.children {
		if part != s {
			part.parent = nil
		}
	}
	s.children = []*Surface{s}
	if w, ok := s.role.(interface{ surfaceGone() }); ok {
		w.surfaceGone()
	}
	s.role = nil
}

// part is the role of a surface that belongs to another.
type partRole struct{}

func (partRole) before(*change) bool { return true }
func (partRole) after(*change)       {}

// What wl_subcompositor's and wl_subsurface's error events can say.
const (
	partBadSurface = 0
	partBadParent  = 1
	partBadOrder   = 0
)

func (d *Desk) bindSubcompositor(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "get_subsurface" {
			return
		}
		s, parent := surfaceOf(r.Other(1)), surfaceOf(r.Other(2))
		if s.kind != "" && s.kind != "part" || s.parent != nil {
			o.Error(partBadSurface, "the surface has another use")
			return
		}
		if top, _ := parent.top(); top == s || parent == s {
			o.Error(partBadParent, "a surface cannot be a part of itself")
			return
		}
		s.kind, s.role, s.parent, s.synced = "part", partRole{}, parent, true
		parent.next.children = append(parent.order(), s)
		made := r.Made(0)
		made.Gone = func() {
			if s.parent == parent {
				d.damageTree(s)
				parent.children = slices.DeleteFunc(parent.children, func(p *Surface) bool { return p == s })
				s.parent, s.role = nil, nil
			}
		}
		made.Handle = func(r *wire.Request) {
			if s.parent != parent {
				return
			}
			switch r.Name {
			case "set_position":
				if parent.next.places == nil {
					parent.next.places = map[*Surface]image.Point{}
				}
				parent.next.places[s] = image.Pt(r.Int(0), r.Int(1))
			case "place_above", "place_below":
				order := slices.DeleteFunc(parent.order(), func(p *Surface) bool { return p == s })
				i := slices.Index(order, surfaceOf(r.Other(0)))
				if i < 0 {
					made.Error(partBadOrder, "the other surface is not beside this one")
					return
				}
				if r.Name == "place_above" {
					i++
				}
				parent.next.children = slices.Insert(order, i, s)
			case "set_sync":
				s.synced = true
			case "set_desync":
				s.synced = false
				if !s.waits() {
					held := s.held
					s.held = change{}
					s.apply(held)
				}
			}
		}
	}
}

// order is the order of the parts as the app last wanted it.
func (s *Surface) order() []*Surface {
	if s.next.children != nil {
		return slices.Clone(s.next.children)
	}
	if s.held.children != nil {
		return slices.Clone(s.held.children)
	}
	return slices.Clone(s.children)
}
