package apps

import (
	"image"
	"testing"

	paint2d "goframework.io/graphics-paint2d"
)

// filled is a picture of one colour.
func filled(w, h int, col paint2d.Color) *paint2d.Image {
	img := paint2d.NewImage(w, h)
	c := paint2d.NewContext(img)
	c.DrawRect(paint2d.XYWH(0, 0, float32(w), float32(h)), paint2d.Fill(col))
	img.Touch()
	return img
}

// TestCube: halfway through a turn the workspace before and the next one share the
// screen, side by side, or one above the other where the cube turns up and down.
func TestCube(t *testing.T) {
	const w, h = 320, 200
	red, blue := paint2d.RGB(1, 0, 0), paint2d.RGB(0, 0, 1)
	for _, vertical := range []bool{false, true} {
		s := &Screen{Pixels: image.Pt(w, h), area: image.Rect(0, 0, w, h)}
		d := &Desk{Effects: Effects{Cube: true, Vertical: vertical}}
		tr := &turn{way: 1, cube: true, old: map[*Screen]*paint2d.Image{s: filled(w, h, red)}, now: map[*Screen]*paint2d.Image{s: filled(w, h, blue)}}
		out := paint2d.NewImage(w, h)
		c := paint2d.NewContext(out)
		d.drawCube(c, s, tr, .5)
		c.EndFrame()
		// The workspace before goes away first: to the left, or up.
		first, second := image.Pt(w/4, h/2), image.Pt(3*w/4, h/2)
		if vertical {
			first, second = image.Pt(w/2, h/4), image.Pt(w/2, 3*h/4)
		}
		if r, _, b, _ := out.At(first.X, first.Y).RGBA(); r < b || r == 0 {
			t.Errorf("vertical %v: not the workspace before at %v", vertical, first)
		}
		if r, _, b, _ := out.At(second.X, second.Y).RGBA(); b < r || b == 0 {
			t.Errorf("vertical %v: not the next workspace at %v", vertical, second)
		}
	}
}
