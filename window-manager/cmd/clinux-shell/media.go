package main

import (
	"context"
	"log"
	"slices"
	"strings"
	"time"

	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/style"
	paint2d "goframework.io/graphics-paint2d"
	dbus "goframework.io/system-dbus"
)

// Players that play music or video say what they play, and take play, pause, next and
// previous, as MPRIS has it.
const (
	mprisPrefix = "org.mpris.MediaPlayer2."
	mprisPath   = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	mprisPlayer = "org.mpris.MediaPlayer2.Player"
)

// mediaPlayer is one that is there now.
type mediaPlayer struct {
	name, owner   string // its well-known name, and who has it
	status        string // Playing, Paused or Stopped
	title, artist string
	next, before  bool // can go to the next or the one before
}

// media are the players there are, by their names.
type media map[string]*mediaPlayer

// now is the player to show: one that plays, else one paused; the first by name.
func (m media) now() *mediaPlayer {
	var names []string
	for n := range m {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, want := range []string{"Playing", "Paused"} {
		for _, n := range names {
			if m[n].status == want {
				return m[n]
			}
		}
	}
	return nil
}

// look is how the panel shows it: what a click does, and what plays.
func (pl *mediaPlayer) look() (mark style.ToolIcon, text, tip string) {
	mark = style.IconPlay
	if pl.status == "Playing" {
		mark = style.IconPause
	}
	text = pl.title
	tip = pl.title
	if pl.artist != "" {
		tip = pl.title + " — " + pl.artist
	}
	if tip == "" {
		tip = "Playing"
	}
	return mark, text, tip
}

// takePlayer reads what a player says of itself.
func takePlayer(pl *mediaPlayer, props map[string]dbus.Variant) {
	for name, v := range props {
		switch name {
		case "PlaybackStatus":
			pl.status = value[string](v)
		case "CanGoNext":
			pl.next = value[bool](v)
		case "CanGoPrevious":
			pl.before = value[bool](v)
		case "Metadata":
			meta := value[map[string]dbus.Variant](v)
			pl.title = value[string](meta["xesam:title"])
			pl.artist = strings.Join(value[[]string](meta["xesam:artist"]), ", ")
		}
	}
}

// followMedia finds the players, and follows them as they come, change and go.
func (s *shell) followMedia(bus *dbus.Conn) {
	ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	read := func(name string) {
		ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		owner, _ := bus.GetNameOwner(ctx, name)
		props, err := bus.Object(name, mprisPath).GetAllProperties(ctx, mprisPlayer)
		if err != nil {
			return
		}
		s.app.Post(func() {
			pl := s.media[name]
			if pl == nil {
				pl = &mediaPlayer{name: name}
				s.media[name] = pl
			}
			pl.owner = owner
			takePlayer(pl, props)
			s.statusChanged()
		})
	}
	_, err := bus.SubscribeFunc(context.Background(), func(m *dbus.Message) {
		if m.Member == "NameOwnerChanged" {
			var name, old, now string
			if m.Store(&name, &old, &now) != nil || !strings.HasPrefix(name, mprisPrefix) {
				return
			}
			if now == "" {
				s.app.Post(func() { delete(s.media, name); s.statusChanged() })
			} else {
				go read(name)
			}
			return
		}
		sender := m.Sender
		s.app.Post(func() {
			for name, pl := range s.media {
				if pl.owner == sender {
					go read(name)
				}
			}
		})
	}, dbus.Match{Sender: dbus.BusName, Interface: dbus.BusName, Member: "NameOwnerChanged"},
		dbus.Match{Interface: "org.freedesktop.DBus.Properties", Member: "PropertiesChanged", Path: mprisPath})
	if err != nil {
		log.Printf("media controls: %v", err)
		return
	}
	names, _ := bus.ListNames(ctx)
	for _, n := range names {
		if strings.HasPrefix(n, mprisPrefix) {
			go read(n)
		}
	}
}

// control tells the player shown now to "PlayPause", "Next" or "Previous".
func (s *shell) control(what string) {
	pl := s.media.now()
	if pl == nil || s.bus == nil {
		return
	}
	bus, name := s.bus, pl.name
	go func() {
		ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		bus.Object(name, mprisPath).Call(ctx, mprisPlayer+"."+what)
	}()
}

// mediaMenu has the player's other controls.
func (p *panel) mediaMenu(at paint2d.Point) {
	s := p.s
	pl := s.media.now()
	if pl == nil {
		return
	}
	pause := "Play"
	if pl.status == "Playing" {
		pause = "Pause"
	}
	p.s.hang(p.media, at, []*widgets.MenuItem{
		{Text: "The one before", Icon: style.IconPrevious, Disabled: !pl.before, OnClick: func() { s.control("Previous") }},
		{Text: pause, Icon: style.IconPlay, OnClick: func() { s.control("PlayPause") }},
		{Text: "The next one", Icon: style.IconNext, Disabled: !pl.next, OnClick: func() { s.control("Next") }},
	})
}
