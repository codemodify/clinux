package main

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/talk"
	widgets "goframework.io/desktop-ui-widgets"
	dbus "goframework.io/system-dbus"
	"goframework.io/system-dbus/dbustest"
)

// onBus is the desk's portal on a bus of the test's own, and an app on it.
func onBus(d *desk) (bus *dbustest.Bus, app *dbus.Conn) {
	bus = dbustest.New(d.T)
	connect := func() *dbus.Conn {
		c, err := dbus.Connect(context.Background(), bus.Address())
		if err != nil {
			d.Fatal(err)
		}
		d.Cleanup(func() { c.Close() })
		return c
	}
	if err := d.s.servePortal(connect()); err != nil {
		d.Fatal(err)
	}
	return bus, connect()
}

// answer waits for a request's answer, the shell doing what it was asked meanwhile.
func (d *desk) answer(responses *dbus.Subscription, path dbus.ObjectPath) (uint32, results) {
	d.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); {
		select {
		case m := <-responses.C:
			var code uint32
			var r results
			if m.Path != path {
				continue
			}
			if err := m.Store(&code, &r); err != nil {
				d.Fatal(err)
			}
			return code, r
		case <-time.After(10 * time.Millisecond):
			d.s.app.DrainPosted()
		}
	}
	d.Fatalf("no answer at %s", path)
	return 0, nil
}

func call(t *testing.T, o dbus.Object, method string, args ...any) dbus.ObjectPath {
	t.Helper()
	ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	var path dbus.ObjectPath
	if err := o.Call(ctx, portalAPI+method, args...).Store(&path); err != nil {
		t.Fatal(method, err)
	}
	return path
}

func token(t string) results { return results{"handle_token": dbus.MakeVariant(t)} }

// TestPortalLook: whether the desktop is dark is what system-config wrote, as apps read it.
func TestPortalLook(t *testing.T) {
	d := begin(t)
	_, app := onBus(d)
	ctx := context.Background()
	o := app.Object(portalName, portalPath)
	config := filepath.Join(os.Getenv("HOME"), ".config/gtk-3.0")
	os.MkdirAll(config, 0o755)
	os.WriteFile(filepath.Join(config, "settings.ini"), []byte("[Settings]\ngtk-application-prefer-dark-theme=0\n"), 0o644)
	var v dbus.Variant
	if err := o.Call(ctx, portalAPI+"Settings.ReadOne", appearance, "color-scheme").Store(&v); err != nil || value[uint32](v) != 2 {
		t.Fatal("not light:", v, err)
	}
	var all map[string]map[string]dbus.Variant
	if err := o.Call(ctx, portalAPI+"Settings.ReadAll", []string{"org.freedesktop.*"}).Store(&all); err != nil || value[uint32](all[appearance]["color-scheme"]) != 2 {
		t.Fatal(all, err)
	}
	if err := o.Call(ctx, portalAPI+"Settings.ReadAll", []string{"org.gnome.desktop.interface"}).Store(&all); err != nil || len(all) != 0 {
		t.Fatal("what was not asked for:", all, err)
	}
	var e *dbus.Error
	if err := o.Call(ctx, portalAPI+"Settings.ReadOne", "org.gnome.desktop.interface", "gtk-theme").Store(&v); !errors.As(err, &e) || e.Name != "org.freedesktop.portal.Error.NotFound" {
		t.Fatal("a setting that is not there:", err)
	}
	if got := colorScheme([]string{filepath.Join(t.TempDir(), "none"), filepath.Join(config, "settings.ini")}); got != 2 {
		t.Fatal("the system's file is not read after the person's:", got)
	}
	if colorScheme(nil) != 0 {
		t.Fatal("a choice where none was made")
	}
}

