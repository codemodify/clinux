package apps

import (
	"image"
	"math"
	"time"

	paint2d "goframework.io/graphics-paint2d"
)

// Effects are how windows come and go; system-config sets them.
type Effects struct {
	Fade   bool // windows that come are faded in
	Slide  bool // workspaces slide sideways
	Cube   bool // workspaces turn as the sides of a cube
	Wobbly bool // a window that is dragged wobbles
	// Vertical turns the cube up and down: the next workspace comes from below.
	Vertical bool
	// Genie pours a window put away into its picture on the dock; else it shrinks there.
	Genie bool
}

// Slow makes the effects take this many times longer, to see them at work.
var Slow time.Duration = 1

const (
	fadeTime  = 160 * time.Millisecond
	slideTime = 260 * time.Millisecond
	cubeTime  = 520 * time.Millisecond
	goTime    = 380 * time.Millisecond // a window put away into the dock
)

const strips = 32 // a wobbling window is drawn in this many strips

// ease goes from 0 to 1 slowly at both ends.
func ease(t float64) float64 {
	t = min(max(t, 0), 1)
	return t * t * (3 - 2*t)
}

// again has the screens painted once more: an effect is not over.
func (d *Desk) again() { d.moving = true }

// fading draws a window that has just come, lighter and a little smaller.
func (d *Desk) fading(c *paint2d.Context, w *Window, draw func()) {
	t := float64(time.Since(w.born)) / float64(fadeTime*Slow)
	if w.born.IsZero() || t >= 1 || d.snapping {
		draw()
		return
	}
	d.again()
	e := ease(t)
	f := w.frame()
	cx, cy := float32(f.Min.X)+float32(f.Dx())/2, float32(f.Min.Y)+float32(f.Dy())/2
	k := float32(.94 + .06*e)
	c.Save()
	defer c.Restore()
	c.Translate(cx, cy)
	c.Scale(k, k)
	c.Translate(-cx, -cy)
	c.DrawLayer(box(f.Inset(-shadowSize-shadowDrop)), float32(e), func(*paint2d.Context) { draw() })
}

// turn is going from one workspace to another: the windows of the one before slide away,
// or the two turn as the sides of a cube.
type turn struct {
	begun    time.Time
	way      int // 1: to a workspace after, -1: before
	leaving  []*Window
	cube     bool
	old, now map[*Screen]*paint2d.Image
}

func (t *turn) done() float64 {
	long := slideTime
	if t.cube {
		long = cubeTime
	}
	return float64(time.Since(t.begun)) / float64(long*Slow)
}

// beginTurn starts going to another workspace. It is called before the windows of the one
// before are hidden.
func (d *Desk) beginTurn(from, to int) {
	if from == 0 || from == to || d.lock != nil || !(d.Effects.Slide || d.Effects.Cube) {
		d.turning = nil
		return
	}
	t := &turn{begun: time.Now(), way: 1, cube: d.Effects.Cube}
	if to < from {
		t.way = -1
	}
	for _, w := range d.windows {
		if w.visible {
			t.leaving = append(t.leaving, w)
		}
	}
	if t.cube {
		t.old = d.snapshots()
	}
	d.turning = t
}

// endTurn is called when the windows of the workspace are shown.
func (d *Desk) endTurn() {
	if t := d.turning; t != nil && t.cube && t.now == nil {
		t.now = d.snapshots()
	}
	if d.turning != nil {
		d.damage(d.whole())
	}
}

// snapshots paint what each screen shows now, without the panel, into pictures.
func (d *Desk) snapshots() map[*Screen]*paint2d.Image {
	out := map[*Screen]*paint2d.Image{}
	d.snapping = true
	defer func() { d.snapping = false }()
	for _, s := range d.screens {
		size := s.Pixels
		img := paint2d.NewImage(size.X, size.Y)
		c := paint2d.NewContext(img)
		d.draw(c, s, image.Rectangle{Max: size}, func(c *paint2d.Context) {
			if d.Back != nil {
				d.Back(c, s)
			} else {
				c.DrawRect(box(s.area), paint2d.Fill(paint2d.RGB(.1, .13, .16)))
			}
		}, false)
		img.Touch()
		out[s] = img
	}
	return out
}

