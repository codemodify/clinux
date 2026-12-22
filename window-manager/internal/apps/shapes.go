package apps

import (
	"image"
	"math"

	"github.com/codemodify/clinux/window-manager/internal/wire"
	paint2d "goframework.io/graphics-paint2d"
	wayland "goframework.io/system-wayland"
)

// bindShapes lets apps name a look of the pointer instead of drawing one.
func (d *Desk) bindShapes(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "get_pointer" && r.Name != "get_tablet_tool_v2" {
			return
		}
		made := r.Made(0)
		made.Handle = func(r *wire.Request) {
			if r.Name != "set_shape" {
				return
			}
			shape := r.Uint(1)
			if shape < wayland.WpCursorShapeDeviceV1ShapeDefault || shape > wayland.WpCursorShapeDeviceV1ShapeAllResize {
				made.Error(wayland.WpCursorShapeDeviceV1ErrorInvalidShape, "there is no shape %d", shape)
				return
			}
			p := &d.point
			if d.carry != nil || p.over == nil || p.over.object.Client != made.Client || r.Uint(0) != p.entered {
				return
			}
			d.damagePointer()
			p.look, p.hidden, p.shape = nil, false, shape
			d.damagePointer()
		}
	}
}

// Pointers are drawn on a square, with the place they point at in the middle of its upper
// left part.
const (
	lookSide   = 48
	lookMiddle = 16
)

// edged draws a filled shape in white with a black edge.
func edged(c *paint2d.Context, p *paint2d.Path) {
	c.DrawPath(p, paint2d.StrokePaint(paint2d.RGB(0, 0, 0), 2.4))
	c.DrawPath(p, paint2d.Fill(paint2d.White))
}

// lined draws lines in white with a black edge.
func lined(c *paint2d.Context, wide float32, p *paint2d.Path) {
	c.DrawPath(p, paint2d.StrokePaint(paint2d.RGB(0, 0, 0), wide+2))
	c.DrawPath(p, paint2d.StrokePaint(paint2d.White, wide))
}

func lines(points ...[4]float32) *paint2d.Path {
	p := paint2d.NewPath()
	for _, l := range points {
		p.MoveTo(lookMiddle+l[0], lookMiddle+l[1])
		p.LineTo(lookMiddle+l[2], lookMiddle+l[3])
	}
	return p
}

func circle(x, y, radius float32) *paint2d.Path {
	p := paint2d.NewPath()
	p.AddCircle(paint2d.Pt(lookMiddle+x, lookMiddle+y), radius)
	return p
}

func shape(points ...[2]float32) *paint2d.Path { return outline(lookMiddle, lookMiddle, 1, 0, points) }

func arrow() *paint2d.Path {
	return shape([][2]float32{{0, 0}, {0, 17}, {4, 13}, {7, 20}, {10, 18.6}, {7, 12}, {12.5, 12}}...)
}

// turns are the shapes that show a direction to resize in.
var turns = map[uint32]float64{
	wayland.WpCursorShapeDeviceV1ShapeEResize:    0,
	wayland.WpCursorShapeDeviceV1ShapeWResize:    0,
	wayland.WpCursorShapeDeviceV1ShapeEwResize:   0,
	wayland.WpCursorShapeDeviceV1ShapeColResize:  0,
	wayland.WpCursorShapeDeviceV1ShapeNResize:    math.Pi / 2,
	wayland.WpCursorShapeDeviceV1ShapeSResize:    math.Pi / 2,
	wayland.WpCursorShapeDeviceV1ShapeNsResize:   math.Pi / 2,
	wayland.WpCursorShapeDeviceV1ShapeRowResize:  math.Pi / 2,
	wayland.WpCursorShapeDeviceV1ShapeNwResize:   math.Pi / 4,
	wayland.WpCursorShapeDeviceV1ShapeSeResize:   math.Pi / 4,
	wayland.WpCursorShapeDeviceV1ShapeNwseResize: math.Pi / 4,
	wayland.WpCursorShapeDeviceV1ShapeNeResize:   -math.Pi / 4,
	wayland.WpCursorShapeDeviceV1ShapeSwResize:   -math.Pi / 4,
	wayland.WpCursorShapeDeviceV1ShapeNeswResize: -math.Pi / 4,
}

