package main

import (
	"fmt"
	"log"
	"maps"
	"slices"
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

// panel is the bar at an edge of a screen.
type panel struct {
	s      *shell
	screen talk.Screen
	win    *ui.Window
	bar    *bar
	prefs  panelPrefs
	// dragging is the order of the parts at the end while one is dragged.
	dragging []string
	thin     bool // hidden, but for a line at the edge that brings it back
	hover    bool // the pointer is on it
	start    *tile

	spaces []*tile
	tasks  map[uint32]*tile
	pins   map[string]*tile // apps kept on the panel with no window open
	trays  map[string]*tile

	applets    map[string]*tile            // by name
	appletRows map[string]*widgets.FlexBox // by place

	clock, film, language, network, bluetooth, sound, battery, bell, quick *tile
	media                                                                  *tile // what plays, and a click pauses it
	fold                                                                   *tile // opens the folded tray
	focus                                                                  *tile // the minutes of focus left
	recording, filming                                                     *tile // the microphone and a camera in use
}

// layPanels has one panel on each screen.
func (s *shell) layPanels() {
	here := map[string]bool{}
	strips := map[string]link.Edges{}
	pp := s.panelPrefs
	for _, x := range s.state.Screens {
		here[x.Name] = true
		full, edges := pp.place(x.Area, false)
		strips[x.Name] = edges
		old := s.panels[x.Name]
		// A hidden panel stays out while a window covers it and the pointer is elsewhere.
		thin := pp.Hide && !s.state.Locked && s.covered(x.Name, full) && (old == nil || !old.hover)
		if p := old; p != nil {
			if p.screen == x && !p.win.Closed() && p.prefs.equal(pp) && p.thin == thin {
				p.update()
				continue
			}
			p.close()
		}
		p, err := s.newPanel(x, pp, thin)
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
	s.layDocks(strips)
	if !maps.Equal(strips, s.strips) {
		s.strips = strips
		s.send(talk.Order{Strips: strips})
	}
}

func (p *panel) close() { p.win.Close() }

func (s *shell) newPanel(x talk.Screen, pp panelPrefs, thin bool) (*panel, error) {
	p := &panel{s: s, screen: x, prefs: pp, thin: thin, tasks: map[uint32]*tile{}, pins: map[string]*tile{}, trays: map[string]*tile{}, applets: map[string]*tile{}}
	p.bar = newBar(pp.edge())
	p.bar.hovered = func(in bool) { p.hovered(in) }
	at, _ := pp.place(x.Area, thin)
	corner := float32(0)
	if pp.Floating && !thin {
		corner = 10
	}
	if thin {
		p.bar.thin = true
		w, err := s.window("panel", at, p.bar, 0, false)
		if err != nil {
			return nil, err
		}
		p.win = w
		return p, nil
	}
	p.appletRows = map[string]*widgets.FlexBox{}
	for _, place := range []string{"start", "middle", "end"} {
		p.appletRows[place] = p.bar.line()
	}
	start := newTile(markApps, "", "Apps (Super)", func() { s.do("launcher") })
	p.start = start
	p.bar.start.Add(start)
	p.bar.start.Add(p.appletRows["start"])
	p.clock = newTile(0, "", "", func() { s.do("notices") })
	p.clock.strong = true

	settings := func(area string) func() { return func() { s.run(talk.Settings, area) } }
	p.film = newTile(style.IconVideo, "", "The screen or a window is being shared", func() {
		if s.state.Recording != "" {
			s.record() // stops it
		}
	})
	p.film.alert = true
	p.language = newTile(0, "", "", nil)
	p.language.do = func() { p.languages(paint2d.Pt(0, p.language.LocalBounds().Max.Y)) }
	p.network = newTile(markOffline, "", "", func() { s.do("quick network") })
	p.network.menu = func(paint2d.Point) { settings("network")() }
	p.bluetooth = newTile(markBluetooth, "", "", func() { s.do("quick") })
	p.bluetooth.menu = func(paint2d.Point) { settings("bluetooth")() }
	p.sound = newTile(style.IconVolume, "", "", func() { s.do("quick sound") })
	p.sound.middle = func() { go s.machine.mute() }
	p.sound.wheel = func(up bool) { s.louder(up) }
	p.battery = newTile(markBattery[10], "", "", func() { s.do("quick power") })
	p.recording = newTile(markMicrophone, "", "", settings("privacy"))
	p.filming = newTile(style.IconVideo, "", "", settings("privacy"))
	p.recording.on, p.filming.on = true, true
	p.bell = newTile(style.IconBell, "", "", func() { s.do("notices") })
	p.quick = newTile(markPower, "", "Quick settings (Super+A)", func() { s.do("quick") })
	p.media = newTile(style.IconPlay, "", "", func() { s.control("PlayPause") })
	p.media.widest = 200
	p.media.menu = func(at paint2d.Point) { p.mediaMenu(at) }
	p.focus = newTile(style.IconClock, "", "Focus: notifications wait", nil)
	p.focus.on = true
	p.focus.do = func() { s.focusMenu(p.focus, paint2d.Pt(0, p.focus.LocalBounds().Max.Y)) }
	p.fold = newTile(style.IconArrowUp, "", "Icons of apps", func() { s.toggle("tray", s.trayCard) })
	for _, id := range append(slices.Clone(endParts), "clock") {
		t := p.endTile(id)
		t.dragged = func(at paint2d.Point, done bool) { p.dragPart(id, at, done) }
	}
	p.arrangeEnd(pp.order())
	p.update()

	p.bar.menu = func(at paint2d.Point) { p.editMenu(at) }
	w, err := s.window("panel", at, p.bar, corner, false)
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
	text := now.Format("Mon 2 Jan  15:04")
	if p.prefs.upright() {
		text = now.Format("15:04")
	}
	p.clock.set(0, text, now.Format("Monday, 2 January 2006"))
	if p.s.focus != nil {
		p.update()
	}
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
	if p.thin {
		return
	}
	p.workspaces()
	p.windows()
	p.trayItems()
	p.appletTiles()

	show(p.film, s.state.Films > 0 || s.state.Recording != "")
	if s.state.Recording != "" {
		p.film.set(style.IconVideo, "", "The screen is being recorded: click to stop")
	} else {
		p.film.set(style.IconVideo, "", "The screen or a window is being shared")
	}
	show(p.recording, s.status.Recording != "")
	p.recording.set(markMicrophone, "", "Using the microphone: "+s.status.Recording)
	show(p.filming, s.status.Filming != "")
	p.filming.set(style.IconVideo, "", "Using the camera: "+s.status.Filming)
	on := p.prefs.shows
	show(p.start, on("apps"))
	show(p.clock, on("clock"))
	show(p.quick, on("quick"))
	show(p.network, on("network"))
	for _, c := range []struct {
		part string
		box  *widgets.FlexBox
	}{{"windows", p.bar.tasks}, {"tray", p.bar.tray}} {
		if c.box.Visible() != on(c.part) {
			c.box.SetVisible(on(c.part))
			p.bar.RequestLayout()
		}
	}
	show(p.focus, s.focus != nil)
	if s.focus != nil {
		text := s.focus.left(time.Now())
		if p.prefs.upright() {
			text = ""
		}
		p.focus.set(style.IconClock, text, "Focus until "+s.focus.until.Format("15:04")+": notifications wait")
	}
	pl := s.media.Now()
	show(p.media, on("media") && pl != nil)
	if pl != nil {
		mark, text, tip := look(pl)
		if p.prefs.upright() {
			text = ""
		}
		p.media.set(mark, text, tip)
	}
	show(p.language, on("language") && len(s.state.Languages) > 1)
	if i := s.state.Language; i >= 0 && i < len(s.state.Languages) {
		id := s.state.Languages[i]
		p.language.set(0, short(id), s.languageName(id)+" (Super+Space)")
	}
	st := s.status
	mark, name := st.network()
	p.network.set(mark, "", name)
	show(p.bluetooth, on("bluetooth") && st.Bluetooth && st.BlueOn)
	p.bluetooth.flag(&p.bluetooth.faded, st.BlueDevice == "")
	p.bluetooth.set(markBluetooth, "", st.bluetooth())
	show(p.sound, on("sound") && st.Sound)
	p.sound.set(st.speaker(), "", fmt.Sprintf("Volume %d%%", st.Volume))
	show(p.battery, on("battery") && st.Battery >= 0)
	if st.Battery >= 0 {
		percent := strconv.Itoa(st.Battery) + "%"
		if p.prefs.upright() { // too narrow for words
			percent = ""
		}
		p.battery.set(st.battery(), percent, st.power())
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
	show(p.bell, on("notifications") && (text != "" || s.quiet))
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
	dots := p.prefs.Spaces == "dots"
	for i, t := range p.spaces {
		if dots {
			t.set(style.IconDot, "", "Workspace "+strconv.Itoa(i+1))
			t.width, t.side = 16, 10
		} else {
			t.set(0, strconv.Itoa(i+1), "Workspace "+strconv.Itoa(i+1))
			t.width, t.side = 26, 0
		}
		show(t, i < last && p.prefs.shows("workspaces"))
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

// trayTile is an app's item of the tray: a click, a right click, the middle button
// and the wheel go to it.
func (s *shell) trayTile(t *tray, i *trayItem) *tile {
	b := newTile(0, "", "", nil)
	b.do = func() { t.press(i, b, paint2d.Pt(0, b.LocalBounds().Max.Y), "Activate") }
	b.menu = func(at paint2d.Point) { t.press(i, b, at, "ContextMenu") }
	b.middle = func() { t.press(i, b, paint2d.Point{}, "SecondaryActivate") }
	b.wheel = func(up bool) { t.wheel(i, up) }
	s.showTray(b, i)
	return b
}

func (s *shell) showTray(b *tile, i *trayItem) {
	pic, mark := i.is.dots, style.IconNone
	if pic == nil || i.is.icon != "" && s.pictures.of(i.is.icon) != nil {
		pic = s.pictures.of(i.is.icon)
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

// trayCard has the apps' items of a folded tray.
func (s *shell) trayCard() *card {
	if s.tray == nil {
		return nil
	}
	row := widgets.NewWrap()
	n := 0
	for _, i := range s.tray.items {
		if !i.is.hidden {
			row.Add(s.trayTile(s.tray, i))
			n++
		}
	}
	if n == 0 {
		return nil
	}
	return s.show(min(n, 6)*40+24, ((n+5)/6)*34+24, s.atEnd, row, nil)
}

func (p *panel) trayItems() {
	t := p.s.tray
	if t == nil {
		show(p.fold, false)
		return
	}
	folded := p.prefs.Fold
	n := 0
	for _, i := range t.items {
		if !i.is.hidden {
			n++
		}
	}
	show(p.fold, folded && n > 0 && p.prefs.shows("tray"))
	if folded {
		for name, b := range p.trays {
			p.bar.tray.Remove(b)
			delete(p.trays, name)
		}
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
			b = p.s.trayTile(t, i)
			p.trays[i.name] = b
			p.bar.tray.Add(b)
		}
		p.s.showTray(b, i)
	}
	for name, b := range p.trays {
		if !here[name] {
			p.bar.tray.Remove(b)
			delete(p.trays, name)
			p.bar.RequestLayout()
		}
	}
}

// bar lays the panel out along its edge: the clock is in the middle, and the windows
// have what is left. At the left or the right, the same runs from top to bottom.
type bar struct {
	widget.Base
	start, tasks, middle, tray, end *widgets.FlexBox

	edge    string
	thin    bool                   // only the line that brings a hidden panel back
	hovered func(in bool)          // the pointer came onto it, or left it
	menu    func(at paint2d.Point) // a right click where there is nothing else
}

func newBar(edge string) *bar {
	b := &bar{edge: edge}
	b.start, b.tasks, b.middle, b.tray, b.end = b.line(), b.line(), b.line(), b.line(), b.line()
	b.Init(b)
	for _, c := range []widget.Component{b.start, b.tasks, b.middle, b.tray, b.end} {
		b.Add(c)
	}
	return b
}

func (b *bar) upright() bool { return b.edge == "left" || b.edge == "right" }

// line is a row of parts, or a column on an upright panel.
func (b *bar) line() *widgets.FlexBox {
	if b.upright() {
		return widgets.NewColumn().WithGap(2).WithAlign(layout.AlignCenter)
	}
	return widgets.NewRow().WithGap(2).WithAlign(layout.AlignCenter)
}

func (b *bar) Measure(c layout.Constraints) paint2d.Point {
	if b.upright() {
		return c.Constrain(paint2d.Pt(style.Dip(b.Look(), panelWidth), c.MaxH))
	}
	return c.Constrain(paint2d.Pt(c.MaxW, style.Dip(b.Look(), panelHeight)))
}

func (b *bar) Arrange(r paint2d.Rect) {
	b.SetBounds(r)
	if b.thin {
		return
	}
	gap := style.Dip(b.Look(), 4)
	// Along the panel, and across it.
	along, across := r.Dx(), r.Dy()
	if b.upright() {
		along, across = across, along
	}
	long := func(c widget.Component) float32 {
		if !c.Visible() {
			return 0
		}
		if b.upright() {
			return c.Measure(layout.Constraints{MaxW: across, MaxH: along}).Y
		}
		return c.Measure(layout.Constraints{MaxW: along, MaxH: across}).X
	}
	put := func(c widget.Component, at, size float32) {
		if b.upright() {
			c.Arrange(paint2d.XYWH(0, at, across, max(size, 0)))
		} else {
			c.Arrange(paint2d.XYWH(at, 0, max(size, 0), across))
		}
	}
	start, middle, tray, end := long(b.start), long(b.middle), long(b.tray), long(b.end)
	put(b.start, gap, start)
	put(b.end, along-gap-end, end)
	put(b.tray, along-gap-end-tray, tray)
	center := min((along-middle)/2, along-2*gap-end-tray-middle)
	if b.upright() { // the clock just above the tray
		center = along - 3*gap - end - tray - middle
	}
	put(b.middle, center, middle)
	// Each window gets as much as the others when there are too many.
	from, room := 3*gap+start, center-4*gap-start
	kids := b.tasks.Children()
	if n := float32(len(kids)); n > 0 && !b.upright() {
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
	ink := paint2d.Fill(b.Look().Palette().Text.WithAlpha(0.10))
	switch b.edge {
	case "bottom":
		ctx.DrawRect(paint2d.XYWH(0, 0, r.Dx(), line), ink)
	case "left":
		ctx.DrawRect(paint2d.XYWH(r.Max.X-line, 0, line, r.Dy()), ink)
	case "right":
		ctx.DrawRect(paint2d.XYWH(0, 0, line, r.Dy()), ink)
	default:
		ctx.DrawRect(paint2d.XYWH(0, r.Max.Y-line, r.Dx(), line), ink)
	}
}

func (b *bar) MousePress(e widget.MouseEvent) bool {
	if e.Button == platform.ButtonRight && b.menu != nil {
		b.menu(e.Pos)
		return true
	}
	return e.Button == platform.ButtonLeft
}

func (b *bar) MouseEnter() {
	b.Base.MouseEnter()
	if b.hovered != nil {
		b.hovered(true)
	}
}

// hovered brings a hidden panel back when the pointer comes to its line, and hides it
// again a while after the pointer left it.
func (p *panel) hovered(in bool) {
	if !in || !p.prefs.Hide || p.hover {
		return
	}
	p.hover = true
	s := p.s
	s.layPanels()
	var check func()
	check = func() {
		now := s.panels[p.screen.Name]
		if now == nil || now.win.Closed() {
			return
		}
		if hovered(now.bar) || s.card != nil {
			now.win.AfterFunc(time.Second, check)
			return
		}
		now.hover, p.hover = false, false
		s.layPanels()
	}
	if now := s.panels[p.screen.Name]; now != nil {
		now.hover = true
		now.win.AfterFunc(2*time.Second, check)
	}
}

// editMenu changes the panel from the panel: its edge, how it shows, and its parts.
func (p *panel) editMenu(at paint2d.Point) {
	s := p.s
	pp := s.panelPrefs
	set := func(change func(*panelPrefs)) func() {
		return func() {
			next := pp
			next.Off = slices.Clone(pp.Off)
			change(&next)
			if err := s.savePanelPrefs(next); err != nil {
				log.Printf("the panel's settings: %v", err)
			}
		}
	}
	var edges, parts []*widgets.MenuItem
	for _, e := range panelEdges {
		e := e
		edges = append(edges, &widgets.MenuItem{Text: strings.ToUpper(e[:1]) + e[1:], Checked: pp.edge() == e,
			OnClick: set(func(n *panelPrefs) { n.Edge = e })})
	}
	for _, part := range panelParts {
		id := part.id
		parts = append(parts, &widgets.MenuItem{Text: part.title, Checked: pp.shows(id), OnClick: set(func(n *panelPrefs) {
			if n.shows(id) {
				n.Off = append(n.Off, id)
			} else {
				n.Off = slices.DeleteFunc(n.Off, func(o string) bool { return o == id })
			}
		})})
	}
	lines := []*widgets.MenuItem{
		{Text: "Edge of the screen", Submenu: edges},
		{Text: "Shown parts", Submenu: parts},
		{Text: "Floating", Checked: pp.Floating, OnClick: set(func(n *panelPrefs) { n.Floating = !n.Floating })},
		{Text: "Hide when a window covers it", Checked: pp.Hide, OnClick: set(func(n *panelPrefs) { n.Hide = !n.Hide })},
		{Text: "Icons of apps behind one button", Checked: pp.Fold, OnClick: set(func(n *panelPrefs) { n.Fold = !n.Fold })},
		{Text: "Workspaces as dots", Checked: pp.Spaces == "dots", OnClick: set(func(n *panelPrefs) {
			if n.Spaces == "dots" {
				n.Spaces = ""
			} else {
				n.Spaces = "dots"
			}
		})},
		{Separator: true},
		{Text: "Panel settings…", Icon: style.IconSettings, OnClick: func() { s.run(talk.Settings, "panel") }},
	}
	w := widget.ToWindow(p.bar, paint2d.RectPts(at, at)).Min
	widgets.ShowContextMenu(p.bar, w, lines...)
}

// title is what is shown of a window's title: nothing of a private window while the screen
// is filmed, so that the app's name stands in for it.
func (s *shell) title(w talk.Window) string {
	if w.Private && s.state.Films > 0 {
		return ""
	}
	return w.Title
}
