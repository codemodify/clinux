package layout

import (
	"cmp"
	"math"
	"slices"
	"strconv"

	"github.com/codemodify/clinux/window-manager/internal/link"
)

// The ways a workspace can be arranged, in the order Super+T goes through them.
var modes = []string{"", "tile", "strip", "stages"}

// setArrange is how workspaces arrange their windows at first: those still arranged the
// way that was first before change with it.
func (l *Layout) setArrange(mode string) {
	if !slices.Contains(modes, mode) {
		mode = ""
	}
	for i := range l.modes {
		if l.modes[i] == l.arrange {
			l.modes[i] = mode
		}
	}
	l.arrange = mode
}

const (
	gap       = 8   // between tiles, and around them
	railWidth = 220 // the side of the screen where the stages wait
	cardGap   = 20
)

// ratios are what the large tile can have, and widths what a window in a strip can.
var (
	ratios = []int{55, 66, 40, 50}
	widths = []int{50, 66, 100, 33}
)

func (l *Layout) arranged(space int) bool {
	return l.modes[space] == "tile" || l.modes[space] == "strip"
}

// slot is a window's place in the line: tabs have the place of their first.
func (l *Layout) slot(w *window) uint32 {
	if w.Group != 0 && l.windows[w.Group] != nil {
		return w.Group
	}
	return w.is.ID
}

// takesPart says whether a window is one of the tiles, or one of the strip.
func (l *Layout) takesPart(w *window) bool {
	if !l.arranged(w.Space) || l.parent(w) != nil || w.Sticky || w.Float || w.Fullscreen || w.Minimized {
		return false
	}
	g := l.windows[w.Group]
	return g == nil || g.Front == w.is.ID
}

// tile is where an arranged window goes.
type tile struct {
	link.Rect
	clip *link.Rect
	out  bool // all of it is past the edge of the screen
}

// members are the tiles of a workspace on a screen, in their order.
func (l *Layout) members(space int, screen string) []*window {
	var out []*window
	for _, w := range l.windows {
		if w.Space == space && w.Screen == screen && l.takesPart(w) {
			out = append(out, w)
		}
	}
	slices.SortFunc(out, func(a, b *window) int {
		return cmp.Or(cmp.Compare(slices.Index(l.line, l.slot(a)), slices.Index(l.line, l.slot(b))), cmp.Compare(a.is.ID, b.is.ID))
	})
	return out
}

// tiles says where every arranged window goes.
func (l *Layout) tiles() map[uint32]tile {
	out := map[uint32]tile{}
	for space := range spaces {
		if !l.arranged(space) {
			continue
		}
		for _, s := range l.screens {
			ws := l.members(space, s.Name)
			if len(ws) == 0 {
				continue
			}
			if l.modes[space] == "tile" {
				t := l.tree(space, s.Name, ws)
				ratio := 0
				if t.across && len(t.kids) == 2 {
					ratio = l.ratioOf(space)
				}
				rooms := map[uint32]link.Rect{}
				a := s.Area
				t.place(link.Rect{X: a.X + gap, Y: a.Y + gap, W: a.W - 2*gap, H: a.H - 2*gap}, ratio, rooms)
				for _, w := range ws {
					out[w.is.ID] = tile{Rect: rooms[l.slot(w)]}
				}
				continue
			}
			xs, ws2, _ := l.columns(space, s.Name)
			clip, a := s.Area, s.Area
			shift := l.scroll[scrollKey(space, s.Name)]
			for i, w := range ws {
				r := link.Rect{X: a.X + xs[i] - shift, Y: a.Y + gap, W: ws2[i], H: a.H - 2*gap}
				out[w.is.ID] = tile{Rect: r, clip: &clip, out: r.X+r.W <= a.X || r.X >= a.X+a.W}
			}
		}
	}
	return out
}

func (l *Layout) ratioOf(space int) int {
	if l.ratio[space] == 0 {
		return ratios[0]
	}
	return l.ratio[space]
}

