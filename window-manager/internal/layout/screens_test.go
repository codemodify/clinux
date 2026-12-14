package layout

import (
	"testing"

	"github.com/codemodify/codalinux/window-manager/internal/link"
)

func (l *Layout) plug(s []link.Screen) link.Scene {
	return *l.Handle(link.Report{Screens: s}).Scene
}

func TestScreens(t *testing.T) {
	l := begin()
	l.plug(two)
	s := *l.Handle(link.Report{Opened: &link.Window{ID: 1, Place: link.Rect{W: 400, H: 300}}, At: &link.Point{X: 1100, Y: 200}}).Scene
	check(t, "where the pointer is", s.Windows[0].Rect, link.Rect{X: 1100, Y: 200, W: 400, H: 300})
	s = l.keys("Super+Up")
	check(t, "full size there", s.Windows[0].Rect, two[1].Area)
	s = l.keys("Super+Shift+Left")
	check(t, "carried", s.Windows[0].Rect, one[0].Area)
	s = l.keys("Super+Shift+Left")
	check(t, "there is none further left", s.Windows[0].Rect, one[0].Area)
	s = l.keys("Super+Down")
	check(t, "in the same part of the free room", s.Windows[0].Rect, link.Rect{X: 300, Y: 250, W: 400, H: 300})
	s = l.dragged("bar", 0, 400, 260, link.Point{X: 1200, Y: 300}, link.Point{X: 1599, Y: 350})
	check(t, "the right half of the second", s.Windows[0].Rect, link.Rect{X: 1300, Y: 100, W: 300, H: 500})
	s = *l.Handle(link.Report{Wish: &link.Wish{Window: 1, What: "fullscreen", On: true, Screen: "A"}}).Scene
	check(t, "all of the screen the app asked for", s.Windows[0].Rect, one[0].Area)
}

func TestUnplug(t *testing.T) {
	l := begin()
	l.plug(two)
	l.Handle(link.Report{Opened: &link.Window{ID: 1, Place: link.Rect{W: 400, H: 300}}, At: &link.Point{X: 1100, Y: 200}})
	there := l.opened(2, 1).Windows // its dialog
	s := l.plug(one)
	for _, w := range s.Windows {
		if !w.Image().In(one[0].Area.Image()) {
			t.Errorf("window %d is at %v", w.ID, w.Rect)
		}
	}
	s = l.plug(nil)
	check(t, "no screen at all changes nothing", len(s.Windows), 2)
	s = l.plug(two)
	check(t, "back again", s.Windows, there)
	// The screen now stands on the left, so that the first has moved.
	left := []link.Screen{{Name: "A", Area: link.Rect{X: 600, W: 1000, H: 800}}, {Name: "B", Area: link.Rect{W: 600, H: 500}}}
	s = l.plug(left)
	check(t, "it comes along", s.Windows[0].Rect, link.Rect{X: 100, Y: 100, W: 400, H: 300})
	// Moved by hand meanwhile: it stays.
	l.plug(one)
	s = l.dragged("bar", 0, 200, 200, link.Point{X: 300, Y: 200})
	moved := s.Windows[1].Rect
	s = l.plug(two)
	check(t, "where it was put", s.Windows[1].Rect, moved)
	check(t, "the other goes back", s.Windows[0].X >= 1000, true)
	l.keys("Super+Shift+Right")
	s = l.keys("Super+Shift+Right")
	check(t, "with its dialog", s.Windows[0].X >= 1000 && s.Windows[1].X >= 1000, true)
}
