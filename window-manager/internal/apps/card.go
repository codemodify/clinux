package apps

import (
	"encoding/binary"
	"image"
	"log"
	"syscall"

	"github.com/codemodify/codalinux/window-manager/internal/wire"
	paint2d "goframework.io/graphics-paint2d"
	wayland "goframework.io/system-wayland"
)

// Card is the graphics card, for pictures that apps leave in its memory.
type Card interface {
	// Node is the number of the card's device file.
	Node() uint64
	Formats() []paint2d.FrameFormat
	// Try says whether the card can read a picture.
	Try(b *paint2d.FrameBuffer) error
	// Draw draws part of a picture into an area.
	Draw(c *paint2d.Context, b *paint2d.FrameBuffer, part, to paint2d.Rect)
	// Drop says that a picture is not needed any more.
	Drop(b *paint2d.FrameBuffer)
	// Changed says the app has drawn the picture anew.
	Changed(b *paint2d.FrameBuffer)
}

// What zwp_linux_buffer_params_v1's error event can say.
const (
	cardUsed    = 0
	cardPlane   = 1
	cardTwice   = 2
	cardMissing = 3
	cardFormat  = 4
	cardSize    = 5
	cardOutside = 6
	cardBroken  = 7
)

const maxSide = 16384 // of a picture, in pixels

// opaque tells the formats without transparency.
func opaque(fourcc uint32) bool { return byte(fourcc) == 'X' }

// Share lets apps leave pictures in the card's memory. It is called before apps connect.
func (d *Desk) Share(card Card) error {
	formats := card.Formats()
	if len(formats) == 0 {
		return nil
	}
	var table, all []byte // of formats with their layouts in memory, and of places in it
	for _, f := range formats {
		for _, m := range f.Modifiers {
			all = binary.NativeEndian.AppendUint16(all, uint16(len(table)/16))
			table = binary.NativeEndian.AppendUint32(table, f.Fourcc)
			table = binary.NativeEndian.AppendUint32(table, 0)
			table = binary.NativeEndian.AppendUint64(table, m)
		}
	}
	file, err := sealed("formats", table)
	if err != nil {
		return err
	}
	d.card = card
	d.formats, d.formatsSize, d.formatsAll = file, uint32(len(table)), all
	d.Server.Add("zwp_linux_dmabuf_v1", 5, d.bindCard)
	return nil
}

func (d *Desk) bindCard(o *wire.Object) {
	if o.Version < 4 {
		for _, f := range d.card.Formats() {
			if o.Version < 3 {
				o.Send("format", f.Fourcc)
				continue
			}
			for _, m := range f.Modifiers {
				o.Send("modifier", f.Fourcc, uint32(m>>32), uint32(m))
			}
		}
	}
	o.Handle = func(r *wire.Request) {
		switch r.Name {
		case "create_params":
			d.newParts(r.Made(0))
		case "get_default_feedback", "get_surface_feedback":
			f, node := r.Made(0), binary.NativeEndian.AppendUint64(nil, d.card.Node())
			f.Send("format_table", wayland.FD(int(d.formats.Fd())), d.formatsSize)
			f.Send("main_device", node)
			f.Send("tranche_target_device", node)
			f.Send("tranche_flags", uint32(0))
			f.Send("tranche_formats", d.formatsAll)
			f.Send("tranche_done")
			f.Send("done")
		}
	}
}

