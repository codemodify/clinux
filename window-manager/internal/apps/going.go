package apps

import (
	"image"
	"maps"
	"slices"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/link"
	paint2d "goframework.io/graphics-paint2d"
)

// A window put away goes into its app's picture on the dock, where the shell says it is:
// it shrinks there, or is poured in as a genie. With no dock, or with windows that come
// not faded in (less motion), it is simply gone.

// going is a window on its way into the dock.
type going struct {
	w        *Window
	from, to image.Rectangle
	at       time.Time
}

// SetDocked is where each window's app is on the dock.
func (d *Desk) SetDocked(at map[uint32]link.Rect) {
	d.docked = maps.Clone(at)
}

// SetPeek shows one window alone, the others faint, as the dock's list of an app's
// windows points at it; 0 shows them all again.
func (d *Desk) SetPeek(id uint32) {
	if d.peek == id {
		return
	}
	if id != 0 && d.window(id) == nil {
		id = 0
	}
	d.peek = id
	d.damage(d.whole())
}

// peekFaint is how much of the other windows shows while one is peeked at.
const peekFaint = .12

// drawPeek draws the windows faint, then the one peeked at over them, even if it is put
// away or on another workspace.
func (d *Desk) drawPeek(c *paint2d.Context, area image.Rectangle) {
	var peeked *Window
	for _, w := range d.windows {
		if w.id == d.peek {
			peeked = w
			continue
		}
		if w.visible {
			c.DrawLayer(box(w.frame().Inset(-shadowSize-shadowDrop)), peekFaint, func(*paint2d.Context) { d.drawWindow(c, w, area) })
		}
	}
	if peeked != nil {
		d.drawWindow(c, peeked, area)
	}
}

// goingAway starts a window that is hidden now on its way to the dock, if it was put away.
func (d *Desk) goingAway(w *Window, all []link.Where) {
	to, ok := d.docked[w.id]
	if !ok || !d.Effects.Fade || d.snapping || to.W <= 0 {
		return
	}
	i := slices.IndexFunc(all, func(at link.Where) bool { return at.ID == w.id })
	if i < 0 || !all[i].Minimized {
		return
	}
	d.goings = append(d.goings, &going{w: w, from: w.frame(), to: to.Image(), at: time.Now()})
	d.again()
}

// drawGoing draws the windows on their way into the dock, over the others.
func (d *Desk) drawGoing(c *paint2d.Context, area image.Rectangle) {
	d.goings = slices.DeleteFunc(d.goings, func(g *going) bool {
		return time.Since(g.at) >= goTime*Slow || d.window(g.w.id) == nil
	})
	for _, g := range d.goings {
		d.again()
		t := ease(float64(time.Since(g.at)) / float64(goTime*Slow))
		if d.Effects.Genie {
			d.drawGenie(c, g, t, area)
			continue
		}
		f, to := g.from, g.to
		k := float32(1 - t + t*float64(to.Dx())/float64(max(f.Dx(), 1)))
		cx := float32(f.Min.X) + float32(to.Min.X+to.Dx()/2-f.Min.X-f.Dx()/2)*float32(t) + float32(f.Dx())/2
		cy := float32(f.Min.Y) + float32(to.Min.Y+to.Dy()/2-f.Min.Y-f.Dy()/2)*float32(t) + float32(f.Dy())/2
		c.Save()
		c.Translate(cx, cy)
		c.Scale(k, k)
		c.Translate(-float32(f.Min.X)-float32(f.Dx())/2, -float32(f.Min.Y)-float32(f.Dy())/2)
		c.DrawLayer(box(f.Inset(-shadowSize-shadowDrop)), float32(1-t*0.6), func(*paint2d.Context) { d.drawWindow(c, g.w, f.Inset(-shadowSize-shadowDrop)) })
		c.Restore()
	}
}

// drawGenie pours a window into the dock: drawn in strips across the way it goes, each
// narrowing towards the picture's width as it nears it, those nearest the dock first.
func (d *Desk) drawGenie(c *paint2d.Context, g *going, t float64, area image.Rectangle) {
	f, to := g.from, g.to
	// Along the way: down to a dock below, up, or sideways to one at the left or right.
	vertical := to.Min.Y >= f.Max.Y || to.Max.Y <= f.Min.Y
	n := strips
	for i := range n {
		// The strip's place across the window, 0 at the side away from the dock.
		p := (float64(i) + .5) / float64(n)
		var near float64 // how near the dock this strip is: 1 at the dock's side
		switch {
		case vertical && to.Min.Y >= f.Max.Y:
			near = p
		case vertical:
			near = 1 - p
		case to.Min.X >= f.Max.X:
			near = p
		default:
			near = 1 - p
		}
		// Those near the dock narrow first; the whole goes in at the end.
		narrow := ease(2*t - (1 - near))
		move := ease((t - 0.35) / 0.65)
		var src image.Rectangle
		if vertical {
			y0, y1 := f.Min.Y+f.Dy()*i/n, f.Min.Y+f.Dy()*(i+1)/n
			src = image.Rect(f.Min.X, y0, f.Max.X, y1+1)
		} else {
			x0, x1 := f.Min.X+f.Dx()*i/n, f.Min.X+f.Dx()*(i+1)/n
			src = image.Rect(x0, f.Min.Y, x1+1, f.Max.Y)
		}
		c.Save()
		if vertical {
			w := float64(f.Dx())*(1-narrow) + float64(to.Dx())*narrow
			cx := float64(f.Min.X+f.Dx()/2)*(1-narrow) + float64(to.Min.X+to.Dx()/2)*narrow
			k := w / float64(max(f.Dx(), 1))
			dy := float64(to.Min.Y+to.Dy()/2-(f.Min.Y+f.Dy()/2)) * move
			c.Translate(float32(cx), float32(dy))
			c.Scale(float32(k), 1)
			c.Translate(-float32(f.Min.X+f.Dx()/2), 0)
		} else {
			h := float64(f.Dy())*(1-narrow) + float64(to.Dy())*narrow
			cy := float64(f.Min.Y+f.Dy()/2)*(1-narrow) + float64(to.Min.Y+to.Dy()/2)*narrow
			k := h / float64(max(f.Dy(), 1))
			dx := float64(to.Min.X+to.Dx()/2-(f.Min.X+f.Dx()/2)) * move
			c.Translate(float32(dx), float32(cy))
			c.Scale(1, float32(k))
			c.Translate(0, -float32(f.Min.Y+f.Dy()/2))
		}
		c.ClipRect(box(src))
		d.drawWindow(c, g.w, f)
		c.Restore()
	}
}
