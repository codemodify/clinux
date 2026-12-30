package apps

import (
	"fmt"
	"image"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/layout"
	"github.com/codemodify/clinux/window-manager/internal/link"
	paint2d "goframework.io/graphics-paint2d"
)

// panelled puts up a surface of the shell, in green. It gives the surface and its role.
func (a *rawApp) panelled(x, y, w, h int, keys int) (s, l uint32, said []string) {
	return a.layered(3, x, y, w, h, keys)
}

// layered is panelled on a layer of its choice: 0 and 1 are under the windows.
func (a *rawApp) layered(level uint32, x, y, w, h int, keys int) (s, l uint32, said []string) {
	compositor, pixels, viewer := a.bind("wl_compositor"), a.bind("wp_single_pixel_buffer_manager_v1"), a.bind("wp_viewporter")
	s = a.ask(compositor, "create_surface", nil)
	l = a.ask(a.bind("zwlr_layer_shell_v1"), "get_layer_surface", nil, s, uint32(0), level, "test")
	a.ask(l, "set_anchor", uint32(1|4))
	a.ask(l, "set_size", uint32(w), uint32(h))
	a.ask(l, "set_margin", y, 0, 0, x)
	a.ask(l, "set_exclusive_zone", -1)
	a.ask(l, "set_keyboard_interactivity", uint32(keys))
	a.ask(s, "commit")
	said = a.trip()
	a.agree(l, said)
	b := a.ask(pixels, "create_u32_rgba_buffer", nil, uint32(0), uint32(1<<32-1), uint32(0), uint32(1<<32-1))
	a.ask(a.ask(viewer, "get_viewport", nil, s), "set_destination", w, h)
	a.ask(s, "attach", b, 0, 0)
	a.ask(s, "commit")
	return s, l, append(said, a.trip()...)
}

func (a *rawApp) agree(l uint32, said []string) {
	for _, line := range only(said, "zwlr_layer_surface_v1.configure") {
		var n uint32
		fmt.Sscanf(strings.Fields(line)[1], "%d", &n)
		a.ask(l, "ack_configure", n)
	}
}

func TestLayer(t *testing.T) {
	r := startWith(t, layout.New())
	a := r.raw(t)
	a.window()
	a.ask(a.bind("wl_seat"), "get_keyboard", nil)
	a.trip()
	if _, there := a.at["zwlr_layer_shell_v1"]; there {
		t.Fatal("any app could pass for the system")
	}
	b := r.trusted(t)
	b.ask(b.bind("wl_seat"), "get_keyboard", nil)
	_, _, said := b.panelled(400, 300, 200, 200, 2)
	if !has(said, "zwlr_layer_surface_v1.configure") {
		t.Fatal(said)
	}
	if p := r.middle(); p != [4]byte{0, 255, 0, 255} {
		t.Error("it is not above the window", p)
	}
	typed := func(a *rawApp) bool {
		r.do(func() { r.Key(1, 30, true); r.Key(2, 30, false) })
		return has(a.trip(), "wl_keyboard.key")
	}
	if typed(b) || !typed(a) {
		t.Error("it took the keyboard without being told to")
	}
	a.trip()
	r.do(func() { r.KeysAt(&image.Point{X: 410, Y: 310}) })
	if !typed(b) || typed(a) {
		t.Error("it did not get the keyboard")
	}
	// A press elsewhere gives it back, one on it does not.
	r.do(func() { r.Point(1, 450, 350); r.Button(1, 272, true); r.Button(2, 272, false) })
	if !typed(b) {
		t.Error("a press on it took the keyboard away")
	}
	r.do(func() { r.Point(1, 5, 5); r.Button(1, 272, true); r.Button(2, 272, false) })
	if typed(b) || !typed(a) {
		t.Error("a press beside it did not give the keyboard back")
	}
	// Nothing of it is there while the screens are locked.
	r.do(func() { r.Lock() })
	if p := r.middle(); p[1] > 30 {
		t.Error("it is on the locked screen", p)
	}
}