// tileOut puts n windows in an area: one large on the left, the others above each other
// beside it.
func tileOut(a link.Rect, n, ratio int) []link.Rect {
	if n == 1 {
		return []link.Rect{{X: a.X + gap, Y: a.Y + gap, W: a.W - 2*gap, H: a.H - 2*gap}}
	}
	large := (a.W - 3*gap) * ratio / 100
	out := []link.Rect{{X: a.X + gap, Y: a.Y + gap, W: large, H: a.H - 2*gap}}
	k := n - 1
	h, x, y := (a.H-gap*(k+1))/k, a.X+2*gap+large, a.Y+gap
	for i := range k {
		r := link.Rect{X: x, Y: y, W: a.X + a.W - gap - x, H: h}
		if i == k-1 {
			r.H = a.Y + a.H - gap - y
		}
		out = append(out, r)
		y += h + gap
	}
	return out
}

func scrollKey(space int, screen string) string { return strconv.Itoa(space) + " " + screen }

// columns are where the windows of a strip begin and how wide they are, from the start of
// the strip, and how long all of it is.
func (l *Layout) columns(space int, screen string) (xs, ws []int, total int) {
	a := l.area(screen)
	x := gap
	for _, w := range l.members(space, screen) {
		width := w.Width
		if width == 0 {
			width = widths[0]
		}
		n := max((a.W-gap)*width/100-gap, leastW)
		xs, ws = append(xs, x), append(ws, n)
		x += n + gap
	}
	return xs, ws, x
}

// reveal moves the strip so that the window with the keyboard is seen whole.
func (l *Layout) reveal() {
	for space := range spaces {
		if l.modes[space] != "strip" {
			continue
		}
		for _, s := range l.screens {
			k := scrollKey(space, s.Name)
			xs, ws, total := l.columns(space, s.Name)
			shift := l.scroll[k]
			if f := l.windows[l.focus]; f != nil {
				f = l.root(f)
				for i, w := range l.members(space, s.Name) {
					if w == f {
						shift = min(shift, xs[i]-gap)
						shift = max(shift, xs[i]+ws[i]+gap-s.Area.W)
					}
				}
			}
			shift = max(min(shift, total-s.Area.W), 0)
			if shift == 0 {
				delete(l.scroll, k)
			} else {
				l.scroll[k] = shift
			}
		}
	}
}

// room is where windows go on a screen: not where the stages wait.
func (l *Layout) room(space int, screen string) link.Rect {
	a := l.area(screen)
	if l.modes[space] == "stages" && a.W > 3*railWidth {
		a.X, a.W = a.X+railWidth, a.W-railWidth
	}
	return a
}

// cards are the stages that are not in front, at the side of the screen, the last used
// first.
func (l *Layout) cards() []link.Stage {
	if l.modes[l.space] != "stages" {
		return nil
	}
	var order []int
	where := map[int]string{}
	for _, id := range l.recent {
		w := l.windows[id]
		if r := l.root(w); w.Space == l.space && !r.Sticky && r.Stage != l.stage[l.space] && !slices.Contains(order, r.Stage) {
			order = append(order, r.Stage)
			where[r.Stage] = r.Screen
		}
	}
	var out []link.Stage
	y := map[string]int{}
	for _, stage := range order {
		a := l.area(where[stage])
		if a.W <= 3*railWidth {
			continue
		}
		w := railWidth - 2*cardGap
		h := w * a.H / max(a.W, 1)
		top := a.Y + cardGap + y[where[stage]]
		if top+h > a.Y+a.H {
			continue
		}
		y[where[stage]] += h + cardGap
		card := link.Stage{Rect: link.Rect{X: a.X + cardGap, Y: top, W: w, H: h}}
		for _, id := range l.order {
			w := l.windows[id]
			if w.Space == l.space && l.parent(w) == nil && w.Stage == stage && !w.Minimized && (w.Group == 0 || l.windows[w.Group].Front == id) {
				card.Windows = append(card.Windows, id)
			}
		}
		if len(card.Windows) > 0 {
			out = append(out, card)
		}
	}
	return out
}

// keepStage brings another stage to the front when the one in front has no window left.
// It is true when it did.
func (l *Layout) keepStage() bool {
	if l.modes[l.space] != "stages" {
		return false
	}
	for _, w := range l.windows {
		if r := l.root(w); w.Space == l.space && !r.Sticky && r.Stage == l.stage[l.space] && !w.Minimized {
			return false
		}
	}
	for _, id := range l.recent {
		if w := l.windows[id]; w.Space == l.space && !w.Minimized {
			l.stage[l.space] = l.root(w).Stage
			return true
		}
	}
	return false
}

