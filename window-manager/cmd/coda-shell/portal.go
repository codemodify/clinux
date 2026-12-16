package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/codemodify/codalinux/window-manager/internal/link"
	"github.com/codemodify/codalinux/window-manager/internal/talk"
	dbus "goframework.io/system-dbus"
)

// The desktop portal is how apps reach the desktop: whether it is dark, file dialogs,
// pictures of the screen, sharing it, and opening links and files. The shell is it, as it
// can take pictures and open windows already; sharing the screen is passed on to the
// wlr portal's part that coda-display runs, which films it. Nothing is asked of the
// person that they did not start: no app is kept from the screen (the owner, 2026-12-15).
const (
	portalName = "org.freedesktop.portal.Desktop"
	portalPath = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	portalAPI  = "org.freedesktop.portal."
	filming    = "org.freedesktop.impl.portal.desktop.wlr"
	filmAPI    = "org.freedesktop.impl.portal."
)

// The answers a request ends with.
const (
	answered  uint32 = 0
	cancelled uint32 = 1
	failed    uint32 = 2
)

type portal struct {
	s    *shell
	bus  *dbus.Conn
	next atomic.Uint64

	mu       sync.Mutex
	sessions map[dbus.ObjectPath]string // screens shared: the session, and the app's name on the bus
}

type results = map[string]dbus.Variant

func (s *shell) servePortal(bus *dbus.Conn) error {
	p := &portal{s: s, bus: bus, sessions: map[dbus.ObjectPath]string{}}
	for _, i := range []dbus.Interface{p.settings(), p.screenshot(), p.screenCast(), p.openURI(), p.fileChooser()} {
		if err := bus.Export(portalPath, i); err != nil {
			return err
		}
	}
	go p.watchLook()
	go p.watchFilming()
	go p.watchApps()
	return ours(bus, portalName)
}

func invalid(why string) *dbus.Error {
	return dbus.NewError("org.freedesktop.portal.Error.InvalidArgument", why)
}

// part is a name on the bus as a part of a path: ":1.42" is "1_42".
func part(name string) string {
	return strings.ReplaceAll(strings.TrimPrefix(name, ":"), ".", "_")
}

// token is what an app has chosen to call a request or a session, if it may be part of a
// path; else one of ours.
func (p *portal) token(options results, key string) string {
	t := value[string](options[key])
	ok := t != "" && len(t) < 128
	for _, c := range t {
		ok = ok && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_')
	}
	if !ok {
		t = "coda" + strconv.FormatUint(p.next.Add(1), 10)
	}
	return t
}

// request is where the answer to a call will be: the path the app expects.
func (p *portal) request(call *dbus.Message, options results) dbus.ObjectPath {
	return dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + part(call.Sender) + "/" + p.token(options, "handle_token"))
}

// later answers a request once work is done. An app that closes the request first gets no
// answer, and stop, if any, is called.
func (p *portal) later(path dbus.ObjectPath, stop func(), work func() (uint32, results)) {
	var over atomic.Bool
	p.bus.Export(path, dbus.Interface{Name: portalAPI + "Request", Methods: map[string]any{
		"Close": func() {
			if over.CompareAndSwap(false, true) {
				p.bus.Unexport(path, portalAPI+"Request")
				if stop != nil {
					stop()
				}
			}
		},
	}})
	go func() {
		code, r := work()
		if r == nil {
			r = results{}
		}
		if over.CompareAndSwap(false, true) {
			p.bus.Emit(path, portalAPI+"Request.Response", code, r)
			p.bus.Unexport(path, portalAPI+"Request")
		}
	}()
}

// requestSignals is what a request says, for introspection.
var response = []dbus.SignalInfo{{Name: "Response", Args: []dbus.ArgInfo{{Name: "response", Type: "u"}, {Name: "results", Type: "a{sv}"}}}}

