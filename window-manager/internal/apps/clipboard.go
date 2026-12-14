package apps

import (
	"slices"
	"syscall"

	"github.com/codemodify/codalinux/window-manager/internal/wire"
	wayland "goframework.io/system-wayland"
)

// clip is something an app offers to others, in one or more forms.
type clip struct {
	object  *wire.Object
	forms   []string
	actions uint32 // what may be done with it when it is dragged
	carry   *carry // it is being dragged, or was
}

// board has what was copied last, or marked last. The app it came from keeps the content,
// and is asked for it when another app pastes.
type board struct {
	devices []*wire.Object
	content *clip
	offers  string // the interface of an offer to an app
}

func (d *Desk) bindClipboard(o *wire.Object) { d.bindBoard(o, &d.copies) }

// bindMarks is for the text that was marked last, pasted with the middle button.
func (d *Desk) bindMarks(o *wire.Object) { d.bindBoard(o, &d.marks) }

func (d *Desk) bindBoard(o *wire.Object, b *board) {
	o.Handle = func(r *wire.Request) {
		switch r.Name {
		case "create_data_source", "create_source":
			d.newClip(r.Made(0), b)
		case "get_data_device", "get_device":
			made := r.Made(0)
			b.devices = append(b.devices, made)
			made.Gone = func() { b.devices = without(b.devices, made) }
			made.Handle = func(r *wire.Request) {
				switch r.Name {
				case "set_selection":
					d.setClip(b, r)
				case "start_drag":
					d.startCarry(r)
				}
			}
			if d.keys.focus != nil && d.keys.focus.object.Client == made.Client {
				b.offer(made)
			}
		}
	}
}

func (d *Desk) newClip(o *wire.Object, b *board) {
	c := &clip{object: o, actions: wayland.WlDataDeviceManagerDndActionCopy}
	o.Data = c
	o.Handle = func(r *wire.Request) {
		switch r.Name {
		case "offer":
			if !slices.Contains(c.forms, r.Text(0)) {
				c.forms = append(c.forms, r.Text(0))
			}
		case "set_actions":
			c.actions = r.Uint(0)
		}
	}
	o.Gone = func() {
		if b.content == c {
			d.put(b, nil)
		}
		if c.carry != nil {
			c.carry.lost()
		}
	}
}

func (d *Desk) setClip(b *board, r *wire.Request) {
	var c *clip
	if o := r.Other(0); o != nil {
		c = o.Data.(*clip)
	}
	// Only the app being typed in may copy.
	if d.keys.focus == nil || d.keys.focus.object.Client != r.Object.Client {
		if c != nil {
			c.object.Send("cancelled")
		}
		return
	}
	d.put(b, c)
}

func (d *Desk) put(b *board, c *clip) {
	old := b.content
	if old == c {
		return
	}
	b.content = c
	if old != nil {
		old.object.Send("cancelled")
	}
	d.offerFocused(b)
}

// offerFocused tells the app being typed in what it could paste.
func (d *Desk) offerFocused(b *board) {
	if d.keys.focus == nil {
		return
	}
	for _, o := range b.devices {
		if o.Client == d.keys.focus.object.Client {
			b.offer(o)
		}
	}
}

func (b *board) offer(device *wire.Object) {
	c := b.content
	if c == nil {
		device.Send("selection", (*wire.Object)(nil))
		return
	}
	o := device.Client.New(b.offers, device.Version)
	o.Handle = func(r *wire.Request) { c.request(r) }
	device.Send("data_offer", o)
	for _, form := range c.forms {
		o.Send("offer", form)
	}
	device.Send("selection", o)
}

// request passes on that another app wants the content.
func (c *clip) request(r *wire.Request) {
	if r.Name == "receive" {
		fd := r.FD(1)
		c.object.Send("send", r.Text(0), wayland.FD(fd)) // nothing when the source is gone
		syscall.Close(fd)
	}
}