// TestPortalPicture: an app gets a picture of the screen with the pointer, or of a part the
// person draws; drawing none is cancelling.
func TestPortalPicture(t *testing.T) {
	d := begin(t)
	_, app := onBus(d)
	responses, err := app.Subscribe(context.Background(), dbus.Match{Interface: portalAPI + "Request", Member: "Response"})
	if err != nil {
		t.Fatal(err)
	}
	path := call(t, app.Object(portalName, portalPath), "Screenshot.Screenshot", "", token("shot1"))
	if want := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + part(app.UniqueName()) + "/shot1"); path != want {
		t.Fatalf("at %s, not where the app looks: %s", path, want)
	}
	for end := time.Now().Add(5 * time.Second); (len(d.orders) == 0 || d.last().Picture == nil) && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		d.s.app.DrainPosted()
	}
	p := d.last().Picture
	if p == nil || p.Screen != "A" {
		t.Fatalf("picture %+v", p)
	}
	d.s.hear(talk.News{Picture: &talk.Saved{Path: "/home/a/Pictures/Screenshots/one two.png"}})
	if code, r := d.answer(responses, path); code != answered || value[string](r["uri"]) != "file:///home/a/Pictures/Screenshots/one%20two.png" {
		t.Fatal(code, r)
	}
	if len(d.s.notices) != 0 {
		t.Error("a picture for an app is told of as the person's own")
	}
	asked := token("shot2")
	asked["interactive"] = dbus.MakeVariant(true)
	path = call(t, app.Object(portalName, portalPath), "Screenshot.Screenshot", "", asked)
	var a *area
	for end := time.Now().Add(5 * time.Second); a == nil && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		d.s.app.DrainPosted()
		for _, w := range d.s.app.Windows() {
			if c, ok := w.Content().(*area); ok {
				a = c
			}
		}
	}
	if a == nil {
		t.Fatal("no part of the screen can be drawn")
	}
	a.done(a.hole(), false)
	if code, _ := d.answer(responses, path); code != cancelled {
		t.Fatal("not cancelled:", code)
	}
}

// TestPortalLinks: links and files open in the person's apps.
func TestPortalLinks(t *testing.T) {
	d := begin(t)
	_, app := onBus(d)
	responses, _ := app.Subscribe(context.Background(), dbus.Match{Interface: portalAPI + "Request", Member: "Response"})
	o := app.Object(portalName, portalPath)
	path := call(t, o, "OpenURI.OpenURI", "", "https://example.org/a", token("link"))
	code, _ := d.answer(responses, path)
	d.s.app.DrainPosted()
	if code != answered || !slices.Equal(d.last().Run, []string{"xdg-open", "https://example.org/a"}) {
		t.Fatal(code, d.orders)
	}
	file := filepath.Join(t.TempDir(), "letter.txt")
	os.WriteFile(file, []byte("hi"), 0o644)
	f, _ := os.Open(file)
	path = call(t, o, "OpenURI.OpenDirectory", "", f, token("folder"))
	f.Close()
	code, _ = d.answer(responses, path)
	d.s.app.DrainPosted()
	if code != answered || !slices.Equal(d.last().Run, []string{"xdg-open", filepath.Dir(file)}) {
		t.Fatal(code, d.orders)
	}
	ctx := context.Background()
	if err := o.Call(ctx, portalAPI+"OpenURI.OpenURI", "", "no link", token("x")).Err; err == nil {
		t.Fatal("not a link, and opened")
	}
}

