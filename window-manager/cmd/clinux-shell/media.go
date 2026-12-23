package main

import (
	"log"

	"github.com/codemodify/clinux/window-manager/internal/players"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/style"
	paint2d "goframework.io/graphics-paint2d"
	dbus "goframework.io/system-dbus"
)

// look is how the panel shows a player: what a click does, and what plays.
func look(pl *players.Player) (mark style.ToolIcon, text, tip string) {
	mark = style.IconPlay
	if pl.Playing() {
		mark = style.IconPause
	}
	return mark, pl.Title, pl.Words()
}

// followMedia finds the players, and follows them as they come, change and go.
func (s *shell) followMedia(bus *dbus.Conn) {
	if err := players.Follow(bus, s.media, s.app.Post, s.statusChanged); err != nil {
		log.Printf("media controls: %v", err)
	}
}

// control tells the player shown now to "PlayPause", "Next" or "Previous".
func (s *shell) control(what string) {
	if pl := s.media.Now(); pl != nil && s.bus != nil {
		players.Control(s.bus, pl.Name, what)
	}
}

// mediaMenu has the player's other controls.
func (p *panel) mediaMenu(at paint2d.Point) {
	s := p.s
	pl := s.media.Now()
	if pl == nil {
		return
	}
	pause := "Play"
	if pl.Playing() {
		pause = "Pause"
	}
	p.s.hang(p.media, at, []*widgets.MenuItem{
		{Text: "The one before", Icon: style.IconPrevious, Disabled: !pl.Before, OnClick: func() { s.control("Previous") }},
		{Text: pause, Icon: style.IconPlay, OnClick: func() { s.control("PlayPause") }},
		{Text: "The next one", Icon: style.IconNext, Disabled: !pl.Next, OnClick: func() { s.control("Next") }},
	})
}
