package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	wm "github.com/codemodify/clinux/window-manager/internal/layout"
	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// dayCard has the calendar, and what apps have told.
func (s *shell) dayCard() *card {
	days := widgets.NewCalendar(time.Now(), nil)
	days.FirstWeekday = weekStart()
	list := column(10)
	scroll := widgets.NewScrollView(list)
	scroll.MaxHeight, scroll.ShrinkToContent = 360, true
	title := heading("")
	clear := newTile(0, "Forget all", "", s.clearNotices)
	quiet := widgets.NewSwitch("Do not disturb", s.quiet, s.setQuiet)
	top := line(8)
	top.AddFlex(title, 1)
	top.Add(clear)
	all := column(10, days, widgets.NewSeparator(), top, scroll, quiet)
	var c *card
	var shown []*notice
	first := true
	update := func() {
		if quiet.On != s.quiet {
			quiet.SetOn(s.quiet)
		}
		if !first && same(shown, s.notices) {
			return
		}
		first, shown = false, append([]*notice(nil), s.notices...)
		title.Text = "Nothing new"
		if n := len(s.notices); n > 0 {
			title.Text = plural(n, "notification")
		}
		clear.SetVisible(len(s.notices) > 0)
		scroll.SetVisible(len(s.notices) > 0)
		list.ClearChildren()
		for i, n := range s.notices {
			if i > 0 {
				list.Add(widgets.NewSeparator())
			}
			list.Add(s.noticeLine(n, true))
		}
		all.RequestLayout()
		if c != nil {
			c.win.FitToContent()
		}
	}
	update()
	if c = s.show(380, 400, s.underClock, all, nil); c != nil {
		c.update = update
	}
	return c
}

func same(a, b []*notice) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// weekStart is Monday, but where people count differently.
func weekStart() time.Weekday {
	for _, name := range []string{"LC_ALL", "LC_TIME", "LANG"} {
		if v := os.Getenv(name); v != "" {
			v, _, _ = strings.Cut(v, ".")
			_, land, _ := strings.Cut(v, "_")
			if land != "" && strings.Contains(" US CA MX BR JP KR TW IL IN ZA PH ", " "+land+" ") {
				return time.Sunday
			}
			break
		}
	}
	return time.Monday
}

// shortcuts is what the person can press. They are those of the window logic.
var shortcuts = []struct {
	title string
	keys  [][2]string
}{
	{"Apps", [][2]string{{"Super", "Find and start an app"}, {"Super+Return", "Terminal"}, {"Super+E", "Files"}, {"Super+F", "Web browser"}, {"Super+,", "Settings"}}},
	{"Windows", [][2]string{{"Alt+Tab", "The window used before"}, {"Super+Q", "Close"}, {"Super+Left, Right", "Half of the screen"},
		{"Super+Up, Down", "As large as it gets, and back"}, {"Super+F11", "Without anything else"}, {"Super+drag", "Move; with the right button: size"}}},
	{"Arranging", [][2]string{{"Super+T", "Stacked, tiled, strip or stages"}, {"Super+W", "All windows side by side"}, {"Super+Shift+W", "One behind the other"},
		{"Super+Arrows", "When tiled: the next window"}, {"Super+Ctrl+Arrows", "When tiled: change places"}, {"Super+R", "Wider or narrower"},
		{"Super+Shift+T", "Out of the tiles, and back"}, {"Ctrl+drag", "Into a third of the screen"}, {"Super+G", "A tab of the window before"},
		{"Super+Shift+G", "Out of the tabs"}, {"Super+[ and ]", "The tab before or after"}, {"Super+P", "On every workspace"},
		{"Super+O", "Above the others"}, {"Super+J", "Into the stage before"}, {"Super+Shift+J", "A stage of its own"}}},
	{"Ways around", [][2]string{{"Super+`", "The terminal that drops down"}, {"Super+Z, Shift+Z", "Undo, and again"},
		{"Super+Alt+Arrows", "Move the window"}, {"Super+Alt+Shift+Arrows", "Its size"}, {"Super+Alt+= and -", "Zoom in, out; 0: off"},
		{"Super+Alt+S, R", "Save this workspace, put it back"}, {"Super+W, then type", "Find a window"},
		{"Corners", "Bottom left: all windows; bottom right: the desktop"}, {"Super+Alt+P", "Private when the screen is shared"}}},
	{"Workspaces", [][2]string{{"Super+1 to 0", "Go to one"}, {"Super+Shift+1 to 0", "Take the window there"}, {"Super+N", "An empty one"}, {"Super+Page Up, Down", "The one before or after"}, {"Super+Alt+1 to 9", "The panel's apps"}}},
	{"This machine", [][2]string{{"Super+A", "Quick settings"}, {"Super+V", "What was copied"}, {"Super+.", "Emoji"}, {"Super+B", "Widgets"}, {"Super+Alt+D", "The dock"}, {"Super+Alt+V, N, B", "Sound, network, power"}, {"Super+Space", "Another language"}, {"Super+L", "Lock"}, {"Super+Escape", "Sleep, restart, shut down"},
		{"Super+/", "This list"}}},
	{"Pictures", [][2]string{{"Print", "The screen"}, {"Shift+Print", "A part of it"}, {"Alt+Print", "The window"}, {"Ctrl+Print", "Record the screen; again: stop"}}},
}

