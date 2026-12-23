package apps

import (
	"image"
	"math"

	"github.com/codemodify/clinux/window-manager/internal/link"
	fonts "goframework.io/graphics-fonts/goframeworkui"
	paint2d "goframework.io/graphics-paint2d"
	glyphs "goframework.io/graphics-paint2d-glyphs"
)

const (
	barHeight   = 32
	buttonWidth = 40
	corner      = 10 // of a window that is loose
	grip        = 8  // this far outside a window its edge can be taken
	shadowSize  = 28
	shadowDrop  = 6
	blur        = 14 // how far, as the deviation of a Gaussian
	blurReach   = 3 * blur
)

var (
	barActive   = paint2d.RGBA(.10, .13, .16, .72)
	barInactive = paint2d.RGBA(.12, .14, .17, .60)
	ink         = paint2d.RGB(.93, .95, .96)
	inkFaint    = paint2d.RGB(.62, .67, .70)
	accent      = paint2d.RGB(.20, .70, .80)
)

// The buttons on a title bar, from the right.
const (
	buttonClose = 1 + iota
	buttonMaximize
	buttonMinimize
	buttonRestore // in the place of buttonMaximize
)

// spot is what is under the pointer: an app's surface, or a part of what we draw.
type spot struct {
	window  *Window
	surface *Surface
	bar     bool
	button  int
	edge    int
	tab     uint32 // the tab on a title bar
	stage   int    // a stage at the side, from 1
}

// find says what is at a place of the screen.
func (d *Desk) find(p image.Point) spot {
	if s := d.layerAt(p); s != nil {
		return spot{surface: s}
	}
	if d.lock != nil {
		return spot{surface: d.lockAt(p)}
	}
	for _, x := range d.method.panels {
		if at, ok := x.place(); ok {
			if s, _ := x.surface.at(p.Sub(at)); s != nil {
				return spot{surface: s}
			}
		}
	}
	if d.overview != nil {
		return spot{} // all of the screen is the overview's
	}
	for i := len(d.windows) - 1; i >= 0; i-- {
		w := d.windows[i]
		if !w.visible || !w.clip.Empty() && !p.In(w.clip) {
			continue
		}
		if s, _ := w.at(p); s != nil {
			return spot{window: w, surface: s}
		}
		if w.edges() == (insets{}) {
			continue
		}
		if w.framed() {
			if at, ok := d.lookAt(w, p); ok {
				return at
			}
			continue
		}
		f := w.frame()
		if p.In(image.Rect(f.Min.X, f.Min.Y, f.Max.X, f.Min.Y+barHeight)) {
			at := spot{window: w, bar: true}
			if n := (f.Max.X-1-p.X)/buttonWidth + 1; n <= buttonMinimize {
				at.button = n
			} else if p.Y < f.Min.Y+3 && !w.maximized && w.tiled == 0 {
				return spot{window: w, edge: link.Top}
			} else if w.tabbed() {
				at.tab = w.tabAt(f, p.X)
			}
			return at
		}
		if !w.ours {
			continue
		}
		if !w.maximized && p.In(f.Inset(-grip)) {
			at := spot{window: w}
			const wide = 2 * grip // corners reach further along the edges
			if p.X < f.Min.X+wide {
				at.edge |= link.Left
			} else if p.X >= f.Max.X-wide {
				at.edge |= link.Right
			}
			if p.Y < f.Min.Y+wide {
				at.edge |= link.Top
			} else if p.Y >= f.Max.Y-wide {
				at.edge |= link.Bottom
			}
			return at
		}
	}
	if s := d.belowAt(p); s != nil {
		return spot{surface: s}
	}
	for i, s := range d.stages {
		if p.In(s.area) {
			return spot{stage: i + 1}
		}
	}
	return spot{}
}

