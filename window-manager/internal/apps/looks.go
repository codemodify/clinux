package apps

import (
	"image"
	"math"

	"github.com/codemodify/clinux/window-manager/internal/link"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/windowframe"
	paint2d "goframework.io/graphics-paint2d"
)

// A look of goframework's frames the windows whose title bar is ours, in the place of our
// own glass bar: its border, caption, buttons, corners and shadow, drawn and hit by
// goframework's windowframe, as its own apps draw theirs. A window with tabs keeps our bar,
// whose caption holds the tabs.

// insets are how far a frame reaches past a window's content on each side.
type insets struct{ left, top, right, bottom int }

// lookInsets are a look's insets for a window's state, and the reach of its shadow.
type lookInsets struct {
	insets
	shadow int
	radius float32
}

// SetLook frames windows in a look, or in our own when it is nil. Every window is fitted
// into the frame it had, now with the look's border and caption.
func (d *Desk) SetLook(look style.LookAndFeel) {
	if look == d.look {
		return
	}
	type was struct {
		w     *Window
		place link.Place
	}
	var again []was
	for _, w := range d.windows {
		d.damageShell(w.shell)
		if w.placed && w.ours {
			p := link.Place{ID: w.id, Rect: link.From(w.frame()), Maximized: w.maximized, Fullscreen: w.fullscreen,
				Tiled: w.tiled, Tabs: w.tabs, Private: w.private}
			if !w.clip.Empty() {
				r := link.From(w.clip)
				p.Clip = &r
			}
			again = append(again, was{w, p})
		}
	}
	d.look, d.lookSizes = look, nil
	for _, a := range again {
		a.w.picture = nil
		a.w.put(a.place)
	}
	d.damage(d.whole())
}

// framed says whether the window is framed by the look.
func (w *Window) framed() bool {
	return w.desk.look != nil && w.ours && !w.tabbed() && !w.fullscreen
}

// edges are the insets of the window's frame as it is now.
func (w *Window) edges() insets {
	return w.edgesFor(w.maximized, w.fullscreen, w.tiled, w.tabbed())
}

// edgesFor are the insets of the window's frame in a state.
func (w *Window) edgesFor(maximized, fullscreen bool, tiled int, tabbed bool) insets {
	switch {
	case fullscreen || !w.ours && !tabbed:
		return insets{}
	case w.desk.look == nil || tabbed:
		return insets{top: barHeight}
	}
	return w.desk.sizesOf(maximized, tiled).insets
}

// sizesOf are the look's insets for a state, worked out once.
func (d *Desk) sizesOf(maximized bool, tiled int) lookInsets {
	key := [2]int{tiled, 0}
	if maximized {
		key[1] = 1
	}
	if s, ok := d.lookSizes[key]; ok {
		return s
	}
	f := windowframe.Frame{Look: d.look, Size: paint2d.Pt(640, 480), Scale: 1,
		State: style.DecorationState{Active: true, Maximized: maximized, Tiled: style.Edges(tiled)}}
	g := f.Geometry()
	round := func(v float32) int { return int(math.Round(float64(v))) }
	s := lookInsets{insets: insets{
		left: round(g.Content.Min.X - g.Window.Min.X), top: round(g.Content.Min.Y - g.Window.Min.Y),
		right: round(g.Window.Max.X - g.Content.Max.X), bottom: round(g.Window.Max.Y - g.Content.Max.Y),
	}}
	s.radius = g.Radius[0]
	s.shadow = max(g.Shadow.Left, g.Shadow.Top, g.Shadow.Right, g.Shadow.Bottom) + 2
	if d.lookSizes == nil {
		d.lookSizes = map[[2]int]lookInsets{}
	}
	d.lookSizes[key] = s
	return s
}

// reach is how far past a window's frame what we draw of it may go: its shadow.
func (w *Window) reach() int {
	if w.framed() {
		return max(w.desk.sizesOf(w.maximized, w.tiled).shadow, grip)
	}
	return shadowSize + shadowDrop
}

// frameButtons are what a framed window's caption offers.
var frameButtons = []style.CaptionButton{style.CaptionMinimize, style.CaptionMaximize, style.CaptionClose}

