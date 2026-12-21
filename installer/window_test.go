package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codemodify/alinux/installer/install"
	"github.com/codemodify/alinux/system-config/settings"
	ui "goframework.io/desktop-ui"
	_ "goframework.io/desktop-ui-themes-desktop"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// fake is a machine with one disk.
type fake struct {
	mu        sync.Mutex
	layout    string
	installed settings.Values
	fail      bool
	defaults  bool // the definition starts the form with a user and password
	restarted bool
}

func (*fake) Choices() (install.Choices, error) {
	zones := []string{"UTC"}
	for i := range 40 {
		zones = append(zones, fmt.Sprintf("Europe/City%02d", i))
	}
	return install.Choices{Disks: settings.Titled("/dev/vda", "/dev/vda  64 GB  Virtual"), Keyboards: settings.Options("de", "fr", "us"),
		Languages: settings.Options("C.UTF-8", "en_US.UTF-8"), Zones: settings.Options(zones...)}, nil
}
func (f *fake) Keyboard(l string) error { f.mu.Lock(); defer f.mu.Unlock(); f.layout = l; return nil }
func (f *fake) Install(_ context.Context, v settings.Values, output func(string), event func(install.Event)) error {
	for _, line := range []string{
		`{"steps":[{"id":"disk","title":"Prepare disk","weight":3},{"id":"os","title":"Install OS"},{"id":"packages","title":"Verify + unpack packages","weight":37,"parent":"os"},{"id":"system","weight":50,"parent":"os"},{"id":"account","title":"Set up account","weight":2,"parent":"os"},{"id":"boot","title":"Set up boot","weight":8,"parent":"os"},{"id":"done","title":"Done"}]}`,
		`{"step":"disk"}`,
		`{"step":"packages","done":3,"total":3,"item":"glibc"}`,
		`{"step":"system","parts":[{"id":"alinux","title":"Base system (alinux)","total":2},{"id":"blinux","title":"Sandboxes (blinux)","total":1}]}`,
		`{"step":"system","part":"alinux","done":2,"total":2,"item":"glibc"}`,
	} {
		e, _ := install.ParseEvent([]byte(line))
		event(e)
	}
	output("formatting\r50%\r100%\n")
	output("copying\n")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.installed = v
	if f.fail {
		return errors.New("disk error")
	}
	return nil
}
func (f *fake) Restart() error { f.mu.Lock(); defer f.mu.Unlock(); f.restarted = true; return nil }
func (f *fake) get() (string, settings.Values, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.layout, f.installed, f.restarted
}

// screen drives the window as a person would, without a display.
type screen struct {
	*testing.T
	app  *ui.Application
	win  *ui.Window
	w    *window
	quit bool
}

// clinux is clinux's definition, as distro.json gives it on the image.
func clinux() install.Distro {
	d := install.ReadDistro("")
	d.ID, d.Name, d.Parent = "clinux", "clinux", "blinux"
	d.Disk.SystemGiB = 6
	return d
}

func start(t *testing.T, f *fake) *screen {
	app := ui.New(ui.Options{Headless: true, Theme: style.ThemeOverride{Pack: "breeze6"}})
	win, err := app.NewWindow(platform.WindowOptions{Width: 860, Height: 720, Headless: true})
	if err != nil {
		t.Fatal(err)
	}
	d := clinux()
	d.Defaults.Hostname = "coda"
	if !f.defaults {
		d.Defaults.User, d.Defaults.Password = "", ""
	}
	s := &screen{T: t, app: app, win: win}
	s.w = newWindow(app.Post, d, f)
	s.w.quit = func() { s.quit = true }
	win.SetContent(s.w.root)
	s.w.start()
	s.see("Language and keyboard")
	return s
}

func (s *screen) all() []widget.Component {
	var found []widget.Component
	var walk func(widget.Component)
	walk = func(c widget.Component) {
		if c == nil {
			return
		}
		found = append(found, c)
		for _, child := range c.Children() {
			if child.Visible() {
				walk(child)
			}
		}
	}
	walk(s.w.root)
	walk(s.win.Overlay())
	walk(s.win.Popup())
	return found
}

func (s *screen) text() string {
	var b strings.Builder
	for _, c := range s.all() {
		switch c := c.(type) {
		case *widgets.Label:
			fmt.Fprintln(&b, c.Text)
		case *widgets.Button:
			fmt.Fprintln(&b, "["+c.Text+"]")
		case *widgets.TextArea:
			fmt.Fprintln(&b, c.Text)
		case *widgets.Panel:
			fmt.Fprintln(&b, c.Title)
		}
	}
	return b.String()
}

func (s *screen) until(what string, done func() bool) {
	s.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(2 * time.Millisecond) {
		s.app.PumpOnce()
		if done() {
			return
		}
		if time.Now().After(deadline) {
			s.Fatalf("waited for %s:\n%s", what, s.text())
		}
	}
}

func (s *screen) see(texts ...string) {
	s.Helper()
	for _, text := range texts {
		s.until(fmt.Sprintf("%q", text), func() bool { return strings.Contains(s.text(), text) })
	}
}

// press clicks the last button with this text, the one on top.
func (s *screen) press(text string) {
	s.Helper()
	var b *widgets.Button
	s.until("the button "+text, func() bool {
		for _, c := range s.all() {
			if x, ok := c.(*widgets.Button); ok && x.Text == text && x.Enabled() {
				b = x
			}
		}
		return b != nil
	})
	if !s.win.ClickComponent(b) {
		s.Fatalf("cannot click %q:\n%s", text, s.text())
	}
}

