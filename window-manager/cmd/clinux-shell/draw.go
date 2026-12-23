package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/codemodify/clinux/window-manager/internal/entries"
	"goframework.io/desktop-ui/a11y"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
	svg "goframework.io/graphics-svg"
)

// picture is the picture of an app.
type picture struct {
	image  *paint2d.Image
	vector *svg.Picture
	plain  bool                     // one colour, that of the words
	kept   map[lookKey]*lookPicture // painted for the dock's looks
	main   paint2d.Color            // its main colour, once painted so
}

// pictures keeps what was read.
type pictures struct {
	icons *entries.Icons
	kept  map[string]*picture
}

// of is the picture with a name, or nil.
func (p *pictures) of(name string) *picture {
	if name == "" {
		return nil
	}
	if have, ok := p.kept[name]; ok {
		return have
	}
	got := open(p.icons.File(name))
	if p.kept == nil || len(p.kept) > 500 {
		p.kept = map[string]*picture{}
	}
	p.kept[name] = got
	return got
}

func open(file string) *picture {
	if file == "" {
		return nil
	}
	if st, err := os.Stat(file); err != nil || st.Size() > 4<<20 {
		return nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	if filepath.Ext(file) == ".svg" {
		v, err := svg.Parse(data)
		if err != nil {
			return nil
		}
		return &picture{vector: v, plain: strings.HasSuffix(file, "-symbolic.svg")}
	}
	img, err := paint2d.DecodePNG(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return &picture{image: img}
}

func (p *picture) draw(ctx *paint2d.Context, box paint2d.Rect, ink paint2d.Color) {
	switch {
	case p.vector != nil:
		w, h := p.vector.Size()
		whole := paint2d.XYWH(0, 0, w, h)
		if p.plain {
			p.vector.DrawMask(ctx, whole, box, ink)
		} else {
			p.vector.DrawInk(ctx, whole, box, ink)
		}
	case p.image != nil:
		// Not square: as large as fits.
		w, h := float32(p.image.Width), float32(p.image.Height)
		f := min(box.Dx()/w, box.Dy()/h)
		at := box.Center()
		ctx.DrawImageRect(p.image, paint2d.XYWH(0, 0, w, h), paint2d.XYWH(at.X-w*f/2, at.Y-h*f/2, w*f, h*f))
	}
}

// tile is something to click: a mark or a picture, and words.
type tile struct {
	widget.Base
	mark    style.ToolIcon
	picture *picture
	text    string
	tip     string
	strong  bool // bold words
	on      bool // in use
	alert   bool
	faded   bool
	raised  bool    // drawn as a key, on a face of its own
	upright bool    // the mark above the words
	height  float32 // 0 is the panel's
	width   float32 // at least
	widest  float32 // 0 is as wide as the words
	side    float32 // of the mark, 16 if 0
	do      func()
	menu    func(at paint2d.Point)
	middle  func()
	wheel   func(up bool)
	shift   func() // a click with Shift held
	looks   *dockLooks
	down    bool
	turned  float32
	// What an app tells of itself on its picture: a count, and how far a task is (0 to 1,
	// or below 0 for none).
	badge    string
	progress float32
	pinned   bool // an app kept on the panel with no window open
	// dots are an app's windows, up to four, drawn on the side of dotsAt, the dock's edge.
	dots   int
	dotsAt string
	// zoom is how much larger it is drawn, under the pointer on a dock that magnifies;
	// docked tells the dock where the pointer is on it.
	zoom   float32
	docked *dockBar
	// dragged hears the tile dragged, at a place of its window, and let go (done); a
	// drag is no click. pressed is where the button went down.
	dragged  func(at paint2d.Point, done bool)
	pressed  paint2d.Point
	dragging bool
	// dropped takes files dropped on it; dragOver hears them over it, and going.
	dropped  func(paths []string)
	dragOver func(over bool)
	asks     bool         // the app asks for the person, on the dock
	walk     func(by int) // on the dock with the keyboard: along it, or 0 to leave it
	hover    func(bool)   // the pointer came onto it, or left it
}

func newTile(mark style.ToolIcon, text, tip string, do func()) *tile {
	t := &tile{mark: mark, text: text, tip: tip, do: do, progress: -1}
	t.Init(t)
	return t
}

// set changes what it shows, and lays the window out again only if that is needed.
func (t *tile) set(mark style.ToolIcon, text, tip string) {
	if t.mark == mark && t.text == text && t.tip == tip {
		return
	}
	wider := t.text != text || (t.mark == 0) != (mark == 0)
	t.mark, t.text, t.tip = mark, text, tip
	if wider {
		t.RequestLayout()
	}
	t.Invalidate()
}

func (t *tile) flag(which *bool, to bool) {
	if *which != to {
		*which = to
		t.Invalidate()
	}
}

func (t *tile) Tooltip() string { return t.tip }

func (t *tile) font() *style.Font {
	if t.strong {
		return t.Look().BoldFont()
	}
	return t.Look().Font()
}

func (t *tile) zoomed() float32 {
	if t.zoom <= 0 {
		return 1
	}
	return t.zoom
}

func (t *tile) icon() float32 {
	if t.mark == style.IconNone && t.picture == nil {
		return 0
	}
	side := t.side
	if side == 0 {
		side = 16
	}
	return style.Dip(t.Look(), side*t.zoomed())
}

const tilePad, tileGap = 8, 6

func (t *tile) Measure(c layout.Constraints) paint2d.Point {
	lk := t.Look()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	words, icon := float32(0), t.icon()
	if t.text != "" {
		words = t.font().Advance(t.text) + 1
	}
	h := d(28)
	if t.height > 0 {
		h = d(t.height * t.zoomed())
	}
	w := max(words, icon)
	if !t.upright {
		w = words + icon
		if words > 0 && icon > 0 {
			w += d(tileGap)
		}
	}
	w += 2 * d(tilePad)
	if t.widest > 0 {
		w = min(w, d(t.widest))
	}
	return c.Constrain(paint2d.Pt(max(w, d(t.width*t.zoomed())), h))
}

func (t *tile) Paint(ctx *paint2d.Context) {
	lk, b := t.Look(), t.LocalBounds()
	p := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	ink := p.Text
	var face paint2d.Color
	switch {
	case t.alert:
		face, ink = p.Danger, style.Contrast(p.Danger)
	case t.on:
		face = p.Accent.WithAlpha(0.30)
	case t.raised:
		face = p.Text.WithAlpha(0.07)
	}
	if t.Hovered() && t.Enabled() && t.do != nil {
		f := float32(0.10)
		if t.down {
			f = 0.18
		}
		if face.A > 0 {
			ctx.DrawRoundRect(b, d(7), d(7), paint2d.Fill(face))
		}
		face = p.Text.WithAlpha(f)
	}
	if face.A > 0 {
		ctx.DrawRoundRect(b, d(7), d(7), paint2d.Fill(face))
	}
	if t.faded || !t.Enabled() {
		ink = ink.WithAlpha(0.55)
	}
	icon, f := t.icon(), t.font()
	text, words := "", float32(0)
	room := b.Dx() - 2*d(tilePad)
	if !t.upright && icon > 0 {
		room -= icon + d(tileGap)
	}
	if t.text != "" {
		text = f.Fit(t.text, room+1)
		words = f.Advance(text)
	}
	if t.upright {
		gap := float32(0)
		if text != "" {
			gap = d(tileGap)
		}
		y := (b.Dy() - icon - gap - f.Height()) / 2
		t.paintMark(ctx, paint2d.XYWH((b.Dx()-icon)/2, y, icon, icon), ink)
		f.Draw(ctx, text, paint2d.Pt((b.Dx()-words)/2, y+icon+gap), ink)
	} else {
		x := min(d(tilePad), max((b.Dx()-icon)/2, 0))
		if t.text == "" || t.widest == 0 && t.width > 0 { // in the middle of a wider one
			all := icon + words
			if icon > 0 && text != "" {
				all += d(tileGap)
			}
			x = max(x, (b.Dx()-all)/2)
		}
		t.paintMark(ctx, paint2d.XYWH(x, (b.Dy()-icon)/2, icon, icon), ink)
		if icon > 0 {
			x += icon + d(tileGap)
		}
		f.Draw(ctx, text, paint2d.Pt(x, (b.Dy()-f.Height())/2), ink)
	}
	t.paintBadge(ctx, b)
	t.paintDots(ctx, b)
	if t.Focused() && t.KeyNav() {
		lk.DrawFocusRing(ctx, b)
	}
}

// paintBadge draws an app's count at the top corner, and how far its task is along the
// bottom.
func (t *tile) paintBadge(ctx *paint2d.Context, b paint2d.Rect) {
	lk := t.Look()
	p := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	if t.progress >= 0 {
		w := b.Dx() - 2*d(6)
		ctx.DrawRoundRect(paint2d.XYWH(d(6), b.Dy()-d(4), w, d(2.5)), d(1.25), d(1.25), paint2d.Fill(p.Text.WithAlpha(0.2)))
		ctx.DrawRoundRect(paint2d.XYWH(d(6), b.Dy()-d(4), w*min(t.progress, 1), d(2.5)), d(1.25), d(1.25), paint2d.Fill(p.Accent))
	}
	if t.badge == "" {
		return
	}
	f := lk.BoldFont()
	tall := f.Height()
	w := max(f.Advance(t.badge)+d(6), tall)
	// On the corner of the app's picture, where it is drawn.
	x := min(d(tilePad), max((b.Dx()-t.icon())/2, 0)) + t.icon() - w*0.6
	box := paint2d.XYWH(min(x, b.Dx()-w), 0, w, tall)
	ctx.DrawRoundRect(box, tall/2, tall/2, paint2d.Fill(p.Danger))
	f.Draw(ctx, t.badge, paint2d.Pt(box.Min.X+(w-f.Advance(t.badge))/2, box.Min.Y), style.Contrast(p.Danger))
}

// paintDots draws a dot for each window of the app, by the edge the dock is on.
func (t *tile) paintDots(ctx *paint2d.Context, b paint2d.Rect) {
	n := min(t.dots, 4)
	if n == 0 {
		return
	}
	lk := t.Look()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	ink := lk.Palette().Text.WithAlpha(0.8)
	if t.on {
		ink = lk.Palette().Accent
	}
	if t.looks != nil && t.looks.Glow && t.picture != nil && t.picture.main.A > 0 {
		ink = t.picture.main // in the app's own colour
	}
	r, step := d(2), d(6)
	all := step * float32(n-1)
	for i := range n {
		along := float32(i)*step - all/2
		var c paint2d.Point
		switch t.dotsAt {
		case "left":
			c = paint2d.Pt(d(2.5), b.Dy()/2+along)
		case "right":
			c = paint2d.Pt(b.Dx()-d(2.5), b.Dy()/2+along)
		case "top":
			c = paint2d.Pt(b.Dx()/2+along, d(2.5))
		default:
			c = paint2d.Pt(b.Dx()/2+along, b.Dy()-d(2.5))
		}
		ctx.DrawCircle(c, r, paint2d.Fill(ink))
	}
}

func (t *tile) paintMark(ctx *paint2d.Context, box paint2d.Rect, ink paint2d.Color) {
	switch {
	case box.Empty():
	case t.picture != nil:
		if !t.paintDocked(ctx, box, ink) {
			t.picture.draw(ctx, box, ink)
		}
	case t.mark != style.IconNone:
		style.DrawIcon(t.Look(), ctx, box, t.mark, ink)
	}
}

func (t *tile) MouseEnter() {
	t.Base.MouseEnter()
	t.Invalidate()
	if t.hover != nil {
		t.hover(true)
	}
}

func (t *tile) MouseExit() {
	t.Base.MouseExit()
	t.down = false
	t.Invalidate()
	if t.docked != nil {
		t.docked.left()
	}
	if t.hover != nil {
		t.hover(false)
	}
}

func (t *tile) MouseMove(e widget.MouseEvent) bool {
	if t.down && t.dragged != nil {
		at := widget.ToWindow(t, paint2d.RectPts(e.Pos, e.Pos)).Min
		if !t.dragging && abs32(e.Pos.X-t.pressed.X)+abs32(e.Pos.Y-t.pressed.Y) > style.Dip(t.Look(), 8) {
			t.dragging = true
		}
		if t.dragging {
			t.dragged(at, false)
			return true
		}
	}
	if t.docked != nil {
		t.docked.moved(widget.ToWindow(t, paint2d.RectPts(e.Pos, e.Pos)).Min)
	}
	return false
}

func (t *tile) MousePress(e widget.MouseEvent) bool {
	switch {
	case !t.Enabled():
		return false
	case e.Button == platform.ButtonRight && t.menu != nil:
		t.menu(e.Pos)
	case e.Button == platform.ButtonMiddle && t.middle != nil:
		t.middle()
	case e.Button == platform.ButtonLeft && t.do != nil:
		t.down, t.pressed, t.dragging = true, e.Pos, false
		t.Invalidate()
	default:
		return false
	}
	return true
}

func (t *tile) MouseRelease(e widget.MouseEvent) bool {
	if e.Button != platform.ButtonLeft || !t.down {
		return false
	}
	t.down = false
	t.Invalidate()
	if t.dragging {
		t.dragging = false
		t.dragged(widget.ToWindow(t, paint2d.RectPts(e.Pos, e.Pos)).Min, true)
		return true
	}
	if t.LocalBounds().Contains(e.Pos) {
		if e.Mods&platform.ModShift != 0 && t.shift != nil {
			t.shift()
		} else {
			t.do()
		}
	}
	return true
}

// DropTypes are files, for a tile that takes them.
func (t *tile) DropTypes() []string {
	if t.dropped == nil {
		return nil
	}
	return []string{"text/uri-list"}
}

func (t *tile) Drop(e widget.DropEvent) bool {
	if t.dragOver != nil {
		t.dragOver(false)
	}
	if t.dropped == nil || len(e.Paths) == 0 {
		return false
	}
	t.dropped(e.Paths)
	return true
}

func (t *tile) DragOver(paint2d.Point) {
	if t.dragOver != nil {
		t.dragOver(true)
	}
}

func (t *tile) DragLeave() {
	if t.dragOver != nil {
		t.dragOver(false)
	}
}

func (t *tile) MouseWheel(e widget.MouseEvent) bool {
	if t.wheel == nil {
		return false
	}
	by := e.Scroll.Y
	if e.Precise { // a touchpad: pixels
		by /= style.Dip(t.Look(), 30)
	}
	if t.turned += by; t.turned >= 1 || t.turned <= -1 {
		t.wheel(t.turned < 0)
		t.turned = 0
	}
	return true
}

func (t *tile) KeyPress(e widget.KeyEvent) bool {
	if t.walk != nil {
		switch e.Key {
		case platform.KeyRight, platform.KeyDown:
			t.walk(1)
			return true
		case platform.KeyLeft, platform.KeyUp:
			t.walk(-1)
			return true
		case platform.KeyEscape:
			t.walk(0)
			return true
		case platform.KeyReturn, platform.KeySpace:
			if t.do != nil {
				t.walk(0)
				t.do()
			}
			return true
		}
	}
	if t.do != nil && t.Enabled() && (e.Key == platform.KeyReturn || e.Key == platform.KeySpace) {
		t.do()
		return true
	}
	return false
}

func (t *tile) Describe(n *a11y.Node) {
	n.Role = a11y.RoleButton
	n.Actions = n.Actions.With(a11y.ActionDefault)
	if n.Name = t.text; n.Name == "" {
		n.Name = t.tip
	}
}

func (t *tile) AccessibleAction(_ int, a a11y.Action) bool {
	if a != a11y.ActionDefault || t.do == nil {
		return false
	}
	t.do()
	return true
}

// row is a line of a list.
type row struct {
	picture *picture
	mark    style.ToolIcon
	title   string
	detail  string
	note    string // at the end
}

// rows is a list with one line chosen. The field above it has the keyboard.
type rows struct {
	widget.Base
	items  []row
	at     int
	hot    int
	top    float32 // how far it is scrolled, in lines
	tall   float32 // a line
	shows  int     // how many lines there is room for
	pick   func(i int)
	remove func(i int) // nil if they stay
	down   int
}

func newRows(tall float32, shows int, pick func(i int)) *rows {
	r := &rows{tall: tall, shows: shows, pick: pick, hot: -1, down: -1}
	r.Init(r)
	return r
}

func (r *rows) set(items []row) {
	r.items, r.at, r.top, r.hot = items, 0, 0, -1
	r.Invalidate()
}

func (r *rows) line() float32 { return style.Dip(r.Look(), r.tall) }

func (r *rows) Measure(c layout.Constraints) paint2d.Point {
	w := style.Dip(r.Look(), 200)
	if c.HasMaxW() {
		w = c.MaxW
	}
	return c.Constrain(paint2d.Pt(w, r.line()*float32(r.shows)))
}

func (r *rows) scroll(to float32) {
	r.top = max(0, min(to, float32(len(r.items)-r.shows)))
	r.Invalidate()
}

// move chooses another line.
func (r *rows) move(by int) {
	if len(r.items) == 0 {
		return
	}
	r.at = max(0, min(r.at+by, len(r.items)-1))
	if float32(r.at) < r.top {
		r.top = float32(r.at)
	}
	if bottom := float32(r.at + 1 - r.shows); bottom > r.top {
		r.top = bottom
	}
	r.Invalidate()
}

// key does what keys do to a list, for the field that has them.
func (r *rows) key(e widget.KeyEvent) bool {
	switch e.Key {
	case platform.KeyUp:
		r.move(-1)
	case platform.KeyDown:
		r.move(1)
	case platform.KeyPageUp:
		r.move(-r.shows)
	case platform.KeyPageDown:
		r.move(r.shows)
	case platform.KeyReturn:
		r.choose(r.at)
	case platform.KeyD:
		if r.remove == nil || r.at >= len(r.items) || e.Mods&platform.ModCtrl == 0 {
			return false
		}
		r.remove(r.at)
	default:
		return false
	}
	return true
}

func (r *rows) KeyPress(e widget.KeyEvent) bool { return r.key(e) }

func (r *rows) choose(i int) {
	if i >= 0 && i < len(r.items) {
		r.pick(i)
	}
}

func (r *rows) Paint(ctx *paint2d.Context) {
	lk, b, h := r.Look(), r.LocalBounds(), r.line()
	p := lk.Palette()
	d := func(v float32) float32 { return style.Dip(lk, v) }
	ctx.Save()
	defer ctx.Restore()
	ctx.ClipRect(b)
	f, small := lk.Font(), lk.MutedFont()
	for i := int(r.top); i < len(r.items); i++ {
		box := paint2d.XYWH(0, (float32(i)-r.top)*h, b.Dx(), h)
		if box.Min.Y >= b.Max.Y {
			break
		}
		it := &r.items[i]
		switch face := box.Inset(d(1)); i {
		case r.at:
			ctx.DrawRoundRect(face, d(7), d(7), paint2d.Fill(p.Accent.WithAlpha(0.32)))
		case r.hot:
			ctx.DrawRoundRect(face, d(7), d(7), paint2d.Fill(p.Text.WithAlpha(0.07)))
		}
		x, side := d(10), min(d(32), h-d(12))
		mark := paint2d.XYWH(x, box.Min.Y+(h-side)/2, side, side)
		if it.picture != nil {
			it.picture.draw(ctx, mark, p.Text)
		} else if it.mark != style.IconNone {
			style.DrawIcon(lk, ctx, mark.Inset(side*0.15), it.mark, p.Text)
		}
		if it.picture != nil || it.mark != style.IconNone {
			x += side + d(10)
		}
		end := b.Dx() - d(10)
		if it.note != "" {
			w := small.Advance(it.note)
			small.Draw(ctx, it.note, paint2d.Pt(end-w, box.Min.Y+(h-small.Height())/2), p.TextMuted)
			end -= w + d(10)
		}
		if it.detail == "" {
			f.Draw(ctx, f.Fit(it.title, end-x), paint2d.Pt(x, box.Min.Y+(h-f.Height())/2), p.Text)
			continue
		}
		y := box.Min.Y + (h-f.Height()-small.Height())/2
		f.Draw(ctx, f.Fit(it.title, end-x), paint2d.Pt(x, y), p.Text)
		small.Draw(ctx, small.Fit(it.detail, end-x), paint2d.Pt(x, y+f.Height()), p.TextMuted)
	}
	if len(r.items) > r.shows { // where in the list we are
		all := b.Dy() / float32(len(r.items))
		ctx.DrawRoundRect(paint2d.XYWH(b.Dx()-d(3), r.top*all, d(3), float32(r.shows)*all), d(1.5), d(1.5), paint2d.Fill(p.Text.WithAlpha(0.25)))
	}
}

func (r *rows) over(p paint2d.Point) int {
	if !r.LocalBounds().Contains(p) {
		return -1
	}
	if i := int(p.Y/r.line() + r.top); i < len(r.items) {
		return i
	}
	return -1
}

func (r *rows) hover(i int) {
	if r.hot != i {
		r.hot = i
		r.Invalidate()
	}
}

func (r *rows) MouseMove(e widget.MouseEvent) bool { r.hover(r.over(e.Pos)); return false }
func (r *rows) MouseExit()                         { r.Base.MouseExit(); r.hover(-1) }

func (r *rows) MousePress(e widget.MouseEvent) bool {
	if i := r.over(e.Pos); i >= 0 && e.Button == platform.ButtonLeft {
		r.at, r.down = i, i
		r.Invalidate()
		return true
	}
	return false
}

func (r *rows) MouseRelease(e widget.MouseEvent) bool {
	i := r.down
	r.down = -1
	if i >= 0 && r.over(e.Pos) == i {
		r.choose(i)
	}
	return i >= 0
}

func (r *rows) MouseWheel(e widget.MouseEvent) bool {
	by := e.Scroll.Y
	if e.Precise {
		by /= r.line()
	}
	r.scroll(r.top + by)
	return true
}

func (r *rows) Describe(n *a11y.Node) { n.Role = a11y.RoleList }
