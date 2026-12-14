package apps

import (
	"image"
	"io"
	"math/rand"
	"os"
	"slices"
	"strings"
	"testing"

	wayland "goframework.io/system-wayland"
)

// dragger is an app that can drag and be dropped on, with what it has been told.
type dragger struct {
	*app
	device *wayland.WlDataDevice
	offer  *wayland.WlDataOffer
	heard  []string
	forms  []string
	action uint32
}

func (r *running) dragger(t testing.TB) *dragger {
	a := &dragger{app: r.app(t)}
	var manager wayland.WlDataDeviceManager
	registry := must(a.conn.Display().GetRegistry())
	registry.OnGlobal = func(name uint32, face string, version uint32) {
		if face == "wl_data_device_manager" {
			registry.Bind(name, &manager, version)
		}
	}
	a.trip()
	must(a.seat.GetPointer())
	a.device = must(manager.GetDataDevice(&a.seat))
	say := func(s string) { a.heard = append(a.heard, s) }
	a.device.OnDataOffer = func(o *wayland.WlDataOffer) {
		a.offer, a.forms = o, nil
		o.OnOffer = func(form string) { a.forms = append(a.forms, form) }
		o.OnAction = func(n uint32) { a.action = n }
	}
	a.device.OnEnter = func(uint32, *wayland.WlSurface, wayland.Fixed, wayland.Fixed, *wayland.WlDataOffer) { say("enter") }
	a.device.OnLeave = func() { say("leave") }
	a.device.OnDrop = func() { say("drop") }
	a.show([4]byte{0, 0, 0, 255})
	return a
}

func (a *dragger) source(t testing.TB) (*wayland.WlDataSource, *[]string) {
	var manager wayland.WlDataDeviceManager
	registry := must(a.conn.Display().GetRegistry())
	registry.OnGlobal = func(name uint32, face string, version uint32) {
		if face == "wl_data_device_manager" {
			registry.Bind(name, &manager, version)
		}
	}
	a.trip()
	s, heard := must(manager.CreateDataSource()), &[]string{}
	say := func(v string) { *heard = append(*heard, v) }
	s.Offer("text/plain")
	s.SetActions(doCopy | doMove)
	s.OnTarget = func(form string) { say("target " + form) }
	s.OnCancelled = func() { say("cancelled") }
	s.OnDndDropPerformed = func() { say("dropped") }
	s.OnDndFinished = func() { say("finished") }
	s.OnSend = func(form string, fd int) {
		f := os.NewFile(uintptr(fd), "")
		f.WriteString("hello")
		f.Close()
	}
	return s, heard
}

