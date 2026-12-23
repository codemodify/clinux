package main

import (
	"os"
	"path/filepath"

	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// windowList is a click on an app with several windows: each with its picture, its
// title and a close button, beside the dock. A click on one brings it forward.
func (d *dock) windowList(id string, list []talk.Window) *card {
	s := d.s
	const each, tall = 220, 140
	row := line(10)
	if d.edge == "left" || d.edge == "right" {
		row = column(10)
	}
	for _, w := range list {
		wid := w.ID
		box := newPreviewSlot()
		pick := newTile(0, s.title(w), "", func() { s.close(); s.send(talk.Order{Activate: wid}) })
		pick.widest = each - 40
		shut := newTile(style.IconClose, "", "Close", func() { s.send(talk.Order{Close: wid}); s.close() })
		top := line(2, pick)
		top.AddFlex(widgets.NewSpacer(), 1)
		top.Add(shut)
		one := column(4, top, box)
		one.Add(widgets.NewSpacerSize(each, 1))
		row.Add(one)
		box.do = func() { s.close(); s.send(talk.Order{Activate: wid}) }
		box.peek = func(on bool) { s.peek(wid, on) }
		// Nothing of a private window while the screen is shared; nothing of one put away.
		if w.Minimized || w.Private && s.state.Films > 0 {
			box.words = "Put away"
			if !w.Minimized {
				box.words = "Private"
			}
			continue
		}
		file := previewFile(wid)
		os.MkdirAll(filepath.Dir(file), 0o700)
		s.shoot(talk.Picture{Window: wid, File: file}, func(r talk.Saved) {
			defer os.Remove(file)
			if r.Error == "" {
				box.set(openPreview(r.Path))
			}
		})
	}
	n := len(list)
	w, h := n*(each+10)+30, tall+80
	if d.edge == "left" || d.edge == "right" {
		w, h = each+30, n*(tall+50)+30
	}
	t := d.apps[id]
	c := s.show(w, h, func(link.Rect) (int, int) { return d.beside(t, w, h) }, row, nil)
	if c != nil {
		c.closed = func() { s.peek(s.peeking, false) }
	}
	return c
}

// peek shows a window alone on the screen, the others faint, while the pointer is on its
// picture in a list; or ends it.
func (s *shell) peek(id uint32, on bool) {
	if !on && s.peeking != id || on && s.peeking == id {
		return
	}
	if !on {
		id = 0
	}
	s.peeking = id
	s.send(talk.Order{Peek: &id})
}

// beside is where a card of the dock goes: by the part it is for, off the dock's edge.
func (d *dock) beside(t *tile, w, h int) (int, int) {
	at := d.s.dockPlace(d.screen, d.edge, false)
	x, y := at.X+at.W/2, at.Y+at.H/2
	if t != nil {
		b := widget.ToWindow(t, t.LocalBounds())
		x, y = at.X+int(b.Min.X+b.Dx()/2), at.Y+int(b.Min.Y+b.Dy()/2)
	}
	area, g := d.screen.Area, 8
	switch d.edge {
	case "left":
		x, y = at.X+at.W+g, y-h/2
	case "right":
		x, y = at.X-w-g, y-h/2
	case "top":
		x, y = x-w/2, at.Y+at.H+g
	default:
		x, y = x-w/2, at.Y-h-g
	}
	x = max(area.X+g, min(x, area.X+area.W-w-g))
	y = max(area.Y+g, min(y, area.Y+area.H-h-g))
	return x, y
}

// previewSlot is a window's picture in the list, drawn once it has come.
type previewSlot struct {
	widget.Base
	pic   *picture
	words string
	do    func()
	peek  func(bool) // the window shown alone while the pointer is on it
}

func newPreviewSlot() *previewSlot {
	b := &previewSlot{}
	b.Init(b)
	return b
}

func (b *previewSlot) set(pic *picture) {
	b.pic = pic
	b.Invalidate()
}

func (b *previewSlot) Measure(c layout.Constraints) paint2d.Point {
	return c.Constrain(paint2d.Pt(style.Dip(b.Look(), 220), style.Dip(b.Look(), 130)))
}

func (b *previewSlot) Paint(ctx *paint2d.Context) {
	lk, r := b.Look(), b.LocalBounds()
	p := lk.Palette()
	ctx.DrawRoundRect(r, style.Dip(lk, 6), style.Dip(lk, 6), paint2d.Fill(p.Text.WithAlpha(0.06)))
	if b.Hovered() {
		ctx.DrawRoundRect(r, style.Dip(lk, 6), style.Dip(lk, 6), paint2d.StrokePaint(p.Accent, style.Dip(lk, 2)))
	}
	if b.pic != nil && b.pic.image != nil {
		size := b.pic.image.Bounds().Size()
		in := r.Inset(style.Dip(lk, 4))
		scale := min(in.Dx()/float32(size.X), in.Dy()/float32(size.Y))
		w, h := float32(size.X)*scale, float32(size.Y)*scale
		b.pic.draw(ctx, paint2d.XYWH(in.Min.X+(in.Dx()-w)/2, in.Min.Y+(in.Dy()-h)/2, w, h), p.Text)
	} else if b.words != "" {
		f := lk.Font()
		f.Draw(ctx, b.words, paint2d.Pt((r.Dx()-f.Advance(b.words))/2, (r.Dy()-f.Height())/2), p.Text.WithAlpha(0.6))
	}
}

func (b *previewSlot) MouseEnter() {
	b.Base.MouseEnter()
	b.Invalidate()
	if b.peek != nil {
		b.peek(true)
	}
}

func (b *previewSlot) MouseExit() {
	b.Base.MouseExit()
	b.Invalidate()
	if b.peek != nil {
		b.peek(false)
	}
}

func (b *previewSlot) MousePress(e widget.MouseEvent) bool { return b.do != nil }

func (b *previewSlot) MouseRelease(e widget.MouseEvent) bool {
	if b.do != nil && b.LocalBounds().Contains(e.Pos) {
		b.do()
		return true
	}
	return false
}
