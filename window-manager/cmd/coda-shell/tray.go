package main

import (
	"context"
	"log"
	"slices"
	"strings"
	"time"

	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
	dbus "goframework.io/system-dbus"
)

// The tray: apps that go on without a window have a small picture in the panel. The shell
// is the watcher, whom they tell that they are there, and the host, who shows them.
const (
	watcher = "org.kde.StatusNotifierWatcher"
	itemIs  = "org.kde.StatusNotifierItem"
	menuIs  = "com.canonical.dbusmenu"
)

type trayItem struct {
	owner  string // of the bus
	name   string // as others on the bus know it
	object dbus.Object
	is     trayLook
}

// trayLook is how it looks.
type trayLook struct {
	title, icon string
	dots        *picture
	hidden      bool
	onlyMenu    bool
	menu        dbus.ObjectPath
}

type tray struct {
	s     *shell
	bus   *dbus.Conn
	items []*trayItem // only for the window's thread
}

func (s *shell) serveTray(bus *dbus.Conn) {
	t := &tray{s: s, bus: bus}
	const path = dbus.ObjectPath("/StatusNotifierWatcher")
	err := bus.Export(path, dbus.Interface{Name: watcher, Methods: map[string]any{
		"RegisterStatusNotifierItem": func(m *dbus.Message, at string) { go t.add(m.Sender, at) },
		"RegisterStatusNotifierHost": func(string) {},
	}, Properties: map[string]dbus.Property{
		"RegisteredStatusNotifierItems":  {Value: []string{}},
		"IsStatusNotifierHostRegistered": {Value: true},
		"ProtocolVersion":                {Value: int32(0)},
	}, Signals: []dbus.SignalInfo{
		{Name: "StatusNotifierItemRegistered", Args: []dbus.ArgInfo{{Type: "s"}}},
		{Name: "StatusNotifierItemUnregistered", Args: []dbus.ArgInfo{{Type: "s"}}},
		{Name: "StatusNotifierHostRegistered"},
	}})
	if err == nil {
		err = ours(bus, watcher)
	}
	if err != nil {
		log.Printf("no tray: %v", err)
		return
	}
	_, err = bus.SubscribeFunc(context.Background(), func(m *dbus.Message) {
		switch {
		case m.Member == "NameOwnerChanged":
			var name, old, now string
			if m.Store(&name, &old, &now) == nil && now == "" {
				s.app.Post(func() { t.drop(name) })
			}
		default:
			s.app.Post(func() { t.changed(m.Sender, m.Path) })
		}
	}, dbus.Match{Sender: dbus.BusName, Interface: dbus.BusName, Member: "NameOwnerChanged"}, dbus.Match{Interface: itemIs})
	if err != nil {
		log.Printf("changes in the tray are not seen: %v", err)
	}
	// Apps that were there before us, or before the shell was started again, wait for this.
	bus.Emit(path, watcher+".StatusNotifierHostRegistered")
	s.app.Post(func() { s.tray = t })
}

// add takes in an app, which says where its item is: a name on the bus or a path.
func (t *tray) add(sender, at string) {
	owner, path := sender, dbus.ObjectPath("/StatusNotifierItem")
	switch {
	case strings.HasPrefix(at, "/"):
		path = dbus.ObjectPath(at)
	case strings.HasPrefix(at, ":"):
		owner = at
	case at != "":
		ctx, done := context.WithTimeout(context.Background(), 2*time.Second)
		if o, err := t.bus.GetNameOwner(ctx, at); err == nil {
			owner = o
		}
		done()
	}
	i := &trayItem{owner: owner, name: owner + string(path), object: t.bus.Object(owner, path)}
	look, ok := t.look(i)
	if !ok {
		return
	}
	i.is = look
	t.s.app.Post(func() {
		if slices.ContainsFunc(t.items, func(o *trayItem) bool { return o.name == i.name }) {
			return
		}
		t.items = append(t.items, i)
		t.tell("StatusNotifierItemRegistered", i.name)
	})
}

// tell lets other programs know, and the panel.
func (t *tray) tell(signal, name string) {
	names := []string{}
	for _, i := range t.items {
		names = append(names, i.name)
	}
	t.bus.SetProperty("/StatusNotifierWatcher", watcher, "RegisteredStatusNotifierItems", names)
	t.bus.Emit("/StatusNotifierWatcher", watcher+"."+signal, name)
	t.s.trayChanged()
}

func (t *tray) drop(owner string) {
	for _, i := range slices.Clone(t.items) {
		if i.owner == owner {
			t.items = slices.DeleteFunc(t.items, func(o *trayItem) bool { return o == i })
			t.tell("StatusNotifierItemUnregistered", i.name)
		}
	}
}

func (t *tray) changed(sender string, path dbus.ObjectPath) {
	for _, i := range t.items {
		if i.owner == sender && i.object.Path() == path {
			go func() {
				if look, ok := t.look(i); ok {
					t.s.app.Post(func() { i.is = look; t.s.trayChanged() })
				}
			}()
		}
	}
}

