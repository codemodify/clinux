package apps

import (
	"slices"
	"testing"

	"github.com/codemodify/clinux/window-manager/internal/input"
	wayland "goframework.io/system-wayland"
)

func fingerAt(slot, phase int) input.Event {
	return input.Event{Kind: input.Touch, Slot: slot, Phase: phase}
}

// An app that asked for touches is told of each finger; over one that did not, a finger
// is the mouse.
func TestTouch(t *testing.T) {
	r := start(t)
	a := r.app(t)
	touch := must(a.seat.GetTouch())
	var said []string
	touch.OnDown = func(_, _ uint32, _ *wayland.WlSurface, id int32, _, _ wayland.Fixed) {
		said = append(said, "down "+string(rune('0'+id)))
	}
	touch.OnMotion = func(_ uint32, id int32, _, _ wayland.Fixed) { said = append(said, "moved "+string(rune('0'+id))) }
	touch.OnUp = func(_, _ uint32, id int32) { said = append(said, "up "+string(rune('0'+id))) }
	touch.OnCancel = func() { said = append(said, "cancelled") }
	a.show([4]byte{1, 2, 3, 255})
	var mouse []bool
	r.do(func() {
		mouse = append(mouse, r.Touch(fingerAt(0, input.Begin), 470, 390), r.Touch(fingerAt(1, input.Begin), 480, 390))
		mouse = append(mouse, r.Touch(fingerAt(1, input.Update), 490, 395), r.Touch(fingerAt(1, input.End), 490, 395))
		mouse = append(mouse, r.Touch(fingerAt(0, input.End), 470, 390))
	})
	a.trip()
	a.trip()
	if want := []string{"down 0", "down 1", "moved 1", "up 1", "up 0"}; !slices.Equal(said, want) {
		t.Errorf("the app heard %v, want %v", said, want)
	}
	if slices.Contains(mouse, true) {
		t.Errorf("a finger on an app that takes touches was the mouse: %v", mouse)
	}
	said = nil
	r.do(func() {
		r.Touch(fingerAt(0, input.Begin), 470, 390)
		e := fingerAt(0, input.End)
		e.Cancelled = true
		r.Touch(e, 470, 390)
	})
	a.trip()
	if !slices.Equal(said, []string{"down 0", "cancelled"}) {
		t.Errorf("a cancelled touch: %v", said)
	}

	// The other app knows only the mouse: the first finger is it, the second nothing.
	b := r.app(t)
	b.show([4]byte{3, 2, 1, 255})
	r.do(func() {
		w := r.windows[len(r.windows)-1]
		x, y := float64(w.place.X+90), float64(w.place.Y+45)
		if !r.Touch(fingerAt(0, input.Begin), x, y) || r.Touch(fingerAt(1, input.Begin), x+5, y) {
			t.Error("the first finger is not the mouse, or the second is too")
		}
		if !r.Touch(fingerAt(0, input.End), x, y) {
			t.Error("the mouse finger's lifting is not the mouse's")
		}
		r.Touch(fingerAt(1, input.End), x+5, y)
		if r.touch.mouse != -1 || len(r.touch.fingers) != 0 {
			t.Error("fingers kept after all were lifted", r.touch.mouse, r.touch.fingers)
		}
	})
}
