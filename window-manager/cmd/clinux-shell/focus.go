package main

import (
	"strconv"
	"time"

	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/style"
	paint2d "goframework.io/graphics-paint2d"
)

// focus is a time of work with nothing to disturb it: notifications wait, and the panel
// counts down.
type focus struct {
	until    time.Time
	wasQuiet bool // as do not disturb was before
	timer    *time.Timer
}

var focusLengths = []int{15, 25, 50, 90} // minutes

// startFocus begins a time of focus, or ends the one there is with 0.
func (s *shell) startFocus(minutes int) {
	if f := s.focus; f != nil {
		f.timer.Stop()
		s.focus = nil
		s.setQuiet(f.wasQuiet)
	}
	if minutes <= 0 {
		s.statusChanged()
		return
	}
	f := &focus{until: time.Now().Add(time.Duration(minutes) * time.Minute), wasQuiet: s.quiet}
	f.timer = time.AfterFunc(time.Until(f.until), func() {
		s.app.Post(func() {
			if s.focus != f {
				return
			}
			s.startFocus(0)
			s.tell("Focus", "Focus time is over", strconv.Itoa(minutes)+" minutes. Notifications show again.", "", nil, nil)
		})
	})
	s.focus = f
	s.setQuiet(true)
	s.statusChanged()
}

// focusLeft is what the panel shows: the minutes left, rounded up.
func (f *focus) left(now time.Time) string {
	m := int((f.until.Sub(now) + time.Minute - time.Second) / time.Minute)
	return strconv.Itoa(max(m, 0)) + " min"
}

// focusMenu chooses how long, or ends it.
func (s *shell) focusMenu(from *tile, at paint2d.Point) {
	var lines []*widgets.MenuItem
	for _, m := range focusLengths {
		m := m
		lines = append(lines, &widgets.MenuItem{Text: strconv.Itoa(m) + " minutes", OnClick: func() { s.startFocus(m) }})
	}
	if s.focus != nil {
		lines = append(lines, &widgets.MenuItem{Separator: true}, &widgets.MenuItem{Text: "End it now", Icon: style.IconStop, OnClick: func() { s.startFocus(0) }})
	}
	s.hang(from, at, lines)
}
