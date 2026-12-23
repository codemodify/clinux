package main

import (
	"context"
	"log"
	"strconv"

	batteries "github.com/codemodify/clinux/window-manager/internal/battery"
	"github.com/codemodify/clinux/window-manager/internal/board"
	"github.com/codemodify/clinux/window-manager/internal/players"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	dbus "goframework.io/system-dbus"
)

// lockWidgets are what the lock screen shows besides the password, as the person chose in
// Settings: what plays, with its controls, and the battery.
type lockWidgets struct {
	prefs   board.Prefs
	bus     *dbus.Conn
	media   players.All
	power   string // where the batteries are told of
	playing *widgets.FlexBox
	what    *widgets.Label
	pause   *widgets.IconButton
	back    *widgets.IconButton
	next    *widgets.IconButton
	battery *widgets.Label
}

// shows says whether the lock screen shows a widget. The login screen has no one's
// choices, and shows the battery alone.
func (s *screen) shows(name string) bool {
	if s.login {
		return name == board.Battery
	}
	return s.prefs.Locked(name)
}

// follow finds the players on the person's session bus.
func (s *screen) follow() {
	if s.login || !s.shows(board.Media) {
		return
	}
	go func() {
		bus, err := dbus.ConnectSessionBus(context.Background())
		if err != nil {
			log.Printf("what plays: %v", err)
			return
		}
		s.app.Post(func() { s.bus = bus })
		if err := players.Follow(bus, s.media, s.app.Post, s.played); err != nil {
			log.Printf("what plays: %v", err)
		}
	}()
}

// widgetRows makes the widgets: a row of what plays, and the battery for the last row.
func (s *screen) widgetRows() {
	control := func(what string) func() {
		return func() {
			if pl := s.media.Now(); pl != nil && s.bus != nil {
				players.Control(s.bus, pl.Name, what)
			}
		}
	}
	s.what = widgets.NewLabel("")
	s.what.Tone = widgets.ToneMuted
	s.back = widgets.NewFlatIconButton(style.IconPrevious, "The one before", control("Previous"))
	s.pause = widgets.NewFlatIconButton(style.IconPlay, "Play or pause", control("PlayPause"))
	s.next = widgets.NewFlatIconButton(style.IconNext, "The next one", control("Next"))
	s.playing = widgets.NewRow().WithGap(4).WithAlign(layout.AlignCenter)
	s.playing.AddFlex(s.what, 1)
	s.playing.Add(s.back)
	s.playing.Add(s.pause)
	s.playing.Add(s.next)
	s.battery = widgets.NewLabel("")
	s.battery.Icon = style.IconBattery
	s.battery.Tone = widgets.ToneMuted
	s.played()
	s.charge()
}

// played shows what plays now, or nothing.
func (s *screen) played() {
	if s.playing == nil {
		return
	}
	pl := s.media.Now()
	on := pl != nil && s.shows(board.Media)
	if s.playing.Visible() != on {
		s.playing.SetVisible(on)
	}
	if on {
		s.what.Text = pl.Words()
		mark := style.IconPlay
		if pl.Playing() {
			mark = style.IconPause
		}
		s.pause.SetIcon(mark)
		s.back.SetEnabled(pl.Before)
		s.next.SetEnabled(pl.Next)
	}
	s.playing.RequestLayout()
}

// charge shows how full the battery is, where there is one.
func (s *screen) charge() {
	if s.battery == nil {
		return
	}
	n, charging := batteries.Read(s.power)
	on := n >= 0 && s.shows(board.Battery)
	s.battery.SetVisible(on)
	if on {
		s.battery.Text = strconv.Itoa(n) + "%"
		if charging {
			s.battery.Text += ", plugged in"
		}
	}
	s.battery.RequestLayout()
}