// mode arranges the workspace in the next way.
func (l *Layout) mode(a *link.Answer) {
	i := slices.Index(modes, l.modes[l.space])
	next := modes[(i+1)%len(modes)]
	l.modes[l.space] = next
	if next == "stages" {
		if f := l.windows[l.focus]; f != nil {
			l.stage[l.space] = l.root(f).Stage
		}
	}
	name := next
	if name == "" {
		name = "stack"
	}
	a.Shell = append(a.Shell, "show arrangement "+name)
}

// wider gives the large tile, or the window in a strip, the next size.
func (l *Layout) wider() {
	switch l.modes[l.space] {
	case "tile":
		i := slices.Index(ratios, l.ratioOf(l.space))
		l.ratio[l.space] = ratios[(i+1)%len(ratios)]
	case "strip":
		if w := l.windows[l.focus]; w != nil {
			w = l.root(w)
			now := w.Width
			if now == 0 {
				now = widths[0]
			}
			w.Width = widths[(slices.Index(widths, now)+1)%len(widths)]
			if w.Width == widths[0] {
				w.Width = 0
			}
		}
	}
}

// float takes the window with the keyboard out of the tiles, or puts it back.
func (l *Layout) float() {
	if w := l.windows[l.focus]; w != nil {
		w = l.root(w)
		w.Float = !w.Float
	}
}

// toward is the window nearest to the one with the keyboard in a direction, among those
// that are seen.
func (l *Layout) toward(dx, dy int) *window {
	f := l.windows[l.focus]
	if f == nil {
		return nil
	}
	f = l.root(f)
	var list []link.Rect
	var ws []*window
	for _, id := range l.order {
		w := l.windows[id]
		if w != f && l.parent(w) == nil && l.visible(w) {
			list, ws = append(list, l.rect(w)), append(ws, w)
		}
	}
	if i := nearest(l.rect(f), list, dx, dy); i >= 0 {
		return ws[i]
	}
	return nil
}

// nearest is the rectangle nearest to one in a direction, or -1.
func nearest(from link.Rect, list []link.Rect, dx, dy int) int {
	cx, cy := from.X+from.W/2, from.Y+from.H/2
	best, at := math.MaxInt, -1
	for i, r := range list {
		ox, oy := r.X+r.W/2-cx, r.Y+r.H/2-cy
		along, across := ox*dx+oy*dy, ox*dy+oy*dx
		if along <= 0 {
			continue
		}
		if n := along + 2*max(across, -across); n < best {
			best, at = n, i
		}
	}
	return at
}

// look gives the keyboard to the window in a direction. Where there is none it is false.
func (l *Layout) look(dx, dy int) bool {
	if w := l.toward(dx, dy); w != nil {
		l.activate(w.is.ID)
		return true
	}
	return false
}

// trade has the window with the keyboard change places with the next one in a direction.
func (l *Layout) trade(dx, dy int) {
	f, w := l.windows[l.focus], l.toward(dx, dy)
	if f == nil || w == nil || !l.takesPart(l.root(f)) || !l.takesPart(w) {
		return
	}
	l.swap(l.root(f), w)
}

func (l *Layout) swap(a, b *window) {
	i, j := slices.Index(l.line, l.slot(a)), slices.Index(l.line, l.slot(b))
	if i >= 0 && j >= 0 {
		l.line[i], l.line[j] = l.line[j], l.line[i]
	}
	for _, t := range l.trees {
		t.trade(l.slot(a), l.slot(b))
	}
}

// Tabs.

// tidy mends tabs that name windows that are gone.
func (l *Layout) tidy() {
	for id, w := range l.windows {
		if g := l.windows[w.Group]; w.Group != 0 && (g == nil || !slices.Contains(g.Tabs, id)) {
			w.Group = 0
		}
	}
	for id, w := range l.windows {
		if w.Group != id {
			w.Tabs, w.Front = nil, 0
			continue
		}
		w.Tabs = slices.DeleteFunc(w.Tabs, func(t uint32) bool { return l.windows[t] == nil || l.windows[t].Group != id })
		if len(w.Tabs) < 2 {
			for _, t := range w.Tabs {
				l.windows[t].Group = 0
			}
			w.Group, w.Tabs, w.Front = 0, nil, 0
		} else if !slices.Contains(w.Tabs, w.Front) {
			w.Front = w.Tabs[0]
		}
	}
}