// Settings: only whether the desktop is dark or light. It is kept where GTK keeps it,
// which Baseline's system-config writes; the desktop's choice is the system's file.

const appearance = "org.freedesktop.appearance"

func gtkSettings() []string {
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		config = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return []string{filepath.Join(config, "gtk-3.0/settings.ini"), "/etc/xdg/gtk-3.0/settings.ini"}
}

// colorScheme is 1 for dark, 2 for light, 0 where nobody chose.
func colorScheme(files []string) uint32 {
	for _, f := range files {
		data, _ := os.ReadFile(f)
		switch iniValue(string(data), "gtk-application-prefer-dark-theme") {
		case "1", "true":
			return 1
		case "0", "false":
			return 2
		}
	}
	return 0
}

// iniValue is a key's value in the [Settings] part of a GTK settings file, or "".
func iniValue(text, key string) string {
	in := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			in = line == "[Settings]"
			continue
		}
		if k, v, ok := strings.Cut(line, "="); in && ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func lookSettings() map[string]dbus.Variant {
	return map[string]dbus.Variant{
		"color-scheme": dbus.MakeVariant(colorScheme(gtkSettings())),
		"contrast":     dbus.MakeVariant(uint32(0)),
	}
}

// wanted is whether a namespace is among those asked for: all, the same, or under one
// that ends with "*".
func wanted(namespace string, asked []string) bool {
	for _, a := range asked {
		if a == "" || a == namespace || strings.HasSuffix(a, "*") && strings.HasPrefix(namespace, strings.TrimSuffix(a, "*")) {
			return true
		}
	}
	return len(asked) == 0
}

func setting(namespace, key string) (dbus.Variant, error) {
	if v, ok := lookSettings()[key]; ok && namespace == appearance {
		return v, nil
	}
	return dbus.Variant{}, dbus.NewError("org.freedesktop.portal.Error.NotFound", "no such setting")
}

func (p *portal) settings() dbus.Interface {
	return dbus.Interface{Name: portalAPI + "Settings", Methods: map[string]any{
		"ReadAll": func(namespaces []string) map[string]map[string]dbus.Variant {
			all := map[string]map[string]dbus.Variant{}
			if wanted(appearance, namespaces) {
				all[appearance] = lookSettings()
			}
			return all
		},
		"ReadOne": setting,
		// The first version's answer is in a variant of its own.
		"Read": func(namespace, key string) (dbus.Variant, error) {
			v, err := setting(namespace, key)
			return dbus.MakeVariant(v), err
		},
	}, Properties: map[string]dbus.Property{"version": {Value: uint32(2), Emits: dbus.EmitsConst}},
		Signals: []dbus.SignalInfo{{Name: "SettingChanged", Args: []dbus.ArgInfo{{Name: "namespace", Type: "s"}, {Name: "key", Type: "s"}, {Name: "value", Type: "v"}}}}}
}

// watchLook tells apps when the desktop turns dark or light. A look at two small files
// every second costs nothing worth counting, and needs nothing to be there first.
func (p *portal) watchLook() {
	was := colorScheme(gtkSettings())
	for range time.Tick(time.Second) {
		if now := colorScheme(gtkSettings()); now != was {
			was = now
			p.bus.Emit(portalPath, portalAPI+"Settings.SettingChanged", appearance, "color-scheme", dbus.MakeVariant(now))
		}
	}
}

// Screenshot: a picture of the screen with the pointer, or of a part the person draws, into
// the pictures folder.

func (p *portal) screenshot() dbus.Interface {
	return dbus.Interface{Name: portalAPI + "Screenshot", Methods: map[string]any{
		"Screenshot": func(call *dbus.Message, parent string, options results) dbus.ObjectPath {
			path := p.request(call, options)
			choose := value[bool](options["interactive"])
			p.later(path, nil, func() (uint32, results) { return p.takePicture(choose) })
			return path
		},
		// Colours from the screen are not picked yet.
		"PickColor": func(call *dbus.Message, parent string, options results) dbus.ObjectPath {
			path := p.request(call, options)
			p.later(path, nil, func() (uint32, results) { return failed, nil })
			return path
		},
	}, Properties: map[string]dbus.Property{"version": {Value: uint32(2), Emits: dbus.EmitsConst}}, Signals: response}
}

