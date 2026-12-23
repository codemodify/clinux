package main

import (
	"strings"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/board"
	"github.com/codemodify/clinux/window-manager/internal/link"
	ui "goframework.io/desktop-ui"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/widget"
)

// deskWidgets are the widgets the person put on the desktop (Settings, Widgets): in a
// window below every other, at the top right of the main screen. None at first.
type deskWidgets struct {
	names []string // from widgets.json
	win   *ui.Window
	said  string // what it shows, so that it is made again only when that changes
	at    link.Rect
	clock *widgets.Label
	date  *widgets.Label
}

const deskWidth = 320

// readDeskWidgets reads the person's choice, and lays the widgets out.
func (s *shell) readDeskWidgets() {
	s.desk.names = board.Read().Desktop
	s.layDeskWidgets()
}

// layDeskWidgets puts the widgets on the desktop, or takes them away, as chosen; and
// makes them again when what they show changed.
func (s *shell) layDeskWidgets() {
	names := s.desk.names
	if s.state.Locked {
		names = nil
	}
	said := s.deskSaid(names)
	free := s.free()
	at := link.Rect{X: free.X + free.W - deskWidth - 16, Y: free.Y + 16, W: deskWidth, H: 100}
	d := &s.desk
	if said == d.said && at == d.at {
		return
	}
	if d.win != nil {
		d.win.Close()
		d.win = nil
	}
	d.said, d.at, d.clock, d.date = said, at, nil, nil
	if said == "" {
		return
	}
	all := column(12)
	for _, name := range names {
		if c := s.deskWidget(name); c != nil {
			all.Add(c)
		}
	}
	if len(all.Children()) == 0 {
		return
	}
	content := widgets.NewPad(12, all)
	w, err := s.layered("Widgets", at, content, platform.LayerBottom, "clinux-widgets")
	if err != nil {
		return
	}
	d.win = w
	d.tick()
}

// deskWidget is one widget on the desktop.
func (s *shell) deskWidget(name string) widget.Component {
	now := time.Now()
	switch name {
	case board.Clock:
		s.desk.clock = heading(now.Format("15:04"))
		s.desk.clock.Scale = 2.6
		s.desk.date = muted(now.Format("Monday, 2 January"))
		return column(2, s.desk.clock, s.desk.date)
	case board.Calendar:
		return widgets.NewCalendar(now, nil)
	case board.Media:
		return s.mediaCard()
	}
	if app, ok := strings.CutPrefix(name, "applet."); ok {
		for _, x := range s.applets.on {
			if x.m.Name == app {
				return appletCard(s, x)
			}
		}
	}
	return nil
}

// deskSaid is what the widgets show, but the time: when it changes, they are made again.
func (s *shell) deskSaid(names []string) string {
	var b strings.Builder
	for _, name := range names {
		b.WriteString(name + "\n")
		switch {
		case name == board.Media:
			if pl := s.media.Now(); pl != nil {
				_, _, tip := look(pl)
				b.WriteString(tip + "\x00" + boolWord(pl.Playing()))
			}
		case name == board.Calendar:
			b.WriteString(time.Now().Format("2006-01-02"))
		case strings.HasPrefix(name, "applet."):
			for _, x := range s.applets.on {
				if "applet."+x.m.Name == name {
					l := x.look
					b.WriteString(l.Text + "\x00" + l.Tip + "\x00" + boolWord(l.Hidden))
					if l.Card != nil {
						b.WriteString("\x00" + l.Card.Title + "\x00" + l.Card.Big + "\x00" + strings.Join(l.Card.Lines, "\x00"))
					}
				}
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

func boolWord(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// tick keeps the clock's time, each minute.
func (d *deskWidgets) tick() {
	if d.win == nil || d.clock == nil {
		return
	}
	w := d.win
	now := time.Now()
	d.clock.SetText(now.Format("15:04"))
	d.date.SetText(now.Format("Monday, 2 January"))
	w.AfterFunc(now.Truncate(time.Minute).Add(time.Minute+20*time.Millisecond).Sub(now), func() {
		if d.win == w {
			d.tick()
		}
	})
}
