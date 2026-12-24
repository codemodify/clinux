package layout

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/codemodify/clinux/window-manager/internal/link"
)

// Binding is one of the desktop's shortcuts, as Settings shows it.
type Binding struct {
	// Name is the keys it came with, by which it is known even when it has others now.
	Name  string `json:"name"`
	Title string `json:"title"`
	Group string `json:"group"`
	// Keys are those that do it now, separated by ", "; "" for none.
	Keys string `json:"keys"`
}

// about says what each shortcut does, in the groups Settings and the shell's list show.
var about = []struct{ name, title, group string }{
	{"Super", "Find and start an app", "Apps"},
	{"Super+space", "Find and start an app, where one language is typed", "Apps"},
	{"Super+d", "Find and start an app, as well", "Apps"},
	{"Super+Return", "Terminal", "Apps"},
	{"Super+e", "Files", "Apps"},
	{"Super+f", "Web browser", "Apps"},
	{"Super+comma", "Settings", "Apps"},
	{"Super+grave", "The terminal that drops down", "Apps"},
	{"Super+period", "Emoji", "Apps"},
	{"Super+b", "Widgets, in a sheet at the side", "This machine"},
	{"Super+Alt+v", "Sound, in a small card", "This machine"},
	{"Super+Alt+d", "The dock, to walk with the arrow keys", "Apps"},
	{"Super+Alt+n", "The network, in a small card", "This machine"},
	{"Super+Alt+b", "Power and brightness, in a small card", "This machine"},

	{"Alt+Tab", "The window used before", "Windows"},
	{"Alt+Shift+Tab", "The window used before, the other way", "Windows"},
	{"Super+Tab", "The next window", "Windows"},
	{"Super+Shift+Tab", "The window before", "Windows"},
	{"Super+q", "Close", "Windows"},
	{"Alt+F4", "Close, as well", "Windows"},
	{"Super+Left", "The left half of the screen", "Windows"},
	{"Super+Right", "The right half of the screen", "Windows"},
	{"Super+Up", "As large as it gets", "Windows"},
	{"Super+Down", "Back from as large as it gets", "Windows"},
	{"Super+F11", "Without anything else", "Windows"},
	{"Super+Alt+Left", "Move the window left", "Windows"},
	{"Super+Alt+Right", "Move the window right", "Windows"},
	{"Super+Alt+Up", "Move the window up", "Windows"},
	{"Super+Alt+Down", "Move the window down", "Windows"},
	{"Super+Alt+Shift+Left", "Narrower", "Windows"},
	{"Super+Alt+Shift+Right", "Wider", "Windows"},
	{"Super+Alt+Shift+Up", "Shorter", "Windows"},
	{"Super+Alt+Shift+Down", "Taller", "Windows"},
	{"Super+Shift+Left", "To the screen on the left", "Windows"},
	{"Super+Shift+Right", "To the screen on the right", "Windows"},
	{"Super+Shift+Up", "To the screen above", "Windows"},
	{"Super+Shift+Down", "To the screen below", "Windows"},
	{"Super+p", "On every workspace", "Windows"},
	{"Super+o", "Above the others", "Windows"},
	{"Super+Alt+p", "Private when the screen is shared", "Windows"},

	{"Super+t", "Stacked, tiled, strip or stages", "Arranging"},
	{"Super+Shift+t", "Out of the tiles, and back", "Arranging"},
	{"Super+r", "Wider or narrower tile", "Arranging"},
	{"Super+w", "All windows side by side", "Arranging"},
	{"Super+Shift+w", "One behind the other", "Arranging"},
	{"Super+Ctrl+Left", "Change places with the window on the left", "Arranging"},
	{"Super+Ctrl+Right", "Change places with the window on the right", "Arranging"},
	{"Super+Ctrl+Up", "Change places with the window above", "Arranging"},
	{"Super+Ctrl+Down", "Change places with the window below", "Arranging"},
	{"Super+g", "A tab of the window before", "Arranging"},
	{"Super+Shift+g", "Out of the tabs", "Arranging"},
	{"Super+bracketleft", "The tab before", "Arranging"},
	{"Super+bracketright", "The tab after", "Arranging"},
	{"Super+j", "Into the stage before", "Arranging"},
	{"Super+Shift+j", "A stage of its own", "Arranging"},
	{"Super+z", "Undo", "Arranging"},
	{"Super+Shift+z", "Again what was undone", "Arranging"},
	{"Super+Alt+s", "Save how this workspace is arranged", "Arranging"},
	{"Super+Alt+r", "Put this workspace back as saved", "Arranging"},

	{"Super+n", "An empty workspace", "Workspaces"},
	{"Super+equal", "An empty workspace, as well", "Workspaces"},
	{"Super+minus", "Leave this workspace", "Workspaces"},
	{"Super+Prior", "The workspace before", "Workspaces"},
	{"Super+Next", "The workspace after", "Workspaces"},

	{"Super+a", "Quick settings", "This machine"},
	{"Super+v", "What was copied", "This machine"},
	{"Super+slash", "The list of shortcuts", "This machine"},
	{"Super+Escape", "Sleep, restart, shut down", "This machine"},
	{"Super+l", "Lock", "This machine"},
	{"Super+Alt+equal", "Zoom in", "This machine"},
	{"Super+Alt+minus", "Zoom out", "This machine"},
	{"Super+Alt+0", "Zoom off", "This machine"},

	{"Print", "A picture of the screen", "Pictures"},
	{"Shift+Print", "A picture of a part of it", "Pictures"},
	{"Alt+Print", "A picture of the window", "Pictures"},
	{"Ctrl+Print", "Record the screen; again: stop", "Pictures"},

	{"XF86AudioRaiseVolume", "Louder", "Sound and light"},
	{"XF86AudioLowerVolume", "Quieter", "Sound and light"},
	{"XF86AudioMute", "Sound off, and on", "Sound and light"},
	{"XF86AudioMicMute", "Microphone off, and on", "Sound and light"},
	{"XF86MonBrightnessUp", "Brighter", "Sound and light"},
	{"XF86MonBrightnessDown", "Darker", "Sound and light"},
}

