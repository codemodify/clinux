package main

import (
	"encoding/json"
	"github.com/codemodify/clinux/window-manager/internal/applet"
	batteries "github.com/codemodify/clinux/window-manager/internal/battery"
	"github.com/codemodify/clinux/window-manager/internal/players"
	widgets "goframework.io/desktop-ui-widgets"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/board"
	"github.com/codemodify/clinux/window-manager/internal/entries"
	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	ui "goframework.io/desktop-ui"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
	dbus "goframework.io/system-dbus"
)

// desk is a shell without a display.
type desk struct {
	*testing.T
	s      *shell
	orders []talk.Order
}

func begin(t *testing.T) *desk {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	d := &desk{T: t}
	app := ui.New(ui.Options{Headless: true, Theme: style.ThemeOverride{Pack: "breeze6-night"}})
	d.s = newShell(app, func(o talk.Order) { d.orders = append(d.orders, o) })
	d.s.dockPrefs.Off = true // the panel's tests; the dock's turn it on
	d.s.apps = []entries.App{{ID: "org.example.Mail", Name: "Mail", Comment: "Read and write letters", Icon: "mail", Exec: []string{"mail"}},
		{ID: "clinux-terminal", Name: "Terminal", Generic: "Terminal", Exec: []string{"clinux-terminal"}}}
	d.s.status = status{Sound: true, Volume: 40, Light: 70, Battery: 55, Net: "wifi", Wifi: "Home", Bars: 2, HasWifi: true, WifiOn: true, Bluetooth: true, BlueOn: true}
	d.s.hear(talk.News{State: &talk.State{Space: 2, Used: "A", Languages: []string{"us", "method:pinyin"}, Films: 1,
		Screens: []talk.Screen{{Name: "A", Area: link.Rect{W: 1280, H: 800}, Scale: 1}, {Name: "B", Area: link.Rect{X: 1280, W: 1024, H: 768}, Scale: 1}},
		Windows: []talk.Window{{ID: 1, App: "clinux-terminal", Title: "~/src", Space: 2, Screen: "A", Active: true}, {ID: 2, App: "org.example.Mail", Title: "Inbox", Space: 2, Screen: "A"},
			{ID: 3, App: "clinux-terminal", Title: "other", Space: 1, Screen: "A"}, {ID: 4, App: "clinux-terminal", Title: "there", Space: 2, Screen: "B"}}}})
	return d
}

func (d *desk) pump() {
	for range 5 {
		d.s.app.PumpOnce()
	}
}

// see draws a window, into a file if the folder CLINUX_SHOTS is given.
func (d *desk) see(w *ui.Window, name string) *paint2d.Image {
	d.Helper()
	d.pump()
	img := w.Capture()
	if img == nil {
		d.Fatalf("%s is not drawn", name)
	}
	if to := os.Getenv("CLINUX_SHOTS"); to != "" {
		if err := w.WritePNG(filepath.Join(to, name+".png")); err != nil {
			d.Error(err)
		}
	}
	colors := map[color.NRGBA]bool{}
	for i := 0; i+3 < len(img.Pix); i += 4 {
		colors[color.NRGBA{img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3]}] = true
	}
	if len(colors) < 3 {
		d.Errorf("%s is empty", name)
	}
	return img
}

func tiles(c widget.Component) []*tile {
	var out []*tile
	if t, ok := c.(*tile); ok && t.Visible() {
		out = append(out, t)
	}
	for _, k := range c.Children() {
		if k.Visible() {
			out = append(out, tiles(k)...)
		}
	}
	return out
}

func (d *desk) tile(c widget.Component, words string) *tile {
	d.Helper()
	for _, t := range tiles(c) {
		if strings.Contains(t.text+"|"+t.tip, words) {
			return t
		}
	}
	d.Fatalf("there is no %q", words)
	return nil
}

func (d *desk) last() talk.Order {
	d.Helper()
	if len(d.orders) == 0 {
		d.Fatal("nothing was asked of the display")
	}
	return d.orders[len(d.orders)-1]
}

func TestPanel(t *testing.T) {
	d := begin(t)
	if len(d.s.panels) != 2 || d.orders[0].Strips["A"].Top != panelHeight || d.orders[0].Strips["B"].Top != panelHeight {
		t.Fatalf("panels %d, orders %v", len(d.s.panels), d.orders)
	}
	a, b := d.s.panels["A"], d.s.panels["B"]
	d.see(a.win, "panel")
	if a.recording.Visible() || a.filming.Visible() {
		t.Error("the microphone is in use, says the panel")
	}
	d.s.status.Recording = "Recorder"
	d.s.statusChanged()
	if !a.recording.Visible() || a.recording.tip != "Using the microphone: Recorder" {
		t.Error("the microphone's use is not shown")
	}
	d.see(a.win, "panel-recording")
	d.s.status.Recording = ""
	d.s.statusChanged()
	if len(a.tasks) != 2 || len(b.tasks) != 1 || len(a.spaces) != 2 || !a.spaces[1].on || a.spaces[0].faded {
		t.Errorf("windows %d and %d, workspaces %d", len(a.tasks), len(b.tasks), len(a.spaces))
	}
	mail := a.tasks[2]
	if !a.win.ClickComponent(mail) || d.last().Activate != 2 {
		t.Errorf("a click on a window: %+v", d.last())
	}
	if !a.win.ClickComponent(a.tasks[1]) || d.last().Minimize != 1 {
		t.Errorf("a click on the window in front: %+v", d.last())
	}
	if !a.win.ClickComponent(a.spaces[0]) || d.last().Visit != 1 {
		t.Errorf("a click on a workspace: %+v", d.last())
	}
	if short("method:pinyin") != "Pinyin" || short("us:dvorak") != "US" {
		t.Error("the names of languages")
	}
	// Many windows become narrower, and none reaches the clock.
	st := d.s.state
	st.Windows = nil
	for i := range uint32(20) {
		st.Windows = append(st.Windows, talk.Window{ID: 10 + i, App: "clinux-terminal", Title: "A window with a long name", Space: 2, Screen: "A"})
	}
	st.Screens = st.Screens[:1]
	d.s.hear(talk.News{State: &st})
	d.see(a.win, "panel-full")
	for _, x := range a.tasks {
		if r := widget.DeviceBounds(x); r.Max.X > widget.DeviceBounds(a.clock).Min.X || r.Dx() < 5 {
			t.Fatalf("a window is at %v, the clock at %v", r, widget.DeviceBounds(a.clock))
		}
	}
	if len(d.s.panels) != 1 || !b.win.Closed() {
		t.Error("the panel of a screen that is gone is still there")
	}
}

func TestLauncher(t *testing.T) {
	d := begin(t)
	d.s.do("launcher")
	c := d.s.card
	if c == nil || d.last().Keys == nil {
		t.Fatal("the launcher does not open")
	}
	d.see(c.win, "launcher")
	c.win.Type("mai")
	d.see(c.win, "launcher-typed")
	c.win.Press(platform.KeyReturn)
	d.pump()
	if got := d.last().Run; !slices.Equal(got, []string{"mail"}) {
		t.Errorf("started %v", got)
	}
	if d.s.card != nil || d.s.used["org.example.Mail"] != 1 {
		t.Error("it is still open, or forgets what was started")
	}
	d.s.do("launcher")
	d.s.do("launcher")
	if d.s.card != nil {
		t.Error("the second time does not close it")
	}
	d.s.do("launcher")
	d.s.card.win.Press(platform.KeyEscape)
	d.pump()
	if d.s.card != nil || !d.last().NoKeys {
		t.Error("Escape does not close it")
	}
	d.s.do("launcher")
	d.s.card.win.Type("sh -c true")
	d.s.card.win.Press(platform.KeyReturn)
	if got := d.last().Run; len(got) != 3 || got[2] != "sh -c true" {
		t.Errorf("started %v", got)
	}
}

