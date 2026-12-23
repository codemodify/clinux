// Package board is the person's choice of widgets: those on the desktop, and those on the
// lock screen. Settings writes it; the shell and the lock screen read it.
package board

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
)

// The widgets there are, besides the applets' cards ("applet.NAME").
const (
	Clock    = "clock"
	Calendar = "calendar"
	Media    = "media"   // what plays, with its controls
	Battery  = "battery" // on the lock screen
)

// Prefs are what the person chose.
type Prefs struct {
	// Desktop are the widgets on the desktop, in order: none at first.
	Desktop []string `json:"desktop,omitempty"`
	// LockOff are those the lock screen does not show: it shows all at first.
	LockOff []string `json:"lockOff,omitempty"`
}

// Lock are the widgets the lock screen can show.
var Lock = []string{Media, Battery}

// Locked says the lock screen shows a widget.
func (p Prefs) Locked(name string) bool { return !slices.Contains(p.LockOff, name) }

// File is where they are kept.
func File() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "clinux", "widgets.json")
}

// Read reads them; with none written, they are the first ones.
func Read() Prefs {
	var p Prefs
	if data, err := os.ReadFile(File()); err == nil {
		json.Unmarshal(data, &p)
	}
	return p
}
