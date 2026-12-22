package entries

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// What opens what, as freedesktop.org's specifications say: a file's type from the
// shared MIME database's patterns, and the app for a type from the mimeapps.list
// files and the types apps say they open. Standard library only.

// Folder is the type of a folder.
const Folder = "inode/directory"

// Type is the MIME type of the file at path: a folder's, by its name's patterns, or
// by a look at its start, text or not.
func Type(path string) string {
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		return Folder
	}
	if t := byName(filepath.Base(path)); t != "" {
		return t
	}
	f, err := os.Open(path)
	if err != nil {
		return "application/octet-stream"
	}
	defer f.Close()
	start := make([]byte, 512)
	n, _ := f.Read(start)
	start = start[:n]
	if n == 0 || !bytes.ContainsRune(start, 0) && validStart(start) {
		return "text/plain"
	}
	return "application/octet-stream"
}

// validStart is whether b is UTF-8, but for a character cut at its end.
func validStart(b []byte) bool {
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		if r == utf8.RuneError && size == 1 {
			return len(b) < utf8.UTFMax && !utf8.FullRune(b)
		}
		b = b[size:]
	}
	return true
}

type glob struct {
	weight        int
	mime, pattern string
	cased         bool
}

// byName matches a file's name against the database's patterns: the heaviest wins,
// then the longest.
func byName(name string) string {
	best, bestWeight, bestLength := "", -1, -1
	for _, dir := range dataDirs() {
		for _, g := range globs(filepath.Join(dir, "mime/globs2")) {
			subject, pattern := name, g.pattern
			if !g.cased {
				subject, pattern = strings.ToLower(name), strings.ToLower(pattern)
			}
			if ok, _ := filepath.Match(pattern, subject); !ok {
				continue
			}
			if g.weight > bestWeight || g.weight == bestWeight && len(g.pattern) > bestLength {
				best, bestWeight, bestLength = g.mime, g.weight, len(g.pattern)
			}
		}
		if best != "" {
			return best
		}
	}
	return best
}

// globs reads a globs2 file: weight:type:pattern[:flags].
func globs(path string) []glob {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []glob
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		line := lines.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ":")
		if len(parts) < 3 {
			continue
		}
		weight, err := strconv.Atoi(parts[0])
		if err != nil {
			continue
		}
		g := glob{weight: weight, mime: parts[1], pattern: parts[2]}
		if len(parts) > 3 {
			g.cased = slices.Contains(strings.Split(parts[3], ","), "cs")
		}
		out = append(out, g)
	}
	return out
}

// mimeappsLists are the mimeapps.list files, the most important first: the user's
// settings, the system's, then those next to the apps; in each folder the desktop's
// own before the common one.
func mimeappsLists() []string {
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(os.Getenv("HOME"), ".config")
	}
	configDirs := os.Getenv("XDG_CONFIG_DIRS")
	if configDirs == "" {
		configDirs = "/etc/xdg"
	}
	folders := append([]string{config}, filepath.SplitList(configDirs)...)
	for _, dir := range dataDirs() {
		folders = append(folders, filepath.Join(dir, "applications"))
	}
	var out []string
	for _, folder := range folders {
		out = append(out, filepath.Join(folder, Desktop+"-mimeapps.list"), filepath.Join(folder, "mimeapps.list"))
	}
	return out
}

// groups reads an ini file's groups of key=value.
func groups(path string) map[string]map[string]string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	out, group := map[string]map[string]string{}, ""
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			group = line[1 : len(line)-1]
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && group != "" && !strings.HasPrefix(line, "#") {
			if out[group] == nil {
				out[group] = map[string]string{}
			}
			out[group][strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

// Opener is an app that opens a type.
type Opener struct {
	ID   string
	Path string // its desktop file
}

// entryPath is where the desktop file of an ID is, or "".
func entryPath(id string) string {
	for _, dir := range dataDirs() {
		root := filepath.Join(dir, "applications")
		// A '-' in the ID may be a folder.
		name := id + ".desktop"
		for {
			if _, err := os.Stat(filepath.Join(root, name)); err == nil {
				return filepath.Join(root, name)
			}
			i := strings.Index(name, "-")
			if i < 0 {
				break
			}
			name = name[:i] + "/" + name[i+1:]
		}
	}
	return ""
}

// Default is the app that opens the MIME type t: the first default that is
// installed and not taken away, else one the lists add, else any app that says it
// opens the type.
func Default(t string) (Opener, bool) {
	removed := map[string]bool{}
	var added []string
	for _, list := range mimeappsLists() {
		g := groups(list)
		for _, id := range ids(g["Removed Associations"][t]) {
			removed[id] = true
		}
		for _, id := range ids(g["Default Applications"][t]) {
			if path := entryPath(id); path != "" && !removed[id] {
				return Opener{ID: id, Path: path}, true
			}
		}
		added = append(added, ids(g["Added Associations"][t])...)
	}
	for _, id := range added {
		if path := entryPath(id); path != "" && !removed[id] {
			return Opener{ID: id, Path: path}, true
		}
	}
	seen := map[string]bool{}
	for _, dir := range dataDirs() {
		root := filepath.Join(dir, "applications")
		var found Opener
		filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.HasSuffix(path, ".desktop") || found.ID != "" {
				return nil
			}
			name, _ := filepath.Rel(root, path)
			id := strings.TrimSuffix(strings.ReplaceAll(name, "/", "-"), ".desktop")
			if seen[id] {
				return nil
			}
			seen[id] = true
			if fields, ok := fieldsOf(path); ok && !removed[id] && fields["Hidden"] != "true" && slices.Contains(ids(fields["MimeType"]), t) {
				found = Opener{ID: id, Path: path}
			}
			return nil
		})
		if found.ID != "" {
			return found, true
		}
	}
	return Opener{}, false
}