func TestStrip(t *testing.T) {
	r := startWith(t, layout.New())
	r.do(func() { r.SetStrips(map[string]link.Edges{"test": {Top: 36}}) })
	b := r.trusted(t)
	b.panelled(0, 0, 1000, 36, 2)
	a := r.raw(t)
	a.window()
	settled := func() { a.trip(); a.trip(); a.trip() }
	settled()
	r.do(func() { r.Report(link.Report{Key: "Super+Up"}) })
	settled()
	r.do(func() {
		w := r.windows[0]
		if want := image.Rect(0, 36, 1000, 800); !w.maximized || w.sent != want.Size() {
			t.Errorf("as large as it can be it is %v", w.sent)
		}
		if at := r.find(image.Pt(500, 10)); at.surface == nil || at.window != nil {
			t.Error("the panel is not there", at)
		}
		r.Report(link.Report{Key: "Super+F11"})
	})
	settled()
	r.do(func() {
		w := r.windows[0]
		if w.sent != image.Pt(1000, 800) || !r.filled(r.screens[0]) {
			t.Errorf("a window that fills the screen has %v", w.sent)
		}
		if at := r.find(image.Pt(500, 10)); at.window == nil && at.surface != nil {
			t.Error("the panel is over a window that fills the screen")
		}
		s := r.State()
		if len(s.Windows) != 1 || s.Space != 1 || !s.Windows[0].Active || s.Windows[0].Screen != "test" {
			t.Errorf("%+v", s)
		}
	})
}