func (s *shell) keys() *card {
	// Three columns, each about as long: the long groups get one of their own.
	cols := []*widgets.FlexBox{column(12), column(12), column(12)}
	gone, changed := changedKeys(readKeys())
	for _, part := range shortcuts {
		rows := slices.DeleteFunc(slices.Clone(part.keys), func(k [2]string) bool { return gone[k[0]] })
		at := 0
		switch part.title {
		case "Arranging":
			at = 1
		case "Ways around", "Pictures":
			at = 2
		}
		cols[at].Add(column(6, muted(part.title), grid(rows)))
	}
	if len(changed) > 0 {
		cols[2].Add(column(6, muted("Changed in Settings"), grid(changed)))
	}
	root := widgets.NewRow(cols[0], cols[1], cols[2]).WithGap(32).WithAlign(layout.AlignStart)
	// As large as what it holds, so nothing is cut off.
	on := s.screen().Area
	need := root.Measure(layout.Constraints{MaxW: float32(on.W - 16), MaxH: float32(on.H - 16)})
	pad := 2*framePad + 2
	return s.show(int(need.X)+pad, min(int(need.Y)+pad, on.H-16), inMiddle, root, nil)
}

// grid lays out keys and what they do.
func grid(rows [][2]string) *widgets.Grid {
	g := widgets.NewGrid()
	g.ColGap, g.RowGap = 12, 4
	for r, k := range rows {
		key := label(k[0])
		key.Bold = true
		g.Place(key, r, 0)
		g.Place(label(k[1]), r, 1)
	}
	return g
}

// readKeys are the shortcuts changed in Settings, as the display keeps them; nil for none.
func readKeys() *link.Keys {
	folder := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(folder) {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		folder = filepath.Join(home, ".local/state")
	}
	text, err := os.ReadFile(filepath.Join(folder, "clinux-display", "settings.json"))
	if err != nil {
		return nil
	}
	var kept struct {
		Keys *link.Keys `json:"keys"`
	}
	if json.Unmarshal(text, &kept) != nil {
		return nil
	}
	return kept.Keys
}

// changedKeys are the rows of the list whose keys do something else now, and the rows
// that tell what was changed: other keys, and the person's own.
func changedKeys(k *link.Keys) (gone map[string]bool, rows [][2]string) {
	if k == nil {
		return nil, nil
	}
	gone = map[string]bool{}
	for _, b := range wm.Catalog(k) {
		if _, changed := k.Changed[b.Name]; !changed {
			continue
		}
		keys := b.Keys
		if keys == "" {
			keys = "None"
		}
		rows = append(rows, [2]string{keys, b.Title})
		if n, ok := wm.Normalize(b.Name); ok {
			gone[n] = true
		}
	}
	for _, o := range k.Own {
		rows = append(rows, [2]string{o.Keys, o.Title})
	}
	// The list's own rows go by what their keys are.
	for _, part := range shortcuts {
		for _, row := range part.keys {
			if n, ok := wm.Normalize(row[0]); ok && gone[n] {
				gone[row[0]] = true
			}
		}
	}
	return gone, rows
}

