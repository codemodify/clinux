package rdp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
)

// read takes the client's PDUs once it is logged on: slow-path ones in TPKTs, and
// fast-path input.
func (c *client) read() error {
	for {
		first, err := c.in.Peek(1)
		if err != nil {
			return err
		}
		if first[0] == 3 {
			p, err := readTPKT(c.in)
			if err != nil {
				return err
			}
			if err := c.slowPath(p); err != nil {
				return err
			}
			continue
		}
		if err := c.fastPath(); err != nil {
			return err
		}
	}
}

func (c *client) slowPath(p []byte) error {
	if len(p) < 4 {
		return errors.New("an MCS PDU too short")
	}
	mcs := p[3:]
	switch mcs[0] >> 2 {
	case 8: // Disconnect Provider Ultimatum
		return io.EOF
	case 25:
	default:
		return nil
	}
	if len(mcs) < 5 || binary.BigEndian.Uint16(mcs[3:]) != ioChannel {
		return nil // a virtual channel: none is offered
	}
	data, err := sendDataRequest(mcs)
	if err != nil {
		return err
	}
	if len(data) < 6 {
		return nil
	}
	if binary.LittleEndian.Uint16(data[2:])&0xf != 7 || len(data) < 18 {
		return nil // Confirm Active and the like: what it confirms is not needed
	}
	body := data[18:]
	switch data[14] { // pduType2
	case 0x1f: // Synchronize
		return c.sendData(ioChannel, shareData(0x1f, le16(le16(nil, 1), serverChannel)))
	case 0x14: // Control
		if len(body) < 2 {
			return nil
		}
		switch binary.LittleEndian.Uint16(body) {
		case 4: // Cooperate
			return c.sendData(ioChannel, shareData(0x14, le32(le16(le16(nil, 4), 0), 0)))
		case 1: // Request Control
			if err := c.sendData(ioChannel, shareData(0x14, le32(le16(le16(nil, 2), userChannel), serverChannel))); err != nil {
				return err
			}
			c.s.mu.Lock()
			again := c.shownSize != [2]int{} // a reactivation: no font list comes
			c.s.mu.Unlock()
			if again {
				return c.activate()
			}
		}
	case 0x27: // Font List
		if err := c.sendData(ioChannel, shareData(0x28, le16(le16(le16(le16(nil, 0), 0), 3), 4))); err != nil {
			return err
		}
		return c.activate()
	case 0x1c: // Input
		if len(body) < 4 {
			return nil
		}
		n, events := int(binary.LittleEndian.Uint16(body)), body[4:]
		for range n {
			if len(events) < 12 {
				break
			}
			e := events[4:12]
			flags, a, b := binary.LittleEndian.Uint16(e[2:]), binary.LittleEndian.Uint16(e[4:]), binary.LittleEndian.Uint16(e[6:])
			switch binary.LittleEndian.Uint16(e) {
			case 0x0004: // scancode: flags 0x0100 extended, 0x0200 extended1, 0x8000 released
				c.scancode(byte(a), flags&0x8000 != 0, flags&0x0100 != 0, flags&0x0200 != 0)
			case 0x8001:
				c.mouse(flags, int(a), int(b))
			case 0x8002:
				c.mouseX(flags, int(a), int(b))
			}
			events = events[12:]
		}
	case 0x21: // Refresh Rect
		c.s.mu.Lock()
		c.full = true
		c.s.changed.Broadcast()
		c.s.mu.Unlock()
	case 0x23: // Suppress Output
		if len(body) >= 1 {
			c.s.mu.Lock()
			c.paused, c.full = body[0] == 0, true
			c.s.changed.Broadcast()
			c.s.mu.Unlock()
		}
	case 0x24: // Shutdown Request: the client is closing
		return io.EOF
	}
	return nil
}

// activate starts the updates, with the whole picture.
func (c *client) activate() error {
	c.s.mu.Lock()
	c.active, c.full = true, true
	c.s.changed.Broadcast()
	c.s.mu.Unlock()
	// The client's own pointer is shown, which moves at once.
	return c.send([]byte{0x00, 0x80, 0x06, 0x06, 0x00, 0x00})
}

func (c *client) fastPath() error {
	head := make([]byte, 2)
	if _, err := io.ReadFull(c.in, head); err != nil {
		return err
	}
	n, used := int(head[1]), 2
	if n&0x80 != 0 {
		b, err := c.in.ReadByte()
		if err != nil {
			return err
		}
		n, used = (n&0x7f)<<8|int(b), 3
	}
	if n < used {
		return errors.New("a fast-path PDU too short")
	}
	body := make([]byte, n-used)
	if _, err := io.ReadFull(c.in, body); err != nil {
		return err
	}
	if head[0]>>6 != 0 {
		return errors.New("encrypted fast-path input")
	}
	count := int(head[0]>>2) & 0xf
	if count == 0 && len(body) > 0 {
		count, body = int(body[0]), body[1:]
	}
	for range count {
		if len(body) < 1 {
			return nil
		}
		flags, code := body[0]&0x1f, body[0]>>5
		body = body[1:]
		need := map[byte]int{0: 1, 1: 6, 2: 6, 3: 0, 4: 2, 5: 6, 6: 4}[code]
		if len(body) < need {
			return nil
		}
		e := body[:need]
		body = body[need:]
		switch code {
		case 0: // scancode: 1 released, 2 extended, 4 extended1
			c.scancode(e[0], flags&1 != 0, flags&2 != 0, flags&4 != 0)
		case 1:
			c.mouse(binary.LittleEndian.Uint16(e), int(binary.LittleEndian.Uint16(e[2:])), int(binary.LittleEndian.Uint16(e[4:])))
		case 2:
			c.mouseX(binary.LittleEndian.Uint16(e), int(binary.LittleEndian.Uint16(e[2:])), int(binary.LittleEndian.Uint16(e[4:])))
		}
	}
	return nil
}