// press handles a button pressed on something that is ours. It is false where the press
// is the app's.
func (d *Desk) press(time, code uint32) bool {
	const left, right, middle = 272, 273, 274
	at, p := d.find(round(d.point.x, d.point.y)), &d.point
	if d.Report != nil && at.surface == nil && d.overview != nil {
		d.pickOverview(round(p.x, p.y))
		return true
	}
	if d.Report != nil && at.stage > 0 && at.stage <= len(d.stages) {
		ws := d.stages[at.stage-1].windows
		d.Report(link.Report{Pick: ws[len(ws)-1].id})
		return true
	}
	if at.window == nil && at.surface == nil && at.stage == 0 && code == right && d.Desktop != nil && d.lock == nil {
		d.Desktop(round(p.x, p.y))
		return true
	}
	if at.window == nil || d.Report == nil {
		return false
	}
	w := at.window
	if at.tab != 0 && at.tab != w.id {
		if t := d.window(at.tab); t != nil && code == middle {
			t.Close()
			return true
		} else if t != nil && code == left {
			d.wish(t, "activate", true)
			return true
		}
	}
	if d.keys.holds(modSuper) && !w.fullscreen && (code == left || code == right) {
		if code == left {
			d.begin(w, "bar", 0, false)
			return true
		}
		f := w.frame() // the nearest corner
		edge, middle := 0, f.Min.Add(f.Size().Div(2))
		if edge = link.Right; p.x < float64(middle.X) {
			edge = link.Left
		}
		if p.y < float64(middle.Y) {
			edge |= link.Top
		} else {
			edge |= link.Bottom
		}
		d.begin(w, "edge", edge, false)
		return true
	}
	switch {
	case at.surface != nil:
		if !w.active {
			d.begin(w, "window", 0, false)
		}
		return false
	case code == middle && at.bar:
		d.wish(w, "minimize", true)
	case code != left:
		d.begin(w, "window", 0, false)
	case at.button != 0:
		d.pressed = at
		d.damageBar(w)
	case at.bar:
		twice := d.last.window == w && time-d.last.time < 400 && math.Abs(p.x-d.last.x)+math.Abs(p.y-d.last.y) < 8
		d.last.window, d.last.time, d.last.x, d.last.y = w, time, p.x, p.y
		if twice {
			d.last.window = nil
		}
		d.begin(w, "bar", 0, twice)
	default:
		d.begin(w, "edge", at.edge, false)
	}
	return true
}

// release ends a press on something of ours.
func (d *Desk) release() {
	if at := d.pressed; at.window != nil {
		d.pressed = spot{}
		d.damageBar(at.window)
		if d.find(round(d.point.x, d.point.y)) == at {
			switch at.button {
			case buttonClose:
				at.window.Close()
			case buttonMaximize:
				d.wish(at.window, "turn", true)
			case buttonMinimize:
				d.wish(at.window, "minimize", true)
			}
		}
	}
	d.endDrag()
}

func (d *Desk) damageBar(w *Window) {
	if w != nil && w.visible && w.surface != nil && w.bar() > 0 {
		d.hurtFilm(w.shell)
		f := w.frame()
		if w.framed() { // a look's buttons may be anywhere on it
			d.damage(f)
			return
		}
		d.damage(image.Rect(f.Min.X, f.Min.Y, f.Max.X, f.Min.Y+barHeight))
	}
}

func box(r image.Rectangle) paint2d.Rect {
	return paint2d.XYWH(float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()))
}

// rounding is how round the corners of the frame are.
func (w *Window) rounding() float32 {
	if w.framed() {
		return w.desk.sizesOf(w.maximized, w.tiled).radius
	}
	if w.ours && !w.maximized && !w.fullscreen && w.tiled == 0 {
		return corner
	}
	return 0
}

// seen says whether something behind the window's content shows through it.
func (w *Window) seen() bool { return w.ours && !w.surface.solid }

