package apps

import (
	"image"
	"math"
	"slices"

	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/wire"
	paint2d "goframework.io/graphics-paint2d"
	wayland "goframework.io/system-wayland"
)

// Screen is a monitor that is on.
type Screen struct {
	Name, Make, Model string
	Place             image.Point // of its corner, in the measure of windows
	Pixels            image.Point // as the monitor has them
	Scale             float64     // pixels for one step in the measure of windows, in steps of 1/120
	Turn              int         // quarter turns
	WidthMM, HeightMM int
	Refresh           int // thousandths of a hertz

	area    image.Rectangle
	edges   link.Edges // the room kept for the panel and the dock
	global  *wire.Global
	outputs []*wire.Object
	told    []*wire.Object // the apps' questions answered by the picture on its way
	moments []*wire.Object // the same, of those that want to know exactly
	beats   uint64
}

const scaleSteps = 120

// measure is the size of a screen for windows.
func (s *Screen) measure() image.Point {
	p := s.Pixels
	if s.Turn%2 == 1 {
		p.X, p.Y = p.Y, p.X
	}
	return image.Pt(max(int(float64(p.X)/s.Scale+.5), 1), max(int(float64(p.Y)/s.Scale+.5), 1))
}

// Area is the screen in the measure of windows.
func (s *Screen) Area() image.Rectangle { return s.area }

// matrix brings the measure of windows to the monitor's pixels.
func (s *Screen) matrix() paint2d.Matrix {
	k := float32(s.Scale)
	x, y, w, h := float32(s.area.Min.X), float32(s.area.Min.Y), float32(s.Pixels.X), float32(s.Pixels.Y)
	switch s.Turn {
	case 1:
		return paint2d.Matrix{B: -k, C: k, E: -k * y, F: h + k*x}
	case 2:
		return paint2d.Matrix{A: -k, D: -k, E: w + k*x, F: h + k*y}
	case 3:
		return paint2d.Matrix{B: k, C: -k, E: w + k*y, F: -k * x}
	}
	return paint2d.Matrix{A: k, D: k, E: -k * x, F: -k * y}
}

// ToPixels gives the pixels that an area touches, on this screen only.
func (s *Screen) ToPixels(r image.Rectangle) image.Rectangle {
	r = r.Intersect(s.area)
	if r.Empty() {
		return image.Rectangle{}
	}
	b := s.matrix().TransformRect(box(r))
	const slack = 1. / 64 // what is lost in computing is not another pixel
	out := image.Rect(int(math.Floor(float64(b.Min.X)+slack)), int(math.Floor(float64(b.Min.Y)+slack)), int(math.Ceil(float64(b.Max.X)-slack)), int(math.Ceil(float64(b.Max.Y)-slack)))
	return out.Intersect(image.Rectangle{Max: s.Pixels})
}

// fromPixels gives the area that some pixels touch.
func (s *Screen) fromPixels(r image.Rectangle) image.Rectangle {
	inverse, ok := s.matrix().Invert()
	if !ok {
		return s.area
	}
	b := inverse.TransformRect(box(r))
	const slack = 1. / 64
	return image.Rect(int(math.Floor(float64(b.Min.X)+slack)), int(math.Floor(float64(b.Min.Y)+slack)), int(math.Ceil(float64(b.Max.X)-slack)), int(math.Ceil(float64(b.Max.Y)-slack))).Intersect(s.area)
}

// Onto is where an absolute place from 0 to 1 on the monitor is, as a tablet or a virtual
// machine gives it.
func (s *Screen) Onto(x, y float64) (float64, float64) {
	switch s.Turn {
	case 1:
		x, y = 1-y, x
	case 2:
		x, y = 1-x, 1-y
	case 3:
		x, y = y, 1-x
	}
	return float64(s.area.Min.X) + x*float64(s.area.Dx()), float64(s.area.Min.Y) + y*float64(s.area.Dy())
}