func TestClipboard(t *testing.T) {
	d := begin(t)
	d.s.do("clipboard")
	d.see(d.s.card.win, "clipboard-empty")
	d.s.close()
	for _, s := range []string{"one", "two\nlines", "one", " "} {
		d.s.hear(talk.News{Copied: &s})
	}
	if !slices.Equal(d.s.copied, []string{"one", "two\nlines"}) {
		t.Fatalf("kept %q", d.s.copied)
	}
	d.s.do("clipboard")
	d.see(d.s.card.win, "clipboard")
	d.s.card.win.Press(platform.KeyDown)
	d.s.card.win.Press(platform.KeyReturn)
	if got := d.last().Copy; got == nil || *got != "two\nlines" {
		t.Errorf("copied %v", d.last())
	}
	d.s.do("clipboard")
	d.s.card.win.Press(platform.KeyD, platform.ModCtrl)
	if !slices.Equal(d.s.copied, []string{"one"}) {
		t.Errorf("left %q", d.s.copied)
	}
}

func TestQuick(t *testing.T) {
	d := begin(t)
	d.s.do("quick")
	c := d.s.card
	d.see(c.win, "quick")
	c.win.ClickComponent(d.tile(c.root, "Do not disturb"))
	if !d.s.quiet {
		t.Error("it still disturbs")
	}
	c.win.ClickComponent(d.tile(c.root, "Leave"))
	if d.s.card == nil || d.s.card.name != "leave" {
		t.Fatal("no way out")
	}
	d.see(d.s.card.win, "leave")
	d.s.card.win.ClickComponent(d.tile(d.s.card.root, "Log out"))
	var asked []uint32
	for _, o := range d.orders {
		if o.Close != 0 {
			asked = append(asked, o.Close)
		}
	}
	if !slices.Equal(asked, []uint32{1, 2, 3, 4}) || d.last().Leave {
		t.Errorf("asked %v to close, then %+v", asked, d.last())
	}
	open := d.s.stillOpen("Log out", func() { d.s.send(talk.Order{Leave: true}) })
	d.s.card = open
	d.see(open.win, "still-open")
	st := d.s.state
	st.Windows = nil
	d.s.hear(talk.News{State: &st})
	if !d.last().Leave {
		t.Error("the session does not end when all windows are closed")
	}
	d.s.do("keys")
	d.see(d.s.card.win, "keys")
}

func TestNotices(t *testing.T) {
	d := begin(t)
	var chosen string
	var why uint32
	n := &notice{app: "Mail", title: "Two new letters", body: strings.Repeat("One of them is long. ", 20), at: time.Now(), stays: time.Hour,
		choices: []choice{{"default", ""}, {"read", "Read"}}, to: func(id string) { chosen = id }, closed: func(w uint32) { why = w }}
	first := d.s.notify(n, 0)
	if len(d.s.shown) != 1 {
		t.Fatal("not shown")
	}
	d.see(d.s.shown[0].win, "notice")
	second := d.s.notify(&notice{app: "Music", title: "A song", at: time.Now(), stays: time.Hour}, 0)
	d.pump()
	if a, b := d.s.shown[0], d.s.shown[1]; second == first || b.at.Y < a.at.Y+60 {
		t.Errorf("the second is at %v, the first at %v", b.at, a.at)
	}
	if got := d.s.notify(&notice{app: "Music", title: "Another song", at: time.Now()}, second); got != second || len(d.s.notices) != 2 || len(d.s.shown) != 2 {
		t.Errorf("number %d in place of %d, %d kept", got, second, len(d.s.notices))
	}
	d.s.do("notices")
	d.see(d.s.card.win, "day")
	d.s.close()
	b := d.s.shown[0]
	b.win.ClickComponent(d.tile(b.win.Content(), "Read"))
	if chosen != "read" || why != 2 || d.s.noticeWith(first) != nil {
		t.Errorf("chosen %q, closed for %d", chosen, why)
	}
	d.s.quiet = true
	d.s.notify(&notice{app: "x", title: "quiet", at: time.Now()}, 0)
	d.s.notify(&notice{app: "x", title: "fire", urgent: true, at: time.Now()}, 0)
	if n := len(d.s.shown); n != 2 || len(d.s.notices) != 3 {
		t.Errorf("%d shown, %d kept", n, len(d.s.notices))
	}
	d.s.levelBubble(true)
	d.see(d.s.level.win, "level")
	if got := plain("<b>Bold</b> &amp; <a href=\"x\">link</a> 1 < 2"); got != "Bold & link 1 < 2" {
		t.Errorf("plain text %q", got)
	}
}

// TestPick: an app that shares the screen gets it without a question: the screen with the
// pointer, or the window in use where it only wants a window.
func TestArea(t *testing.T) {
	d := begin(t)
	d.s.do("picture area")
	w := d.s.app.Windows()[len(d.s.app.Windows())-1]
	d.pump()
	a := w.Content().(*area)
	a.MousePress(widget.MouseEvent{Pos: paint2d.Pt(100, 100), Button: platform.ButtonLeft})
	a.MouseMove(widget.MouseEvent{Pos: paint2d.Pt(300, 200)})
	d.see(w, "area")
	a.MouseRelease(widget.MouseEvent{Pos: paint2d.Pt(300, 200), Button: platform.ButtonLeft})
	for end := time.Now().Add(5 * time.Second); d.last().Picture == nil && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		d.s.app.DrainPosted()
	}
	if p := d.last().Picture; p == nil || *p.Area != (link.Rect{X: 100, Y: 100, W: 200, H: 100}) || !strings.HasSuffix(p.File, ".png") {
		t.Fatalf("picture %+v", p)
	}
	d.s.hear(talk.News{Picture: &talk.Saved{Path: d.last().Picture.File}})
	if len(d.s.notices) != 1 || d.s.notices[0].title != "Picture taken" {
		t.Error("nothing is said of it")
	}
}

func TestMachine(t *testing.T) {
	for in, want := range map[string]status{"Volume: 0.45\n": {Volume: 45, Sound: true}, "Volume: 1.00 [MUTED]\n": {Volume: 100, Muted: true, Sound: true}, "": {}} {
		var got status
		if got.Volume, got.Muted, got.Sound = volume(in); got != want {
			t.Errorf("%q is %+v", in, got)
		}
	}
	dir := t.TempDir()
	put := func(name, text string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
	}
	put("power/BAT0/type", "Battery\n")
	put("power/BAT0/capacity", "40\n")
	put("power/BAT0/status", "Charging\n")
	put("power/mouse/type", "Battery\n")
	put("power/mouse/scope", "Device\n")
	put("power/mouse/capacity", "90\n")
	if n, c := batteries.Read(filepath.Join(dir, "power")); n != 40 || !c {
		t.Errorf("battery %d %v", n, c)
	}
	if n, _ := batteries.Read(filepath.Join(dir, "none")); n != -1 {
		t.Errorf("battery %d where there is none", n)
	}
	put("light/x/brightness", "50")
	put("light/x/max_brightness", "200")
	if n, name, most := light(filepath.Join(dir, "light")); n != 25 || name != "x" || most != 200 {
		t.Errorf("light %d %s %d", n, name, most)
	}
	put("proc/route", "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\nwlan0\t00000000\t0101A8C0\t0003\t0\t0\t600\t00000000\n")
	put("net/wlan0/wireless/x", "")
	if got := route(filepath.Join(dir, "proc"), filepath.Join(dir, "net")); got != "wifi" {
		t.Errorf("network %q", got)
	}
	put("proc/route", "")
	if got := route(filepath.Join(dir, "proc"), filepath.Join(dir, "net")); got != "" {
		t.Errorf("network %q without a way out", got)
	}
	if bars(-5000) != 3 || bars(-6500) != 2 || bars(-9000) != 1 {
		t.Error("bars")
	}
}