// leave has the ways to end the day.
func (s *shell) leave() *card {
	big := func(mark style.ToolIcon, text string, do func()) *tile {
		t := newTile(mark, text, "", func() { s.close(); do() })
		t.upright, t.height, t.width, t.side = true, 88, 96, 28
		t.SetWantsFocus(true)
		return t
	}
	lock := big(style.IconLock, "Lock", func() { s.send(talk.Order{Lock: true}) })
	return s.show(560, 112, inMiddle, line(8, lock,
		big(style.IconMoon, "Sleep", func() { s.run("system-config", "--yes", "do", "power", "sleep") }),
		big(style.IconQuit, "Log out", func() { s.end("Log out", func() { s.send(talk.Order{Leave: true}) }) }),
		big(style.IconUpdate, "Restart", func() { s.end("Restart", func() { s.run("system-config", "--yes", "do", "power", "restart") }) }),
		big(markPower, "Shut down", func() { s.end("Shut down", func() { s.run("system-config", "--yes", "do", "power", "off") }) })), lock)
}

// end closes all windows first, so that apps can ask about what is not saved.
func (s *shell) end(what string, do func()) {
	for _, w := range s.state.Windows {
		s.send(talk.Order{Close: w.ID})
	}
	began := time.Now()
	var look func()
	look = func() {
		switch {
		case len(s.state.Windows) == 0:
			do()
		case time.Since(began) < 4*time.Second:
			s.after(100*time.Millisecond, look)
		default:
			s.close()
			s.cardGone = ""
			s.toggle("still open", func() *card { return s.stillOpen(what, do) })
		}
	}
	look()
}

func (s *shell) after(d time.Duration, f func()) {
	time.AfterFunc(d, func() { s.app.Post(f) })
}

func (s *shell) stillOpen(what string, do func()) *card {
	list := column(2)
	for i, w := range s.state.Windows {
		if i == 8 {
			list.Add(muted(fmt.Sprintf("and %d more", len(s.state.Windows)-i)))
			break
		}
		l := label(s.title(w))
		l.Truncate = widgets.TruncateEnd
		list.Add(l)
	}
	stay := newTile(0, "Stay", "", s.close)
	stay.height, stay.width, stay.on = 34, 120, true
	stay.SetWantsFocus(true)
	go_ := newTile(0, what+" anyway", "", func() { s.close(); do() })
	go_.height, go_.width = 34, 120
	buttons := line(8)
	buttons.AddFlex(widgets.NewSpacer(), 1)
	buttons.Add(go_)
	buttons.Add(stay)
	c := s.show(460, 200, inMiddle, column(10, heading("These windows are still open"), list, muted("They may have something that is not saved."), buttons), stay)
	if c != nil {
		c.update = func() {
			if len(s.state.Windows) == 0 {
				s.close()
				do()
			}
		}
	}
	return c
}

// folder is where pictures of the screen go.
func folder() string { return filepath.Join(userDir("PICTURES", "Pictures"), "Screenshots") }

// userDir is one of the person's folders, as user-dirs.dirs names it ("DOWNLOAD"), or
// the one of that name in the home folder.
func userDir(key, otherwise string) string {
	home := os.Getenv("HOME")
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(home, ".config")
	}
	data, _ := os.ReadFile(filepath.Join(config, "user-dirs.dirs"))
	for _, l := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "XDG_"+key+"_DIR="); ok {
			v = strings.ReplaceAll(strings.Trim(v, `"`), "$HOME", home)
			if filepath.IsAbs(v) && filepath.Clean(v) != filepath.Clean(home) {
				return filepath.Clean(v)
			}
		}
	}
	return filepath.Join(home, otherwise)
}

