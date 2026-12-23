package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	"goframework.io/desktop-ui/style"
	paint2d "goframework.io/graphics-paint2d"
)

// recent are the apps used lately that are neither kept nor open, newest first, as many
// as the person wants. An app is used lately once it had a window.
func (d *dock) recent(ids []string, windows map[string][]talk.Window) []string {
	s := d.s
	n := d.prefs.Recent
	if n == 0 {
		n = 3
	}
	for id, list := range windows {
		if len(list) > 0 && !slices.Contains(s.panelPrefs.Pinned, id) {
			s.recentApps = slices.DeleteFunc(s.recentApps, func(x string) bool { return x == id })
			s.recentApps = slices.Insert(s.recentApps, 0, id)
		}
	}
	if len(s.recentApps) > 10 {
		s.recentApps = s.recentApps[:10]
	}
	var out []string
	for _, id := range s.recentApps {
		if len(out) < n && !slices.Contains(ids, id) && s.appByID(id) != nil {
			out = append(out, id)
		}
	}
	return out
}

// recentTile is an app used lately: a click starts it again.
func (d *dock) recentTile(id string) *tile {
	t := d.apps[id]
	if t == nil {
		side := float32(d.prefs.size())
		t = newTile(style.IconWindows, "", id, func() { d.launch(id) })
		t.side, t.width, t.height, t.docked, t.faded = side, side+12, side+12, d.bar, true
		t.menu = func(at paint2d.Point) { d.menu(t, id, at) }
		t.dragged = func(at paint2d.Point, done bool) { d.drag(id, at, done) }
		d.apps[id] = t
	}
	if a := d.s.appByID(id); a != nil {
		t.picture = d.s.pictures.of(a.Icon)
		mark := style.IconWindows
		if t.picture != nil {
			mark = style.IconNone
		}
		t.set(mark, "", a.Name+", used lately")
	}
	return t
}

// flash marks an app that asks for the person: it lights up a few times, then stays lit;
// with less motion, it is lit at once.
func (d *dock) flash(t *tile, times int) {
	if !style.Animations() || times <= 0 {
		t.flag(&t.alert, t.asks)
		return
	}
	t.flag(&t.alert, times%2 == 0)
	d.win.AfterFunc(350*time.Millisecond, func() {
		if t.asks {
			d.flash(t, times-1)
		}
	})
}

// downloads is the stack of the Downloads folder: the newest first, a click opens one.
func (d *dock) downloads() *card {
	s := d.s
	dir := userDir("DOWNLOAD", "Downloads")
	type file struct {
		name string
		at   time.Time
		dir  bool
	}
	var files []file
	all, _ := os.ReadDir(dir)
	for _, e := range all {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, file{e.Name(), info.ModTime(), e.IsDir()})
		}
	}
	slices.SortFunc(files, func(a, b file) int { return b.at.Compare(a.at) })
	if len(files) > 24 {
		files = files[:24]
	}
	list := column(2)
	if len(files) == 0 {
		list.Add(muted("Nothing downloaded yet"))
	}
	for _, f := range files {
		path := filepath.Join(dir, f.name)
		mark := style.IconAttach
		if f.dir {
			mark = style.IconFolder
		}
		t := newTile(mark, f.name, f.at.Format("2 January 15:04"), func() { s.close(); s.run("clinux-open", path) })
		t.widest = 300
		list.Add(t)
	}
	list.Add(newTile(style.IconFolder, "Open Downloads", "", func() { s.close(); s.run("clinux-open", dir) }))
	h := min(len(files)+1, 25)*30 + 40
	w := 340
	return s.show(w, h, func(link.Rect) (int, int) { return d.beside(d.stack, w, h) }, list, nil)
}
