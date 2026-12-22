package main

import (
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/apps"
	"github.com/codemodify/clinux/window-manager/internal/input"
	"github.com/codemodify/clinux/window-manager/internal/rdp"
	"github.com/codemodify/clinux/window-manager/internal/setup"
)

// applyRemote shows the desktop over VNC and RDP as the owner wants.
func (d *display) applyRemote() {
	d.applyVNC()
	d.applyRDP()
}

func (d *display) stopRemote() {
	d.stopVNC()
	d.stopRDP()
}

// rdpServing shows the main screen to Remote Desktop clients. Their own pointer is
// shown, so the screen is filmed without ours.
type rdpServing struct {
	server   *rdp.Server
	listener net.Listener
	film     *apps.Streamed
	screen   string
	password atomic.Pointer[string]
	held     map[uint32]bool // keys and buttons down
	start    time.Time
}

func (d *display) applyRDP() {
	r := d.settings.Remote
	if r == nil || !r.RDP {
		d.stopRDP()
		return
	}
	if d.rdp == nil {
		folder, err := stateFolder()
		if err != nil {
			log.Printf("rdp: %v", err)
			return
		}
		name, _ := os.Hostname()
		cert, err := rdp.Certificate(filepath.Join(folder, "rdp.pem"), name)
		if err != nil {
			log.Printf("rdp: its certificate: %v", err)
			return
		}
		l, err := net.Listen("tcp", fmt.Sprintf(":%d", setup.RDPPort))
		if err != nil {
			log.Printf("rdp: %v", err) // another desktop on this machine has it
			return
		}
		v := &rdpServing{listener: l, held: map[uint32]bool{}, start: time.Now()}
		v.server = rdp.New(cert, func() string { return *v.password.Load() }, &rdpInput{d})
		d.rdp = v
		go v.server.Serve(l)
		log.Printf("rdp: on port %d", setup.RDPPort)
	}
	v := d.rdp
	v.password.Store(&r.Password)
	if len(d.screens) == 0 {
		return
	}
	if main := d.screens[0].is.Name; v.film == nil || v.screen != main {
		if v.film != nil {
			v.film.Stop()
		}
		v.screen = main
		var film *apps.Streamed
		film = d.desk.StreamFilm(0, main, false, v.server, func() {
			if d.rdp == v && v.film == film {
				v.film = nil
			}
		})
		v.film = film
	}
}

func (d *display) stopRDP() {
	v := d.rdp
	if v == nil {
		return
	}
	d.rdp = nil
	if v.film != nil {
		v.film.Stop()
	}
	v.listener.Close()
	v.server.Close()
	d.rdpLetGo(v)
	log.Printf("rdp: off")
}

func (d *display) rdpLetGo(v *rdpServing) {
	now := uint32(time.Since(v.start).Milliseconds())
	for code := range v.held {
		if code >= 0x110 && code < 0x120 {
			d.desk.Button(now, code, false)
		} else {
			d.desk.Key(now, code, false)
		}
		delete(v.held, code)
	}
}

// rdpInput passes what the client does to the display's own loop.
type rdpInput struct{ d *display }

func (in *rdpInput) do(f func(v *rdpServing, now uint32)) {
	d := in.d
	d.saved <- func() {
		if v := d.rdp; v != nil {
			f(v, uint32(time.Since(v.start).Milliseconds()))
		}
	}
}

func (in *rdpInput) Move(x, y int) {
	d := in.d
	in.do(func(v *rdpServing, now uint32) {
		for _, s := range d.screens {
			if s.is.Name != v.screen {
				continue
			}
			size, ok := d.desk.StreamSize(0, v.screen)
			if !ok || size.X == 0 || size.Y == 0 {
				return
			}
			area := s.is.Area()
			d.desk.Point(now, float64(area.Min.X)+float64(x)*float64(area.Dx())/float64(size.X), float64(area.Min.Y)+float64(y)*float64(area.Dy())/float64(size.Y))
		}
	})
}

func (in *rdpInput) Button(code uint32, down bool) {
	in.do(func(v *rdpServing, now uint32) {
		if v.held[code] == down {
			return
		}
		if down {
			v.held[code] = true
		} else {
			delete(v.held, code)
		}
		in.d.desk.Button(now, code, down)
		in.d.light()
	})
}

func (in *rdpInput) Wheel(dx, dy int) {
	in.do(func(v *rdpServing, now uint32) {
		in.d.desk.Scroll(input.Event{Kind: input.Scroll, Time: now, Source: input.Wheel, X: float64(dx), Y: float64(dy), Across: dx != 0, Along: dy != 0})
	})
}

func (in *rdpInput) Key(code uint32, down bool) {
	in.do(func(v *rdpServing, now uint32) {
		if !down && !v.held[code] {
			return
		}
		if down {
			v.held[code] = true
		} else {
			delete(v.held, code)
		}
		in.d.desk.Key(now, code, down)
		in.d.light()
	})
}

func (in *rdpInput) Gone() { in.do(func(v *rdpServing, _ uint32) { in.d.rdpLetGo(v) }) }