// shoot takes a picture into the pictures folder, and tells done where it is.
func (s *shell) shoot(p talk.Picture, done func(talk.Saved)) {
	if p.File == "" {
		p.File = filepath.Join(folder(), time.Now().Format("2006-01-02 15.04.05.00")+".png")
	}
	s.saved = append(s.saved, done)
	s.send(talk.Order{Picture: &p})
}

// record starts recording the screen the person is at into their Videos folder, or
// stops the recording going on; the display says when it has begun and where it is.
func (s *shell) record() {
	if s.state.Recording != "" {
		s.send(talk.Order{StopRecording: true})
		return
	}
	file := filepath.Join(userDir("VIDEOS", "Videos"), "Screen recordings", time.Now().Format("2006-01-02 15.04.05")+".webm")
	s.send(talk.Order{Record: &talk.Record{Screen: s.screen().Name, File: file}})
}

// recorded tells the person what became of a recording.
func (s *shell) recorded(r talk.Recorded) {
	short := strings.Replace(r.Path, os.Getenv("HOME"), "~", 1)
	switch {
	case r.Started:
		s.tell("Screen recording", "Recording the screen", "Ctrl+Print, or the camera on the panel, stops it", "", nil, nil)
	case r.Error != "" && !r.Over:
		s.tell("Screen recording", "The screen is not recorded", r.Error, "", nil, nil)
	default:
		title := "Recording saved"
		if r.Error != "" {
			title = "Recording saved, cut short"
		}
		s.tell("Screen recording", title, short, r.Path,
			[]choice{{"default", ""}, {"open", "Open"}, {"folder", "Show in its folder"}}, func(id string) {
				if id == "folder" {
					s.run("xdg-open", filepath.Dir(r.Path))
				} else {
					s.run("xdg-open", r.Path)
				}
			})
	}
}

// picture takes a picture and says where it is.
func (s *shell) picture(p talk.Picture) {
	s.shoot(p, func(r talk.Saved) {
		if r.Error != "" {
			s.tell("Screenshots", "No picture was taken", r.Error, "", nil, nil)
			return
		}
		s.tell("Screenshots", "Picture taken", strings.Replace(r.Path, os.Getenv("HOME"), "~", 1), r.Path,
			[]choice{{"default", ""}, {"open", "Open"}, {"folder", "Show in its folder"}}, func(id string) {
				if id == "folder" {
					s.run("xdg-open", filepath.Dir(r.Path))
				} else {
					s.run("xdg-open", r.Path)
				}
			})
	})
}

// pictureArea lets a part of the screen be drawn with the pointer, and takes its picture.
func (s *shell) pictureArea() {
	s.chooseArea(func(part *link.Rect) {
		if part != nil {
			s.picture(talk.Picture{Area: part})
		}
	})
}

// chooseArea lets a part of the screen be drawn with the pointer: done is given it, a
// moment after the veil is gone so that it is not in a picture, or nil.
func (s *shell) chooseArea(done func(*link.Rect)) {
	s.close()
	on := s.screen().Area
	a := &area{}
	a.Init(a)
	w, err := s.app.NewWindow(platform.WindowOptions{Title: "area", X: on.X, Y: on.Y, Width: on.W, Height: on.H, MinWidth: 1, MinHeight: 1,
		Place: platform.PlaceAtScreen, Decorations: platform.DecorationsNone, SkipTaskbar: true, Headless: s.headless})
	if err != nil {
		log.Printf("no area can be chosen: %v", err)
		done(nil)
		return
	}
	w.SetFrameShadow(false)
	// It can be seen through like glass, but what is behind is blurred in one dot only.
	dot := widgets.NewSpacerSize(1, 1)
	a.Add(dot)
	w.SetGlass(true)
	w.SetGlassTint(paint2d.RGBA(0, 0, 0, 0.004))
	w.SetGlassUnder(dot)
	a.Arrange(paint2d.XYWH(0, 0, float32(on.W), float32(on.H))) // else the first frame is blurred all over
	w.SetContent(a)
	s.send(talk.Order{Keys: &link.Point{X: on.X + on.W/2, Y: on.Y + on.H/2}})
	a.done = func(r paint2d.Rect, ok bool) {
		s.send(talk.Order{NoKeys: true})
		w.Close()
		if f := w.Scale(); ok && r.Dx() >= 3 && r.Dy() >= 3 {
			part := link.Rect{X: on.X + int(r.Min.X/f), Y: on.Y + int(r.Min.Y/f), W: int(r.Dx() / f), H: int(r.Dy() / f)}
			s.after(120*time.Millisecond, func() { done(&part) })
		} else {
			done(nil)
		}
	}
	w.RequestFocus(a)
}