// join puts the window with the keyboard as a tab into the frame of the window used before
// it.
func (l *Layout) join() {
	f := l.windows[l.focus]
	if f == nil {
		return
	}
	f = l.root(f)
	var to *window
	for _, id := range l.recent {
		w := l.windows[id]
		if w != f && l.parent(w) == nil && l.visible(w) && (f.Group == 0 || w.Group != f.Group) {
			to = w
			break
		}
	}
	if to == nil {
		return
	}
	l.part(f)
	lead := to
	if g := l.windows[to.Group]; g != nil {
		lead = g
	} else {
		to.Group, to.Tabs, to.Front = to.is.ID, []uint32{to.is.ID}, to.is.ID
	}
	f.Group = lead.is.ID
	lead.Tabs = append(lead.Tabs, f.is.ID)
	l.line = slices.DeleteFunc(l.line, func(id uint32) bool { return id == f.is.ID })
	l.show(lead, f)
}

// show brings a tab to the front of its frame, where the one before was.
func (l *Layout) show(lead, to *window) {
	if from := l.windows[lead.Front]; from != nil && from != to {
		to.Normal, to.Maximized, to.Side, to.Screen, to.Space = from.Normal, from.Maximized, from.Side, from.Screen, from.Space
		to.Stage, to.Minimized, to.Float, to.Sticky, to.Above, to.Width = from.Stage, from.Minimized, from.Float, from.Sticky, from.Above, from.Width
	}
	lead.Front = to.is.ID
}

// part takes a window out of its tabs.
func (l *Layout) part(w *window) {
	lead := l.windows[w.Group]
	if lead == nil {
		return
	}
	id := w.is.ID
	i := slices.Index(lead.Tabs, id)
	tabs := slices.DeleteFunc(slices.Clone(lead.Tabs), func(t uint32) bool { return t == id })
	w.Group, w.Tabs, w.Front = 0, nil, 0
	if len(tabs) == 0 {
		return
	}
	next := lead
	if lead == w { // another one leads, in its place in the line
		next = l.windows[tabs[0]]
		if j := slices.Index(l.line, id); j >= 0 {
			l.line[j] = next.is.ID
		}
		for _, t := range tabs {
			l.windows[t].Group = next.is.ID
		}
		next.Front = lead.Front
	} else {
		l.line = slices.Insert(l.line, min(slices.Index(l.line, lead.is.ID)+1, len(l.line)), id)
	}
	next.Tabs = tabs
	if next.Front == id || next.Front == 0 {
		next.Front = 0
		show := l.windows[tabs[min(max(i-1, 0), len(tabs)-1)]]
		next.Front = show.is.ID
		show.Normal, show.Maximized, show.Side, show.Screen, show.Space = w.Normal, w.Maximized, w.Side, w.Screen, w.Space
		show.Stage, show.Minimized, show.Float, show.Sticky, show.Above, show.Width = w.Stage, w.Minimized, w.Float, w.Sticky, w.Above, w.Width
	}
	if len(tabs) == 1 {
		next.Group, next.Tabs, next.Front = 0, nil, 0
	}
}

// leave takes the window with the keyboard out of its tabs, to a place of its own.
func (l *Layout) leaveTabs() {
	f := l.windows[l.focus]
	if f == nil {
		return
	}
	f = l.root(f)
	if f.Group == 0 {
		return
	}
	l.part(f)
	f.Normal.X, f.Normal.Y = f.Normal.X+barHeight, f.Normal.Y+barHeight
	f.Normal = l.reach(f.Normal)
	l.activate(f.is.ID)
}

// flip shows the next tab, or the one before.
func (l *Layout) flip(step int) {
	f := l.windows[l.focus]
	if f == nil {
		return
	}
	lead := l.windows[l.root(f).Group]
	if lead == nil {
		return
	}
	n := len(lead.Tabs)
	i := slices.Index(lead.Tabs, lead.Front)
	l.activate(lead.Tabs[((i+step)%n+n)%n])
}

