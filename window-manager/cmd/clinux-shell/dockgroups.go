package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/codemodify/clinux/window-manager/internal/link"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/style"
	paint2d "goframework.io/graphics-paint2d"
)

// dockGroup is a sub-dock: apps kept behind one picture on the dock, which opens a small
// dock of their own. An app of a group with windows open shows on the dock too.
type dockGroup struct {
	Name string   `json:"name"`
	Apps []string `json:"apps"`
}

func sameGroups(a, b []dockGroup) bool {
	return slices.EqualFunc(a, b, func(x, y dockGroup) bool { return x.Name == y.Name && slices.Equal(x.Apps, y.Apps) })
}

// groupOf is the group an app is in, or -1.
func (dp dockPrefs) groupOf(id string) int {
	return slices.IndexFunc(dp.Groups, func(g dockGroup) bool { return slices.Contains(g.Apps, id) })
}

// saveDockPrefs writes the dock's settings, as Settings does, and lays the docks again.
func (s *shell) saveDockPrefs(dp dockPrefs) error {
	data, err := json.MarshalIndent(dp, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(dockFile()), 0o700)
	}
	if err == nil {
		err = os.WriteFile(dockFile()+".new", append(data, '\n'), 0o600)
	}
	if err == nil {
		err = os.Rename(dockFile()+".new", dockFile())
	}
	if err != nil {
		return err
	}
	if st, err := os.Stat(dockFile()); err == nil {
		s.dockAt = st.ModTime()
	}
	s.dockPrefs = dp
	s.layPanels()
	return nil
}

// putInGroup moves an app into a group, a new one at -1, or out of every group at -2.
func (s *shell) putInGroup(id string, to int) {
	dp := s.dockPrefs
	groups := make([]dockGroup, 0, len(dp.Groups)+1)
	for _, g := range dp.Groups {
		g.Apps = slices.DeleteFunc(slices.Clone(g.Apps), func(x string) bool { return x == id })
		groups = append(groups, g)
	}
	switch {
	case to == -1:
		name := "Group"
		for n := 2; slices.ContainsFunc(groups, func(g dockGroup) bool { return g.Name == name }); n++ {
			name = fmt.Sprintf("Group %d", n)
		}
		groups = append(groups, dockGroup{Name: name, Apps: []string{id}})
	case to >= 0 && to < len(groups):
		groups[to].Apps = append(groups[to].Apps, id)
	}
	groups = slices.DeleteFunc(groups, func(g dockGroup) bool { return len(g.Apps) == 0 })
	if len(groups) == 0 {
		groups = nil
	}
	dp.Groups = groups
	if err := s.saveDockPrefs(dp); err != nil {
		s.sayBubble("Dock", err.Error())
	}
}

// groupMenu is the choice of the group an app is kept in on the dock.
func (s *shell) groupMenu(id string) *widgets.MenuItem {
	in := s.dockPrefs.groupOf(id)
	var sub []*widgets.MenuItem
	for i, g := range s.dockPrefs.Groups {
		sub = append(sub, &widgets.MenuItem{Text: g.Name, RadioGroup: "group " + id, Checked: i == in, OnClick: func() { s.putInGroup(id, i) }})
	}
	if len(sub) > 0 {
		sub = append(sub, &widgets.MenuItem{Separator: true})
	}
	sub = append(sub, &widgets.MenuItem{Text: "A new group", Icon: style.IconNew, OnClick: func() { s.putInGroup(id, -1) }})
	if in >= 0 {
		sub = append(sub, &widgets.MenuItem{Text: "Out of " + s.dockPrefs.Groups[in].Name, OnClick: func() { s.putInGroup(id, -2) }})
	}
	return &widgets.MenuItem{Text: "Group on the dock", Icon: style.IconGrid, Submenu: sub}
}

// groupTile is a group's picture on the dock.
func (d *dock) groupTile(i int, g dockGroup) *tile {
	key := "group " + g.Name
	t := d.groups[key]
	if t == nil {
		side := float32(d.prefs.size())
		t = newTile(style.IconGrid, "", g.Name, nil)
		t.side, t.width, t.height, t.docked = side, side+12, side+12, d.bar
		t.do = func() { d.s.toggle(key, func() *card { return d.groupCard(key) }) }
		d.groups[key] = t
	}
	label := ""
	if d.prefs.Labels && !d.bar.upright() {
		label, t.widest = g.Name, 200
	}
	t.set(style.IconGrid, label, fmt.Sprintf("%s: %d apps", g.Name, len(g.Apps)))
	return t
}

// groupCard is a group's small dock: its apps' pictures and names, a click as on the dock.
func (d *dock) groupCard(key string) *card {
	s := d.s
	i := slices.IndexFunc(d.prefs.Groups, func(g dockGroup) bool { return "group "+g.Name == key })
	if i < 0 {
		return nil
	}
	g := d.prefs.Groups[i]
	row := line(6)
	if d.edge == "left" || d.edge == "right" {
		row = column(6)
	}
	side := float32(d.prefs.size())
	for _, id := range g.Apps {
		name, pic := id, s.pictures.of(id)
		if a := s.appByID(id); a != nil {
			name = a.Name
			if p := s.pictures.of(a.Icon); p != nil {
				pic = p
			}
		}
		mark := style.IconWindows
		if pic != nil {
			mark = style.IconNone
		}
		t := newTile(mark, name, name, func() { s.close(); d.press(id, "click") })
		t.picture, t.side, t.widest = pic, side, 180
		t.dots = len(s.windowsOf(id))
		t.menu = func(at paint2d.Point) {
			s.close()
			d.menu(d.groups[key], id, paint2d.Point{})
		}
		row.Add(t)
	}
	n := max(len(g.Apps), 1)
	w, h := n*int(side+200)+20, int(side)+40
	if d.edge == "left" || d.edge == "right" {
		w, h = 260, n*int(side+16)+30
	}
	return s.show(w, h, func(link.Rect) (int, int) { return d.beside(d.groups[key], w, h) }, row, nil)
}
