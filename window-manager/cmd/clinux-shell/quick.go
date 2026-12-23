package main

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/talk"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	dbus "goframework.io/system-dbus"
)

// quick are the settings that are wanted often, and the way out.
func (s *shell) quick() *card {
	big := func(mark style.ToolIcon, do func()) *tile {
		t := newTile(mark, "", "", do)
		t.height, t.width, t.side = 44, 168, 18
		t.widest = 168
		return t
	}
	area := func(name string) func() { return func() { s.close(); s.run(talk.Settings, name) } }
	net := big(markOffline, area("network"))
	blue := big(markBluetooth, func() { on := !s.status.BlueOn; go s.machine.power("org.bluez", "org.bluez.Adapter1", on) })
	wifi := big(markWifi[3], func() {
		on := !s.status.WifiOn
		go s.machine.power("net.connman.iwd", "net.connman.iwd.Device", on)
	})
	quiet := big(style.IconBellOff, func() { s.setQuiet(!s.quiet) })
	keys := big(style.IconKeyboard, nil)
	keys.do = func() { s.toggleScreenKeys(); keys.flag(&keys.on, s.keyboard != nil) }
	tiles := widgets.NewWrap(net, wifi, blue, quiet, keys)

	sound := newTile(style.IconVolume, "", "Sound on or off", func() { go s.machine.mute() })
	// Programs are asked one after the other, and only for where the slider is in the end.
	volume := s.slider("Volume", func(v int) { s.machine.setVolume(v) })
	light := s.slider("Brightness", func(v int) { s.machine.setLight(v) })
	soundLine, lightLine := line(6, sound), line(6, newTile(markSun, "", "Brightness of the screen", nil))
	soundLine.AddFlex(volume, 1)
	lightLine.AddFlex(light, 1)

	power := muted("")
	settings := newTile(style.IconSettings, "All settings", "Super+,", func() { s.close(); s.run(talk.Settings) })
	leave := newTile(markPower, "Leave", "Lock, sleep, restart, shut down or log out", func() { s.swap("leave", s.leave) })
	lock := newTile(style.IconLock, "Lock", "Super+L", func() { s.close(); s.send(talk.Order{Lock: true}) })
	last := widgets.NewRow(settings).WithGap(4).WithAlign(layout.AlignCenter)
	last.AddFlex(widgets.NewSpacer(), 1)
	last.Add(lock)
	last.Add(leave)

	media := column(4)
	all := column(10, tiles, soundLine, lightLine, media, power, widgets.NewSeparator(), last)
	power.SetVisible(false)
	update := func() {
		st := s.status
		mark, name := st.network()
		net.set(mark, name, "Open the network settings")
		net.flag(&net.on, st.Net != "")
		show(wifi, st.HasWifi)
		wifi.set(markWifi[3], onOff("Wi-Fi", st.WifiOn), "Wi-Fi on or off")
		wifi.flag(&wifi.on, st.WifiOn)
		show(blue, st.Bluetooth)
		text := onOff("Bluetooth", st.BlueOn)
		if st.BlueOn && st.BlueDevice != "" {
			text = st.BlueDevice
		}
		blue.set(markBluetooth, text, "Bluetooth on or off")
		blue.flag(&blue.on, st.BlueOn)
		quiet.set(style.IconBellOff, "Do not disturb", "Keep notifications for later")
		quiet.flag(&quiet.on, s.quiet)
		keys.set(style.IconKeyboard, "Keyboard on the screen", "Type with the pointer or a touch")
		keys.flag(&keys.on, s.keyboard != nil)
		if soundLine.Visible() != st.Sound {
			soundLine.SetVisible(st.Sound)
			soundLine.RequestLayout()
		}
		sound.set(st.speaker(), "", "Sound on or off")
		volume.follow(st.Volume)
		if lightLine.Visible() != (st.Light >= 0) {
			lightLine.SetVisible(st.Light >= 0)
			lightLine.RequestLayout()
		}
		light.follow(st.Light)
		if st.Battery >= 0 && power.Text != st.power() {
			power.Text = st.power()
			power.SetVisible(true)
			power.RequestLayout()
		}
	}
	update()
	c := s.show(368, 300, s.atEnd, all, nil)
	if c == nil {
		return nil
	}
	c.update = update
	s.machine.look("power")
	go s.players(func(found []player) {
		if s.card != c || len(found) == 0 {
			return
		}
		for _, p := range found {
			media.Add(s.playerLine(p))
		}
		media.RequestLayout()
		c.win.FitToContent()
	})
	return c
}