// TestPortalSharing: an app shares the window in use with the pointer in it; the display
// films it into a PipeWire node the app is told of, and the film ends with the app.
func TestPortalSharing(t *testing.T) {
	d := begin(t)
	bus, app := onBus(d)
	ctx := context.Background()
	runtime := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtime)
	t.Setenv("PIPEWIRE_RUNTIME_DIR", "")
	t.Setenv("PIPEWIRE_REMOTE", "")
	pw, err := net.Listen("unix", filepath.Join(runtime, "pipewire-0"))
	if err != nil {
		t.Fatal(err)
	}
	defer pw.Close()

	responses, _ := app.Subscribe(ctx, dbus.Match{Interface: portalAPI + "Request", Member: "Response"})
	// An answer goes to the app that asked alone, as a sandbox's bus filter passes it.
	listener, _ := dbus.Connect(ctx, bus.Address())
	defer listener.Close()
	overheard, _ := listener.Subscribe(ctx, dbus.Match{Interface: portalAPI + "Request", Member: "Response"})
	o := app.Object(portalName, portalPath)
	asked := token("a")
	asked["session_handle_token"] = dbus.MakeVariant("s1")
	code, r := d.answer(responses, call(t, o, "ScreenCast.CreateSession", asked))
	select {
	case <-overheard.C:
		t.Fatal("another app heard the answer")
	case <-time.After(100 * time.Millisecond):
	}
	session := dbus.ObjectPath(value[string](r["session_handle"]))
	if code != answered || session != dbus.ObjectPath("/org/freedesktop/portal/desktop/session/"+part(app.UniqueName())+"/s1") {
		t.Fatal(code, r)
	}
	sources := token("b")
	sources["types"] = dbus.MakeVariant(uint32(2))
	sources["cursor_mode"] = dbus.MakeVariant(uint32(2))
	if code, _ = d.answer(responses, call(t, o, "ScreenCast.SelectSources", session, sources)); code != answered {
		t.Fatal("sources:", code)
	}
	started := call(t, o, "ScreenCast.Start", session, "", token("c"))
	share := d.waitOrder(func(o talk.Order) bool { return o.Share != nil }).Share
	if share.Window != 1 || share.Screen != "" || !share.Pointer {
		t.Fatalf("shared %+v, not the window in use with the pointer", share)
	}
	d.s.hear(talk.News{Shared: &talk.Shared{ID: share.ID, Node: 42, Width: 640, Height: 480}})
	code, r = d.answer(responses, started)
	if code != answered || r["streams"].Signature() != "a(ua{sv})" {
		t.Fatal("start:", code, r)
	}
	var streams []stream
	if err := r["streams"].Store(&streams); err != nil || len(streams) != 1 || streams[0].Node != 42 || value[uint32](streams[0].Props["source_type"]) != 2 {
		t.Fatalf("streams %+v %v", streams, err)
	}
	var f *os.File
	if err := o.Call(ctx, portalAPI+"ScreenCast.OpenPipeWireRemote", session, results{}).Store(&f); err != nil {
		t.Fatal(err)
	}
	f.Close()
	remote, err := pw.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	other, _ := dbus.Connect(ctx, bus.Address())
	if err := other.Object(portalName, portalPath).Call(ctx, portalAPI+"ScreenCast.OpenPipeWireRemote", session, results{}).Err; err == nil {
		t.Fatal("another app reached the session")
	}
	other.Close()
	app.Close()
	if o := d.waitOrder(func(o talk.Order) bool { return o.Unshare != 0 }); o.Unshare != share.ID {
		t.Fatalf("unshared %d, not %d", o.Unshare, share.ID)
	}
	// The app is gone and so is its PipeWire connection: the portal keeps no copy open,
	// which would keep the app's streams alive.
	remote.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, err := remote.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("the PipeWire connection is still open after the app: %d %v", n, err)
	}
}