// drawShape draws one of the pointers that apps can name.
func drawShape(c *paint2d.Context, name uint32) {
	if turn, ok := turns[name]; ok {
		edged(c, arrows(lookMiddle, lookMiddle, turn))
		return
	}
	switch name {
	case wayland.WpCursorShapeDeviceV1ShapePointer:
		edged(c, shape([][2]float32{{-2, 0}, {0, -1.5}, {2, 0}, {2, 7}, {4.5, 6.2}, {6, 7.6}, {8, 7.4}, {9.5, 9.5}, {9.5, 14}, {7.5, 20}, {-2, 20}, {-7, 12.5}, {-5.5, 10.6}, {-2, 13.4}}...))
	case wayland.WpCursorShapeDeviceV1ShapeText:
		lined(c, 1.4, lines([4]float32{0, -8, 0, 8}, [4]float32{-3, -8.6, 3, -8.6}, [4]float32{-3, 8.6, 3, 8.6}))
	case wayland.WpCursorShapeDeviceV1ShapeVerticalText:
		lined(c, 1.4, lines([4]float32{-8, 0, 8, 0}, [4]float32{-8.6, -3, -8.6, 3}, [4]float32{8.6, -3, 8.6, 3}))
	case wayland.WpCursorShapeDeviceV1ShapeCrosshair:
		lined(c, 1.2, lines([4]float32{-10, 0, 10, 0}, [4]float32{0, -10, 0, 10}))
	case wayland.WpCursorShapeDeviceV1ShapeCell:
		lined(c, 3.4, lines([4]float32{-8, 0, 8, 0}, [4]float32{0, -8, 0, 8}))
	case wayland.WpCursorShapeDeviceV1ShapeMove, wayland.WpCursorShapeDeviceV1ShapeAllScroll, wayland.WpCursorShapeDeviceV1ShapeAllResize:
		both := []*paint2d.Path{arrows(lookMiddle, lookMiddle, 0), arrows(lookMiddle, lookMiddle, math.Pi/2)}
		for _, p := range both {
			c.DrawPath(p, paint2d.StrokePaint(paint2d.RGB(0, 0, 0), 2.4))
		}
		for _, p := range both {
			c.DrawPath(p, paint2d.Fill(paint2d.White))
		}
	case wayland.WpCursorShapeDeviceV1ShapeNotAllowed, wayland.WpCursorShapeDeviceV1ShapeNoDrop:
		p := circle(0, 0, 8)
		p.MoveTo(lookMiddle-5.6, lookMiddle-5.6)
		p.LineTo(lookMiddle+5.6, lookMiddle+5.6)
		lined(c, 2.2, p)
	case wayland.WpCursorShapeDeviceV1ShapeWait:
		edged(c, shape([][2]float32{{-6, -9}, {6, -9}, {6, -6.5}, {1, 0}, {6, 6.5}, {6, 9}, {-6, 9}, {-6, 6.5}, {-1, 0}, {-6, -6.5}}...))
	case wayland.WpCursorShapeDeviceV1ShapeGrab:
		edged(c, hand(0))
	case wayland.WpCursorShapeDeviceV1ShapeGrabbing:
		edged(c, hand(5))
	case wayland.WpCursorShapeDeviceV1ShapeZoomIn, wayland.WpCursorShapeDeviceV1ShapeZoomOut:
		lined(c, 3, lines([4]float32{5, 5, 11, 11}))
		c.DrawPath(circle(0, 0, 7), paint2d.Fill(paint2d.RGBA(1, 1, 1, .5)))
		lined(c, 1.6, circle(0, 0, 7))
		sign := lines([4]float32{-3, 0, 3, 0})
		if name == wayland.WpCursorShapeDeviceV1ShapeZoomIn {
			sign = lines([4]float32{-3, 0, 3, 0}, [4]float32{0, -3, 0, 3})
		}
		c.DrawPath(sign, paint2d.StrokePaint(paint2d.RGB(0, 0, 0), 1.6))
	default:
		edged(c, arrow())
		const x, y = 13, 20 // a small sign beside the arrow
		dark := func(p *paint2d.Path) { c.DrawPath(p, paint2d.StrokePaint(paint2d.RGB(0, 0, 0), 1.4)) }
		sign := func() { edged(c, circle(x, y, 4.6)) }
		switch name {
		case wayland.WpCursorShapeDeviceV1ShapeCopy:
			sign()
			dark(lines([4]float32{x - 2.6, y, x + 2.6, y}, [4]float32{x, y - 2.6, x, y + 2.6}))
		case wayland.WpCursorShapeDeviceV1ShapeAlias:
			sign()
			dark(lines([4]float32{x - 2.2, y + 2.2, x + 1.8, y - 1.8}, [4]float32{x - 1, y - 2, x + 2, y - 2}, [4]float32{x + 2, y - 2, x + 2, y + 1}))
		case wayland.WpCursorShapeDeviceV1ShapeContextMenu:
			p := paint2d.NewPath()
			p.AddRect(paint2d.XYWH(lookMiddle+x-4, lookMiddle+y-5, 8, 10))
			edged(c, p)
			dark(lines([4]float32{x - 2.4, y - 2.4, x + 2.4, y - 2.4}, [4]float32{x - 2.4, y, x + 2.4, y}, [4]float32{x - 2.4, y + 2.4, x + 2.4, y + 2.4}))
		case wayland.WpCursorShapeDeviceV1ShapeHelp, wayland.WpCursorShapeDeviceV1ShapeDndAsk:
			sign()
			p := paint2d.NewPath()
			p.AddArc(paint2d.Pt(lookMiddle+x, lookMiddle+y-1.2), 1.6, 1.6, -math.Pi, math.Pi*1.4)
			p.LineTo(lookMiddle+x, lookMiddle+y+1.2)
			p.MoveTo(lookMiddle+x, lookMiddle+y+2.2)
			p.LineTo(lookMiddle+x, lookMiddle+y+3.2)
			dark(p)
		case wayland.WpCursorShapeDeviceV1ShapeProgress:
			sign()
			dark(lines([4]float32{x, y - 2.8, x, y}, [4]float32{x, y, x + 2, y + 1.2}))
		}
	}
}