func (s *screen) entry(id string) *entry {
	for _, e := range s.w.entries {
		if e.field.ID == id {
			return e
		}
	}
	s.Fatalf("no field %s", id)
	return nil
}

func (s *screen) typeIn(id, text string) {
	switch c := s.entry(id).shown.(type) {
	case *widgets.TextField:
		c.SetText(text)
	case *widgets.SecretField:
		c.SetBytes([]byte(text))
	case *widgets.ComboBox:
		c.SetText(text)
	}
}

// shot keeps a picture when SHOTS names a folder for them.
func (s *screen) shot(name string) {
	if folder := os.Getenv("SHOTS"); folder != "" {
		s.app.PumpOnce()
		if err := s.win.WritePNG(filepath.Join(folder, name+".png")); err != nil {
			s.Fatal(err)
		}
	}
}

func fill(t *testing.T, f *fake) *screen {
	s := start(t, f)
	s.see("Language and keyboard", "Step 1 of 3")
	s.shot("questions")
	s.entry("keyboard").shown.(*widgets.ComboBox).Select(1) // fr
	s.until("the keyboard to change", func() bool { l, _, _ := f.get(); return l == "fr" })
	s.typeIn("timezone", "Nowhere")
	s.press("Next")
	s.see(`"Nowhere" is not in the list.`, "Step 1 of 3")
	s.typeIn("timezone", "europe/city07")
	s.press("Next")
	s.see("You and this machine", "Step 2 of 3")
	s.typeIn("user", "Ann")
	s.typeIn("password", "secret")
	s.typeIn("again", "other")
	s.press("Next")
	s.see("Start with a lowercase letter", "The passwords differ", "Step 2 of 3")
	s.shot("mistakes")
	s.typeIn("user", "ann")
	s.typeIn("again", "secret")
	// Back keeps what was answered.
	s.press("Back")
	s.see("Step 1 of 3")
	s.press("Next")
	s.press("Next")
	s.see("Disk", "Step 3 of 3", "Encrypt the disk")
	s.press("Install…")
	s.see("Erase this disk?", "/dev/vda  64 GB  Virtual")
	s.shot("erase")
	if _, v, _ := f.get(); v != nil {
		t.Fatal("installed before the question was answered")
	}
	return s
}

func TestInstall(t *testing.T) {
	f := &fake{}
	s := fill(t, f)
	s.press("Cancel")
	if _, v, _ := f.get(); v != nil {
		t.Fatal("Cancel erased the disk")
	}
	s.press("Install…")
	s.press("Erase and install")
	s.see("Installed", "100%", "✓  Install OS", "✓  Base system (alinux)", "2 of 2", "✓  Sandboxes (blinux)", "✓  Set up boot", "✓  Done", "log in as ann")
	s.shot("installed")
	if strings.Contains(s.text(), "copying") {
		t.Fatal("the log shows without Show details")
	}
	s.press("Show details")
	s.see("copying", "[Hide details]")
	_, v, _ := f.get()
	if v["disk"] != "/dev/vda" || v["user"] != "ann" || v["password"] != "secret" || v["keyboard"] != "fr" || v["timezone"] != "Europe/City07" || v["language"] != "en_US.UTF-8" || v["encrypt"] != settings.On || v["hostname"] != "coda" {
		t.Fatal(v)
	}
	if strings.Contains(s.text(), "50%") {
		t.Fatal("a line drawn over shows its old state")
	}
	s.press("Restart now")
	s.until("the restart", func() bool { _, _, r := f.get(); return r })
}

// With the definition's user and password, Next and Install are all it takes.
func TestDefaults(t *testing.T) {
	f := &fake{defaults: true}
	s := start(t, f)
	s.press("Next")
	s.press("Next")
	s.press("Install…")
	s.press("Erase and install")
	s.see("Installed", "log in as user")
	if _, v, _ := f.get(); v["user"] != "user" || v["password"] != "1" || v["hostname"] != "coda" {
		t.Fatal(v)
	}
}

func TestFailure(t *testing.T) {
	f := &fake{fail: true}
	s := fill(t, f)
	s.press("Erase and install")
	s.see("The installation stopped", "you can try again", "at \u201cSandboxes (blinux)\u201d", "×  Install OS", "×  Sandboxes (blinux)", "·  Set up boot", "·  Done", "copying")
	s.shot("stopped")
	s.press("Try again")
	s.see("Language and keyboard")
	s.press("Quit")
	if !s.quit {
		t.Fatal("Quit does not quit")
	}
	if _, _, r := f.get(); r {
		t.Fatal("restarted")
	}
}

func TestPlain(t *testing.T) {
	for in, want := range map[string]string{
		"Writing inode tables:   0/248\b\b\b\b\b     \b\b\b\b\bdone\r": "Writing inode tables:   done",
		"\t32768, 98304": "        32768, 98304",
		"50%\r100%":      "100%",
		"100%\r50%":      "50%%",
		"\x1b[0mok":      "[0mok",
	} {
		if got := plain(in); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
}

func TestNoDisk(t *testing.T) {
	app := ui.New(ui.Options{Headless: true})
	win, _ := app.NewWindow(platform.WindowOptions{Width: 860, Height: 720, Headless: true})
	w := newWindow(app.Post, clinux(), &none{})
	win.SetContent(w.root)
	w.start()
	s := &screen{T: t, app: app, win: win, w: w}
	s.see("There is no disk to install to", "at least 18 GiB")
}

type none struct{ fake }

func (*none) Choices() (install.Choices, error) { return install.Choices{}, nil }
