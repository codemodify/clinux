package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	"goframework.io/desktop-ui"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// A window's picture shows by its part of the panel when the pointer rests there.
const (
	previewWait  = 600 * time.Millisecond
	previewWidth = 260
)

// preview is the picture shown now, and what it is of.
type preview struct {
	window uint32
	win    *ui.Window
	timer  *time.Timer
}

func previewFile(id uint32) string {
	run := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(run) {
		run = os.TempDir()
	}
	return filepath.Join(run, "clinux-shell", "preview-"+strconv.FormatUint(uint64(id), 10)+".png")
}

// preview shows a window's picture a moment after the pointer came onto its part, and
// takes it away when the pointer leaves.
func (p *panel) preview(t *tile, id uint32, in bool) {
	s := p.s
	s.endPreview()
	if !in || s.card != nil {
		return
	}
	var w *talk.Window
	for i := range s.state.Windows {
		if s.state.Windows[i].ID == id {
			w = &s.state.Windows[i]
		}
	}
	// Nothing of a private window while the screen is shared; nothing of one put away.
	if w == nil || w.Minimized || w.Private && s.state.Films > 0 || w.Place.W <= 0 || w.Place.H <= 0 {
		return
	}
	place := w.Place
	pv := &preview{window: id}
	s.previewing = pv
	pv.timer = time.AfterFunc(previewWait, func() {
		s.app.Post(func() {
			if s.previewing != pv || !t.Hovered() {
				return
			}
			file := previewFile(id)
			os.MkdirAll(filepath.Dir(file), 0o700)
			s.shoot(talk.Picture{Window: id, File: file}, func(r talk.Saved) {
				defer os.Remove(file)
				if s.previewing != pv || r.Error != "" || !t.Hovered() {
					return
				}
				pic := openPreview(r.Path)
				if pic == nil {
					return
				}
				p.showPreview(pv, t, pic, place)
			})
		})
	})
}

func openPreview(file string) *picture {
	if st, err := os.Stat(file); err != nil || st.Size() > 64<<20 {
		return nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	img, err := paint2d.DecodePNG(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return &picture{image: img}
}

// showPreview puts the picture beside the panel, by the window's part of it.
func (p *panel) showPreview(pv *preview, t *tile, pic *picture, of link.Rect) {
	s := p.s
	w := previewWidth
	h := max(w*of.H/of.W, 40)
	if h > 220 {
		h, w = 220, max(220*of.W/of.H, 40)
	}
	free := s.free()
	at := widget.ToWindow(t, t.LocalBounds())
	panelAt, _ := p.prefs.place(p.screen.Area, false)
	cx, cy := panelAt.X+int(at.Min.X+at.Dx()/2), panelAt.Y+int(at.Min.Y+at.Dy()/2)
	x, y := cx-w/2-8, free.Y+8
	switch p.prefs.edge() {
	case "bottom":
		y = free.Y + free.H - h - 24
	case "left":
		x, y = free.X+8, cy-h/2
	case "right":
		x, y = free.X+free.W-w-24, cy-h/2
	}
	x = max(free.X+8, min(x, free.X+free.W-w-24))
	y = max(free.Y+8, min(y, free.Y+free.H-h-24))
	win, err := s.window("preview", link.Rect{X: x, Y: y, W: w + 16, H: h + 16}, newPreviewBox(pic), round, false)
	if err != nil {
		return
	}
	pv.win = win
}

func (s *shell) endPreview() {
	pv := s.previewing
	if pv == nil {
		return
	}
	s.previewing = nil
	if pv.timer != nil {
		pv.timer.Stop()
	}
	if pv.win != nil {
		pv.win.Close()
	}
}

// previewBox draws a window's picture, as large as it fits.
type previewBox struct {
	widget.Base
	pic *picture
}

func newPreviewBox(pic *picture) *previewBox {
	b := &previewBox{pic: pic}
	b.Init(b)
	return b
}

func (b *previewBox) Measure(c layout.Constraints) paint2d.Point {
	return c.Constrain(paint2d.Pt(c.MaxW, c.MaxH))
}

func (b *previewBox) Paint(ctx *paint2d.Context) {
	r := b.LocalBounds()
	pad := style.Dip(b.Look(), 8)
	b.pic.draw(ctx, paint2d.XYWH(pad, pad, r.Dx()-2*pad, r.Dy()-2*pad), b.Look().Palette().Text)
}
