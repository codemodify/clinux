package apps

import (
	"errors"
	"image"
	"math/rand"
	"os"
	"testing"

	paint2d "goframework.io/graphics-paint2d"
	wayland "goframework.io/system-wayland"
)

// fakeCard reads everything it offers, except pictures 13 wide.
type fakeCard struct{ kept map[uint64]bool }

func (c *fakeCard) Node() uint64 { return 0xe280 }
func (c *fakeCard) Formats() []paint2d.FrameFormat {
	return []paint2d.FrameFormat{{Fourcc: paint2d.FourccARGB8888, Modifiers: []uint64{0, 7}}, {Fourcc: paint2d.FourccXRGB8888, Modifiers: []uint64{0}}}
}
func (c *fakeCard) Try(b *paint2d.FrameBuffer) error {
	if b.Width == 13 {
		return errors.New("no")
	}
	c.kept[b.ID] = true
	return nil
}
func (c *fakeCard) Draw(*paint2d.Context, *paint2d.FrameBuffer, paint2d.Rect, paint2d.Rect) {}
func (c *fakeCard) Drop(b *paint2d.FrameBuffer)                                             { delete(c.kept, b.ID) }
func (c *fakeCard) Changed(b *paint2d.FrameBuffer)                                          {}

func (a *app) card(t testing.TB) *wayland.ZwpLinuxDmabufV1 {
	card := &wayland.ZwpLinuxDmabufV1{}
	registry := must(a.conn.Display().GetRegistry())
	registry.OnGlobal = func(name uint32, face string, version uint32) {
		if face == "zwp_linux_dmabuf_v1" {
			registry.Bind(name, card, version)
		}
	}
	a.trip()
	return card
}

func openFiles() int { l, _ := os.ReadDir("/proc/self/fd"); return len(l) }

func TestCard(t *testing.T) {
	r, kept := start(t), &fakeCard{map[uint64]bool{}}
	r.do(func() {
		if err := r.Share(kept); err != nil {
			t.Fatal(err)
		}
	})
	a := r.app(t)
	a.show([4]byte{0, 0, 0, 255})
	card := a.card(t)
	var table, node uint32
	f := must(card.GetDefaultFeedback())
	f.OnFormatTable = func(fd int, size uint32) { table = size; os.NewFile(uintptr(fd), "").Close() }
	f.OnMainDevice = func(b []byte) { node = uint32(b[0]) | uint32(b[1])<<8 }
	a.trip()
	if table != 48 || node != 0xe280 {
		t.Errorf("a table of %d bytes for card %#x", table, node)
	}
	memory := must(os.CreateTemp(t.TempDir(), ""))
	memory.Truncate(64 * 64 * 4)
	before := 0
	r.do(func() { before = openFiles() })
	released := [2]int{}
	var pictures [2]*wayland.WlBuffer
	for i := range pictures {
		p := must(card.CreateParams())
		p.Add(int(memory.Fd()), 0, 0, 256, 0, 0)
		pictures[i] = must(p.CreateImmed(64, 64, paint2d.FourccXRGB8888, 0))
		pictures[i].OnRelease = func() { released[i]++ }
		p.Destroy()
	}
	show := func(b *wayland.WlBuffer) {
		a.surface.Attach(b, 0, 0)
		a.surface.DamageBuffer(0, 0, 64, 64)
		a.surface.Commit()
		a.trip()
		a.trip()
	}
	show(pictures[0])
	show(pictures[0])
	if released != [2]int{} {
		t.Errorf("a picture is given back while it shows: %v", released)
	}
	r.do(func() {
		if s := r.windows[0].surface; s.size != image.Pt(64, 64) || !s.solid || s.image != nil {
			t.Errorf("size %v, solid %v", s.size, s.solid)
		}
	})
	show(pictures[1])
	if released != [2]int{1, 0} {
		t.Errorf("given back: %v", released)
	}
	pictures[1].Destroy() // it stays on the screen
	a.trip()
	r.do(func() {
		if len(kept.kept) != 2 {
			t.Errorf("%d pictures", len(kept.kept))
		}
	})
	a.paint() // in ordinary memory again
	pictures[0].Destroy()
	a.trip()
	r.do(func() {
		if len(kept.kept) != 0 {
			t.Errorf("%d pictures left", len(kept.kept))
		}
		if n := openFiles(); n > before {
			t.Errorf("%d files open, before %d", n, before)
		}
	})
	p := must(card.CreateParams())
	p.Add(int(memory.Fd()), 0, 0, 52, 0, 0)
	failed := false
	p.OnFailed = func() { failed = true }
	p.Create(13, 13, paint2d.FourccXRGB8888, 0)
	a.trip()
	p = must(card.CreateParams())
	p.Add(int(memory.Fd()), 0, 0, 256, 0, 0)
	var made *wayland.WlBuffer
	p.OnCreated = func(b *wayland.WlBuffer) { made = b }
	p.Create(64, 64, paint2d.FourccARGB8888, 0)
	a.trip()
	if !failed || made == nil {
		t.Fatalf("failed %v, made %v", failed, made)
	}
	show(made)
}

// Wrong pictures end the app that sends them, and leave nothing behind.
func TestBadPictures(t *testing.T) {
	r, kept := start(t), &fakeCard{map[uint64]bool{}}
	r.do(func() { r.Share(kept) })
	memory := must(os.CreateTemp(t.TempDir(), ""))
	memory.Truncate(64 * 64 * 4)
	random := rand.New(rand.NewSource(1))
	before := 0
	r.do(func() { before = openFiles() })
	for range 300 {
		a := &app{t: t, conn: must(wayland.NewConn(r.dial(t)))}
		registry := must(a.conn.Display().GetRegistry())
		card := &wayland.ZwpLinuxDmabufV1{}
		registry.OnGlobal = func(name uint32, face string, version uint32) {
			if face == "zwp_linux_dmabuf_v1" {
				registry.Bind(name, card, version)
			}
		}
		a.trip()
		p := must(card.CreateParams())
		some := func(v ...uint32) uint32 { return v[random.Intn(len(v))] }
		for range random.Intn(4) {
			p.Add(int(memory.Fd()), some(0, 0, 0, 0, 0, 1, 1, 2, 4), some(0, 0, 0, 1<<20, 1<<32-1), some(256, 256, 256, 0, 1<<32-1), some(0, 0, 0, 1), some(0, 0, 7, 9))
		}
		w, h := int32(some(64, 64, 64, 64, 0, 1<<31, 13)), int32(some(64, 64, 64, 64, 0, 1<<30))
		if random.Intn(2) == 0 {
			p.Create(w, h, some(paint2d.FourccXRGB8888, paint2d.FourccARGB8888, 5), some(0, 0, 1))
		} else {
			p.CreateImmed(w, h, some(paint2d.FourccXRGB8888, paint2d.FourccARGB8888, 5), some(0, 0, 1))
		}
		a.conn.Roundtrip() // may fail
		a.conn.Close()
	}
	for range 100 {
		left, files := 0, 0
		r.do(func() { left, files = len(kept.kept), openFiles() })
		if left == 0 && files <= before+2 {
			return
		}
		r.app(t).trip()
	}
	r.do(func() { t.Errorf("%d pictures left, %d files, before %d", len(kept.kept), openFiles(), before) })
}
