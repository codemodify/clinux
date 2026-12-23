package layout

import (
	"github.com/codemodify/clinux/window-manager/internal/talk"

	"slices"
	"strconv"
	"strings"

	"github.com/codemodify/clinux/window-manager/internal/link"
)

// programs are started by a shortcut.
var programs = map[string][]string{
	"Super+Return":          {talk.Terminal},
	"Super+e":               {talk.FileExplorer},
	"Super+f":               {talk.Browser},
	"Super+comma":           {talk.Settings},
	"XF86AudioRaiseVolume":  {"wpctl", "set-volume", "-l", "1", "@DEFAULT_AUDIO_SINK@", "5%+"},
	"XF86AudioLowerVolume":  {"wpctl", "set-volume", "@DEFAULT_AUDIO_SINK@", "5%-"},
	"XF86AudioMute":         {"wpctl", "set-mute", "@DEFAULT_AUDIO_SINK@", "toggle"},
	"XF86AudioMicMute":      {"wpctl", "set-mute", "@DEFAULT_AUDIO_SOURCE@", "toggle"},
	"XF86MonBrightnessUp":   {"system-config", "do", "power/screen", "brighter"},
	"XF86MonBrightnessDown": {"system-config", "do", "power/screen", "darker"},
}

// shell is what the shell does.
var shell = map[string]string{
	"Super":        "launcher",
	"Super+space":  "launcher", // where there is one language only
	"Super+d":      "launcher",
	"Super+v":      "clipboard",
	"Super+period": "emoji",
	"Super+b":      "widgets",
	"Super+Alt+v":  "quick sound",
	"Super+Alt+d":  "dock",
	"Super+Alt+n":  "quick network",
	"Super+Alt+b":  "quick power",
	"Super+a":      "quick",
	"Super+slash":  "keys",
	"Super+Escape": "leave",
	"Super+l":      "lock",
	"Print":        "picture screen",
	"Shift+Print":  "picture area",
	"Alt+Print":    "picture window",
	"Ctrl+Print":   "record screen",
}