// Stages.

// joinStage puts the window with the keyboard into the stage used before.
func (l *Layout) joinStage() {
	f := l.windows[l.focus]
	if f == nil || l.modes[l.space] != "stages" {
		return
	}
	f = l.root(f)
	for _, id := range l.recent {
		if w := l.root(l.windows[id]); w.Space == l.space && w.Stage != f.Stage && !w.Sticky {
			l.restage(f, w.Stage)
			return
		}
	}
}

// leaveStage gives the window with the keyboard a stage of its own.
func (l *Layout) leaveStage() {
	f := l.windows[l.focus]
	if f == nil || l.modes[l.space] != "stages" {
		return
	}
	l.stages++
	l.restage(l.root(f), l.stages)
}

func (l *Layout) restage(w *window, stage int) {
	w.Stage = stage
	if g := l.windows[w.Group]; g != nil {
		for _, t := range g.Tabs {
			l.windows[t].Stage = stage
		}
	}
	l.stage[l.space] = stage
}

// Sticking.

func (l *Layout) stick() {
	if w := l.windows[l.focus]; w != nil {
		w = l.root(w)
		w.Sticky = !w.Sticky
		w.Space = l.space
		l.sameForTabs(w)
	}
}

func (l *Layout) keepAbove() {
	if w := l.windows[l.focus]; w != nil {
		w = l.root(w)
		w.Above = !w.Above
		l.sameForTabs(w)
	}
}

func (l *Layout) sameForTabs(w *window) {
	if g := l.windows[w.Group]; g != nil {
		for _, t := range g.Tabs {
			l.windows[t].Sticky, l.windows[t].Above = w.Sticky, w.Above
		}
	}
}

// Zones.

// zoneAt is the zone of a screen at a point: a third of it, or two thirds near where two
// meet.
func zoneAt(a link.Rect, x, y int) link.Rect {
	along, size, from := x-a.X, a.W, a.X
	if a.H > a.W { // a screen turned on its side is cut across
		along, size, from = y-a.Y, a.H, a.Y
	}
	third, near := size/3, size/12
	i := min(max(along/max(third, 1), 0), 2)
	first, last := i, i
	if rest := along - i*third; rest < near && i > 0 {
		first = i - 1
	} else if rest > third-near && i < 2 {
		last = i + 1
	}
	begin, end := from+first*third, from+(last+1)*third
	if last == 2 {
		end = from + size
	}
	if a.H > a.W {
		return link.Rect{X: a.X, Y: begin, W: a.W, H: end - begin}
	}
	return link.Rect{X: begin, Y: a.Y, W: end - begin, H: a.H}
}

// The overview.

// cells are where the windows of the workspace are shown in the overview: side by side on
// their screen, in the order they are seen from left to right.
func (l *Layout) cells() []link.Cell {
	var out []link.Cell
	for _, s := range l.screens {
		var ws []*window
		for _, id := range l.order {
			w := l.windows[id]
			if l.parent(w) != nil || w.Screen != s.Name && len(l.screens) > 1 {
				continue
			}
			if g := l.windows[w.Group]; g != nil && g.Front != id || !l.matches(w) {
				continue
			}
			if r := l.root(w); r.Sticky || w.Space == l.space {
				ws = append(ws, w)
			}
		}
		if len(ws) == 0 {
			continue
		}
		if l.piled {
			out = append(out, l.inDepth(s, ws, len(out))...)
			continue
		}
		slices.SortStableFunc(ws, func(a, b *window) int {
			ra, rb := l.rect(a), l.rect(b)
			return cmp.Compare(ra.X+ra.W/2, rb.X+rb.W/2)
		})
		const margin, between, words = 48, 24, 30
		a := s.Area
		a = link.Rect{X: a.X + margin, Y: a.Y + margin, W: a.W - 2*margin, H: a.H - 2*margin}
		n := len(ws)
		across := max(int(math.Ceil(math.Sqrt(float64(n)*float64(a.W)/float64(max(a.H, 1))*.5))), 1)
		across = min(across, n)
		down := (n + across - 1) / across
		cw, ch := (a.W-between*(across-1))/across, (a.H-between*(down-1))/down
		for i, w := range ws {
			row, col := i/across, i%across
			inRow := min(across, n-row*across)
			left := a.X + (a.W-(inRow*cw+(inRow-1)*between))/2 + col*(cw+between)
			top := a.Y + (a.H-(down*ch+(down-1)*between))/2 + row*(ch+between)
			r := l.rect(w)
			k := min(float64(cw)/float64(max(r.W, 1)), float64(ch-words)/float64(max(r.H, 1)), 1)
			sw, sh := int(float64(r.W)*k), int(float64(r.H)*k)
			out = append(out, link.Cell{ID: w.is.ID, Rect: link.Rect{X: left + (cw-sw)/2, Y: top + (ch-words-sh)/2, W: sw, H: sh}})
		}
	}
	return out
}

