package layout

import "github.com/codemodify/codalinux/window-manager/internal/link"

func (l *Layout) press(p link.Press) {
	w := l.windows[p.Window]
	if w == nil {
		return
	}
	l.choice = nil
	l.activate(p.Window)
	switch {
	case p.On == "bar" && p.Twice:
		l.wish(link.Wish{Window: p.Window, What: "turn"})
	case p.On == "bar" && !w.Fullscreen:
		l.drag = &drag{id: p.Window, x: p.X, y: p.Y, from: l.rect(w), stuck: !w.loose()}
	case p.On == "edge" && p.Edge != 0 && !w.Maximized && !w.Fullscreen:
		from := l.rect(w)
		w.Normal, w.Side = from, 0
		l.drag = &drag{id: p.Window, edge: p.Edge, x: p.X, y: p.Y, from: from}
		w.Keep = 0
		if p.Edge&link.Left != 0 {
			w.Keep |= link.Right
		}
		if p.Edge&link.Top != 0 {
			w.Keep |= link.Bottom
		}
	}
}

func (l *Layout) move(x, y int) {
	d := l.drag
	if d == nil {
		return
	}
	w := l.windows[d.id]
	dx, dy := x-d.x, y-d.y
	if d.edge != 0 {
		l.resize(w, d, dx, dy)
		return
	}
	if d.stuck {
		if dx*dx+dy*dy < pull*pull {
			return
		}
		// It comes loose in its own size, under the same part of its title bar.
		n := w.Normal
		n.X, n.Y = x-(d.x-d.from.X)*n.W/max(d.from.W, 1), d.from.Y
		w.Maximized, w.Side, d.from, d.stuck = false, 0, n, false
		d.x, dx = x, 0
	}
	n := d.from
	n.X, n.Y = n.X+dx, n.Y+dy
	s := l.screen
	if near(n.X, s.X) {
		n.X = s.X
	} else if near(n.X+n.W, s.X+s.W) {
		n.X = s.X + s.W - n.W
	}
	if near(n.Y+n.H, s.Y+s.H) {
		n.Y = s.Y + s.H - n.H
	}
	w.Normal, w.Keep = l.reach(n), 0
	d.side, d.guided = l.target(x, y)
}

func near(a, b int) bool { return a-b < magnet && b-a < magnet }

// target is where a window goes that is let go with the pointer at x, y.
func (l *Layout) target(x, y int) (side int, ok bool) {
	s := l.screen
	x, y = x-s.X, y-s.Y
	switch {
	case x <= 1:
		side = link.Left
	case x >= s.W-2:
		side = link.Right
	case y <= 1:
		return -1, true
	default:
		return 0, false
	}
	if y < s.H/4 {
		side |= link.Top
	} else if y >= s.H-s.H/4 {
		side |= link.Bottom
	}
	return side, true
}

func (l *Layout) resize(w *window, d *drag, dx, dy int) {
	fit := func(size, least, floor, most int) int {
		size = max(size, least, floor)
		if most > 0 {
			size = min(size, max(most, least))
		}
		return size
	}
	n := d.from
	if d.edge&link.Left != 0 {
		n.W = fit(n.W-dx, w.is.LeastW, leastW, w.is.MostW)
		n.X = d.from.X + d.from.W - n.W
	} else if d.edge&link.Right != 0 {
		n.W = fit(n.W+dx, w.is.LeastW, leastW, w.is.MostW)
	}
	if d.edge&link.Top != 0 {
		n.H = fit(min(n.H-dy, d.from.Y+d.from.H-l.screen.Y), w.is.LeastH, leastH, w.is.MostH)
		n.Y = d.from.Y + d.from.H - n.H
	} else if d.edge&link.Bottom != 0 {
		n.H = fit(n.H+dy, w.is.LeastH, leastH, w.is.MostH)
	}
	w.Normal = l.reach(n)
}

func (l *Layout) drop() {
	d := l.drag
	l.drag = nil
	if d == nil {
		return
	}
	w := l.windows[d.id]
	if d.guided {
		if l.loosened(w, d); d.side < 0 {
			w.Maximized = true
		} else {
			w.Side = d.side
		}
	}
}

// loosened puts a window that was let go at an edge back to where it can be seen in full,
// for when it is loose again.
func (l *Layout) loosened(w *window, d *drag) {
	n, s := w.Normal, l.screen
	n.X = max(min(n.X, s.X+s.W-n.W), s.X)
	n.Y = max(min(n.Y, s.Y+s.H-n.H), s.Y)
	w.Normal = n
}