func TestMenuLines(t *testing.T) {
	v := dbus.MakeVariant
	line := func(id int32, props map[string]dbus.Variant, kids ...dbus.Variant) dbus.Variant {
		return dbus.MakeVariant(entry{ID: id, Props: props, Kids: kids})
	}
	var clicked []int32
	got := menuLines([]dbus.Variant{
		line(1, map[string]dbus.Variant{"label": v("_Open __it")}),
		line(2, map[string]dbus.Variant{"type": v("separator")}),
		line(3, map[string]dbus.Variant{"label": v("Hidden"), "visible": v(false)}),
		line(4, map[string]dbus.Variant{"label": v("More"), "enabled": v(false)}, line(5, map[string]dbus.Variant{"label": v("Deep"), "toggle-type": v("checkmark"), "toggle-state": v(int32(1))})),
		line(6, map[string]dbus.Variant{"type": v("separator")}),
	}, 0, func(id int32) { clicked = append(clicked, id) })
	if len(got) != 3 || got[0].Text != "Open _it" || !got[1].Separator || !got[2].Disabled || len(got[2].Submenu) != 1 || !got[2].Submenu[0].Checked {
		t.Fatalf("menu %+v", got)
	}
	got[0].OnClick()
	got[2].Submenu[0].OnClick()
	if !slices.Equal(clicked, []int32{1, 5}) {
		t.Errorf("clicked %v", clicked)
	}
}

func TestCommands(t *testing.T) {
	d := begin(t)
	var got []answer
	say := func(a answer) { got = append(got, a) }
	d.s.reply(request{Do: "key", Name: "Super+t"}, say)
	check := func(what string, ok bool) {
		t.Helper()
		if !ok {
			t.Error(what)
		}
	}
	check("the key is sent", d.last().Key == "Super+t" && got[0].Error == "")
	d.s.hear(talk.News{State: &talk.State{Locked: true}})
	n := len(d.orders)
	d.s.reply(request{Do: "key", Name: "Super+q"}, say)
	check("no keys while locked", len(d.orders) == n && got[1].Error != "")
	d.s.reply(request{Do: "nonsense"}, say)
	check("nonsense", got[2].Error != "")
}

func TestWatch(t *testing.T) {
	d := begin(t)
	news := make(chan []byte, 1)
	d.s.watchers = append(d.s.watchers, news)
	d.s.hear(talk.News{State: &talk.State{Space: 3}})
	d.s.hear(talk.News{State: &talk.State{Space: 4}})
	select {
	case data := <-news:
		if !strings.Contains(string(data), `"Space":4`) {
			t.Errorf("not the last state: %s", data)
		}
	default:
		t.Fatal("the watcher heard nothing")
	}
}

func TestPrivateTitles(t *testing.T) {
	d := begin(t)
	st := d.s.state
	st.Windows = append([]talk.Window(nil), st.Windows...)
	st.Windows[1].Private = true
	d.s.hear(talk.News{State: &st}) // the screen is filmed
	mail := d.s.panels["A"].tasks[2]
	if strings.Contains(mail.text+mail.tip, "Inbox") || mail.text != "Mail" {
		t.Errorf("while the screen is shared: %q", mail.text)
	}
	st.Films = 0
	d.s.hear(talk.News{State: &st})
	if mail.text != "Inbox" {
		t.Errorf("not shared: %q", mail.text)
	}
}

// Do not disturb and silenced apps are kept in a file that Settings changes too.
func TestNoticePrefs(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s := d.s
	if !s.shows(&notice{app: "Mail"}) {
		t.Fatal("a notice was not shown")
	}
	s.setQuiet(true)
	if s.shows(&notice{app: "Mail"}) || !s.shows(&notice{app: "Mail", urgent: true}) {
		t.Fatal("do not disturb lets ordinary notices through, or holds back urgent ones")
	}
	data, _ := os.ReadFile(prefsFile())
	if !strings.Contains(string(data), `"quiet": true`) || !strings.Contains(string(data), `"Mail"`) {
		t.Fatalf("not kept: %s", data)
	}
	// Settings silences Mail and turns do not disturb off.
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(prefsFile(), []byte(`{"quiet": false, "silenced": ["Mail"], "seen": ["Mail"]}`), 0o600)
	future := time.Now().Add(time.Second)
	os.Chtimes(prefsFile(), future, future)
	if s.shows(&notice{app: "Mail"}) || !s.shows(&notice{app: "Calendar"}) || s.quiet {
		t.Fatal("Settings' change was not followed")
	}
}

func TestChangedKeys(t *testing.T) {
	gone, rows := changedKeys(&link.Keys{Changed: map[string]string{"Super+e": "Super+x", "Super+q": ""},
		Own: []link.OwnKey{{Title: "Notes", Keys: "Super+n", Command: []string{"editor"}}}})
	if !gone["Super+E"] || !gone["Super+Q"] || gone["Super+F"] {
		t.Errorf("gone from the list: %v", gone)
	}
	want := [][2]string{{"Super+x", "Files"}, {"None", "Close"}, {"Super+n", "Notes"}}
	if !slices.Equal(rows, want) {
		t.Errorf("rows %q", rows)
	}
	if gone, rows := changedKeys(nil); gone != nil || rows != nil {
		t.Error("nothing changed, yet", gone, rows)
	}
}

func TestScreenKeys(t *testing.T) {
	d := begin(t)
	d.s.do("quick")
	c := d.s.card
	c.win.ClickComponent(d.tile(c.root, "Keyboard on the screen"))
	k := d.s.keyboard
	if k == nil {
		t.Fatal("no keyboard on the screen")
	}
	d.see(k.win, "screen-keys")
	d.orders = nil
	k.win.ClickComponent(k.tiles[42][0]) // Shift
	if k.tiles[30][0].text != "A" {
		t.Error("Shift shows no capitals:", k.tiles[30][0].text)
	}
	k.win.ClickComponent(k.tiles[30][0]) // a
	var pressed []talk.Press
	for _, o := range d.orders {
		if o.Press != nil {
			pressed = append(pressed, *o.Press)
		}
	}
	want := []talk.Press{{Code: 42, Down: true}, {Code: 30, Down: true}, {Code: 30}, {Code: 42}}
	if !slices.Equal(pressed, want) {
		t.Errorf("pressed %v, not %v", pressed, want)
	}
	if k.tiles[30][0].text != "a" || k.tiles[42][0].on {
		t.Error("Shift is still held")
	}
	d.s.toggleScreenKeys()
	if d.s.keyboard != nil {
		t.Error("the keyboard stays")
	}
}

func TestInUse(t *testing.T) {
	dump := `[{"type":"PipeWire:Interface:Node","info":{"state":"running","props":{"media.class":"Stream/Input/Audio","application.name":"Recorder"}}},
	{"type":"PipeWire:Interface:Node","info":{"state":"idle","props":{"media.class":"Stream/Input/Audio","application.name":"Idle"}}},
	{"type":"PipeWire:Interface:Node","info":{"state":"running","props":{"media.class":"Stream/Output/Audio","application.name":"Player"}}},
	{"type":"PipeWire:Interface:Node","info":{"state":"running","props":{"media.class":"Stream/Input/Video","node.name":"meeting"}}},
	{"type":"PipeWire:Interface:Node","info":{"state":"running","props":{"media.class":"Stream/Input/Audio","application.name":"clinux-display","stream.capture.sink":true}}},
	{"type":"PipeWire:Interface:Node","info":{"state":"running","props":{"media.class":"Stream/Input/Audio","application.name":"Monitor","stream.capture.sink":"true"}}},
	{"type":"PipeWire:Interface:Node","info":{"state":"running","props":{"media.class":"Stream/Input/Audio","application.name":"Recorder"}}}]`
	recording, filming := streams([]byte(dump))
	if !slices.Equal(recording, []string{"Recorder"}) || !slices.Equal(filming, []string{"meeting"}) {
		t.Errorf("recording %q, filming %q", recording, filming)
	}
	proc := t.TempDir()
	for pid, link := range map[string]string{"10": "/dev/video0", "11": "/dev/null", "12": "/dev/video2"} {
		os.MkdirAll(filepath.Join(proc, pid, "fd"), 0o755)
		os.Symlink(link, filepath.Join(proc, pid, "fd", "3"))
		os.WriteFile(filepath.Join(proc, pid, "comm"), []byte(map[string]string{"10": "cheese", "11": "cat", "12": "cheese"}[pid]+"\n"), 0o644)
	}
	if users := cameraUsers(proc); !slices.Equal(users, []string{"cheese"}) {
		t.Errorf("the camera is used by %q", users)
	}
}

