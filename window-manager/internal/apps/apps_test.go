package apps

import (
	"image"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/codemodify/codalinux/window-manager/internal/input"
	"github.com/codemodify/codalinux/window-manager/internal/layout"
	"github.com/codemodify/codalinux/window-manager/internal/link"
	"github.com/codemodify/codalinux/window-manager/internal/protocols"
	paint2d "goframework.io/graphics-paint2d"
	wayland "goframework.io/system-wayland"
)

// running is a desk with its loop, as the display has it.
type running struct {
	*Desk
	folder string
	orders chan func()
	still  bool // nothing is painted
}

func start(t testing.TB) *running { return startWith(t, nil) }

// startWith has a window logic too, which answers in the same loop, a little later.
func startWith(t testing.TB, logic *layout.Layout) *running {
	t.Helper()
	folder := t.TempDir()
	d, err := New(folder, []*Screen{{Name: "test", Pixels: image.Pt(1000, 800), Scale: 1, Refresh: 60000}})
	if err != nil {
		t.Skip(err) // no libxkbcommon here
	}
	r := &running{Desk: d, folder: folder, orders: make(chan func())}
	end := make(chan struct{})
	var reports []link.Report
	micros := int64(0)
	d.Canvas = func(size image.Point) (Canvas, error) { return &sheet{paint2d.NewImage(size.X, size.Y)}, nil }
	if logic != nil {
		d.Attach(func(r link.Report) { reports = append(reports, r) })
	}
	go func() {
		for {
			select {
			case p := <-d.Server.Packets:
				p.Handle()
			case fn := <-r.orders:
				fn()
			case <-end:
				d.Server.Close()
				close(end)
				return
			}
			for len(reports) > 0 {
				report := reports[0]
				reports = reports[1:]
				d.Apply(logic.Handle(report))
			}
			d.TellDrag()
			changed := len(d.TakeDamage()) > 0
			for _, s := range d.screens {
				if !r.still && (changed || d.Waiting(s)) {
					d.Painted(s)
					d.Shown(s, 1000, true)
				}
			}
			micros += filmPace
			d.Film(micros)
			d.Server.Flush()
		}
	}()
	t.Cleanup(func() { end <- struct{}{}; <-end })
	return r
}

// sheet is a canvas in ordinary memory.
type sheet struct{ img *paint2d.Image }

func (s *sheet) Paint(areas []image.Rectangle, draw func(*paint2d.Context, image.Rectangle)) (*paint2d.Image, error) {
	c := paint2d.NewContext(s.img)
	for _, a := range areas {
		c.Save()
		c.ClipRect(box(a))
		draw(c, a)
		c.Restore()
	}
	return s.img, nil
}

func (s *sheet) Close() {}

func (r *running) do(fn func()) {
	done := make(chan struct{})
	r.orders <- func() { defer close(done); fn() }
	<-done
}