// hand is an open hand, with its fingers bent by some pixels.
func hand(bent float32) *paint2d.Path {
	top := -8 + bent
	return shape([][2]float32{{-5, top + 2}, {-3.4, top + .6}, {-2, top + 1.6}, {-1.4, top}, {.4, top - .4}, {1.6, top + .6}, {3.2, top + .2}, {4.6, top + 1.8}, {6.2, top + 2.2}, {7.4, top + 4},
		{7.4, 4}, {5, 9}, {-3.6, 9}, {-8.4, 2}, {-7, .4}, {-5, 1.6}}...)
}

// big is how much larger than usual the pointer is.
func (d *Desk) big() float32 { return max(d.PointerSize, 1) }

// pointerStamp is a picture of the pointer at its size.
func (d *Desk) pointerStamp(sign any, draw func(*paint2d.Context)) *paint2d.Image {
	k := d.big()
	side := int(math.Ceil(float64(lookSide * k)))
	return d.stamp([2]any{sign, k}, side, side, func(c *paint2d.Context) { c.Scale(k, k); draw(c) })
}

// own is the picture of our pointer as it is now.
func (d *Desk) own() *paint2d.Image {
	if turn, turned := d.turned(); turned {
		return d.pointerStamp([2]any{"turned", turn}, func(c *paint2d.Context) { edged(c, arrows(lookMiddle, lookMiddle, turn)) })
	}
	name := d.point.shape
	if d.carry != nil || name == 0 || d.hover != (spot{}) {
		name = wayland.WpCursorShapeDeviceV1ShapeDefault
	}
	if k := d.carry; k != nil && k.over != nil && k.clip != nil {
		switch {
		case !k.accepts || k.action == 0:
		case k.action == doCopy:
			name = wayland.WpCursorShapeDeviceV1ShapeCopy
		case k.action == doAsk:
			name = wayland.WpCursorShapeDeviceV1ShapeDndAsk
		}
	}
	return d.pointerStamp(name, func(c *paint2d.Context) { drawShape(c, name) })
}

// ownArea is where it is, for any shape.
func (d *Desk) ownArea() image.Rectangle {
	at, k := round(d.point.x, d.point.y), d.big()
	grow := func(n float32) int { return int(math.Ceil(float64(n * k))) }
	return image.Rectangle{Min: at.Sub(image.Pt(grow(lookMiddle), grow(lookMiddle))), Max: at.Add(image.Pt(grow(22), grow(29)))}
}