// An applet turned on in Settings is started, shows on the panel as it says, hears a
// click and a menu line, and goes when turned off.
func TestApplets(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	folder, events := t.TempDir(), filepath.Join(t.TempDir(), "events")
	script := `echo '{"mark":"cloud","text":"12°","tip":"Weather","menu":[{"id":"refresh","text":"Again"}]}'
while read line; do echo "$line" >> '` + events + `'; echo '{"mark":"cloud","text":"13°"}'; done`
	manifest, _ := json.Marshal(applet.Manifest{Title: "Weather", Command: []string{"sh", "-c", script}})
	os.WriteFile(filepath.Join(folder, "weather.json"), manifest, 0o644)
	d.s.applets.folders = []string{folder}
	turn := func(on ...string) {
		data, _ := json.Marshal(applet.Prefs{On: on})
		os.MkdirAll(filepath.Dir(applet.PrefsFile()), 0o700)
		os.WriteFile(applet.PrefsFile(), data, 0o600)
		d.s.applets.prefsAt = time.Time{}
		d.s.readApplets(false)
	}
	turn("weather", "missing")
	defer turn()
	a := d.s.panels["A"]
	until := func(what string, ok func() bool) {
		for range 500 {
			d.s.app.DrainPosted()
			if ok() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal(what)
	}
	until("the applet shows", func() bool { w := a.applets["weather"]; return w != nil && w.Visible() && w.text == "12°" })
	w := a.applets["weather"]
	if w.tip != "Weather" || len(d.s.applets.on) != 1 {
		t.Fatal(w.tip, len(d.s.applets.on))
	}
	d.see(a.win, "panel-applet")
	// It has a menu and takes no clicks, so a click opens the menu; a line chosen is told.
	d.s.applets.on[0].run.Send(applet.Event{Do: "menu", ID: "refresh"})
	until("the applet heard nothing", func() bool { b, _ := os.ReadFile(events); return strings.Contains(string(b), `"id":"refresh"`) })
	until("the applet's new look", func() bool { return w.text == "13°" })
	turn()
	if len(a.applets) != 0 || len(a.appletRows["end"].Children()) != 0 {
		t.Fatal("the applet stays")
	}
}

// The panel on each edge, floating, with parts turned off, and hidden when covered.
func TestPanelEdges(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	set := func(pp panelPrefs) *panel {
		t.Helper()
		if err := d.s.savePanelPrefs(pp); err != nil {
			t.Fatal(err)
		}
		return d.s.panels["A"]
	}
	p := set(panelPrefs{Edge: "left", Off: []string{"clock"}})
	if w, h := p.win.Size(); w != panelWidth || h != 800 || d.last().Strips["A"] != (link.Edges{Left: panelWidth}) {
		t.Fatalf("a panel at the left is %dx%d, keeps %+v", w, h, d.last().Strips["A"])
	}
	if p.clock.Visible() || p.tasks[1].text != "" {
		t.Error("the clock is shown, or the windows' titles")
	}
	d.see(p.win, "panel-left")
	if x, _ := d.s.underClock(d.s.free()); x != panelWidth+8 {
		t.Error("a card is not beside the panel at the left", x)
	}
	p = set(panelPrefs{Edge: "bottom", Floating: true})
	if d.last().Strips["A"] != (link.Edges{Bottom: panelHeight + 2*panelGap}) || !p.clock.Visible() {
		t.Fatalf("a floating panel at the bottom keeps %+v", d.last().Strips["A"])
	}
	d.see(p.win, "panel-bottom")
	// Hidden: windows have the whole screen, and the one in front covers the panel's place.
	st := d.s.state
	st.Windows[0].Place = link.Rect{W: 1280, H: 800}
	d.s.hear(talk.News{State: &st})
	p = set(panelPrefs{Hide: true})
	if !p.thin || d.last().Strips["A"] != (link.Edges{}) {
		t.Fatalf("a hidden panel: thin %v, keeps %+v", p.thin, d.last().Strips["A"])
	}
	if w, h := p.win.Size(); w != 1280 || h != panelThin {
		t.Fatalf("the line of a hidden panel is %dx%d", w, h)
	}
	p.hovered(true)
	if now := d.s.panels["A"]; now.thin || !now.hover {
		t.Fatal("the pointer at the edge does not bring the panel back")
	}
}

// Pinned apps and windows in one row; Super+Alt and a number; an app's count.
func TestPinned(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d.s.apps = append(d.s.apps, entries.App{ID: "org.example.Notes", Name: "Notes", Exec: []string{"notes"},
		Actions: []entries.Action{{Name: "A new note", Exec: []string{"notes", "--new"}}}})
	if err := d.s.savePanelPrefs(panelPrefs{Pinned: []string{"org.example.Notes", "org.example.Mail"}}); err != nil {
		t.Fatal(err)
	}
	a := d.s.panels["A"]
	kids := a.bar.tasks.Children()
	if len(kids) != 3 || kids[0] != a.pins["org.example.Notes"] || kids[1] != a.tasks[2] || kids[2] != a.tasks[1] {
		t.Fatalf("the row is %d long: %v", len(kids), kids)
	}
	d.s.panelApp(1)
	if r := d.last().Run; !slices.Equal(r, []string{"notes"}) {
		t.Errorf("Super+Alt+1 ran %q", r)
	}
	d.s.panelApp(3) // the terminal, in front, alone: put away
	if d.last().Minimize != 1 {
		t.Errorf("Super+Alt+3: %+v", d.last())
	}
	d.s.panelApp(2)
	if d.last().Activate != 2 {
		t.Errorf("Super+Alt+2: %+v", d.last())
	}
	d.s.heardLauncher("application://org.example.Mail.desktop", map[string]dbus.Variant{
		"count": dbus.MakeVariant(int64(3)), "count-visible": dbus.MakeVariant(true),
		"progress": dbus.MakeVariant(0.4), "progress-visible": dbus.MakeVariant(true)})
	if m := a.tasks[2]; m.badge != "3" || m.progress != 0.4 {
		t.Errorf("the mail's count %q and progress %v", m.badge, m.progress)
	}
	d.see(a.win, "panel-pinned")
	d.s.setPinned("org.example.Notes", false)
	if a = d.s.panels["A"]; len(a.bar.tasks.Children()) != 2 || slices.Contains(d.s.panelPrefs.Pinned, "org.example.Notes") {
		t.Error("Notes is still on the panel")
	}
}

// What a player plays shows on the panel; the one playing is shown before one paused.
func TestMedia(t *testing.T) {
	d := begin(t)
	paused, playing := &players.Player{Name: players.Prefix + "a"}, &players.Player{Name: players.Prefix + "b"}
	players.Take(paused, map[string]dbus.Variant{"PlaybackStatus": dbus.MakeVariant("Paused")})
	players.Take(playing, map[string]dbus.Variant{"PlaybackStatus": dbus.MakeVariant("Playing"), "CanGoNext": dbus.MakeVariant(true),
		"Metadata": dbus.MakeVariant(map[string]dbus.Variant{"xesam:title": dbus.MakeVariant("Blue in Green"), "xesam:artist": dbus.MakeVariant([]string{"Miles Davis"})})})
	a := d.s.panels["A"]
	if a.media.Visible() {
		t.Fatal("media shown with no player")
	}
	d.s.media[paused.Name], d.s.media[playing.Name] = paused, playing
	d.s.statusChanged()
	if !a.media.Visible() || a.media.text != "Blue in Green" || a.media.tip != "Blue in Green — Miles Davis" || a.media.mark != style.IconPause {
		t.Fatalf("the panel shows %q, %q", a.media.text, a.media.tip)
	}
	d.see(a.win, "panel-media")
}

// Workspaces as dots; the tray folded behind one button, which shows only with items.
func TestPanelStyles(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := d.s.savePanelPrefs(panelPrefs{Spaces: "dots", Fold: true}); err != nil {
		t.Fatal(err)
	}
	a := d.s.panels["A"]
	if a.spaces[0].mark != style.IconDot || a.spaces[0].text != "" || a.fold.Visible() {
		t.Fatal("workspaces are not dots, or the fold shows with no tray")
	}
	d.see(a.win, "panel-dots")
}

// Resting on a window's part of the panel shows its picture; leaving takes it away.
func TestPreview(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	st := d.s.state
	st.Windows[1].Place = link.Rect{X: 100, Y: 100, W: 800, H: 500}
	d.s.hear(talk.News{State: &st})
	mail := d.s.panels["A"].tasks[2]
	mail.MouseEnter()
	var asked *talk.Picture
	for range 200 {
		d.s.app.DrainPosted()
		if o := d.last(); o.Picture != nil {
			asked = o.Picture
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if asked == nil || asked.Window != 2 || !strings.HasPrefix(asked.File, os.Getenv("XDG_RUNTIME_DIR")) {
		t.Fatalf("the picture asked for: %+v", asked)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 80, 50))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 7)
	}
	f, _ := os.Create(asked.File)
	png.Encode(f, img)
	f.Close()
	d.s.hear(talk.News{Picture: &talk.Saved{Path: asked.File}})
	pv := d.s.previewing
	if pv == nil || pv.win == nil {
		t.Fatal("no picture is shown")
	}
	if _, err := os.Stat(asked.File); err == nil {
		t.Error("the picture's file stays")
	}
	d.see(pv.win, "preview")
	mail.MouseExit()
	if d.s.previewing != nil || !pv.win.Closed() {
		t.Error("the picture stays after the pointer left")
	}
}

