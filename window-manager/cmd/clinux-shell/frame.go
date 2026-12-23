package main

import (
	"github.com/codemodify/clinux/window-manager/internal/link"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// frame is around everything that the shell opens.
type frame struct {
	widget.Base
	inside widget.Component
	corner float32
	press  func()
}

const framePad = 12

func (s *shell) frame(inside widget.Component, corner float32) *frame {
	f := &frame{inside: inside, corner: corner}
	f.Init(f)
	f.Add(inside)
	f.OnKey(func(e widget.KeyEvent) bool {
		if e.Key != platform.KeyEscape {
			return false
		}
		s.close()
		return true
	})
	return f
}

func (f *frame) pad() float32 { return style.Dip(f.Look(), framePad) }

func (f *frame) Measure(c layout.Constraints) paint2d.Point {
	size := f.inside.Measure(c.Inset(2*f.pad(), 2*f.pad()))
	return c.Constrain(paint2d.Pt(size.X+2*f.pad(), size.Y+2*f.pad()))
}

func (f *frame) Arrange(r paint2d.Rect) {
	f.SetBounds(r)
	f.inside.Arrange(paint2d.XYWH(0, 0, r.Dx(), r.Dy()).Inset(f.pad()))
}

func (f *frame) Paint(ctx *paint2d.Context) {
	lk := f.Look()
	line := style.Dip(lk, 1)
	r := style.Dip(lk, f.corner) - line/2
	ctx.DrawRoundRect(f.LocalBounds().Inset(line/2), r, r, paint2d.StrokePaint(lk.Palette().Text.WithAlpha(0.18), line))
}

func (f *frame) MousePress(e widget.MouseEvent) bool {
	if f.press != nil && e.Button == platform.ButtonLeft {
		f.press()
	}
	return true
}

// Where cards go.
func inMiddle(free link.Rect) (int, int) { return free.X + free.W/2, free.Y + free.H/5 }

// underClock and atEnd are beside the panel: at its middle and at its end, on the
// side of the screen it is on.
func (s *shell) underClock(free link.Rect) (int, int) {
	x, y := free.X+free.W/2, free.Y+8
	switch s.panelPrefs.edge() {
	case "bottom":
		y = free.Y + free.H - 8
	case "left":
		x = free.X + 8
	case "right":
		x = free.X + free.W - 8
	}
	return x, y
}

func (s *shell) atEnd(free link.Rect) (int, int) {
	x, y := free.X+free.W-8, free.Y+8
	switch s.panelPrefs.edge() {
	case "bottom", "right":
		y = free.Y + free.H - 8
	case "left":
		x, y = free.X+8, free.Y+free.H-8
	}
	return x, y
}

// free is the part of the screen in use that the panel leaves.
func (s *shell) free() link.Rect {
	x := s.screen()
	pp := s.panelPrefs
	pp.Hide = false // what a hidden panel covers when it comes back
	_, e := pp.place(x.Area, false)
	return link.From(e.Inside(x.Area.Image()))
}

func column(gap float32, kids ...widget.Component) *widgets.FlexBox {
	return widgets.NewColumn(kids...).WithGap(gap).WithAlign(layout.AlignStretch)
}

func line(gap float32, kids ...widget.Component) *widgets.FlexBox {
	return widgets.NewRow(kids...).WithGap(gap).WithAlign(layout.AlignCenter)
}

func label(text string) *widgets.Label { return widgets.NewLabel(text) }

func muted(text string) *widgets.Label {
	l := widgets.NewLabel(text)
	l.Tone = widgets.ToneMuted
	return l
}

func heading(text string) *widgets.Label {
	l := widgets.NewLabel(text)
	l.Bold = true
	return l
}