// TestPortalSharingOver: the screen in use is shared; when the display ends the film, the
// app is told that its session is closed.
func TestPortalSharingOver(t *testing.T) {
	d := begin(t)
	_, app := onBus(d)
	ctx := context.Background()
	responses, _ := app.Subscribe(ctx, dbus.Match{Interface: portalAPI + "Request", Member: "Response"})
	closed, _ := app.Subscribe(ctx, dbus.Match{Interface: portalAPI + "Session", Member: "Closed"})
	o := app.Object(portalName, portalPath)
	_, r := d.answer(responses, call(t, o, "ScreenCast.CreateSession", token("a")))
	session := dbus.ObjectPath(value[string](r["session_handle"]))
	d.answer(responses, call(t, o, "ScreenCast.SelectSources", session, token("b")))
	started := call(t, o, "ScreenCast.Start", session, "", token("c"))
	share := d.waitOrder(func(o talk.Order) bool { return o.Share != nil }).Share
	if share.Screen != "A" || share.Window != 0 || share.Pointer {
		t.Fatalf("shared %+v, not the screen in use without the pointer", share)
	}
	d.s.hear(talk.News{Shared: &talk.Shared{ID: share.ID, Node: 7, Width: 1280, Height: 800}})
	if code, _ := d.answer(responses, started); code != answered {
		t.Fatal("start:", code)
	}
	d.s.hear(talk.News{Shared: &talk.Shared{ID: share.ID, Over: true}})
	select {
	case m := <-closed.C:
		if m.Path != session {
			t.Fatal("closed", m.Path)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the app is not told")
	}
	if err := o.Call(ctx, portalAPI+"ScreenCast.OpenPipeWireRemote", session, results{}).Err; err == nil {
		t.Fatal("the session goes on")
	}
}

// waitOrder waits for an order the shell sends, doing what it was asked meanwhile.
func (d *desk) waitOrder(match func(talk.Order) bool) talk.Order {
	d.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		d.s.app.DrainPosted()
		for _, o := range d.orders {
			if match(o) {
				return o
			}
		}
	}
	d.Fatal("no such order")
	return talk.Order{}
}

func TestChooserOptions(t *testing.T) {
	type pattern struct {
		Kind    uint32
		Pattern string
	}
	type filter struct {
		Name     string
		Patterns []pattern
	}
	k := chooserOptions("Open a picture", results{
		"accept_label":   dbus.MakeVariant("Attach"),
		"current_folder": dbus.MakeVariant([]byte("/home/a/Pictures\x00")),
		"filters": dbus.MakeVariant([]filter{{"Pictures", []pattern{{0, "*.png"}, {1, "image/jpeg"}, {0, "*.jpg"}}},
			{"All", []pattern{{0, "*"}}}}),
	})
	if k.Title != "Open a picture" || k.Accept != "Attach" || k.Path != "/home/a/Pictures" || k.Filter != "*.png *.jpg" {
		t.Fatalf("%+v", k)
	}
	if got := ordinary([]string{"WAYLAND_DISPLAY=wayland-1", "WAYLAND_SOCKET=3", talk.Env + "=4", "HOME=/h"}); !slices.Equal(got, []string{"WAYLAND_DISPLAY=wayland-1", "HOME=/h"}) {
		t.Fatal(got)
	}
}

