package apps

import (
	"image"
	"testing"

	"github.com/codemodify/clinux/window-manager/internal/layout"
)

// A press of the right button where nothing is asks for the desktop's menu; one on a
// window or with the left button does not.
func TestDesktopMenu(t *testing.T) {
	r := startWith(t, layout.New())
	var asked []image.Point
	r.do(func() { r.Desktop = func(at image.Point) { asked = append(asked, at) } })
	click := func(x, y float64, code uint32) {
		r.do(func() { r.Point(1, x, y); r.Button(1, code, true); r.Button(2, code, false) })
	}
	click(20, 30, 273)
	click(20, 30, 272)
	a := r.raw(t)
	a.window()
	a.trip()
	click(510, 400, 273)
	if len(asked) != 1 || asked[0] != image.Pt(20, 30) {
		t.Fatalf("asked for the menu at %v, want once at (20,30)", asked)
	}
}
