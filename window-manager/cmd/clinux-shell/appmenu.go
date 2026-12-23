package main

import (
	"context"
	"log"
	"time"

	widgets "goframework.io/desktop-ui-widgets"
	paint2d "goframework.io/graphics-paint2d"
	dbus "goframework.io/system-dbus"
)

// The menus of the window in use, on the panel (on by default, the part "menus"): an app
// that says where its menus are (KDE's appmenu protocol, then com.canonical.dbusmenu on
// the session bus) has them shown here, one word for each, as macOS and KDE's global
// menu do. The display tells us where they are; the menus are read from the app.

// appMenus are the menus shown, and whose.
type appMenus struct {
	at   [2]string // the bus name and the path they are read from
	tops []menuTop
	row  *widgets.FlexBox
	// opened hears each menu hung, for tests.
	opened func(lines []*widgets.MenuItem)
}

// menuTop is one menu of the bar: its word, and its number in the app's layout.
type menuTop struct {
	id    int32
	title string
	t     *tile
}

// activeMenus is where the window in use has its menus, or nothing.
func (s *shell) activeMenus() [2]string {
	for _, w := range s.state.Windows {
		if w.Active && w.Menus != "" {
			return [2]string{w.Menus, w.MenusAt}
		}
	}
	return [2]string{}
}

// menus shows the menus of the window in use, reading them anew when it is another one.
func (p *panel) menus(on bool) {
	s, m := p.s, &p.appMenus
	s.offerMenus(on)
	at := [2]string{}
	if on && !p.prefs.upright() && s.bus != nil {
		at = s.activeMenus()
	}
	if at == m.at {
		return
	}
	m.at = at
	p.setMenus(nil)
	if at[0] == "" {
		return
	}
	bus := s.bus
	go func() {
		tops, err := readTops(bus, at)
		if err != nil {
			log.Printf("the menus of %s: %v", at[0], err)
			return
		}
		s.app.Post(func() {
			if m.at == at {
				p.setMenus(tops)
			}
		})
	}()
}

// readTops reads the words of the menu bar.
func readTops(bus *dbus.Conn, at [2]string) ([]menuTop, error) {
	ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
	defer done()
	var revision uint32
	var top entry
	if err := bus.Object(at[0], dbus.ObjectPath(at[1])).Call(ctx, menuIs+".GetLayout", int32(0), int32(1), []string{"label", "visible"}).Store(&revision, &top); err != nil {
		return nil, err
	}
	var tops []menuTop
	for _, k := range top.Kids {
		var e entry
		if k.Store(&e) != nil || len(tops) >= 20 {
			continue
		}
		if v, ok := e.Props["visible"]; ok && !value[bool](v) {
			continue
		}
		if title := unmark(value[string](e.Props["label"])); title != "" {
			tops = append(tops, menuTop{id: e.ID, title: title})
		}
	}
	return tops, nil
}

// setMenus puts the words of the menus on the panel.
func (p *panel) setMenus(tops []menuTop) {
	m := &p.appMenus
	for _, t := range m.tops {
		m.row.Remove(t.t)
	}
	m.tops = tops
	for i := range m.tops {
		top := &m.tops[i]
		top.t = newTile(0, top.title, "", nil)
		top.t.do = func() { p.openMenu(top) }
		m.row.Add(top.t)
	}
	m.row.SetVisible(len(tops) > 0)
	p.bar.RequestLayout()
}

// openMenu reads one menu as it is now, and hangs it under its word.
func (p *panel) openMenu(top *menuTop) {
	s, at, bus := p.s, p.appMenus.at, p.s.bus
	if bus == nil || at[0] == "" {
		return
	}
	go func() {
		ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		menu := bus.Object(at[0], dbus.ObjectPath(at[1]))
		menu.Call(ctx, menuIs+".AboutToShow", top.id) // some fill it only now
		var revision uint32
		var e entry
		if err := menu.Call(ctx, menuIs+".GetLayout", top.id, int32(-1), []string{}).Store(&revision, &e); err != nil {
			log.Printf("the menu %s: %v", top.title, err)
			return
		}
		lines := menuLines(e.Kids, 0, func(id int32) {
			go func() {
				ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
				defer done()
				menu.Call(ctx, menuIs+".Event", id, "clicked", dbus.MakeVariant(int32(0)), uint32(time.Now().Unix()))
			}()
		})
		if len(lines) > 0 {
			s.app.Post(func() {
				s.hang(top.t, paint2d.Pt(0, top.t.LocalBounds().Max.Y), lines)
				if p.appMenus.opened != nil {
					p.appMenus.opened(lines)
				}
			})
		}
	}()
}

// registrar is the name apps look for to know that the desktop shows their menus (Qt
// does, and then has no menu bar in its windows). The shell has it while the panel shows
// menus. Its methods are X11's and answer nothing.
const registrar = "com.canonical.AppMenu.Registrar"

// offerMenus has the registrar's name while the panel shows menus, and lets it go when not.
func (s *shell) offerMenus(on bool) {
	if s.bus == nil || on == s.registered {
		return
	}
	s.registered = on
	bus := s.bus
	if !s.exported {
		s.exported = true
		err := bus.Export("/com/canonical/AppMenu/Registrar", dbus.Interface{Name: registrar, Methods: map[string]any{
			"RegisterWindow":   func(window uint32, path dbus.ObjectPath) {},
			"UnregisterWindow": func(window uint32) {},
			"GetMenuForWindow": func(window uint32) (string, dbus.ObjectPath) { return "", "/" },
		}})
		if err != nil {
			log.Printf("menus: %v", err)
		}
	}
	go func() {
		var err error
		if on {
			err = ours(bus, registrar)
		} else {
			ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
			defer done()
			_, err = bus.ReleaseName(ctx, registrar)
		}
		if err != nil {
			log.Printf("menus: %v", err)
		}
	}()
}
