package apps

import (
	"image"
	"testing"

	"github.com/codemodify/clinux/window-manager/internal/layout"
	paint2d "goframework.io/graphics-paint2d"
)

// The screen is set up anew in another mode (the display refused the one it had, or
// the monitor changed), and the maximized window is still drawn on it: as the
// installer's is, alone on its screen.
func TestMaximizedWindowAfterNewMode(t *testing.T) {
	for _, logic := range []*layout.Layout{nil, layout.New()} {
		r := startWith(t, logic)
		a := r.app(t)
		a.show([4]byte{10, 20, 30, 255})
		a.window.SetMaximized()
		a.trip()
		a.paint()
		a.trip()
		for _, size := range []image.Point{{800, 600}, {1000, 800}, {640, 480}} {
			s := &Screen{Name: "test", Pixels: size, Scale: 1, Refresh: 60000}
			r.do(func() { r.SetScreens([]*Screen{s}) })
			a.trip()
			a.paint()
			a.trip()
			a.trip()
			r.do(func() {
				if len(r.windows) != 1 {
					t.Fatalf("%d windows", len(r.windows))
				}
				w := r.windows[0]
				img := paint2d.NewImage(size.X, size.Y)
				r.Draw(paint2d.NewContext(img), s, image.Rect(0, 0, size.X, size.Y), func(c *paint2d.Context) {})
				found := false
				for i := 0; i+3 < len(img.Pix); i += 4 {
					if img.Pix[i] == 30 && img.Pix[i+1] == 20 && img.Pix[i+2] == 10 {
						found = true
						break
					}
				}
				if !found || !w.visible {
					t.Errorf("logic %v, screen %v: the window is not drawn (visible %v): %s", logic != nil, size, w.visible, r.Overview())
				}
			})
		}
	}
}
