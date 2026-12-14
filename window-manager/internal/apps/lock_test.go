package apps

import (
	"image"
	"strings"
	"testing"

	paint2d "goframework.io/graphics-paint2d"
)

// picture is the screen's middle pixel, as it would be painted now.
func (r *running) middle() (out [4]byte) {
	r.do(func() {
		img := paint2d.NewImage(1000, 800)
		c := paint2d.NewContext(img)
		r.Draw(c, r.screens[0], image.Rect(0, 0, 1000, 800), func(c *paint2d.Context) {
			c.DrawRect(paint2d.XYWH(0, 0, 1000, 800), paint2d.Fill(paint2d.RGB(1, 0, 0)))
		})
		copy(out[:], img.Pix[400*img.RowStride()+510*4:])
	})
	return out
}

// locker is a lock program up to the point where its surface is shown.
func locker(r *running, a *rawApp, green uint32) (lock uint32, said []string) {
	compositor, pixels, viewer := a.bind("wl_compositor"), a.bind("wp_single_pixel_buffer_manager_v1"), a.bind("wp_viewporter")
	output := a.bind("wl_output")
	a.ask(a.bind("wl_seat"), "get_keyboard", nil)
	lock = a.ask(a.bind("ext_session_lock_manager_v1"), "lock", nil)
	s := a.ask(compositor, "create_surface", nil)
	x := a.ask(lock, "get_lock_surface", nil, s, output)
	said = a.trip()
	for _, line := range said {
		if strings.HasPrefix(line, "ext_session_lock_surface_v1.configure") {
			serial := uint32(0)
			for _, c := range strings.Fields(line)[1] {
				serial = serial*10 + uint32(c-'0')
			}
			a.ask(x, "ack_configure", serial)
		}
	}
	b := a.ask(pixels, "create_u32_rgba_buffer", nil, uint32(0), green, uint32(0), uint32(1<<32-1))
	a.ask(a.ask(viewer, "get_viewport", nil, s), "set_destination", 1000, 800)
	a.ask(s, "attach", b, 0, 0)
	a.ask(s, "commit")
	return lock, append(said, append(a.trip(), a.trip()...)...)
}

func TestLock(t *testing.T) {
	r := start(t)
	a := r.raw(t)
	a.window()
	a.ask(a.bind("wl_seat"), "get_keyboard", nil)
	a.trip()
	if _, there := a.at["ext_session_lock_manager_v1"]; there {
		t.Error("any app could lock the screen")
	}
	if p := r.middle(); p != [4]byte{128, 64, 255, 255} {
		t.Fatalf("the window is not there: %v", p)
	}
	typed := func() bool {
		r.do(func() { r.Key(1, 30, true); r.Key(2, 30, false) })
		return has(a.trip(), "wl_keyboard.key")
	}
	if !typed() {
		t.Fatal("no key")
	}
	unlocked := 0
	r.do(func() { r.Unlocked = func() { unlocked++ }; r.Lock() })
	if p := r.middle(); p[0] < 100 || p[1] > 30 || p[2] > 30 { // the background, darker
		t.Errorf("locked, and the screen shows %v", p)
	}
	if typed() {
		t.Error("an app gets the keys of a locked screen")
	}
	b := r.trusted(t)
	_, said := locker(r, b, 1<<32-1)
	if !has(said, "ext_session_lock_v1.locked") || !has(said, "ext_session_lock_surface_v1.configure") {
		t.Fatal(said)
	}
	if p := r.middle(); p != [4]byte{0, 255, 0, 255} {
		t.Errorf("the lock program's picture is not there: %v", p)
	}
	if typed() || !has(b.trip(), "wl_keyboard.key") {
		t.Error("the keys do not go to the lock program")
	}
	// A second one has nothing to do.
	c := r.trusted(t)
	if _, said := locker(r, c, 0); !has(said, "ext_session_lock_v1.finished") {
		t.Error(said)
	}
	// The first crashes. All stays locked.
	b.conn.Close()
	for range 100 {
		gone := false
		r.do(func() { gone = r.lock != nil && r.lock.object == nil })
		if gone {
			break
		}
		a.trip()
	}
	if p := r.middle(); p[0] < 100 || p[1] > 30 || p[2] > 30 || typed() {
		t.Errorf("the lock program crashed, and the screen shows %v", p)
	}
	// The next takes over, and unlocks.
	d := r.trusted(t)
	lock, said := locker(r, d, 1<<31)
	if !has(said, "ext_session_lock_v1.locked") {
		t.Fatal(said)
	}
	d.ask(lock, "unlock_and_destroy")
	d.trip()
	if p := r.middle(); p != [4]byte{128, 64, 255, 255} || unlocked != 1 {
		t.Errorf("unlocked %d times: %v", unlocked, p)
	}
	if !typed() {
		t.Error("the window has not got the keyboard back")
	}
}

// One that says the password was right before anything was locked is not believed.
func TestUnlockEarly(t *testing.T) {
	r := start(t)
	a := r.trusted(t)
	r.do(func() {
		r.still = true
		r.Lock()
	})
	lock := a.ask(a.bind("ext_session_lock_manager_v1"), "lock", nil)
	a.ask(lock, "unlock_and_destroy")
	if said := a.trip(); !has(said, "wl_display.error") {
		t.Error(said)
	}
	r.do(func() {
		if !r.Locked() {
			t.Error("unlocked")
		}
	})
}
