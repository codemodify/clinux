package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codemodify/alinux/system-config/engine"
	"github.com/codemodify/alinux/system-config/rpc"
	. "github.com/codemodify/alinux/system-config/settings"
	ui "goframework.io/desktop-ui"
	_ "goframework.io/desktop-ui-themes-desktop"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// machine has a clock, Wi-Fi networks and many services.
type machine struct {
	mu      sync.Mutex
	clock   Values
	joined  string
	guard   int
	stopped string // a service that stopped by itself
	applied []Change
	hold    chan struct{} // an update waits for it, where there is one
}

func (m *machine) About() Area {
	return Area{ID: "time", Title: "Date and time", Help: "The clock of this machine and where it is."}
}

func (m *machine) Read(context.Context) ([]Section, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	zones := []string{"UTC"}
	for i := range 40 {
		zones = append(zones, fmt.Sprintf("Europe/City%02d", i))
	}
	wifi := Section{ID: "wifi", Title: "Wi-Fi networks", List: true, Fields: []Field{{ID: "state", Title: "State", Kind: Text, ReadOnly: true}}}
	for _, n := range []string{"Home", "Cafe"} {
		state := ""
		if m.joined == n {
			state = "connected"
		}
		wifi.Records = append(wifi.Records, Record{Key: n, Title: n, Values: Values{"state": state}, Actions: []Action{
			{ID: "join", Title: "Connect", Fields: []Field{{ID: "password", Title: "Password", Kind: Secret, Required: true}}}}})
	}
	many := Section{ID: "many", Title: "Services", List: true, Fields: []Field{{ID: "on", Title: "Running", Kind: Switch}}}
	for i := range 30 {
		many.Records = append(many.Records, Record{Key: fmt.Sprint(i), Title: fmt.Sprintf("Service %02d", i), Values: Values{"on": SwitchValue(i%2 == 0 && fmt.Sprint(i) != m.stopped)}})
	}
	return []Section{{ID: "clock", Title: "Clock", KeepWithin: m.guard, Fields: []Field{{ID: "now", Title: "Now", Kind: Text, ReadOnly: true},
		{ID: "zone", Title: "Time zone", Kind: Choice, Required: true, Options: Options(zones...)},
		{ID: "automatic", Title: "Set automatically", Kind: Switch}},
		Records: []Record{{Values: maps.Clone(m.clock)}},
		Actions: []Action{{ID: "update", Title: "Update", Confirm: "Really update?", Long: true}}}, wifi, many}, nil
}