// lookFrame is the look's frame of the window, at a scale.
func (d *Desk) lookFrame(w *Window, scale float32) windowframe.Frame {
	size := w.geometry.Size()
	f := windowframe.Frame{Look: d.look, Size: paint2d.Pt(float32(size.X), float32(size.Y)), Scale: scale,
		Title: w.title(), Buttons: frameButtons,
		State: style.DecorationState{Active: w.active, Maximized: w.maximized, Tiled: style.Edges(w.tiled)},
		Fixed: w.limits.least != (image.Point{}) && w.limits.least == w.limits.most,
	}
	if d.hover.window == w && (d.pressed.window == nil || d.pressed == d.hover) {
		f.Hover = captionOf(d.hover.button)
	}
	if d.pressed.window == w && d.pressed == d.hover {
		f.Pressed = captionOf(d.pressed.button)
	}
	return f
}

func (w *Window) title() string {
	if w.Title != "" {
		return w.Title
	}
	return w.App
}

func captionOf(button int) style.CaptionButton {
	switch button {
	case buttonClose:
		return style.CaptionClose
	case buttonMaximize:
		return style.CaptionMaximize
	case buttonMinimize:
		return style.CaptionMinimize
	}
	return 0
}

// lookAt says what part of a framed window's frame a point is, as find does.
func (d *Desk) lookAt(w *Window, p image.Point) (spot, bool) {
	f := d.lookFrame(w, 1)
	g := f.Geometry()
	at := w.content().Min
	region, edges, _ := f.Hit(paint2d.Pt(float32(p.X-at.X)+g.Content.Min.X+.5, float32(p.Y-at.Y)+g.Content.Min.Y+.5))
	switch region {
	case windowframe.RegionOutside:
		return spot{}, false
	case windowframe.RegionResize:
		if w.maximized {
			return spot{window: w, bar: true}, true
		}
		return spot{window: w, edge: int(edges)}, true // link's edges are platform's
	case windowframe.RegionClose:
		return spot{window: w, bar: true, button: buttonClose}, true
	case windowframe.RegionMaximize:
		return spot{window: w, bar: true, button: buttonMaximize}, true
	case windowframe.RegionMinimize:
		return spot{window: w, bar: true, button: buttonMinimize}, true
	}
	return spot{window: w, bar: true}, true // the caption, its menu, the border
}

// framePicture is a framed window's frame in the look, for a screen's scale, with its
// geometry: kept while the frame stays the same, painted straight into the scene
// (windowframe's PaintScene) each time the window is drawn.
type framePicture struct {
	frame windowframe.Frame
	g     windowframe.Geometry
}

// picture is the window's frame for the screen being painted, laid out again when it
// changed.
func (d *Desk) picture(w *Window) *framePicture {
	f := d.lookFrame(w, d.scale())
	if p := w.picture; p != nil && sameFrame(p.frame, f) {
		return p
	}
	g := f.Geometry()
	if g.Outer.Dx() <= 0 || g.Outer.Dy() <= 0 {
		return nil
	}
	w.picture = &framePicture{frame: f, g: g}
	return w.picture
}

func sameFrame(a, b windowframe.Frame) bool {
	return a.Size == b.Size && a.Scale == b.Scale && a.Title == b.Title && a.State == b.State &&
		a.Hover == b.Hover && a.Pressed == b.Pressed && a.Fixed == b.Fixed && a.Look == b.Look
}

// drawFramed draws a window framed by the look: the frame into the scene, then the
// content inside the window's outline, then what the look puts over the content.
func (d *Desk) drawFramed(c *paint2d.Context, w *Window, area image.Rectangle, draw func(*Surface, image.Point)) {
	p := d.picture(w)
	if p == nil {
		w.surface.each(w.origin(), draw)
		return
	}
	k := p.frame.Scale
	at := w.content().Min
	ox, oy := float32(at.X)-p.g.Content.Min.X/k, float32(at.Y)-p.g.Content.Min.Y/k
	c.Save()
	screen := c.Matrix()
	c.Translate(ox, oy)
	c.Scale(1/k, 1/k)
	p.frame.PaintScene(c)
	c.Save()
	c.ClipRect(p.g.Window)
	if p.g.Clip != nil {
		c.ClipPathRule(p.g.Clip, p.g.ClipRule)
	}
	frame := c.Matrix()
	c.SetMatrix(screen)
	w.surface.each(w.origin(), draw)
	c.SetMatrix(frame)
	c.Restore()
	p.frame.PaintSceneOver(c)
	c.Restore()
}
