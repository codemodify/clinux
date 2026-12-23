package main

import (
	"context"
	"errors"
	"html"
	"log"
	"regexp"
	"strings"
	"time"

	paint2d "goframework.io/graphics-paint2d"
	dbus "goframework.io/system-dbus"
)

// notice is something an app wants to tell.
type notice struct {
	id      uint32
	app     string
	icon    string // the name of a picture
	picture *picture
	title   string
	body    string
	choices []choice
	urgent  bool
	passing bool // not to be kept
	stays   time.Duration
	at      time.Time
	to      func(id string) // a choice was made
	closed  func(why uint32)
}

type choice struct{ id, label string }

const notifications = "org.freedesktop.Notifications"

// serveNotices is how apps tell things, as on every other desktop.
func (s *shell) serveNotices(bus *dbus.Conn) error {
	const path = dbus.ObjectPath("/org/freedesktop/Notifications")
	err := bus.Export(path, dbus.Interface{Name: notifications, Methods: map[string]any{
		"GetServerInformation": func() (string, string, string, string) { return "clinux-shell", "clinux", "1", "1.2" },
		"GetCapabilities": func() []string {
			return []string{"actions", "body", "icon-static", "persistence"}
		},
		"Notify": func(app string, old uint32, icon, title, body string, actions []string, hints map[string]dbus.Variant, expire int32) uint32 {
			n := notice{app: app, icon: icon, title: plain(title), body: plain(body), at: time.Now(), stays: 7 * time.Second}
			if expire > 0 {
				n.stays = max(time.Duration(expire)*time.Millisecond, time.Second)
			}
			for i := 0; i+1 < len(actions); i += 2 {
				n.choices = append(n.choices, choice{actions[i], plain(actions[i+1])})
			}
			n.urgent = value[byte](hints["urgency"]) == 2
			n.passing = value[bool](hints["transient"])
			if n.urgent && expire <= 0 {
				n.stays = 0
			}
			entry := value[string](hints["desktop-entry"])
			if n.icon == "" {
				n.icon = entry
			}
			for _, name := range []string{"image-path", "image_path"} {
				if v := value[string](hints[name]); v != "" {
					n.icon = v
				}
			}
			n.icon = strings.TrimPrefix(n.icon, "file://")
			for _, name := range []string{"image-data", "image_data", "icon_data"} {
				if v, ok := hints[name]; ok && n.picture == nil {
					n.picture = dots(v)
				}
			}
			got := make(chan uint32, 1)
			s.app.Post(func() {
				if n.app == "" || n.icon == "" {
					if a := s.appOf(entry); a != nil {
						n.app, n.icon = a.Name, a.Icon
					}
				}
				n.to = func(id string) { bus.Emit(path, notifications+".ActionInvoked", n.id, id) }
				n.closed = func(why uint32) { bus.Emit(path, notifications+".NotificationClosed", n.id, why) }
				got <- s.notify(&n, old)
			})
			return <-got
		},
		"CloseNotification": func(id uint32) { s.app.Post(func() { s.unnotify(id, 3) }) },
	}, Signals: []dbus.SignalInfo{
		{Name: "NotificationClosed", Args: []dbus.ArgInfo{{Name: "id", Type: "u"}, {Name: "reason", Type: "u"}}},
		{Name: "ActionInvoked", Args: []dbus.ArgInfo{{Name: "id", Type: "u"}, {Name: "action_key", Type: "s"}}},
	}})
	if err != nil {
		return err
	}
	return ours(bus, notifications)
}

// ours takes a name on the bus, also from a program that had it before us.
func ours(bus *dbus.Conn, name string) error {
	ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	r, err := bus.RequestName(ctx, name, dbus.NameReplaceExisting|dbus.NameDoNotQueue)
	if err == nil && r != dbus.RequestNamePrimaryOwner && r != dbus.RequestNameAlreadyOwner {
		err = errors.New("another program is " + name)
	}
	return err
}

var tags = regexp.MustCompile(`</?[a-zA-Z][^<>]*>`)

