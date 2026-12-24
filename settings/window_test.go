package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	paint2d "goframework.io/graphics-paint2d"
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
	keys    Values        // as the keyboard's section has them
	mice    map[string]Values
	apps    map[string]Values // apps playing sound, changed at once
	shown   map[string]Values // screens, standing together
}

func (m *machine) About() Area {
	return Area{ID: "time", Title: "Date and time", Help: "The clock of this machine and where it is.",
		Related: []Related{{ID: "time", Title: "Clock again"}}}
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
	keys := Section{ID: "keys", Title: "Keyboard", Fields: []Field{
		{ID: "model", Title: "Model", Kind: Choice, Options: Titled("", "The machine's", "pc104", "Generic 104-key PC", "pc105", "Generic 105-key PC")},
		{ID: "numlock", Title: "Num Lock on at start", Kind: Switch},
		{ID: "repeat", Title: "Key repeat", Kind: Switch},
		{ID: "delay", Title: "Delay", Kind: Number, Unit: "ms", Min: 100, Max: 2000, Required: true, Beside: true},
		{ID: "rate", Title: "Rate", Kind: Number, Unit: "repeats/s", Min: 1, Max: 100, Required: true, Beside: true},
		{ID: "try", Title: "Test area", Help: "Type here to test the settings", Kind: Try},
	}, Records: []Record{{Values: maps.Clone(m.keys)}}}
	mice := Section{ID: "mice", Title: "Mice", List: true, Pick: true, None: "No mouse found.", Fields: []Field{
		{ID: "connection", Title: "Connection", Kind: Text, ReadOnly: true},
		{ID: "speed", Title: "Pointer speed", Kind: Number, Min: -100, Max: 100, Required: true},
		{ID: "rotation", Title: "Angle", Kind: Number, Unit: "°", Min: 0, Max: 359, Required: true},
	}}
	for _, key := range []string{"mouse-a", "mouse-b"} {
		r := Record{Key: key, Title: map[string]string{"mouse-a": "Desk mouse", "mouse-b": "Travel mouse"}[key], Values: maps.Clone(m.mice[key]),
			Defaults: Values{"speed": "0", "rotation": "0"}}
		if key == "mouse-b" {
			r.Lacks = []string{"rotation"}
		}
		mice.Records = append(mice.Records, r)
	}
	apps := Section{ID: "playing", Title: "Apps playing", List: true, Each: true, Instant: true, Fields: []Field{
		{ID: "volume", Title: "Volume", Kind: Number, Unit: "%", Max: 150, Required: true, Slide: true},
		{ID: "out", Title: "Plays on", Kind: Choice, Required: true},
	}}
	for _, key := range []string{"music", "film"} {
		apps.Records = append(apps.Records, Record{Key: key, Title: key + " player", Values: maps.Clone(m.apps[key]),
			Options: map[string][]Option{"out": Options(key+"-speakers", key+"-headphones")}})
	}
	screens := Section{ID: "screens", Title: "Screens", List: true, Pick: true, Arrange: true, Fields: []Field{
		{ID: "kind", Title: "Kind", Kind: Text, ReadOnly: true},
		{ID: "x", Title: "Left", Kind: Number, Min: -9999, Max: 9999, Hidden: true},
		{ID: "y", Title: "Top", Kind: Number, Min: -9999, Max: 9999, Hidden: true},
	}}
	for _, key := range []string{"left", "right"} {
		screens.Records = append(screens.Records, Record{Key: key, Title: key + " screen", Values: maps.Clone(m.shown[key])})
	}
	return []Section{keys, mice, screens, apps, {ID: "clock", Title: "Clock", KeepWithin: m.guard, Admin: true, Fields: []Field{{ID: "now", Title: "Now", Kind: Text, ReadOnly: true},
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
		if c.Section == "keys" {
			maps.Copy(m.keys, c.Values)
			return nil, nil
		}
		if c.Section == "playing" {
			maps.Copy(m.apps[c.Key], c.Values)
			return nil, nil
		}
		if c.Section == "mice" {
			maps.Copy(m.mice[c.Key], c.Values)
			return nil, nil
		}
		if c.Section == "screens" {
			maps.Copy(m.shown[c.Key], c.Values)
			return nil, nil
		}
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

// wrap, where a test sets it, stands between the window and its service.
var wrap func(rpc.Service) rpc.Service

// plugged is a service with one more page while a device is plugged in.
type plugged struct {
	rpc.Service
	in *atomic.Bool
}

func (p plugged) Areas(ctx context.Context) ([]Area, error) {
	areas, err := p.Service.Areas(ctx)
	if p.in.Load() {
		areas = append(areas, Area{ID: "tablet", Title: "Drawing tablet"})
	}
	return areas, err
}

func TestPagesComeAndGo(t *testing.T) {
	in := &atomic.Bool{}
	wrap = func(r rpc.Service) rpc.Service { return plugged{r, in} }
	defer func() { wrap = nil }()
	_, s := start(t, 0)
	go s.w.followPages(20 * time.Millisecond) // sooner than the window's own
	shown := func() bool {
		return slices.ContainsFunc(s.w.rows, func(r row) bool { return r.title == "Drawing tablet" })
	}
	in.Store(true)
	s.until("the tablet's page", shown)
	in.Store(false)
	s.until("the tablet's page to go", func() bool { return !shown() })
}

// waited counts the changes still on their way, which the end of a test waits for.
type waited struct {
	rpc.Service
	busy *sync.WaitGroup
}

func (w waited) Apply(ctx context.Context, r Request, progress func(string)) (*engine.Pending, error) {
	w.busy.Add(1)
	defer w.busy.Done()
	return w.Service.Apply(ctx, r, progress)
}

func (w waited) Undo(ctx context.Context, id int, replace bool) error {
	w.busy.Add(1)
	defer w.busy.Done()
	return w.Service.Undo(ctx, id, replace)
}

func (w waited) Keep(ctx context.Context) error {
	w.busy.Add(1)
	defer w.busy.Done()
	return w.Service.Keep(ctx)
}

func start(t *testing.T, guard int) (*machine, *screen) {
	m := &machine{clock: Values{"now": "noon", "zone": "UTC", "automatic": On}, guard: guard,
		keys: Values{"model": "", "numlock": Off, "repeat": On, "delay": "600", "rate": "25"},
		mice: map[string]Values{"mouse-a": {"connection": "USB", "speed": "-20", "rotation": "0"}, "mouse-b": {"connection": "Bluetooth", "speed": "10"}},
		apps: map[string]Values{"music": {"volume": "80", "out": "music-speakers"}, "film": {"volume": "50", "out": "film-speakers"}},
		shown: map[string]Values{"left": {"kind": "Built in", "x": "0", "y": "0", "width": "1000", "height": "600"},
			"right": {"kind": "Plugged in", "x": "1000", "y": "0", "width": "1000", "height": "600"}}}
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
	busy := &sync.WaitGroup{}
	w.service = waited{rpc.Local{Engine: e}, busy}
	if wrap != nil {
		w.service = wrap(w.service)
	}
	win.SetContent(w.root)
	w.start()
	// The engine's folder goes once what still writes to it is done; cleanups run in the
	// other order.
	t.Cleanup(busy.Wait)
	t.Cleanup(w.close)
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
		case *widgets.ComboBox:
			fmt.Fprintln(&b, c.Text())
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

func first[T widget.Component](s *screen) T {
	s.Helper()
	for _, c := range s.all() {
		if x, is := c.(T); is {
			return x
		}
	}
	var none T
	s.Fatalf("no %T:\n%s", none, s.text())
	return none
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

func TestSwitchWaitsForApply(t *testing.T) {
	m, s := start(t, 0)
	s.shot("page")
	if s.w.put.Enabled() {
		t.Fatal("Apply is ready before anything was set")
	}
	s.win.ClickComponent(last[*widgets.Switch](s))
	if !s.w.put.Enabled() || m.value("automatic") != On {
		t.Fatal("the switch did not wait for Apply")
	}
	if got := s.w.command.Text; !s.w.command.Visible() || !strings.HasPrefix(got, "system-config set ") || !strings.HasSuffix(got, " automatic=off") {
		t.Errorf("the change as a command: %q", got)
	}
	s.press("Apply")
	s.until("the switch to apply", func() bool { return m.value("automatic") == Off })
	if m.value("zone") != "UTC" {
		t.Fatal("the switch changed the time zone")
	}
	s.until("the page to follow", func() bool { return !last[*widgets.Switch](s).On && !s.w.put.Enabled() })
}

// Try changes it for now, and says so above the page until it is kept or undone.
func TestTry(t *testing.T) {
	m, s := start(t, 0)
	s.win.ClickComponent(last[*widgets.Switch](s))
	if !s.w.tryIt.Enabled() {
		t.Fatal("Try is not ready")
	}
	s.press("Try")
	s.until("the change to be tried", func() bool { return m.value("automatic") == Off && s.w.trial.Visible() })
	if !strings.Contains(s.w.trialText.Text, "Trying:") {
		t.Errorf("the trial says %q", s.w.trialText.Text)
	}
	s.shot("trial")
	s.press("Undo")
	s.until("the change to go back", func() bool { return m.value("automatic") == On && !s.w.trial.Visible() })

	s.until("the page to follow", func() bool { return last[*widgets.Switch](s).On })
	s.win.ClickComponent(last[*widgets.Switch](s))
	s.press("Try")
	s.until("the change to be tried again", func() bool { return s.w.trial.Visible() })
	s.press("Keep")
	s.until("the trial to end", func() bool { return !s.w.trial.Visible() })
	if m.value("automatic") != Off {
		t.Error("a kept change went back")
	}
}

// approving holds an approval for two minutes once a change was made.
type approving struct {
	rpc.Service
	made *atomic.Bool
}

func (a approving) Apply(ctx context.Context, r Request, progress func(string)) (*engine.Pending, error) {
	a.made.Store(true)
	return a.Service.Apply(ctx, r, progress)
}

func (a approving) Approval(context.Context) (time.Duration, error) {
	if a.made.Load() {
		return 2 * time.Minute, nil
	}
	return 0, nil
}

func TestAdminMarks(t *testing.T) {
	wrap = func(r rpc.Service) rpc.Service { return approving{r, &atomic.Bool{}} }
	defer func() { wrap = nil }()
	m, s := start(t, 0)
	s.see("Changes here ask for an administrator's password")
	if s.w.put.Icon == style.IconLock {
		t.Fatal("Apply is marked with nothing set")
	}
	s.win.ClickComponent(last[*widgets.Switch](s))
	if s.w.put.Icon != style.IconLock {
		t.Fatal("Apply is not marked")
	}
	s.shot("admin")
	s.press("Apply")
	s.until("the change and the approval", func() bool { return m.value("automatic") == Off && s.w.approval.Visible() })
	if s.w.approval.Text != "Approved for 2 more minutes" {
		t.Errorf("the approval says %q", s.w.approval.Text)
	}
	s.win.ClickComponent(last[*widgets.Switch](s))
	if s.w.put.Icon == style.IconLock {
		t.Error("Apply is marked while approved")
	}
}

func TestMistakeShowsWhereItIs(t *testing.T) {
	m, s := start(t, 0)
	zone := last[*widgets.ComboBox](s)
	zone.SetText("Nowhere")
	zone.OnEdit(zone.Text())
	s.press("Apply")
	s.see(`"Nowhere" is not in the list.`)
	s.shot("mistake")
	zone = last[*widgets.ComboBox](s)
	zone.SetText("europe/city07")
	zone.OnEdit(zone.Text())
	s.press("Apply")
	s.until("the zone to apply", func() bool { return m.value("zone") == "Europe/City07" })
	s.until("the page to follow", func() bool { return !s.w.put.Enabled() })
}

func TestResetForgetsWhatWasSet(t *testing.T) {
	m, s := start(t, 0)
	s.win.ClickComponent(last[*widgets.Switch](s))
	s.press("Reset")
	if s.w.put.Enabled() || !last[*widgets.Switch](s).On || m.value("automatic") != On {
		t.Fatal("Reset did not show the settings as they are")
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
	turn := func() { s.win.ClickComponent(last[*widgets.Switch](s)); s.press("Apply") }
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
	s.press("Apply")
	s.see("Keep this change?")
	s.gone("Keep this change?")
	s.until("the change to be reversed", func() bool { return m.value("automatic") == On })
	s.until("the page to follow", func() bool { return last[*widgets.Switch](s).On })
}

func TestUndoFromTheHistory(t *testing.T) {
	m, s := start(t, 0)
	s.win.ClickComponent(last[*widgets.Switch](s))
	s.press("Apply")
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
	for _, r := range sidebar(areas, false) {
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

// The button on This Machine's heading hides the pages of devices the machine has none
// of, and shows them again; the choice is kept.
func TestHideMissing(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	areas := []Area{
		{ID: "keyboard", Title: "Keyboard", Group: "hardware", GroupTitle: "This Machine"},
		{ID: "tablet", Title: "Drawing tablet", Group: "hardware", GroupTitle: "This Machine", Absent: true},
		{ID: "mouse", Title: "Mouse", Group: "hardware", GroupTitle: "This Machine"},
	}
	w := &window{list: widgets.NewListView(0, func(int) string { return "" }, nil)}
	w.relist(areas)
	titles := func() (out []string) {
		for _, r := range w.rows {
			out = append(out, r.title)
		}
		return out
	}
	if got := titles(); !slices.Equal(got, []string{"This Machine", "Keyboard", "Drawing tablet", "Mouse"}) {
		t.Fatalf("at first %v", got)
	}
	buttons := w.headingButtons(0)
	if len(buttons) != 1 || w.headingButtons(1) != nil {
		t.Fatalf("the heading's buttons %v, a page's %v", buttons, w.headingButtons(1))
	}
	buttons[0].OnClick()
	if got := titles(); !slices.Equal(got, []string{"This Machine", "Keyboard", "Mouse"}) {
		t.Errorf("hidden: %v", got)
	}
	if !loadView().HideMissing {
		t.Error("the choice is not kept")
	}
	w.headingButtons(0)[0].OnClick()
	if got := titles(); len(got) != 4 || loadView().HideMissing {
		t.Errorf("shown again: %v", got)
	}
	// With no device missing there is nothing to hide, and no button.
	areas[1].Absent = false
	w.relist(areas)
	if w.headingButtons(0) != nil {
		t.Error("a button with nothing to hide")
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

func TestOneApplyForThePage(t *testing.T) {
	m, s := start(t, 0)
	s.see("Model", "The machine's", "Key repeat", "Delay:", "ms", "Rate:", "repeats/s", "Test area")
	delay := first[*widgets.NumberField](s)
	delay.SetValue(200)
	delay.OnInput(200)
	s.win.ClickComponent(last[*widgets.Switch](s)) // the clock's, in another section
	s.shot("keyboard")
	s.press("Apply")
	s.until("both to apply", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.keys["delay"] == "200" && m.clock["automatic"] == Off
	})
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.keys["rate"] != "25" || m.keys["model"] != "" {
		t.Fatalf("more than the delay changed: %v", m.keys)
	}
}

func TestDevicesOneAtATime(t *testing.T) {
	m, s := start(t, 0)
	s.see("Device", "Desk mouse", "USB", "Angle", "[Defaults]")
	device := func() *widgets.ComboBox {
		for _, c := range s.all() {
			if b, ok := c.(*widgets.ComboBox); ok && b.AccessibleName() == "Device" {
				return b
			}
		}
		s.Fatal("no device chooser")
		return nil
	}
	var speed *widgets.NumberField // the desk mouse's
	for _, c := range s.all() {
		if n, ok := c.(*widgets.NumberField); ok && n.AccessibleName() == "Pointer speed" {
			speed = n
		}
	}
	speed.SetValue(30)
	speed.OnInput(30)
	device().Select(1)
	device().OnInput(1)
	s.see("Travel mouse", "Bluetooth")
	if strings.Contains(s.text(), "Angle") {
		t.Fatal("a mouse without an angle shows one")
	}
	s.press("Defaults")
	s.shot("devices")
	s.press("Apply") // both mice, the one not shown too
	s.until("both mice to apply", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.mice["mouse-a"]["speed"] == "30" && m.mice["mouse-b"]["speed"] == "0"
	})
}

func TestSoundChangesAtOnce(t *testing.T) {
	m, s := start(t, 0)
	s.see("music player", "film player", "music-speakers", "film-speakers")
	var volume *widgets.Slider // the film player's
	for _, c := range s.all() {
		if n, ok := c.(*widgets.Slider); ok && n.AccessibleName() == "Volume" {
			volume = n
		}
	}
	s.see("80%", "50%")
	volume.SetValue(20)
	volume.OnInput(20)
	s.until("the volume to apply without Apply", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.apps["film"]["volume"] == "20"
	})
	if s.w.put.Enabled() {
		t.Fatal("Apply waits for a change that is made already")
	}
}

func TestScreensDragged(t *testing.T) {
	m, s := start(t, 0)
	s.see("left screen", "Built in")
	view := first[*arrangement](s)
	// The test runs the window's loop itself (until), so this is the window's thread.
	onUI := func(fn func()) { fn() }
	middle := func(key string) (at paint2d.Point) {
		onUI(func() {
			for _, p := range view.boxes {
				if p.key == key {
					r := view.rect(p)
					at = paint2d.Pt((r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2)
				}
			}
		})
		return at
	}
	// A click shows the screen.
	at := middle("right")
	onUI(func() {
		view.MousePress(widget.MouseEvent{Pos: at})
		view.MouseRelease(widget.MouseEvent{Pos: at})
	})
	s.see("Plugged in")
	// Dragged below the other, by half its height and more.
	view = first[*arrangement](s)
	var k float32
	onUI(func() { k, _ = view.view() })
	at = middle("right")
	to := paint2d.Pt(at.X-1000*k, at.Y+700*k)
	onUI(func() {
		view.MousePress(widget.MouseEvent{Pos: at})
		view.MouseMove(widget.MouseEvent{Pos: paint2d.Pt(at.X-200, at.Y+20)})
		view.MouseMove(widget.MouseEvent{Pos: to})
		view.MouseRelease(widget.MouseEvent{Pos: to})
	})
	s.see("Apply")
	if os.Getenv("SHOTS") != "" {
		// The arrangement at the top of the page, for the picture.
		now := first[*arrangement](s)
		top := float32(0)
		for c := widget.Component(now); c != nil; c = c.Parent() {
			if scroll, ok := c.Parent().(*widgets.ScrollView); ok {
				scroll.ScrollTo(top - 60)
				break
			}
			top += c.Bounds().Min.Y
		}
		s.shot("screens")
	}
	s.press("Apply")
	s.until("the place to be applied", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		x, _ := strconv.Atoi(m.shown["right"]["x"])
		y, _ := strconv.Atoi(m.shown["right"]["y"])
		return x > -20 && x < 20 && y > 680 && y < 720
	})
}

func TestLinks(t *testing.T) {
	_, s := start(t, 0)
	s.until("the related links", func() bool {
		return slices.ContainsFunc(s.all(), func(c widget.Component) bool { _, is := c.(*widgets.LinkButton); return is })
	})
	link := first[*widgets.LinkButton](s)
	if link.Text != "Clock again" || link.URI != "settings:time" {
		t.Fatalf("%q %q", link.Text, link.URI)
	}
	s.shot("related")
	// A link naming a section opens the page with that section at the top.
	s.w.scroll.ScrollTo(0)
	s.w.openLink("time", "clock")
	s.until("the clock in view", func() bool { return s.w.scroll.OffsetY > 0 })
	s.shot("linked")
	link = first[*widgets.LinkButton](s)
	s.w.scroll.ScrollTo(0)
	link.Open()
	s.until("the page again", func() bool { return s.w.current == "time" })
}

func TestFileField(t *testing.T) {
	e := newEntry(Field{ID: "config", Title: "WireGuard file", Kind: File}, "", nil)
	if v, err := e.value(); v != "" || err != nil {
		t.Fatal(v, err)
	}
	path := filepath.Join(t.TempDir(), "office.conf")
	if err := os.WriteFile(path, []byte("[Interface]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if text, err := readSmall(path); text != "[Interface]\n" || err != nil {
		t.Fatal(text, err)
	}
	if err := os.WriteFile(path, make([]byte, MaxFile+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSmall(path); err == nil {
		t.Fatal("a large file is read")
	}
}

// A field that counts only while a switch is on is greyed while it is off, and
// comes back as the switch is turned on, before Apply.
func TestFieldGreyedUntilItCounts(t *testing.T) {
	s := Section{ID: "typing", Fields: []Field{{ID: "slow", Title: "Slow keys", Kind: Switch},
		{ID: "slow_for", Title: "Held for", Kind: Number, Min: 50, Max: 5000, Required: true, When: "slow"}}}
	f := &form{s: s, r: Record{Values: Values{"slow": Off, "slow_for": "300"}}}
	for _, field := range s.Fields {
		f.entries = append(f.entries, newEntry(field, f.r.Values[field.ID], nil))
	}
	f.grey()
	on, time := f.entries[0].shown.(*widgets.Switch), f.entries[1].shown.(*widgets.NumberField)
	if time.Enabled() || !on.Enabled() {
		t.Fatal("the time is not greyed while slow keys are off")
	}
	on.On = true
	f.grey()
	if !time.Enabled() {
		t.Fatal("the time is still greyed with slow keys on")
	}
}