func (p *portal) takePicture(choose bool) (uint32, results) {
	got := make(chan talk.Saved, 1)
	p.s.app.Post(func() {
		saved := func(r talk.Saved) { got <- r }
		if !choose {
			p.s.shoot(talk.Picture{Screen: p.s.screen().Name}, saved)
			return
		}
		var once sync.Once
		p.s.chooseArea(func(part *link.Rect) {
			once.Do(func() {
				if part == nil {
					got <- talk.Saved{Error: "cancelled"}
					return
				}
				p.s.shoot(talk.Picture{Area: part}, saved)
			})
		})
	})
	select {
	case r := <-got:
		switch {
		case r.Error == "cancelled":
			return cancelled, nil
		case r.Error != "":
			log.Printf("a picture for an app: %s", r.Error)
			return failed, nil
		}
		uri := url.URL{Scheme: "file", Path: r.Path}
		return answered, results{"uri": dbus.MakeVariant(uri.String())}
	case <-time.After(time.Minute):
		return failed, nil
	}
}

// ScreenCast: what is shared is picked by the wlr portal's part, which asks coda-shell
// choose; the stream comes from PipeWire, which the app reaches through us.

func (p *portal) film(ctx context.Context, method string, args ...any) (uint32, results) {
	var code uint32
	var r results
	if err := p.bus.Object(filming, portalPath).Call(ctx, filmAPI+method, args...).Store(&code, &r); err != nil {
		log.Printf("sharing the screen: %v", err)
		return failed, nil
	}
	return code, r
}

// owner is whether a session is the app's.
func (p *portal) owner(session dbus.ObjectPath, app string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sessions[session] != app {
		return invalid("no such session")
	}
	return nil
}

// forFilming is the options as the app gave them, less what was for us.
func forFilming(options results) results {
	r := results{}
	for k, v := range options {
		if k != "handle_token" && k != "session_handle_token" {
			r[k] = v
		}
	}
	return r
}

func (p *portal) screenCast() dbus.Interface {
	return dbus.Interface{Name: portalAPI + "ScreenCast", Methods: map[string]any{
		"CreateSession": func(ctx context.Context, call *dbus.Message, options results) dbus.ObjectPath {
			path := p.request(call, options)
			session := dbus.ObjectPath("/org/freedesktop/portal/desktop/session/" + part(call.Sender) + "/" + p.token(options, "session_handle_token"))
			app := call.Sender
			p.later(path, nil, func() (uint32, results) {
				code, r := p.film(ctx, "ScreenCast.CreateSession", path, session, "", forFilming(options))
				if code == answered {
					p.open(session, app)
					r = results{"session_handle": dbus.MakeVariant(string(session))}
				}
				return code, r
			})
			return path
		},
		"SelectSources": func(ctx context.Context, call *dbus.Message, session dbus.ObjectPath, options results) (dbus.ObjectPath, error) {
			if err := p.owner(session, call.Sender); err != nil {
				return "", err
			}
			path := p.request(call, options)
			p.later(path, nil, func() (uint32, results) {
				return p.film(ctx, "ScreenCast.SelectSources", path, session, "", forFilming(options))
			})
			return path, nil
		},
		"Start": func(ctx context.Context, call *dbus.Message, session dbus.ObjectPath, parent string, options results) (dbus.ObjectPath, error) {
			if err := p.owner(session, call.Sender); err != nil {
				return "", err
			}
			path := p.request(call, options)
			p.later(path, nil, func() (uint32, results) {
				return p.film(ctx, "ScreenCast.Start", path, session, "", parent, forFilming(options))
			})
			return path, nil
		},
		"OpenPipeWireRemote": func(call *dbus.Message, session dbus.ObjectPath, options results) (*os.File, error) {
			if err := p.owner(session, call.Sender); err != nil {
				return nil, err
			}
			return pipeWire()
		},
	}, Properties: map[string]dbus.Property{
		"AvailableSourceTypes": {Value: uint32(1)}, // screens; what the wlr part says, once it runs
		"AvailableCursorModes": {Value: uint32(3)},
		"version":              {Value: uint32(5), Emits: dbus.EmitsConst},
	}, Signals: response}
}