func TestDrag(t *testing.T) {
	r := start(t)
	from, to := r.dragger(t), r.dragger(t)
	place := func(i int) (x, y float64) {
		r.do(func() { at := r.windows[i].origin(); x, y = float64(at.X+10), float64(at.Y+10) })
		return
	}
	r.do(func() { r.windows[0].place = image.Point{} })
	ax, ay := place(0)
	bx, by := place(1)
	both := func() {
		for range 2 {
			from.trip()
			to.trip()
		}
	}
	begin := func() (*wayland.WlDataSource, *[]string) {
		to.heard = nil
		source, heard := from.source(t)
		r.do(func() { r.Point(1, ax, ay); r.Button(1, 272, true) })
		from.device.StartDrag(source, from.surface, must(from.compositor.CreateSurface()), 1)
		from.trip()
		r.do(func() {
			if r.carry == nil {
				t.Fatal("no drag")
			}
			r.Point(2, bx, by)
		})
		both()
		return source, heard
	}

	_, heard := begin()
	if !slices.Equal(to.heard, []string{"enter"}) || !slices.Equal(to.forms, []string{"text/plain"}) {
		t.Fatalf("heard %v, offered %v", to.heard, to.forms)
	}
	to.offer.Accept(1, "text/plain")
	to.offer.SetActions(doCopy|doMove, doMove)
	both()
	if to.action != doMove {
		t.Errorf("action %d, the app prefers to move", to.action)
	}
	r.do(func() { r.Key(1, 29, true) }) // Ctrl
	both()
	if to.action != doCopy {
		t.Errorf("action %d, the user holds Ctrl", to.action)
	}
	r.do(func() { r.Key(1, 29, false); r.Button(3, 272, false) })
	both()
	in, out, _ := os.Pipe()
	to.offer.Receive("text/plain", int(out.Fd()))
	both()
	out.Close()
	if text := string(must(io.ReadAll(in))); text != "hello" {
		t.Errorf("got %q", text)
	}
	to.offer.Finish()
	to.offer.Destroy()
	both()
	if want := []string{"target text/plain", "dropped", "finished"}; !slices.Equal(*heard, want) {
		t.Errorf("the source heard %v", *heard)
	}
	if !slices.Equal(to.heard, []string{"enter", "drop"}) {
		t.Errorf("heard %v", to.heard)
	}

	_, heard = begin() // not accepted
	r.do(func() { r.Button(3, 272, false) })
	both()
	if !slices.Equal(*heard, []string{"cancelled"}) || !slices.Equal(to.heard, []string{"enter", "leave"}) {
		t.Errorf("a drop nobody wants: source %v, app %v", *heard, to.heard)
	}

	_, heard = begin() // Escape
	to.offer.Accept(1, "text/plain")
	to.offer.SetActions(doCopy, doCopy)
	both()
	r.do(func() { r.Key(1, 1, true); r.Key(1, 1, false); r.Button(3, 272, false) })
	both()
	if got := strings.Join(*heard, ","); got != "target text/plain,target ,cancelled" {
		t.Errorf("Escape: source %v", got)
	}

	begin() // the app that drags ends
	from.conn.Close()
	for range 50 {
		to.trip()
		gone := false
		r.do(func() { gone = r.carry == nil })
		if gone {
			break
		}
	}
	to.trip()
	r.do(func() {
		if r.carry != nil {
			t.Error("still dragging")
		}
	})
	if !slices.Equal(to.heard, []string{"enter", "leave"}) {
		t.Errorf("the source ended: %v", to.heard)
	}
}

// Apps that drag and drop in any order must not upset the display.
func TestDragNonsense(t *testing.T) {
	r, random := start(t), rand.New(rand.NewSource(3))
	for range 40 {
		a, b := r.dragger(t), r.dragger(t)
		source, _ := a.source(t)
		for range 60 {
			one := a
			if random.Intn(2) == 0 {
				one = b
			}
			switch random.Intn(12) {
			case 0, 1, 2:
				x, y := random.Float64()*1000, random.Float64()*800
				r.do(func() { r.Point(1, x, y) })
			case 3, 4:
				r.do(func() { r.Button(1, 272, true) })
			case 5:
				r.do(func() { r.Button(1, 272, false) })
			case 6, 7:
				var icon *wayland.WlSurface
				if random.Intn(2) == 0 {
					icon = must(a.compositor.CreateSurface())
				}
				if random.Intn(4) == 0 {
					a.device.StartDrag(nil, a.surface, icon, 1)
				} else {
					a.device.StartDrag(source, a.surface, icon, 1)
				}
			case 8:
				if one.offer != nil {
					one.offer.Accept(1, []string{"", "text/plain"}[random.Intn(2)])
					one.offer.SetActions(uint32(random.Intn(8)), uint32([]int{0, 1, 2, 4}[random.Intn(4)]))
				}
			case 9:
				if one.offer != nil && random.Intn(3) == 0 {
					one.offer.Destroy()
					one.offer = nil
				}
			case 10:
				if random.Intn(6) == 0 {
					source.Destroy()
					source, _ = a.source(t)
				}
			case 11:
				r.do(func() { r.Key(1, 1, true); r.Key(1, 1, false) })
			}
			if one.conn.Roundtrip() != nil {
				t.Fatal("an app was ended")
			}
		}
		a.conn.Close()
		if random.Intn(2) == 0 {
			b.conn.Close()
		}
		r.do(func() { r.Button(1, 272, false) })
	}
}