// newParts collects the parts of a picture until the app makes it one.
func (d *Desk) newParts(o *wire.Object) {
	var planes [4]*paint2d.FramePlane
	var modifier uint64
	used := false
	drop := func() {
		for i, p := range planes {
			if p != nil {
				syscall.Close(p.FD)
				planes[i] = nil
			}
		}
	}
	o.Gone = drop
	o.Handle = func(r *wire.Request) {
		if r.Name == "destroy" {
			return
		}
		if used {
			o.Error(cardUsed, "the picture is made already")
			return
		}
		if r.Name == "add" {
			i, m := r.Uint(1), uint64(r.Uint(4))<<32|uint64(r.Uint(5))
			switch {
			case i >= uint32(len(planes)):
				o.Error(cardPlane, "there is no part %d", i)
			case planes[i] != nil:
				o.Error(cardTwice, "part %d is there already", i)
			default:
				planes[i] = &paint2d.FramePlane{FD: r.FD(0), Offset: r.Uint(2), Stride: r.Uint(3)}
				modifier = m
			}
			return
		}
		now, at := r.Name == "create_immed", 0
		if now {
			at = 1
		} else if r.Name != "create" {
			return
		}
		used = true
		width, height, fourcc, flags := r.Int(at), r.Int(at+1), r.Uint(at+2), r.Uint(at+3)
		b := &paint2d.FrameBuffer{Width: width, Height: height, Fourcc: fourcc, Modifier: modifier}
		for i, p := range planes {
			if p == nil {
				continue
			}
			if i != len(b.Planes) {
				o.Error(cardMissing, "part %d is missing", len(b.Planes))
				return
			}
			b.Planes = append(b.Planes, *p)
		}
		if len(b.Planes) == 0 {
			o.Error(cardMissing, "the picture has no parts")
			return
		}
		if width <= 0 || height <= 0 || width > maxSide || height > maxSide {
			o.Error(cardSize, "a picture of %dx%d", width, height)
			return
		}
		if !d.knows(fourcc, modifier) {
			o.Error(cardFormat, "format %#x with layout %#x is not offered", fourcc, modifier)
			return
		}
		for i, p := range b.Planes {
			end := uint64(p.Offset) + uint64(p.Stride)
			if i == 0 { // other parts may have fewer rows
				end = uint64(p.Offset) + uint64(p.Stride)*uint64(height)
			}
			size, err := syscall.Seek(p.FD, 0, 2)
			if err == nil && (uint64(p.Offset) >= uint64(size) || modifier == paint2d.DRMFormatModLinear && end > uint64(size)) {
				o.Error(cardOutside, "part %d is outside its memory", i)
				return
			}
		}
		d.pictures++
		b.ID = d.pictures
		err := d.card.Try(b)
		if flags != 0 {
			d.card.Drop(b)
			err = syscall.ENOTSUP // upside down or woven from two halves
		}
		if err != nil {
			log.Printf("a picture of an app: %v", err)
			if now {
				o.Error(cardBroken, "the card cannot read the picture")
			} else {
				o.Send("failed")
			}
			return
		}
		planes = [4]*paint2d.FramePlane{} // now the picture's
		made := (*wire.Object)(nil)
		if now {
			made = r.Made(0)
		} else {
			made = o.Client.New("wl_buffer", 1)
		}
		p := &buffer{object: made, shared: b, width: width, height: height, opaque: opaque(fourcc), uses: 1}
		made.Data = p
		made.Gone = func() { d.unuse(p) }
		if !now {
			o.Send("created", made)
		}
	}
}

func (d *Desk) knows(fourcc uint32, modifier uint64) bool {
	for _, f := range d.card.Formats() {
		if f.Fourcc != fourcc {
			continue
		}
		for _, m := range f.Modifiers {
			if m == modifier {
				return true
			}
		}
	}
	return false
}

// unuse ends one use of a picture in the card's memory: by the app, or by a surface. The
// app may paint it again when no surface shows it.
func (d *Desk) unuse(b *buffer) {
	b.uses--
	if b.uses == 1 && b.object.Alive() {
		b.object.Send("release")
	}
	if b.uses == 0 {
		d.card.Drop(b.shared)
		for _, p := range b.shared.Planes {
			syscall.Close(p.FD)
		}
	}
}

// show makes b the picture of the surface; nil for none in the card's memory.
func (s *Surface) show(b *buffer) {
	if b != nil {
		b.uses++
	}
	if s.shared != nil {
		s.desk.unuse(s.shared)
	}
	if s.shared = b; b != nil {
		s.image = nil
		if s.desk.card != nil {
			s.desk.card.Changed(b.shared)
		}
	}
}

// drawn says whether the surface has a picture.
func (s *Surface) drawn() bool { return s.image != nil || s.shared != nil }

// pixels is the size of the picture.
func (s *Surface) pixels() image.Point {
	switch {
	case s.shared != nil:
		return image.Pt(s.shared.width, s.shared.height)
	case s.image != nil:
		return image.Pt(s.image.Width, s.image.Height)
	}
	return image.Point{}
}

func (s *Surface) draw(c *paint2d.Context, to paint2d.Rect) {
	if s.shared != nil {
		s.desk.card.Draw(c, s.shared.shared, s.part(), to)
	} else if s.image != nil {
		c.DrawImageRect(s.image, s.part(), to)
	}
}