// SetScreens says which screens there are now, the main one first. None changes nothing:
// the windows wait for a screen to come back.
func (d *Desk) SetScreens(list []*Screen) {
	if len(list) == 0 {
		return
	}
	old := d.screens
	d.screens = list
	for _, s := range list {
		s.area = image.Rectangle{Min: s.Place, Max: s.Place.Add(s.measure())}
		s.edges = d.strips[s.Name].Fit(s.area.Size())
	}
	for _, o := range old {
		if slices.Contains(list, o) {
			continue
		}
		for _, n := range list { // the same monitor, set up in another way
			if n.Name == o.Name && n.global == nil {
				n.global, n.outputs, n.told, n.moments, n.beats = o.global, o.outputs, o.told, o.moments, o.beats
				n.global.Bind = func(w *wire.Object) { d.bindOutput(n, w) }
				for s := range d.surfaces {
					if i := slices.Index(s.on, o); i >= 0 {
						s.on[i] = n
					}
				}
				o.global, o.outputs, o.told, o.moments = nil, nil, nil, nil
				break
			}
		}
		if o.global == nil {
			continue
		}
		for s := range d.surfaces {
			if i := slices.Index(s.on, o); i >= 0 {
				s.on = slices.Delete(s.on, i, i+1)
				for _, w := range o.outputs {
					if w.Client == s.object.Client {
						s.object.Send("leave", w)
					}
				}
			}
		}
		for _, t := range o.told {
			t.Send("done", d.point.time)
			t.Destroy()
		}
		unseen(o.moments)
		o.told, o.moments = nil, nil
		d.Server.Remove(o.global)
	}
	for _, s := range list {
		if s.global == nil {
			s.global = d.Server.Add("wl_output", 4, func(o *wire.Object) { d.bindOutput(s, o) })
			continue
		}
		for _, o := range s.outputs {
			s.describe(o)
		}
	}
	for _, x := range d.placed {
		x.tell()
	}
	if d.lock != nil {
		clear(d.lock.painted)
		clear(d.lock.seen)
		for x := range d.lock.surfaces {
			x.configure()
		}
	}
	d.News = true
	for _, x := range d.layers {
		if x.asked {
			x.configure()
		}
	}
	if d.Report != nil {
		d.Report(link.Report{Screens: d.about()})
	} else {
		for _, w := range d.windows { // nobody else brings them back
			if at := w.frame(); w.visible && d.screenWith(at) == nil {
				w.place = list[0].area.Min.Add(image.Pt(w.edges().left, w.bar()))
			}
		}
	}
	d.choice, d.guide = nil, image.Rectangle{}
	d.Damage = append(d.Damage[:0], d.whole())
	d.rescreen()
	d.Point(d.point.time, d.point.x, d.point.y)
}

func (d *Desk) about() []link.Screen {
	var out []link.Screen
	for _, s := range d.screens {
		out = append(out, link.Screen{Name: s.Name, Area: link.From(s.work()), Full: link.From(s.area)})
	}
	return out
}

// whole is the area around all screens.
// Repaint paints all of the screens again, as after the wallpaper changed.
func (d *Desk) Repaint() { d.damage(d.whole()) }

func (d *Desk) whole() image.Rectangle {
	r := image.Rectangle{}
	for _, s := range d.screens {
		r = r.Union(s.area)
	}
	return r
}

// screenWith is the screen that has most of r, or nil.
func (d *Desk) screenWith(r image.Rectangle) *Screen {
	var best *Screen
	most := 0
	for _, s := range d.screens {
		if o := s.area.Intersect(r); o.Dx()*o.Dy() > most {
			best, most = s, o.Dx()*o.Dy()
		}
	}
	return best
}

// nearest gives the place on a screen that is nearest to x, y, and that screen.
func (d *Desk) nearest(x, y float64) (float64, float64, *Screen) {
	var bx, by float64
	var best *Screen
	least := math.Inf(1)
	for _, s := range d.screens {
		a := s.area
		nx := min(max(x, float64(a.Min.X)), float64(a.Max.X)-.01)
		ny := min(max(y, float64(a.Min.Y)), float64(a.Max.Y)-.01)
		if n := (nx-x)*(nx-x) + (ny-y)*(ny-y); n < least {
			bx, by, best, least = nx, ny, s, n
		}
	}
	return bx, by, best
}

// used is the screen with the pointer.
func (d *Desk) used() *Screen {
	_, _, s := d.nearest(d.point.x, d.point.y)
	return s
}

