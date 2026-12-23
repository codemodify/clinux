package main

import (
	"fmt"
	"log"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/language"
	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	ui "goframework.io/desktop-ui"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

const panelHeight = 36

// panel is the bar at the top of a screen.
type panel struct {
	s      *shell
	screen talk.Screen
	win    *ui.Window
	bar    *bar

	spaces []*tile
	tasks  map[uint32]*tile
	trays  map[string]*tile

	applets    map[string]*tile            // by name
	appletRows map[string]*widgets.FlexBox // by place

	clock, film, language, network, bluetooth, sound, battery, bell *tile
	recording, filming                                              *tile // the microphone and a camera in use
}

// layPanels has one panel on each screen.
func (s *shell) layPanels() {
	here := map[string]bool{}
	strips := map[string]link.Edges{}
	for _, x := range s.state.Screens {
		here[x.Name] = true
		strips[x.Name] = link.Edges{Top: panelHeight}
		if p := s.panels[x.Name]; p != nil {
			if p.screen == x && !p.win.Closed() {
				p.update()
				continue
			}
			p.close()
		}
		p, err := s.newPanel(x)
		if err != nil {
			log.Printf("the panel of %s: %v", x.Name, err)
			continue
		}
		s.panels[x.Name] = p
	}
	for name, p := range s.panels {
		if !here[name] {
			p.close()
			delete(s.panels, name)
		}
	}
	if !maps.Equal(strips, s.strips) {
		s.strips = strips
		s.send(talk.Order{Strips: strips})
	}
}

func (p *panel) close() { p.win.Close() }

func (s *shell) newPanel(x talk.Screen) (*panel, error) {
	p := &panel{s: s, screen: x, tasks: map[uint32]*tile{}, trays: map[string]*tile{}, applets: map[string]*tile{}}
	p.bar = newBar()
	p.appletRows = map[string]*widgets.FlexBox{}
	for _, place := range []string{"start", "middle", "end"} {
		p.appletRows[place] = widgets.NewRow().WithGap(2).WithAlign(layout.AlignCenter)
	}
	start := newTile(markApps, "", "Apps (Super)", func() { s.do("launcher") })
	p.bar.start.Add(start)
	p.bar.start.Add(p.appletRows["start"])
	p.clock = newTile(0, "", "", func() { s.do("notices") })
	p.clock.strong = true
	p.bar.middle.Add(p.clock)
	p.bar.middle.Add(p.appletRows["middle"])

	settings := func(area string) func() { return func() { s.run(talk.Settings, area) } }
	p.film = newTile(style.IconVideo, "", "The screen or a window is being shared", nil)
	p.film.alert = true
	p.language = newTile(0, "", "", nil)
	p.language.do = func() { p.languages(paint2d.Pt(0, p.language.LocalBounds().Max.Y)) }
	p.network = newTile(markOffline, "", "", func() { s.do("quick") })
	p.network.menu = func(paint2d.Point) { settings("network")() }
	p.bluetooth = newTile(markBluetooth, "", "", func() { s.do("quick") })
	p.bluetooth.menu = func(paint2d.Point) { settings("bluetooth")() }
	p.sound = newTile(style.IconVolume, "", "", func() { s.do("quick") })
	p.sound.middle = func() { go s.machine.mute() }
	p.sound.wheel = func(up bool) { s.louder(up) }
	p.battery = newTile(markBattery[10], "", "", func() { s.do("quick") })
	p.recording = newTile(markMicrophone, "", "", settings("privacy"))
	p.filming = newTile(style.IconVideo, "", "", settings("privacy"))
	p.recording.on, p.filming.on = true, true
	p.bell = newTile(style.IconBell, "", "", func() { s.do("notices") })
	quick := newTile(markPower, "", "Quick settings (Super+A)", func() { s.do("quick") })
	p.bar.end.Add(p.appletRows["end"])
	for _, t := range []*tile{p.recording, p.filming, p.film, p.language, p.network, p.bluetooth, p.sound, p.battery, p.bell, quick} {
		p.bar.end.Add(t)
	}
	p.update()

	w, err := s.window("panel", link.Rect{X: x.Area.X, Y: x.Area.Y, W: x.Area.W, H: panelHeight}, p.bar, 0, false)
	if err != nil {
		return nil, err
	}
	p.win = w
	p.tick()
	return p, nil
}

// tick shows the time, and again when it changes.
func (p *panel) tick() {
	now := time.Now()
	p.clock.set(0, now.Format("Mon 2 Jan  15:04"), now.Format("Monday, 2 January 2006"))
	p.win.AfterFunc(now.Truncate(time.Minute).Add(time.Minute+20*time.Millisecond).Sub(now), p.tick)
}

func show(t *tile, on bool) {
	if t.Visible() != on {
		t.SetVisible(on)
		t.RequestLayout()
	}
}

// update brings everything up to date. What has not changed is left as it is, so that
// nothing flickers.
func (p *panel) update() {
	s := p.s
	p.workspaces()
	p.windows()
	p.trayItems()
	p.appletTiles()

	show(p.film, s.state.Films > 0)
	show(p.recording, s.status.Recording != "")
	p.recording.set(markMicrophone, "", "Using the microphone: "+s.status.Recording)
	show(p.filming, s.status.Filming != "")
	p.filming.set(style.IconVideo, "", "Using the camera: "+s.status.Filming)
	show(p.language, len(s.state.Languages) > 1)
	if i := s.state.Language; i >= 0 && i < len(s.state.Languages) {
		id := s.state.Languages[i]
		p.language.set(0, short(id), s.languageName(id)+" (Super+Space)")
	}
	st := s.status
	mark, name := st.network()
	p.network.set(mark, "", name)
	show(p.bluetooth, st.Bluetooth && st.BlueOn)
	p.bluetooth.flag(&p.bluetooth.faded, st.BlueDevice == "")
	p.bluetooth.set(markBluetooth, "", st.bluetooth())
	show(p.sound, st.Sound)
	p.sound.set(st.speaker(), "", fmt.Sprintf("Volume %d%%", st.Volume))
	show(p.battery, st.Battery >= 0)
	if st.Battery >= 0 {
		p.battery.set(st.battery(), strconv.Itoa(st.Battery)+"%", st.power())
		p.battery.flag(&p.battery.alert, st.Battery <= 10 && !st.Charging)
	}
	bell := style.IconBell
	if s.quiet {
		bell = style.IconBellOff
	}
	text, tip := "", "Nothing new"
	if n := len(s.notices); n > 0 {
		text, tip = strconv.Itoa(n), plural(n, "notification")
	}
	p.bell.set(bell, text, tip)
	show(p.bell, text != "" || s.quiet)
}

func plural(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return strconv.Itoa(n) + " " + what
}

// short is a language as the panel shows it: "US", "Pinyin".
func short(id string) string {
	if method := language.Method(id); method != "" {
		r := []rune(method)
		return strings.ToUpper(string(r[:1])) + string(r[1:min(len(r), 8)])
	}
	id, _, _ = strings.Cut(id, ":")
	return strings.ToUpper(id)
}

func (st status) network() (style.ToolIcon, string) {
	switch {
	case st.Net == "wifi":
		return markWifi[max(min(st.Bars, 3), 0)], "Wi-Fi: " + st.Wifi
	case st.Net == "wired":
		return markWired, "Wired"
	}
	return markOffline, "Not connected"
}

func (st status) bluetooth() string {
	switch {
	case !st.BlueOn:
		return "Bluetooth is off"
	case st.BlueDevice != "":
		return st.BlueDevice
	}
	return "Bluetooth"
}

func (st status) speaker() style.ToolIcon {
	if st.Muted || st.Volume == 0 {
		return style.IconMute
	}
	return style.IconVolume
}

func (st status) battery() style.ToolIcon {
	i := (st.Battery + 5) / 10
	if st.Charging {
		return markCharging[i]
	}
	return markBattery[i]
}

func (st status) power() string {
	if st.Charging {
		return fmt.Sprintf("Battery %d%%, plugged in", st.Battery)
	}
	return fmt.Sprintf("Battery %d%%", st.Battery)
}

// workspaces are those with windows, the one on the screens, and one more.
func (p *panel) workspaces() {
	s := p.s
	last := s.state.Space
	busy := map[int]bool{}
	for _, w := range s.state.Windows {
		busy[w.Space] = true
		last = max(last, w.Space)
	}
	for len(p.spaces) < last {
		n := len(p.spaces) + 1
		t := newTile(0, strconv.Itoa(n), "Workspace "+strconv.Itoa(n), func() { s.send(talk.Order{Visit: n}) })
		t.width, t.height = 26, 26
		t.wheel = s.turn
		p.spaces = append(p.spaces, t)
		p.bar.start.Add(t)
		p.bar.RequestLayout()
	}
	for i, t := range p.spaces {
		show(t, i < last)
		t.flag(&t.on, i+1 == s.state.Space)
		t.flag(&t.faded, !busy[i+1] && i+1 != s.state.Space)
	}
}

// turn goes to the workspace before or after.
func (s *shell) turn(up bool) {
	to := s.state.Space + 1
	if up {
		to -= 2
	}
	if to >= 1 && to <= 10 {
		s.send(talk.Order{Visit: to})
	}
}

// windows are those of this workspace on this screen.
func (p *panel) windows() {
	s := p.s
	here, changed := map[uint32]bool{}, false
	for _, w := range s.state.Windows {
		if w.Space != s.state.Space || w.Screen != p.screen.Name && len(s.state.Screens) > 1 {
			continue
		}
		here[w.ID] = true
		t := p.tasks[w.ID]
		if t == nil {
			id := w.ID
			t = newTile(0, "", "", func() { s.task(id) })
			t.widest, t.height = 190, 28
			t.middle = func() { s.send(talk.Order{Close: id}) }
			t.menu = func(at paint2d.Point) { p.taskMenu(t, id, at) }
			p.tasks[w.ID] = t
			p.bar.tasks.Add(t)
			changed = true
		}
		name := s.title(w)
		app := s.appOf(w.App)
		// A title that only repeats the app's id, as "office-calculator", says less than its name.
		if (name == "" || name == w.App) && app != nil {
			name = app.Name
		}
		if name == "" {
			name = w.App
		}
		var pic *picture
		if app != nil {
			pic = s.pictures.of(app.Icon)
		}
		if pic == nil {
			pic = s.pictures.of(w.App)
		}
		mark := style.IconWindows
		if pic != nil {
			mark = style.IconNone
		}
		if t.picture != pic {
			t.picture = pic
			t.Invalidate()
		}
		t.set(mark, name, name)
		t.flag(&t.on, w.Active)
		t.flag(&t.faded, w.Minimized)
	}
	for id, t := range p.tasks {
		if !here[id] {
			p.bar.tasks.Remove(t)
			delete(p.tasks, id)
			changed = true
		}
	}
	if changed {
		p.bar.RequestLayout()
		p.bar.Invalidate()
	}
}

// task brings a window to the front, or puts it away if it is there.
func (s *shell) task(id uint32) {
	for _, w := range s.state.Windows {
		if w.ID != id {
			continue
		}
		if w.Active {
			s.send(talk.Order{Minimize: id})
		} else {
			s.send(talk.Order{Activate: id})
		}
	}
}

func (p *panel) taskMenu(t *tile, id uint32, at paint2d.Point) {
	s := p.s
	var lines []*widgets.MenuItem
	for _, w := range s.state.Windows {
		if w.ID != id {
			continue
		}
		if a := s.appOf(w.App); a != nil {
			app := *a
			lines = append(lines, &widgets.MenuItem{Text: "New window", Icon: style.IconNew, OnClick: func() { s.run(app.NewWindowCommand()...) }})
		}
		lines = append(lines, &widgets.MenuItem{Text: "Put away", Icon: style.IconMinus, Disabled: w.Minimized, OnClick: func() { s.send(talk.Order{Minimize: id}) }},
			&widgets.MenuItem{Text: "Take a picture of it", Icon: style.IconImage, OnClick: func() { s.picture(talk.Picture{Window: id}) }},
			&widgets.MenuItem{Separator: true},
			&widgets.MenuItem{Text: "Close", Icon: style.IconClose, OnClick: func() { s.send(talk.Order{Close: id}) }})
	}
	if len(lines) > 0 {
		s.hang(t, at, lines)
	}
}

// hang opens a menu under the panel, where its part from was pressed.
func (s *shell) hang(from widget.Component, at paint2d.Point, lines []*widgets.MenuItem) {
	w := widget.ToWindow(from, paint2d.RectPts(at, at)).Min
	w.Y = style.Dip(s.app.Look(), panelHeight+4)
	widgets.ShowContextMenu(from, w, lines...)
}

func (p *panel) languages(at paint2d.Point) {
	var lines []*widgets.MenuItem
	for i, id := range p.s.state.Languages {
		lines = append(lines, &widgets.MenuItem{Text: p.s.languageName(id), Checkable: true, RadioGroup: "language", Checked: i == p.s.state.Language,
			OnClick: func() { p.s.send(talk.Order{Language: &i}) }})
	}
	lines = append(lines, &widgets.MenuItem{Separator: true}, &widgets.MenuItem{Text: "Languages…", Icon: style.IconSettings, OnClick: func() { p.s.run(talk.Settings, "language") }})
	p.s.hang(p.language, at, lines)
}

func (p *panel) trayItems() {
	t := p.s.tray
	if t == nil {
		return
	}
	here := map[string]bool{}
	for _, i := range t.items {
		if i.is.hidden {
			continue
		}
		here[i.name] = true
		b := p.trays[i.name]
		if b == nil {
			b = newTile(0, "", "", nil)
			b.do = func() { t.press(i, b, paint2d.Pt(0, b.LocalBounds().Max.Y), "Activate") }
			b.menu = func(at paint2d.Point) { t.press(i, b, at, "ContextMenu") }
			b.middle = func() { t.press(i, b, paint2d.Point{}, "SecondaryActivate") }
			b.wheel = func(up bool) { t.wheel(i, up) }
			p.trays[i.name] = b
			p.bar.tray.Add(b)
		}
		pic, mark := i.is.dots, style.IconNone
		if pic == nil || i.is.icon != "" && p.s.pictures.of(i.is.icon) != nil {
			pic = p.s.pictures.of(i.is.icon)
		}
		if pic == nil {
			mark = style.IconDot
		}
		if b.picture != pic {
			b.picture = pic
			b.RequestLayout()
			b.Invalidate()
		}
		b.set(mark, "", i.is.title)
	}
	for name, b := range p.trays {
		if !here[name] {
			p.bar.tray.Remove(b)
			delete(p.trays, name)
			p.bar.RequestLayout()
		}
	}
}

// bar lays the panel out: the clock is in the middle of the screen, and the windows have
// what is left of it.
type bar struct {
	widget.Base
	start, tasks, middle, tray, end *widgets.FlexBox
}

func newBar() *bar {
	line := func() *widgets.FlexBox { return widgets.NewRow().WithGap(2).WithAlign(layout.AlignCenter) }
	b := &bar{start: line(), tasks: line(), middle: line(), tray: line(), end: line()}
	b.Init(b)
	for _, c := range []widget.Component{b.start, b.tasks, b.middle, b.tray, b.end} {
		b.Add(c)
	}
	return b
}

func (b *bar) Measure(c layout.Constraints) paint2d.Point {
	return c.Constrain(paint2d.Pt(c.MaxW, style.Dip(b.Look(), panelHeight)))
}

func (b *bar) Arrange(r paint2d.Rect) {
	b.SetBounds(r)
	gap := style.Dip(b.Look(), 4)
	w, h := r.Dx(), r.Dy()
	wide := func(c widget.Component) float32 { return c.Measure(layout.Constraints{MaxW: w, MaxH: h}).X }
	put := func(c widget.Component, x, w float32) { c.Arrange(paint2d.XYWH(x, 0, max(w, 0), h)) }
	start, middle, tray, end := wide(b.start), wide(b.middle), wide(b.tray), wide(b.end)
	put(b.start, gap, start)
	put(b.end, w-gap-end, end)
	put(b.tray, w-gap-end-tray, tray)
	center := min((w-middle)/2, w-2*gap-end-tray-middle)
	put(b.middle, center, middle)
	// Each window gets as much as the others when there are too many.
	from, room := 3*gap+start, center-4*gap-start
	kids := b.tasks.Children()
	if n := float32(len(kids)); n > 0 {
		each := style.Dip(b.Look(), 190)
		if room < n*(each+gap) {
			each = room/n - gap
		}
		for _, c := range kids {
			c.(*tile).widest = max(each/style.Dip(b.Look(), 1), 1)
		}
	}
	put(b.tasks, from, room)
}

func (b *bar) Paint(ctx *paint2d.Context) {
	r := b.LocalBounds()
	line := style.Dip(b.Look(), 1)
	ctx.DrawRect(paint2d.XYWH(0, r.Max.Y-line, r.Dx(), line), paint2d.Fill(b.Look().Palette().Text.WithAlpha(0.10)))
}

func (b *bar) MousePress(e widget.MouseEvent) bool { return e.Button == platform.ButtonLeft }

// title is what is shown of a window's title: nothing of a private window while the screen
// is filmed, so that the app's name stands in for it.
func (s *shell) title(w talk.Window) string {
	if w.Private && s.state.Films > 0 {
		return ""
	}
	return w.Title
}