func (r *running) dial(t testing.TB) *net.UnixConn {
	t.Helper()
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: filepath.Join(r.folder, r.Server.Name), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// app is a program with one window.
type app struct {
	t          testing.TB
	conn       *wayland.Conn
	compositor wayland.WlCompositor
	shm        wayland.WlShm
	shell      wayland.XdgWmBase
	seat       wayland.WlSeat
	surface    *wayland.WlSurface
	xdg        *wayland.XdgSurface
	window     *wayland.XdgToplevel
	memory     *os.File
	buffer     *wayland.WlBuffer
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func (a *app) trip() {
	a.t.Helper()
	if err := a.conn.Roundtrip(); err != nil {
		a.t.Fatal(err)
	}
}

func (r *running) app(t testing.TB) *app {
	t.Helper()
	a := &app{t: t, conn: must(wayland.NewConn(r.dial(t)))}
	t.Cleanup(func() { a.conn.Close() })
	registry := must(a.conn.Display().GetRegistry())
	registry.OnGlobal = func(name uint32, face string, version uint32) {
		switch face {
		case "wl_compositor":
			registry.Bind(name, &a.compositor, version)
		case "wl_shm":
			registry.Bind(name, &a.shm, version)
		case "xdg_wm_base":
			registry.Bind(name, &a.shell, version)
		case "wl_seat":
			registry.Bind(name, &a.seat, version)
		}
	}
	a.trip()
	return a
}

// show opens a window of 100x50 in one colour, blue-green-red-alpha.
func (a *app) show(pixel [4]byte) {
	a.t.Helper()
	a.surface = must(a.compositor.CreateSurface())
	a.xdg = must(a.shell.GetXdgSurface(a.surface))
	a.window = must(a.xdg.GetToplevel())
	a.xdg.OnConfigure = func(n uint32) { a.xdg.AckConfigure(n) }
	a.surface.Commit()
	a.trip()
	a.memory = must(os.CreateTemp(a.t.TempDir(), ""))
	for range 100 * 50 {
		a.memory.Write(pixel[:])
	}
	pool := must(a.shm.CreatePool(int(a.memory.Fd()), 100*50*4))
	a.buffer = must(pool.CreateBuffer(0, 100, 50, 400, wayland.WlShmFormatArgb8888))
	a.paint()
	a.trip()
}

func (a *app) paint() {
	a.surface.Attach(a.buffer, 0, 0)
	a.surface.DamageBuffer(0, 0, 100, 50)
	a.surface.Commit()
}

func TestWindow(t *testing.T) {
	r := start(t)
	a := r.app(t)
	keys := must(a.seat.GetKeyboard())
	var typed []uint32
	entered := false
	keys.OnKeymap = func(_ uint32, fd int, _ uint32) { syscall.Close(fd) }
	keys.OnEnter = func(uint32, *wayland.WlSurface, []byte) { entered = true }
	keys.OnKey = func(_, _, key, _ uint32) { typed = append(typed, key) }
	a.show([4]byte{1, 2, 3, 255})
	r.do(func() {
		if len(r.windows) != 1 {
			t.Fatalf("%d windows", len(r.windows))
		}
		w := r.windows[0]
		if w.place != image.Pt(450, 375) {
			t.Errorf("not in the middle: %v", w.place)
		}
		if p := w.surface.image.Pix; [4]byte(p[:4]) != [4]byte{3, 2, 1, 255} || [4]byte(p[len(p)-4:]) != [4]byte{3, 2, 1, 255} {
			t.Errorf("the colours are %v", p[:4])
		}
		r.Key(1, 30, true)
		r.Key(2, 30, false)
	})
	shown := false
	must(a.surface.Frame()).OnDone = func(uint32) { shown = true }
	a.surface.Commit()
	a.trip()
	a.trip()
	if !entered || len(typed) != 2 || typed[0] != 30 || !shown {
		t.Errorf("keyboard %v, typed %v, told of the picture %v", entered, typed, shown)
	}
	a.conn.Close()
	for range 100 {
		left := 0
		r.do(func() { left = len(r.windows) + len(r.surfaces) })
		if left == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("the window stays after its app")
}

// An app that takes its memory back ends itself, and nothing else.
func TestMemoryCutOff(t *testing.T) {
	r := start(t)
	bad, good := r.app(t), r.app(t)
	good.show([4]byte{0, 0, 0, 255})
	bad.show([4]byte{0, 0, 0, 255})
	bad.memory.Truncate(0)
	bad.paint()
	if bad.conn.Roundtrip() == nil {
		t.Error("the app is still there")
	}
	good.paint()
	good.trip()
}

func TestMenu(t *testing.T) {
	r := start(t)
	a := r.app(t)
	a.show([4]byte{0, 0, 0, 255})
	where := must(a.shell.CreatePositioner())
	where.SetSize(100, 50)
	where.SetAnchorRect(0, 0, 100, 50)
	where.SetAnchor(wayland.XdgPositionerAnchorBottomLeft)
	where.SetGravity(wayland.XdgPositionerGravityBottomRight)
	s := must(a.compositor.CreateSurface())
	x := must(a.shell.GetXdgSurface(s))
	menu := must(x.GetPopup(a.xdg, where))
	var at image.Point
	done := false
	menu.OnConfigure = func(x, y, _, _ int32) { at = image.Pt(int(x), int(y)) }
	menu.OnPopupDone = func() { done = true }
	x.OnConfigure = func(n uint32) { x.AckConfigure(n) }
	menu.Grab(&a.seat, 1)
	s.Commit()
	a.trip()
	s.Attach(a.buffer, 0, 0)
	s.Commit()
	a.trip()
	r.do(func() {
		if at != image.Pt(0, 50) || len(r.grabs) != 1 || r.keys.focus != r.grabs[0].surface {
			t.Errorf("the menu is at %v, %d open", at, len(r.grabs))
		}
		r.Point(1, 10, 10)
		r.Button(1, 272, true)
		r.Button(1, 272, false)
		if len(r.grabs) != 0 || r.keys.focus != r.windows[0].surface {
			t.Error("a click elsewhere leaves the menu open")
		}
	})
	a.trip()
	if !done {
		t.Error("the app does not know that its menu is closed")
	}
}

func TestSpan(t *testing.T) {
	for _, c := range []struct {
		name                string
		from, to, length    int
		flip, slide, shrink bool
		at, long            int
	}{
		{"there is room", 10, 20, 30, true, true, true, 20, 30},
		{"to the other side", 80, 90, 30, true, true, true, 50, 30},
		{"along the edge", 80, 90, 30, false, true, true, 70, 30},
		{"made smaller", 80, 90, 30, false, false, true, 90, 10},
		{"longer than the screen", 10, 20, 200, true, true, true, 0, 100},
		{"nothing allowed", 80, 90, 30, false, false, false, 90, 30},
	} {
		at, long := span(c.from, c.to, 1, 1, 0, c.length, 0, 100, c.flip, c.slide, c.shrink)
		if at != c.at || long != c.long {
			t.Errorf("%s: at %d, %d long; want %d, %d", c.name, at, long, c.at, c.long)
		}
	}
}

func TestSwap(t *testing.T) {
	from := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	to := make([]byte, 12)
	swap(to, from, false)
	if string(to) != string([]byte{3, 2, 1, 4, 7, 6, 5, 8, 11, 10, 9, 12}) {
		t.Error(to)
	}
	swap(to, from, true)
	if to[3] != 255 || to[7] != 255 || to[11] != 255 || to[0] != 3 {
		t.Error(to)
	}
	// In the display's own order nothing is swapped, and only an opaque picture's alpha is set.
	move(to, from, true, false)
	if string(to) != string(from) {
		t.Error(to)
	}
	move(to, from, true, true)
	if string(to) != string([]byte{1, 2, 3, 255, 5, 6, 7, 255, 9, 10, 11, 255}) {
		t.Error(to)
	}
	move(to, from, false, false)
	if to[0] != 3 || to[2] != 1 {
		t.Error(to)
	}
}

// Apps that say anything at all, in well-formed messages and not, never end the display.
func TestNonsense(t *testing.T) {
	t.Run("alone", func(t *testing.T) { nonsense(t, nil) })
	t.Run("with logic", func(t *testing.T) { nonsense(t, layout.New()) })
}

func nonsense(t *testing.T, logic *layout.Layout) {
	r := startWith(t, logic)
	rounds := 400
	if testing.Short() {
		rounds = 40
	}
	seed := time.Now().UnixNano()
	t.Logf("seed %d", seed)
	random := rand.New(rand.NewSource(seed))
	memory := must(os.CreateTemp(t.TempDir(), ""))
	memory.Truncate(1 << 16)
	r.do(func() { r.Share(&fakeCard{map[uint64]bool{}}) })
	// The numbers further down count on these ten. The others come later.
	globals := []string{"wl_compositor", "wl_subcompositor", "wl_shm", "wl_output", "wl_seat", "xdg_wm_base", "wl_data_device_manager", "zxdg_decoration_manager_v1", "ext_background_effect_manager_v1", "wp_viewporter"}
	others := []string{"zwp_primary_selection_device_manager_v1", "zwp_linux_dmabuf_v1", "wp_cursor_shape_manager_v1", "xdg_activation_v1", "wp_fractional_scale_manager_v1", "zxdg_output_manager_v1",
		"wp_presentation", "zwp_idle_inhibit_manager_v1", "ext_idle_notifier_v1", "zwp_relative_pointer_manager_v1", "zwp_pointer_constraints_v1",
		"wp_single_pixel_buffer_manager_v1", "org_kde_kwin_server_decoration_manager", "zwp_text_input_manager_v3"}
	deep, canvas := 0, paint2d.NewContext(paint2d.NewImage(1000, 800))
	for range rounds {
		c, others := r.dial(t), others
		if random.Intn(3) == 0 { // an input method
			c.Close()
			c = r.open(t)
			others = append(others[:len(others):len(others)], "zwp_input_method_v1", "zwp_input_panel_v1",
				"ext_foreign_toplevel_list_v1", "ext_output_image_capture_source_manager_v1", "ext_foreign_toplevel_image_capture_source_manager_v1", "ext_image_copy_capture_manager_v1")
		}
		c.SetDeadline(time.Now().Add(10 * time.Second))
		objects, next := map[uint32]string{1: "wl_display", 2: "wl_registry"}, uint32(3)
		send := func(id uint32, code int, m wayland.Message, values []wayland.Value) bool {
			body, fds, err := wayland.EncodeArgs(m, values)
			if err != nil {
				t.Fatal(err)
			}
			var oob []byte
			if len(fds) > 0 {
				oob = syscall.UnixRights(fds...)
			}
			_, _, err = c.WriteMsgUnix(wayland.AppendMessage(nil, id, uint16(code), body), oob, nil)
			return err == nil
		}
		send(1, 1, wayland.InterfaceNamed("wl_display").Requests[1], []wayland.Value{wayland.NewID{ID: 2, Interface: "wl_registry"}})
		bind := func(names []string) {
			for _, g := range names {
				number, version := r.Server.Find(g)
				if number == 0 {
					t.Fatalf("there is no %s", g)
				}
				send(2, 0, wayland.InterfaceNamed("wl_registry").Requests[0], []wayland.Value{number, wayland.NewID{ID: next, Interface: g, Version: version}})
				objects[next] = g
				next++
			}
		}
		bind(globals)
		// Most begin with a window on the screen, and a second surface with a role or not.
		ask := func(id uint32, code int, values ...wayland.Value) {
			m := protocols.Named(objects[id]).Requests[code]
			for i, v := range values {
				if n, ok := v.(int); ok && m.Args[i].Type == wayland.ArgNewID {
					values[i] = wayland.NewID{ID: uint32(n), Interface: m.Args[i].Interface}
					objects[uint32(n)] = m.Args[i].Interface
				}
			}
			send(id, code, m, values)
		}
		if random.Intn(5) > 0 {
			// surface 13, xdg_surface 14, window 15, pool 16, buffer 17, keyboard, pointer
			ask(3, 0, 13)
			ask(8, 2, 14, wayland.ObjectID(13))
			ask(14, 1, 15)
			ask(13, 6)
			ask(5, 0, 16, wayland.FD(int(memory.Fd())), int32(1<<16))
			ask(16, 0, 17, int32(0), int32(100), int32(50), int32(400), uint32(0))
			ask(7, 1, 18)
			ask(7, 0, 19)
			ask(9, 1, 20, wayland.ObjectID(7))
			ask(9, 0, 21)
			ask(3, 0, 22)
			ask(8, 1, 23)
			ask(23, 1, int32(60), int32(40))
			next = 24
			if random.Intn(3) > 0 {
				ask(10, 1, 24, wayland.ObjectID(15))
				next++
			}
			serial := uint32(0)
			for try := 0; serial == 0 && try < 200; try++ {
				r.do(func() {
					for s := range r.surfaces {
						if sh, ok := s.role.(*shell); ok && s.image == nil && len(sh.orders) > 0 {
							serial = sh.orders[0].serial
						}
					}
				})
				time.Sleep(100 * time.Microsecond)
			}
			ask(14, 4, serial)
			ask(13, 1, wayland.ObjectID(17), int32(0), int32(0))
			ask(13, 6)
			shown := 0
			for try := 0; shown == 0 && try < 200; try++ {
				r.do(func() { shown = len(r.windows) })
				time.Sleep(100 * time.Microsecond)
			}
			deep += shown
		}
		bind(others)
		go func() { // hear what the display says
			b := make([]byte, 4096)
			for {
				if _, err := c.Read(b); err != nil {
					return
				}
			}
		}()
		for range 300 {
			ids := []uint32{}
			for id := range objects {
				ids = append(ids, id)
			}
			id := ids[random.Intn(len(ids))]
			face := protocols.Named(objects[id])
			if len(face.Requests) == 0 || objects[id] == "wl_registry" {
				continue
			}
			code := random.Intn(len(face.Requests))
			m := face.Requests[code]
			if m.Since > 5 || m.Destructor && random.Intn(4) > 0 {
				continue
			}
			values, made := []wayland.Value{}, map[uint32]string{}
			possible := true
			for _, a := range m.Args {
				switch a.Type {
				case wayland.ArgInt:
					values = append(values, []int32{0, 1, 2, 16, 64, 100, 400, -1, 1 << 16, 1<<31 - 1, -1 << 31}[random.Intn(11)])
				case wayland.ArgUint:
					values = append(values, []uint32{0, 1, 2, 3, 1<<32 - 1}[random.Intn(5)])
				case wayland.ArgFixed:
					values = append(values, wayland.FixedFrom(float64(random.Intn(200)-20)))
				case wayland.ArgString:
					values = append(values, "text/plain")
				case wayland.ArgArray:
					values = append(values, []byte{1, 2, 3, 4})
				case wayland.ArgFD:
					values = append(values, wayland.FD(int(memory.Fd())))
				case wayland.ArgNewID:
					values = append(values, wayland.NewID{ID: next, Interface: a.Interface})
					made[next] = a.Interface
					next++
				case wayland.ArgObject:
					fits := []uint32{}
					for id, name := range objects {
						if name == a.Interface {
							fits = append(fits, id)
						}
					}
					if a.Nullable && (len(fits) == 0 || random.Intn(4) == 0) {
						values = append(values, wayland.ObjectID(0))
					} else if len(fits) == 0 {
						possible = false
					} else {
						values = append(values, wayland.ObjectID(fits[random.Intn(len(fits))]))
					}
				}
			}
			if !possible {
				next -= uint32(len(made))
				continue
			}
			if harmful := m.Name == "create_pool" || m.Name == "create_buffer" || m.Name == "resize" || m.Name == "get_registry"; harmful && random.Intn(4) > 0 {
				next -= uint32(len(made))
				continue // mostly the end of the app
			}
			if !send(id, code, m, values) {
				break
			}
			for id, face := range made {
				objects[id] = face
			}
			if m.Destructor {
				delete(objects, id)
			}
			if random.Intn(10) == 0 {
				r.do(func() {
					r.Point(1, float64(random.Intn(1000)), float64(random.Intn(800)))
					r.Move(1, random.Float64()*400-200, random.Float64()*400-200, 1, 1)
					if random.Intn(3) == 0 {
						r.Touched(time.Now())
					}
					if random.Intn(20) == 0 {
						if r.Lock(); random.Intn(2) == 0 {
							r.unlock()
						}
					} else if r.lock != nil && random.Intn(3) == 0 {
						r.unlock()
					}
					r.Rest(time.Now().Add(time.Duration(random.Intn(5000)) * time.Second))
					r.Button(1, 272, random.Intn(2) == 0)
					r.Key(1, []uint32{125, 56, 42, 15, 105, 106, 103, 108, 3, 2, 87}[random.Intn(11)], random.Intn(3) > 0)
					for _, w := range r.windows {
						if random.Intn(2) == 0 { // on and around it, buttons and edges too
							f := w.frame().Inset(-4)
							r.Point(1, float64(f.Min.X+random.Intn(max(f.Dx(), 1))), float64(f.Min.Y+random.Intn(40)))
							r.Button(uint32(random.Intn(1000)), uint32(272+random.Intn(3)), random.Intn(3) > 0)
						}
					}
					r.Point(1, 450+float64(random.Intn(100)), 375+float64(random.Intn(50)))
					r.Button(1, 272, random.Intn(2) == 0)
					r.Scroll(input.Event{Along: true, Y: 120})
					if random.Intn(10) == 0 {
						r.Away()
					}
					for _, s := range r.screens {
						r.Draw(canvas, s, image.Rectangle{Max: s.Pixels}, func(*paint2d.Context) {})
					}
					if random.Intn(20) == 0 { // plugging and unplugging
						var list []*Screen
						for i, name := range []string{"test", "second", "third"}[random.Intn(2) : 1+random.Intn(3)] {
							list = append(list, &Screen{Name: name, Place: image.Pt(1000*i, -70*i), Pixels: image.Pt(1000, 800), Scale: []float64{1, 1.5, 2, 1.25}[random.Intn(4)], Turn: random.Intn(4)})
						}
						r.SetScreens(list)
					}
				})
			}
		}
		if random.Intn(4) == 0 {
			b := make([]byte, 200)
			random.Read(b)
			c.Write(b)
		}
		c.Close()
	}
	t.Logf("%d of %d had a window", deep, rounds)
	a := r.app(t)
	a.show([4]byte{0, 0, 0, 255})
}

// The logic ends, and no window moves or closes; started again, it goes on.
func TestLogicEnds(t *testing.T) {
	r := startWith(t, layout.New())
	a, b := r.app(t), r.app(t)
	a.show([4]byte{0, 0, 0, 255})
	b.show([4]byte{0, 0, 0, 255})
	a.trip()
	var places [2]image.Point
	r.do(func() {
		places = [2]image.Point{r.windows[0].place, r.windows[1].place}
		if places[0] == places[1] || !r.windows[1].visible {
			t.Error("the logic has not placed them")
		}
		r.Detach()
	})
	c := r.app(t)
	c.show([4]byte{0, 0, 0, 255})
	second, reports := layout.New(), []link.Report{}
	r.do(func() {
		if len(r.windows) != 3 || !r.windows[2].visible || !r.windows[2].active {
			t.Error("a window opened without logic is not shown")
		}
		r.Attach(func(p link.Report) { reports = append(reports, p) })
		for len(reports) > 0 {
			p := reports[0]
			reports = reports[1:]
			r.Apply(second.Handle(p))
		}
		if len(r.windows) != 3 || r.windows[0].place != places[0] || r.windows[1].place != places[1] {
			t.Errorf("they are elsewhere: %v %v, not %v", r.windows[0].place, r.windows[1].place, places)
		}
		r.Report = nil
	})
	a.paint()
	a.trip()
}

// A window that opens under a pointer that keeps still has it at once.
func TestOpensUnderThePointer(t *testing.T) {
	r := start(t)
	r.do(func() { r.Effects = Effects{Fade: true, Slide: true, Wobbly: true}; r.Point(0, 470, 390) })
	a := r.app(t)
	pointer := must(a.seat.GetPointer())
	entered := false
	pointer.OnEnter = func(uint32, *wayland.WlSurface, wayland.Fixed, wayland.Fixed) { entered = true }
	a.show([4]byte{1, 2, 3, 255})
	for range 50 {
		if a.trip(); entered {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.do(func() { t.Errorf("the window under the pointer is not told; over %v", r.point.over) })
}
