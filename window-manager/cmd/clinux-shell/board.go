package main

import (
	"time"

	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// board is the side sheet of widgets (Super+B): the time and the calendar, what plays,
// a time of focus, and each applet turned on, as its card.
func (s *shell) board() *card {
	now := time.Now()
	clock := heading(now.Format("15:04"))
	clock.Scale = 2.6
	date := muted(now.Format("Monday, 2 January"))
	days := widgets.NewCalendar(now, nil)
	all := column(12, column(2, clock, date), days)

	if m := s.mediaCard(); m != nil {
		all.Add(m)
	}
	var focusLeft *widgets.Label
	if s.focus != nil {
		focusLeft = muted("")
		all.Add(boardCard(s, "Focus", "", column(6, focusLeft,
			newTile(style.IconStop, "End it now", "", func() { s.startFocus(0); s.close() }))))
	}
	for _, x := range s.applets.on {
		if c := appletCard(s, x); c != nil {
			all.Add(c)
		}
	}
	all.Add(widgets.NewSeparator())
	all.Add(newTile(style.IconSettings, "Panel add-ons", "Turn widgets on or off", func() { s.close(); s.run(talk.Settings, "applets") }))
	free := s.free()
	c := s.show(360, free.H-16, func(link.Rect) (int, int) { return free.X + 8, free.Y + 8 }, all, nil)
	// The clock, the date and the focus left keep the time while it is open.
	var tick func()
	first := true
	tick = func() {
		if !first && s.card != c || c == nil {
			return
		}
		first = false
		now := time.Now()
		clock.SetText(now.Format("15:04"))
		date.SetText(now.Format("Monday, 2 January"))
		if focusLeft != nil && s.focus != nil {
			focusLeft.SetText(s.focus.left(now) + " left, until " + s.focus.until.Format("15:04"))
		}
		c.win.AfterFunc(now.Truncate(time.Minute).Add(time.Minute+20*time.Millisecond).Sub(now), tick)
	}
	tick()
	return c
}

// boardCard is one card of the board: a title, a line, and what it holds.
func boardCard(s *shell, title, about string, body widget.Component) widget.Component {
	box := widgets.NewPanel(title)
	box.Raised = true
	if about != "" {
		box.Add(muted(about))
	}
	box.Add(body)
	return box
}

// mediaCard is what plays, with its controls; nil when nothing plays.
func (s *shell) mediaCard() widget.Component {
	pl := s.media.Now()
	if pl == nil {
		return nil
	}
	mark, _, tip := look(pl)
	play := newTile(style.IconPlay, "", "Play or pause", func() { s.control("PlayPause") })
	play.set(mark, "", "Play or pause")
	row := line(6, newTile(style.IconPrevious, "", "Back", func() { s.control("Previous") }), play,
		newTile(style.IconNext, "", "Next", func() { s.control("Next") }))
	return boardCard(s, "What plays", tip, row)
}

// appletCard is an applet's card; nil when it shows nothing.
func appletCard(s *shell, x *anApplet) widget.Component {
	l := x.look
	if l.Hidden && l.Card == nil {
		return nil
	}
	title, big, lines := x.m.Title, l.Text, []string(nil)
	if l.Card != nil {
		if l.Card.Title != "" {
			title = l.Card.Title
		}
		big, lines = l.Card.Big, l.Card.Lines
	}
	body := column(2)
	if big != "" {
		b := heading(big)
		b.Scale = 2
		body.Add(b)
	}
	for _, text := range lines {
		l := label(text)
		l.Wrap = true
		body.Add(l)
	}
	if big == "" && len(lines) == 0 {
		body.Add(muted(l.Tip))
	}
	return boardCard(s, title, "", body)
}