// plain takes the markup out of a text.
func plain(s string) string {
	if len(s) > 4000 {
		s = s[:4000]
	}
	return strings.TrimSpace(html.UnescapeString(tags.ReplaceAllString(strings.ToValidUTF8(s, ""), "")))
}

// dots reads a picture sent as such.
func dots(v dbus.Variant) *picture {
	var p struct {
		W, H, Stride  int32
		Alpha         bool
		Bits, Samples int32
		Data          []byte
	}
	if err := v.Store(&p); err != nil || p.W <= 0 || p.H <= 0 || p.W > 2048 || p.H > 2048 || p.Bits != 8 || p.Samples != 3 && p.Samples != 4 ||
		p.Stride < p.W*p.Samples || int(p.Stride)*int(p.H-1)+int(p.W*p.Samples) > len(p.Data) {
		return nil
	}
	img := paint2d.NewImage(int(p.W), int(p.H))
	for y := range int(p.H) {
		for x := range int(p.W) {
			from := p.Data[y*int(p.Stride)+x*int(p.Samples):]
			a := uint32(255)
			if p.Samples == 4 {
				a = uint32(from[3])
			}
			to := img.Pix[y*img.RowStride()+4*x:]
			for i := range 3 {
				to[i] = byte(uint32(from[i]) * a / 255)
			}
			to[3] = byte(a)
		}
	}
	return &picture{image: img}
}

// notify shows a notice, in place of an old one if it has its number.
func (s *shell) notify(n *notice, old uint32) uint32 {
	if old != 0 && s.noticeWith(old) != nil {
		n.id = old
		s.hideNotice(old)
		s.notices = without(s.notices, old)
	} else {
		s.lastNotice++
		n.id = s.lastNotice
	}
	s.notices = append([]*notice{n}, s.notices...)
	if len(s.notices) > 50 {
		last := s.notices[50]
		s.unnotify(last.id, 1)
	}
	if s.shows(n) {
		s.showNotice(n)
	} else if n.passing {
		s.unnotify(n.id, 1)
	}
	s.noticesChanged()
	return n.id
}

func without(all []*notice, id uint32) []*notice {
	var out []*notice
	for _, n := range all {
		if n.id != id {
			out = append(out, n)
		}
	}
	return out
}

func (s *shell) noticeWith(id uint32) *notice {
	for _, n := range s.notices {
		if n.id == id {
			return n
		}
	}
	return nil
}

// unnotify removes a notice. why is 1 for old, 2 for the person, 3 for the app.
func (s *shell) unnotify(id, why uint32) {
	n := s.noticeWith(id)
	if n == nil {
		return
	}
	s.hideNotice(id)
	s.notices = without(s.notices, id)
	if n.closed != nil {
		n.closed(why)
	}
	s.noticesChanged()
}

func (s *shell) choose(n *notice, id string) {
	if n.to != nil {
		n.to(id)
	}
	s.unnotify(n.id, 2)
}

func (s *shell) clearNotices() {
	for len(s.notices) > 0 {
		s.unnotify(s.notices[0].id, 2)
	}
}

// tell is a notice of our own, from what app names: Screenshots.
func (s *shell) tell(app, title, body, icon string, choices []choice, to func(string)) {
	s.notify(&notice{app: app, title: title, body: body, icon: icon, choices: choices, to: to, at: time.Now(), stays: 7 * time.Second}, 0)
}

func (s *shell) connectBus() {
	bus, err := dbus.ConnectSessionBus(context.Background())
	if err != nil {
		log.Printf("no notifications and no tray: %v", err)
		return
	}
	if err := s.serveNotices(bus); err != nil {
		log.Printf("notifications: %v", err)
	}
	s.serveTray(bus)
	s.listenLaunchers(bus)
	s.followMedia(bus)
	if err := s.servePortal(bus); err != nil {
		log.Printf("the desktop portal: %v", err)
	}
	s.app.Post(func() { s.bus = bus })
}
