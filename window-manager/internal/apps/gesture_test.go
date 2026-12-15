package apps

import (
	"slices"
	"testing"

	"github.com/codemodify/codalinux/window-manager/internal/input"
	"github.com/codemodify/codalinux/window-manager/internal/link"
	wayland "goframework.io/system-wayland"
)

// A pinch goes to the app under the pointer; a swipe of three fingers to the window logic.
func TestGestures(t *testing.T) {
	r := start(t)
	a := r.app(t)
	var gestures wayland.ZwpPointerGesturesV1
	registry := must(a.conn.Display().GetRegistry())
	registry.OnGlobal = func(name uint32, face string, version uint32) {
		if face == "zwp_pointer_gestures_v1" {
			registry.Bind(name, &gestures, version)
		}
	}
	a.trip()
	pointer := must(a.seat.GetPointer())
	pinch := must(gestures.GetPinchGesture(pointer))
	swipe := must(gestures.GetSwipeGesture(pointer))
	var said []string
	pinch.OnBegin = func(_, _ uint32, _ *wayland.WlSurface, fingers uint32) { said = append(said, "pinch begin") }
	pinch.OnUpdate = func(_ uint32, _, _, scale, _ wayland.Fixed) {
		if scale.Float() == 1.5 {
			said = append(said, "pinch 1.5")
		}
	}
	pinch.OnEnd = func(_, _ uint32, cancelled int32) { said = append(said, "pinch end") }
	swipe.OnBegin = func(_, _ uint32, _ *wayland.WlSurface, _ uint32) { said = append(said, "swipe begin") }
	a.show([4]byte{1, 2, 3, 255})
	var reports []link.Report
	r.do(func() {
		r.Report = func(l link.Report) { reports = append(reports, l) }
		r.Point(0, 470, 390)
		r.Gesture(input.Event{Kind: input.Gesture, Gesture: input.Pinch, Phase: input.Begin, Fingers: 2})
		r.Gesture(input.Event{Kind: input.Gesture, Gesture: input.Pinch, Phase: input.Update, Scale: 1.5})
		r.Gesture(input.Event{Kind: input.Gesture, Gesture: input.Pinch, Phase: input.End})
		r.Gesture(input.Event{Kind: input.Gesture, Gesture: input.Swipe, Phase: input.Begin, Fingers: 3})
		r.Gesture(input.Event{Kind: input.Gesture, Gesture: input.Swipe, Phase: input.Update, X: -50, Y: 5})
		r.Gesture(input.Event{Kind: input.Gesture, Gesture: input.Swipe, Phase: input.Update, X: -40})
		r.Gesture(input.Event{Kind: input.Gesture, Gesture: input.Swipe, Phase: input.End})
	})
	a.trip()
	a.trip()
	if !slices.Equal(said, []string{"pinch begin", "pinch 1.5", "pinch end"}) {
		t.Error("the app heard", said)
	}
	r.do(func() {
		if !slices.ContainsFunc(reports, func(l link.Report) bool { return l.Key == "Swipe left" }) {
			t.Error("the logic heard", reports)
		}
	})
}

func TestSwiped(t *testing.T) {
	for _, c := range []struct {
		x, y float64
		want string
	}{{-90, 10, "Swipe left"}, {90, -10, "Swipe right"}, {5, -70, "Swipe up"}, {0, 80, "Swipe down"}, {30, 20, ""}} {
		if got := swiped(c.x, c.y); got != c.want {
			t.Errorf("%v, %v: %q, want %q", c.x, c.y, got, c.want)
		}
	}
}
