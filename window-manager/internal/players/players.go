// Package players follows the players of music and video, as MPRIS has them: what they
// play, and play, pause, next and the one before. The shell's panel and the lock screen
// show them.
package players

import (
	"context"
	"slices"
	"strings"
	"time"

	dbus "goframework.io/system-dbus"
)

const (
	Prefix = "org.mpris.MediaPlayer2."
	path   = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	player = "org.mpris.MediaPlayer2.Player"
)

// Player is one that is there now.
type Player struct {
	Name, Owner   string // its well-known name, and who has it
	Status        string // Playing, Paused or Stopped
	Title, Artist string
	Next, Before  bool // can go to the next or the one before
}

// Playing says it plays now.
func (p *Player) Playing() bool { return p.Status == "Playing" }

// Words is what it plays, with who: "Blue in Green — Miles Davis", or "Playing".
func (p *Player) Words() string {
	switch {
	case p.Title != "" && p.Artist != "":
		return p.Title + " — " + p.Artist
	case p.Title != "":
		return p.Title
	}
	return "Playing"
}

// All are the players there are, by their names.
type All map[string]*Player

// Now is the player to show: one that plays, else one paused; the first by name.
func (m All) Now() *Player {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, want := range []string{"Playing", "Paused"} {
		for _, n := range names {
			if m[n].Status == want {
				return m[n]
			}
		}
	}
	return nil
}

// Take reads what a player says of itself.
func Take(p *Player, props map[string]dbus.Variant) {
	for name, v := range props {
		switch name {
		case "PlaybackStatus":
			p.Status = value[string](v)
		case "CanGoNext":
			p.Next = value[bool](v)
		case "CanGoPrevious":
			p.Before = value[bool](v)
		case "Metadata":
			meta := value[map[string]dbus.Variant](v)
			p.Title = value[string](meta["xesam:title"])
			p.Artist = strings.Join(value[[]string](meta["xesam:artist"]), ", ")
		}
	}
}

func value[T any](v dbus.Variant) T {
	t, _ := v.Value().(T)
	return t
}

// Follow finds the players, and follows them as they come, change and go. all is changed
// only in what post runs, on the caller's thread, which then calls changed.
func Follow(bus *dbus.Conn, all All, post func(func()), changed func()) error {
	read := func(name string) {
		ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		owner, _ := bus.GetNameOwner(ctx, name)
		props, err := bus.Object(name, path).GetAllProperties(ctx, player)
		if err != nil {
			return
		}
		post(func() {
			p := all[name]
			if p == nil {
				p = &Player{Name: name}
				all[name] = p
			}
			p.Owner = owner
			Take(p, props)
			changed()
		})
	}
	_, err := bus.SubscribeFunc(context.Background(), func(m *dbus.Message) {
		if m.Member == "NameOwnerChanged" {
			var name, old, now string
			if m.Store(&name, &old, &now) != nil || !strings.HasPrefix(name, Prefix) {
				return
			}
			if now == "" {
				post(func() { delete(all, name); changed() })
			} else {
				go read(name)
			}
			return
		}
		sender := m.Sender
		post(func() {
			for name, p := range all {
				if p.Owner == sender {
					go read(name)
				}
			}
		})
	}, dbus.Match{Sender: dbus.BusName, Interface: dbus.BusName, Member: "NameOwnerChanged"},
		dbus.Match{Interface: "org.freedesktop.DBus.Properties", Member: "PropertiesChanged", Path: path})
	if err != nil {
		return err
	}
	ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	names, _ := bus.ListNames(ctx)
	for _, n := range names {
		if strings.HasPrefix(n, Prefix) {
			go read(n)
		}
	}
	return nil
}

// Control tells a player to "PlayPause", "Next" or "Previous", without waiting.
func Control(bus *dbus.Conn, name, what string) {
	go func() {
		ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		bus.Object(name, path).Call(ctx, player+"."+what)
	}()
}