// pipeWire is a connection to PipeWire for an app, as the portal hands it over.
func pipeWire() (*os.File, error) {
	dir := os.Getenv("PIPEWIRE_RUNTIME_DIR")
	if dir == "" {
		dir = os.Getenv("XDG_RUNTIME_DIR")
	}
	name := os.Getenv("PIPEWIRE_REMOTE")
	if name == "" {
		name = "pipewire-0"
	}
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: filepath.Join(dir, name), Net: "unix"})
	if err != nil {
		return nil, dbus.NewError("org.freedesktop.portal.Error.Failed", "no PipeWire: "+err.Error())
	}
	defer c.Close()
	return c.File()
}

// open keeps a session the app has, which it can close.
func (p *portal) open(session dbus.ObjectPath, app string) {
	p.mu.Lock()
	p.sessions[session] = app
	p.mu.Unlock()
	p.bus.Export(session, dbus.Interface{Name: portalAPI + "Session", Methods: map[string]any{
		"Close": func(call *dbus.Message) error {
			if err := p.owner(session, call.Sender); err != nil {
				return err
			}
			p.close(session, false)
			return nil
		},
	}, Properties: map[string]dbus.Property{"version": {Value: uint32(1), Emits: dbus.EmitsConst}},
		Signals: []dbus.SignalInfo{{Name: "Closed", Args: []dbus.ArgInfo{{Name: "details", Type: "a{sv}"}}}}})
}

// close ends a session: the app's doing, or the wlr part's, which the app is told of.
func (p *portal) close(session dbus.ObjectPath, tell bool) {
	p.mu.Lock()
	_, ok := p.sessions[session]
	delete(p.sessions, session)
	p.mu.Unlock()
	if !ok {
		return
	}
	p.bus.Unexport(session, portalAPI+"Session")
	if tell {
		p.bus.Emit(session, portalAPI+"Session.Closed", results{})
		return
	}
	ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	p.bus.Object(filming, session).Call(ctx, filmAPI+"Session.Close")
}

// watchFilming hears the wlr part end a session, and what it can share once it runs.
func (p *portal) watchFilming() {
	ctx := context.Background()
	sub, err := p.bus.Subscribe(ctx, dbus.Match{Sender: filming, Interface: filmAPI + "Session", Member: "Closed"})
	if err == nil {
		go func() {
			for m := range sub.C {
				p.close(m.Path, true)
			}
		}()
	}
	for range 30 {
		o := p.bus.Object(filming, portalPath)
		asked, done := context.WithTimeout(ctx, 2*time.Second)
		kinds, err1 := o.GetProperty(asked, filmAPI+"ScreenCast.AvailableSourceTypes")
		cursors, err2 := o.GetProperty(asked, filmAPI+"ScreenCast.AvailableCursorModes")
		done()
		if err1 == nil && err2 == nil {
			p.bus.SetProperty(portalPath, portalAPI+"ScreenCast", "AvailableSourceTypes", value[uint32](kinds))
			p.bus.SetProperty(portalPath, portalAPI+"ScreenCast", "AvailableCursorModes", value[uint32](cursors))
			return
		}
		time.Sleep(2 * time.Second)
	}
}