// extended are the keys with the E0 prefix, as Linux names them.
var extended = map[byte]uint32{
	0x1c: 96, 0x1d: 97, 0x35: 98, 0x37: 99, 0x38: 100, 0x46: 119, 0x47: 102, 0x48: 103, 0x49: 104,
	0x4b: 105, 0x4d: 106, 0x4f: 107, 0x50: 108, 0x51: 109, 0x52: 110, 0x53: 111, 0x5b: 125, 0x5c: 126, 0x5d: 127,
}

// scancode passes a key on: a PC's set 1 scancode is Linux's key code, but for the E0
// keys and Pause.
func (c *client) scancode(code byte, released, ext, ext1 bool) {
	in := c.s.Input
	if in == nil {
		return
	}
	switch {
	case ext1:
		if code == 0x1d {
			in.Key(119, !released) // Pause
		}
	case ext:
		if k, ok := extended[code]; ok {
			in.Key(k, !released)
		}
	case code > 0 && code < 0x80:
		in.Key(uint32(code), !released)
	}
}

func (c *client) mouse(flags uint16, x, y int) {
	in := c.s.Input
	if in == nil {
		return
	}
	if flags&0x0300 == 0 && flags&0x0400 == 0 {
		in.Move(x, y)
	}
	down := flags&0x8000 != 0
	for bit, code := range map[uint16]uint32{0x1000: 0x110, 0x2000: 0x111, 0x4000: 0x112} {
		if flags&bit != 0 {
			in.Button(code, down)
		}
	}
	if flags&0x0600 != 0 {
		v := int(flags & 0x1ff)
		if flags&0x0100 != 0 {
			v -= 0x200
		}
		if flags&0x0400 != 0 {
			in.Wheel(v, 0)
		} else {
			in.Wheel(0, -v)
		}
	}
}

func (c *client) mouseX(flags uint16, x, y int) {
	in := c.s.Input
	if in == nil {
		return
	}
	in.Move(x, y)
	down := flags&0x8000 != 0
	if flags&1 != 0 {
		in.Button(0x113, down)
	}
	if flags&2 != 0 {
		in.Button(0x114, down)
	}
}

// tile is the side of the squares compared to find what changed.
const tile = 64

// write sends what changed while the client is shown the screen.
func (c *client) write() {
	s := c.s
	for {
		s.mu.Lock()
		for !s.closed && s.clients[c] && !c.due() {
			s.changed.Wait()
		}
		if s.closed || !s.clients[c] {
			s.mu.Unlock()
			return
		}
		w, h, serial, full := s.width, s.height, s.serial, c.full
		resized := c.shownSize != [2]int{} && c.shownSize != [2]int{w, h}
		pix := append([]byte(nil), s.pix...)
		c.full = false
		s.mu.Unlock()
		var err error
		if resized {
			// Deactivate All, then the capabilities again with the new size.
			c.shown = nil
			if err = c.sendData(ioChannel, shareControl(6, append(le16(le32(nil, shareID), 1), 0))); err == nil {
				err = c.demandActive()
			}
			s.mu.Lock()
			c.shownSize = [2]int{w, h}
			s.mu.Unlock()
		} else {
			err = c.update(pix, w, h, full)
			s.mu.Lock()
			c.serial, c.shownSize = serial, [2]int{w, h}
			s.mu.Unlock()
		}
		if err != nil {
			c.conn.Close()
			return
		}
	}
}

// due says, with the server held, whether something is to be sent.
func (c *client) due() bool {
	s := c.s
	if !c.active || c.paused || !s.ready {
		return false
	}
	return c.full || c.serial != s.serial || c.shownSize != [2]int{s.width, s.height}
}

// update sends the squares that changed, or all of them.
func (c *client) update(pix []byte, w, h int, full bool) error {
	if len(c.shown) != len(pix) {
		full = true
	}
	var out bytes.Buffer
	for y := 0; y < h; y += tile {
		for x := 0; x < w; x += tile {
			tw, th := min(tile, w-x), min(tile, h-y)
			if !full && same(c.shown, pix, w, x, y, tw, th) {
				continue
			}
			bitmap(&out, pix, w, x, y, tw, th)
			if out.Len() >= 1<<16 {
				if err := c.send(out.Bytes()); err != nil {
					return err
				}
				out.Reset()
			}
		}
	}
	c.shown = pix
	if out.Len() == 0 {
		return nil
	}
	return c.send(out.Bytes())
}

func same(was, now []byte, w, x, y, tw, th int) bool {
	for row := y; row < y+th; row++ {
		at := (row*w + x) * 4
		if !bytes.Equal(was[at:at+tw*4], now[at:at+tw*4]) {
			return false
		}
	}
	return true
}

// bitmap writes a fast-path update of one uncompressed square, its rows bottom up.
func bitmap(out *bytes.Buffer, pix []byte, w, x, y, tw, th int) {
	size := tw * th * 4
	data := le16(le16(nil, 1), 1) // a bitmap update, one rectangle
	data = le16(le16(le16(le16(data, x), y), x+tw-1), y+th-1)
	data = le16(le16(le16(le16(le16(data, tw), th), 32), 0), size)
	total := 3 + 3 + len(data) + size
	out.Write([]byte{0x00, byte(total>>8) | 0x80, byte(total), 0x01})
	out.Write(binary.LittleEndian.AppendUint16(nil, uint16(len(data)+size)))
	out.Write(data)
	for row := y + th - 1; row >= y; row-- {
		at := (row*w + x) * 4
		out.Write(pix[at : at+tw*4])
	}
}