// drawTurn draws a screen while going to another workspace. It is false when nothing is
// turning.
func (d *Desk) drawTurn(c *paint2d.Context, on *Screen, area image.Rectangle, back func(*paint2d.Context)) bool {
	t := d.turning
	if t == nil || d.snapping {
		return false
	}
	p := t.done()
	if p >= 1 {
		d.turning = nil
		d.damage(d.whole())
		return false
	}
	d.again()
	e := ease(p)
	if t.cube && t.old[on] != nil && t.now[on] != nil {
		d.drawCube(c, on, t, e)
		return true
	}
	back(c)
	width := float32(on.area.Dx())
	c.Save()
	c.Translate(-float32(t.way)*width*float32(e), 0)
	for _, w := range t.leaving {
		d.drawWindow(c, w, w.frame().Inset(-shadowSize-shadowDrop))
	}
	c.Restore()
	c.Save()
	c.Translate(float32(t.way)*width*float32(1-e), 0)
	for _, w := range d.windows {
		if w.visible {
			d.drawWindow(c, w, w.frame().Inset(-shadowSize-shadowDrop))
		}
	}
	c.Restore()
	return true
}

// drawCube turns the picture of the workspace before away and the next one in, as two
// sides of a cube seen from in front: sideways, or up and down where Vertical is set. They
// are drawn in narrow strips, each as large as it is far away.
func (d *Desk) drawCube(c *paint2d.Context, on *Screen, t *turn, e float64) {
	a := on.area
	c.DrawRect(box(a), paint2d.Fill(paint2d.RGB(.03, .04, .05)))
	vertical := d.Effects.Vertical
	// w is the side along which it turns, across the other one.
	w, across := float64(a.Dx()), float64(a.Dy())
	start, middleAcross := float64(a.Min.X), float64(a.Min.Y)
	if vertical {
		w, across = across, w
		start, middleAcross = middleAcross, start
	}
	far := 1.6 * w           // from the eye to the side in front
	middle := far + w/2      // to the middle of the cube
	angle := e * math.Pi / 2 // how far it has turned
	if t.way < 0 {
		angle = -angle
	}
	// Seen a little from further away while it turns.
	back := 1 + .25*math.Sin(e*math.Pi)
	// About one strip for every 6 pixels: fewer show as steps on the slanting edges.
	n := max(48, int(w/6))
	face := func(img *paint2d.Image, side float64) {
		length, wide := float32(img.Width), float32(img.Height)
		if vertical {
			length, wide = wide, length
		}
		scale := length / float32(w)
		for i := range n {
			u0, u1 := -w/2+w*float64(i)/float64(n), -w/2+w*float64(i+1)/float64(n)
			// A point of this side, turned with the cube: x along it, z toward the eye.
			at := func(u float64) (float64, float64) {
				x, z := u, -w/2 // the side in front
				if side != 0 {  // the side beside it
					x, z = side*w/2, side*u
				}
				x, z = x*math.Cos(angle)+z*math.Sin(angle), -x*math.Sin(angle)+z*math.Cos(angle)
				return x, middle*back + z
			}
			x0, z0 := at(u0)
			x1, z1 := at(u1)
			k0, k1 := far/z0, far/z1
			s0, s1 := x0*k0, x1*k1
			if s1 <= s0 {
				continue // turned away
			}
			size := across * (k0 + k1) / 2
			// On whole pixels, so that strips meet exactly: edges smoothed half and half
			// would let the dark behind them show through as lines.
			begin, end := math.Round(start+w/2+s0), math.Round(start+w/2+s1)
			if end <= begin {
				continue
			}
			along, long := float32(begin), float32(end-begin)
			side0, side1 := float32(u0+w/2)*scale, float32(u1+w/2)*scale
			at0 := float32(middleAcross + (across-size)/2)
			src := paint2d.Rect{Min: paint2d.Pt(side0, 0), Max: paint2d.Pt(side1, wide)}
			dst := paint2d.XYWH(along, at0, long, float32(size))
			if vertical {
				src = paint2d.Rect{Min: paint2d.Pt(0, side0), Max: paint2d.Pt(wide, side1)}
				dst = paint2d.XYWH(at0, along, float32(size), long)
			}
			c.DrawImageRectPaint(img, src, dst, paint2d.Paint{Opacity: 1})
			// The side turned away is darker.
			if shade := float32(min(max(1-(s1-s0)/(w/float64(n)), 0), 1)) * .6; shade > 0 {
				c.DrawRect(dst, paint2d.Fill(paint2d.RGBA(0, 0, 0, shade)))
			}
		}
	}
	face(t.old[on], 0)
	face(t.now[on], float64(t.way))
}