// Named is an app that opens a type, with the name it shows.
type Named struct {
	ID, Name string
}

// Openers are the apps installed that say they open the type t, or that the lists add
// for it, each once and by name.
func Openers(t string) []Named {
	var out []Named
	seen := map[string]bool{}
	add := func(id, path string) {
		if seen[id] {
			return
		}
		seen[id] = true
		if fields, ok := fieldsOf(path); ok && fields["Hidden"] != "true" && fields["NoDisplay"] != "true" {
			name := local(fields, "Name")
			if name == "" {
				name = id
			}
			out = append(out, Named{ID: id, Name: name})
		}
	}
	for _, list := range mimeappsLists() {
		g := groups(list)
		for _, id := range append(ids(g["Default Applications"][t]), ids(g["Added Associations"][t])...) {
			if path := entryPath(id); path != "" {
				add(id, path)
			}
		}
	}
	for _, dir := range dataDirs() {
		root := filepath.Join(dir, "applications")
		filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.HasSuffix(path, ".desktop") {
				return nil
			}
			name, _ := filepath.Rel(root, path)
			id := strings.TrimSuffix(strings.ReplaceAll(name, "/", "-"), ".desktop")
			if fields, ok := fieldsOf(path); ok && !seen[id] && slices.Contains(ids(fields["MimeType"]), t) {
				add(id, path)
			}
			return nil
		})
	}
	slices.SortFunc(out, func(a, b Named) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}

// Chosen is the app the person chose for the type t, in their own mimeapps.list, if it
// is installed: a choice of theirs comes before the desktop's roles.
func Chosen(t string) (Opener, bool) {
	for _, list := range mimeappsLists()[:2] {
		for _, id := range ids(groups(list)["Default Applications"][t]) {
			if path := entryPath(id); path != "" {
				return Opener{ID: id, Path: path}, true
			}
		}
	}
	return Opener{}, false
}

func ids(list string) []string {
	var out []string
	for _, id := range strings.Split(list, ";") {
		if id = strings.TrimSpace(strings.TrimSuffix(id, ".desktop")); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// Command is how the app opens what: its command with what filled in where it
// says, or added at its end when it does not say.
func (o Opener) Command(what ...string) ([]string, error) {
	fields, ok := fieldsOf(o.Path)
	if !ok || fields["Exec"] == "" {
		return nil, errors.New(o.ID + " says nothing of how it starts")
	}
	line := text(fields["Exec"])
	a := App{Name: local(fields, "Name"), Icon: fields["Icon"], Folder: fields["Path"], Terminal: fields["Terminal"] == "true"}
	a.Exec = command(line, a, o.Path, what)
	if len(a.Exec) == 0 {
		return nil, errors.New(o.ID + " says nothing of how it starts")
	}
	if !hasOpenField(line) {
		a.Exec = append(a.Exec, what...)
	}
	return a.Command(), nil
}

func hasOpenField(line string) bool {
	line = strings.ReplaceAll(line, "%%", "")
	for _, f := range []string{"%f", "%F", "%u", "%U"} {
		if strings.Contains(line, f) {
			return true
		}
	}
	return false
}

// SetDefault makes id the user's default for the types, in their mimeapps.list.
func SetDefault(id string, types ...string) error {
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(os.Getenv("HOME"), ".config")
	}
	path := filepath.Join(config, "mimeapps.list")
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var out []string
	in, done := false, map[string]bool{}
	flush := func() {
		for _, t := range types {
			if !done[t] {
				out = append(out, t+"="+id+".desktop;")
				done[t] = true
			}
		}
	}
	for _, line := range strings.Split(strings.TrimRight(string(old), "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			if in {
				flush()
			}
			in = trimmed == "[Default Applications]"
		} else if k, _, ok := strings.Cut(trimmed, "="); in && ok && slices.Contains(types, strings.TrimSpace(k)) {
			continue
		}
		if line != "" || len(out) > 0 {
			out = append(out, line)
		}
	}
	if in {
		flush()
	}
	if len(done) < len(types) {
		out = append(out, "[Default Applications]")
		flush()
	}
	if err = os.MkdirAll(config, 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strings.Join(out, "\n")+"\n"), 0o644)
}
