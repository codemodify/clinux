package layout

import (
	"slices"

	"github.com/codemodify/codalinux/window-manager/internal/link"
)

// The tiles of a workspace on a screen are a tree of splits, as in Hyprland: a window
// let go over another takes half of that one's room, beside it or above or below it,
// whichever edge the pointer is nearest. Until windows are dropped like that, the tree
// has the usual shape: the first window large on the left, the others above each other
// beside it, and a new window joins them.

// split is a leaf, one window, or a row (across) or column of others, each with a weight
// that its share of the room follows.
type split struct {
	id     uint32
	across bool
	kids   []*split
	weight []int
}

func (s *split) leaf() bool { return len(s.kids) == 0 }

// leaves are the windows of a tree in their order.
func (s *split) leaves() []uint32 {
	if s.leaf() {
		return []uint32{s.id}
	}
	var out []uint32
	for _, k := range s.kids {
		out = append(out, k.leaves()...)
	}
	return out
}

// find is the leaf of a window and the split it is in, or nils.
func (s *split) find(id uint32) (leaf, in *split) {
	for _, k := range s.kids {
		if k.leaf() && k.id == id {
			return k, s
		}
		if l, p := k.find(id); l != nil {
			return l, p
		}
	}
	if s.leaf() && s.id == id {
		return s, nil
	}
	return nil, nil
}

// without takes a window out of a tree, and folds away splits that are left with one.
func (s *split) without(id uint32) *split {
	if s.leaf() {
		if s.id == id {
			return nil
		}
		return s
	}
	var kids []*split
	var weight []int
	for i, k := range s.kids {
		if k = k.without(id); k != nil {
			kids, weight = append(kids, k), append(weight, s.weight[i])
		}
	}
	switch len(kids) {
	case 0:
		return nil
	case 1:
		return kids[0]
	}
	s.kids, s.weight = kids, weight
	return s
}

// usual is the tree of the usual shape for windows in their order.
func usual(ids []uint32) *split {
	switch len(ids) {
	case 0:
		return nil
	case 1:
		return &split{id: ids[0]}
	case 2:
		return &split{across: true, kids: []*split{{id: ids[0]}, {id: ids[1]}}, weight: []int{1, 1}}
	}
	stack := &split{}
	for _, id := range ids[1:] {
		stack.kids, stack.weight = append(stack.kids, &split{id: id}), append(stack.weight, 1)
	}
	return &split{across: true, kids: []*split{{id: ids[0]}, stack}, weight: []int{1, 1}}
}

// add puts a new window where the usual shape has it: below the last one, or beside the
// only one.
func (s *split) add(id uint32) *split {
	if s == nil {
		return &split{id: id}
	}
	if s.leaf() {
		return &split{across: true, kids: []*split{s, {id: id}}, weight: []int{1, 1}}
	}
	last := s.kids[len(s.kids)-1]
	if s.across && len(s.kids) == 2 && last.leaf() {
		s.kids[1] = &split{kids: []*split{last, {id: id}}, weight: []int{1, 1}}
		return s
	}
	if !s.across || last.leaf() {
		s.kids, s.weight = append(s.kids, &split{id: id}), append(s.weight, 1)
		return s
	}
	s.kids[len(s.kids)-1] = last.add(id)
	return s
}

// beside puts a window next to another, on one of its sides, in half of the room that
// one had: it is taken from where it was first.
func (s *split) beside(id, target uint32, side int) *split {
	if id == target {
		return s
	}
	s = s.without(id)
	if s == nil {
		return &split{id: id}
	}
	across := side&(link.Left|link.Right) != 0
	before := side&(link.Left|link.Top) != 0
	at, in := s.find(target)
	if at == nil {
		return s.add(id)
	}
	// As in Hyprland, the target's room is split in two, whatever is around it, so that
	// nothing else moves.
	moved := &split{id: id}
	pair := &split{across: across, kids: []*split{at, moved}, weight: []int{1, 1}}
	if before {
		pair.kids = []*split{moved, at}
	}
	if in == nil {
		return pair
	}
	in.kids[slices.Index(in.kids, at)] = pair
	return s
}

// trade has two windows change places.
func (s *split) trade(a, b uint32) {
	x, _ := s.find(a)
	y, _ := s.find(b)
	if x != nil && y != nil {
		x.id, y.id = b, a
	}
}

// place gives each window of a tree its room in r, with gaps between them. The first
// split of two follows ratio, in hundredths, when it is not 0.
func (s *split) place(r link.Rect, ratio int, out map[uint32]link.Rect) {
	if s.leaf() {
		out[s.id] = r
		return
	}
	weight := s.weight
	if ratio != 0 && len(s.kids) == 2 {
		weight = []int{ratio, 100 - ratio}
	}
	sum := 0
	for _, w := range weight {
		sum += w
	}
	size := r.H
	if s.across {
		size = r.W
	}
	total := size - gap*(len(s.kids)-1)
	at := 0
	for i, k := range s.kids {
		n := total * weight[i] / max(sum, 1)
		if i == len(s.kids)-1 {
			n = size - at // the last takes what is left, so that rounding loses nothing
		}
		part := link.Rect{X: r.X, Y: r.Y + at, W: r.W, H: n}
		if s.across {
			part = link.Rect{X: r.X + at, Y: r.Y, W: n, H: r.H}
		}
		k.place(part, 0, out)
		at += n + gap
	}
}

// tree is the tree of a workspace on a screen, brought up to date with its tiles:
// windows that left are taken out, new ones are added. It holds slots, so that a
// window keeps its place while its tabs change.
func (l *Layout) tree(space int, screen string, ws []*window) *split {
	key := scrollKey(space, screen)
	ids := make([]uint32, len(ws))
	for i, w := range ws {
		ids[i] = l.slot(w)
	}
	t := l.trees[key]
	if t == nil {
		t = usual(ids)
	} else {
		for _, id := range t.leaves() {
			if !slices.Contains(ids, id) {
				t = t.without(id)
			}
		}
		for _, id := range ids {
			if t == nil || !slices.Contains(t.leaves(), id) {
				t = t.add(id)
			}
		}
	}
	if t == nil {
		delete(l.trees, key)
	} else {
		l.trees[key] = t
	}
	return t
}

// dropSide is the side of r that a point is nearest: there a window let go goes.
func dropSide(r link.Rect, x, y int) int {
	// Measured as a share of the width and of the height, so that a wide window splits
	// across as readily as a tall one.
	left, right := (x-r.X)*1000/max(r.W, 1), (r.X+r.W-x)*1000/max(r.W, 1)
	top, bottom := (y-r.Y)*1000/max(r.H, 1), (r.Y+r.H-y)*1000/max(r.H, 1)
	side, least := link.Left, left
	for _, c := range []struct{ side, d int }{{link.Right, right}, {link.Top, top}, {link.Bottom, bottom}} {
		if c.d < least {
			side, least = c.side, c.d
		}
	}
	return side
}
