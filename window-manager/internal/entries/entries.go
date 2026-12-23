// Package entries finds the installed apps, how they are started, and their pictures.
package entries

import (
	"github.com/codemodify/clinux/window-manager/internal/talk"

	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Desktop is the name that apps say they are for, or not for.
const Desktop = "clinux"

type App struct {
	ID       string // "org.mozilla.firefox"
	Name     string
	Generic  string // "Web Browser"
	Comment  string
	Keywords []string
	Icon     string
	Class    string // what its windows call themselves, if that is not the ID
	Exec     []string
	Folder   string // to start it in
	Terminal bool
	// NewWindow opens one more window of an app that keeps one window of its own, from
	// its "new-window" action; or nothing.
	NewWindow []string
	// Actions are the other things it offers to do from its picture: "New private window".
	Actions []Action
	// line and file are its Exec line and its desktop file, to open files with it.
	line, file string
}

// Action is one of an app's actions, as its desktop file has them.
type Action struct {
	Name string
	Exec []string
}

// Apps are the apps to offer, by name. The first folder that has an app wins.
func Apps() []App {
	var apps []App
	seen := map[string]bool{}
	for _, id := range hidden() {
		seen[id] = true
	}
	for _, dir := range dataDirs() {
		root := filepath.Join(dir, "applications")
		filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.HasSuffix(path, ".desktop") {
				return nil
			}
			name, _ := filepath.Rel(root, path)
			id := strings.TrimSuffix(strings.ReplaceAll(name, "/", "-"), ".desktop")
			if seen[id] {
				return nil
			}
			seen[id] = true
			if a, ok := read(path); ok {
				a.ID = id
				apps = append(apps, a)
			}
			return nil
		})
	}
	slices.SortFunc(apps, func(a, b App) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return apps
}

func dataDirs() []string {
	home := os.Getenv("XDG_DATA_HOME")
	if home == "" {
		home = filepath.Join(os.Getenv("HOME"), ".local/share")
	}
	dirs := os.Getenv("XDG_DATA_DIRS")
	if dirs == "" {
		dirs = "/usr/local/share:/usr/share"
	}
	return append([]string{home}, filepath.SplitList(dirs)...)
}

// hidden are the apps the desktop does not offer, as each folder's
// clinux/hidden-apps lists them, a desktop file's name (without .desktop) a line:
// what is done elsewhere, such as the printing service's web page, done in Settings.
func hidden() []string {
	var ids []string
	for _, dir := range dataDirs() {
		data, err := os.ReadFile(filepath.Join(dir, Desktop, "hidden-apps"))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
				ids = append(ids, strings.TrimSuffix(line, ".desktop"))
			}
		}
	}
	return ids
}

// fieldsOf reads the [Desktop Entry] group of a desktop file.
func fieldsOf(path string) (map[string]string, bool) { return groupOf(path, "Desktop Entry") }

