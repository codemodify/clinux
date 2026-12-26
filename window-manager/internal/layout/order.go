package layout

import (
	"github.com/codemodify/clinux/window-manager/internal/talk"

	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/link"
)

// Store keeps what outlives the session: the windows at the end of it, the saved sets and
// the rules. It may be nil.
type Store interface {
	Load(name string) []byte
	Save(name string, data []byte)
}

// The app that drops down from the top of the screen.
const dropApp = "clinux-drop"

// spot is where a window of an app goes, saved with a session or a set.
type spot struct {
	App        string
	Space      int
	Screen     string
	Normal     link.Rect
	Maximized  bool `json:",omitempty"`
	Side       int  `json:",omitempty"`
	Sticky     bool `json:",omitempty"`
	Above      bool `json:",omitempty"`
	Float      bool `json:",omitempty"`
	Width      int  `json:",omitempty"`
	Fullscreen bool `json:",omitempty"`
}

// saved is a session, or a set: its windows, and how the workspaces were arranged.
type saved struct {
	Spots []spot
	Modes [spaces]string
	Ratio [spaces]int
}

// waiting is a place kept for a window that is being started again.
type waiting struct {
	spot
	until time.Time
}

// Rule says how the windows of an app are put, from rules.json.
type Rule struct {
	App        string `json:",omitempty"` // as its windows call themselves
	Title      string `json:",omitempty"` // a part of the title
	Space      int    `json:",omitempty"` // from 1
	Screen     string `json:",omitempty"`
	Size       []int  `json:",omitempty"` // width, height
	Float      bool   `json:",omitempty"`
	Above      bool   `json:",omitempty"`
	Sticky     bool   `json:",omitempty"`
	Maximized  bool   `json:",omitempty"`
	Fullscreen bool   `json:",omitempty"`
	Corner     string `json:",omitempty"` // "bottom-right" and the like: where it goes
	Private    bool   `json:",omitempty"` // not shown in what is shared with others
}

// rules that hold unless rules.json says otherwise: a video taken out of a page stays above,
// small, in a corner, on every workspace.
var builtIn = []Rule{
	{Title: "Picture-in-Picture", Above: true, Sticky: true, Float: true, Size: []int{480, 270}, Corner: "bottom-right"},
	{Title: "Picture in picture", Above: true, Sticky: true, Float: true, Size: []int{480, 270}, Corner: "bottom-right"},
}

func (l *Layout) rules() []Rule {
	var own []Rule
	if l.Store != nil {
		json.Unmarshal(l.Store.Load("rules"), &own)
	}
	return append(own, builtIn...)
}

func (r Rule) fits(is link.Window) bool {
	if r.App == "" && r.Title == "" {
		return false
	}
	return (r.App == "" || strings.EqualFold(r.App, is.App)) && (r.Title == "" || strings.Contains(strings.ToLower(is.Title), strings.ToLower(r.Title)))
}

// arrive puts a new window where it was before the session ended, or where a rule says.
// It is false when the window goes to another workspace, and is not to be brought forward.
func (l *Layout) arrive(w *window) bool {
	if l.parent(w) != nil {
		return true
	}
	if w.is.App == dropApp {
		l.dropPlace(w)
		return true
	}
	now := l.now()
	l.waiting = slices.DeleteFunc(l.waiting, func(x waiting) bool { return now.After(x.until) })
	if i := slices.IndexFunc(l.waiting, func(x waiting) bool { return x.App == w.is.App }); i >= 0 {
		s := l.waiting[i].spot
		l.waiting = slices.Delete(l.waiting, i, i+1)
		l.put(w, s)
		return w.Space == l.space || w.Sticky
	}
	for _, r := range l.rules() {
		if !r.fits(w.is) {
			continue
		}
		if r.Screen != "" && l.has(r.Screen) {
			w.Screen = r.Screen
		}
		a := l.area(w.Screen)
		if len(r.Size) == 2 {
			w.Fixed = true
			w.Normal.W, w.Normal.H = min(max(r.Size[0], leastW), a.W), min(max(r.Size[1], leastH), a.H)
			w.Normal = inside(link.Rect{X: a.X + (a.W-w.Normal.W)/2, Y: a.Y + (a.H-w.Normal.H)/2, W: w.Normal.W, H: w.Normal.H}, a)
		}
		const margin = 24
		switch r.Corner {
		case "bottom-right":
			w.Normal.X, w.Normal.Y = a.X+a.W-w.Normal.W-margin, a.Y+a.H-w.Normal.H-margin
		case "bottom-left":
			w.Normal.X, w.Normal.Y = a.X+margin, a.Y+a.H-w.Normal.H-margin
		case "top-right":
			w.Normal.X, w.Normal.Y = a.X+a.W-w.Normal.W-margin, a.Y+margin
		case "top-left":
			w.Normal.X, w.Normal.Y = a.X+margin, a.Y+margin
		}
		w.Float, w.Above, w.Sticky, w.Secret = w.Float || r.Float, w.Above || r.Above, w.Sticky || r.Sticky, w.Secret || r.Private
		w.Maximized, w.Fullscreen = w.Maximized || r.Maximized, w.Fullscreen || r.Fullscreen
		if r.Space > 0 && r.Space <= spaces {
			w.Space = r.Space - 1
		}
	}
	return w.Space == l.space || w.Sticky
}

