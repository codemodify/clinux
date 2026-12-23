package main

import (
	"strings"

	"github.com/codemodify/clinux/window-manager/internal/talk"
	"goframework.io/desktop-ui/style"
)

// command is something of the system the launcher finds by its words: "lock",
// "screenshot", "wifi settings".
type command struct {
	title, detail string
	words         string // more it is found by
	mark          style.ToolIcon
	do            func(s *shell)
}

// settingsPages are Settings' pages, by system-config's IDs, and the words they are
// known by.
var settingsPages = [][3]string{
	{"about", "About this machine", "system version hardware"},
	{"health", "Health", "logs errors problems"},
	{"keyboard", "Keyboard", "layout repeat"},
	{"mouse", "Mouse", "pointer speed"},
	{"touchpad", "Touchpad", "tap scroll"},
	{"monitors", "Monitors", "display screen resolution scale night"},
	{"network", "Network", "wifi wi-fi ethernet internet"},
	{"vpn", "VPN", "wireguard openvpn"},
	{"bluetooth", "Bluetooth", "headphones pair"},
	{"sound", "Sound", "volume speakers microphone audio"},
	{"disks", "Disks", "storage space clean"},
	{"printers", "Printers", "print scanner"},
	{"power", "Power", "battery sleep suspend"},
	{"theme", "Theme", "dark light colour color accent look"},
	{"wallpaper", "Wallpaper", "background"},
	{"fonts", "Fonts", "text size"},
	{"shortcuts", "Keyboard shortcuts", "keys hotkeys"},
	{"panel", "Panel", "bar taskbar dock"},
	{"applets", "Panel add-ons", "applets widgets"},
	{"notifications", "Notifications", "do not disturb"},
	{"lock", "Lock screen", "screensaver"},
	{"accessibility", "Accessibility", "zoom contrast sticky keys"},
	{"language", "Languages", "region formats input"},
	{"permissions", "App permissions", "sandbox"},
	{"privacy", "Privacy", "camera microphone location"},
	{"defaults", "Default apps", "browser open with"},
	{"login", "Run at login", "startup autostart"},
	{"time", "Date and time", "clock timezone"},
	{"users", "Users", "accounts password"},
	{"updates", "Updates", "upgrade"},
	{"encryption", "Disk encryption", "password"},
	{"firewall", "Firewall", "ports"},
	{"remote", "Remote shell", "ssh"},
	{"services", "Services", "daemons"},
}

func commands() []command {
	all := []command{
		{"Lock the screen", "Super+L", "lock", style.IconLock, func(s *shell) { s.send(talk.Order{Lock: true}) }},
		{"Leave", "Sleep, restart, shut down or log out", "logout log out shutdown power off reboot restart sleep suspend", markPower, func(s *shell) { s.do("leave") }},
		{"A picture of the screen", "Print", "screenshot", style.IconImage, func(s *shell) { s.do("picture screen") }},
		{"A picture of a part of the screen", "Shift+Print", "screenshot area region", style.IconImage, func(s *shell) { s.do("picture area") }},
		{"Record the screen, or stop", "Ctrl+Print", "screen recording video capture record", style.IconVideo, func(s *shell) { s.do("record screen") }},
		{"Do not disturb, on or off", "", "notifications quiet silence", style.IconBellOff, func(s *shell) { s.setQuiet(!s.quiet) }},
		{"Focus for 25 minutes", "Notifications wait", "focus timer pomodoro", style.IconClock, func(s *shell) { s.startFocus(25) }},
		{"Keyboard on the screen", "", "osk onscreen", style.IconKeyboard, func(s *shell) { s.toggleScreenKeys() }},
		{"What was copied", "Super+V", "clipboard history", style.IconCopy, func(s *shell) { s.do("clipboard") }},
		{"Emoji", "Super+period", "emoji smiley symbols", style.IconEmoji, func(s *shell) { s.do("emoji") }},
		{"Keyboard shortcuts", "Super+/", "keys help", style.IconKeyboard, func(s *shell) { s.do("keys") }},
	}
	for _, p := range settingsPages {
		id := p[0]
		all = append(all, command{p[1], "Settings", "settings " + p[2], style.IconSettings, func(s *shell) { s.run(talk.Settings, id) }})
	}
	return all
}

// findCommands are those whose title or words begin with each word typed.
func findCommands(typed string) []command {
	words := strings.Fields(strings.ToLower(typed))
	if len(words) == 0 {
		return nil
	}
	var out []command
	for _, c := range commands() {
		known := strings.Fields(strings.ToLower(c.title + " " + c.words))
		all := true
		for _, w := range words {
			found := false
			for _, k := range known {
				if strings.HasPrefix(k, w) {
					found = true
					break
				}
			}
			all = all && found
		}
		if all {
			out = append(out, c)
		}
	}
	return out[:min(len(out), 6)]
}