func init() {
	for i := 1; i <= 9; i++ {
		n := strconv.Itoa(i)
		shell["Super+Alt+"+n] = "panel app " + n
		about = append(about, struct{ name, title, group string }{"Super+Alt+" + n, "The panel's app " + n + ": start it, or go to its window", "Apps"})
	}
	for i := 1; i <= spaces; i++ {
		n := strconv.Itoa(i % spaces)
		about = append(about, struct{ name, title, group string }{"Super+" + n, "Workspace " + strconv.Itoa(i), "Workspaces"},
			struct{ name, title, group string }{"Super+Shift+" + n, "The window to workspace " + strconv.Itoa(i), "Workspaces"})
	}
}

// Catalog is every shortcut, with the keys that do it given what was changed.
func Catalog(k *link.Keys) []Binding {
	out := make([]Binding, 0, len(about))
	for _, a := range about {
		keys := a.name
		if k != nil {
			if now, changed := k.Changed[a.name]; changed {
				keys = now
			}
		}
		out = append(out, Binding{Name: a.name, Title: a.title, Group: a.group, Keys: keys})
	}
	return out
}

// modifiers are the keys held for a shortcut, in the order its name has them.
var modifiers = []string{"Super", "Ctrl", "Alt", "Shift"}

// aliases are names people write for keys, and the names the desktop has for them.
var aliases = map[string]string{
	"win": "Super", "windows": "Super", "meta": "Super", "logo": "Super", "cmd": "Super", "command": "Super", "super": "Super",
	"control": "Ctrl", "ctrl": "Ctrl", "alt": "Alt", "option": "Alt", "shift": "Shift",
	"enter": "Return", "return": "Return", "esc": "Escape", "escape": "Escape", "space": "space", "spacebar": "space",
	"tab": "Tab", "backspace": "BackSpace", "delete": "Delete", "del": "Delete", "insert": "Insert", "home": "Home", "end": "End",
	"pageup": "Prior", "page up": "Prior", "pgup": "Prior", "prior": "Prior", "pagedown": "Next", "page down": "Next", "pgdn": "Next", "next": "Next",
	"left": "Left", "right": "Right", "up": "Up", "down": "Down", "print": "Print", "printscreen": "Print", "prtsc": "Print",
	",": "comma", ".": "period", "/": "slash", "\\": "backslash", ";": "semicolon", "'": "apostrophe", "`": "grave",
	"[": "bracketleft", "]": "bracketright", "=": "equal", "-": "minus",
	"comma": "comma", "period": "period", "slash": "slash", "backslash": "backslash", "semicolon": "semicolon", "apostrophe": "apostrophe",
	"grave": "grave", "bracketleft": "bracketleft", "bracketright": "bracketright", "equal": "equal", "minus": "minus",
}

