package main

import (
	"github.com/codemodify/clinux/window-manager/internal/talk"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/style"
)

// A small card for one topic, from its part of the panel or its keys: sound
// (Super+Alt+V), the network (Super+Alt+N), and power with brightness (Super+Alt+B).
// Quick settings has them all.
func (s *shell) topic(name string) *card {
	more := func(area, text string) *tile {
		return newTile(style.IconSettings, text, "", func() { s.close(); s.run(talk.Settings, area) })
	}
	var all *widgets.FlexBox
	var update func()
	switch name {
	case "sound":
		if !s.status.Sound {
			return nil
		}
		mute := newTile(style.IconVolume, "", "Sound on or off", func() { go s.machine.mute() })
		volume := s.slider("Volume", func(v int) { s.machine.setVolume(v) })
		row := line(6, mute)
		row.AddFlex(volume, 1)
		media := column(4)
		all = column(10, heading("Sound"), row, media, widgets.NewSeparator(), more("sound", "Sound settings"))
		update = func() {
			mute.set(s.status.speaker(), "", "Sound on or off")
			volume.follow(s.status.Volume)
		}
		go s.players(func(found []player) {
			if s.card == nil || s.card.name != "topic sound" {
				return
			}
			for _, p := range found {
				media.Add(s.playerLine(p))
			}
			media.RequestLayout()
			s.card.win.FitToContent()
		})
	case "network":
		big := func(do func()) *tile {
			t := newTile(0, "", "", do)
			t.height, t.width, t.widest, t.side = 44, 300, 300, 18
			return t
		}
		now := big(func() { s.close(); s.run(talk.Settings, "network") })
		wifi := big(func() { go s.machine.power("net.connman.iwd", "net.connman.iwd.Device", !s.status.WifiOn) })
		all = column(10, heading("Network"), now, wifi, widgets.NewSeparator(), more("network", "Network settings"))
		update = func() {
			mark, text := s.status.network()
			now.set(mark, text, "Open the network settings")
			now.flag(&now.on, s.status.Net != "")
			show(wifi, s.status.HasWifi)
			wifi.set(markWifi[3], onOff("Wi-Fi", s.status.WifiOn), "Wi-Fi on or off")
			wifi.flag(&wifi.on, s.status.WifiOn)
		}
	case "power":
		power := label("")
		light := s.slider("Brightness", func(v int) { s.machine.setLight(v) })
		lightLine := line(6, newTile(markSun, "", "Brightness of the screen", nil))
		lightLine.AddFlex(light, 1)
		all = column(10, heading("Power"), power, lightLine, widgets.NewSeparator(), more("power", "Power settings"))
		update = func() {
			power.Text = "Plugged in"
			if s.status.Battery >= 0 {
				power.Text = s.status.power()
			}
			if lightLine.Visible() != (s.status.Light >= 0) {
				lightLine.SetVisible(s.status.Light >= 0)
				lightLine.RequestLayout()
			}
			light.follow(s.status.Light)
		}
		s.machine.look("power")
	default:
		return nil
	}
	update()
	c := s.show(340, 200, s.atEnd, all, nil)
	if c != nil {
		c.update = update
	}
	return c
}