// home is the screen a surface is drawn for.
func (d *Desk) home(s *Surface) *Screen {
	top, _ := s.top()
	if x, ok := top.role.(*lockSurface); ok {
		if on := x.screen(); on != nil {
			return on
		}
	}
	if x := layerOf(top.role); x != nil && x.screen() != nil {
		return x.screen()
	}
	if _, ok := top.role.(*panel); ok {
		if at, shown := d.anchor(); shown {
			_, _, on := d.nearest(float64(at.Min.X), float64(at.Min.Y))
			return on
		}
	}
	if sh, ok := top.role.(*shell); ok {
		for sh.menu != nil {
			sh = sh.menu.parent
		}
		if w := sh.window; w != nil && w.visible && w.surface != nil {
			if on := d.screenWith(w.frame()); on != nil {
				return on
			}
		}
	}
	return d.used()
}

func (d *Desk) bindOutput(s *Screen, o *wire.Object) {
	s.outputs = append(s.outputs, o)
	o.Gone = func() {
		for _, s := range d.screens {
			s.outputs = without(s.outputs, o)
		}
	}
	s.describe(o)
	for x := range d.surfaces {
		if x.object.Client == o.Client && slices.Contains(x.on, s) {
			x.object.Send("enter", o)
		}
	}
}

func (s *Screen) describe(o *wire.Object) {
	turns := [4]int32{wayland.WlOutputTransformNormal, wayland.WlOutputTransform90, wayland.WlOutputTransform180, wayland.WlOutputTransform270}
	name := func(text string) string {
		if text == "" {
			return "unknown"
		}
		return text
	}
	o.Send("geometry", int32(s.area.Min.X), int32(s.area.Min.Y), int32(s.WidthMM), int32(s.HeightMM), int32(wayland.WlOutputSubpixelUnknown), name(s.Make), name(s.Model), turns[s.Turn])
	o.Send("mode", uint32(wayland.WlOutputModeCurrent), int32(s.Pixels.X), int32(s.Pixels.Y), int32(s.Refresh))
	o.Send("scale", int32(math.Ceil(s.Scale)))
	o.Send("name", s.Name)
	o.Send("description", s.Name)
	o.Send("done")
}

// rescreen tells apps on which screens their windows are, and how large to draw.
func (d *Desk) rescreen() {
	for s := range d.surfaces {
		d.rescale(s)
		var on []*Screen
		if top, at := s.top(); s.drawn() {
			if sh, ok := top.role.(*shell); ok && sh.visible() {
				area := image.Rectangle{Max: s.size}.Add(sh.origin().Add(at))
				for _, o := range d.screens {
					if o.area.Overlaps(area) {
						on = append(on, o)
					}
				}
			} else if x, ok := top.role.(*lockSurface); ok && x.screen() != nil {
				on = append(on, x.screen())
			} else if x, ok := top.role.(*layer); ok && x.screen() != nil {
				on = append(on, x.screen())
			} else if _, ok := top.role.(*panel); ok {
				if at, shown := d.position(s); shown {
					if o := d.screenWith(image.Rectangle{Min: at, Max: at.Add(s.size)}); o != nil {
						on = append(on, o)
					}
				}
			}
		}
		if slices.Equal(on, s.on) {
			continue
		}
		tell := func(event string, list, but []*Screen) {
			for _, o := range list {
				if slices.Contains(but, o) {
					continue
				}
				for _, w := range o.outputs {
					if w.Client == s.object.Client {
						s.object.Send(event, w)
					}
				}
			}
		}
		tell("enter", on, s.on)
		tell("leave", s.on, on)
		s.on = on
	}
}

// rescale tells an app how large to draw a surface.
func (d *Desk) rescale(s *Surface) {
	home := d.home(s)
	if home == nil || s.told == home.Scale {
		return
	}
	s.told = home.Scale
	s.object.Send("preferred_buffer_scale", int32(math.Ceil(home.Scale)))
	if s.exact != nil {
		s.exact.Send("preferred_scale", uint32(math.Round(home.Scale*scaleSteps)))
	}
}

const scaleTwice = 0 // what wp_fractional_scale_manager_v1's error event can say

func (d *Desk) bindScales(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "get_fractional_scale" {
			return
		}
		s, made := surfaceOf(r.Other(1)), r.Made(0)
		if s.exact != nil {
			o.Error(scaleTwice, "the surface has a scale already")
			return
		}
		s.exact, s.told = made, 0
		made.Gone = func() { s.exact = nil }
		d.rescale(s)
	}
}