// A time of focus keeps notifications back and counts down on the panel; quick settings'
// tiles show in the person's order, with a way back for those taken away.
func TestFocusAndQuick(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d.s.startFocus(25)
	a := d.s.panels["A"]
	if !d.s.quiet || !a.focus.Visible() || a.focus.text != "25 min" {
		t.Fatalf("focus: quiet %v, panel %q", d.s.quiet, a.focus.text)
	}
	d.s.startFocus(0)
	if d.s.quiet || a.focus.Visible() {
		t.Fatal("focus ended, but notifications still wait")
	}
	if err := d.s.savePanelPrefs(panelPrefs{Quick: []string{"focus", "network"}}); err != nil {
		t.Fatal(err)
	}
	tiles := map[string]*tile{}
	for _, q := range quickParts {
		tiles[q.id] = newTile(0, q.title, "", nil)
	}
	wrap := d.s.quickTiles(tiles)
	kids := wrap.Children()
	if len(kids) != 3 || kids[0] != tiles["focus"] || kids[1] != tiles["network"] {
		t.Fatalf("quick settings has %d tiles", len(kids))
	}
	d.s.do("quick")
	if d.s.card == nil {
		t.Fatal("quick settings did not open")
	}
	d.see(d.s.card.win, "quick-arranged")
}

// The launcher finds the system's commands and Settings' pages; the emoji card pastes.
func TestCommandsAndEmoji(t *testing.T) {
	d := begin(t)
	if c := findCommands("wifi"); len(c) != 1 || c[0].title != "Network" {
		t.Fatalf("wifi finds %+v", c)
	}
	if c := findCommands("lock"); len(c) == 0 || c[0].title != "Lock the screen" {
		t.Fatalf("lock finds %+v", c)
	}
	if e := findEmoji("thumbs up"); len(e) != 1 || e[0].glyph != "👍" {
		t.Fatalf("thumbs up finds %+v", e)
	}
	if len(findEmoji("")) < 300 {
		t.Error("too few emoji")
	}
	d.s.do("emoji")
	if d.s.card == nil {
		t.Fatal("no emoji card")
	}
	d.see(d.s.card.win, "emoji")
	before := len(d.orders)
	d.s.paste()
	time.Sleep(300 * time.Millisecond)
	d.s.app.DrainPosted()
	var keys []uint32
	for _, o := range d.orders[before:] {
		if o.Press != nil && o.Press.Down {
			keys = append(keys, o.Press.Code)
		}
	}
	if !slices.Equal(keys, []uint32{keyLeftCtrl, keyLeftShift, keyV}) { // the window in front is a terminal
		t.Errorf("pasted with %v", keys)
	}
}

// Each topic has a small card of its own, from the panel or its keys.
func TestTopics(t *testing.T) {
	d := begin(t)
	for _, topic := range []string{"sound", "network", "power"} {
		d.s.do("quick " + topic)
		if d.s.card == nil || d.s.card.name != "topic "+topic {
			t.Fatalf("no card for %s", topic)
		}
		d.see(d.s.card.win, "topic-"+topic)
		d.s.close()
	}
	a := d.s.panels["A"]
	if !a.win.ClickComponent(a.sound) || d.s.card == nil || d.s.card.name != "topic sound" {
		t.Error("the panel's sound does not open its card")
	}
}

// The board (Super+B): the time, the calendar, a time of focus, and an applet's card.
func TestBoard(t *testing.T) {
	d := begin(t)
	d.s.applets.on = []*anApplet{
		{m: applet.Manifest{Title: "Weather"}, look: applet.Look{Mark: "cloud", Text: "12°",
			Card: &applet.Card{Title: "Weather here", Big: "12°", Lines: []string{"Cloudy, light wind", "Rain from 16:00"}}}},
		{m: applet.Manifest{Title: "Load"}, look: applet.Look{Text: "8%", Tip: "Processors 8%, memory 41%"}},
	}
	defer func() { d.s.applets.on = nil }()
	d.s.startFocus(25)
	defer d.s.startFocus(0)
	d.s.do("widgets")
	if d.s.card == nil || d.s.card.name != "widgets" {
		t.Fatal("no board")
	}
	d.see(d.s.card.win, "board")
	d.s.do("widgets")
	if d.s.card != nil {
		t.Error("Super+B again does not close it")
	}
}

