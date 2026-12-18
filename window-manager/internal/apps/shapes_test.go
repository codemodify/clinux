package apps

import (
	"image"
	"image/png"
	"os"
	"testing"

	paint2d "goframework.io/graphics-paint2d"
	wayland "goframework.io/system-wayland"
)

// Every shape must fit the area that is painted again when the pointer moves. With
// CLINUX_SHAPES=file all are drawn there, to look at.
func TestShapes(t *testing.T) {
	const across, k = 9, 3
	sheet := paint2d.NewImage(across*lookSide*k, 4*lookSide*k)
	c := paint2d.NewContext(sheet)
	c.DrawRect(paint2d.XYWH(0, 0, float32(sheet.Width), float32(sheet.Height)), paint2d.Fill(paint2d.RGB(.3, .5, .5)))
	fits := (&Desk{}).ownArea().Add(image.Pt(lookMiddle, lookMiddle))
	for n := uint32(wayland.WpCursorShapeDeviceV1ShapeDefault); n <= wayland.WpCursorShapeDeviceV1ShapeAllResize; n++ {
		img := paint2d.NewImage(lookSide, lookSide)
		drawShape(paint2d.NewContext(img), n)
		drawn := 0
		for y := range lookSide {
			for x := range lookSide {
				if img.Pix[y*img.RowStride()+4*x+3] == 0 {
					continue
				}
				if drawn++; !image.Pt(x, y).In(fits) {
					t.Fatalf("shape %d reaches %d,%d, outside %v", n, x, y, fits)
				}
			}
		}
		if drawn < 40 {
			t.Errorf("shape %d has %d pixels", n, drawn)
		}
		i := int(n - 1)
		c.Save()
		c.Translate(float32(i%across*lookSide*k), float32(i/across*lookSide*k))
		c.Scale(k, k)
		drawShape(c, n)
		c.Restore()
	}
	if name := os.Getenv("CLINUX_SHAPES"); name != "" {
		f := must(os.Create(name))
		defer f.Close()
		out := image.NewRGBA(image.Rect(0, 0, sheet.Width, sheet.Height))
		for y := range sheet.Height {
			copy(out.Pix[y*out.Stride:], sheet.Pix[y*sheet.RowStride():][:4*sheet.Width])
		}
		png.Encode(f, out)
	}
}