// actions are what a shortcut does to the windows.
var actions = map[string]func(*Layout, *link.Answer){
	"Super+q":         (*Layout).keyClose,
	"Alt+F4":          (*Layout).keyClose,
	"Alt+Tab":         func(l *Layout, _ *link.Answer) { l.next(1) },
	"Alt+Shift+Tab":   func(l *Layout, _ *link.Answer) { l.next(-1) },
	"Super+Tab":       func(l *Layout, _ *link.Answer) { l.next(1) },
	"Super+Shift+Tab": func(l *Layout, _ *link.Answer) { l.next(-1) },
	"Super+Left": func(l *Layout, _ *link.Answer) {
		if !l.arranged(l.space) || !l.look(-1, 0) {
			l.side(link.Left)
		}
	},
	"Super+Right": func(l *Layout, _ *link.Answer) {
		if !l.arranged(l.space) || !l.look(1, 0) {
			l.side(link.Right)
		}
	},
	"Super+Up": func(l *Layout, _ *link.Answer) {
		if !l.arranged(l.space) || !l.look(0, -1) {
			l.up()
		}
	},
	"Super+Down": func(l *Layout, _ *link.Answer) {
		if !l.arranged(l.space) || !l.look(0, 1) {
			l.down()
		}
	},
	"Super+Ctrl+Left":       func(l *Layout, _ *link.Answer) { l.trade(-1, 0) },
	"Super+Ctrl+Right":      func(l *Layout, _ *link.Answer) { l.trade(1, 0) },
	"Super+Ctrl+Up":         func(l *Layout, _ *link.Answer) { l.trade(0, -1) },
	"Super+Ctrl+Down":       func(l *Layout, _ *link.Answer) { l.trade(0, 1) },
	"Super+t":               (*Layout).mode,
	"Super+Shift+t":         func(l *Layout, _ *link.Answer) { l.float() },
	"Super+r":               func(l *Layout, _ *link.Answer) { l.wider() },
	"Super+w":               func(l *Layout, _ *link.Answer) { l.toggleOverview() },
	"Super+Shift+w":         func(l *Layout, _ *link.Answer) { l.toggleDepth() },
	"Super+g":               func(l *Layout, _ *link.Answer) { l.join() },
	"Super+Shift+g":         func(l *Layout, _ *link.Answer) { l.leaveTabs() },
	"Super+bracketright":    func(l *Layout, _ *link.Answer) { l.flip(1) },
	"Super+bracketleft":     func(l *Layout, _ *link.Answer) { l.flip(-1) },
	"Super+p":               func(l *Layout, _ *link.Answer) { l.stick() },
	"Super+o":               func(l *Layout, _ *link.Answer) { l.keepAbove() },
	"Super+j":               func(l *Layout, _ *link.Answer) { l.joinStage() },
	"Super+Shift+j":         func(l *Layout, _ *link.Answer) { l.leaveStage() },
	"Super+grave":           (*Layout).dropDown,
	"Super+z":               func(l *Layout, _ *link.Answer) { l.back(&l.undone, &l.redone) },
	"Super+Shift+z":         func(l *Layout, _ *link.Answer) { l.back(&l.redone, &l.undone) },
	"Super+Alt+Left":        func(l *Layout, _ *link.Answer) { l.nudge(-1, 0, false) },
	"Super+Alt+Right":       func(l *Layout, _ *link.Answer) { l.nudge(1, 0, false) },
	"Super+Alt+Up":          func(l *Layout, _ *link.Answer) { l.nudge(0, -1, false) },
	"Super+Alt+Down":        func(l *Layout, _ *link.Answer) { l.nudge(0, 1, false) },
	"Super+Alt+Shift+Left":  func(l *Layout, _ *link.Answer) { l.nudge(-1, 0, true) },
	"Super+Alt+Shift+Right": func(l *Layout, _ *link.Answer) { l.nudge(1, 0, true) },
	"Super+Alt+Shift+Up":    func(l *Layout, _ *link.Answer) { l.nudge(0, -1, true) },
	"Super+Alt+Shift+Down":  func(l *Layout, _ *link.Answer) { l.nudge(0, 1, true) },
	"Super+Alt+equal":       func(_ *Layout, a *link.Answer) { a.Zoom = "in" },
	"Super+Alt+minus":       func(_ *Layout, a *link.Answer) { a.Zoom = "out" },
	"Super+Alt+0":           func(_ *Layout, a *link.Answer) { a.Zoom = "off" },
	"Super+Alt+s":           (*Layout).saveSet,
	"Super+Alt+r":           (*Layout).loadSet,
	"Super+Alt+p":           (*Layout).keepPrivate,
	"Super+Shift+Left":      func(l *Layout, _ *link.Answer) { l.carry(-1, 0) },
	"Super+Shift+Right":     func(l *Layout, _ *link.Answer) { l.carry(1, 0) },
	"Super+Shift+Up":        func(l *Layout, _ *link.Answer) { l.carry(0, -1) },
	"Super+Shift+Down":      func(l *Layout, _ *link.Answer) { l.carry(0, 1) },
	"Super+F11":             (*Layout).keyFullscreen,
	"Super+n":               func(l *Layout, _ *link.Answer) { l.empty() },
	"Super+equal":           func(l *Layout, _ *link.Answer) { l.empty() },
	"Super+minus":           func(l *Layout, _ *link.Answer) { l.leave() },
	"Super+Prior":           func(l *Layout, _ *link.Answer) { l.visit(l.space - 1) },
	"Super+Next":            func(l *Layout, _ *link.Answer) { l.visit(l.space + 1) },
}

// setKeys takes the shortcuts as Settings changed them. Ones the display let through are
// sound; should they not be, the desktop's own stand.
func (l *Layout) setKeys(k *link.Keys) {
	bound, own, err := Bound(k)
	if err != nil {
		bound, own, _ = Bound(nil)
	}
	l.bound, l.own = bound, own
}