// The dock: at the left under the top panel, the apps kept and those open, one picture
// each, with a dot for each window; a click on an app with several windows lists them;
// it is never on the panel's edge, and goes when a window covers it.
func TestDock(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d.s.panelPrefs.Pinned = []string{"org.example.Mail", "clinux-terminal"}
	d.s.dockPrefs = dockPrefs{Hide: "never"}
	d.s.layPanels()
	k := d.s.docks["A"]
	if k == nil || k.edge != "left" || k.thin {
		t.Fatal("no dock at the left", k)
	}
	if got := d.s.strips["A"]; got.Left != d.s.dockPrefs.thickness()+dockGap || got.Top == 0 {
		t.Error("no room kept for it", got)
	}
	if !slices.Equal(k.ids, []string{"org.example.Mail", "clinux-terminal"}) {
		t.Fatal(k.ids)
	}
	if term := k.apps["clinux-terminal"]; term.dots != 2 || !term.on || k.apps["org.example.Mail"].dots != 1 {
		t.Error("the dots", term.dots, term.on)
	}
	if a := d.s.panels["A"]; len(a.bar.tasks.Children()) != 0 {
		t.Error("the panel shows the apps too")
	}
	// Chosen, the panel shows them as well.
	d.s.dockPrefs.Bar = true
	d.s.layPanels()
	if a := d.s.panels["A"]; len(a.bar.tasks.Children()) == 0 {
		t.Error("the apps chosen on the panel too, and not there")
	}
	d.s.dockPrefs.Bar = false
	d.s.layPanels()
	k = d.s.docks["A"]
	d.see(k.win, "dock")
	told := false
	for end := time.Now().Add(2 * time.Second); !told && time.Now().Before(end); d.pump() {
		for _, o := range d.orders {
			if r, ok := o.Docked[2]; ok && r.W > 0 && r.X < 100 {
				told = true
			}
		}
	}
	if !told {
		var sent []map[uint32]link.Rect
		for _, o := range d.orders {
			if o.Docked != nil {
				sent = append(sent, o.Docked)
			}
		}
		t.Error("the display is not told where Mail's window goes when put away", sent, d.s.state.Windows)
	}
	// The one window of Mail comes forward; the terminal's three are listed.
	k.click("org.example.Mail")
	if o := d.orders[len(d.orders)-1]; o.Activate != 2 {
		t.Errorf("%+v", o)
	}
	k.click("clinux-terminal")
	if d.s.card == nil || d.s.card.name != "windows clinux-terminal" {
		t.Fatal("no list of windows")
	}
	d.see(d.s.card.win, "dock-windows")
	// Pointing at a window's picture shows it alone; leaving it, or the list closing,
	// shows them all again.
	var slots []*previewSlot
	var walk func(c widget.Component)
	walk = func(c widget.Component) {
		if p, ok := c.(*previewSlot); ok {
			slots = append(slots, p)
		}
		for _, k := range c.Children() {
			walk(k)
		}
	}
	walk(d.s.card.root)
	if len(slots) < 2 {
		t.Fatalf("%d pictures", len(slots))
	}
	slots[1].MouseEnter()
	if o := d.last(); o.Peek == nil || *o.Peek == 0 {
		t.Fatalf("no peek: %+v", o)
	}
	slots[1].MouseExit()
	if o := d.last(); o.Peek == nil || *o.Peek != 0 {
		t.Fatalf("the peek goes on: %+v", o)
	}
	slots[0].MouseEnter()
	d.s.close()
	if d.s.peeking != 0 {
		t.Error("the peek goes on after the list closed")
	}
	k.cycle("clinux-terminal", false)
	if o := d.orders[len(d.orders)-1]; o.Activate == 0 || o.Activate == 1 {
		t.Errorf("the wheel: %+v", o)
	}
	// On the panel's edge, it goes across from it.
	d.s.panelPrefs.Edge = "left"
	d.s.layPanels()
	if k := d.s.docks["A"]; k.edge != "right" {
		t.Error("the dock is on the panel's edge", k.edge)
	}
	// Covered by a window, a dock that hides is only a line.
	d.s.panelPrefs.Edge = ""
	d.s.dockPrefs = dockPrefs{Edge: "bottom"}
	d.s.state.Windows[0].Place = link.Rect{X: 0, Y: 0, W: 1280, H: 800}
	d.s.layPanels()
	if k := d.s.docks["A"]; !k.thin || d.s.strips["A"].Bottom != 0 {
		t.Error("a covered dock stays", k.thin)
	}
	d.s.dockPrefs.Off = true
	d.s.layPanels()
	if len(d.s.docks) != 0 || len(d.s.panels["A"].bar.tasks.Children()) == 0 {
		t.Error("the dock turned off stays, or the panel lacks the apps")
	}
}

// Magnified: the picture under the pointer grows most, its neighbours less, away from
// the edge; when the pointer goes, all are as they were.
func TestDockMagnify(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d.s.panelPrefs.Pinned = []string{"org.example.Mail", "clinux-terminal"}
	d.s.dockPrefs = dockPrefs{Edge: "bottom", Hide: "never", Magnify: true}
	d.s.layPanels()
	k := d.s.docks["A"]
	d.pump()
	mail, term := k.apps["org.example.Mail"], k.apps["clinux-terminal"]
	at := widget.ToWindow(mail, mail.LocalBounds())
	k.bar.moved(paint2d.Pt((at.Min.X+at.Max.X)/2, (at.Min.Y+at.Max.Y)/2))
	d.pump()
	if mail.zoom < 1.6 || term.zoom <= 1 || term.zoom >= mail.zoom || k.start.zoom >= mail.zoom {
		t.Fatalf("the wave: %v %v %v", k.start.zoom, mail.zoom, term.zoom)
	}
	if !k.bar.wide {
		t.Error("grown pictures are cut off")
	}
	d.see(k.win, "dock-magnify")
	k.bar.wave(0, true)
	if mail.zoom != 1 || term.zoom != 1 || k.bar.wide {
		t.Error("they stay grown")
	}
}

// An app dragged along the dock is kept where it is let go; dragged well off the dock, it
// is no longer kept. Files dropped on an app open with it.
func TestDockDrag(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d.s.panelPrefs.Pinned = []string{"org.example.Mail", "clinux-terminal"}
	d.s.dockPrefs = dockPrefs{Edge: "bottom", Hide: "never"}
	d.s.layPanels()
	k := d.s.docks["A"]
	d.pump()
	mail, term := k.apps["org.example.Mail"], k.apps["clinux-terminal"]
	tb := widget.ToWindow(term, term.LocalBounds())
	past := paint2d.Pt(tb.Max.X+10, (tb.Min.Y+tb.Max.Y)/2)
	k.drag("org.example.Mail", past, false)
	if !slices.Equal(k.ids, []string{"clinux-terminal", "org.example.Mail"}) {
		t.Fatal("while dragged", k.ids)
	}
	k.drag("org.example.Mail", past, true)
	if !slices.Equal(d.s.panelPrefs.Pinned, []string{"clinux-terminal", "org.example.Mail"}) {
		t.Fatal("let go", d.s.panelPrefs.Pinned)
	}
	mb := widget.ToWindow(mail, mail.LocalBounds())
	k = d.s.docks["A"]
	k.drag("org.example.Mail", paint2d.Pt(mb.Min.X, mb.Min.Y-300), true)
	if !slices.Equal(d.s.panelPrefs.Pinned, []string{"clinux-terminal"}) {
		t.Fatal("dragged off", d.s.panelPrefs.Pinned)
	}
	d.s.apps[0].Exec = []string{"mail"}
	k.open("org.example.Mail", []string{"/home/a/letter.txt"})
	if o := d.orders[len(d.orders)-1]; !slices.Equal(o.Run, []string{"mail", "/home/a/letter.txt"}) {
		t.Errorf("%+v", o)
	}
}

// Apps used lately stay on the dock after their windows closed; the Downloads stack lists
// the newest first; an app that asks for the person is lit.
func TestDockMore(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	downloads := filepath.Join(os.Getenv("HOME"), "Downloads")
	os.MkdirAll(downloads, 0o755)
	for i, name := range []string{"old.pdf", "new.png"} {
		f := filepath.Join(downloads, name)
		os.WriteFile(f, nil, 0o644)
		at := time.Now().Add(time.Duration(i-2) * time.Hour)
		os.Chtimes(f, at, at)
	}
	d.s.dockPrefs = dockPrefs{Edge: "bottom", Hide: "never"}
	d.s.layPanels()
	k := d.s.docks["A"]
	if !slices.Contains(k.ids, "org.example.Mail") {
		t.Fatal(k.ids)
	}
	d.s.state.Windows = slices.DeleteFunc(d.s.state.Windows, func(w talk.Window) bool { return w.App == "org.example.Mail" })
	d.s.layPanels()
	k = d.s.docks["A"]
	if slices.Contains(k.ids, "org.example.Mail") || !slices.Contains(k.bar.line.Children(), widget.Component(k.apps["org.example.Mail"])) {
		t.Fatal("Mail, used lately, is not on the dock")
	}
	d.see(k.win, "dock-recent")
	k.stack.do()
	if d.s.card == nil || d.s.card.name != "downloads" {
		t.Fatal("no Downloads")
	}
	d.see(d.s.card.win, "dock-downloads")
	d.s.close()
	if d.s.launchers == nil {
		d.s.launchers = map[string]launcher{}
	}
	d.s.launchers["clinux-terminal"] = launcher{urgent: true}
	d.s.state.Windows[0].Active = false
	d.s.layPanels()
	k = d.s.docks["A"]
	if term := k.apps["clinux-terminal"]; !term.asks {
		t.Error("the terminal asks and is not lit")
	}
}

// An applet placed in the dock is there; with no dock, it is at the panel's end.
func TestDockApplet(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d.s.applets.on = []*anApplet{{m: applet.Manifest{Name: "weather", Title: "Weather", Place: "dock"}, look: applet.Look{Mark: "cloud", Text: "12°"}}}
	d.s.dockPrefs = dockPrefs{Edge: "bottom", Hide: "never"}
	d.s.layPanels()
	k := d.s.docks["A"]
	w := k.apps["applet weather"]
	if w == nil || w.badge != "12°" || !slices.Contains(k.bar.line.Children(), widget.Component(w)) {
		t.Fatal("the applet is not in the dock")
	}
	if a := d.s.panels["A"]; a.applets["weather"] != nil && a.applets["weather"].Visible() && slices.Contains(a.appletRows["end"].Children(), widget.Component(a.applets["weather"])) {
		t.Error("the applet is on the panel too")
	}
	d.see(k.win, "dock-applet")
	d.s.dockPrefs.Off = true
	d.s.layPanels()
	if a := d.s.panels["A"]; !slices.Contains(a.appletRows["end"].Children(), widget.Component(a.applets["weather"])) {
		t.Error("with no dock, the applet is not on the panel")
	}
}