// area is a veil over the screen, with a hole where the picture will be.
type area struct {
	widget.Base
	from, to paint2d.Point
	on       bool
	done     func(r paint2d.Rect, ok bool)
}

func (a *area) WantsFocus() bool { return true }

func (a *area) Arrange(r paint2d.Rect) {
	a.SetBounds(r)
	for _, c := range a.Children() {
		c.Arrange(paint2d.XYWH(0, 0, 1, 1))
	}
}

func (a *area) hole() paint2d.Rect { return paint2d.RectPts(a.from, a.to).Canon() }

func (a *area) Paint(ctx *paint2d.Context) {
	b, h := a.LocalBounds(), a.hole()
	veil := paint2d.Fill(paint2d.RGBA(0, 0, 0, 0.35))
	if !a.on {
		ctx.DrawRect(b, veil)
		return
	}
	ctx.DrawRect(paint2d.RectPts(b.Min, paint2d.Pt(b.Max.X, h.Min.Y)), veil)
	ctx.DrawRect(paint2d.RectPts(paint2d.Pt(b.Min.X, h.Max.Y), b.Max), veil)
	ctx.DrawRect(paint2d.RectPts(paint2d.Pt(b.Min.X, h.Min.Y), paint2d.Pt(h.Min.X, h.Max.Y)), veil)
	ctx.DrawRect(paint2d.RectPts(paint2d.Pt(h.Max.X, h.Min.Y), paint2d.Pt(b.Max.X, h.Max.Y)), veil)
	ctx.DrawRect(h, paint2d.StrokePaint(paint2d.RGB(1, 1, 1), style.Dip(a.Look(), 1)))
}

func (a *area) MousePress(e widget.MouseEvent) bool {
	if e.Button != platform.ButtonLeft {
		a.done(paint2d.Rect{}, false)
		return true
	}
	a.from, a.to, a.on = e.Pos, e.Pos, true
	a.Invalidate()
	return true
}

func (a *area) MouseMove(e widget.MouseEvent) bool {
	if a.on {
		a.to = e.Pos
		a.Invalidate()
	}
	return a.on
}

func (a *area) MouseRelease(e widget.MouseEvent) bool {
	if a.on {
		a.on = false
		a.done(a.hole(), true)
	}
	return true
}

func (a *area) KeyPress(e widget.KeyEvent) bool {
	if e.Key == platform.KeyEscape {
		a.done(paint2d.Rect{}, false)
		return true
	}
	return false
}

// desktopMenu is what a press of the right button on the wallpaper offers, there.
func (s *shell) desktopMenu(x, y int) *card {
	item := func(mark style.ToolIcon, text string, do func()) *tile {
		t := newTile(mark, text, "", func() { s.close(); do() })
		t.height, t.width = 36, 200
		t.SetWantsFocus(true)
		return t
	}
	customize := item(style.IconSettings, "Customize desktop", func() { s.run(talk.Settings, "look") })
	return s.show(232, 36, func(free link.Rect) (int, int) {
		return min(max(x, free.X), free.X+free.W), min(max(y, free.Y), free.Y+free.H)
	}, column(2, customize), customize)
}