func (t *tray) look(i *trayItem) (trayLook, bool) {
	ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
	defer done()
	p, err := i.object.GetAllProperties(ctx, itemIs)
	if err != nil {
		log.Printf("an app in the tray does not say what it looks like: %v", err)
		return trayLook{}, false
	}
	l := trayLook{title: value[string](p["Title"]), icon: value[string](p["IconName"]), menu: value[dbus.ObjectPath](p["Menu"]),
		onlyMenu: value[bool](p["ItemIsMenu"]), hidden: value[string](p["Status"]) == "Passive"}
	which := "IconPixmap"
	if value[string](p["Status"]) == "NeedsAttention" {
		if n := value[string](p["AttentionIconName"]); n != "" {
			l.icon = n
		}
		which = "AttentionIconPixmap"
	}
	if l.title == "" {
		l.title = value[string](p["Id"])
	}
	if from := value[string](p["IconThemePath"]); from != "" && l.icon != "" {
		for _, ext := range []string{".svg", ".png"} {
			if x := open(from + "/" + l.icon + ext); x != nil {
				l.dots = x
				return l, true
			}
		}
	}
	for _, name := range []string{which, "IconPixmap"} {
		if l.dots == nil {
			l.dots = pixmap(p[name])
		}
	}
	return l, true
}

// pixmap is the largest of the pictures sent, up to what is of use.
func pixmap(v dbus.Variant) *picture {
	var all []struct {
		W, H int32
		Data []byte
	}
	if v.Store(&all) != nil {
		return nil
	}
	best := -1
	for i, p := range all {
		if p.W <= 0 || p.H <= 0 || p.W > 512 || p.H > 512 || int(p.W)*int(p.H)*4 > len(p.Data) {
			continue
		}
		if best < 0 || p.W > all[best].W && all[best].W < 64 {
			best = i
		}
	}
	if best < 0 {
		return nil
	}
	p := all[best]
	img := paint2d.NewImage(int(p.W), int(p.H))
	for y := range int(p.H) {
		for x := range int(p.W) {
			from := p.Data[(y*int(p.W)+x)*4:] // alpha first
			to, a := img.Pix[y*img.RowStride()+4*x:], uint32(from[0])
			for i := range 3 {
				to[i] = byte(uint32(from[1+i]) * a / 255)
			}
			to[3] = byte(a)
		}
	}
	return &picture{image: img}
}

// press is a click on an item.
func (t *tray) press(i *trayItem, from widget.Component, at paint2d.Point, what string) {
	if i.is.menu != "" && (what == "ContextMenu" || i.is.onlyMenu) {
		go t.menu(i, from, at)
		return
	}
	go func() {
		ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if r := i.object.Call(ctx, itemIs+"."+what, int32(0), int32(0)); r.Err != nil && what == "Activate" && i.is.menu != "" {
			t.menu(i, from, at) // it has nothing but a menu, and did not say so
		}
	}()
}

func (t *tray) wheel(i *trayItem, up bool) {
	by := int32(120)
	if up {
		by = -by
	}
	go func() {
		ctx, done := context.WithTimeout(context.Background(), time.Second)
		defer done()
		i.object.Call(ctx, itemIs+".Scroll", by, "vertical")
	}()
}

// entry is a line of a menu as it is sent.
type entry struct {
	ID    int32
	Props map[string]dbus.Variant
	Kids  []dbus.Variant
}

func (t *tray) menu(i *trayItem, from widget.Component, at paint2d.Point) {
	ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
	defer done()
	menu := t.bus.Object(i.owner, i.is.menu)
	menu.Call(ctx, menuIs+".AboutToShow", int32(0)) // some fill it only now
	var revision uint32
	var top entry
	if err := menu.Call(ctx, menuIs+".GetLayout", int32(0), int32(-1), []string{}).Store(&revision, &top); err != nil {
		log.Printf("the menu of %s: %v", i.is.title, err)
		return
	}
	lines := menuLines(top.Kids, 0, func(id int32) {
		go func() {
			ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
			defer done()
			menu.Call(ctx, menuIs+".Event", id, "clicked", dbus.MakeVariant(int32(0)), uint32(time.Now().Unix()))
		}()
	})
	if len(lines) > 0 {
		t.s.app.Post(func() { widgets.ShowContextMenu(from, at, lines...) })
	}
}

func menuLines(kids []dbus.Variant, depth int, clicked func(id int32)) []*widgets.MenuItem {
	var out []*widgets.MenuItem
	for _, k := range kids {
		var e entry
		if k.Store(&e) != nil || depth > 5 || len(out) > 200 {
			continue
		}
		if v, ok := e.Props["visible"]; ok && !value[bool](v) {
			continue
		}
		if value[string](e.Props["type"]) == "separator" {
			if len(out) > 0 && !out[len(out)-1].Separator {
				out = append(out, &widgets.MenuItem{Separator: true})
			}
			continue
		}
		m := &widgets.MenuItem{Text: unmark(value[string](e.Props["label"]))}
		if v, ok := e.Props["enabled"]; ok {
			m.Disabled = !value[bool](v)
		}
		if value[string](e.Props["toggle-type"]) != "" {
			m.Checkable, m.Checked = true, value[int32](e.Props["toggle-state"]) == 1
		}
		if len(e.Kids) > 0 {
			m.Submenu = menuLines(e.Kids, depth+1, clicked)
		} else {
			m.OnClick = func() { clicked(e.ID) }
		}
		out = append(out, m)
	}
	if n := len(out); n > 0 && out[n-1].Separator {
		out = out[:n-1]
	}
	return out
}

// unmark takes out the marks of the letters that choose a line.
func unmark(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(s, "__", "\x00"), "_", ""), "\x00", "_")
}