// tabAt is the tab at x on the title bar of a frame.
func (w *Window) tabAt(f image.Rectangle, x int) uint32 {
	room := f.Dx() - 3*buttonWidth
	if room <= 0 || len(w.tabs) == 0 {
		return 0
	}
	return w.tabs[min(max((x-f.Min.X)*len(w.tabs)/room, 0), len(w.tabs)-1)]
}

// blurred are the parts of the screen that are drawn blurred, from bottom to top.
func (d *Desk) blurred(fn func(image.Rectangle)) {
	part := func(s *Surface, at image.Point) {
		if s.behind != nil {
			fn(s.behind.bounds().Add(at).Intersect(image.Rectangle{Min: at, Max: at.Add(s.size)}))
		}
	}
	if d.lock != nil {
		d.eachLayer(part)
		return
	}
	d.eachBelow(part)
	for _, w := range d.windows {
		if !w.visible {
			continue
		}
		if w.bar() > 0 && !w.framed() {
			f := w.frame()
			if !w.seen() {
				f.Max.Y = f.Min.Y + barHeight
			}
			fn(f)
		}
		w.each(part)
	}
	d.eachLayer(part)
	d.eachPanel(part)
	if d.choice != nil {
		fn(d.choice.area)
	}
	if d.overview != nil {
		for _, s := range d.screens {
			fn(s.area)
		}
	}
}

// TakeDamage is what must be painted again. What is near a blurred part changes all of
// it, so that is painted whole, with what the blur reaches around it.
func (d *Desk) TakeDamage() []image.Rectangle {
	if d.moving {
		d.moving = false
		d.damage(d.whole())
	}
	if len(d.Damage) == 0 {
		return nil
	}
	whole := d.whole()
	out := append([]image.Rectangle(nil), d.Damage...)
	d.Damage = d.Damage[:0]
	var parts []image.Rectangle
	d.blurred(func(r image.Rectangle) { parts = append(parts, r.Inset(-blurReach).Intersect(whole)) })
	for grown := true; grown; {
		grown = false
		for i := range out {
			for _, p := range parts {
				if out[i].Overlaps(p) && !p.In(out[i]) {
					out[i], grown = out[i].Union(p), true
				}
			}
		}
	}
	// Areas that touch become one, so that nothing is painted twice.
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[i].Overlaps(out[j]) {
				out[i] = out[i].Union(out[j])
				out = append(out[:j], out[j+1:]...)
				i = -1
				break
			}
		}
	}
	d.hurtFilms(out)
	return out
}

// covers says whether the window hides all that is behind it in area, on a screen.
func (w *Window) covers(area image.Rectangle, on *Screen) bool {
	if !w.visible || !w.surface.drawn() || !w.surface.solid || !w.clip.Empty() {
		return false
	}
	at := w.origin()
	r := image.Rectangle{Min: at, Max: at.Add(w.surface.size)}
	if n := int(w.rounding()); n > 0 {
		r.Max.Y -= n
	}
	if on != nil && on.Scale != math.Trunc(on.Scale) && !on.area.In(r) {
		r = r.Inset(1) // its edges may be between two pixels
	}
	return area.In(r)
}

// lowest is the first window to draw, or -1 if the background shows.
func (d *Desk) lowest(area image.Rectangle) int {
	if d.peek != 0 {
		return -1
	}
	for i := len(d.windows) - 1; i >= 0; i-- {
		if d.windows[i].covers(area, d.painting) {
			return i
		}
	}
	return -1
}

// Draw paints part of a screen, given in its pixels. back draws the background where it
// can be seen, in the measure of windows.
func (d *Desk) Draw(c *paint2d.Context, on *Screen, pixels image.Rectangle, back func(*paint2d.Context)) {
	d.draw(c, on, pixels, back, true)
}

