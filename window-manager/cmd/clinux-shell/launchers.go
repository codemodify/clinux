package main

import (
	"context"
	"log"
	"strings"

	dbus "goframework.io/system-dbus"
)

// launcher is what an app tells of itself for its picture on the panel, as apps do with
// com.canonical.Unity.LauncherEntry: a count, how far a task is, and a wish to be seen.
type launcher struct {
	count        int
	progress     float64
	showProgress bool
	urgent       bool
}

// launcherApp is the app an entry names: "application://org.gnome.Nautilus.desktop".
func launcherApp(uri string) string {
	return strings.TrimSuffix(strings.TrimPrefix(uri, "application://"), ".desktop")
}

// heardLauncher takes in what an app said; what it does not say stays as it was.
func (s *shell) heardLauncher(uri string, props map[string]dbus.Variant) {
	id := launcherApp(uri)
	if id == "" {
		return
	}
	if s.launchers == nil {
		s.launchers = map[string]launcher{}
	}
	l, known := s.launchers[id]
	if !known {
		l.progress = -1
	}
	shown := l.count > 0
	for name, v := range props {
		switch name {
		case "count":
			l.count = int(value[int64](v))
		case "count-visible":
			shown = value[bool](v)
		case "progress":
			l.progress = value[float64](v)
		case "progress-visible":
			l.showProgress = value[bool](v)
		case "urgent":
			l.urgent = value[bool](v)
		}
	}
	if !shown {
		l.count = 0
	}
	s.launchers[id] = l
	s.statusChanged()
}

// listenLaunchers follows what apps say of themselves.
func (s *shell) listenLaunchers(bus *dbus.Conn) {
	_, err := bus.SubscribeFunc(context.Background(), func(m *dbus.Message) {
		var uri string
		var props map[string]dbus.Variant
		if m.Store(&uri, &props) == nil {
			s.app.Post(func() { s.heardLauncher(uri, props) })
		}
	}, dbus.Match{Interface: "com.canonical.Unity.LauncherEntry", Member: "Update"})
	if err != nil {
		log.Printf("apps' counts on the panel: %v", err)
	}
}
