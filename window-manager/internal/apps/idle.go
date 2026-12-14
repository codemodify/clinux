package apps

import (
	"time"

	"github.com/codemodify/codalinux/window-manager/internal/wire"
)

// rest knows since when nobody has touched the machine.
type rest struct {
	touched time.Time // the last key, click or movement
	kept    time.Time // the last moment an app kept the screen on
	waits   map[*wait]bool
	keeps   map[*wire.Object]*Surface // what keeps the screen on while it is seen
}

// wait is a program's wish to hear when nobody was there for a while.
type wait struct {
	say    func(idle bool)
	after  time.Duration
	always bool // a film that plays is no reason to wait longer
	told   bool
}

func (d *Desk) bindRest(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "get_idle_notification" && r.Name != "get_input_idle_notification" {
			return
		}
		made := r.Made(0)
		made.Gone = d.wait(&wait{after: max(time.Duration(r.Uint(1))*time.Millisecond, time.Millisecond), always: r.Name == "get_input_idle_notification",
			say: func(idle bool) { made.Send(map[bool]string{true: "idled", false: "resumed"}[idle]) }})
	}
}

func (d *Desk) wait(w *wait) (end func()) {
	d.rest.waits[w] = true
	return func() { delete(d.rest.waits, w) }
}

// WhenIdle calls say when nobody was there for a while, and again when somebody is. A
// film that plays counts as somebody. end ends that.
func (d *Desk) WhenIdle(after time.Duration, say func(idle bool)) (end func()) {
	return d.wait(&wait{after: after, say: say})
}

func (d *Desk) bindKeeps(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "create_inhibitor" {
			return
		}
		made := r.Made(0)
		d.rest.keeps[made] = surfaceOf(r.Other(1))
		made.Gone = func() { delete(d.rest.keeps, made) }
	}
}

// Kept says whether an app that is seen keeps the screen on, such as a film.
func (d *Desk) Kept() bool {
	for _, s := range d.rest.keeps {
		if s.object.Alive() && s.drawn() && len(s.on) > 0 {
			return true
		}
	}
	return false
}

// Touched says that somebody used the keyboard or the mouse.
func (d *Desk) Touched(now time.Time) {
	d.rest.touched = now
	for w := range d.rest.waits {
		if w.told {
			w.told = false
			w.say(false)
		}
	}
}

// Rest tells those who wait that nobody is there, and gives the time until it must be
// called again, or 0 if it need not be.
func (d *Desk) Rest(now time.Time) time.Duration {
	if d.Kept() {
		d.rest.kept = now
	}
	var next time.Duration
	for w := range d.rest.waits {
		if w.told {
			continue
		}
		since := d.rest.touched
		if !w.always && d.rest.kept.After(since) {
			since = d.rest.kept
		}
		left := w.after - now.Sub(since)
		if left <= 0 {
			w.told = true
			w.say(true)
		} else if next == 0 || left < next {
			next = left
		}
	}
	return next
}