// placed is an app's question where a screen is.
type placed struct {
	object *wire.Object
	output *wire.Object
	desk   *Desk
}

func (x *placed) tell() {
	for _, s := range x.desk.screens {
		if slices.Contains(s.outputs, x.output) {
			x.object.Send("logical_position", int32(s.area.Min.X), int32(s.area.Min.Y))
			x.object.Send("logical_size", int32(s.area.Dx()), int32(s.area.Dy()))
			x.object.Send("name", s.Name)
			x.object.Send("description", s.Name)
			if x.object.Version < 3 {
				x.object.Send("done")
			} else {
				x.output.Send("done")
			}
		}
	}
}

func (d *Desk) bindPlaces(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "get_xdg_output" {
			return
		}
		x := &placed{r.Made(0), r.Other(1), d}
		d.placed = append(d.placed, x)
		x.object.Gone = func() { d.placed = slices.DeleteFunc(d.placed, func(o *placed) bool { return o == x }) }
		x.tell()
	}
}

// Waiting says that an app wants to know when the next picture is on this screen, though
// none is needed.
func (d *Desk) Waiting(on *Screen) bool {
	for s := range d.surfaces {
		if len(s.frames)+len(s.moments) > 0 && d.draws(s, on) {
			return true
		}
	}
	return false
}

// draws says whether a surface goes at the pace of this screen. One that nobody sees need
// not draw.
func (d *Desk) draws(s *Surface, on *Screen) bool {
	if top, _ := s.top(); top.role != nil {
		x := layerOf(top.role)
		if _, ok := top.role.(*lockSurface); d.lock != nil && !ok && !(x != nil && x.lock()) {
			return false
		}
		if sh, ok := top.role.(*shell); ok && sh.shown() && !sh.visible() && !d.filming(sh.window) {
			return false
		}
	}
	return d.home(s) == on
}

// Painted says that a picture with all changes so far is on its way to a screen.
func (d *Desk) Painted(on *Screen) {
	if d.lock != nil {
		d.lock.painted[on.Name] = true
	}
	for s := range d.surfaces {
		if len(s.frames)+len(s.moments) > 0 && d.draws(s, on) {
			on.told, on.moments = append(on.told, s.frames...), append(on.moments, s.moments...)
			s.frames, s.moments = nil, nil
		}
	}
}

// Shown says that the picture is on the screen, at a time in millionths of a second. beat
// is false if there was no new one, only its time.
func (d *Desk) Shown(on *Screen, micros int64, beat bool) {
	at := uint32(micros / 1000)
	if d.lock != nil && d.lock.painted[on.Name] {
		d.lock.seen[on.Name] = true
		d.tellLocked()
	}
	for _, o := range on.told {
		o.Send("done", at)
		o.Destroy()
	}
	on.told = on.told[:0]
	on.seen(on.moments, micros, beat)
	on.moments = on.moments[:0]
}

// grid moves the edges of a rectangle to whole pixels of the screen being painted, so that
// pictures stay sharp. A picture of nearly that size keeps its own.
func (d *Desk) grid(r image.Rectangle, picture image.Point) paint2d.Rect {
	s := d.painting
	if s == nil || s.Scale == math.Trunc(s.Scale) {
		return box(r)
	}
	edge := func(at, size, corner, pixels int) (float32, float32) {
		a, b := math.Round(float64(at-corner)*s.Scale), math.Round(float64(at+size-corner)*s.Scale)
		if pixels > 0 && math.Abs(float64(pixels)-float64(size)*s.Scale) <= 1 {
			b = a + float64(pixels)
		}
		return float32(a/s.Scale) + float32(corner), float32(b/s.Scale) + float32(corner)
	}
	x0, x1 := edge(r.Min.X, r.Dx(), s.area.Min.X, picture.X)
	y0, y1 := edge(r.Min.Y, r.Dy(), s.area.Min.Y, picture.Y)
	return paint2d.Rect{Min: paint2d.Pt(x0, y0), Max: paint2d.Pt(x1, y1)}
}

// scale is the scale of the screen being painted.
func (d *Desk) scale() float32 {
	if d.painting == nil {
		return 1
	}
	return float32(d.painting.Scale)
}
