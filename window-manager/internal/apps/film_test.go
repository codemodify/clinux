package apps

import (
	"fmt"
	"image"
	"os"
	"strings"
	"testing"
	"time"

	wayland "goframework.io/system-wayland"
)

// camera is a program that films.
type camera struct {
	*rawApp
	session uint32
	memory  *os.File
	buffer  uint32
	w, h    int
	rgba    bool // its memory has red, green and blue in that order
}

// film begins one. manager makes the source of the screen or window named by of.
func (a *rawApp) film(t *testing.T, manager string, of uint32, options uint32) *camera {
	source := a.ask(a.bind(manager), "create_source", nil, of)
	c := &camera{rawApp: a}
	c.session = a.ask(a.bind("ext_image_copy_capture_manager_v1"), "create_session", nil, source, options)
	c.memory = must(os.CreateTemp(t.TempDir(), ""))
	t.Cleanup(func() { c.memory.Close() })
	c.fit(a.trip())
	return c
}

// fit makes memory of the size that is wanted.
func (c *camera) fit(said []string) {
	c.t.Helper()
	size := only(said, "ext_image_copy_capture_session_v1.buffer_size")
	if len(size) != 1 || !has(said, "ext_image_copy_capture_session_v1.shm_format 1") || !has(said, "ext_image_copy_capture_session_v1.done") {
		c.t.Fatal("no size", said)
	}
	fmt.Sscanf(strings.TrimPrefix(size[0], "ext_image_copy_capture_session_v1.buffer_size "), "%d %d", &c.w, &c.h)
	c.memory.Truncate(int64(c.w * c.h * 4))
	pool := c.ask(c.bind("wl_shm"), "create_pool", nil, wayland.FD(int(c.memory.Fd())), c.w*c.h*4)
	format := uint32(wayland.WlShmFormatXrgb8888)
	if c.rgba {
		format = wayland.WlShmFormatXbgr8888
	}
	c.buffer = c.ask(pool, "create_buffer", nil, 0, c.w, c.h, c.w*4, format)
}

// shoot asks for a picture and gives what was said until it was there.
func (c *camera) shoot(whole bool) (frame uint32, said []string) {
	frame = c.ask(c.session, "create_frame", nil)
	c.ask(frame, "attach_buffer", c.buffer)
	if whole {
		c.ask(frame, "damage_buffer", 0, 0, c.w, c.h)
	}
	c.ask(frame, "capture")
	said = append(c.trip(), c.trip()...)
	for i := 0; whole && i < 20 && !has(said, "ext_image_copy_capture_frame_v1"); i++ {
		said = append(said, c.trip()...) // the first one takes a moment
	}
	return frame, said
}

func (c *camera) at(x, y int) (rgb [3]byte) {
	b := make([]byte, 4)
	c.memory.ReadAt(b, int64((y*c.w+x)*4))
	if c.rgba {
		return [3]byte{b[0], b[1], b[2]}
	}
	return [3]byte{b[2], b[1], b[0]}
}

func TestFilmScreen(t *testing.T) {
	r := start(t)
	a := r.raw(t)
	a.window()
	// Any program films, as well as one that the display started.
	b := r.raw(t)
	c := b.film(t, "ext_output_image_capture_source_manager_v1", b.bind("wl_output"), 0)
	if c.w != 1000 || c.h != 800 {
		t.Fatal(c.w, c.h)
	}
	frame, said := c.shoot(true)
	if !has(said, "ext_image_copy_capture_frame_v1.ready") || !has(said, "ext_image_copy_capture_frame_v1.damage 0 0 1000 800") || !has(said, "ext_image_copy_capture_frame_v1.transform 0") {
		t.Fatal(said)
	}
	if p := c.at(510, 400); p != [3]byte{128, 64, 255} {
		t.Error("the window is not in the film", p)
	}
	c.ask(frame, "destroy")
	// Memory in the display's own order is filled as well.
	{
		b := r.raw(t)
		c := &camera{rawApp: b, rgba: true}
		source := b.ask(b.bind("ext_output_image_capture_source_manager_v1"), "create_source", nil, b.bind("wl_output"))
		c.session = b.ask(b.bind("ext_image_copy_capture_manager_v1"), "create_session", nil, source, uint32(0))
		c.memory = must(os.CreateTemp(t.TempDir(), ""))
		defer c.memory.Close()
		said := b.trip()
		if !has(said, "ext_image_copy_capture_session_v1.shm_format 875709016") {
			t.Error("the display's own order is not offered", said)
		}
		c.fit(said)
		if _, said := c.shoot(true); !has(said, "ext_image_copy_capture_frame_v1.ready") {
			t.Fatal(said)
		}
		if p := c.at(510, 400); p != [3]byte{128, 64, 255} {
			t.Error("the window is not in the film in red-green-blue order", p)
		}
	}
	// The next comes when something has changed, and tells what.
	frame, said = c.shoot(false)
	if has(said, "ext_image_copy_capture_frame_v1") {
		t.Error("nothing has changed", said)
	}
	r.do(func() { r.damage(image.Rect(20, 30, 40, 50)) })
	if said := c.trip(); !has(said, "ext_image_copy_capture_frame_v1.damage 20 30 20 20") || !has(said, "ext_image_copy_capture_frame_v1.ready") {
		t.Error(said)
	}
	c.ask(frame, "destroy")
	// A locked screen is filmed locked.
	r.do(func() { r.Lock() })
	if _, said := c.shoot(true); !has(said, "ext_image_copy_capture_frame_v1.ready") {
		t.Error(said)
	}
	if p := c.at(510, 400); p[2] > 30 {
		t.Error("the film shows what is behind the lock", p)
	}
	r.do(func() { r.unlock() })
}

