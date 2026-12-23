package main

import (
	"encoding/json"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/applet"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// anApplet is one turned on in Settings, and what it shows now.
type anApplet struct {
	m    applet.Manifest
	run  *applet.Running
	look applet.Look
}

// applets are those running, in the order the person put them.
type applets struct {
	on      []*anApplet
	prefsAt time.Time
	folders []string // where they are installed; tests change it
	keep    func(applet.Manifest, func(applet.Look)) *applet.Running
}

// readApplets starts those turned on and stops the others, when the person's choice or
// what is installed changed.
func (s *shell) readApplets(installedChanged bool) {
	a := &s.applets
	st, err := os.Stat(applet.PrefsFile())
	var at time.Time
	if err == nil {
		at = st.ModTime()
	}
	if at.Equal(a.prefsAt) && !installedChanged {
		return
	}
	a.prefsAt = at
	var prefs applet.Prefs
	if data, err := os.ReadFile(applet.PrefsFile()); err == nil {
		if err := json.Unmarshal(data, &prefs); err != nil {
			log.Printf("%s: %v", applet.PrefsFile(), err)
		}
	}
	folders := a.folders
	if folders == nil {
		folders = applet.Folders()
	}
	installed, wrong := applet.Installed(folders)
	for file, err := range wrong {
		log.Printf("the applet %s: %v", file, err)
	}
	var next []*anApplet
	for _, name := range prefs.On {
		i := slices.IndexFunc(installed, func(m applet.Manifest) bool { return m.Name == name })
		if i < 0 || slices.ContainsFunc(next, func(x *anApplet) bool { return x.m.Name == name }) {
			continue
		}
		m := installed[i]
		old := slices.IndexFunc(a.on, func(x *anApplet) bool { return x.m.Name == name })
		if old >= 0 && slices.Equal(a.on[old].m.Start(), m.Start()) {
			x := a.on[old]
			x.m = m
			next = append(next, x)
			continue
		}
		next = append(next, s.startApplet(m))
	}
	for _, x := range a.on {
		if !slices.Contains(next, x) {
			x.run.Stop()
		}
	}
	a.on = next
	s.statusChanged()
}

func (s *shell) startApplet(m applet.Manifest) *anApplet {
	x := &anApplet{m: m, look: applet.Look{Hidden: true}}
	keep := s.applets.keep
	if keep == nil {
		keep = applet.Keep
	}
	x.run = keep(m, func(l applet.Look) {
		s.app.Post(func() {
			x.look = l
			s.statusChanged()
		})
	})
	return x
}

// appletTiles puts the applets on the panel, each in its place.
func (p *panel) appletTiles() {
	s := p.s
	here := map[string]bool{}
	order := map[string][]*tile{}
	for _, x := range s.applets.on {
		name := x.m.Name
		t := p.applets[name]
		if t == nil {
			t = newTile(style.IconDot, "", "", nil)
			p.applets[name] = t
		}
		l := x.look
		t.do = func() {
			if l := x.look; l.Clicks || len(l.Menu) == 0 {
				x.run.Send(applet.Event{Do: "click"})
			} else {
				p.appletMenu(x, t, paint2d.Pt(0, t.LocalBounds().Max.Y))
			}
		}
		t.menu = func(at paint2d.Point) {
			if len(x.look.Menu) > 0 {
				p.appletMenu(x, t, at)
			}
		}
		t.middle = func() { x.run.Send(applet.Event{Do: "middle"}) }
		t.wheel = func(up bool) { x.run.Send(applet.Event{Do: "wheel", Up: up}) }
		mark, ok := style.ToolIconByName(l.Mark)
		var pic *picture
		if !ok && l.Icon != "" {
			pic = s.pictures.of(l.Icon)
		}
		if !ok && pic == nil && l.Text == "" {
			mark = style.IconDot
		}
		if t.picture != pic {
			t.picture = pic
			t.RequestLayout()
			t.Invalidate()
		}
		tip := l.Tip
		if tip == "" {
			tip = x.m.Title
		}
		t.set(mark, l.Text, tip)
		t.flag(&t.alert, l.Alert)
		t.flag(&t.faded, l.Faded)
		show(t, !l.Hidden)
		here[name] = true
		place := x.m.Place
		if place == "" || place == "dock" && !s.dockOn() {
			place = "end"
		}
		order[place] = append(order[place], t)
	}
	for name := range p.applets {
		if !here[name] {
			delete(p.applets, name)
		}
	}
	for place, row := range p.appletRows {
		kids := row.Children()
		same := len(kids) == len(order[place])
		for i := 0; same && i < len(kids); i++ {
			same = kids[i] == order[place][i]
		}
		if same {
			continue
		}
		row.ClearChildren()
		for _, t := range order[place] {
			row.Add(t)
		}
		p.bar.RequestLayout()
	}
}

// appletMenu opens an applet's menu, and tells it which line was chosen.
func (p *panel) appletMenu(x *anApplet, from *tile, at paint2d.Point) {
	p.s.hang(from, at, appletLines(x))
}

// appletLines are an applet's menu, telling it which line was chosen.
func appletLines(x *anApplet) []*widgets.MenuItem {
	var lines []*widgets.MenuItem
	for _, l := range x.look.Menu {
		if l.Separator {
			lines = append(lines, &widgets.MenuItem{Separator: true})
			continue
		}
		mark, _ := style.ToolIconByName(l.Mark)
		id := l.ID
		lines = append(lines, &widgets.MenuItem{Text: l.Text, Icon: mark, Checked: l.Checked, Disabled: l.Disabled,
			OnClick: func() { x.run.Send(applet.Event{Do: "menu", ID: id}) }})
	}
	return lines
}

// dockApplets are the applets that go in the dock: their mark at the dock's size, their
// words in a badge when short, else in the tip.
func (d *dock) dockApplets() []*tile {
	s := d.s
	var out []*tile
	side := float32(d.prefs.size())
	for _, x := range s.applets.on {
		if x.m.Place != "dock" || x.look.Hidden {
			continue
		}
		name := "applet " + x.m.Name
		t := d.apps[name]
		if t == nil {
			t = newTile(style.IconDot, "", "", nil)
			t.side, t.width, t.height, t.docked = side*0.6, side+12, side+12, d.bar
			d.apps[name] = t
		}
		x := x
		t.do = func() {
			if l := x.look; l.Clicks || len(l.Menu) == 0 {
				x.run.Send(applet.Event{Do: "click"})
			} else {
				widgets.ShowContextMenu(t, widget.ToWindow(t, t.LocalBounds()).Min, appletLines(x)...)
			}
		}
		t.menu = func(at paint2d.Point) {
			if len(x.look.Menu) > 0 {
				widgets.ShowContextMenu(t, widget.ToWindow(t, paint2d.RectPts(at, at)).Min, appletLines(x)...)
			}
		}
		t.middle = func() { x.run.Send(applet.Event{Do: "middle"}) }
		t.wheel = func(up bool) { x.run.Send(applet.Event{Do: "wheel", Up: up}) }
		l := x.look
		mark, ok := style.ToolIconByName(l.Mark)
		var pic *picture
		if !ok && l.Icon != "" {
			pic = s.pictures.of(l.Icon)
		}
		if !ok && pic == nil {
			mark = style.IconDot
		}
		t.picture = pic
		tip := l.Tip
		if tip == "" {
			tip = x.m.Title
		}
		if l.Text != "" && !strings.Contains(tip, l.Text) {
			tip = l.Text + ", " + tip
		}
		t.set(mark, "", tip)
		badge := ""
		if len([]rune(l.Text)) <= 4 {
			badge = l.Text
		}
		if t.badge != badge {
			t.badge = badge
			t.Invalidate()
		}
		t.flag(&t.alert, l.Alert)
		t.flag(&t.faded, l.Faded)
		out = append(out, t)
	}
	return out
}
