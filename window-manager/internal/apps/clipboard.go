package apps

import (
	"slices"
	"syscall"

	"github.com/codemodify/codalinux/window-manager/internal/wire"
	wayland "goframework.io/system-wayland"
)

// clip is something an app offers to others, in one or more forms.
type clip struct {
	object *wire.Object // wl_data_source
	forms  []string
}

// clipboard is what was copied last. The app it came from keeps the content, and is
// asked for it when another app pastes.
type clipboard struct {
	devices []*wire.Object
	content *clip
}

func (d *Desk) bindClipboard(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		made := r.Made(0)
		switch r.Name {
		case "create_data_source":
			c := &clip{object: made}
			made.Data = c
			made.Handle = func(r *wire.Request) {
				if r.Name == "offer" && !slices.Contains(c.forms, r.Text(0)) {
					c.forms = append(c.forms, r.Text(0))
				}
			}
			made.Gone = func() {
				if d.clipboard.content == c {
					d.copied(nil)
				}
			}
		case "get_data_device":
			d.clipboard.devices = append(d.clipboard.devices, made)
			made.Gone = func() { d.clipboard.devices = without(d.clipboard.devices, made) }
			made.Handle = d.clipRequest
			if d.keys.focus != nil && d.keys.focus.object.Client == made.Client {
				d.offer(made)
			}
		}
	}
}

func (d *Desk) clipRequest(r *wire.Request) {
	switch r.Name {
	case "set_selection":
		// Only the app being typed in may copy.
		if d.keys.focus == nil || d.keys.focus.object.Client != r.Object.Client {
			if o := r.Other(0); o != nil {
				o.Send("cancelled")
			}
			return
		}
		var c *clip
		if o := r.Other(0); o != nil {
			c = o.Data.(*clip)
		}
		d.copied(c)
	case "start_drag":
		if o := r.Other(0); o != nil { // dragging between apps comes later
			o.Send("cancelled")
		}
	}
}

func (d *Desk) copied(c *clip) {
	old := d.clipboard.content
	if old == c {
		return
	}
	d.clipboard.content = c
	if old != nil {
		old.object.Send("cancelled")
	}
	d.offerFocused()
}

// offerFocused tells the app being typed in what it could paste.
func (d *Desk) offerFocused() {
	if d.keys.focus == nil {
		return
	}
	for _, o := range d.clipboard.devices {
		if o.Client == d.keys.focus.object.Client {
			d.offer(o)
		}
	}
}

func (d *Desk) offer(device *wire.Object) {
	c := d.clipboard.content
	if c == nil {
		device.Send("selection", (*wire.Object)(nil))
		return
	}
	o := device.Client.New("wl_data_offer", device.Version)
	o.Handle = func(r *wire.Request) {
		if r.Name != "receive" {
			return
		}
		fd := r.FD(1)
		c.object.Send("send", r.Text(0), wayland.FD(fd)) // nothing when the source is gone
		syscall.Close(fd)
	}
	device.Send("data_offer", o)
	for _, form := range c.forms {
		o.Send("offer", form)
	}
	device.Send("selection", o)
}