// The portal forgets a frame when the app that watches pauses, and asks for another.
func TestFilmForgotten(t *testing.T) {
	r := start(t)
	b := r.trusted(t)
	c := b.film(t, "ext_output_image_capture_source_manager_v1", b.bind("wl_output"), 0)
	forgotten := c.ask(c.session, "create_frame", nil)
	c.ask(forgotten, "attach_buffer", c.buffer)
	c.ask(forgotten, "capture")
	frame, said := c.shoot(true)
	if n := len(only(said, "ext_image_copy_capture_frame_v1.ready")); n != 1 {
		t.Fatal(n, "answers", said)
	}
	c.ask(forgotten, "destroy")
	c.ask(frame, "destroy")
	r.do(func() { r.damage(image.Rect(20, 30, 40, 50)) })
	if _, said := c.shoot(false); !has(said, "ext_image_copy_capture_frame_v1.ready") {
		t.Error(said)
	}
}

func TestFilmWindow(t *testing.T) {
	r := start(t)
	a := r.raw(t)
	s := a.window()
	b := r.trusted(t)
	b.bind("ext_foreign_toplevel_list_v1")
	said := b.trip()
	handle := b.made
	if !has(said, "ext_foreign_toplevel_list_v1.toplevel") || !has(said, "ext_foreign_toplevel_handle_v1.identifier "+generation) || !has(said, "ext_foreign_toplevel_handle_v1.done") {
		t.Fatal(said)
	}
	c := b.film(t, "ext_foreign_toplevel_image_capture_source_manager_v1", handle, 1)
	if c.w != 100 || c.h != 50 {
		t.Fatal(c.w, c.h)
	}
	// Nobody else's window is in the film, though one is in front.
	other := r.raw(t)
	other.window()
	r.do(func() {
		r.windows[0].visible = false
		r.windows[1].place = r.windows[0].place
	})
	frame, said := c.shoot(true)
	if !has(said, "ext_image_copy_capture_frame_v1.ready") || c.at(50, 25) != [3]byte{128, 64, 255} {
		t.Fatal(said, c.at(50, 25))
	}
	c.ask(frame, "destroy")
	frame, said = c.shoot(false)
	if has(said, "ext_image_copy_capture_frame_v1") {
		t.Error("nothing has changed", said)
	}
	// It goes on drawing, though it is hidden, and that is filmed.
	a.ask(s, "frame", nil)
	a.ask(s, "damage", 0, 0, 100, 50)
	a.ask(s, "commit")
	if said := append(a.trip(), a.trip()...); !has(said, "wl_callback.done") {
		t.Error("it waits for ever", said)
	}
	if said := c.trip(); !has(said, "ext_image_copy_capture_frame_v1.ready") {
		t.Error(said)
	}
	c.ask(frame, "destroy")
	// Another size needs other memory: our title bar makes it higher.
	c.shoot(false)
	r.do(func() { r.windows[0].ours = true; r.hurtFilm(r.windows[0].shell) })
	if said = c.trip(); !has(said, "ext_image_copy_capture_frame_v1.failed 1") {
		t.Error(said)
	}
	c.fit(said)
	if c.h != 50+barHeight {
		t.Error(c.w, c.h)
	}
}

