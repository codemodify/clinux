package main

import (
	"strconv"

	"github.com/codemodify/alinux/system-config/settings"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// arrangement draws the records of a section that stand together, as screens do: each
// a box at its x and y, as large as its width and height. A box can be chosen, and
// dragged to another place; where it ends up exactly is the service's to say.
type arrangement struct {
	widget.Base
	boxes []place
	// onPick hears the box chosen; onMoved where one was dropped, in the records'
	// measure.
	onPick  func(key string)
	onMoved func(key string, x, y int)

	dragging int           // the box held, or -1
	grabbed  paint2d.Point // where it was taken, from its corner, in the records' measure
	pressed  paint2d.Point // where the pointer went down
	// held is the view while a box is held, so that it stays under the pointer.
	held *frozen
}

type frozen struct {
	k  float32
	at paint2d.Point
}

// place is a record as a box.
type place struct {
	key, title  string
	x, y, w, h  float32
	chosen, off bool
}

func newArrangement(s settings.Section, chosen string, held map[string]settings.Values) *arrangement {
	a := &arrangement{dragging: -1}
	a.Init(a)
	for _, r := range s.Records {
		v := func(id string) float32 {
			value := r.Values[id]
			if h, ok := held[r.Key][id]; ok {
				value = h
			}
			n, _ := strconv.Atoi(value)
			return float32(n)
		}
		p := place{key: r.Key, title: r.Key, x: v("x"), y: v("y"), w: v("width"), h: v("height"), chosen: r.Key == chosen}
		p.off = r.Values["on"] == settings.Off
		if p.w <= 0 || p.h <= 0 {
			continue
		}
		a.boxes = append(a.boxes, p)
	}
	a.SetAccessibleName("How the screens stand together")
	return a
}

func (a *arrangement) Measure(c layout.Constraints) paint2d.Point {
	lk := a.Look()
	return c.Constrain(paint2d.Pt(style.Dip(lk, 520), style.Dip(lk, 220)))
}

func (a *arrangement) Arrange(r paint2d.Rect) { a.SetBounds(r) }

// view is how the records' measure is drawn: a scale, and where their corner is.
func (a *arrangement) view() (k float32, at paint2d.Point) {
	if a.held != nil {
		return a.held.k, a.held.at
	}
	if len(a.boxes) == 0 {
		return 1, paint2d.Point{}
	}
	minX, minY, maxX, maxY := a.boxes[0].x, a.boxes[0].y, a.boxes[0].x+a.boxes[0].w, a.boxes[0].y+a.boxes[0].h
	for _, p := range a.boxes {
		minX, minY = min(minX, p.x), min(minY, p.y)
		maxX, maxY = max(maxX, p.x+p.w), max(maxY, p.y+p.h)
	}
	// Room around them all, for a box dragged beyond the others.
	wide, high := (maxX-minX)*1.5, (maxY-minY)*1.5
	b := a.LocalBounds()
	pad := style.Dip(a.Look(), 12)
	k = min((b.Dx()-2*pad)/max(wide, 1), (b.Dy()-2*pad)/max(high, 1))
	at = paint2d.Pt(b.Min.X+(b.Dx()-(maxX-minX)*k)/2-minX*k, b.Min.Y+(b.Dy()-(maxY-minY)*k)/2-minY*k)
	return k, at
}

func (a *arrangement) rect(p place) paint2d.Rect {
	k, at := a.view()
	return paint2d.XYWH(at.X+p.x*k, at.Y+p.y*k, p.w*k, p.h*k)
}

func (a *arrangement) Paint(ctx *paint2d.Context) {
	lk := a.Look()
	pal := lk.Palette()
	b := a.LocalBounds()
	round := style.Dip(lk, 6)
	ctx.DrawRoundRect(b, round, round, paint2d.Fill(pal.SurfaceAlt))
	gap := style.Dip(lk, 2)
	for i, p := range a.boxes {
		r := a.rect(p)
		r = paint2d.Rect{Min: paint2d.Pt(r.Min.X+gap, r.Min.Y+gap), Max: paint2d.Pt(r.Max.X-gap, r.Max.Y-gap)}
		fill, ink := pal.Surface, pal.Text
		if p.chosen {
			fill, ink = pal.Accent, pal.TextOnAccent
		}
		if p.off {
			fill, ink = pal.Background, pal.TextMuted
		}
		if i == a.dragging {
			fill = fill.WithAlpha(.8)
		}
		ctx.DrawRoundRect(r, round, round, paint2d.Fill(fill))
		ctx.DrawRoundRect(r, round, round, paint2d.StrokePaint(pal.Border, max(style.Dip(lk, 1), 1)))
		if f := lk.Font(); f != nil {
			title := p.title
			if f.Advance(title) > r.Dx()-2*gap {
				continue
			}
			f.Draw(ctx, title, paint2d.Pt(r.Min.X+(r.Dx()-f.Advance(title))/2, r.Min.Y+(r.Dy()-f.Height())/2), ink)
		}
	}
	if a.Focused() {
		lk.DrawFocusRing(ctx, b)
	}
}

// at is the box under a point: the last drawn, which is on top.
func (a *arrangement) at(pos paint2d.Point) int {
	for i := len(a.boxes) - 1; i >= 0; i-- {
		if a.rect(a.boxes[i]).Contains(pos) {
			return i
		}
	}
	return -1
}

func (a *arrangement) MousePress(e widget.MouseEvent) bool {
	i := a.at(e.Pos)
	if i < 0 || !a.Enabled() {
		return false
	}
	k, at := a.view()
	p := a.boxes[i]
	a.held = &frozen{k, at}
	a.dragging, a.pressed = i, e.Pos
	a.grabbed = paint2d.Pt((e.Pos.X-at.X)/k-p.x, (e.Pos.Y-at.Y)/k-p.y)
	a.Invalidate()
	return true
}

func (a *arrangement) MouseMove(e widget.MouseEvent) bool {
	if a.dragging < 0 {
		return false
	}
	k, at := a.view()
	p := &a.boxes[a.dragging]
	p.x, p.y = (e.Pos.X-at.X)/k-a.grabbed.X, (e.Pos.Y-at.Y)/k-a.grabbed.Y
	a.Invalidate()
	return true
}

// nearly is how far the pointer may go for a press to be a click, not a drag.
const nearly = 4

func (a *arrangement) MouseRelease(e widget.MouseEvent) bool {
	i := a.dragging
	if i < 0 {
		return false
	}
	a.dragging, a.held = -1, nil
	a.Invalidate()
	p := a.boxes[i]
	if dx, dy := e.Pos.X-a.pressed.X, e.Pos.Y-a.pressed.Y; dx*dx+dy*dy < nearly*nearly {
		if a.onPick != nil {
			a.onPick(p.key)
		}
		return true
	}
	if a.onMoved != nil {
		a.onMoved(p.key, int(p.x+.5*sign(p.x)), int(p.y+.5*sign(p.y)))
	}
	return true
}

func sign(v float32) float32 {
	if v < 0 {
		return -1
	}
	return 1
}
