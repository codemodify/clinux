package main

import (
	"fmt"
	"log"
	"slices"
	"strconv"

	"github.com/codemodify/clinux/window-manager/internal/entries"
	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/style"
	paint2d "goframework.io/graphics-paint2d"
)

// appID is the app a window belongs to, as the panel keeps it pinned: its entry's ID,
// or what the window calls itself.
func (s *shell) appID(w talk.Window) string {
	if a := s.appOf(w.App); a != nil {
		return a.ID
	}
	return w.App
}

// appByID is an app's entry, if there is one.
func (s *shell) appByID(id string) *entries.App {
	for i := range s.apps {
		if s.apps[i].ID == id {
			return &s.apps[i]
		}
	}
	return nil
}

// panelApps are the apps of the panel in their order: those pinned first, then those
// with windows, each with its windows on this screen and workspace.
func (p *panel) panelApps() (ids []string, windows map[string][]talk.Window) {
	s := p.s
	windows = map[string][]talk.Window{}
	ids = slices.Clone(p.prefs.Pinned)
	for _, w := range s.state.Windows {
		if w.Space != s.state.Space || w.Screen != p.screen.Name && len(s.state.Screens) > 1 {
			continue
		}
		id := s.appID(w)
		windows[id] = append(windows[id], w)
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, windows
}

// windows puts the apps on the panel: a pinned app with no window is its picture, which
// starts it; each window is its own part, where its app is.
func (p *panel) windows() {
	s := p.s
	ids, windows := p.panelApps()
	if s.dockOn() && !s.dockPrefs.Bar { // the dock shows them
		ids, windows = nil, nil
	}
	var order []*tile
	here := map[uint32]bool{}
	pins := map[string]bool{}
	for _, id := range ids {
		if len(windows[id]) == 0 {
			order = append(order, p.pinTile(id))
			pins[id] = true
			continue
		}
		for _, w := range windows[id] {
			here[w.ID] = true
			order = append(order, p.windowTile(w))
		}
	}
	for id := range p.tasks {
		if !here[id] {
			delete(p.tasks, id)
		}
	}
	for id := range p.pins {
		if !pins[id] {
			delete(p.pins, id)
		}
	}
	// The count and the progress an app tells of go on each of its parts.
	for _, id := range ids {
		info := s.launchers[id]
		set := func(t *tile) {
			badge, progress := "", float32(-1)
			if info.count > 0 {
				badge = itoa(info.count)
			}
			if info.progress >= 0 && info.showProgress {
				progress = float32(info.progress)
			}
			if t.badge != badge || t.progress != progress {
				t.badge, t.progress = badge, progress
				t.Invalidate()
			}
			t.flag(&t.alert, info.urgent && !t.on)
		}
		if t := p.pins[id]; t != nil {
			set(t)
		}
		for _, w := range windows[id] {
			set(p.tasks[w.ID])
		}
	}
	kids := p.bar.tasks.Children()
	same := len(kids) == len(order)
	for i := 0; same && i < len(kids); i++ {
		same = kids[i] == order[i]
	}
	if !same {
		p.bar.tasks.ClearChildren()
		for _, t := range order {
			p.bar.tasks.Add(t)
		}
		p.bar.RequestLayout()
		p.bar.Invalidate()
	}
}

func itoa(n int) string {
	if n > 99 {
		return "99+"
	}
	return strconv.Itoa(n)
}

func (p *panel) pinTile(id string) *tile {
	s := p.s
	t := p.pins[id]
	if t == nil {
		t = newTile(style.IconWindows, "", id, func() { p.startApp(id) })
		t.height, t.pinned = 28, true
		t.menu = func(at paint2d.Point) { p.appMenu(t, id, 0, at) }
		p.pins[id] = t
	}
	name, pic := id, s.pictures.of(id)
	if a := s.appByID(id); a != nil {
		name = a.Name
		if p := s.pictures.of(a.Icon); p != nil {
			pic = p
		}
	}
	if t.picture != pic {
		t.picture = pic
		t.Invalidate()
	}
	mark := style.IconWindows
	if pic != nil {
		mark = style.IconNone
	}
	t.set(mark, "", name)
	return t
}

func (p *panel) windowTile(w talk.Window) *tile {
	s := p.s
	t := p.tasks[w.ID]
	if t == nil {
		id := w.ID
		t = newTile(0, "", "", func() { s.task(id) })
		t.widest, t.height = 190, 28
		t.middle = func() { s.send(talk.Order{Close: id}) }
		t.menu = func(at paint2d.Point) { p.appMenu(t, "", id, at) }
		t.hover = func(in bool) { p.preview(t, id, in) }
		p.tasks[w.ID] = t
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
	text := name
	if p.prefs.upright() { // the app's picture only
		text = ""
	}
	t.set(mark, text, name)
	t.flag(&t.on, w.Active)
	t.flag(&t.faded, w.Minimized)
	return t
}

func (p *panel) startApp(id string) {
	if a := p.s.appByID(id); a != nil {
		p.s.start(*a)
	} else {
		p.s.startWindowApp(id)
	}
}

// panelApp is what Super+Alt and a number do: the app in that place on the panel starts,
// or its window comes to the front, or the next of its windows, or it is put away.
func (s *shell) panelApp(n int) {
	p := s.panels[s.screen().Name]
	if p == nil || p.thin {
		for _, q := range s.panels {
			if !q.thin {
				p = q
			}
		}
	}
	if p == nil {
		return
	}
	ids, windows := p.panelApps()
	k := s.docks[p.screen.Name]
	if k != nil {
		ids, windows = k.dockApps()
	}
	if n < 1 || n > len(ids) {
		return
	}
	id := ids[n-1]
	list := windows[id]
	if len(list) == 0 {
		if k != nil {
			k.launch(id)
		} else {
			p.startApp(id)
		}
		return
	}
	if k != nil && len(list) > 1 && !slices.ContainsFunc(list, func(w talk.Window) bool { return w.Active }) {
		s.send(talk.Order{Activate: list[0].ID})
		return
	}
	for i, w := range list {
		if w.Active {
			if len(list) == 1 {
				s.send(talk.Order{Minimize: w.ID})
			} else {
				s.send(talk.Order{Activate: list[(i+1)%len(list)].ID})
			}
			return
		}
	}
	s.send(talk.Order{Activate: list[0].ID})
}

// setPinned keeps an app on the panel, or takes it off.
func (s *shell) setPinned(id string, on bool) {
	pp := s.panelPrefs
	pp.Off = slices.Clone(pp.Off)
	pp.Pinned = slices.DeleteFunc(slices.Clone(pp.Pinned), func(x string) bool { return x == id })
	if on {
		pp.Pinned = append(pp.Pinned, id)
	}
	if err := s.savePanelPrefs(pp); err != nil {
		log.Printf("the panel's settings: %v", err)
	}
}

// appMenu is a right click on an app of the panel, pinned or a window.
func (p *panel) appMenu(t *tile, id string, window uint32, at paint2d.Point) {
	if lines := p.s.appLines(id, window); len(lines) > 0 {
		p.s.hang(t, at, lines)
	}
}

// appLines are what a right click on an app shows, on the panel or the dock: what the app
// offers, keeping it, and for a window, what can be done to it.
func (s *shell) appLines(id string, window uint32) []*widgets.MenuItem {
	var w *talk.Window
	for i := range s.state.Windows {
		if s.state.Windows[i].ID == window {
			w = &s.state.Windows[i]
			id = s.appID(*w)
		}
	}
	var lines []*widgets.MenuItem
	if a := s.appByID(id); a != nil {
		app := *a
		if w != nil || len(s.windowsOf(id)) > 0 {
			lines = append(lines, &widgets.MenuItem{Text: "New window", Icon: style.IconNew, OnClick: func() { s.run(app.NewWindowCommand()...) }})
		} else {
			lines = append(lines, &widgets.MenuItem{Text: "Open " + app.Name, Icon: style.IconOpen, OnClick: func() { s.start(app) }})
		}
		for _, act := range app.Actions {
			act := act
			lines = append(lines, &widgets.MenuItem{Text: act.Name, OnClick: func() { s.run(app.ActionCommand(act)...) }})
		}
		pinned := slices.Contains(s.panelPrefs.Pinned, id)
		where := "the panel"
		if s.dockOn() {
			where = "the dock"
		}
		text := "Keep on " + where
		if pinned {
			text = "Take off " + where
		}
		lines = append(lines, &widgets.MenuItem{Separator: true}, &widgets.MenuItem{Text: text, Icon: style.IconPin, OnClick: func() { s.setPinned(id, !pinned) }},
			s.opensOnMenu(id))
		if s.dockOn() {
			lines = append(lines, s.groupMenu(id))
		}
	}
	if w != nil {
		wid := w.ID
		lines = append(lines, &widgets.MenuItem{Separator: true},
			&widgets.MenuItem{Text: "Put away", Icon: style.IconMinus, Disabled: w.Minimized, OnClick: func() { s.send(talk.Order{Minimize: wid}) }},
			s.toSpace(*w),
			&widgets.MenuItem{Text: "Take a picture of it", Icon: style.IconImage, OnClick: func() { s.picture(talk.Picture{Window: wid}) }},
			&widgets.MenuItem{Separator: true},
			&widgets.MenuItem{Text: "End task", Icon: style.IconStop, OnClick: func() { s.send(talk.Order{End: wid}) }},
			&widgets.MenuItem{Text: "Close", Icon: style.IconClose, OnClick: func() { s.send(talk.Order{Close: wid}) }})
	} else if list := s.windowsOf(id); len(list) > 0 {
		lines = append(lines, &widgets.MenuItem{Separator: true})
		for _, w := range list {
			wid := w.ID
			lines = append(lines, &widgets.MenuItem{Text: s.title(w), Icon: style.IconWindows, OnClick: func() { s.send(talk.Order{Activate: wid}) }})
		}
		first := list[0].ID
		lines = append(lines, &widgets.MenuItem{Text: "Show all its windows", Icon: style.IconGrid, OnClick: func() {
			s.send(talk.Order{Wish: &link.Wish{Window: first, What: "expose"}})
		}})
		lines = append(lines, &widgets.MenuItem{Separator: true}, &widgets.MenuItem{Text: "Close all", Icon: style.IconClose, OnClick: func() {
			for _, w := range list {
				s.send(talk.Order{Close: w.ID})
			}
		}})
	}
	return lines
}

// toSpace is the menu that moves a window to another workspace: those in use, and one
// more, at least four.
func (s *shell) toSpace(w talk.Window) *widgets.MenuItem {
	n := s.spacesShown()
	var sub []*widgets.MenuItem
	for i := 1; i <= n; i++ {
		sub = append(sub, &widgets.MenuItem{Text: fmt.Sprintf("Workspace %d", i), Disabled: i == w.Space, OnClick: func() {
			s.send(talk.Order{Wish: &link.Wish{Window: w.ID, What: "space", Space: i}})
		}})
	}
	return &widgets.MenuItem{Text: "Move to", Icon: style.IconWindows, Submenu: sub}
}

// windowsOf are an app's windows, on every workspace.
func (s *shell) windowsOf(id string) []talk.Window {
	var out []talk.Window
	for _, w := range s.state.Windows {
		if s.appID(w) == id {
			out = append(out, w)
		}
	}
	return out
}