// groupOf reads one group of a desktop file.
func groupOf(path, group string) (map[string]string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	fields, in := map[string]string{}, false
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if strings.HasPrefix(line, "[") {
			in = line == "["+group+"]"
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && in && !strings.HasPrefix(line, "#") {
			fields[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return fields, true
}

// read reads a desktop file. It says no to what is not to be offered.
func read(path string) (App, bool) {
	fields, ok := fieldsOf(path)
	if !ok {
		return App{}, false
	}
	is := func(k string) bool { return fields[k] == "true" }
	lists := func(k string) bool {
		return slices.Contains(strings.Split(fields[k], ";"), Desktop)
	}
	if fields["Type"] != "Application" || is("NoDisplay") || is("Hidden") ||
		fields["OnlyShowIn"] != "" && !lists("OnlyShowIn") || lists("NotShowIn") {
		return App{}, false
	}
	if try := fields["TryExec"]; try != "" {
		if _, err := exec.LookPath(try); err != nil {
			return App{}, false
		}
	}
	a := App{Name: local(fields, "Name"), Generic: local(fields, "GenericName"), Comment: local(fields, "Comment"),
		Icon: fields["Icon"], Class: fields["StartupWMClass"], Folder: fields["Path"], Terminal: is("Terminal")}
	for _, k := range strings.Split(local(fields, "Keywords"), ";") {
		if k != "" {
			a.Keywords = append(a.Keywords, k)
		}
	}
	a.Exec = command(text(fields["Exec"]), a, path, nil)
	a.line, a.file = text(fields["Exec"]), path
	for _, id := range strings.Split(fields["Actions"], ";") {
		action, ok := groupOf(path, "Desktop Action "+id)
		if id == "" || !ok {
			continue
		}
		exec := command(text(action["Exec"]), a, path, nil)
		switch name := local(action, "Name"); {
		case len(exec) == 0:
		case id == "new-window":
			a.NewWindow = exec
		case name != "" && len(a.Actions) < 10:
			a.Actions = append(a.Actions, Action{Name: name, Exec: exec})
		}
	}
	return a, a.Name != "" && len(a.Exec) > 0
}

// local is a field in the language of the person.
func local(fields map[string]string, key string) string {
	lang := ""
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if lang = os.Getenv(name); lang != "" {
			break
		}
	}
	lang, _, _ = strings.Cut(lang, ".")
	short, _, _ := strings.Cut(lang, "_")
	for _, l := range []string{lang, short} {
		if v := fields[key+"["+l+"]"]; v != "" {
			return text(v)
		}
	}
	return text(fields[key])
}

func text(s string) string {
	return strings.NewReplacer(`\s`, " ", `\n`, "\n", `\t`, "\t", `\r`, "", `\\`, `\`).Replace(s)
}

// command splits a command line into words, and fills in its fields: what to open
// where it says, or nothing.
func command(line string, a App, path string, open []string) []string {
	var words []string
	var word strings.Builder
	quoted, any := false, false
	end := func() {
		if any {
			words = append(words, word.String())
		}
		word.Reset()
		any = false
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '"':
			quoted, any = !quoted, true
		case c == '\\' && quoted && i+1 < len(line):
			i++
			word.WriteByte(line[i])
		case c == ' ' && !quoted:
			end()
		case c == '%' && i+1 < len(line):
			i++
			switch line[i] {
			case '%':
				word.WriteByte('%')
				any = true
			case 'c':
				word.WriteString(a.Name)
				any = true
			case 'k':
				word.WriteString(path)
				any = true
			case 'i':
				if a.Icon != "" && !any {
					words = append(words, "--icon", a.Icon)
				}
			case 'f', 'u':
				if len(open) > 0 {
					word.WriteString(open[0])
					any = true
				}
			case 'F', 'U':
				if len(open) > 0 && !any {
					words = append(words, open...)
				}
			} // the rest are no longer in use
		default:
			word.WriteByte(c)
			any = true
		}
	}
	end()
	return words
}

// Command starts the app.
func (a App) Command() []string { return a.with(a.Exec) }

// NewWindowCommand opens one more window of the app: its "new-window" action, or
// starting it again.
func (a App) NewWindowCommand() []string {
	if len(a.NewWindow) > 0 {
		return a.with(a.NewWindow)
	}
	return a.Command()
}

// ActionCommand does one of its actions.
func (a App) ActionCommand(x Action) []string { return a.with(x.Exec) }

// OpenCommand opens files with the app: filled in where its command says, or added at
// its end when it does not say.
func (a App) OpenCommand(paths []string) []string {
	if a.line == "" {
		return a.with(append(slices.Clone(a.Exec), paths...))
	}
	c := command(a.line, a, a.file, paths)
	if !hasOpenField(a.line) {
		c = append(c, paths...)
	}
	return a.with(c)
}

func (a App) with(c []string) []string {
	if a.Folder != "" {
		c = append([]string{"env", "-C", a.Folder}, c...)
	}
	if a.Terminal { // first: the desktop fills in the terminal (talk.Expand)
		c = append([]string{talk.Terminal, "--title", a.Name}, c...)
	}
	return c
}

// Of is the app that a window belongs to, by what the window calls its app; or nil.
func Of(apps []App, window string) *App {
	if window == "" {
		return nil
	}
	last := func(s string) string { return s[strings.LastIndexByte(s, '.')+1:] }
	for _, same := range []func(a *App) bool{
		func(a *App) bool { return a.ID == window },
		func(a *App) bool { return strings.EqualFold(a.ID, window) || strings.EqualFold(a.Class, window) },
		func(a *App) bool { return strings.EqualFold(last(a.ID), last(window)) },
		func(a *App) bool { return strings.EqualFold(filepath.Base(a.Exec[0]), window) },
		// An app from a store or a sandbox has a longer name that ends in the window's:
		// appkatalog-codemodify.net-office-calculator for office-calculator.
		func(a *App) bool { return endsIn(a.Class, window) || endsIn(a.ID, window) },
	} {
		for i := range apps {
			if same(&apps[i]) {
				return &apps[i]
			}
		}
	}
	return nil
}

// endsIn says whether name ends in window, after a dash or a dot.
func endsIn(name, window string) bool {
	name, window = strings.ToLower(name), strings.ToLower(window)
	return strings.HasSuffix(name, "-"+window) || strings.HasSuffix(name, "."+window)
}

// Find are the apps that fit what was typed, the best first. used says how often each
// was started.
func Find(apps []App, typed string, used map[string]int) []App {
	words := strings.Fields(strings.ToLower(typed))
	type hit struct {
		app  App
		rank int
	}
	var hits []hit
	for _, a := range apps {
		total := 0
		for _, w := range words {
			r := rank(&a, w)
			if r == 0 {
				total = -1
				break
			}
			total += r
		}
		if total >= 0 {
			hits = append(hits, hit{a, total*100 + min(used[a.ID], 99)})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return b.rank - a.rank })
	out := make([]App, len(hits))
	for i, h := range hits {
		out[i] = h.app
	}
	return out
}

// rank says how well an app fits a word; 0 is not at all.
func rank(a *App, word string) int {
	name := strings.ToLower(a.Name)
	starts := func(s string) bool {
		return slices.ContainsFunc(strings.Fields(strings.ToLower(s)), func(w string) bool { return strings.HasPrefix(w, word) })
	}
	switch {
	case strings.HasPrefix(name, word):
		return 8
	case starts(a.Name):
		return 7
	case strings.Contains(name, word):
		return 5
	case starts(a.Generic), strings.HasPrefix(strings.ToLower(filepath.Base(a.Exec[0])), word):
		return 4
	case slices.ContainsFunc(a.Keywords, starts):
		return 3
	case starts(a.Comment):
		return 2
	}
	return 0
}