func (l *Layout) put(w *window, s spot) {
	if l.has(s.Screen) {
		w.Screen = s.Screen
	}
	w.Space = min(max(s.Space, 0), spaces-1)
	w.Normal = inside(s.Normal, l.area(w.Screen))
	w.Maximized, w.Side, w.Sticky, w.Above, w.Float, w.Width, w.Fullscreen = s.Maximized, s.Side, s.Sticky, s.Above, s.Float, s.Width, s.Fullscreen
	w.Fixed = true // where it was, as large as it was
}

func (l *Layout) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Time{}
}

// spots are where the windows of some workspaces are, for a session or a set.
func (l *Layout) spots(keep func(*window) bool) []spot {
	var out []spot
	for _, id := range l.order {
		w := l.windows[id]
		if l.parent(w) != nil || w.is.App == "" || w.is.App == dropApp || !keep(w) {
			continue
		}
		out = append(out, spot{App: w.is.App, Space: w.Space, Screen: w.Screen, Normal: w.Normal, Maximized: w.Maximized,
			Side: w.Side, Sticky: w.Sticky, Above: w.Above, Float: w.Float, Width: w.Width, Fullscreen: w.Fullscreen})
	}
	return out
}

// keepSession writes down where the windows are, for when the session begins again.
func (l *Layout) keepSession() {
	if l.Store == nil || l.drag != nil || !l.begun {
		return
	}
	data, _ := json.Marshal(saved{Spots: l.spots(func(*window) bool { return true }), Modes: l.modes, Ratio: l.ratio})
	if !bytes.Equal(data, l.session) {
		l.session = data
		l.Store.Save("session", data)
	}
}

// restore starts again the apps of the session before, and keeps their places for them.
func (l *Layout) restore(a *link.Answer) {
	if l.Store == nil {
		return
	}
	var s saved
	if json.Unmarshal(l.Store.Load("session"), &s) != nil {
		return
	}
	l.modes, l.ratio = s.Modes, s.Ratio
	l.wait(s.Spots, a, nil)
}

// wait keeps places for apps and starts them, once each, unless a window of it is open.
func (l *Layout) wait(spots []spot, a *link.Answer, open map[string]bool) {
	until := l.now().Add(2 * time.Minute)
	started := map[string]bool{}
	for _, s := range spots {
		l.waiting = append(l.waiting, waiting{s, until})
		if !started[s.App] && !open[s.App] {
			started[s.App] = true
			a.Shell = append(a.Shell, "start "+s.App)
		}
	}
}

// saveSet keeps the windows of this workspace and how it is arranged.
func (l *Layout) saveSet(a *link.Answer) {
	if l.Store == nil {
		return
	}
	sets := map[string]saved{}
	json.Unmarshal(l.Store.Load("sets"), &sets)
	s := saved{Spots: l.spots(func(w *window) bool { return w.Space == l.space && !w.Sticky })}
	s.Modes[l.space], s.Ratio[l.space] = l.modes[l.space], l.ratio[l.space]
	sets[strconv.Itoa(l.space+1)] = s
	data, _ := json.Marshal(sets)
	l.Store.Save("sets", data)
	a.Shell = append(a.Shell, "show saved set")
}

