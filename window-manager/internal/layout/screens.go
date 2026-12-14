package layout

import "github.com/codemodify/codalinux/window-manager/internal/link"

// away says where a window was before its screen was unplugged.
type away struct {
	Screen string
	Place  link.Rect // from the corner of that screen
}

// area is the screen with this name, or the first one.
func (l *Layout) area(name string) link.Rect {
	for _, s := range l.screens {
		if s.Name == name {
			return s.Area
		}
	}
	if len(l.screens) == 0 {
		return link.Rect{}
	}
	return l.screens[0].Area
}

// full is the same with the part that the panel has.
func (l *Layout) full(name string) link.Rect {
	for _, s := range l.screens {
		if s.Name == name && s.Full != (link.Rect{}) {
			return s.Full
		}
	}
	return l.area(name)
}

func (l *Layout) has(name string) bool {
	for _, s := range l.screens {
		if s.Name == name {
			return true
		}
	}
	return false
}

// far is how far a point is outside a screen, squared.
func far(a link.Rect, x, y int) int {
	dx := max(a.X-x, 0, x-(a.X+a.W-1))
	dy := max(a.Y-y, 0, y-(a.Y+a.H-1))
	return dx*dx + dy*dy
}

// screenAt is the screen at a point, or the nearest one.
func (l *Layout) screenAt(x, y int) link.Screen {
	var best link.Screen
	for i, s := range l.screens {
		if i == 0 || far(s.Area, x, y) < far(best.Area, x, y) {
			best = s
		}
	}
	return best
}

// screenOf is the screen that has most of a window, or the nearest one.
func (l *Layout) screenOf(r link.Rect) link.Screen {
	var best link.Screen
	most := 0
	for _, s := range l.screens {
		if o := s.Area.Image().Intersect(r.Image()); o.Dx()*o.Dy() > most {
			best, most = s, o.Dx()*o.Dy()
		}
	}
	if most == 0 {
		return l.screenAt(r.X+r.W/2, r.Y+r.H/2)
	}
	return best
}

// settle notes which screen a loose window is on now.
func (l *Layout) settle(w *window) {
	if w.loose() {
		w.Screen = l.screenOf(w.Normal).Name
	}
}

// inside moves a rectangle into a screen, and makes it smaller if it must be.
func inside(r, s link.Rect) link.Rect {
	r.W, r.H = min(r.W, s.W), min(r.H, s.H)
	r.X = max(min(r.X, s.X+s.W-r.W), s.X)
	r.Y = max(min(r.Y, s.Y+s.H-r.H), s.Y)
	return r
}

// rescreen takes up that screens were plugged in, unplugged or set up anew. Windows stay
// where they are on their screen. Those of a screen that is gone come to another one, and
// go back when it is there again.
func (l *Layout) rescreen(now []link.Screen) {
	if len(now) == 0 {
		return // it will be back
	}
	before := l.screens
	corner := func(list []link.Screen, name string) (link.Rect, bool) {
		for _, s := range list {
			if s.Name == name {
				return s.Area, true
			}
		}
		return link.Rect{}, false
	}
	l.screens, l.drag = append([]link.Screen(nil), now...), nil
	for _, w := range l.windows {
		if w.Away != nil {
			if s, ok := corner(now, w.Away.Screen); ok {
				w.Normal, w.Screen = w.Away.Place, w.Away.Screen
				w.Normal.X, w.Normal.Y = w.Normal.X+s.X, w.Normal.Y+s.Y
				w.Normal, w.Away = inside(w.Normal, s), nil
				continue
			}
		}
		old, known := corner(before, w.Screen)
		if !known {
			old = l.area(w.Screen)
		}
		rel := w.Normal
		rel.X, rel.Y = rel.X-old.X, rel.Y-old.Y
		s, ok := corner(now, w.Screen)
		if !ok {
			if w.Away == nil && known {
				w.Away = &away{w.Screen, rel}
			}
			w.Screen, s = now[0].Name, now[0].Area
		}
		rel.X, rel.Y = rel.X+s.X, rel.Y+s.Y
		if !ok || s.W < old.W || s.H < old.H {
			rel = inside(rel, s)
		}
		w.Normal = l.reach(rel)
	}
}

// carry puts the window with the keyboard on the next screen in a direction. It keeps its
// place and its state there.
func (l *Layout) carry(dx, dy int) {
	w := l.windows[l.focus]
	if w == nil {
		return
	}
	from := l.area(w.Screen)
	x, y := from.X+from.W/2, from.Y+from.H/2
	var to link.Screen
	best := 0
	for _, s := range l.screens {
		a := s.Area
		along, across := (a.X+a.W/2-x)*dx+(a.Y+a.H/2-y)*dy, (a.X+a.W/2-x)*dy+(a.Y+a.H/2-y)*dx
		if along <= 0 || s.Name == w.Screen {
			continue
		}
		if n := along*along + 4*across*across; best == 0 || n < best {
			to, best = s, n
		}
	}
	if best == 0 {
		return
	}
	a := to.Area
	// The same share of the free room on each side.
	share := func(at, size, from, room, to, next int) int {
		if room <= size {
			return to
		}
		return to + (at-from)*max(next-size, 0)/(room-size)
	}
	n := w.Normal
	n.X, n.Y = share(n.X, n.W, from.X, from.W, a.X, a.W), share(n.Y, n.H, from.Y, from.H, a.Y, a.H)
	n = inside(n, a)
	dx, dy = n.X-w.Normal.X, n.Y-w.Normal.Y
	for id, o := range l.windows { // its dialogs come along
		for p := id; p != 0 && l.windows[p] != nil; p = l.windows[p].is.Parent {
			if l.windows[p] == w && o != w {
				o.Normal.X, o.Normal.Y = o.Normal.X+dx, o.Normal.Y+dy
				o.Normal, o.Screen, o.Away = inside(o.Normal, a), to.Name, nil
				break
			}
		}
	}
	w.Normal, w.Screen, w.Away = n, to.Name, nil
}
