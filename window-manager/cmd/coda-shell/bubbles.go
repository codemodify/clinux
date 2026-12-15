package main

import (
	"log"
	"slices"
	"strconv"
	"time"

	"github.com/codemodify/codalinux/window-manager/internal/link"
	ui "goframework.io/desktop-ui"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// bubble is a small window that goes by itself: a notice, or how loud it is.
type bubble struct {
	win    *ui.Window
	notice *notice
	update func()
	stop   func() // its clock
	at     link.Point
}

const bubbleWidth, mostBubbles = 368, 4

// noticeLine is how a notice looks, in its own window and in the list.
func (s *shell) noticeLine(n *notice, short bool) widget.Component {
	app := muted(n.app)
	app.Truncate = widgets.TruncateEnd
	shut := newTile(style.IconClose, "", "Forget it", func() { s.unnotify(n.id, 2) })
	shut.height, shut.side = 22, 12
	top := line(8)
	if n.picture == nil {
		pic := s.pictures.of(n.icon)
		mark := newTile(style.IconBell, "", "", nil)
		mark.height = 22
		if pic != nil {
			mark.picture = pic
		}
		top.Add(mark)
	}
	top.AddFlex(app, 1)
	top.Add(muted(n.at.Format("15:04")))
	top.Add(shut)
	words := column(2)
	if n.title != "" {
		t := heading(n.title)
		t.Wrap = true
		words.Add(t)
	}
	if n.body != "" {
		words.Add(newWords(n.body, 5))
	}
	var middle widget.Component = words
	if n.picture != nil {
		image := newTile(0, "", "", nil)
		image.picture, image.side, image.height = n.picture, 48, 52
		l := widgets.NewRow(image).WithGap(4).WithAlign(layout.AlignStart)
		l.AddFlex(words, 1)
		middle = l
	}
	all := column(6, top, middle)
	var buttons []widget.Component
	for _, c := range n.choices {
		if c.id != "default" && c.label != "" && len(buttons) < 4 {
			b := newTile(0, c.label, "", func() { s.choose(n, c.id) })
			b.height, b.width = 28, 60
			b.on = true
			buttons = append(buttons, b)
		}
	}
	if len(buttons) > 0 {
		all.Add(widgets.NewWrap(buttons...))
	}
	return all
}

// press is what a click beside the buttons is for.
func (s *shell) press(n *notice) func() {
	for _, c := range n.choices {
		if c.id == "default" {
			return func() { s.choose(n, c.id) }
		}
	}
	return func() { s.hideNotice(n.id) }
}

func (s *shell) showNotice(n *notice) {
	on := s.screen().Area
	f := s.frame(s.noticeLine(n, false), round)
	f.press = s.press(n)
	b := &bubble{notice: n, at: link.Point{X: on.X + on.W - bubbleWidth - 8, Y: s.under()}}
	w, err := s.window("notification", link.Rect{X: b.at.X, Y: b.at.Y, W: bubbleWidth, H: 100}, f, round, true)
	if err != nil {
		log.Printf("a notification: %v", err)
		return
	}
	b.win = w
	s.shown = append(s.shown, b)
	w.OnResize(func(int, int) { s.app.Post(s.stack) })
	if n.stays > 0 {
		s.fade(b, n.stays, func() {
			s.hideNotice(n.id)
			if n.passing {
				s.unnotify(n.id, 1)
			}
		})
	}
	for len(s.shown) > mostBubbles {
		s.hideNotice(s.shown[0].notice.id)
	}
}

// fade ends a bubble after a time, but not while the pointer is on it.
func (s *shell) fade(b *bubble, after time.Duration, end func()) {
	if b.stop != nil {
		b.stop()
	}
	b.stop = b.win.AfterFunc(after, func() {
		if hovered(b.win.Content()) {
			s.fade(b, time.Second, end)
			return
		}
		end()
	})
}

func hovered(c widget.Component) bool {
	if h, ok := c.(interface{ Hovered() bool }); ok && h.Hovered() {
		return true
	}
	return slices.ContainsFunc(c.Children(), hovered)
}

// under is where the next one goes.
func (s *shell) under() int {
	y := s.screen().Area.Y + panelHeight + 8
	for _, b := range s.shown {
		_, h := b.win.Size()
		y = b.at.Y + h + 8
	}
	return y
}

// stack moves them together.
func (s *shell) stack() {
	on := s.screen().Area
	y := on.Y + panelHeight + 8
	for _, b := range s.shown {
		if b.win.Closed() {
			continue
		}
		if to := (link.Point{X: b.at.X, Y: y}); to != b.at {
			b.at = to
			platform.PlaceSurfaceAtScreen(b.win.Surface(), to.X, to.Y)
		}
		_, h := b.win.Size()
		y += h + 8
	}
}

// hideNotice takes it from the screen. It is still in the list.
func (s *shell) hideNotice(id uint32) {
	i := slices.IndexFunc(s.shown, func(b *bubble) bool { return b.notice.id == id })
	if i < 0 {
		return
	}
	b := s.shown[i]
	s.shown = slices.Delete(s.shown, i, i+1)
	if b.stop != nil {
		b.stop()
	}
	b.win.Close()
	s.stack()
}

// showLevel shows how loud or bright it is, when a key has changed it.
func (s *shell) showLevel(what string) {
	look := "sound"
	if what == "show brightness" {
		look = "power"
	}
	go func() { // the program that changes it was started just now
		time.Sleep(60 * time.Millisecond)
		s.machine.look(look)
		time.Sleep(90 * time.Millisecond)
		s.app.Post(func() { s.levelBubble(look == "sound") })
	}()
}

func (s *shell) levelBubble(sound bool) {
	if s.state.Locked {
		return
	}
	mark := newTile(markSun, "", "", nil)
	mark.side = 22
	bar := widgets.NewProgressBar(0)
	words := label("100%")
	update := func() {
		v := s.status.Light
		if sound {
			v = s.status.Volume
			mark.set(s.status.speaker(), "", "")
		}
		bar.Value = float32(max(v, 0)) / 100
		bar.Invalidate()
		words.Text = strconv.Itoa(max(v, 0)) + "%"
		if sound && s.status.Muted {
			words.Text = "Off"
		}
		words.Invalidate()
	}
	if old := s.level; old != nil {
		old.stop()
		old.win.Close()
	}
	l := line(10, mark)
	l.AddFlex(bar, 1)
	l.Add(words)
	update()
	on := s.screen().Area
	w, err := s.window("level", link.Rect{X: on.X + (on.W-280)/2, Y: on.Y + on.H - 120, W: 280, H: 54}, s.frame(l, round), round, false)
	if err != nil {
		log.Printf("the level: %v", err)
		return
	}
	b := &bubble{win: w, update: update}
	s.level = b
	b.stop = w.AfterFunc(1300*time.Millisecond, func() {
		if s.level == b {
			s.level = nil
		}
		w.Close()
	})
}

// arrangements are what a workspace can be arranged as, in words.
var arrangements = map[string][2]string{
	"stack":  {"Stacked", "Windows lie where they are put"},
	"tile":   {"Tiled", "One large, the others beside it"},
	"strip":  {"Strip", "Side by side, going on past the screen"},
	"stages": {"Stages", "One group in front, the others at the side"},
}

// arrangementBubble says for a moment how the windows are arranged now.
func (s *shell) arrangementBubble(name string) {
	say, ok := arrangements[name]
	if !ok || s.state.Locked {
		return
	}
	if old := s.level; old != nil {
		old.stop()
		old.win.Close()
	}
	col := column(2, heading(say[0]), muted(say[1]))
	on := s.screen().Area
	w, err := s.window("level", link.Rect{X: on.X + (on.W-360)/2, Y: on.Y + on.H - 140, W: 360, H: 80}, s.frame(col, round), round, false)
	if err != nil {
		log.Printf("the arrangement: %v", err)
		return
	}
	b := &bubble{win: w}
	s.level = b
	b.stop = w.AfterFunc(1300*time.Millisecond, func() {
		if s.level == b {
			s.level = nil
		}
		w.Close()
	})
}

// words is a text of a few lines at most.
type words struct {
	widget.Base
	text string
	most int
}

func newWords(text string, most int) *words {
	w := &words{text: text, most: most}
	w.Init(w)
	return w
}

func (w *words) lines(width float32) []string {
	f := w.Look().Font()
	all := f.Wrap(w.text, width)
	if len(all) > w.most {
		all = all[:w.most]
		all[w.most-1] = f.Fit(all[w.most-1]+"…", width)
	}
	return all
}

func (w *words) Measure(c layout.Constraints) paint2d.Point {
	width := c.MaxW
	if !c.HasMaxW() {
		width = style.Dip(w.Look(), 300)
	}
	return c.Constrain(paint2d.Pt(width, float32(len(w.lines(width)))*w.Look().Font().Height()))
}

func (w *words) Paint(ctx *paint2d.Context) {
	lk := w.Look()
	f := lk.Font()
	for i, l := range w.lines(w.LocalBounds().Dx()) {
		f.Draw(ctx, l, paint2d.Pt(0, float32(i)*f.Height()), lk.Palette().Text.WithAlpha(0.85))
	}
}
