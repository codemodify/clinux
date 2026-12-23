package main

import (
	"math"

	"goframework.io/desktop-ui/style"
	paint2d "goframework.io/graphics-paint2d"
)

// dockLooks are the dock's looks beyond its glass.
type dockLooks struct {
	// Reflect mirrors the pictures below them, fading, as on a shelf (a dock at the
	// bottom only).
	Reflect bool `json:"reflect,omitempty"`
	// Glow lights an open app in its picture's own colour, and its dots too.
	Glow bool `json:"glow,omitempty"`
	// Tint is "", the pictures as they are; "accent", all in the accent colour; or
	// "grey".
	Tint string `json:"tint,omitempty"`
}

func (l dockLooks) plain() bool { return !l.Reflect && !l.Glow && l.Tint == "" }

// lookPicture is a picture painted at one size and tint, kept.
type lookPicture struct {
	px   int
	tint string
	ink  paint2d.Color
	img  *paint2d.Image
	main paint2d.Color  // the picture's main colour
	flip *paint2d.Image // the reflection: upside down, fading
}

type lookKey struct {
	px   int
	tint string
	ink  paint2d.Color
}

// at is the picture painted at px pixels, tinted, with its main colour and reflection.
func (p *picture) at(px int, tint string, ink, accent paint2d.Color) *lookPicture {
	if px <= 0 || px > 512 {
		return nil
	}
	key := lookKey{px, tint, ink}
	if k := p.kept[key]; k != nil {
		return k
	}
	if p.kept == nil || len(p.kept) >= 8 { // a few sizes: magnified, it is drawn at many
		p.kept = map[lookKey]*lookPicture{}
	}
	img := paint2d.NewImage(px, px)
	p.draw(paint2d.NewContext(img), paint2d.XYWH(0, 0, float32(px), float32(px)), ink)
	k := &lookPicture{px: px, tint: tint, ink: ink, img: img}
	k.main = mainColour(img)
	switch tint {
	case "accent":
		tintImage(img, accent)
	case "grey":
		tintImage(img, paint2d.Color{R: 1, G: 1, B: 1, A: 1})
	}
	img.Touch()
	k.flip = reflection(img)
	p.kept[key] = k
	p.main = k.main
	return k
}

// mainColour is the average of a picture's coloured pixels, the greys weighed less.
func mainColour(img *paint2d.Image) paint2d.Color {
	var r, g, b, all float64
	stride := img.RowStride()
	for y := range img.Height {
		for x := range img.Width {
			i := y*stride + x*4
			a := float64(img.Pix[i+3])
			if a < 128 {
				continue
			}
			pr, pg, pb := float64(img.Pix[i])/a, float64(img.Pix[i+1])/a, float64(img.Pix[i+2])/a
			w := 0.1 + max(pr, pg, pb) - min(pr, pg, pb) // colourful counts more
			r, g, b, all = r+pr*w, g+pg*w, b+pb*w, all+w
		}
	}
	if all == 0 {
		return paint2d.Color{R: .6, G: .6, B: .6, A: 1}
	}
	return paint2d.Color{R: float32(r / all), G: float32(g / all), B: float32(b / all), A: 1}
}

// tintImage makes a picture one colour, keeping its light and dark.
func tintImage(img *paint2d.Image, to paint2d.Color) {
	stride := img.RowStride()
	for y := range img.Height {
		for x := range img.Width {
			i := y*stride + x*4
			a := float32(img.Pix[i+3])
			if a == 0 {
				continue
			}
			lum := (0.3*float32(img.Pix[i]) + 0.59*float32(img.Pix[i+1]) + 0.11*float32(img.Pix[i+2])) / a
			lum = 0.35 + 0.65*lum
			img.Pix[i] = byte(min(to.R*lum, 1) * a)
			img.Pix[i+1] = byte(min(to.G*lum, 1) * a)
			img.Pix[i+2] = byte(min(to.B*lum, 1) * a)
		}
	}
}

// reflection is a picture upside down, fading to nothing a third of the way down.
func reflection(img *paint2d.Image) *paint2d.Image {
	out := paint2d.NewImage(img.Width, img.Height)
	stride, to := img.RowStride(), out.RowStride()
	for y := range img.Height {
		fade := max(0, 0.35*(1-float32(y)/(float32(img.Height)/3)))
		if fade == 0 {
			break
		}
		from := (img.Height - 1 - y) * stride
		for x := range img.Width * 4 {
			out.Pix[y*to+x] = byte(float32(img.Pix[from+x]) * fade)
		}
	}
	out.Touch()
	return out
}

// pixels is how many device pixels a length in the context's units takes.
func pixels(ctx *paint2d.Context, v float32) int {
	m := ctx.Matrix()
	return int(math.Ceil(float64(v) * math.Hypot(float64(m.A), float64(m.B))))
}

// paintDocked draws an app's picture on the dock in the dock's looks: its glow under it,
// tinted, and its reflection below.
func (t *tile) paintDocked(ctx *paint2d.Context, box paint2d.Rect, ink paint2d.Color) bool {
	l := t.looks
	if l == nil || l.plain() || t.picture == nil {
		return false
	}
	lk := t.Look()
	k := t.picture.at(pixels(ctx, box.Dx()), l.Tint, ink, lk.Palette().Accent)
	if k == nil {
		return false
	}
	if l.Glow && t.dots > 0 {
		c := box.Center()
		for i, a := range []float32{.10, .14, .20} {
			r := box.Dx() * (0.62 - 0.08*float32(i))
			ctx.DrawCircle(c, r, paint2d.Fill(k.main.WithAlpha(a)))
		}
	}
	reflect := l.Reflect && t.dotsAt == "bottom"
	if reflect { // smaller and higher, the shelf under it
		s := box.Dx() * 0.8
		box = paint2d.XYWH(box.Min.X+(box.Dx()-s)/2, box.Min.Y-box.Dy()*0.08, s, s)
	}
	whole := paint2d.XYWH(0, 0, float32(k.px), float32(k.px))
	ctx.DrawImageRect(k.img, whole, box)
	if reflect {
		ctx.DrawImageRect(k.flip, whole, box.Translate(paint2d.Pt(0, box.Dy()+style.Dip(lk, 2))))
	}
	return true
}