// shortcuts are the keys the display gives here rather than to the app.
func (l *Layout) shortcuts() []string {
	if l.bound == nil {
		l.setKeys(nil)
	}
	var out []string
	for k := range l.bound {
		out = append(out, k)
	}
	for k := range l.own {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func (l *Layout) key(name string, a *link.Answer) {
	if strings.HasPrefix(name, "Swipe ") {
		l.swipe(name)
		return
	}
	if l.overview && (l.inOverview(name) || l.typed(name)) {
		return
	}
	if strings.HasPrefix(name, "Corner ") {
		l.corner(name)
		return
	}
	if command := l.own[name]; command != nil {
		a.Run = append(a.Run, command)
		return
	}
	was, ok := l.bound[name]
	if !ok {
		return // keys whose shortcut was moved elsewhere, or that are none
	}
	name = was // what it does is known by the keys it came with
	if p := programs[name]; p != nil {
		a.Run = append(a.Run, p)
		switch {
		case strings.HasSuffix(name, "Volume") || strings.HasSuffix(name, "AudioMute"):
			a.Shell = append(a.Shell, "show volume")
		case strings.Contains(name, "Brightness"):
			a.Shell = append(a.Shell, "show brightness")
		}
		return
	}
	if what := shell[name]; what != "" {
		a.Shell = append(a.Shell, what)
		return
	}
	if do := actions[name]; do != nil {
		do(l, a)
		return
	}
	i := strings.LastIndexByte(name, '+')
	n, err := strconv.Atoi(name[i+1:])
	if err != nil {
		return
	}
	to := (n + spaces - 1) % spaces // 1 is the first, 0 the last
	if strings.Contains(name, "Shift+") {
		l.send(to)
	} else {
		l.visit(to)
	}
}

func (l *Layout) keyClose(a *link.Answer) {
	if l.focus != 0 {
		a.Close = append(a.Close, l.focus)
	}
}

func (l *Layout) keyFullscreen(*link.Answer) {
	if w := l.windows[l.focus]; w != nil {
		w.Fullscreen = !w.Fullscreen
	}
}

// next goes through the windows of this workspace, the last used first.
func (l *Layout) next(step int) {
	if len(l.choice) == 0 {
		for _, id := range l.recent {
			if w := l.windows[id]; w.Space == l.space && (l.visible(w) || w.Minimized || l.waits(w)) {
				l.choice = append(l.choice, id)
			}
		}
		l.at = 0
		if len(l.choice) > 0 && l.choice[0] != l.focus {
			l.at = -step // nothing has the keyboard: begin with the first
		}
	}
	if n := len(l.choice); n > 0 {
		l.at = ((l.at+step)%n + n) % n
	}
}

// waits says whether a window is in a stage that is not in front.
func (l *Layout) waits(w *window) bool {
	r := l.root(w)
	g := l.windows[r.Group]
	return l.modes[w.Space] == "stages" && r.Stage != l.stage[w.Space] && (g == nil || g.Front == r.is.ID)
}

func (l *Layout) choose() {
	if l.at < len(l.choice) {
		l.activate(l.choice[l.at])
	}
	l.choice = nil
}

func (l *Layout) side(to int) {
	w := l.windows[l.focus]
	if w == nil || w.Fullscreen {
		return
	}
	if across := w.Side & (link.Left | link.Right); across != 0 && across != to && !w.Maximized {
		w.Side = 0 // from one side back to the middle
		return
	}
	w.Side, w.Maximized = w.Side&^(link.Left|link.Right)|to, false
}

func (l *Layout) up() {
	w := l.windows[l.focus]
	switch {
	case w == nil || w.Fullscreen:
	case w.Side&link.Bottom != 0:
		w.Side &^= link.Bottom
	case w.Side != 0 && w.Side&link.Top == 0:
		w.Side |= link.Top
	default:
		w.Side, w.Maximized = 0, true
	}
}

func (l *Layout) down() {
	w := l.windows[l.focus]
	switch {
	case w == nil || w.Fullscreen:
	case w.Maximized:
		w.Maximized = false
	case w.Side&link.Top != 0:
		w.Side &^= link.Top
	case w.Side != 0 && w.Side&link.Bottom == 0:
		w.Side |= link.Bottom
	default:
		l.minimize(w)
	}
}

// visit shows another workspace.
func (l *Layout) visit(to int) {
	if to < 0 || to >= spaces {
		return
	}
	l.space, l.choice, l.drag = to, nil, nil
	l.refocus()
}

// send puts the window with the keyboard on another workspace.
func (l *Layout) send(to int) {
	if w := l.windows[l.focus]; w != nil {
		l.sendWindow(w, to)
	}
}

// sendWindow moves a window, with the windows it belongs to and those that belong to it,
// to another workspace, from 0.
func (l *Layout) sendWindow(w *window, to int) {
	l.drag = nil
	for l.windows[w.is.Parent] != nil {
		w = l.windows[w.is.Parent]
	}
	family := map[uint32]bool{w.is.ID: true}
	w.Space = to
	for grown := true; grown; {
		grown = false
		for id, o := range l.windows {
			if !family[id] && family[o.is.Parent] {
				o.Space, family[id], grown = to, true, true
			}
		}
	}
	l.refocus()
}

func (l *Layout) used(space int) bool {
	for _, w := range l.windows {
		if w.Space == space {
			return true
		}
	}
	return false
}

// empty shows the first workspace without windows.
func (l *Layout) empty() {
	for i := range spaces {
		if !l.used(i) {
			l.visit(i)
			return
		}
	}
}

// leave goes from an empty workspace to the nearest one with windows.
func (l *Layout) leave() {
	if l.used(l.space) {
		return
	}
	for d := 1; d < spaces; d++ {
		for _, i := range []int{l.space - d, l.space + d} {
			if i >= 0 && i < spaces && l.used(i) {
				l.visit(i)
				return
			}
		}
	}
}

// swipe is three fingers or more on a touchpad: the fingers move the workspaces as a
// hand would, and up brings the overview, down takes it away.
func (l *Layout) swipe(name string) {
	switch name {
	case "Swipe left":
		l.visit(l.space + 1)
	case "Swipe right":
		l.visit(l.space - 1)
	case "Swipe up":
		if !l.overview {
			l.toggleOverview()
		}
	case "Swipe down":
		if l.overview {
			l.toggleOverview()
		}
	}
}