func (d *Desk) draw(c *paint2d.Context, on *Screen, pixels image.Rectangle, back func(*paint2d.Context), pointer bool) {
	area := on.fromPixels(pixels)
	d.painting = on
	defer func() { d.painting = nil }()
	c.Save()
	defer c.Restore()
	c.Transform(on.matrix())
	area = d.zoomed(c, area)
	if d.lock != nil {
		back(c)
		d.drawLock(c, on, area)
		d.eachLayer(func(s *Surface, at image.Point) { d.drawSurface(c, s, at, area) })
		if pointer {
			d.DrawPointer(c)
		}
		return
	}
	if !d.drawTurn(c, on, area, back) {
		if d.lowest(area) < 0 {
			back(c)
			d.drawStages(c, area)
			d.eachBelow(func(s *Surface, at image.Point) { d.drawSurface(c, s, at, area) })
		}
		d.drawWindows(c, area)
		d.drawGoing(c, area)
	}
	if d.snapping {
		return
	}
	d.drawOverview(c, on, area)
	d.eachLayer(func(s *Surface, at image.Point) { d.drawSurface(c, s, at, area) })
	d.drawChoice(c, area)
	d.eachPanel(func(s *Surface, at image.Point) { d.drawSurface(c, s, at, area) })
	d.drawName(c, on, area)
	if pointer {
		d.DrawPointer(c)
	}
}

func (d *Desk) drawWindows(c *paint2d.Context, area image.Rectangle) {
	if d.peek != 0 && d.window(d.peek) == nil {
		d.peek = 0 // it closed
	}
	if d.peek != 0 {
		d.drawPeek(c, area)
		return
	}
	for i := max(d.lowest(area), 0); i < len(d.windows); i++ {
		if i == len(d.windows)-1 {
			d.drawGuide(c)
		}
		if w := d.windows[i]; w.visible {
			d.fading(c, w, func() {
				if !d.drawWobbly(c, w, area) {
					d.drawWindow(c, w, area)
				}
			})
		}
	}
}

func (d *Desk) drawWindow(c *paint2d.Context, w *Window, area image.Rectangle) {
	if d.secret && w.private {
		d.drawPrivate(c, w)
		return
	}
	if !w.clip.Empty() {
		if area = area.Intersect(w.clip); area.Empty() {
			return
		}
		c.Save()
		defer c.Restore()
		c.ClipRect(box(w.clip))
	}
	draw := func(s *Surface, at image.Point) { d.drawSurface(c, s, at, area) }
	if w.fullscreen || !w.ours && !w.tabbed() {
		w.each(draw)
		return
	}
	if !w.ours { // tabs over a window that draws its own frame
		f := w.frame()
		bar := image.Rect(f.Min.X, f.Min.Y, f.Max.X, f.Min.Y+barHeight)
		if area.Overlaps(bar) {
			c.Save()
			c.ClipRect(d.grid(bar, image.Point{}))
			c.BackdropBlur(d.grid(bar, image.Point{}), blur)
			d.drawBar(c, w, bar)
			c.Restore()
		}
		w.each(draw)
		return
	}
	if w.framed() {
		if area.Overlaps(w.frame().Inset(-w.reach())) {
			d.drawFramed(c, w, area, draw)
		}
	} else if f, r := w.frame(), w.rounding(); area.Overlaps(f.Inset(-shadowSize - shadowDrop)) {
		c.Save()
		if r > 0 {
			d.drawShadow(c, f, w.active)
			c.ClipRoundRect(d.grid(f, image.Point{}), r, r)
		} else {
			c.ClipRect(d.grid(f, image.Point{}))
		}
		bar := image.Rect(f.Min.X, f.Min.Y, f.Max.X, f.Min.Y+barHeight)
		if w.seen() {
			c.BackdropBlur(d.grid(f, image.Point{}), blur)
		} else if area.Overlaps(bar) {
			c.BackdropBlur(d.grid(bar, image.Point{}), blur)
		}
		if area.Overlaps(bar) {
			d.drawBar(c, w, bar)
		}
		w.surface.each(w.origin(), draw)
		c.Restore()
		if r > 0 { // a hair of light around it
			line := paint2d.StrokePaint(paint2d.RGBA(1, 1, 1, .12), 1)
			b := d.grid(f, image.Point{})
			c.DrawRoundRect(paint2d.XYWH(b.Min.X+.5, b.Min.Y+.5, b.Max.X-b.Min.X-1, b.Max.Y-b.Min.Y-1), r-.5, r-.5, line)
		}
	}
	for _, m := range w.menus {
		if m.shown {
			m.shell.each(draw)
		}
	}
}