// loadSet puts the windows of this workspace as they were saved, and starts the apps that
// are missing.
func (l *Layout) loadSet(a *link.Answer) {
	if l.Store == nil {
		return
	}
	sets := map[string]saved{}
	json.Unmarshal(l.Store.Load("sets"), &sets)
	s, ok := sets[strconv.Itoa(l.space+1)]
	if !ok {
		return
	}
	l.modes[l.space], l.ratio[l.space] = s.Modes[l.space], s.Ratio[l.space]
	left := slices.Clone(s.Spots)
	open := map[string]bool{}
	for _, id := range l.order {
		w := l.windows[id]
		if l.parent(w) != nil || w.Space != l.space || w.Sticky {
			continue
		}
		if i := slices.IndexFunc(left, func(x spot) bool { return x.App == w.is.App }); i >= 0 {
			l.put(w, left[i])
			w.Space = l.space
			left = slices.Delete(left, i, i+1)
			open[w.is.App] = true
		}
	}
	for i := range left {
		left[i].Space = l.space
	}
	l.wait(left, a, open)
}

// The drop-down terminal.

// dropDown shows the terminal that drops down from the top, or hides it, or starts it.
func (l *Layout) dropDown(a *link.Answer) {
	for _, w := range l.windows {
		if w.is.App != dropApp {
			continue
		}
		if l.focus == w.is.ID && l.visible(w) {
			l.minimize(w)
		} else {
			l.dropPlace(w)
			l.activate(w.is.ID)
		}
		return
	}
	a.Run = append(a.Run, dropCommand)
}

// dropCommand starts the drop-down terminal: one shell of its own, the Terminal's
// stand-alone window. Without a command the Terminal is terminald's window, whose tabs
// are the sessions the Super+Return window shows too.
var dropCommand = []string{talk.Terminal, "--app-id=" + dropApp, "--", "/bin/sh", "-c", `exec "${SHELL:-/bin/bash}"`}

// dropPlace puts the drop-down terminal at the top of the screen in use.
func (l *Layout) dropPlace(w *window) {
	on := w.Screen
	if f := l.windows[l.focus]; f != nil && f != w {
		on = f.Screen
	}
	if !l.has(on) && len(l.screens) > 0 {
		on = l.screens[0].Name
	}
	a := l.area(on)
	w.Screen, w.Sticky, w.Above, w.Float, w.Maximized, w.Side, w.Minimized = on, true, true, true, false, 0, false
	w.Normal, w.Fixed = link.Rect{X: a.X, Y: a.Y, W: a.W, H: a.H * 45 / 100}, true
}

// Undo.

// mark is how the windows are put, to go back to.
type mark struct {
	Windows map[uint32]*window
	Line    []uint32
	Modes   [spaces]string
	Ratio   [spaces]int
	Stage   [spaces]int
	Space   int
}

func (l *Layout) mark() []byte {
	data, _ := json.Marshal(mark{l.windows, l.line, l.modes, l.ratio, l.stage, l.space})
	return data
}

// remember notes what a report changed, so that it can be undone.
func (l *Layout) remember(before []byte) {
	if after := l.mark(); !bytes.Equal(before, after) {
		l.undone = append(l.undone[max(len(l.undone)-49, 0):], before)
		l.redone = nil
	}
}