func TestLayerMenu(t *testing.T) {
	r := startWith(t, layout.New())
	b := r.trusted(t)
	_, l, _ := b.panelled(400, 300, 200, 30, 2)
	shell := b.bind("xdg_wm_base")
	p := b.ask(shell, "create_positioner", nil)
	b.ask(p, "set_size", 100, 200)
	b.ask(p, "set_anchor_rect", 50, 0, 100, 30)
	b.ask(p, "set_anchor", uint32(6))  // bottom left
	b.ask(p, "set_gravity", uint32(8)) // to the bottom right
	s := b.ask(b.bind("wl_compositor"), "create_surface", nil)
	x := b.ask(shell, "get_xdg_surface", nil, s)
	m := b.ask(x, "get_popup", nil, uint32(0), p)
	b.ask(m, "reposition", p, uint32(1)) // while it is on nothing
	b.ask(l, "get_popup", m)
	b.ask(s, "commit")
	if said := b.trip(); !has(said, "xdg_popup.configure 50 30 100 200") {
		t.Fatal(said)
	}
	px := b.ask(b.bind("wp_single_pixel_buffer_manager_v1"), "create_u32_rgba_buffer", nil, uint32(1<<32-1), uint32(1<<32-1), uint32(0), uint32(1<<32-1))
	b.ask(b.ask(b.bind("wp_viewporter"), "get_viewport", nil, s), "set_destination", 100, 200)
	b.ask(s, "attach", px, 0, 0)
	b.ask(s, "commit")
	b.trip()
	if p := r.middle(); p != [4]byte{255, 255, 0, 255} {
		t.Error("the menu is not there", p)
	}
	b.conn.Close()
	for range 100 {
		n := 0
		if r.do(func() { n = len(r.layers) }); n == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("it is still there")
}

// Our own lock screen is made of the same surfaces, and says itself when to unlock.
func TestLockLayer(t *testing.T) {
	r := startWith(t, layout.New())
	a := r.raw(t)
	a.window()
	r.do(func() { r.Lock() })
	var conn net.Conn
	r.do(func() {
		f := must(r.Trusted(true))
		defer f.Close()
		conn = must(net.FileConn(f))
	})
	b := r.rawOn(t, conn.(*net.UnixConn))
	b.ask(b.bind("wl_seat"), "get_keyboard", nil)
	b.panelled(0, 0, 1000, 800, 2)
	if p := r.middle(); p != [4]byte{0, 255, 0, 255} {
		t.Fatal("the lock screen is not there", p)
	}
	r.do(func() { r.Key(1, 30, true); r.Key(2, 30, false) })
	if !has(b.trip(), "wl_keyboard.key") {
		t.Error("the password cannot be typed")
	}
	other := r.trusted(t)
	other.panelled(0, 0, 1000, 800, 2)
	if p := r.middle(); p != [4]byte{0, 255, 0, 255} {
		t.Error(p)
	}
	b.conn.Close()
	b.conn = conn.(*net.UnixConn)
	for range 100 {
		n := 0
		if r.do(func() { n = len(r.layers) }); n == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if p := r.middle(); p[1] > 30 || p[2] > 30 {
		t.Error("the apps can be seen when the lock program has crashed", p)
	}
	r.do(func() { r.Unlock() })
	if p := r.middle(); p != [4]byte{0, 255, 0, 255} {
		t.Error("the shell is not back", p)
	}
}

func TestKept(t *testing.T) {
	r := start(t)
	r.do(func() { r.Copies = make(chan Kept, 4); r.Copy("from the shell") })
	a := r.raw(t)
	a.ask(a.bind("wl_seat"), "get_keyboard", nil)
	a.window()
	seat := a.bind("wl_seat")
	a.ask(a.bind("wl_data_device_manager"), "get_data_device", nil, seat)
	if said := a.trip(); !has(said, "wl_data_offer.offer text/plain") {
		t.Error("what the shell has copied cannot be pasted", said)
	}
}

func TestCopiedPicture(t *testing.T) {
	r := start(t)
	r.do(func() { r.CopyPicture([]byte("\x89PNG")) })
	a := r.raw(t)
	a.ask(a.bind("wl_seat"), "get_keyboard", nil)
	a.window()
	seat := a.bind("wl_seat")
	a.ask(a.bind("wl_data_device_manager"), "get_data_device", nil, seat)
	if said := a.trip(); !has(said, "wl_data_offer.offer image/png") || has(said, "wl_data_offer.offer text/plain") {
		t.Error("a picture of the screen cannot be pasted as one", said)
	}
}

// A surface on the bottom layer is on the wallpaper: under the windows, there where none is.
func TestLayerBelow(t *testing.T) {
	r := startWith(t, layout.New())
	b := r.trusted(t)
	b.layered(1, 400, 300, 200, 200, 0)
	if p := r.middle(); p != [4]byte{0, 255, 0, 255} {
		t.Fatal("it is not on the wallpaper", p)
	}
	a := r.raw(t)
	a.window()
	a.trip()
	if p := r.middle(); p == [4]byte{0, 255, 0, 255} {
		t.Error("it is above the window", p)
	}
	r.do(func() {
		if at := r.find(image.Pt(510, 400)); at.window == nil {
			t.Error("the window is not found over it", at)
		}
		if at := r.find(image.Pt(410, 310)); at.surface == nil || at.window != nil {
			t.Error("it is not found beside the window", at)
		}
	})
}

// A window put away goes into its app's picture on the dock: drawn on its way there, as
// it shrinks or as a genie, and then gone.
func TestGoingIntoDock(t *testing.T) {
	for _, genie := range []bool{false, true} {
		r := startWith(t, layout.New())
		Slow = 1
		r.do(func() { r.Effects = Effects{Fade: true, Genie: genie} })
		a := r.raw(t)
		a.window()
		settled := func() { a.trip(); a.trip(); a.trip() }
		settled()
		var id uint32
		r.do(func() {
			id = r.windows[0].id
			r.SetDocked(map[uint32]link.Rect{id: {X: 480, Y: 740, W: 48, H: 48}})
			r.Report(link.Report{Wish: &link.Wish{Window: id, What: "minimize", On: true}})
		})
		settled()
		var n int
		r.do(func() { n = len(r.goings) })
		if n != 1 {
			t.Fatalf("genie %v: nothing goes into the dock", genie)
		}
		r.middle()                                     // drawn on its way
		if to := os.Getenv("CLINUX_SHOTS"); to != "" { // half way, for the eye
			time.Sleep(goTime / 2)
			r.do(func() {
				img := paint2d.NewImage(1000, 800)
				c := paint2d.NewContext(img)
				r.Draw(c, r.screens[0], image.Rect(0, 0, 1000, 800), func(c *paint2d.Context) {
					c.DrawRect(paint2d.XYWH(0, 0, 1000, 800), paint2d.Fill(paint2d.RGB(.1, .1, .15)))
				})
				img.WritePNGFile(filepath.Join(to, fmt.Sprintf("going-genie-%v.png", genie)))
			})
		}
		time.Sleep(goTime + 50*time.Millisecond)
		r.middle()
		r.do(func() { n = len(r.goings) })
		if n != 0 {
			t.Errorf("genie %v: it never gets there", genie)
		}
	}
}

// Peeking from the dock's list shows a window alone, even one put away; others are faint.
func TestPeek(t *testing.T) {
	r := startWith(t, layout.New())
	a := r.raw(t)
	a.window()
	settled := func() { a.trip(); a.trip(); a.trip() }
	settled()
	red := [4]byte{255, 0, 0, 255}
	shown := r.middle()
	if shown == red {
		t.Fatal("the window is not drawn")
	}
	var id uint32
	r.do(func() {
		id = r.windows[0].id
		r.Report(link.Report{Wish: &link.Wish{Window: id, What: "minimize", On: true}})
	})
	settled()
	if got := r.middle(); got != red {
		t.Fatal("put away, it is still drawn", got)
	}
	r.do(func() { r.SetPeek(id) })
	if got := r.middle(); got != shown {
		t.Error("peeked at, it is not shown", got, shown)
	}
	r.do(func() { r.SetPeek(0) })
	if got := r.middle(); got != red {
		t.Error("the peek does not end", got)
	}
	r.do(func() { r.SetPeek(id + 100) })
	r.do(func() {
		if r.peek != 0 {
			t.Error("a peek at no window")
		}
	})
}