func (m *machine) Apply(_ context.Context, c Change) (*Request, error) {
	if c.Action == "update" && m.hold != nil {
		fmt.Fprintln(c.Output, "downloading things")
		<-m.hold
		return nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.applied = append(m.applied, c)
	switch c.Action {
	case "":
		if c.Section != "clock" {
			return nil, nil
		}
		old := maps.Clone(m.clock)
		maps.Copy(m.clock, c.Values)
		return &Request{Area: "time", Section: "clock", Values: Values{"zone": old["zone"], "automatic": old["automatic"]}}, nil
	case "join":
		if c.Values["password"] != "right one" {
			return nil, Errorf("password", "could not connect")
		}
		m.joined = c.Key
	case "update":
		fmt.Fprintln(c.Output, "downloading things")
	}
	return nil, nil
}

func (m *machine) value(id string) string { m.mu.Lock(); defer m.mu.Unlock(); return m.clock[id] }

// screen drives the window as a person would, without a display.
type screen struct {
	*testing.T
	app *ui.Application
	win *ui.Window
	w   *window
}

func start(t *testing.T, guard int) (*machine, *screen) {
	m := &machine{clock: Values{"now": "noon", "zone": "UTC", "automatic": On}, guard: guard}
	e, err := engine.New(t.TempDir(), m)
	if err != nil {
		t.Fatal(err)
	}
	app := ui.New(ui.Options{Headless: true, Theme: style.ThemeOverride{Pack: "breeze6-night"}})
	win, err := app.NewWindow(platform.WindowOptions{Width: 980, Height: 680, Headless: true})
	if err != nil {
		t.Fatal(err)
	}
	w := newWindow(app.Post)
	w.service = rpc.Local{Engine: e}
	win.SetContent(w.root)
	w.start()
	s := &screen{t, app, win, w}
	s.see("Time zone", "UTC")
	return m, s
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
		case *widgets.MessageBox:
			fmt.Fprintln(&b, c.Text())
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

func (s *screen) gone(text string) {
	s.Helper()
	s.until(fmt.Sprintf("%q to go", text), func() bool { return !strings.Contains(s.text(), text) })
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

// last is the newest widget of a kind.
func last[T widget.Component](s *screen) T {
	s.Helper()
	var found T
	ok := false
	for _, c := range s.all() {
		if x, is := c.(T); is {
			found, ok = x, true
		}
	}
	if !ok {
		s.Fatalf("no %T:\n%s", found, s.text())
	}
	return found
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

func TestSwitchAppliesAtOnce(t *testing.T) {
	m, s := start(t, 0)
	s.shot("page")
	s.win.ClickComponent(last[*widgets.Switch](s))
	s.until("the switch to apply", func() bool { return m.value("automatic") == Off })
	if m.value("zone") != "UTC" {
		t.Fatal("the switch changed the time zone")
	}
	s.until("the page to follow", func() bool { return !last[*widgets.Switch](s).On })
}

func TestFormStaysOpenOnAMistake(t *testing.T) {
	m, s := start(t, 0)
	s.press("Change…")
	s.see("Apply")
	s.shot("form")
	zone := last[*widgets.ComboBox](s)
	zone.SetText("Nowhere")
	s.press("Apply")
	s.see(`"Nowhere" is not in the list.`)
	s.shot("mistake")
	zone.SetText("europe/city07")
	s.press("Apply")
	s.gone("[Apply]")
	s.see("Europe/City07")
	if m.value("zone") != "Europe/City07" {
		t.Fatal(m.value("zone"))
	}
}

func TestJoinWithASecret(t *testing.T) {
	m, s := start(t, 0)
	s.press("Connect")
	s.see("Password")
	s.win.FocusOn(last[*widgets.SecretField](s))
	s.win.Type("wrong one")
	connect := func() {
		for _, c := range s.all() { // the form's button, over the page's
			if b, ok := c.(*widgets.Button); ok && b.Text == "Connect" && b.Primary {
				s.win.ClickComponent(b)
				return
			}
		}
		t.Fatal("no button in the form")
	}
	connect()
	s.see("Could not connect.")
	s.win.FocusOn(last[*widgets.SecretField](s))
	s.win.Press(platform.KeyA, platform.ModCtrl)
	s.win.Type("right one")
	connect()
	s.gone("Password")
	s.see("State: connected")
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.joined != "Cafe" {
		t.Fatal(m.joined)
	}
}

func TestLongActionAsksAndShowsProgress(t *testing.T) {
	_, s := start(t, 0)
	s.press("Update")
	s.see("Really update?")
	s.shot("confirm")
	s.press("Cancel")
	s.gone("Really update?")
	s.press("Update")
	s.see("Really update?")
	s.press("Update")
	s.see("downloading things", "Update: done")
	s.shot("progress")
	s.press("Close")
	s.gone("downloading things")
}

// A long change sent to the background opens again, by its own button or by the
// action asked for again; it is not started twice.
func TestLongActionInTheBackground(t *testing.T) {
	m, s := start(t, 0)
	m.hold = make(chan struct{})
	s.press("Update")
	s.see("Really update?")
	s.press("Update")
	s.see("downloading things")
	s.press("Continue in the background")
	s.gone("downloading things")
	s.see("Show progress")
	s.press("Update")
	s.see("downloading things")
	s.gone("Really update?")
	s.gone("Another change")
	s.press("Continue in the background")
	s.press("Show progress")
	s.see("downloading things")
	close(m.hold)
	s.see("Update: done")
	s.press("Close")
	s.gone("downloading things")
	s.gone("Show progress")
}

func TestKeepOrReverse(t *testing.T) {
	m, s := start(t, 60)
	turn := func() { s.win.ClickComponent(last[*widgets.Switch](s)) }
	turn()
	s.see("Keep this change?", "reversed in")
	s.shot("keep")
	s.press("Keep")
	s.gone("Keep this change?")
	if m.value("automatic") != Off {
		t.Fatal("not kept")
	}
	s.until("the page", func() bool { return !last[*widgets.Switch](s).On })
	turn()
	s.press("Reverse it")
	s.until("the change to be reversed", func() bool { return m.value("automatic") == Off })
	s.gone("Keep this change?")
}

func TestNoAnswerReverses(t *testing.T) {
	m, s := start(t, 1)
	s.win.ClickComponent(last[*widgets.Switch](s))
	s.see("Keep this change?")
	s.gone("Keep this change?")
	s.until("the change to be reversed", func() bool { return m.value("automatic") == On })
	s.until("the page to follow", func() bool { return last[*widgets.Switch](s).On })
}

func TestUndoFromTheHistory(t *testing.T) {
	m, s := start(t, 0)
	s.win.ClickComponent(last[*widgets.Switch](s))
	s.until("the change", func() bool { return m.value("automatic") == Off })
	s.press("Changes…")
	s.see("[Undo]")
	table := last[*widgets.TableView](s)
	s.win.FocusOn(table)
	s.win.Press(platform.KeyDown)
	s.shot("history")
	s.press("Undo")
	s.until("the undo", func() bool { return m.value("automatic") == On })
}

func TestPasswordQuestion(t *testing.T) {
	_, s := start(t, 0)
	type reply struct {
		password string
		ok       bool
	}
	ask := func(ctx context.Context) chan reply {
		c := make(chan reply, 1)
		go func() { p, ok := s.w.askPassword(ctx, "Password: "); c <- reply{string(p), ok} }()
		return c
	}
	c := ask(context.Background())
	s.see("Approval")
	s.shot("password")
	s.win.Type("secret")
	s.win.Press(platform.KeyReturn)
	if r := <-c; r != (reply{"secret", true}) {
		t.Fatal(r)
	}
	s.gone("Approval")
	c = ask(context.Background())
	s.see("Approval")
	s.win.Press(platform.KeyEscape)
	if r := <-c; r.ok {
		t.Fatal(r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	c = ask(ctx)
	s.see("Approval")
	cancel()
	<-c
	s.gone("Approval")
}

func TestSummary(t *testing.T) {
	s := Section{Fields: []Field{{ID: "a", Title: "Address", Kind: Text}, {ID: "on", Title: "Trusted", Kind: Switch}, {ID: "p", Title: "Password", Kind: Secret}}}
	if got := summary(s, Record{Values: Values{"a": "1", "on": On, "p": "x"}}); got != "Address: 1  ·  Trusted" {
		t.Fatal(got)
	}
}

func TestChangesFromOutside(t *testing.T) {
	m, s := start(t, 0)
	table := last[*widgets.TableView](s)
	table.SelectCell(20, 0)
	table.ScrollTo(200)
	table.RequestFocus()
	at := table.OffsetY
	if !table.Focused() || at == 0 {
		t.Fatal("the table was not ready", at)
	}
	m.mu.Lock()
	m.clock["zone"] = "Europe/City07"
	m.mu.Unlock()
	s.see("Europe/City07")
	if last[*widgets.TableView](s) != table || !table.Focused() {
		t.Fatal("a change elsewhere on the page disturbed the table")
	}
	m.mu.Lock()
	m.stopped = "18"
	m.mu.Unlock()
	s.until("the table to be drawn again", func() bool { return last[*widgets.TableView](s) != table })
	table = last[*widgets.TableView](s)
	if table.Selected != 20 || !table.Focused() || table.OffsetY != at {
		t.Fatal("the row, the keyboard or the place was lost", table.Selected, table.Focused(), table.OffsetY, at)
	}
}

func TestSidebar(t *testing.T) {
	areas := []Area{
		{ID: "keyboard", Title: "Keyboard", Group: "hardware", GroupTitle: "Hardware"},
		{ID: "mouse", Title: "Mouse", Group: "hardware", GroupTitle: "Hardware"},
		{ID: "time", Title: "Date and time", Group: "time", GroupTitle: "Date and time"},
		{ID: "updates", Title: "System", Group: "updates", GroupTitle: "Updates"},
		{ID: "extra", Title: "Extra"},
	}
	var got []string
	for _, r := range sidebar(areas) {
		if r.area < 0 {
			got = append(got, "# "+r.title)
		} else if r.under {
			got = append(got, "  "+r.title)
		} else {
			got = append(got, r.title)
		}
	}
	want := []string{"# Hardware", "  Keyboard", "  Mouse", "Date and time", "# Updates", "  System", "Extra"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("sidebar %q, want %q", got, want)
	}
}

// A search finds a setting on any page, and opens its page.
func TestSearch(t *testing.T) {
	_, s := start(t, 0)
	s.see("Time zone")
	s.app.Post(func() { s.w.find.SetText("autom"); s.w.search("autom") })
	s.see("Search", "Set automatically")
	s.press("Set automatically")
	s.see("Time zone")
	s.app.Post(func() { s.w.search("zebra") })
	s.see("No setting is called that.")
}

// Every page system-config lays out has an icon named.
func TestPageIcons(t *testing.T) {
	for _, g := range Layout {
		for _, p := range g.Pages {
			if pageIcons[p.ID] == style.IconNone {
				t.Errorf("page %q has no icon", p.ID)
			}
		}
	}
}