// Normalize writes keys as the desktop names them: "win + E" is Super+e. ok is false for
// what is not a shortcut.
func Normalize(keys string) (string, bool) {
	parts := strings.Split(keys, "+")
	held := map[string]bool{}
	key := ""
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" && i == len(parts)-1 && i > 0 { // "Ctrl++" is not ours to read
			return "", false
		}
		name, known := aliases[strings.ToLower(p)]
		if slices.Contains(modifiers, name) {
			if i == len(parts)-1 && len(parts) > 1 {
				return "", false // a key held alone at the end: Ctrl+Shift
			}
			held[name] = true
			if len(parts) == 1 {
				key = name // Super alone opens the launcher
			}
			continue
		}
		if i != len(parts)-1 || p == "" {
			return "", false
		}
		switch {
		case known:
			key = name
		case len([]rune(p)) == 1:
			key = strings.ToLower(p)
		case len(p) >= 2 && (p[0] == 'F' || p[0] == 'f') && func() bool { n, err := strconv.Atoi(p[1:]); return err == nil && n >= 1 && n <= 24 }():
			key = "F" + p[1:]
		case strings.HasPrefix(p, "XF86"):
			key = p
		default:
			return "", false
		}
	}
	if key == "" {
		return "", false
	}
	var out []string
	for _, m := range modifiers {
		if held[m] && m != key {
			out = append(out, m)
		}
	}
	return strings.Join(append(out, key), "+"), true
}

// Bound is what each set of keys does given what was changed: the name of a shortcut
// or a command of the person's own. It refuses keys that are not a shortcut, and two
// things on the same keys, saying which.
func Bound(k *link.Keys) (names map[string]string, own map[string][]string, err error) {
	names, own = map[string]string{}, map[string][]string{}
	titles := map[string]string{}
	take := func(keys, title string) (string, error) {
		n, ok := Normalize(keys)
		if !ok {
			return "", fmt.Errorf("%q is not a shortcut, as Super+E or Ctrl+Alt+T are", keys)
		}
		if other, taken := titles[n]; taken {
			return "", fmt.Errorf("%s is %s already, and would be %s too; give one of them other keys", n, other, title)
		}
		titles[n] = title
		return n, nil
	}
	if k != nil {
		for name := range k.Changed {
			if !slices.ContainsFunc(about, func(a struct{ name, title, group string }) bool { return a.name == name }) {
				return nil, nil, fmt.Errorf("there is no shortcut %q", name)
			}
		}
	}
	for _, b := range Catalog(k) {
		for _, keys := range strings.Split(b.Keys, ",") {
			if keys = strings.TrimSpace(keys); keys == "" {
				continue
			}
			n, err := take(keys, b.Title)
			if err != nil {
				return nil, nil, err
			}
			names[n] = b.Name
		}
	}
	if k != nil {
		for _, o := range k.Own {
			if len(o.Command) == 0 || strings.TrimSpace(o.Title) == "" {
				return nil, nil, fmt.Errorf("a shortcut of your own needs a name and a command")
			}
			n, err := take(o.Keys, o.Title)
			if err != nil {
				return nil, nil, err
			}
			own[n] = o.Command
		}
	}
	return names, own, nil
}
