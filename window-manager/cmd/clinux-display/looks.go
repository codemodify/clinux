package main

import (
	"cmp"
	"log"
	"slices"

	"github.com/codemodify/clinux/window-manager/internal/setup"
	_ "goframework.io/desktop-ui-themes-all" // every look's frame
	"goframework.io/desktop-ui/style"
)

// look is one that windows can be framed in.
type look struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Lineage string `json:"lineage,omitempty"` // "Windows", "Mac OS", "KDE"
	Year    int    `json:"year,omitempty"`
	Dark    bool   `json:"dark,omitempty"`
}

// looks are those of goframework that this desktop has, by lineage and year.
func looks() []look {
	var out []look
	for _, name := range style.AllBuiltinThemeNames() {
		p, ok := style.LoadTheme(name)
		if !ok {
			continue
		}
		out = append(out, look{Name: p.Name, Title: p.Display(), Lineage: p.Lineage, Year: p.Year,
			Dark: style.ParseTheme(string(p.Palette)) == style.ThemeDark})
	}
	slices.SortStableFunc(out, func(a, b look) int {
		return cmp.Or(cmp.Compare(a.Lineage, b.Lineage), cmp.Compare(a.Year, b.Year), cmp.Compare(a.Title, b.Title))
	})
	return slices.CompactFunc(out, func(a, b look) bool { return a.Name == b.Name })
}

func (d *display) frames() setup.Frames {
	if d.settings.Frames != nil {
		return *d.settings.Frames
	}
	return setup.Frames{}
}

// applyFrames frames windows in the look set, or in our own.
func (d *display) applyFrames() {
	name := d.frames().Look
	if name == d.frameLook {
		return
	}
	d.frameLook = name
	if name == "" {
		d.desk.SetLook(nil)
		return
	}
	p, ok := style.LoadTheme(name)
	if !ok {
		log.Printf("frames: there is no look %q; our own it is", name)
		d.desk.SetLook(nil)
		return
	}
	d.desk.SetLook(p.Look())
}
