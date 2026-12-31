package apps

import (
	"fmt"
	"strings"
)

// describe says what a window is and where, for logs.
func (w *Window) describe() string {
	size := w.sent
	if w.surface != nil {
		size = w.geometry.Size()
	}
	return fmt.Sprintf("%d %q of %q, %dx%d at %d,%d, visible %v, maximized %v", w.id, w.Title, w.App, size.X, size.Y, w.place.X, w.place.Y, w.visible, w.maximized)
}

// Overview says what is on the screens, for logs.
func (d *Desk) Overview() string {
	var b strings.Builder
	for _, s := range d.screens {
		fmt.Fprintf(&b, "screen %s %dx%d at %d,%d scale %.2f; ", s.Name, s.Pixels.X, s.Pixels.Y, s.Place.X, s.Place.Y, s.Scale)
	}
	fmt.Fprintf(&b, "%d windows", len(d.windows))
	for _, w := range d.windows {
		b.WriteString("; " + w.describe())
	}
	return b.String()
}

func (d *Desk) trace(format string, a ...any) {
	if d.Trace != nil {
		d.Trace(fmt.Sprintf(format, a...))
	}
}