// wobble is how far each strip of a dragged window lags behind it.
type wobble struct {
	off, speed [strips]paint2d.Point
	held       float32 // where it was taken, from 0 at the top to 1 at the bottom
	last       time.Time
}

// pulled tells a dragged window that it moved: the strips far from where it is held lag.
func (d *Desk) pulled(w *Window, by image.Point) {
	if !d.Effects.Wobbly || by == (image.Point{}) {
		return
	}
	if w.wob == nil {
		f := w.frame()
		w.wob = &wobble{held: min(max(float32(int(d.point.y)-f.Min.Y)/float32(max(f.Dy(), 1)), 0), 1), last: time.Now()}
	}
	for i := range strips {
		weight := float32(math.Abs(float64((float32(i)+.5)/strips - w.wob.held)))
		w.wob.off[i].X -= float32(by.X) * weight * .9
		w.wob.off[i].Y -= float32(by.Y) * weight * .5
	}
	d.damageShell(w.shell)
}

// drawWobbly draws a window in strips, each where its spring has it now.
func (d *Desk) drawWobbly(c *paint2d.Context, w *Window, area image.Rectangle) bool {
	b := w.wob
	if b == nil || d.snapping {
		return false
	}
	now := time.Now()
	dt := float32(min(now.Sub(b.last).Seconds(), .05))
	b.last = now
	still := true
	for i := range strips {
		const stiff, damp = 180, 14
		for _, v := range []struct{ off, speed *float32 }{{&b.off[i].X, &b.speed[i].X}, {&b.off[i].Y, &b.speed[i].Y}} {
			*v.speed += (-stiff**v.off - damp**v.speed) * dt
			*v.off += *v.speed * dt
			if *v.off > .3 || *v.off < -.3 || *v.speed > .3 || *v.speed < -.3 {
				still = false
			}
		}
	}
	if still {
		w.wob = nil
		d.damageShell(w.shell)
		return false
	}
	d.again()
	f := w.frame()
	top, bottom := f.Min.Y-shadowSize, f.Max.Y+shadowSize+shadowDrop
	for i := range strips {
		y0, y1 := top+(bottom-top)*i/strips, top+(bottom-top)*(i+1)/strips
		c.Save()
		c.Translate(b.off[i].X, b.off[i].Y)
		c.ClipRect(box(image.Rect(f.Min.X-shadowSize-200, y0, f.Max.X+shadowSize+200, y1+1)))
		d.drawWindow(c, w, area.Inset(-200))
		c.Restore()
	}
	return true
}

// drawPrivate draws, in the place of a private window, that something is there.
func (d *Desk) drawPrivate(c *paint2d.Context, w *Window) {
	f := w.frame()
	c.DrawRoundRect(box(f), corner, corner, paint2d.Fill(paint2d.RGB(.10, .12, .15)))
	d.text(c, "Private", float32(f.Min.X)+float32(f.Dx())/2, float32(f.Min.Y)+float32(f.Dy())/2, float32(f.Dx()-20), inkFaint)
}
