// Package applet is how a part of the panel that is not the shell's own talks with it:
// the applet describes, the shell draws. An applet is a program; it writes on its
// standard output one line of JSON each time what it shows changes (a Look), and reads
// on its standard input one line of JSON each time the person does something to it
// (an Event). It draws nothing and needs no display: the shell draws its mark, words
// and menu in the look of the desktop, as it draws its own parts.
//
// An applet is installed with a file in an applets folder (Folders), NAME.json:
//
//	{"title": "Weather", "about": "The weather where you are",
//	 "command": ["weather-applet"], "sandbox": "weather", "place": "end"}
//
// With "sandbox", the shell starts it in that sandbox (system-sandbox run), with the
// access the sandbox was given at install; App Katalog installs and signs them. Settings
// turns each one on or off (Prefs).
package applet

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Look is what an applet shows on the panel.
type Look struct {
	// Mark is a mark of the look's own set, by name ("bell", "cloud", "battery").
	Mark string `json:"mark,omitempty"`
	// Icon is an icon of the icon theme, by name, for when no mark fits.
	Icon string `json:"icon,omitempty"`
	Text string `json:"text,omitempty"`
	Tip  string `json:"tip,omitempty"`
	// Alert draws it to catch the eye; Faded, as something not in use.
	Alert bool `json:"alert,omitempty"`
	Faded bool `json:"faded,omitempty"`
	// Hidden takes it off the panel until a Look says otherwise.
	Hidden bool `json:"hidden,omitempty"`
	// Menu opens on a right click, and on a click when the applet takes no clicks.
	Menu []Line `json:"menu,omitempty"`
	// Clicks says the applet does something on a click (Event "click").
	Clicks bool `json:"clicks,omitempty"`
	// Card is what it shows as a widget, on the board (Super+B): larger than on the
	// panel. Without one, the board shows its mark and words.
	Card *Card `json:"card,omitempty"`
}

// Card is an applet's widget.
type Card struct {
	Title string   `json:"title,omitempty"`
	Big   string   `json:"big,omitempty"`   // in large letters: "12°", "64%"
	Lines []string `json:"lines,omitempty"` // up to 8 lines under it
}

// Line is one line of an applet's menu.
type Line struct {
	ID        string `json:"id,omitempty"`
	Text      string `json:"text,omitempty"`
	Mark      string `json:"mark,omitempty"`
	Checked   bool   `json:"checked,omitempty"`
	Disabled  bool   `json:"disabled,omitempty"`
	Separator bool   `json:"separator,omitempty"`
}

// Event is what the person did to an applet.
type Event struct {
	// Do is "click", "middle", "wheel" or "menu".
	Do string `json:"do"`
	// Up is the wheel's way; ID the menu line chosen.
	Up bool   `json:"up,omitempty"`
	ID string `json:"id,omitempty"`
}

// Manifest is an applet's file in an applets folder.
type Manifest struct {
	Name    string   `json:"-"` // the file's name, without .json
	Title   string   `json:"title"`
	About   string   `json:"about,omitempty"`
	Command []string `json:"command"`
	Sandbox string   `json:"sandbox,omitempty"`
	// Place is where on the panel: "start", "middle" or "end", the default.
	Place string `json:"place,omitempty"`
}

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// Check says what is wrong with a manifest.
func (m Manifest) Check() error {
	switch {
	case !validName.MatchString(m.Name):
		return errors.New("an applet's name has lowercase letters, digits, '.', '_' and '-'")
	case strings.TrimSpace(m.Title) == "":
		return errors.New("an applet has a title")
	case len(m.Command) == 0 || m.Command[0] == "":
		return errors.New("an applet has a command")
	case m.Sandbox != "" && !validName.MatchString(m.Sandbox):
		return errors.New("a sandbox's name has lowercase letters, digits, '.', '_' and '-'")
	case !slices.Contains([]string{"", "start", "middle", "end"}, m.Place):
		return errors.New(`an applet's place is "start", "middle" or "end"`)
	}
	return nil
}

// Start is the command that starts it, in its sandbox if it has one.
func (m Manifest) Start() []string {
	if m.Sandbox == "" {
		return m.Command
	}
	return append([]string{"system-sandbox", "run", m.Sandbox}, m.Command...)
}

// Folders are where applets are installed, the person's own first.
func Folders() []string {
	home := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(home) {
		home = filepath.Join(os.Getenv("HOME"), ".local/share")
	}
	out := []string{filepath.Join(home, "clinux/applets")}
	dirs := os.Getenv("XDG_DATA_DIRS")
	if dirs == "" {
		dirs = "/usr/local/share:/usr/share"
	}
	for _, d := range filepath.SplitList(dirs) {
		if filepath.IsAbs(d) {
			out = append(out, filepath.Join(d, "clinux/applets"))
		}
	}
	return out
}

// Installed reads the applets in folders; one in an earlier folder hides one of the
// same name in a later one. Those that can not be read are left out, with why.
func Installed(folders []string) (found []Manifest, wrong map[string]error) {
	wrong = map[string]error{}
	seen := map[string]bool{}
	for _, dir := range folders {
		files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		slices.Sort(files)
		for _, f := range files {
			name := strings.TrimSuffix(filepath.Base(f), ".json")
			if seen[name] {
				continue
			}
			seen[name] = true
			var m Manifest
			data, err := os.ReadFile(f)
			if err == nil {
				err = json.Unmarshal(data, &m)
			}
			m.Name = name
			if err == nil {
				err = m.Check()
			}
			if err != nil {
				wrong[f] = err
				continue
			}
			found = append(found, m)
		}
	}
	return found, wrong
}

// Prefs are the applets the person turned on, in their order. Settings writes them.
type Prefs struct {
	On []string `json:"on"`
}

// PrefsFile is where they are kept.
func PrefsFile() string {
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		config = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(config, "clinux", "applets.json")
}

// Read reads looks from an applet until it ends, and gives each one to show. A line
// that is not a Look is left out; a line longer than 64 KiB ends it.
func Read(r io.Reader, show func(Look)) error {
	in := bufio.NewScanner(r)
	in.Buffer(make([]byte, 4096), 64<<10)
	for in.Scan() {
		var l Look
		if json.Unmarshal(in.Bytes(), &l) == nil {
			if len(l.Menu) > 50 {
				l.Menu = l.Menu[:50]
			}
			if l.Card != nil && len(l.Card.Lines) > 8 {
				l.Card.Lines = l.Card.Lines[:8]
			}
			show(l)
		}
	}
	return in.Err()
}

// Serve is the other end, for an applet written in Go: it writes each look from looks,
// and passes each event on to do, until looks is closed.
func Serve(in io.Reader, out io.Writer, looks <-chan Look, do func(Event)) error {
	go func() {
		events := bufio.NewScanner(in)
		for events.Scan() {
			var e Event
			if json.Unmarshal(events.Bytes(), &e) == nil {
				do(e)
			}
		}
	}()
	w := json.NewEncoder(out)
	for l := range looks {
		if err := w.Encode(l); err != nil {
			return err
		}
	}
	return nil
}