func TestAccessLook(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	was := lookSettings()
	if was["contrast"].Value() != uint32(0) || was["reduced-motion"].Value() != uint32(0) {
		t.Fatal(was)
	}
	os.MkdirAll(filepath.Dir(accessFile()), 0o700)
	if err := os.WriteFile(accessFile(), []byte(`{"contrast": true, "reduceMotion": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	now := lookSettings()
	if got := changedLook(was, now); len(got) != 2 || got[0] != "contrast" || got[1] != "reduced-motion" {
		t.Fatal(got)
	}
	if now["reduced-motion"].Value() != uint32(1) || len(changedLook(now, lookSettings())) != 0 {
		t.Fatal(now)
	}
	if now["accent-color"].Value() != (rgb{-1, -1, -1}) {
		t.Fatal("an accent with none chosen:", now["accent-color"].Value())
	}
	os.WriteFile(filepath.Join(filepath.Dir(accessFile()), "appearance.json"), []byte(`{"accent": "#ff8000"}`), 0o600)
	later := lookSettings()
	if got := changedLook(now, later); len(got) != 1 || got[0] != "accent-color" || later["accent-color"].Value() != (rgb{1, 128.0 / 255, 0}) {
		t.Fatal(got, later["accent-color"].Value())
	}
	if later["accent-color"].Signature() != "(ddd)" {
		t.Fatal(later["accent-color"].Signature())
	}
}

// The menus of the window in use show on the panel, read from the app; a line chosen is
// told to it.
func TestAppMenus(t *testing.T) {
	d := begin(t)
	bus, app := onBus(d)
	shell, err := dbus.Connect(context.Background(), bus.Address())
	if err != nil {
		t.Fatal(err)
	}
	d.Cleanup(func() { shell.Close() })
	clicked := make(chan int32, 1)
	leaf := func(id int32, label string) dbus.Variant {
		return dbus.MakeVariant(entry{ID: id, Props: map[string]dbus.Variant{"label": dbus.MakeVariant(label)}, Kids: []dbus.Variant{}})
	}
	file := entry{ID: 1, Props: map[string]dbus.Variant{"label": dbus.MakeVariant("_File"), "children-display": dbus.MakeVariant("submenu")},
		Kids: []dbus.Variant{leaf(11, "_New"), leaf(12, "Open…")}}
	edit := entry{ID: 2, Props: map[string]dbus.Variant{"label": dbus.MakeVariant("_Edit")}, Kids: []dbus.Variant{leaf(21, "Undo")}}
	hidden := entry{ID: 3, Props: map[string]dbus.Variant{"label": dbus.MakeVariant("Secret"), "visible": dbus.MakeVariant(false)}, Kids: []dbus.Variant{}}
	err = app.Export("/MenuBar/1", dbus.Interface{Name: menuIs, Methods: map[string]any{
		"GetLayout": func(parent, depth int32, props []string) (uint32, entry) {
			switch parent {
			case 1:
				return 1, file
			case 2:
				return 1, edit
			}
			return 1, entry{ID: 0, Props: map[string]dbus.Variant{}, Kids: []dbus.Variant{dbus.MakeVariant(file), dbus.MakeVariant(edit), dbus.MakeVariant(hidden)}}
		},
		"AboutToShow": func(id int32) bool { return false },
		"Event":       func(id int32, kind string, data dbus.Variant, at uint32) { clicked <- id },
	}})
	if err == nil {
		err = ours(app, "org.test.Menus")
	}
	if err != nil {
		t.Fatal(err)
	}
	d.s.bus = shell
	d.s.state.Windows = []talk.Window{{ID: 1, App: "test", Title: "A", Space: 1, Screen: "A", Active: true, Menus: "org.test.Menus", MenusAt: "/MenuBar/1"}}
	d.s.statusChanged()
	p := d.s.panels["A"]
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal(what)
			}
			d.s.app.DrainPosted()
		}
	}
	until("no menus on the panel", func() bool { return len(p.appMenus.tops) == 2 })
	if p.appMenus.tops[0].t.text != "File" || p.appMenus.tops[1].t.text != "Edit" || !p.appMenus.row.Visible() {
		t.Fatal(p.appMenus.tops)
	}
	d.see(p.win, "panel-menus")
	until("apps are not told the panel shows menus", func() bool {
		ctx, done := context.WithTimeout(context.Background(), time.Second)
		defer done()
		owner, _ := app.GetNameOwner(ctx, registrar)
		return owner != ""
	})
	var lines []*widgets.MenuItem
	p.appMenus.opened = func(l []*widgets.MenuItem) { lines = l }
	p.appMenus.tops[0].t.do()
	until("the menu is not shown", func() bool { return len(lines) == 2 })
	if lines[0].Text != "New" || lines[1].Text != "Open…" {
		t.Fatal(lines[0].Text, lines[1].Text)
	}
	lines[1].OnClick()
	select {
	case id := <-clicked:
		if id != 12 {
			t.Error("the app was told of", id)
		}
	case <-time.After(5 * time.Second):
		t.Error("the app was not told")
	}
	// Another window, with no menus: they go.
	d.s.state.Windows[0].Active = false
	d.s.statusChanged()
	if len(p.appMenus.tops) != 0 || p.appMenus.row.Visible() {
		t.Error("the menus stay")
	}
}