// watchApps ends the sessions of apps that are gone.
func (p *portal) watchApps() {
	sub, err := p.bus.Subscribe(context.Background(), dbus.Match{Sender: "org.freedesktop.DBus", Interface: "org.freedesktop.DBus", Member: "NameOwnerChanged"})
	if err != nil {
		log.Printf("apps that end may keep the screen shared: %v", err)
		return
	}
	for m := range sub.C {
		var name, was, now string
		if m.Store(&name, &was, &now) != nil || now != "" || !strings.HasPrefix(name, ":") {
			continue
		}
		p.mu.Lock()
		var gone []dbus.ObjectPath
		for session, app := range p.sessions {
			if app == name {
				gone = append(gone, session)
			}
		}
		p.mu.Unlock()
		for _, session := range gone {
			p.close(session, false)
		}
	}
}

// OpenURI: links and files, in the app the person has for them.

func (p *portal) openURI() dbus.Interface {
	opened := func(call *dbus.Message, options results, what string) dbus.ObjectPath {
		path := p.request(call, options)
		p.later(path, nil, func() (uint32, results) {
			if what == "" {
				return failed, nil
			}
			p.s.app.Post(func() { p.s.run("xdg-open", what) })
			return answered, nil
		})
		return path
	}
	return dbus.Interface{Name: portalAPI + "OpenURI", Methods: map[string]any{
		"OpenURI": func(call *dbus.Message, parent, uri string, options results) (dbus.ObjectPath, error) {
			if u, err := url.Parse(uri); err != nil || u.Scheme == "" {
				return "", invalid("not a link")
			}
			return opened(call, options, uri), nil
		},
		"OpenFile": func(call *dbus.Message, parent string, file *os.File, options results) dbus.ObjectPath {
			return opened(call, options, named(file, false))
		},
		"OpenDirectory": func(call *dbus.Message, parent string, file *os.File, options results) dbus.ObjectPath {
			return opened(call, options, named(file, true))
		},
	}, Properties: map[string]dbus.Property{"version": {Value: uint32(4), Emits: dbus.EmitsConst}}, Signals: response}
}

// named is where a file an app hands over is, or its folder; "" if it cannot be told.
func named(file *os.File, folder bool) string {
	if file == nil {
		return ""
	}
	defer file.Close()
	path, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(int(file.Fd())))
	if err != nil || !filepath.IsAbs(path) {
		return ""
	}
	if info, err := os.Stat(path); err != nil || folder && !info.IsDir() {
		path = filepath.Dir(path)
	}
	return path
}

// FileChooser: the toolkit's file dialog, in a window of its own: coda-shell pick, which
// is an app like any other to the display.

// pick is what coda-shell pick is asked, as JSON on its input.
type pick struct {
	Title    string
	Accept   string `json:",omitempty"`
	Save     bool   `json:",omitempty"`
	Folder   bool   `json:",omitempty"` // a folder is chosen
	Multiple bool   `json:",omitempty"`
	Path     string `json:",omitempty"` // the folder to start in
	Name     string `json:",omitempty"` // to save as
	Filter   string `json:",omitempty"` // patterns, "*.png *.jpg"
}