func (d *Desk) drawBar(c *paint2d.Context, w *Window, bar image.Rectangle) {
	tint, text := barInactive, inkFaint
	if w.active {
		tint, text = barActive, ink
	}
	c.DrawRect(d.grid(bar, image.Point{}), paint2d.Fill(tint))
	room := float32(bar.Dx() - 2*(3*buttonWidth+8))
	title := w.Title
	if title == "" {
		title = w.App
	}
	if w.tabbed() {
		d.drawTabs(c, w, bar)
	} else if room > 20 {
		d.text(c, title, float32(bar.Min.X)+float32(bar.Dx())/2, float32(bar.Min.Y)+barHeight/2, room, text)
	}
	for b := buttonClose; b <= buttonMinimize; b++ {
		r := image.Rect(bar.Max.X-b*buttonWidth, bar.Min.Y, bar.Max.X-(b-1)*buttonWidth, bar.Max.Y)
		mark := text
		if d.hover.window == w && d.hover.button == b && (d.pressed.window == nil || d.pressed == d.hover) {
			back := paint2d.RGBA(1, 1, 1, .14)
			if b == buttonClose {
				back, mark = paint2d.RGB(.80, .22, .24), ink
			}
			c.DrawRect(d.grid(r, image.Point{}), paint2d.Fill(back))
		}
		x, y := float32(r.Min.X)+buttonWidth/2, float32(r.Min.Y)+barHeight/2
		sign := b
		if b == buttonMaximize && w.maximized {
			sign = buttonRestore
		}
		img := d.stamp(sign, 16, 16, func(c *paint2d.Context) { drawSign(c, sign, 8, 8) })
		c.DrawImageRectPaint(img, paint2d.XYWH(0, 0, float32(img.Width), float32(img.Height)), d.grid(image.Rect(0, 0, 16, 16).Add(image.Pt(int(x)-8, int(y)-8)), image.Pt(img.Width, img.Height)), paint2d.Fill(mark))
	}
}

// drawSign draws what is on a button, in white around x, y.
func drawSign(c *paint2d.Context, sign int, x, y float32) {
	line := paint2d.StrokePaint(paint2d.White, 1.3)
	switch sign {
	case buttonClose:
		p := paint2d.NewPath()
		p.MoveTo(x-4.5, y-4.5)
		p.LineTo(x+4.5, y+4.5)
		p.MoveTo(x+4.5, y-4.5)
		p.LineTo(x-4.5, y+4.5)
		c.DrawPath(p, line)
	case buttonMaximize:
		c.DrawRect(paint2d.XYWH(x-4.5, y-4.5, 9, 9), line)
	case buttonRestore:
		c.DrawRect(paint2d.XYWH(x-4.5, y-2.5, 7, 7), line)
		p := paint2d.NewPath()
		p.MoveTo(x-2, y-5)
		p.LineTo(x+5, y-5)
		p.LineTo(x+5, y+2)
		c.DrawPath(p, line)
	case buttonMinimize:
		c.DrawRect(paint2d.XYWH(x-4.5, y, 9, 1.3), paint2d.Fill(paint2d.White))
	}
}

// stamp gives a small picture, drawn once by the processor, which draws slanted lines
// smoothly, and kept, for each scale.
func (d *Desk) stamp(sign any, w, h int, draw func(*paint2d.Context)) *paint2d.Image {
	k := d.scale()
	name := [2]any{sign, k}
	if img := d.stamps[name]; img != nil {
		return img
	}
	img := paint2d.NewImage(int(math.Ceil(float64(float32(w)*k))), int(math.Ceil(float64(float32(h)*k))))
	c := paint2d.NewContext(img)
	c.Scale(k, k)
	draw(c)
	img.Touch()
	if d.stamps == nil {
		d.stamps = map[any]*paint2d.Image{}
	}
	d.stamps[name] = img
	return img
}

