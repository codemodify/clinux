package apps

import (
	"image"

	"github.com/codemodify/codalinux/window-manager/internal/link"
	paint2d "goframework.io/graphics-paint2d"
)

// overview shows every window of the workspace side by side.
type overview struct {
	cells []overviewCell
	at    int
}

type overviewCell struct {
	window *Window
	area   image.Rectangle
}

func (d *Desk) setOverview(to *link.Overview) {
	var now *overview
	if to != nil {
		now = &overview{at: -1}
		for i, c := range to.Cells {
			if w := d.window(c.ID); w != nil {
				if i == to.At {
					now.at = len(now.cells)
				}
				now.cells = append(now.cells, overviewCell{w, c.Image()})
			}
		}
	}
	if d.overview == nil && now == nil {
		return
	}
	d.overview = now
	d.damage(d.whole())
	if now != nil {
		d.setHover(spot{})
		d.locate(d.point.time) // apps lose the pointer
	}
}

// pickOverview chooses the window at a point, or leaves the overview where there is none.
func (d *Desk) pickOverview(p image.Point) {
	for _, c := range d.overview.cells {
		if p.In(c.area.Inset(-8)) {
			d.Report(link.Report{Pick: c.window.id})
			return
		}
	}
	d.Report(link.Report{Key: "Escape"})
}

const wordsHeight = 30 // under a window in the overview

func (d *Desk) drawOverview(c *paint2d.Context, on *Screen, area image.Rectangle) {
	o := d.overview
	if o == nil {
		return
	}
	c.BackdropBlur(box(on.area), 2*blur)
	c.DrawRect(box(on.area), paint2d.Fill(paint2d.RGBA(.05, .07, .09, .55)))
	for i, cell := range o.cells {
		r := cell.area
		if !area.Overlaps(r.Inset(-shadowSize - shadowDrop - wordsHeight)) {
			continue
		}
		if cell.window.surface != nil {
			r = fitted(cell.window.geometry.Size(), r)
		}
		d.drawShadow(c, r, i == o.at)
		d.drawThumb(c, cell.window, r, 8)
		if i == o.at {
			line := accent
			line.A = .95
			c.DrawRoundRect(box(r.Inset(-4)), 12, 12, paint2d.StrokePaint(line, 3))
		}
		ink2 := inkFaint
		if i == o.at {
			ink2 = ink
		}
		d.text(c, name(cell.window), float32(r.Min.X)+float32(r.Dx())/2, float32(r.Max.Y)+wordsHeight/2+4, float32(max(r.Dx(), 160)), ink2)
	}
}

func name(w *Window) string {
	if w.Title != "" {
		return w.Title
	}
	return w.App
}

// drawThumb draws what a window shows, made smaller to fill r, with round corners.
func (d *Desk) drawThumb(c *paint2d.Context, w *Window, r image.Rectangle, round float32) {
	if w.surface == nil || !w.surface.drawn() || r.Empty() {
		return
	}
	size := w.geometry.Size()
	k := min(float32(r.Dx())/float32(max(size.X, 1)), float32(r.Dy())/float32(max(size.Y, 1)))
	left := float32(r.Min.X) + (float32(r.Dx())-k*float32(size.X))/2
	top := float32(r.Min.Y) + (float32(r.Dy())-k*float32(size.Y))/2
	c.Save()
	defer c.Restore()
	c.ClipRoundRect(paint2d.XYWH(left, top, k*float32(size.X), k*float32(size.Y)), round, round)
	c.Translate(left, top)
	c.Scale(k, k)
	w.surface.each(image.Point{}.Sub(w.geometry.Min), func(s *Surface, at image.Point) {
		s.draw(c, box(image.Rectangle{Min: at, Max: at.Add(s.size)}))
	})
}

// stageCard is a group of windows waiting at the side of the screen.
type stageCard struct {
	area    image.Rectangle
	windows []*Window // bottom to top
}

func (d *Desk) setStages(to []link.Stage) {
	var now []stageCard
	for _, s := range to {
		card := stageCard{area: s.Image()}
		for _, id := range s.Windows {
			if w := d.window(id); w != nil {
				card.windows = append(card.windows, w)
			}
		}
		if len(card.windows) > 0 {
			now = append(now, card)
		}
	}
	for _, s := range d.stages {
		d.damage(s.area.Inset(-shadowSize - shadowDrop))
	}
	d.stages = now
	for _, s := range d.stages {
		d.damage(s.area.Inset(-shadowSize - shadowDrop))
	}
}

// drawStages draws each waiting group as its windows, small, one a little behind the other.
func (d *Desk) drawStages(c *paint2d.Context, area image.Rectangle) {
	const behind = 10
	for _, s := range d.stages {
		if !area.Overlaps(s.area.Inset(-shadowSize - shadowDrop)) {
			continue
		}
		ws := s.windows
		if len(ws) > 3 {
			ws = ws[len(ws)-3:]
		}
		for i, w := range ws {
			back := len(ws) - 1 - i
			r := s.area
			r.Min = r.Min.Add(image.Pt(back*behind, back*behind/2))
			r.Max = r.Max.Sub(image.Pt(back*behind, back*behind*3/2))
			fit := fitted(w.geometry.Size(), r)
			d.drawShadow(c, fit, false)
			d.drawThumb(c, w, fit, 6)
		}
	}
}

// fitted is the largest rectangle of a size's shape within r, in its middle.
func fitted(size image.Point, r image.Rectangle) image.Rectangle {
	k := min(float64(r.Dx())/float64(max(size.X, 1)), float64(r.Dy())/float64(max(size.Y, 1)))
	w, h := int(float64(size.X)*k), int(float64(size.Y)*k)
	at := r.Min.Add(image.Pt((r.Dx()-w)/2, (r.Dy()-h)/2))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}
}

// drawTabs writes the names of the windows that share a frame on its title bar.
func (d *Desk) drawTabs(c *paint2d.Context, w *Window, bar image.Rectangle) {
	room := bar.Dx() - 3*buttonWidth
	n := len(w.tabs)
	if room < 40*n {
		return
	}
	for i, id := range w.tabs {
		t := d.window(id)
		if t == nil {
			continue
		}
		cell := image.Rect(bar.Min.X+i*room/n, bar.Min.Y, bar.Min.X+(i+1)*room/n, bar.Max.Y)
		text := inkFaint
		if id == w.id {
			back := paint2d.RGBA(1, 1, 1, .10)
			if w.active {
				back = paint2d.RGBA(1, 1, 1, .16)
				text = ink
			}
			c.DrawRect(d.grid(cell, image.Point{}), paint2d.Fill(back))
		} else if d.hover.window == w && d.hover.tab == id {
			c.DrawRect(d.grid(cell, image.Point{}), paint2d.Fill(paint2d.RGBA(1, 1, 1, .06)))
		}
		if i > 0 {
			c.DrawRect(d.grid(image.Rect(cell.Min.X, cell.Min.Y+7, cell.Min.X+1, cell.Max.Y-7), image.Point{}), paint2d.Fill(paint2d.RGBA(1, 1, 1, .14)))
		}
		d.text(c, name(t), float32(cell.Min.X)+float32(cell.Dx())/2, float32(cell.Min.Y)+barHeight/2, float32(cell.Dx()-16), text)
	}
}