// Super+Alt+D gives the dock the keyboard, the arrows go along it and Escape leaves it;
// names beside the pictures; one dock on the main screen only, with all the windows.
func TestDockKeysAndChoices(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d.s.dockPrefs = dockPrefs{Edge: "bottom"}
	d.s.state.Windows[0].Place = link.Rect{X: 0, Y: 0, W: 1280, H: 800}
	d.s.layPanels()
	if !d.s.docks["A"].thin {
		t.Fatal("covered, the dock does not hide")
	}
	d.s.do("dock")
	k := d.s.docks["A"]
	if k.thin || !k.walking || d.orders[len(d.orders)-1].Keys == nil {
		t.Fatal("Super+Alt+D does not bring the dock with the keyboard")
	}
	d.pump()
	first := k.start
	first.walk(1)
	if first.Focused() {
		t.Error("the arrow did not move along")
	}
	first.walk(0)
	if k.walking || !d.orders[len(d.orders)-1].NoKeys {
		t.Error("Escape does not give the keyboard back")
	}
	d.s.dockPrefs = dockPrefs{Edge: "bottom", Hide: "never", Labels: true, Screens: "main"}
	d.s.layPanels()
	k = d.s.docks["A"]
	if len(d.s.docks) != 1 || k.apps["clinux-terminal"].text != "Terminal" || k.apps["clinux-terminal"].dots != 3 {
		t.Fatal("labels, or one dock with every window", len(d.s.docks), k.apps["clinux-terminal"].text, k.apps["clinux-terminal"].dots)
	}
	d.see(k.win, "dock-labels")
}

// An app's menu moves one of its windows to another workspace, and shows all its windows.
func TestWindowMenus(t *testing.T) {
	d := begin(t)
	w := d.s.state.Windows[0]
	var move *widgets.MenuItem
	for _, l := range d.s.appLines("", w.ID) {
		if l.Text == "Move to" {
			move = l
		}
	}
	if move == nil || len(move.Submenu) < 4 || !move.Submenu[w.Space-1].Disabled {
		t.Fatalf("no workspaces to move to: %+v", move)
	}
	move.Submenu[2].OnClick()
	if o := d.last(); o.Wish == nil || o.Wish.What != "space" || o.Wish.Space != 3 || o.Wish.Window != w.ID {
		t.Fatalf("moved: %+v", o.Wish)
	}
	id := d.s.appID(w)
	var expose *widgets.MenuItem
	for _, l := range d.s.appLines(id, 0) {
		if l.Text == "Show all its windows" {
			expose = l
		}
	}
	if expose == nil {
		t.Fatal("no Show all its windows")
	}
	expose.OnClick()
	if o := d.last(); o.Wish == nil || o.Wish.What != "expose" {
		t.Fatalf("exposed: %+v", o.Wish)
	}
}

// The dock can show only the windows of the workspace shown.
func TestDockThisSpace(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d.s.dockPrefs = dockPrefs{Hide: "never", Spaces: "this", Recent: -1}
	d.s.layPanels()
	_, windows := d.s.docks["A"].dockApps()
	for id, list := range windows {
		for _, w := range list {
			if w.Space != d.s.state.Space {
				t.Errorf("%s's window %d on workspace %d is on the dock of workspace %d", id, w.ID, w.Space, d.s.state.Space)
			}
		}
	}
	d.s.dockPrefs.Spaces = ""
	d.s.layPanels()
	_, all := d.s.docks["A"].dockApps()
	if len(all["clinux-terminal"]) <= len(windows["clinux-terminal"]) {
		t.Error("every workspace's windows are not on the dock", all, windows)
	}
}

// An app's menu says where its windows open: in the window manager's rules, keeping what
// else a rule says and the rules of other apps.
func TestOpensOn(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	os.MkdirAll(filepath.Dir(rulesFile()), 0o755)
	os.WriteFile(rulesFile(), []byte(`[{"App":"org.example.Mail","Float":true},{"Title":"Picture","Above":true}]`), 0o644)
	menu := func() *widgets.MenuItem {
		for _, l := range d.s.appLines("org.example.Mail", 0) {
			if l.Text == "Opens on" {
				return l
			}
		}
		t.Fatal("no Opens on")
		return nil
	}
	m := menu()
	if !m.Submenu[0].Checked {
		t.Error("at first, where the person is")
	}
	m.Submenu[4].OnClick() // Workspace 2
	if opensOn("org.example.Mail") != 2 || !menu().Submenu[4].Checked {
		t.Fatal("not on workspace 2", string(must(os.ReadFile(rulesFile()))))
	}
	m.Submenu[1].OnClick()
	if opensOn("org.example.Mail") != -1 {
		t.Fatal("not on every workspace")
	}
	m.Submenu[0].OnClick()
	rules := readRules()
	if len(rules) != 2 || rules[0]["Float"] != true || rules[0]["Sticky"] != nil || rules[1]["Above"] != true {
		t.Fatal("the rules", rules)
	}
	setOpensOn("clinux-terminal", 3)
	setOpensOn("clinux-terminal", 0)
	if len(readRules()) != 2 {
		t.Error("an empty rule is kept", readRules())
	}
}

func must[T any](v T, _ error) T { return v }

// What each button does on an app on the dock can be chosen.
func TestDockButtons(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d.s.dockPrefs = dockPrefs{Hide: "never", Buttons: map[string]string{"middle": "close", "shift": "expose", "wheel": "none", "click": "list"}}
	d.s.layPanels()
	k := d.s.docks["A"]
	mail := k.apps["org.example.Mail"]
	mail.middle()
	if o := d.last(); o.Close != 2 {
		t.Errorf("middle click does not close: %+v", o)
	}
	mail.shift()
	if o := d.last(); o.Wish == nil || o.Wish.What != "expose" {
		t.Errorf("Shift does not show its windows: %+v", o)
	}
	n := len(d.orders)
	mail.wheel(true)
	if len(d.orders) != n {
		t.Error("the wheel does something", d.last())
	}
	if (dockPrefs{Buttons: map[string]string{"middle": "fly"}}).button("middle") != "new" {
		t.Error("an unknown choice is not the first")
	}
}

// Sub-docks: apps put in a group are behind one picture, which opens a small dock of
// them; an app of a group with a window open shows on the dock too.
func TestDockGroups(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d.s.panelPrefs.Pinned = []string{"org.example.Mail", "clinux-terminal", "org.example.Notes"}
	d.s.dockPrefs = dockPrefs{Hide: "never"}
	d.s.layPanels()
	d.s.putInGroup("org.example.Notes", -1)
	d.s.putInGroup("org.example.Mail", 0)
	if g := d.s.dockPrefs.Groups; len(g) != 1 || g[0].Name != "Group" || !slices.Equal(g[0].Apps, []string{"org.example.Notes", "org.example.Mail"}) {
		t.Fatal(g)
	}
	if data, _ := os.ReadFile(dockFile()); !strings.Contains(string(data), "org.example.Notes") {
		t.Fatal("not written", string(data))
	}
	k := d.s.docks["A"]
	if slices.Contains(k.ids, "org.example.Notes") {
		t.Error("Notes, in a group with no window, is on the dock")
	}
	if !slices.Contains(k.ids, "org.example.Mail") {
		t.Error("Mail, in a group with a window, is not on the dock")
	}
	g := k.groups["group Group"]
	if g == nil || !slices.Contains(k.bar.line.Children(), widget.Component(g)) {
		t.Fatal("no picture of the group")
	}
	g.do()
	if d.s.card == nil || d.s.card.name != "group Group" {
		t.Fatal("the group does not open")
	}
	d.see(d.s.card.win, "dock-group")
	if n := len(tiles(d.s.card.root)); n != 2 {
		t.Errorf("%d apps in the group", n)
	}
	d.s.close()
	d.s.putInGroup("org.example.Notes", -2)
	d.s.putInGroup("org.example.Mail", -2)
	if d.s.dockPrefs.Groups != nil || len(d.s.docks["A"].groups) != 0 {
		t.Error("an empty group stays", d.s.dockPrefs.Groups)
	}
}