// inDepth places the windows of a screen one behind the other, in the order they are
// stacked. The window chosen in the overview is in front; those after it go further back, up
// and to the right, each smaller than the one before, and those before it come after them.
// first is the number of the first of them among all cells.
func (l *Layout) inDepth(s link.Screen, ws []*window, first int) []link.Cell {
	slices.Reverse(ws) // l.order is from the bottom up
	n, chosen := len(ws), 0
	if l.seen >= first && l.seen < first+len(ws) {
		chosen = l.seen - first
	}
	a := s.Area
	room := link.Rect{X: a.X + a.W/16, Y: a.Y + a.H*38/100, W: a.W / 2, H: a.H * 48 / 100}
	step := min(.12, .4/float64(max(n-1, 1))) // so that the last one is still on the screen
	out := make([]link.Cell, n)
	for i, w := range ws {
		back := float64((i - chosen + n) % n)
		// All as high as each other, so that each one shows above the one before it.
		r := l.rect(w)
		k := math.Pow(.85, back)
		fit := min(float64(room.H)/float64(max(r.H, 1)), float64(room.W)*1.3/float64(max(r.W, 1))) * k
		cw, ch := int(float64(r.W)*fit), int(float64(r.H)*fit)
		left := room.X + int(float64(a.W)*step*back)
		bottom := room.Y + room.H - int(float64(a.H)*step*.8*back)
		out[i] = link.Cell{ID: w.is.ID, Rect: link.Rect{X: left, Y: bottom - ch, W: cw, H: ch}}
	}
	return out
}

// toggleOverview shows the overview, beginning with the window that has the keyboard, or
// hides it.
func (l *Layout) toggleOverview() { l.showAll(false) }

// toggleDepth shows the overview with the windows one behind the other, or hides it.
func (l *Layout) toggleDepth() { l.showAll(true) }

func (l *Layout) showAll(piled bool) {
	l.overview, l.choice, l.drag, l.search, l.oneApp, l.piled = !l.overview, nil, nil, "", "", piled
	if !l.overview {
		l.piled = false
		return
	}
	l.seen = 0
	f := l.windows[l.focus]
	for i, c := range l.cells() {
		if f != nil && c.ID == l.root(f).is.ID {
			l.seen = i
		}
	}
}

// inOverview takes a key while the overview is shown. It is false for one that does
// something else.
func (l *Layout) inOverview(name string) bool {
	cells := l.cells()
	move := func(dx, dy int) {
		if l.seen >= len(cells) {
			return
		}
		if l.piled { // further back, or nearer
			l.seen = (l.seen + dx + dy + len(cells)) % len(cells)
			return
		}
		list := make([]link.Rect, len(cells))
		for i, c := range cells {
			list[i] = c.Rect
		}
		if i := nearest(cells[l.seen].Rect, list, dx, dy); i >= 0 {
			l.seen = i
		}
	}
	switch name {
	case "Escape":
		l.overview = false
	case "Return", "KP_Enter":
		l.overview = false
		if l.seen < len(cells) {
			l.activate(cells[l.seen].ID)
		}
	case "Left":
		move(-1, 0)
	case "Right":
		move(1, 0)
	case "Up":
		move(0, -1)
	case "Down":
		move(0, 1)
	case "Tab":
		l.seen = (l.seen + 1) % max(len(cells), 1)
	case "Shift+Tab":
		l.seen = (l.seen + len(cells) - 1) % max(len(cells), 1)
	default:
		return false
	}
	return true
}
