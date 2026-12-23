package apps

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	_ "goframework.io/desktop-ui-themes-win95"
	"goframework.io/desktop-ui/style"
	paint2d "goframework.io/graphics-paint2d"
)

// A window framed in a look has the look's border and caption round it, its buttons where
// the look puts them, and its frame painted; our own bar comes back without the look.
func TestLookFrames(t *testing.T) {
	r := start(t)
	a := r.app(t)
	a.show([4]byte{1, 2, 3, 255})
	p, ok := style.LoadTheme("win95")
	if !ok {
		t.Fatal("no win95 look")
	}
	r.do(func() {
		w := r.windows[0]
		w.ours = true
		if e := w.edges(); e != (insets{top: barHeight}) {
			t.Fatalf("our own bar's edges are %+v", e)
		}
		r.SetLook(p.Look())
		e := w.edges()
		if e.left == 0 || e.right == 0 || e.bottom == 0 || e.top <= e.left {
			t.Fatalf("Windows 95's frame has the edges %+v", e)
		}
		content, f := w.content(), w.frame()
		if f.Min != content.Min.Sub(image.Pt(e.left, e.top)) || f.Max != content.Max.Add(image.Pt(e.right, e.bottom)) {
			t.Errorf("the frame %v is not round the content %v", f, content)
		}

		// The caption moves the window, the close button closes it, the border resizes it.
		g := r.lookFrame(w, 1).Geometry()
		toScreen := func(x, y float32) image.Point {
			return image.Pt(content.Min.X+int(x-g.Content.Min.X), content.Min.Y+int(y-g.Content.Min.Y))
		}
		if at := r.find(toScreen(g.Caption.Min.X+20, g.Caption.Min.Y+g.Caption.Dy()/2)); !at.bar || at.button != 0 || at.window != w {
			t.Errorf("the caption is %+v", at)
		}
		closing := false
		for _, b := range g.Buttons {
			if b.Button != style.CaptionClose {
				continue
			}
			closing = true
			if at := r.find(toScreen(b.Hit.Min.X+b.Hit.Dx()/2, b.Hit.Min.Y+b.Hit.Dy()/2)); at.button != buttonClose {
				t.Errorf("the close button is %+v", at)
			}
		}
		if !closing {
			t.Error("no close button")
		}
		if at := r.find(image.Pt(f.Max.X-1, f.Min.Y+f.Dy()/2)); at.edge == 0 || at.window != w {
			t.Errorf("the right border is %+v", at)
		}
		if at := r.find(image.Pt(content.Min.X+10, content.Min.Y+10)); at.surface == nil {
			t.Errorf("the content is %+v", at)
		}
	})

	// It is painted: the caption is not what is behind it.
	red := [4]byte{255, 0, 0, 255}
	caption := func() (out [4]byte) {
		r.do(func() {
			w := r.windows[0]
			f := w.frame()
			img := paint2d.NewImage(1000, 800)
			c := paint2d.NewContext(img)
			r.Draw(c, r.screens[0], image.Rect(0, 0, 1000, 800), func(c *paint2d.Context) {
				c.DrawRect(paint2d.XYWH(0, 0, 1000, 800), paint2d.Fill(paint2d.RGB(1, 0, 0)))
			})
			if dir := os.Getenv("SHOTS"); dir != "" {
				file, _ := os.Create(filepath.Join(dir, "frame-win95.png"))
				png.Encode(file, &image.RGBA{Pix: img.Pix, Stride: img.RowStride(), Rect: image.Rect(0, 0, img.Width, img.Height)})
				file.Close()
			}
			x, y := f.Min.X+f.Dx()/2, f.Min.Y+w.edges().top/2
			copy(out[:], img.Pix[y*img.RowStride()+x*4:])
		})
		return out
	}
	if got := caption(); got == red {
		t.Error("the caption is not painted")
	}

	r.do(func() {
		r.SetLook(nil)
		if e := r.windows[0].edges(); e != (insets{top: barHeight}) {
			t.Errorf("back to our own bar, the edges are %+v", e)
		}
	})
}