func onOff(what string, on bool) string {
	if on {
		return what
	}
	return what + " is off"
}

// swap opens another card from within one.
func (s *shell) swap(name string, open func() *card) {
	s.close()
	s.cardGone = ""
	s.toggle(name, open)
}

// level is a slider for something in percent that a program sets.
type level struct {
	*widgets.Slider
	want  chan int
	moved time.Time
}

func (s *shell) slider(name string, set func(percent int)) *level {
	l := &level{want: make(chan int, 1)}
	l.Slider = widgets.NewSlider(0, 100, 0, nil)
	l.Label, l.Step = name, 5
	l.Format = func(v float32) string { return strconv.Itoa(int(v+0.5)) + "%" }
	l.OnInput = func(v float32) {
		l.moved = time.Now()
		select { // only the last counts
		case <-l.want:
		default:
		}
		l.want <- int(v + 0.5)
	}
	go func() {
		for {
			select {
			case v := <-l.want:
				set(v)
			case <-time.After(10 * time.Minute): // the card is long gone
				return
			}
		}
	}()
	return l
}

// follow shows what was changed elsewhere, but not while it is being dragged.
func (l *level) follow(percent int) {
	if time.Since(l.moved) > time.Second && int(l.Value+0.5) != percent {
		l.SetValue(float32(max(percent, 0)))
	}
}

// player is a program that plays something.
type player struct {
	object    dbus.Object
	title, by string
	playing   bool
}

func (s *shell) players(tell func([]player)) {
	bus := s.bus
	if bus == nil {
		return
	}
	ctx, done := context.WithTimeout(context.Background(), 2*time.Second)
	defer done()
	names, _ := bus.ListNames(ctx)
	var found []player
	for _, n := range names {
		if !strings.HasPrefix(n, "org.mpris.MediaPlayer2.") || len(found) == 3 {
			continue
		}
		o := bus.Object(n, "/org/mpris/MediaPlayer2")
		all, err := o.GetAllProperties(ctx, "org.mpris.MediaPlayer2.Player")
		if err != nil {
			continue
		}
		var about map[string]dbus.Variant
		all["Metadata"].Store(&about)
		p := player{object: o, title: value[string](about["xesam:title"]), by: strings.Join(value[[]string](about["xesam:artist"]), ", "),
			playing: value[string](all["PlaybackStatus"]) == "Playing"}
		if p.title != "" {
			found = append(found, p)
		}
	}
	s.app.Post(func() { tell(found) })
}

func (s *shell) playerLine(p player) widget.Component {
	call := func(what string) {
		go func() {
			ctx, done := context.WithTimeout(context.Background(), 2*time.Second)
			defer done()
			p.object.Call(ctx, "org.mpris.MediaPlayer2.Player."+what)
		}()
	}
	mark := func() style.ToolIcon {
		if p.playing {
			return style.IconPause
		}
		return style.IconPlay
	}
	var play *tile
	play = newTile(mark(), "", "Play or pause", func() {
		call("PlayPause")
		p.playing = !p.playing
		play.set(mark(), "", "Play or pause")
	})
	title, by := label(p.title), muted(p.by)
	title.Truncate, by.Truncate = widgets.TruncateEnd, widgets.TruncateEnd
	l := line(4)
	l.AddFlex(column(0, title, by), 1)
	l.Add(newTile(style.IconPrevious, "", "Back", func() { call("Previous") }))
	l.Add(play)
	l.Add(newTile(style.IconNext, "", "Next", func() { call("Next") }))
	return l
}

// louder turns the sound up or down by a step.
func (s *shell) louder(up bool) {
	by := -5
	if up {
		by = 5
	}
	to := max(0, min(s.status.Volume+by, 100))
	s.status.Volume = to
	s.statusChanged()
	go s.machine.setVolume(to)
}