// back puts the windows as they were before the last change, and keeps how they are now
// for going forward again.
func (l *Layout) back(from, to *[][]byte) {
	n := len(*from)
	if n == 0 {
		return
	}
	data := (*from)[n-1]
	*from = (*from)[:n-1]
	*to = append(*to, l.mark())
	var m mark
	if json.Unmarshal(data, &m) != nil {
		return
	}
	for id, was := range m.Windows {
		if w := l.windows[id]; w != nil {
			was.is = w.is
			*w = *was
			if !l.has(w.Screen) { // unplugged since
				w.Screen = l.screenOf(w.Normal).Name
				w.Normal = inside(w.Normal, l.area(w.Screen))
			}
		}
	}
	l.line = slices.DeleteFunc(m.Line, func(id uint32) bool { return l.windows[id] == nil })
	for _, id := range slices.Sorted(maps.Keys(l.windows)) {
		w := l.windows[id]
		if l.parent(w) == nil && w.Group == 0 && !slices.Contains(l.line, id) {
			l.line = append(l.line, id)
		}
	}
	l.modes, l.ratio, l.stage, l.space = m.Modes, m.Ratio, m.Stage, min(max(m.Space, 0), spaces-1)
	l.tidy()
	l.refocus()
}

// Corners and the desktop.

// corner does what the pointer pushed into a corner of the screen does.
func (l *Layout) corner(name string) {
	switch name {
	case "Corner bottom-left":
		l.toggleOverview()
	case "Corner bottom-right":
		l.desktop()
	}
}

// desktop moves every window of the workspace out of the way, or brings them back.
func (l *Layout) desktop() {
	back := slices.DeleteFunc(l.cleared, func(id uint32) bool { w := l.windows[id]; return w == nil || !w.Minimized })
	l.cleared = nil
	if len(back) > 0 {
		for _, id := range slices.Backward(back) {
			l.activate(id)
		}
		return
	}
	for _, id := range slices.Clone(l.recent) {
		if w := l.windows[id]; l.parent(w) == nil && l.visible(w) && w.is.App != dropApp {
			w.Minimized = true
			l.cleared = append(l.cleared, id)
		}
	}
	l.refocus()
}

// Keyboard only.

const step = 40 // how far a key moves a window, or makes it larger

// nudge moves the window with the keyboard, or changes its size.
func (l *Layout) nudge(dx, dy int, size bool) {
	w := l.windows[l.focus]
	if w == nil || w.Fullscreen || l.takesPart(l.root(w)) {
		return
	}
	if !w.loose() {
		w.Normal, w.Maximized, w.Side = l.rect(w), false, 0
	}
	n := w.Normal
	if size {
		n.W = min(max(n.W+dx*step, leastW, w.is.LeastW), l.area(w.Screen).W)
		n.H = min(max(n.H+dy*step, leastH, w.is.LeastH), l.area(w.Screen).H)
	} else {
		n.X, n.Y = n.X+dx*step, n.Y+dy*step
	}
	w.Normal, w.Keep, w.Away = l.reach(n), 0, nil
	l.settle(w)
}

// Finding by typing, in the overview.

// typed adds a key to what is looked for, or takes the last letter away. It is false for a
// key that is not a letter.
func (l *Layout) typed(name string) bool {
	name = strings.TrimPrefix(name, "Shift+")
	marks := map[string]string{"space": " ", "minus": "-", "period": ".", "underscore": "_", "slash": "/", "colon": ":"}
	switch {
	case name == "BackSpace":
		if r := []rune(l.search); len(r) > 0 {
			l.search = string(r[:len(r)-1])
		}
	case marks[name] != "":
		l.search += marks[name]
	case len([]rune(name)) == 1:
		l.search += strings.ToLower(name)
	default:
		return false
	}
	l.seen = 0
	return true
}

// matches says whether a window is one of those looked for.
func (l *Layout) matches(w *window) bool {
	if l.oneApp != "" && w.is.App != l.oneApp {
		return false
	}
	if l.search == "" {
		return true
	}
	for _, s := range []string{w.is.Title, w.is.App} {
		if strings.Contains(strings.ToLower(s), l.search) {
			return true
		}
	}
	return false
}

// keepPrivate keeps the window with the keyboard out of what is shared with others, or
// not.
func (l *Layout) keepPrivate(a *link.Answer) {
	w := l.windows[l.focus]
	if w == nil {
		return
	}
	w = l.root(w)
	w.Secret = !w.Secret
	if g := l.windows[w.Group]; g != nil {
		for _, t := range g.Tabs {
			l.windows[t].Secret = w.Secret
		}
	}
	if w.Secret {
		a.Shell = append(a.Shell, "show private on")
	} else {
		a.Shell = append(a.Shell, "show private off")
	}
}
