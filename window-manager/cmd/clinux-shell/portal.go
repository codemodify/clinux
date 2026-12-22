package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	dbus "goframework.io/system-dbus"
)

// The desktop portal is how apps reach the desktop: whether it is dark, file dialogs,
// pictures of the screen, sharing it, and opening links and files. The shell is it, as it
// can take pictures and open windows already; a screen shared is filmed by clinux-display
// into a PipeWire source of its own. Nothing is asked of the person that they did not
// start: no app is kept from the screen (the owner, 2026-12-15).
const (
	portalName = "org.freedesktop.portal.Desktop"
	portalPath = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	portalAPI  = "org.freedesktop.portal."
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
	sessions map[dbus.ObjectPath]*session // screens shared
	shares   atomic.Uint32                // the last ID the display was given
	askers   sync.Map                     // request path: the app that asked, to answer it alone
}

// session is an app's, in which it shares screens or windows.
type session struct {
	app    string // its name on the bus
	types  uint32 // what it may share: 1 screens, 2 windows
	cursor uint32 // 1 the pointer is not seen, 2 it is in the picture
	shares []uint32
	begun  bool
	// remotes are the PipeWire connections given to the app: the bus sends a copy and
	// keeps this one open, which would keep the app's streams alive after it ends.
	remotes []*os.File
}

type results = map[string]dbus.Variant

func (s *shell) servePortal(bus *dbus.Conn) error {
	p := &portal{s: s, bus: bus, sessions: map[dbus.ObjectPath]*session{}}
	for _, i := range []dbus.Interface{p.settings(), p.screenshot(), p.screenCast(), p.openURI(), p.fileChooser()} {
		if err := bus.Export(portalPath, i); err != nil {
			return err
		}
	}
	go p.watchLook()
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
		t = "clinux" + strconv.FormatUint(p.next.Add(1), 10)
	}
	return t
}

// request is where the answer to a call will be: the path the app expects.
func (p *portal) request(call *dbus.Message, options results) dbus.ObjectPath {
	path := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + part(call.Sender) + "/" + p.token(options, "handle_token"))
	p.askers.Store(path, call.Sender)
	return path
}

// tell sends a signal to one app, as xdg-desktop-portal does: a sandbox's bus filter
// passes what is sent to the app, where a signal to all may be held back.
func (p *portal) tell(app string, path dbus.ObjectPath, iface, member string, args ...any) {
	signal := &dbus.Message{Type: dbus.TypeSignal, Path: path, Interface: iface, Member: member, Destination: app}
	err := signal.SetBody(args...)
	if err == nil {
		err = p.bus.Send(context.Background(), signal)
	}
	if err != nil {
		log.Printf("telling %s %s.%s: %v", app, iface, member, err)
	}
}

