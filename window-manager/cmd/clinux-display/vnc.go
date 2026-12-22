package main

import (
	"fmt"
	"log"
	"net"
	"sync/atomic"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/apps"
	"github.com/codemodify/clinux/window-manager/internal/input"
	"github.com/codemodify/clinux/window-manager/internal/rfb"
	"github.com/codemodify/clinux/window-manager/internal/setup"
)

// vnc shows the main screen to VNC viewers, and takes their pointer and keys, while the
// owner wants it (Settings › System › Remote Shell Graphics). The firewall lets them in
// from other machines only if the machine's owner opens VNC's port too.
type vnc struct {
	server   *rfb.Server
	listener net.Listener
	film     *apps.Streamed
	screen   string // the one filmed
	password atomic.Pointer[string]
	held     uint8             // the buttons down
	keys     map[uint32]uint32 // keysyms down, and the keys pressed for them
	start    time.Time
}

// applyRemote starts or stops VNC as the settings say, and films the main screen.
func (d *display) applyRemote() {
	r := d.settings.Remote
	if r == nil || !r.VNC {
		d.stopVNC()
		return
	}
	if d.vnc == nil {
		l, err := net.Listen("tcp", fmt.Sprintf(":%d", setup.VNCPort))
		if err != nil {
			log.Printf("vnc: %v", err) // another desktop on this machine has it
			return
		}
		v := &vnc{listener: l, keys: map[uint32]uint32{}, start: time.Now()}
		v.server = rfb.New("Coda Linux", func() string { return *v.password.Load() }, &vncInput{d})
		d.vnc = v
		go v.server.Serve(l)
		log.Printf("vnc: on port %d", setup.VNCPort)
	}
	v := d.vnc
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
		film = d.desk.StreamFilm(0, main, true, v.server, func() {
			if d.vnc == v && v.film == film {
				v.film = nil // the screen is gone; the next setup films the main one
			}
		})
		v.film = film
	}
}

func (d *display) stopVNC() {
	v := d.vnc
	if v == nil {
		return
	}
	d.vnc = nil
	if v.film != nil {
		v.film.Stop()
	}
	v.listener.Close()
	v.server.Close()
	d.letGo(v)
	log.Printf("vnc: off")
}

// letGo lets go of what the viewers held.
func (d *display) letGo(v *vnc) {
	now := v.now()
	for bit, code := range vncButtons {
		if v.held&(1<<bit) != 0 {
			d.desk.Button(now, code, false)
		}
	}
	v.held = 0
	for sym, code := range v.keys {
		d.desk.Key(now, code, false)
		delete(v.keys, sym)
	}
}

func (v *vnc) now() uint32 { return uint32(time.Since(v.start).Milliseconds()) }

// vncButtons are the buttons of VNC's first three bits: left, middle, right.
var vncButtons = []uint32{0x110, 0x112, 0x111}

// vncInput passes what the viewers do to the display's own loop.
type vncInput struct{ d *display }

func (in *vncInput) Pointer(x, y int, buttons uint8) {
	in.d.saved <- func() { in.d.vncPointer(x, y, buttons) }
}

func (in *vncInput) Key(sym uint32, down bool) {
	in.d.saved <- func() { in.d.vncKey(sym, down) }
}

func (in *vncInput) Gone() {
	in.d.saved <- func() {
		if in.d.vnc != nil {
			in.d.letGo(in.d.vnc)
		}
	}
}

func (d *display) vncPointer(x, y int, buttons uint8) {
	v := d.vnc
	if v == nil || v.film == nil {
		return
	}
	var on *screen
	for _, s := range d.screens {
		if s.is.Name == v.screen {
			on = s
		}
	}
	size, ok := d.desk.StreamSize(0, v.screen)
	if on == nil || !ok || size.X == 0 || size.Y == 0 {
		return
	}
	now, area := v.now(), on.is.Area()
	d.desk.Point(now, float64(area.Min.X)+float64(x)*float64(area.Dx())/float64(size.X), float64(area.Min.Y)+float64(y)*float64(area.Dy())/float64(size.Y))
	for bit, code := range vncButtons {
		if was, is := v.held&(1<<bit) != 0, buttons&(1<<bit) != 0; was != is {
			d.desk.Button(now, code, is)
		}
	}
	// The wheel is a button pressed for each step: 8 up, 16 down, 32 left, 64 right.
	for bit, step := range []struct {
		x, y float64
	}{{0, -120}, {0, 120}, {-120, 0}, {120, 0}} {
		if buttons&(8<<bit) != 0 && v.held&(8<<bit) == 0 {
			d.desk.Scroll(input.Event{Kind: input.Scroll, Time: now, Source: input.Wheel, X: step.x, Y: step.y, Across: step.x != 0, Along: step.y != 0})
		}
	}
	v.held = buttons
	d.light()
}

func (d *display) vncKey(sym uint32, down bool) {
	v := d.vnc
	if v == nil {
		return
	}
	now := v.now()
	if !down {
		if code, ok := v.keys[sym]; ok {
			delete(v.keys, sym)
			d.desk.Key(now, code, false)
		}
		return
	}
	code := d.desk.KeyFor(sym)
	if code == 0 {
		return // no key of this layout types it
	}
	if _, ok := v.keys[sym]; ok {
		d.desk.Key(now, code, false) // pressed again without being let go: a repeat
	}
	v.keys[sym] = code
	d.desk.Key(now, code, true)
	d.light()
}
