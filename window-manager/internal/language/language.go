// Package language knows what can be typed in on this machine: the layouts of keyboards,
// and the methods of Fcitx, the input method, for languages that have more letters than a
// keyboard has keys.
package language

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Language is one that can be chosen: a layout such as "us" or "us:dvorak", or a method
// such as "method:pinyin".
type Language struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const prefix = "method:"

// Method is the name that Fcitx has for a language, "" for a layout.
func Method(id string) string {
	name, ok := strings.CutPrefix(id, prefix)
	if !ok {
		return ""
	}
	return name
}

// Valid says whether an id has the form of one. Ids go into files and to other programs.
func Valid(id string) bool {
	return id != "" && len(id) < 100 && strings.IndexFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_-:.", r))
	}) < 0
}

// Machine is the keyboard of the machine, as /etc/vconsole.conf has it for desktops.
type Machine struct {
	Model, Options string
	Layouts        []string // the usual one is the first
}

func (m Machine) String() string {
	return strings.Join(m.Layouts, ",")
}

// ReadMachine reads the file. Without one it is an American keyboard.
func ReadMachine(path string) Machine {
	is := map[string]string{}
	if f, err := os.Open(path); err == nil {
		defer f.Close()
		for lines := bufio.NewScanner(f); lines.Scan(); {
			if name, value, ok := strings.Cut(strings.TrimSpace(lines.Text()), "="); ok {
				is[name] = strings.Trim(value, `"'`)
			}
		}
	}
	m := Machine{Model: is["XKBMODEL"], Options: is["XKBOPTIONS"]}
	variants := strings.Split(is["XKBVARIANT"], ",")
	for i, l := range strings.Split(is["XKBLAYOUT"], ",") {
		if i < len(variants) && variants[i] != "" {
			l += ":" + variants[i]
		}
		if Valid(l) {
			m.Layouts = append(m.Layouts, l)
		}
	}
	if len(m.Layouts) == 0 {
		m.Layouts = []string{"us"}
	}
	return m
}

// Where the lists are.
var (
	Rules   = "/usr/share/X11/xkb/rules/evdev.lst"
	Methods = []string{"/usr/share/fcitx5/inputmethod", "/usr/local/share/fcitx5/inputmethod"}
)

// All are the languages there are: first the methods, then the layouts by name.
func All() []Language {
	var methods, layouts []Language
	for _, folder := range Methods {
		files, _ := filepath.Glob(filepath.Join(folder, "*.conf"))
		for _, path := range files {
			if l, ok := method(path); ok && !slices.ContainsFunc(methods, func(o Language) bool { return o.ID == l.ID }) {
				methods = append(methods, l)
			}
		}
	}
	if f, err := os.Open(Rules); err == nil {
		defer f.Close()
		part := ""
		for lines := bufio.NewScanner(f); lines.Scan(); {
			line := lines.Text()
			if name, ok := strings.CutPrefix(line, "! "); ok {
				part = name
				continue
			}
			id, name, _ := strings.Cut(strings.TrimSpace(line), " ")
			name = strings.TrimSpace(name)
			switch {
			case id == "" || id == "custom":
				continue
			case part == "variant": // "dvorak  us: English (Dvorak)"
				of, title, ok := strings.Cut(name, ": ")
				if !ok {
					continue
				}
				id, name = of+":"+id, title
			case part != "layout":
				continue
			}
			if Valid(id) {
				layouts = append(layouts, Language{id, name})
			}
		}
	}
	for _, list := range [][]Language{methods, layouts} {
		slices.SortStableFunc(list, func(a, b Language) int { return strings.Compare(a.Name, b.Name) })
	}
	return append(methods, layouts...)
}

func method(path string) (Language, bool) {
	text, err := os.ReadFile(path)
	if err != nil {
		return Language{}, false
	}
	l := Language{ID: prefix + strings.TrimSuffix(filepath.Base(path), ".conf")}
	code := ""
	for line := range strings.Lines(string(text)) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch name {
		case "Name":
			l.Name = value
		case "LangCode":
			code = value
		}
	}
	if l.Name == "" || !Valid(l.ID) {
		return l, false
	}
	// The method's name alone, such as Pinyin, says little to some.
	names := map[string]string{"zh": "Chinese", "ja": "Japanese", "ko": "Korean", "vi": "Vietnamese", "th": "Thai", "bn": "Bengali", "hi": "Hindi", "ta": "Tamil", "am": "Amharic", "si": "Sinhala"}
	if name := names[strings.SplitN(code, "_", 2)[0]]; name != "" && !strings.Contains(l.Name, name) {
		l.Name = name + " (" + l.Name + ")"
	}
	return l, true
}

// Profile writes Fcitx's settings into a folder of their own. Fcitx knows the methods;
// choosing among them is the display's work.
func Profile(folder string, methods []string) error {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	// Methods follow the layout that the display has; the first entry stands for none.
	var b strings.Builder
	b.WriteString("[Groups/0]\nName=Default\nDefault Layout=us\nDefaultIM=" + methods[0] + "\n\n[Groups/0/Items/0]\nName=keyboard-us\nLayout=\n\n")
	for i, m := range methods {
		fmt.Fprintf(&b, "[Groups/0/Items/%d]\nName=%s\nLayout=\n\n", i+1, m)
	}
	b.WriteString("[GroupOrder]\n0=Default\n")
	// Its own keys for switching would take Ctrl+Space and others from apps.
	config := "[Hotkey]\nTriggerKeys=\nAltTriggerKeys=\nEnumerateForwardKeys=\nEnumerateBackwardKeys=\nEnumerateGroupForwardKeys=\nEnumerateGroupBackwardKeys=\nActivateKeys=\nDeactivateKeys=\n\n" +
		"[Behavior]\nActiveByDefault=True\nresetStateWhenFocusIn=No\nShareInputState=All\nShowInputMethodInformation=False\nshowInputMethodInformationWhenFocusIn=False\n"
	for name, text := range map[string]string{"profile": b.String(), "config": config} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
			return err
		}
	}
	return nil
}