// later answers a request once work is done. An app that closes the request first gets no
// answer, and stop, if any, is called.
func (p *portal) later(path dbus.ObjectPath, stop func(), work func() (uint32, results)) {
	var over atomic.Bool
	p.bus.Export(path, dbus.Interface{Name: portalAPI + "Request", Methods: map[string]any{
		"Close": func() {
			if over.CompareAndSwap(false, true) {
				p.askers.Delete(path)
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
			app, _ := p.askers.LoadAndDelete(path)
			to, _ := app.(string)
			p.tell(to, path, portalAPI+"Request", "Response", code, r)
			p.bus.Unexport(path, portalAPI+"Request")
		}
	}()
}

// requestSignals is what a request says, for introspection.
var response = []dbus.SignalInfo{{Name: "Response", Args: []dbus.ArgInfo{{Name: "response", Type: "u"}, {Name: "results", Type: "a{sv}"}}}}

// Settings: only whether the desktop is dark or light. It is kept where GTK keeps it,
// which blinux's system-config writes; the desktop's choice is the system's file.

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
	a := readAccess(accessFile())
	return map[string]dbus.Variant{
		"color-scheme":   dbus.MakeVariant(colorScheme(gtkSettings())),
		"contrast":       dbus.MakeVariant(flag(a.Contrast)),
		"reduced-motion": dbus.MakeVariant(flag(a.ReduceMotion)),
		"accent-color":   dbus.MakeVariant(accentOf(filepath.Join(filepath.Dir(prefsFile()), "appearance.json"))),
	}
}

// rgb is a colour as the portal gives it, each part from 0 to 1; one out of that range
// is none, the theme's own.
type rgb struct{ R, G, B float64 }

// accentOf is the accent colour Settings keeps: "#3584e4" in appearance.json.
func accentOf(file string) rgb {
	var a struct {
		Accent string `json:"accent"`
	}
	var r, g, b uint8
	text, _ := os.ReadFile(file)
	json.Unmarshal(text, &a)
	if n, err := fmt.Sscanf(a.Accent, "#%02x%02x%02x", &r, &g, &b); err != nil || n != 3 || len(a.Accent) != 7 {
		return rgb{-1, -1, -1}
	}
	return rgb{float64(r) / 255, float64(g) / 255, float64(b) / 255}
}

// access is what Settings keeps for those who see less well: high contrast, less motion.
type access struct {
	Contrast     bool `json:"contrast"`
	ReduceMotion bool `json:"reduceMotion"`
}

func accessFile() string {
	return filepath.Join(filepath.Dir(prefsFile()), "accessibility.json")
}

// readAccess is the file as it is; none is all off.
func readAccess(file string) access {
	var a access
	if text, err := os.ReadFile(file); err == nil {
		json.Unmarshal(text, &a)
	}
	return a
}

// flag is a setting the portal gives as 0 (off) or 1 (on).
func flag(on bool) uint32 {
	if on {
		return 1
	}
	return 0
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

// watchLook tells apps when the desktop turns dark or light, or high contrast or less
// motion is chosen. A look at three small files every second costs nothing worth
// counting, and needs nothing to be there first.
func (p *portal) watchLook() {
	was := lookSettings()
	for range time.Tick(time.Second) {
		now := lookSettings()
		for _, key := range changedLook(was, now) {
			p.bus.Emit(portalPath, portalAPI+"Settings.SettingChanged", appearance, key, now[key])
		}
		was = now
	}
}

// changedLook is the keys whose values differ, in a steady order.
func changedLook(was, now map[string]dbus.Variant) []string {
	var keys []string
	for _, key := range []string{"color-scheme", "contrast", "reduced-motion", "accent-color"} {
		if was[key].Value() != now[key].Value() {
			keys = append(keys, key)
		}
	}
	return keys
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

// ScreenCast: what is shared is picked at once, nobody asked: the screen the person is
// at, or the window in use where the app wants a window only (the owner, 2026-12-15).
// clinux-display films it into a PipeWire source; the app reaches PipeWire through us.

// owner is the session, if it is the app's.
func (p *portal) owner(path dbus.ObjectPath, app string) (*session, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := p.sessions[path]; s != nil && s.app == app {
		return s, nil
	}
	return nil, invalid("no such session")
}

// stream is one of what Start answers: the PipeWire node, and what it shows.
type stream struct {
	Node  uint32
	Props results
}

type pair struct{ A, B int32 }

func option(options results, key string, otherwise uint32) uint32 {
	if v, ok := options[key]; ok {
		var n uint32
		if v.Store(&n) == nil {
			return n
		}
	}
	return otherwise
}

func (p *portal) screenCast() dbus.Interface {
	return dbus.Interface{Name: portalAPI + "ScreenCast", Methods: map[string]any{
		"CreateSession": func(call *dbus.Message, options results) dbus.ObjectPath {
			path := p.request(call, options)
			session := dbus.ObjectPath("/org/freedesktop/portal/desktop/session/" + part(call.Sender) + "/" + p.token(options, "session_handle_token"))
			app := call.Sender
			p.later(path, nil, func() (uint32, results) {
				p.open(session, app)
				return answered, results{"session_handle": dbus.MakeVariant(string(session))}
			})
			return path
		},
		"SelectSources": func(call *dbus.Message, path dbus.ObjectPath, options results) (dbus.ObjectPath, error) {
			s, err := p.owner(path, call.Sender)
			if err != nil {
				return "", err
			}
			types, cursor := option(options, "types", 1), option(options, "cursor_mode", 1)
			if types&3 == 0 {
				return "", invalid("only screens and windows are shared")
			}
			if cursor&3 == 0 {
				cursor = 1
			}
			p.mu.Lock()
			s.types, s.cursor = types&3, cursor
			p.mu.Unlock()
			request := p.request(call, options)
			p.later(request, nil, func() (uint32, results) { return answered, results{} })
			return request, nil
		},
		"Start": func(call *dbus.Message, path dbus.ObjectPath, parent string, options results) (dbus.ObjectPath, error) {
			s, err := p.owner(path, call.Sender)
			if err != nil {
				return "", err
			}
			request := p.request(call, options)
			p.later(request, nil, func() (uint32, results) { return p.start(path, s) })
			return request, nil
		},
		"OpenPipeWireRemote": func(call *dbus.Message, path dbus.ObjectPath, options results) (*os.File, error) {
			if _, err := p.owner(path, call.Sender); err != nil {
				return nil, err
			}
			remote, err := pipeWire()
			if err != nil {
				return nil, err
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			s := p.sessions[path]
			if s == nil {
				remote.Close()
				return nil, dbus.NewError("org.freedesktop.portal.Error.Failed", "the session is over")
			}
			s.remotes = append(s.remotes, remote)
			return remote, nil
		},
	}, Properties: map[string]dbus.Property{
		"AvailableSourceTypes": {Value: uint32(3), Emits: dbus.EmitsConst}, // screens and windows
		"AvailableCursorModes": {Value: uint32(3), Emits: dbus.EmitsConst}, // not seen, or in the picture
		"version":              {Value: uint32(5), Emits: dbus.EmitsConst},
	}, Signals: response}
}

// start has the display film what the session shares, and answers the streams.
func (p *portal) start(path dbus.ObjectPath, s *session) (uint32, results) {
	p.mu.Lock()
	if s.begun {
		p.mu.Unlock()
		return failed, nil
	}
	s.begun = true
	types, pointer := s.types, s.cursor == 2
	p.mu.Unlock()
	if types == 0 {
		types = 1
	}
	id := p.shares.Add(1)
	got := make(chan talk.Shared, 1)
	kind := uint32(1)
	p.s.app.Post(func() {
		share := talk.Share{ID: id, Pointer: pointer}
		if types&1 == 0 {
			for _, w := range p.s.state.Windows {
				if w.Active {
					share.Window, kind = w.ID, 2
				}
			}
		}
		if share.Window == 0 {
			share.Screen = p.s.screen().Name
		}
		if p.s.shares == nil {
			p.s.shares = map[uint32]func(talk.Shared){}
		}
		first := true
		p.s.shares[id] = func(r talk.Shared) {
			if first {
				first = false
				got <- r
				if r.Error == "" {
					return
				}
			}
			delete(p.s.shares, id)
			if r.Over {
				go p.close(path, true)
			}
		}
		p.s.send(talk.Order{Share: &share})
	})
	var r talk.Shared
	select {
	case r = <-got:
	case <-time.After(15 * time.Second):
		p.unshare(id)
		return failed, nil
	}
	if r.Error != "" || r.Over {
		log.Printf("sharing the screen: %s", r.Error)
		return failed, nil
	}
	p.mu.Lock()
	still := p.sessions[path] == s
	if still {
		s.shares = append(s.shares, id)
	}
	p.mu.Unlock()
	if !still { // closed while it began
		p.unshare(id)
		return cancelled, nil
	}
	return answered, results{"streams": dbus.MakeVariant([]stream{{Node: r.Node, Props: results{
		"size":        dbus.MakeVariant(pair{int32(r.Width), int32(r.Height)}),
		"source_type": dbus.MakeVariant(kind),
	}}})}
}

// unshare has the display stop filming.
func (p *portal) unshare(id uint32) {
	p.s.app.Post(func() {
		delete(p.s.shares, id)
		p.s.send(talk.Order{Unshare: id})
	})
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
func (p *portal) open(path dbus.ObjectPath, app string) {
	p.mu.Lock()
	p.sessions[path] = &session{app: app, types: 1, cursor: 1}
	p.mu.Unlock()
	p.bus.Export(path, dbus.Interface{Name: portalAPI + "Session", Methods: map[string]any{
		"Close": func(call *dbus.Message) error {
			if _, err := p.owner(path, call.Sender); err != nil {
				return err
			}
			p.close(path, false)
			return nil
		},
	}, Properties: map[string]dbus.Property{"version": {Value: uint32(1), Emits: dbus.EmitsConst}},
		Signals: []dbus.SignalInfo{{Name: "Closed", Args: []dbus.ArgInfo{{Name: "details", Type: "a{sv}"}}}}})
}

// close ends a session: the app's doing, or ours, which the app is told of.
func (p *portal) close(path dbus.ObjectPath, tell bool) {
	p.mu.Lock()
	s := p.sessions[path]
	delete(p.sessions, path)
	p.mu.Unlock()
	if s == nil {
		return
	}
	for _, id := range s.shares {
		p.unshare(id)
	}
	for _, remote := range s.remotes {
		remote.Close()
	}
	p.bus.Unexport(path, portalAPI+"Session")
	if tell {
		p.tell(s.app, path, portalAPI+"Session", "Closed", results{})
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
		for session, s := range p.sessions {
			if s.app == name {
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

// FileChooser: the toolkit's file dialog, in a window of its own: clinux-shell pick, which
// is an app like any other to the display.

// pick is what clinux-shell pick is asked, as JSON on its input.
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

// askPick runs clinux-shell pick and gives what was chosen, nothing when the person did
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
