package apps

import (
	"io"
	"os"
	"slices"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/codemodify/clinux/window-manager/internal/wire"
	wayland "goframework.io/system-wayland"
)

// clip is something an app offers to others, in one or more forms.
type clip struct {
	object  *wire.Object
	forms   []string
	actions uint32 // what may be done with it when it is dragged
	carry   *carry // it is being dragged, or was
	text    string // of our own, when there is no object
	picture []byte // of our own, a PNG, in place of text
}

// own makes a clip of text that the display itself has.
func own(text string) *clip {
	return &clip{forms: []string{"text/plain;charset=utf-8", "UTF8_STRING", "text/plain", "TEXT", "STRING"}, text: text}
}

// ownPicture makes a clip of a picture that the display itself has: a PNG.
func ownPicture(png []byte) *clip { return &clip{forms: []string{"image/png"}, picture: png} }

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
			var left *clip // the text stays when its app has ended
			if b == &d.copies && c.text != "" {
				left = own(c.text)
			}
			d.put(b, left)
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
	if old != nil && old.object != nil {
		old.object.Send("cancelled")
	}
	d.offerFocused(b)
	if b == &d.copies {
		d.keep(c)
	}
}

// Copy puts text on the clipboard, for an app to paste.
func (d *Desk) Copy(text string) { d.put(&d.copies, own(text)) }

// CopyPicture puts a picture on the clipboard, a PNG, for an app to paste: a picture of
// the screen, as it is taken.
func (d *Desk) CopyPicture(png []byte) { d.put(&d.copies, ownPicture(png)) }

// Kept is text that was copied, read from its app.
type Kept struct {
	from *clip
	Text string
}

// keep reads what was copied, if it is text, so that it is there when the app has ended
// and in the list of what was copied before. Passwords are left alone.
func (d *Desk) keep(c *clip) {
	if c == nil || c.object == nil || d.Copies == nil || slices.Contains(c.forms, "x-kde-passwordManagerHint") {
		return
	}
	form := ""
	for _, f := range []string{"text/plain;charset=utf-8", "UTF8_STRING", "text/plain"} {
		if slices.Contains(c.forms, f) {
			form = f
			break
		}
	}
	from, to, err := os.Pipe()
	if form == "" || err != nil {
		return
	}
	defer to.Close()
	c.object.Send("send", form, wayland.FD(to.Fd()))
	go func() {
		defer from.Close()
		from.SetReadDeadline(time.Now().Add(3 * time.Second))
		const most = 1 << 20
		text, err := io.ReadAll(io.LimitReader(from, most+1))
		if err == nil && len(text) > 0 && len(text) <= most && utf8.Valid(text) {
			d.Copies <- Kept{c, string(text)}
		}
	}()
}

// Keep takes up what came through Copies. It is false if something else was copied since.
func (d *Desk) Keep(k Kept) bool {
	if d.copies.content != k.from {
		return false
	}
	k.from.text = k.Text
	return true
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
		if c.object == nil {
			to := os.NewFile(uintptr(fd), "paste")
			go func() { // the app reads when it likes
				defer to.Close()
				to.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if c.picture != nil {
					to.Write(c.picture)
					return
				}
				io.WriteString(to, c.text)
			}()
			return
		}
		c.object.Send("send", r.Text(0), wayland.FD(fd)) // nothing when the source is gone
		syscall.Close(fd)
	}
}
