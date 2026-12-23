package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/link"
)

// panelPrefs are how the person wants the panel: Settings and the panel's edit mode
// keep them in a file the shell follows.
type panelPrefs struct {
	// Edge is "top", the default, "bottom", "left" or "right".
	Edge string `json:"edge,omitempty"`
	// Floating keeps it off the edge, with round corners.
	Floating bool `json:"floating,omitempty"`
	// Hide hides it when a window covers it; it comes back when the pointer is at the edge.
	Hide bool `json:"hide,omitempty"`
	// Off are the parts not shown (panelParts).
	Off []string `json:"off,omitempty"`
	// Fold keeps the apps' icons of the tray behind one button.
	Fold bool `json:"fold,omitempty"`
	// Spaces is how workspaces show: "numbers", the default, or "dots".
	Spaces string `json:"spaces,omitempty"`
	// Quick are the tiles of quick settings shown, in their order; nil is all of them.
	Quick []string `json:"quick"`
	// Pinned are the apps kept on the panel, by their IDs, in their order.
	Pinned []string `json:"pinned,omitempty"`
	// Order is the order of the parts at the end, as dragged; with "clock" when the clock
	// is among them.
	Order []string `json:"order,omitempty"`
	// Experience is the one Settings set last, kept for it.
	Experience string `json:"experience,omitempty"`
}

// panelParts are those that can be turned off, in the order they are listed. What shows
// that the screen is shared, or the microphone or a camera in use, is always there.
var panelParts = []struct{ id, title string }{
	{"apps", "Apps"}, {"menus", "Menus of the app in use"}, {"workspaces", "Workspaces"}, {"windows", "Windows"}, {"clock", "Clock"},
	{"media", "What plays"}, {"tray", "Icons of apps"}, {"language", "Language"}, {"network", "Network"}, {"bluetooth", "Bluetooth"},
	{"sound", "Sound"}, {"battery", "Battery"}, {"notifications", "Notifications"}, {"quick", "Quick settings"},
}

var panelEdges = []string{"top", "bottom", "left", "right"}

func panelFile() string {
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		config = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(config, "clinux", "panel.json")
}

func (pp panelPrefs) edge() string {
	if slices.Contains(panelEdges, pp.Edge) {
		return pp.Edge
	}
	return "top"
}

func (pp panelPrefs) upright() bool { return pp.edge() == "left" || pp.edge() == "right" }

func (pp panelPrefs) shows(part string) bool { return !slices.Contains(pp.Off, part) }

func (pp panelPrefs) equal(o panelPrefs) bool {
	return pp.edge() == o.edge() && pp.Floating == o.Floating && pp.Hide == o.Hide && pp.Fold == o.Fold && pp.Spaces == o.Spaces && slices.Equal(pp.Off, o.Off) && slices.Equal(pp.Pinned, o.Pinned) && slices.Equal(pp.Quick, o.Quick) && slices.Equal(pp.order(), o.order())
}

const (
	panelWidth = 60 // of a panel at the left or the right
	panelGap   = 6  // around a floating panel
	panelThin  = 2  // a hidden panel, where the pointer brings it back
)

// thickness is how far it reaches into the screen.
func (pp panelPrefs) thickness() int {
	if pp.upright() {
		return panelWidth
	}
	return panelHeight
}

// place is where the panel's window is on a screen, and the room that windows leave it.
func (pp panelPrefs) place(area link.Rect, thin bool) (link.Rect, link.Edges) {
	t, gap := pp.thickness(), 0
	if pp.Floating && !thin {
		gap = panelGap
	}
	if thin {
		t = panelThin
	}
	var r link.Rect
	var e link.Edges
	room := pp.thickness() + 2*gap
	if pp.Floating {
		room = pp.thickness() + 2*panelGap
	}
	switch pp.edge() {
	case "top":
		r, e.Top = link.Rect{X: area.X + gap, Y: area.Y + gap, W: area.W - 2*gap, H: t}, room
	case "bottom":
		r, e.Bottom = link.Rect{X: area.X + gap, Y: area.Y + area.H - gap - t, W: area.W - 2*gap, H: t}, room
	case "left":
		r, e.Left = link.Rect{X: area.X + gap, Y: area.Y + gap, W: t, H: area.H - 2*gap}, room
	case "right":
		r, e.Right = link.Rect{X: area.X + area.W - gap - t, Y: area.Y + gap, W: t, H: area.H - 2*gap}, room
	}
	if pp.Hide {
		e = link.Edges{}
	}
	return r, e
}

// readPanelPrefs takes in the file again if it changed, and lays the panels out again.
func (s *shell) readPanelPrefs() {
	st, err := os.Stat(panelFile())
	var at time.Time
	if err == nil {
		at = st.ModTime()
	}
	if at.Equal(s.panelAt) {
		return
	}
	s.panelAt = at
	var pp panelPrefs
	if data, err := os.ReadFile(panelFile()); err == nil {
		json.Unmarshal(data, &pp)
	}
	if !pp.equal(s.panelPrefs) {
		s.panelPrefs = pp
		s.layPanels()
	}
}

// savePanelPrefs keeps a change made on the panel itself.
func (s *shell) savePanelPrefs(pp panelPrefs) error {
	data, err := json.MarshalIndent(pp, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(panelFile()), 0o700)
	}
	if err == nil {
		err = os.WriteFile(panelFile()+".new", append(data, '\n'), 0o600)
	}
	if err == nil {
		err = os.Rename(panelFile()+".new", panelFile())
	}
	if err != nil {
		return err
	}
	if st, err := os.Stat(panelFile()); err == nil {
		s.panelAt = st.ModTime()
	}
	s.panelPrefs = pp
	s.layPanels()
	return nil
}

// covered says whether a window of the workspace in view overlaps a place on a screen.
func (s *shell) covered(screen string, r link.Rect) bool {
	for _, w := range s.state.Windows {
		if w.Space == s.state.Space && !w.Minimized && (w.Screen == screen || len(s.state.Screens) < 2) &&
			w.Place.Image().Overlaps(r.Image()) {
			return true
		}
	}
	return false
}
