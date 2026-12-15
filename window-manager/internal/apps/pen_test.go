package apps

import (
	"slices"
	"testing"

	"github.com/codemodify/codalinux/window-manager/internal/input"
	wayland "goframework.io/system-wayland"
)

var testPen = input.Event{Kind: input.Pen, Tool: input.Tool{ID: 1, Type: 0x140, Serial: 7, Pressure: true}, Tablet: input.Tablet{ID: 2, Name: "Pad"}}

func pen(what int, pressed bool, pressure float64) input.Event {
	e := testPen
	e.Pen, e.Pressed, e.Pressure = what, pressed, pressure
	return e
}

// An app that knows tablets has the pen as a pen; one that does not, as the mouse.
func TestPen(t *testing.T) {
	r := start(t)
	a := r.app(t)
	var tablets wayland.ZwpTabletManagerV2
	registry := must(a.conn.Display().GetRegistry())
	registry.OnGlobal = func(name uint32, face string, version uint32) {
		if face == "zwp_tablet_manager_v2" {
			registry.Bind(name, &tablets, version)
		}
	}
	a.trip()
	seat := must(tablets.GetTabletSeat(&a.seat))
	var said []string
	seat.OnTabletAdded = func(t *wayland.ZwpTabletV2) {
		said = append(said, "tablet")
		t.OnRemoved = func() { said = append(said, "tablet removed") }
	}
	seat.OnToolAdded = func(tool *wayland.ZwpTabletToolV2) {
		said = append(said, "tool")
		tool.OnProximityIn = func(uint32, *wayland.ZwpTabletV2, *wayland.WlSurface) { said = append(said, "near") }
		tool.OnPressure = func(p uint32) {
			if p > 30000 {
				said = append(said, "pressed hard")
			}
		}
		tool.OnDown = func(uint32) { said = append(said, "down") }
		tool.OnUp = func() { said = append(said, "up") }
		tool.OnProximityOut = func() { said = append(said, "gone") }
		tool.OnRemoved = func() { said = append(said, "tool removed") }
	}
	a.show([4]byte{1, 2, 3, 255})
	r.do(func() {
		r.Pen(pen(input.PenNear, true, 0), 470, 390)
		r.Pen(pen(input.PenTip, true, .6), 471, 390)
		r.Pen(pen(input.PenMoved, false, .6), 480, 395)
		r.Pen(pen(input.PenTip, false, 0), 480, 395)
		r.Pen(pen(input.PenNear, false, 0), 480, 395)
	})
	a.trip()
	a.trip()
	want := []string{"tablet", "tool", "near", "pressed hard", "down", "pressed hard", "up", "gone"}
	if !slices.Equal(said, want) {
		t.Errorf("the app heard %v, want %v", said, want)
	}

	// The other app knows only the mouse.
	b := r.app(t)
	pointer := must(b.seat.GetPointer())
	var clicks []uint32
	pointer.OnButton = func(_, _, button, state uint32) {
		if state == 1 {
			clicks = append(clicks, button)
		}
	}
	b.show([4]byte{3, 2, 1, 255})
	var x, y float64
	r.do(func() {
		w := r.windows[len(r.windows)-1]
		x, y = float64(w.place.X+90), float64(w.place.Y+45) // where only the second one is

		r.Pen(pen(input.PenNear, true, 0), x, y)
		r.Pen(pen(input.PenTip, true, .5), x, y)
		r.Pen(pen(input.PenTip, false, 0), x, y)
		e := pen(input.PenButton, true, 0)
		e.Code = btnStylus
		r.Pen(e, x, y)
	})
	b.trip()
	b.trip()
	if !slices.Equal(clicks, []uint32{btnLeft, btnRight}) {
		t.Errorf("the mouse app had clicks %#x", clicks)
	}
	// The tablet is unplugged.
	said = nil
	r.do(func() { r.Unplugged(testPen.Tablet.ID) })
	a.trip()
	if !slices.Equal(said, []string{"tool removed", "tablet removed"}) {
		t.Errorf("unplugged: the app heard %v", said)
	}
}