func TestFilmEnds(t *testing.T) {
	r := start(t)
	a := r.raw(t)
	a.window()
	b := r.trusted(t)
	b.bind("ext_foreign_toplevel_list_v1")
	b.trip()
	c := b.film(t, "ext_foreign_toplevel_image_capture_source_manager_v1", b.made, 0)
	frame, _ := c.shoot(true)
	c.ask(frame, "destroy")
	r.do(func() { r.Lock() })
	frame, said := c.shoot(true)
	r.do(func() { r.hurtFilm(r.windows[0].shell) })
	if said = append(said, c.trip()...); has(said, "ext_image_copy_capture_frame_v1") {
		t.Error("windows can be seen though the screens are locked", said)
	}
	a.conn.Close()
	for range 100 {
		gone := false
		if r.do(func() { gone = len(r.windows) == 0 }); gone {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	said = c.trip()
	if !has(said, "ext_image_copy_capture_frame_v1.failed 2") || !has(said, "ext_image_copy_capture_session_v1.stopped") || !has(said, "ext_foreign_toplevel_handle_v1.closed") {
		t.Error(said)
	}
	c.ask(frame, "destroy")
	if _, said := c.shoot(true); !has(said, "ext_image_copy_capture_frame_v1.failed 2") {
		t.Error(said)
	}
}

// TestAnyoneFilms: any program finds what films the screens and the windows, not only
// those the display started; what locks the screen or draws over everything stays theirs.
func TestAnyoneFilms(t *testing.T) {
	r := start(t)
	a := r.raw(t)
	for _, face := range []string{"ext_output_image_capture_source_manager_v1", "ext_foreign_toplevel_image_capture_source_manager_v1",
		"ext_image_copy_capture_manager_v1", "ext_foreign_toplevel_list_v1"} {
		if _, ok := a.at[face]; !ok {
			t.Errorf("a program does not find %s", face)
		}
	}
	for _, face := range []string{"ext_session_lock_manager_v1", "zwlr_layer_shell_v1"} {
		if _, ok := a.at[face]; ok {
			t.Errorf("any program finds %s", face)
		}
	}
}

// shown is a stream that keeps the pictures it is given.
type shown struct {
	wants  bool
	pics   [][]byte
	stride int
	size   image.Point
}

func (s *shown) Wants() bool { return s.wants }

func (s *shown) Put(pix []byte, stride int) bool {
	s.pics, s.stride = append(s.pics, append([]byte(nil), pix...)), stride
	return true
}

func (s *shown) Resize(w, h int) error {
	s.size = image.Pt(w, h)
	return nil
}

// TestFilmStream: a screen filmed for a stream, a PipeWire source, which gets a picture
// when it wants one and something has changed.
func TestFilmStream(t *testing.T) {
	r := start(t)
	a := r.raw(t)
	a.window()
	s := &shown{}
	var film *Streamed
	r.do(func() {
		if size, ok := r.StreamSize(0, "test"); !ok || size != image.Pt(1000, 800) {
			t.Error("size", size, ok)
		}
		if _, ok := r.StreamSize(0, "nowhere"); ok {
			t.Error("a screen that is not there has a size")
		}
		film = r.StreamFilm(0, "test", false, s, func() { t.Error("over") })
	})
	r.do(func() {})
	if len(s.pics) != 0 {
		t.Fatal("a picture nobody wants")
	}
	r.do(func() { s.wants = true })
	r.do(func() {})
	if len(s.pics) != 1 {
		t.Fatalf("%d pictures, not 1", len(s.pics))
	}
	pix := s.pics[0][400*s.stride+510*4:]
	if [3]byte{pix[0], pix[1], pix[2]} != [3]byte{128, 64, 255} {
		t.Error("the window is not in the picture", pix[:3])
	}
	r.do(func() {})
	r.do(func() {})
	if len(s.pics) != 1 {
		t.Fatal("a picture of nothing new")
	}
	r.do(func() { r.damage(image.Rect(20, 30, 40, 50)) })
	r.do(func() {})
	if len(s.pics) != 2 {
		t.Fatalf("%d pictures after a change", len(s.pics))
	}
	r.do(func() {
		if r.Films() != 1 {
			t.Error("films", r.Films())
		}
		film.Stop()
		if r.Films() != 0 {
			t.Error("films after the end", r.Films())
		}
	})
}