// The dock's looks: an open app glows in its picture's colour, pictures can be tinted,
// and on a dock at the bottom mirrored below.
func TestDockLooks(t *testing.T) {
	red := paint2d.NewImage(32, 32)
	for i := 0; i < len(red.Pix); i += 4 {
		red.Pix[i], red.Pix[i+3] = 220, 255
	}
	pic := &picture{image: red}
	k := pic.at(32, "", paint2d.Color{A: 1}, paint2d.Color{B: 1, A: 1})
	if k.main.R < .8 || k.main.G > .1 {
		t.Error("the main colour of red", k.main)
	}
	if k.flip.Pix[3] == 0 || k.flip.Pix[(31*k.flip.RowStride())+3] != 0 {
		t.Error("the reflection does not fade")
	}
	blue := pic.at(32, "accent", paint2d.Color{A: 1}, paint2d.Color{B: 1, A: 1})
	if p := blue.img.Pix; p[0] != 0 || p[2] == 0 {
		t.Error("not tinted", p[:4])
	}
	grey := pic.at(32, "grey", paint2d.Color{A: 1}, paint2d.Color{B: 1, A: 1})
	if p := grey.img.Pix; p[0] != p[1] || p[1] != p[2] {
		t.Error("not grey", p[:4])
	}

	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d.s.dockPrefs = dockPrefs{Hide: "never", Edge: "bottom", Looks: dockLooks{Reflect: true, Glow: true}}
	d.s.layPanels()
	dk := d.s.docks["A"]
	term := dk.apps["clinux-terminal"]
	term.picture = pic
	term.Invalidate()
	d.see(dk.win, "dock-looks")
	if term.looks == nil || !term.looks.Glow || pic.main.R < .8 {
		t.Error("the terminal does not glow red", pic.main)
	}
}

// The parts at the end of the panel are dragged into another order; the clock dragged
// among them stays there, and dragged out goes back to the middle.
func TestPanelOrder(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := d.s.panels["A"]
	d.see(p.win, "panel-before")
	at := func(c *tile) paint2d.Point {
		r := widget.ToWindow(c, c.LocalBounds())
		return paint2d.Pt(r.Min.X+r.Dx()/2, r.Min.Y+r.Dy()/2)
	}
	// The sound before the network.
	to := at(p.network)
	p.dragPart("sound", paint2d.Pt(to.X-4, to.Y), false)
	p.dragPart("sound", paint2d.Pt(to.X-4, to.Y), true)
	o := d.s.panelPrefs.order()
	if slices.Index(o, "sound") > slices.Index(o, "network") {
		t.Fatal("the sound is not before the network", o)
	}
	if data, _ := os.ReadFile(panelFile()); !strings.Contains(string(data), `"order"`) {
		t.Fatal("not kept", string(data))
	}
	// The clock at the end, after the quick settings.
	p = d.s.panels["A"]
	q := at(p.quick)
	p.dragPart("clock", paint2d.Pt(q.X+40, q.Y), true)
	p = d.s.panels["A"]
	if o := d.s.panelPrefs.order(); o[len(o)-1] != "clock" || slices.Contains(p.bar.middle.Children(), widget.Component(p.clock)) {
		t.Fatal("the clock is not at the end", o)
	}
	d.see(p.win, "panel-clock-at-end")
	// And back to the middle.
	p.dragPart("clock", paint2d.Pt(300, q.Y), true)
	p = d.s.panels["A"]
	if slices.Contains(d.s.panelPrefs.order(), "clock") || !slices.Contains(p.bar.middle.Children(), widget.Component(p.clock)) {
		t.Fatal("the clock is not back in the middle", d.s.panelPrefs.Order)
	}
	if (panelPrefs{Order: []string{"quick", "nothing"}}).order()[0] != "quick" || len((panelPrefs{Order: []string{"quick"}}).order()) != len(endParts) {
		t.Error("an order with parts left out", (panelPrefs{Order: []string{"quick"}}).order())
	}
}

// Widgets on the desktop: those chosen, in their order, in a window under every other at
// the top right; locked, or with none chosen, there is none.
func TestDeskWidgets(t *testing.T) {
	d := begin(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d.s.applets.on = []*anApplet{{m: applet.Manifest{Name: "weather", Title: "Weather"}, look: applet.Look{Text: "12°",
		Card: &applet.Card{Title: "Weather here", Big: "12°", Lines: []string{"Cloudy, light wind"}}}}}
	defer func() { d.s.applets.on = nil }()
	choose := func(names ...string) {
		t.Helper()
		data, _ := json.Marshal(board.Prefs{Desktop: names})
		if err := os.MkdirAll(filepath.Dir(board.File()), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(board.File(), data, 0o644); err != nil {
			t.Fatal(err)
		}
		d.s.readDeskWidgets()
		d.pump()
	}
	d.s.readDeskWidgets()
	if d.s.desk.win != nil {
		t.Fatal("widgets on the desktop at first")
	}
	choose(board.Clock, board.Calendar, "applet.weather", "applet.gone")
	w := d.s.desk.win
	if w == nil || d.s.desk.clock == nil {
		t.Fatal("no widgets")
	}
	free := d.s.free()
	if at := d.s.desk.at; at.X+at.W > free.X+free.W || at.X < free.X+free.W/2 || at.Y < free.Y {
		t.Error("not at the top right", at, free)
	}
	d.see(w, "desk-widgets")
	d.s.readDeskWidgets()
	if d.s.desk.win != w {
		t.Error("made again with nothing changed")
	}
	d.s.applets.on[0].look.Card.Big = "14°"
	d.s.statusChanged()
	if d.s.desk.win == w || d.s.desk.win == nil {
		t.Error("the applet changed, and its card did not")
	}
	d.s.state.Locked = true
	d.s.statusChanged()
	if d.s.desk.win != nil {
		t.Error("widgets over the lock")
	}
	d.s.state.Locked = false
	choose()
	if d.s.desk.win != nil {
		t.Error("none chosen, and still there")
	}
}

// Ctrl+Print records the screen the person is at into Videos/Screen recordings; while it
// goes on the panel's camera says so and stops it; the person is told where it is.
func TestRecordScreen(t *testing.T) {
	d := begin(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d.s.do("record screen")
	o := d.last()
	if o.Record == nil || o.Record.Screen != d.s.screen().Name ||
		!strings.HasPrefix(o.Record.File, filepath.Join(os.Getenv("HOME"), "Videos", "Screen recordings")) || !strings.HasSuffix(o.Record.File, ".webm") {
		t.Fatalf("%+v", o.Record)
	}
	file := o.Record.File
	d.s.hear(talk.News{Recorded: &talk.Recorded{Path: file, Started: true}})
	st := d.s.state
	st.Recording, st.Films = file, 0
	d.s.hear(talk.News{State: &st})
	a := d.s.panels["A"]
	if !a.film.Visible() || a.film.tip != "The screen is being recorded: click to stop" {
		t.Fatal("the panel does not say the screen is recorded")
	}
	a.film.do()
	if o := d.last(); !o.StopRecording {
		t.Fatalf("the panel's camera does not stop it: %+v", o)
	}
	st.Recording = ""
	d.s.hear(talk.News{State: &st})
	d.s.hear(talk.News{Recorded: &talk.Recorded{Path: file, Over: true}})
	if a.film.Visible() {
		t.Error("the camera stays")
	}
	last := d.s.notices[0] // the newest first
	if last.title != "Recording saved" || last.icon != file {
		t.Errorf("told %q %q", last.title, last.icon)
	}
}
