package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// noticePrefs are what the person wants of notifications. Settings changes them too,
// through system-config, which keeps the same file.
type noticePrefs struct {
	Quiet    bool     `json:"quiet"`              // do not disturb
	Silenced []string `json:"silenced,omitempty"` // apps whose notifications are kept, not shown
	Seen     []string `json:"seen,omitempty"`     // apps that have sent one, for Settings to list
}

func prefsFile() string {
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		config = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(config, "clinux", "notifications.json")
}

// readPrefs takes in the file again if it changed since it was read.
func (s *shell) readPrefs() {
	st, err := os.Stat(prefsFile())
	if err != nil || st.ModTime().Equal(s.prefsAt) {
		return
	}
	data, err := os.ReadFile(prefsFile())
	var p noticePrefs
	if err == nil && json.Unmarshal(data, &p) == nil {
		s.prefs, s.prefsAt = p, st.ModTime()
		if s.quiet != p.Quiet {
			s.quiet = p.Quiet
			s.statusChanged()
		}
	}
}

func (s *shell) savePrefs() {
	data, err := json.MarshalIndent(s.prefs, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(prefsFile()), 0o700)
	}
	if err == nil {
		err = os.WriteFile(prefsFile()+".new", append(data, '\n'), 0o600)
	}
	if err == nil {
		err = os.Rename(prefsFile()+".new", prefsFile())
	}
	if err != nil {
		log.Printf("notification settings: %v", err)
		return
	}
	if st, err := os.Stat(prefsFile()); err == nil {
		s.prefsAt = st.ModTime()
	}
}

// setQuiet turns do not disturb on or off, and keeps it so.
func (s *shell) setQuiet(on bool) {
	s.readPrefs()
	s.quiet, s.prefs.Quiet = on, on
	s.savePrefs()
	s.statusChanged()
}

// shows says whether a notice comes up now, and notes the app that sent it.
func (s *shell) shows(n *notice) bool {
	s.readPrefs()
	if n.app != "" && !slices.Contains(s.prefs.Seen, n.app) {
		s.prefs.Seen = append(s.prefs.Seen, n.app)
		s.savePrefs()
	}
	if n.urgent {
		return true
	}
	return !s.quiet && !slices.Contains(s.prefs.Silenced, n.app)
}

// watchPrefs follows changes made in Settings: notifications and applets.
func (s *shell) watchPrefs() {
	s.readPrefs()
	s.readPanelPrefs()
	s.readDockPrefs()
	s.readApplets(true)
	s.readDeskWidgets()
	go func() {
		for i := 1; ; i++ {
			time.Sleep(2 * time.Second)
			// What is installed is looked at again each minute.
			installed := i%30 == 0
			s.app.Post(func() {
				s.readPrefs()
				s.readPanelPrefs()
				s.readDockPrefs()
				s.readApplets(installed)
				s.readDeskWidgets()
			})
		}
	}()
}
