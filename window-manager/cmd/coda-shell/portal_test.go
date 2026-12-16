package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/codemodify/codalinux/window-manager/internal/talk"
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

// TestPortalSharing: sharing the screen goes to the wlr part, and an app's session is its
// own, and ends with it.
func TestPortalSharing(t *testing.T) {
	d := begin(t)
	bus, app := onBus(d)
	ctx := context.Background()
	wlr, err := dbus.Connect(ctx, bus.Address())
	if err != nil {
		t.Fatal(err)
	}
	defer wlr.Close()
	closed := make(chan dbus.ObjectPath, 4)
	var calls []string
	ok := func(name string) any {
		return func(call *dbus.Message) (uint32, results) {
			calls = append(calls, name)
			if name == "Start" {
				return 0, results{"streams": dbus.MakeVariant([]struct {
					Node  uint32
					Props results
				}{{42, results{}}})}
			}
			return 0, results{}
		}
	}
	wlr.Export(portalPath, dbus.Interface{Name: filmAPI + "ScreenCast", Methods: map[string]any{
		"CreateSession": func(call *dbus.Message, handle, session dbus.ObjectPath, app string, options results) (uint32, results) {
			calls = append(calls, "CreateSession")
			wlr.Export(session, dbus.Interface{Name: filmAPI + "Session", Methods: map[string]any{"Close": func() { closed <- session }}})
			return 0, results{"session_id": dbus.MakeVariant("x")}
		},
		"SelectSources": func(handle, session dbus.ObjectPath, app string, options results) (uint32, results) {
			calls = append(calls, "SelectSources")
			return 0, results{}
		},
		"Start": func(handle, session dbus.ObjectPath, app, parent string, options results) (uint32, results) {
			return ok("Start").(func(*dbus.Message) (uint32, results))(nil)
		},
	}})
	if _, err := wlr.RequestName(ctx, filming, 0); err != nil {
		t.Fatal(err)
	}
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
	o := app.Object(portalName, portalPath)
	asked := token("a")
	asked["session_handle_token"] = dbus.MakeVariant("s1")
	code, r := d.answer(responses, call(t, o, "ScreenCast.CreateSession", asked))
	session := dbus.ObjectPath(value[string](r["session_handle"]))
	if code != answered || session != dbus.ObjectPath("/org/freedesktop/portal/desktop/session/"+part(app.UniqueName())+"/s1") {
		t.Fatal(code, r)
	}
	if code, _ = d.answer(responses, call(t, o, "ScreenCast.SelectSources", session, token("b"))); code != answered {
		t.Fatal("sources:", code)
	}
	code, r = d.answer(responses, call(t, o, "ScreenCast.Start", session, "", token("c")))
	if code != answered || r["streams"].Signature() != "a(ua{sv})" {
		t.Fatal("start:", code, r)
	}
	var f *os.File
	if err := o.Call(ctx, portalAPI+"ScreenCast.OpenPipeWireRemote", session, results{}).Store(&f); err != nil {
		t.Fatal(err)
	}
	f.Close()
	other, _ := dbus.Connect(ctx, bus.Address())
	if err := other.Object(portalName, portalPath).Call(ctx, portalAPI+"ScreenCast.OpenPipeWireRemote", session, results{}).Err; err == nil {
		t.Fatal("another app reached the session")
	}
	other.Close()
	app.Close()
	select {
	case gone := <-closed:
		if gone != session {
			t.Fatal("closed", gone)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the session goes on without its app")
	}
	if !slices.Equal(calls, []string{"CreateSession", "SelectSources", "Start"}) {
		t.Fatal(calls)
	}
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
