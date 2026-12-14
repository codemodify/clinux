package apps

import (
	"image"
	"slices"
	"testing"

	paint2d "goframework.io/graphics-paint2d"
	wayland "goframework.io/system-wayland"
)

func TestScreenMeasures(t *testing.T) {
	for turn := range 4 {
		for _, scale := range []float64{1, 1.25, 1.5, 2} {
			s := &Screen{Place: image.Pt(300, -200), Pixels: image.Pt(1800, 1200), Scale: scale, Turn: turn}
			s.area = image.Rectangle{Min: s.Place, Max: s.Place.Add(s.measure())}
			if got := s.ToPixels(s.area); got != (image.Rectangle{Max: s.Pixels}) {
				t.Errorf("turn %d, scale %v: the whole screen is %v", turn, scale, got)
			}
			if got := s.fromPixels(image.Rectangle{Max: s.Pixels}); got != s.area {
				t.Errorf("turn %d, scale %v: all pixels are %v, not %v", turn, scale, got, s.area)
			}
			part := image.Rect(340, -150, 401, -33)
			if back := s.fromPixels(s.ToPixels(part)); !part.In(back) || !back.In(part.Inset(-2)) {
				t.Errorf("turn %d, scale %v: %v became %v", turn, scale, part, back)
			}
			// The same corner, as a pixel and as a share of the monitor.
			corner := s.fromPixels(image.Rect(0, 0, 1, 1))
			x, y := s.Onto(0, 0)
			if !image.Pt(int(x), int(y)).In(corner.Inset(-1)) {
				t.Errorf("turn %d, scale %v: the first pixel is at %v, the touch at %v,%v", turn, scale, corner, x, y)
			}
		}
	}
	s := &Screen{Pixels: image.Pt(100, 60), Scale: 1, Turn: 1}
	s.area = image.Rectangle{Max: s.measure()}
	if got := s.ToPixels(image.Rect(0, 0, 10, 5)); got != image.Rect(0, 50, 5, 60) {
		t.Errorf("turned once, the first corner is at %v", got)
	}
}

// What an app draws for a scale is on the screen pixel by pixel.
func TestSharp(t *testing.T) {
	s := &Screen{Pixels: image.Pt(300, 150), Scale: 1.5}
	s.area = image.Rectangle{Max: s.measure()}
	d := &Desk{screens: []*Screen{s}, painting: s}
	picture := paint2d.NewImage(75, 45) // 50 by 30
	for i := range 75 * 45 {
		v := byte(i%2) * 255 // thin lines, which any blur would turn grey
		copy(picture.Pix[4*i:], []byte{v, v, v, 255})
	}
	x := &Surface{desk: d, image: picture, scale: 1, size: image.Pt(50, 30)}
	for _, at := range []image.Point{{}, {7, 3}, {20, 11}, {33, 8}} {
		canvas := paint2d.NewImage(300, 150)
		c := paint2d.NewContext(canvas)
		c.Transform(s.matrix())
		d.drawSurface(c, x, at, s.area)
		drawn := 0
		for i := 0; i < len(canvas.Pix); i += 4 {
			if canvas.Pix[i+3] == 0 {
				continue
			}
			if drawn++; canvas.Pix[i] != 0 && canvas.Pix[i] != 255 || canvas.Pix[i+3] != 255 {
				t.Fatalf("at %v a pixel is %v", at, canvas.Pix[i:i+4])
			}
		}
		if drawn != 75*45 {
			t.Errorf("at %v there are %d pixels", at, drawn)
		}
	}
}

func TestTwoScreens(t *testing.T) {
	r := start(t)
	a := r.app(t)
	outputs, names := map[uint32]*wayland.WlOutput{}, map[*wayland.WlOutput]string{}
	var scales wayland.WpFractionalScaleManagerV1
	registry := must(a.conn.Display().GetRegistry())
	registry.OnGlobal = func(name uint32, face string, version uint32) {
		switch face {
		case "wl_output":
			o := &wayland.WlOutput{}
			registry.Bind(name, o, version)
			o.OnName = func(s string) { names[o] = s }
			outputs[name] = o
		case "wp_fractional_scale_manager_v1":
			registry.Bind(name, &scales, version)
		}
	}
	registry.OnGlobalRemove = func(name uint32) { delete(outputs, name) }
	a.trip()
	a.trip()
	if len(outputs) != 1 {
		t.Fatalf("%d screens", len(outputs))
	}
	first := func() *Screen {
		return &Screen{Name: "test", Pixels: image.Pt(1000, 800), Scale: 1}
	}
	second := func(scale float64) *Screen {
		return &Screen{Name: "large", Place: image.Pt(1000, 0), Pixels: image.Pt(1500, 1200), Scale: scale}
	}
	r.do(func() { r.SetScreens([]*Screen{first(), second(1.5)}) })
	a.trip()
	a.trip()
	if len(outputs) != 2 {
		t.Fatalf("%d screens after plugging one in", len(outputs))
	}
	r.do(func() { r.Point(1, 1500, 300) }) // new windows open here
	a.show([4]byte{0, 0, 0, 255})
	var on []string
	a.surface.OnEnter = func(o *wayland.WlOutput) { on = append(on, names[o]) }
	a.surface.OnLeave = func(o *wayland.WlOutput) {
		on = slices.DeleteFunc(on, func(s string) bool { return s == names[o] })
	}
	var scale uint32
	must(scales.GetFractionalScale(a.surface)).OnPreferredScale = func(n uint32) { scale = n }
	a.trip()
	if scale != 180 {
		t.Errorf("the app is to draw at %d/120, not 180", scale)
	}
	move := func(x int) {
		r.do(func() { r.windows[0].place = image.Pt(x, 300); r.rescreen() })
		a.trip()
	}
	move(100)
	if scale != 120 || !slices.Equal(on, []string{"test"}) {
		t.Errorf("on the first screen: scale %d, on %v", scale, on)
	}
	move(970) // 30 of its 100 on the first
	slices.Sort(on)
	if scale != 180 || !slices.Equal(on, []string{"large", "test"}) {
		t.Errorf("between both: scale %d, on %v", scale, on)
	}
	r.do(func() { r.SetScreens([]*Screen{first(), second(2)}) })
	a.trip()
	if scale != 240 || len(outputs) != 2 {
		t.Errorf("after a new scale: %d, %d screens", scale, len(outputs))
	}
	move(1300)
	r.do(func() { r.SetScreens([]*Screen{first()}) })
	a.trip()
	a.trip()
	r.do(func() {
		if w := r.windows[0]; !w.frame().In(image.Rect(0, 0, 1000, 800)) {
			t.Errorf("its screen is gone, and it is at %v", w.frame())
		}
	})
	if scale != 120 || !slices.Equal(on, []string{"test"}) || len(outputs) != 1 {
		t.Errorf("after unplugging: scale %d, on %v, %d screens", scale, on, len(outputs))
	}
}
