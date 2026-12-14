package entries

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Icons knows where the pictures of apps are.
type Icons struct{ files map[string]string }

// good is the size to look for: pictures are drawn smaller than this, on sharp screens
// not much.
const good = 128

// themes are in the order of who wins: what apps bring themselves is in hicolor.
var themes = []string{"hicolor", "Adwaita", "AdwaitaLegacy", "breeze"}

// FindIcons looks through the folders of pictures.
func FindIcons() *Icons {
	i := &Icons{files: map[string]string{}}
	var roots []string
	for _, dir := range dataDirs() {
		roots = append(roots, filepath.Join(dir, "icons"))
	}
	for _, theme := range themes {
		best := map[string]int{}
		for _, root := range roots {
			i.scan(filepath.Join(root, theme), best)
		}
	}
	for _, dir := range dataDirs() {
		pictures, _ := os.ReadDir(filepath.Join(dir, "pixmaps"))
		for _, e := range pictures {
			i.add(filepath.Join(dir, "pixmaps", e.Name()), 1, map[string]int{})
		}
	}
	return i
}

func (i *Icons) scan(theme string, best map[string]int) {
	filepath.WalkDir(theme, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.IsDir() {
			return nil
		}
		where, _ := filepath.Rel(theme, filepath.Dir(path))
		i.add(path, score(where), best)
		return nil
	})
}

// add keeps a picture, if it is better than the one of this theme, and no earlier theme
// has one.
func (i *Icons) add(path string, score int, best map[string]int) {
	ext := filepath.Ext(path)
	if ext != ".svg" && ext != ".png" {
		return
	}
	name := strings.TrimSuffix(filepath.Base(path), ext)
	old := best[name]
	if old == 0 && i.files[name] != "" || score <= old {
		return
	}
	best[name], i.files[name] = score, path
}

// score says how good a folder of a theme is: "scalable/apps", "48x48/apps", "apps/48".
func score(where string) int {
	for _, part := range strings.Split(where, "/") {
		if part == "scalable" {
			return 10000
		}
		part, double := strings.CutSuffix(part, "@2x")
		first, _, _ := strings.Cut(part, "x")
		n, err := strconv.Atoi(first)
		if err != nil || n <= 0 {
			continue
		}
		if double {
			n *= 2
		}
		if n >= good {
			return 5000 - n // the smallest that is large enough
		}
		return n
	}
	return 1
}

// File is the picture with a name, which may also be a path; or "".
func (i *Icons) File(name string) string {
	if filepath.IsAbs(name) {
		if _, err := os.Stat(name); err == nil {
			return name
		}
		name = strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	}
	if i == nil {
		return ""
	}
	for {
		if f := i.files[name]; f != "" {
			return f
		}
		if f := i.files[name+"-symbolic"]; f != "" {
			return f
		}
		if ext := filepath.Ext(name); ext == ".png" || ext == ".svg" {
			name = strings.TrimSuffix(name, ext)
			continue
		}
		cut := strings.LastIndexByte(name, '-')
		if cut <= 0 || strings.Contains(name, ".") {
			return ""
		}
		name = name[:cut] // "audio-volume-high" falls back to "audio-volume"
	}
}