// text writes a line around a middle, shortened to a width.
func (d *Desk) text(c *paint2d.Context, text string, x, y, width float32, ink paint2d.Color) {
	k := d.scale()
	if d.faces[k] == nil {
		f, err := glyphs.NewFace(fonts.MediumTTF(), 0, 13*k)
		if err != nil {
			return
		}
		if d.faces == nil {
			d.faces = map[float32]*glyphs.Face{}
		}
		d.faces[k] = f
	}
	// The letters are made for the pixels of this screen, so they are drawn in these.
	f := d.faces[k]
	text = fit(f, text, width*k)
	left, top := x*k-f.Advance(text)/2, y*k-f.Height()/2
	if s := d.painting; s != nil { // at a whole pixel
		cx, cy := float32(s.area.Min.X)*k, float32(s.area.Min.Y)*k
		left, top = float32(math.Floor(float64(left-cx)))+cx, float32(math.Floor(float64(top-cy)))+cy
	}
	c.Save()
	c.Scale(1/k, 1/k)
	f.Draw(c, text, paint2d.Pt(left, top), ink)
	c.Restore()
}

// fit shortens text to a width.
func fit(f *glyphs.Face, text string, width float32) string {
	if f.Advance(text) <= width {
		return text
	}
	r := []rune(text)
	low, high := 0, len(r)
	for low < high {
		if n := (low + high + 1) / 2; f.Advance(string(r[:n])+"…") <= width {
			low = n
		} else {
			high = n - 1
		}
	}
	return string(r[:low]) + "…"
}

// newShadow paints the shadow of a small window. Drawn in nine parts it fits any.
func newShadow() *paint2d.Image {
	const side = 2*(shadowSize+corner) + 1
	img := paint2d.NewImage(side, side)
	half := float64(side) / 2
	for y := range side {
		for x := range side {
			// The distance to the window's rounded outline.
			dx := math.Max(math.Abs(float64(x)+.5-half)-.5, 0)
			dy := math.Max(math.Abs(float64(y)+.5-half)-.5, 0)
			out := math.Max(math.Hypot(dx, dy)-corner, 0) / shadowSize
			fall := math.Max(1-out, 0)
			img.Pix[4*(y*side+x)+3] = uint8(120 * fall * fall * fall)
		}
	}
	img.Touch()
	return img
}

func (d *Desk) drawShadow(c *paint2d.Context, f image.Rectangle, strong bool) {
	if d.shadow == nil {
		d.shadow = newShadow()
	}
	const edge = shadowSize + corner
	out := f.Add(image.Pt(0, shadowDrop)).Inset(-shadowSize)
	from := [4]float32{0, edge, edge + 1, 2*edge + 1}
	xs := [4]float32{float32(out.Min.X), float32(out.Min.X + edge), float32(out.Max.X - edge), float32(out.Max.X)}
	ys := [4]float32{float32(out.Min.Y), float32(out.Min.Y + edge), float32(out.Max.Y - edge), float32(out.Max.Y)}
	paint := paint2d.Paint{Opacity: 1}
	if !strong {
		paint.Opacity = .55
	}
	for j := range 3 {
		for i := range 3 {
			if i == 1 && j == 1 {
				continue // behind the window
			}
			c.DrawImageRectPaint(d.shadow, paint2d.Rect{Min: paint2d.Pt(from[i], from[j]), Max: paint2d.Pt(from[i+1], from[j+1])},
				paint2d.Rect{Min: paint2d.Pt(xs[i], ys[j]), Max: paint2d.Pt(xs[i+1], ys[j+1])}, paint)
		}
	}
}

