package apps

import (
	"crypto/rand"
	"time"

	"github.com/codemodify/codalinux/window-manager/internal/wire"
)

const (
	passLasts = 30 * time.Second
	maxPasses = 64
	passUsed  = 0 // what xdg_activation_token_v1's error event can say
)

// pass lets one window come to the front. An app that the user is using may make one and
// hand it to another, as when a link is clicked.
type pass struct {
	text string
	ends time.Time
}

// Pass makes one for a program that the user has started.
func (d *Desk) Pass() string {
	p := pass{rand.Text(), time.Now().Add(passLasts)}
	if d.passes = append(d.passes, p); len(d.passes) > maxPasses {
		d.passes = d.passes[1:]
	}
	return p.text
}

// admits uses up a pass.
func (d *Desk) admits(text string) bool {
	for i, p := range d.passes {
		if p.text == text {
			d.passes = append(d.passes[:i:i], d.passes[i+1:]...)
			return time.Now().Before(p.ends)
		}
	}
	return false
}

func (d *Desk) bindActivation(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		switch r.Name {
		case "get_activation_token":
			made, used := r.Made(0), false
			made.Handle = func(r *wire.Request) {
				if r.Name == "destroy" {
					return
				}
				if used {
					made.Error(passUsed, "the token is made already")
					return
				}
				if r.Name != "commit" {
					return
				}
				used = true
				text := rand.Text() // which opens nothing
				if f := d.keys.focus; f != nil && f.object.Client == made.Client {
					text = d.Pass()
				}
				made.Send("done", text)
			}
		case "activate":
			top, _ := surfaceOf(r.Other(1)).top()
			sh, ok := top.role.(*shell)
			if !ok || sh.window == nil || !d.admits(r.Text(0)) || !sh.window.shown {
				return
			}
			if d.Report != nil {
				d.wish(sh.window, "activate", true)
			} else {
				d.Activate(sh.window)
			}
		}
	}
}
