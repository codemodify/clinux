package apps

import (
	"image"
	"math"

	"github.com/codemodify/codalinux/window-manager/internal/link"
	paint2d "goframework.io/graphics-paint2d"
)

// DrawPointer draws the pointer: as the app under it wants, or our own.
func (d *Desk) DrawPointer(c *paint2d.Context) {
	p := &d.point
	if k := d.carry; k != nil && k.icon != nil && k.icon.drawn() {
		d.drawSurface(c, k.icon, k.iconArea().Min, image.Rectangle{Max: d.Size})
	}
	if s := p.look; s != nil {
		if s.drawn() {
			d.drawSurface(c, s, d.lookArea().Min, image.Rectangle{Max: d.Size})
		}
		return
	}
	if p.hidden {
		return
	}
	at := round(p.x, p.y)
	const side, middle = 48, 16
	turn, turned := d.turned()
	img := d.stamp([2]any{turn, turned}, side, side, func(c *paint2d.Context) {
		path := outline(middle, middle, 1, 0, [][2]float32{{0, 0}, {0, 17}, {4, 13}, {7, 20}, {10, 18.6}, {7, 12}, {12.5, 12}})
		if turned {
			path = arrows(middle, middle, turn)
		}
		c.DrawPath(path, paint2d.StrokePaint(paint2d.RGB(0, 0, 0), 2.4))
		c.DrawPath(path, paint2d.Fill(paint2d.White))
	})
	c.DrawImage(img, float32(at.X-middle), float32(at.Y-middle))
}

// turned is the direction in which the pointer would resize a window, if it would.
func (d *Desk) turned() (float64, bool) {
	switch d.hover.edge {
	case link.Left, link.Right:
		return 0, true
	case link.Top, link.Bottom:
		return math.Pi / 2, true
	case link.Left | link.Top, link.Right | link.Bottom:
		return math.Pi / 4, true
	case link.Right | link.Top, link.Left | link.Bottom:
		return -math.Pi / 4, true
	}
	return 0, false
}

// arrows is an arrow with two heads.
func arrows(x, y float32, turn float64) *paint2d.Path {
	sin, cos := math.Sincos(turn)
	return outline(x, y, float32(cos), float32(sin), [][2]float32{{-10, 0}, {-5, -5}, {-5, -1.3}, {5, -1.3}, {5, -5}, {10, 0}, {5, 5}, {5, 1.3}, {-5, 1.3}, {-5, 5}})
}

func outline(x, y, cos, sin float32, points [][2]float32) *paint2d.Path {
	p := paint2d.NewPath()
	for i, at := range points {
		px, py := x+at[0]*cos-at[1]*sin, y+at[0]*sin+at[1]*cos
		if i == 0 {
			p.MoveTo(px, py)
		} else {
			p.LineTo(px, py)
		}
	}
	p.Close()
	return p
}