func (p *portal) fileChooser() dbus.Interface {
	ask := func(call *dbus.Message, options results, k pick) dbus.ObjectPath {
		path := p.request(call, options)
		var stop atomic.Pointer[exec.Cmd]
		p.later(path, func() {
			if c := stop.Load(); c != nil && c.Process != nil {
				c.Process.Kill()
			}
		}, func() (uint32, results) {
			paths, err := askPick(k, &stop)
			switch {
			case err != nil:
				log.Printf("a file dialog: %v", err)
				return failed, nil
			case len(paths) == 0:
				return cancelled, nil
			}
			uris := make([]string, len(paths))
			for i, path := range paths {
				uris[i] = (&url.URL{Scheme: "file", Path: path}).String()
			}
			return answered, results{"uris": dbus.MakeVariant(uris)}
		})
		return path
	}
	return dbus.Interface{Name: portalAPI + "FileChooser", Methods: map[string]any{
		"OpenFile": func(call *dbus.Message, parent, title string, options results) dbus.ObjectPath {
			k := chooserOptions(title, options)
			k.Folder, k.Multiple = value[bool](options["directory"]), value[bool](options["multiple"])
			return ask(call, options, k)
		},
		"SaveFile": func(call *dbus.Message, parent, title string, options results) dbus.ObjectPath {
			k := chooserOptions(title, options)
			k.Save, k.Name = true, value[string](options["current_name"])
			if f := bytePath(options["current_file"]); f != "" {
				k.Path, k.Name = filepath.Dir(f), filepath.Base(f)
			}
			return ask(call, options, k)
		},
		// Several files are saved into a folder that is chosen.
		"SaveFiles": func(call *dbus.Message, parent, title string, options results) dbus.ObjectPath {
			k := chooserOptions(title, options)
			k.Folder = true
			var files [][]byte
			options["files"].Store(&files)
			path := p.request(call, options)
			p.later(path, nil, func() (uint32, results) {
				var stop atomic.Pointer[exec.Cmd]
				chosen, err := askPick(k, &stop)
				if err != nil || len(chosen) == 0 {
					return cancelled, nil
				}
				var uris []string
				for _, f := range files {
					name := filepath.Base(strings.TrimRight(string(f), "\x00"))
					uris = append(uris, (&url.URL{Scheme: "file", Path: filepath.Join(chosen[0], name)}).String())
				}
				return answered, results{"uris": dbus.MakeVariant(uris)}
			})
			return path
		},
	}, Properties: map[string]dbus.Property{"version": {Value: uint32(4), Emits: dbus.EmitsConst}}, Signals: response}
}

// chooserOptions are what every file dialog may be given.
func chooserOptions(title string, options results) pick {
	k := pick{Title: title, Accept: value[string](options["accept_label"]), Path: bytePath(options["current_folder"])}
	// The filter in use, else the first: one is shown.
	type filter struct {
		Name     string
		Patterns []struct {
			Kind    uint32
			Pattern string
		}
	}
	var f filter
	if err := options["current_filter"].Store(&f); err != nil {
		var all []filter
		if options["filters"].Store(&all) == nil && len(all) > 0 {
			f = all[0]
		}
	}
	var globs []string
	for _, pat := range f.Patterns {
		if pat.Kind == 0 { // a pattern; kind 1 is a media type, which a pattern cannot say
			globs = append(globs, pat.Pattern)
		}
	}
	k.Filter = strings.Join(globs, " ")
	return k
}

// bytePath is a path an app sent as bytes, with a 0 at the end.
func bytePath(v dbus.Variant) string {
	var b []byte
	if v.Store(&b) != nil {
		return ""
	}
	return strings.TrimRight(string(b), "\x00")
}

// askPick runs coda-shell pick and gives what was chosen, nothing when the person did
// not choose. The dialog is an app to the display: the shell's own windows are not.
func askPick(k pick, running *atomic.Pointer[exec.Cmd]) ([]string, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	in, err := json.Marshal(k)
	if err != nil {
		return nil, err
	}
	c := exec.Command(self, "pick")
	c.Stdin = strings.NewReader(string(in))
	c.Stderr = os.Stderr
	c.Env = ordinary(os.Environ())
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	running.Store(c)
	out, err := c.Output()
	var ended *exec.ExitError
	if errors.As(err, &ended) && ended.ExitCode() == 1 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var paths []string
	return paths, json.Unmarshal(out, &paths)
}

// ordinary is the shell's environment as an app's: without what makes the display trust it.
func ordinary(env []string) []string {
	var out []string
	for _, v := range env {
		if !strings.HasPrefix(v, "WAYLAND_SOCKET=") && !strings.HasPrefix(v, talk.Env+"=") {
			out = append(out, v)
		}
	}
	return out
}