func (d *Desk) setGuide(r *link.Rect) {
	now := image.Rectangle{}
	if r != nil {
		now = r.Image()
	}
	if now != d.guide {
		d.damage(d.guide)
		d.guide = now
		d.damage(now)
	}
}

func (d *Desk) drawGuide(c *paint2d.Context) {
	if d.guide.Empty() {
		return
	}
	r, fill, line := box(d.guide.Inset(8)), accent, accent
	fill.A, line.A = .22, .85
	c.DrawRoundRect(r, corner, corner, paint2d.Fill(fill))
	c.DrawRoundRect(r, corner, corner, paint2d.StrokePaint(line, 2))
}

// choice is the list of windows shown while going through them.
type choice struct {
	windows []*Window
	at      int
	area    image.Rectangle
	across  int
}

const (
	cellWidth  = 220
	cellHeight = 176
	cellGap    = 12
)

func (d *Desk) setChoice(to *link.Choice) {
	var now *choice
	if to != nil {
		now = &choice{at: -1}
		for i, id := range to.Windows {
			if w := d.window(id); w != nil {
				if i == to.At {
					now.at = len(now.windows)
				}
				now.windows = append(now.windows, w)
			}
		}
		n := len(now.windows)
		screen := d.used().area
		now.across = min(max(n, 1), max((screen.Dx()-80)/(cellWidth+cellGap), 1))
		size := image.Pt(now.across*(cellWidth+cellGap)+cellGap, (n+now.across-1)/now.across*(cellHeight+cellGap)+cellGap)
		at := screen.Min.Add(screen.Size().Sub(size).Div(2))
		now.area = image.Rectangle{Min: at, Max: at.Add(size)}
		if n == 0 {
			now = nil
		}
	}
	if d.choice != nil {
		d.damage(d.choice.area)
	}
	d.choice = now
	if now != nil {
		d.damage(now.area)
	}
}

func (d *Desk) drawChoice(c *paint2d.Context, area image.Rectangle) {
	l := d.choice
	if l == nil || !area.Overlaps(l.area) {
		return
	}
	c.Save()
	defer c.Restore()
	c.ClipRoundRect(box(l.area), 16, 16)
	c.BackdropBlur(box(l.area), blur)
	c.DrawRect(box(l.area), paint2d.Fill(paint2d.RGBA(.08, .10, .13, .70)))
	for i, w := range l.windows {
		x := l.area.Min.X + cellGap + i%l.across*(cellWidth+cellGap)
		y := l.area.Min.Y + cellGap + i/l.across*(cellHeight+cellGap)
		cell := image.Rect(x, y, x+cellWidth, y+cellHeight)
		if i == l.at {
			back := accent
			back.A = .35
			c.DrawRoundRect(box(cell), 10, 10, paint2d.Fill(back))
		}
		if w.surface == nil || !w.surface.drawn() {
			continue
		}
		size := w.geometry.Size()
		const wide, high = cellWidth - 20, cellHeight - 46
		k := min(wide/float32(max(size.X, 1)), high/float32(max(size.Y, 1)), 1)
		left := float32(x) + 10 + (wide-k*float32(size.X))/2
		top := float32(y) + 10 + (high-k*float32(size.Y))/2
		c.Save()
		c.Translate(left, top)
		c.Scale(k, k)
		c.ClipRect(paint2d.XYWH(0, 0, float32(size.X), float32(size.Y)))
		w.surface.each(image.Point{}.Sub(w.geometry.Min), func(s *Surface, at image.Point) {
			s.draw(c, box(image.Rectangle{Min: at, Max: at.Add(s.size)}))
		})
		c.Restore()
		name := w.Title
		if name == "" {
			name = w.App
		}
		c2 := ink
		if i != l.at {
			c2 = inkFaint
		}
		d.text(c, name, float32(x)+cellWidth/2, float32(y)+cellHeight-18, cellWidth-24, c2)
	}
}
