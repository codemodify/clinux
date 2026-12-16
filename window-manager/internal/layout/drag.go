package layout

import (
	"slices"

	"github.com/codemodify/codalinux/window-manager/internal/link"
)

func (l *Layout) press(p link.Press) {
	w := l.windows[p.Window]
	if w == nil {
		return
	}
	l.choice = nil
	l.activate(p.Window)
	if root := l.root(w); root == w && l.takesPart(w) && !w.Maximized && p.On != "window" {
		l.pressTile(w, p)
		return
	}
	switch {
	case p.On == "bar" && p.Twice:
		l.wish(link.Wish{Window: p.Window, What: "turn"})
	case p.On == "bar" && !w.Fullscreen:
		l.drag = &drag{id: p.Window, x: p.X, y: p.Y, from: l.rect(w), stuck: !w.loose()}
	case p.On == "edge" && p.Edge != 0 && !w.Maximized && !w.Fullscreen:
		from := l.rect(w)
		w.Fixed = false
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

// pressTile begins to drag a tile, or the edge between tiles.
func (l *Layout) pressTile(w *window, p link.Press) {
	l.reveal() // it has the keyboard now, so the strip shows it
	from := l.reach(l.rect(w))
	d := &drag{id: p.Window, x: p.X, y: p.Y, from: from, now: from}
	switch {
	case p.On == "bar" && p.Twice:
		w.Float = true // out of the tiles, where it was
		w.Normal = l.reach(from)
		return
	case p.On == "bar":
		d.tile = true
	case l.modes[w.Space] == "strip" && p.Edge&(link.Left|link.Right) != 0:
		d.width, d.edge = true, p.Edge
	case l.modes[w.Space] == "tile":
		// The edge between the two halves of the screen, when it is split across.
		t := l.trees[scrollKey(w.Space, w.Screen)]
		if t == nil || !t.across || len(t.kids) != 2 {
			return
		}
		first := slices.Contains(t.kids[0].leaves(), l.slot(w))
		if !(first && p.Edge&link.Right != 0 || !first && p.Edge&link.Left != 0) {
			return
		}
		d.ratio, d.edge = true, p.Edge
	default:
		return
	}
	l.drag = d
}

// moveTile follows the pointer while a tile or the edge of one is dragged.
func (l *Layout) moveTile(w *window, d *drag, x, y int) {
	a := l.area(w.Screen)
	switch {
	case d.tile:
		d.now = d.from
		d.now.X, d.now.Y = d.from.X+x-d.x, d.from.Y+y-d.y
		d.now = l.reach(d.now)
		d.swap, d.onto, d.over = 0, 0, l.screenAt(x, y)
		for _, o := range l.members(w.Space, d.over.Name) {
			if r := l.rect(o); o != w && x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H {
				d.swap = o.is.ID
				if l.modes[w.Space] == "tile" {
					d.onto = dropSide(r, x, y)
				}
			}
		}
	case d.ratio:
		l.ratio[w.Space] = min(max((x-a.X)*100/max(a.W, 1), 20), 80)
	case d.width:
		size := x - d.from.X
		if d.edge&link.Left != 0 {
			size = d.from.X + d.from.W - x
		}
		w.Width = min(max((size+2*gap)*100/max(a.W, 1), 15), 100)
	}
}

func (l *Layout) move(x, y int, zones bool) {
	d := l.drag
	if d == nil {
		return
	}
	w := l.windows[d.id]
	if d.tile || d.ratio || d.width {
		l.moveTile(w, d, x, y)
		return
	}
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
	s := l.screenOf(n).Area
	if near(n.X, s.X) {
		n.X = s.X
	} else if near(n.X+n.W, s.X+s.W) {
		n.X = s.X + s.W - n.W
	}
	if near(n.Y+n.H, s.Y+s.H) {
		n.Y = s.Y + s.H - n.H
	}
	w.Normal, w.Keep, w.Away = l.reach(n), 0, nil
	l.settle(w)
	d.over = l.screenAt(x, y)
	d.side, d.guided = target(d.over.Area, x, y)
	d.zone = nil
	if zones {
		z := zoneAt(l.room(w.Space, d.over.Name), x, y)
		d.zone, d.guided = &z, false
	}
}

func near(a, b int) bool { return a-b < magnet && b-a < magnet }

// target is where on screen s a window goes that is let go with the pointer at x, y.
func target(s link.Rect, x, y int) (side int, ok bool) {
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
		n.H = fit(min(n.H-dy, d.from.Y+d.from.H-l.area(w.Screen).Y), w.is.LeastH, leastH, w.is.MostH)
		n.Y = d.from.Y + d.from.H - n.H
	} else if d.edge&link.Bottom != 0 {
		n.H = fit(n.H+dy, w.is.LeastH, leastH, w.is.MostH)
	}
	w.Normal, w.Away = l.reach(n), nil
	l.settle(w)
}

func (l *Layout) drop() {
	d := l.drag
	l.drag = nil
	if d == nil {
		return
	}
	w := l.windows[d.id]
	switch {
	case d.tile && d.swap != 0 && d.onto != 0 && l.windows[d.swap] != nil:
		// Beside the tile it was let go over, in half of that one's room.
		o := l.windows[d.swap]
		from := scrollKey(w.Space, w.Screen)
		if t := l.trees[from]; t != nil {
			if t = t.without(l.slot(w)); t == nil {
				delete(l.trees, from)
			} else {
				l.trees[from] = t
			}
		}
		w.Screen = o.Screen
		key := scrollKey(o.Space, o.Screen)
		l.tree(o.Space, o.Screen, slices.DeleteFunc(l.members(o.Space, o.Screen), func(x *window) bool { return x == w }))
		l.trees[key] = l.trees[key].beside(l.slot(w), l.slot(o), d.onto)
	case d.tile && d.swap != 0 && l.windows[d.swap] != nil:
		l.swap(w, l.windows[d.swap])
		w.Screen = l.windows[d.swap].Screen
	case d.tile && d.over.Name != "" && d.over.Name != w.Screen:
		w.Screen = d.over.Name // the last on that screen
		l.line = append(slices.DeleteFunc(l.line, func(id uint32) bool { return id == l.slot(w) }), l.slot(w))
	case d.zone != nil:
		w.Normal, w.Screen, w.Side, w.Maximized, w.Keep = *d.zone, d.over.Name, 0, false, 0
	}
	if d.guided {
		w.Normal, w.Screen = inside(w.Normal, d.over.Area), d.over.Name
		if d.side < 0 {
			w.Maximized = true
		} else {
			w.Side = d.side
		}
	}
}
