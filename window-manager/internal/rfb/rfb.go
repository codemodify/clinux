// Package rfb is a VNC server: the Remote Framebuffer protocol, version 3.8 (RFC 6143),
// with its password (VNC Authentication), the Raw and Zlib encodings and the desktop's
// size told as it changes. It shows the pictures it is given, and passes on the keys and
// the pointer of the people who connect. It knows nothing of screens or windows.
//
// VNC's password check is weak and nothing it sends is encrypted: it is meant for a
// network one trusts, or through an SSH tunnel.
package rfb

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"crypto/des"
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"time"
)

// Input takes what the people connected do.
type Input interface {
	// Pointer is where the pointer is, in the picture's pixels, and which buttons are
	// down: 1 left, 2 middle, 4 right, 8 and 16 a step of the wheel up and down, 32 and
	// 64 left and right.
	Pointer(x, y int, buttons uint8)
	// Key is a key pressed or let go, as an X keysym.
	Key(keysym uint32, down bool)
	// Gone says that someone left: what they held is to be let go.
	Gone()
}

// Server shows its picture to everyone who connects with the password.
type Server struct {
	Name     string
	Password func() string // "" lets nobody in
	Input    Input

	mu       sync.Mutex
	changed  *sync.Cond
	pix      []byte // red, green, blue and one byte more for each pixel, row after row
	width    int
	height   int
	serial   uint64 // counts the pictures
	pictured bool   // a picture of this size came
	clients  map[*client]bool
	closed   bool
}

// New makes a server; Serve then takes the people who connect.
func New(name string, password func() string, input Input) *Server {
	s := &Server{Name: name, Password: password, Input: input, clients: map[*client]bool{}}
	s.changed = sync.NewCond(&s.mu)
	return s
}

// Serve answers each connection until the listener is closed.
func (s *Server) Serve(l net.Listener) error {
	for {
		conn, err := l.Accept()
		if err != nil {
			return err
		}
		go s.serve(conn)
	}
}

// Close ends every connection.
func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	for c := range s.clients {
		c.conn.Close()
	}
	s.changed.Broadcast()
	s.mu.Unlock()
}

// Wants says whether a picture would be looked at now.
func (s *Server) Wants() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.clients) > 0
}

// Put is the new picture: red first, 4 bytes a pixel.
func (s *Server) Put(pix []byte, stride int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	row := s.width * 4
	if row == 0 || stride < row || len(pix) < stride*(s.height-1)+row {
		return true
	}
	for y := range s.height {
		copy(s.pix[y*row:(y+1)*row], pix[y*stride:y*stride+row])
	}
	s.serial++
	s.pictured = true
	s.changed.Broadcast()
	return true
}

// Resize is the size of the pictures to come.
func (s *Server) Resize(width, height int) error {
	if width <= 0 || height <= 0 || width > 1<<15 || height > 1<<15 {
		return fmt.Errorf("rfb: a picture of %dx%d", width, height)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if width != s.width || height != s.height {
		s.width, s.height, s.pix = width, height, make([]byte, width*height*4)
		s.pictured = false // nothing is shown until a picture of this size comes
		s.serial++
		s.changed.Broadcast()
	}
	return nil
}

// PixelFormat is how a client wants its pixels (RFC 6143, 7.4).
type PixelFormat struct {
	BitsPerPixel, Depth             uint8
	BigEndian, TrueColour           bool
	RedMax, GreenMax, BlueMax       uint16
	RedShift, GreenShift, BlueShift uint8
}

// ours is what the server offers: 4 bytes, red lowest.
var ours = PixelFormat{BitsPerPixel: 32, Depth: 24, TrueColour: true, RedMax: 255, GreenMax: 255, BlueMax: 255, RedShift: 0, GreenShift: 8, BlueShift: 16}

func (p PixelFormat) bytes() []byte {
	b := make([]byte, 16)
	b[0], b[1] = p.BitsPerPixel, p.Depth
	if p.BigEndian {
		b[2] = 1
	}
	if p.TrueColour {
		b[3] = 1
	}
	binary.BigEndian.PutUint16(b[4:], p.RedMax)
	binary.BigEndian.PutUint16(b[6:], p.GreenMax)
	binary.BigEndian.PutUint16(b[8:], p.BlueMax)
	b[10], b[11], b[12] = p.RedShift, p.GreenShift, p.BlueShift
	return b
}

func readPixelFormat(b []byte) PixelFormat {
	return PixelFormat{BitsPerPixel: b[0], Depth: b[1], BigEndian: b[2] != 0, TrueColour: b[3] != 0,
		RedMax: binary.BigEndian.Uint16(b[4:]), GreenMax: binary.BigEndian.Uint16(b[6:]), BlueMax: binary.BigEndian.Uint16(b[8:]),
		RedShift: b[10], GreenShift: b[11], BlueShift: b[12]}
}

// Encodings, and the pseudo-encoding by which a client follows the desktop's size.
const (
	encRaw         = 0
	encZlib        = 6
	encDesktopSize = -223
)

type client struct {
	s      *Server
	conn   net.Conn
	in     *bufio.Reader
	format PixelFormat
	zlib   bool
	sizes  bool // it takes a new size

	mu          sync.Mutex // what follows, between the reader and the writer
	asked       bool       // an update was asked for
	full        bool       // all of it, not only what changed
	shownSerial uint64
	shown       []byte // the picture as the client has it, in our format
	shownW      int
	shownH      int

	deflate *zlib.Writer
	packed  bytes.Buffer
}

// challenge is VNC Authentication's question.
func challenge() ([]byte, error) {
	c := make([]byte, 16)
	_, err := rand.Read(c)
	return c, err
}

// Answer is what a client answers to the challenge with the password: the challenge
// encrypted by DES, with the password's first 8 bytes, each one's bits reversed, as key.
func Answer(password string, challenge []byte) []byte {
	key := make([]byte, 8)
	copy(key, password)
	for i, b := range key {
		var r byte
		for j := range 8 {
			if b&(1<<j) != 0 {
				r |= 0x80 >> j
			}
		}
		key[i] = r
	}
	block, _ := des.NewCipher(key)
	out := make([]byte, 16)
	block.Encrypt(out[:8], challenge[:8])
	block.Encrypt(out[8:], challenge[8:16])
	return out
}

func (s *Server) serve(conn net.Conn) {
	defer conn.Close()
	c := &client{s: s, conn: conn, in: bufio.NewReader(conn), format: ours}
	if err := c.greet(); err != nil {
		log.Printf("vnc %s: %v", conn.RemoteAddr(), err)
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.clients[c] = true
	s.mu.Unlock()
	log.Printf("vnc: %s connected", conn.RemoteAddr())
	done := make(chan struct{})
	go func() { c.write(); close(done) }()
	err := c.read()
	conn.Close()
	s.mu.Lock()
	delete(s.clients, c)
	s.changed.Broadcast()
	s.mu.Unlock()
	<-done
	if s.Input != nil {
		s.Input.Gone()
	}
	log.Printf("vnc: %s left: %v", conn.RemoteAddr(), err)
}

// greet agrees on the version, checks the password, and says what the desktop is.
func (c *client) greet() error {
	c.conn.SetDeadline(time.Now().Add(30 * time.Second))
	defer c.conn.SetDeadline(time.Time{})
	if _, err := io.WriteString(c.conn, "RFB 003.008\n"); err != nil {
		return err
	}
	version := make([]byte, 12)
	if _, err := io.ReadFull(c.in, version); err != nil {
		return err
	}
	var major, minor int
	if _, err := fmt.Sscanf(string(version), "RFB %03d.%03d\n", &major, &minor); err != nil || major != 3 {
		return fmt.Errorf("a client of version %q", version)
	}
	old := minor < 7
	if old { // 3.3: the server says the one way
		if err := binary.Write(c.conn, binary.BigEndian, uint32(2)); err != nil {
			return err
		}
	} else {
		if _, err := c.conn.Write([]byte{1, 2}); err != nil {
			return err
		}
		chosen, err := c.in.ReadByte()
		if err != nil {
			return err
		}
		if chosen != 2 {
			return fmt.Errorf("it chose security type %d", chosen)
		}
	}
	question, err := challenge()
	if err != nil {
		return err
	}
	if _, err := c.conn.Write(question); err != nil {
		return err
	}
	answer := make([]byte, 16)
	if _, err := io.ReadFull(c.in, answer); err != nil {
		return err
	}
	password := ""
	if c.s.Password != nil {
		password = c.s.Password()
	}
	if password == "" || subtle.ConstantTimeCompare(answer, Answer(password, question)) != 1 {
		time.Sleep(time.Second) // a guesser waits
		binary.Write(c.conn, binary.BigEndian, uint32(1))
		if minor >= 8 {
			why := "Wrong password"
			binary.Write(c.conn, binary.BigEndian, uint32(len(why)))
			io.WriteString(c.conn, why)
		}
		return errors.New("wrong password")
	}
	if err := binary.Write(c.conn, binary.BigEndian, uint32(0)); err != nil {
		return err
	}
	if _, err := c.in.ReadByte(); err != nil { // shared or not: everyone shares
		return err
	}
	c.s.mu.Lock()
	w, h := c.s.width, c.s.height
	c.s.mu.Unlock()
	init := make([]byte, 0, 24+len(c.s.Name))
	init = binary.BigEndian.AppendUint16(init, uint16(w))
	init = binary.BigEndian.AppendUint16(init, uint16(h))
	init = append(init, ours.bytes()...)
	init = binary.BigEndian.AppendUint32(init, uint32(len(c.s.Name)))
	init = append(init, c.s.Name...)
	c.shownW, c.shownH = w, h
	_, err = c.conn.Write(init)
	return err
}

// read takes the client's messages.
func (c *client) read() error {
	head := make([]byte, 20)
	for {
		kind, err := c.in.ReadByte()
		if err != nil {
			return err
		}
		switch kind {
		case 0: // SetPixelFormat
			if _, err := io.ReadFull(c.in, head[:19]); err != nil {
				return err
			}
			f := readPixelFormat(head[3:19])
			if !f.TrueColour || f.BitsPerPixel != 8 && f.BitsPerPixel != 16 && f.BitsPerPixel != 32 {
				return fmt.Errorf("pixels of %d bits, true colour %v", f.BitsPerPixel, f.TrueColour)
			}
			c.mu.Lock()
			c.format, c.full, c.shown = f, true, nil
			c.mu.Unlock()
		case 2: // SetEncodings
			if _, err := io.ReadFull(c.in, head[:3]); err != nil {
				return err
			}
			n := int(binary.BigEndian.Uint16(head[1:3]))
			list := make([]byte, 4*n)
			if _, err := io.ReadFull(c.in, list); err != nil {
				return err
			}
			c.mu.Lock()
			c.zlib, c.sizes = false, false
			for i := range n {
				switch int32(binary.BigEndian.Uint32(list[4*i:])) {
				case encZlib:
					c.zlib = true
				case encDesktopSize:
					c.sizes = true
				}
			}
			c.mu.Unlock()
		case 3: // FramebufferUpdateRequest
			if _, err := io.ReadFull(c.in, head[:9]); err != nil {
				return err
			}
			c.s.mu.Lock()
			c.mu.Lock()
			c.asked = true
			if head[0] == 0 {
				c.full = true
			}
			c.mu.Unlock()
			c.s.changed.Broadcast()
			c.s.mu.Unlock()
		case 4: // KeyEvent
			if _, err := io.ReadFull(c.in, head[:7]); err != nil {
				return err
			}
			if c.s.Input != nil {
				c.s.Input.Key(binary.BigEndian.Uint32(head[3:7]), head[0] != 0)
			}
		case 5: // PointerEvent
			if _, err := io.ReadFull(c.in, head[:5]); err != nil {
				return err
			}
			if c.s.Input != nil {
				c.s.Input.Pointer(int(binary.BigEndian.Uint16(head[1:3])), int(binary.BigEndian.Uint16(head[3:5])), head[0])
			}
		case 6: // ClientCutText: not taken, for now
			if _, err := io.ReadFull(c.in, head[:7]); err != nil {
				return err
			}
			n := int64(binary.BigEndian.Uint32(head[3:7]))
			if n > 1<<24 {
				return errors.New("a clipboard too big")
			}
			if _, err := io.CopyN(io.Discard, c.in, n); err != nil {
				return err
			}
		default:
			return fmt.Errorf("a message of kind %d", kind)
		}
	}
}

// tile is the side of the squares compared to find what changed.
const tile = 64

type rect struct{ x, y, w, h int }

// write sends an update each time one is asked for and there is something new.
func (c *client) write() {
	s := c.s
	for {
		s.mu.Lock()
		for !s.closed && s.clients[c] && !c.ready() {
			s.changed.Wait()
		}
		if s.closed || !s.clients[c] {
			s.mu.Unlock()
			return
		}
		w, h, serial := s.width, s.height, s.serial
		pix := append([]byte(nil), s.pix...)
		s.mu.Unlock()
		if err := c.update(pix, w, h, serial); err != nil {
			c.conn.Close()
			return
		}
	}
}

// ready says, with the server held, whether an update can be sent now.
func (c *client) ready() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.asked && c.s.pictured && (c.full || c.shownSerial != c.s.serial)
}

func (c *client) update(pix []byte, w, h int, serial uint64) error {
	c.mu.Lock()
	full, format, sizes, compress := c.full, c.format, c.sizes, c.zlib
	c.asked, c.full, c.shownSerial = false, false, serial
	c.mu.Unlock()
	var out bytes.Buffer
	var rects []rect
	resized := w != c.shownW || h != c.shownH
	if resized && !sizes {
		return errors.New("the desktop changed size, and the client can not follow")
	}
	if resized || full || c.shown == nil {
		rects = []rect{{0, 0, w, h}}
	} else {
		rects = changed(c.shown, pix, w, h)
	}
	count := len(rects)
	if resized {
		count++
	}
	out.Write([]byte{0, 0})
	binary.Write(&out, binary.BigEndian, uint16(count))
	if resized {
		header(&out, rect{0, 0, w, h}, encDesktopSize)
		c.shownW, c.shownH = w, h
	}
	for _, r := range rects {
		data := convert(pix, w, r, format)
		if compress {
			if c.deflate == nil {
				c.deflate, _ = zlib.NewWriterLevel(&c.packed, zlib.BestSpeed)
			}
			c.packed.Reset()
			c.deflate.Write(data)
			c.deflate.Flush()
			header(&out, r, encZlib)
			binary.Write(&out, binary.BigEndian, uint32(c.packed.Len()))
			out.Write(c.packed.Bytes())
		} else {
			header(&out, r, encRaw)
			out.Write(data)
		}
	}
	c.shown = pix
	_, err := c.conn.Write(out.Bytes())
	return err
}

func header(out *bytes.Buffer, r rect, encoding int32) {
	binary.Write(out, binary.BigEndian, [4]uint16{uint16(r.x), uint16(r.y), uint16(r.w), uint16(r.h)})
	binary.Write(out, binary.BigEndian, encoding)
}

// changed finds the squares that differ, joined along each row.
func changed(was, now []byte, w, h int) []rect {
	var out []rect
	for y := 0; y < h; y += tile {
		th := min(tile, h-y)
		start := -1
		for x := 0; x <= w; x += tile {
			differs := false
			if x < w {
				tw := min(tile, w-x)
				for row := y; row < y+th && !differs; row++ {
					i := (row*w + x) * 4
					differs = !bytes.Equal(was[i:i+tw*4], now[i:i+tw*4])
				}
			}
			switch {
			case differs && start < 0:
				start = x
			case !differs && start >= 0:
				out = append(out, rect{start, y, min(x, w) - start, th})
				start = -1
			}
		}
	}
	return out
}

// convert gives a part of the picture in the client's pixels.
func convert(pix []byte, w int, r rect, f PixelFormat) []byte {
	size := int(f.BitsPerPixel) / 8
	out := make([]byte, 0, r.w*r.h*size)
	same := f == ours || f.BitsPerPixel == 32 && !f.BigEndian && f.RedMax == 255 && f.GreenMax == 255 && f.BlueMax == 255 &&
		f.RedShift == 0 && f.GreenShift == 8 && f.BlueShift == 16
	for y := r.y; y < r.y+r.h; y++ {
		row := pix[(y*w+r.x)*4 : (y*w+r.x+r.w)*4]
		if same {
			out = append(out, row...)
			continue
		}
		for i := 0; i < len(row); i += 4 {
			v := uint32(row[i])*uint32(f.RedMax)/255<<f.RedShift |
				uint32(row[i+1])*uint32(f.GreenMax)/255<<f.GreenShift |
				uint32(row[i+2])*uint32(f.BlueMax)/255<<f.BlueShift
			switch size {
			case 1:
				out = append(out, byte(v))
			case 2:
				if f.BigEndian {
					out = binary.BigEndian.AppendUint16(out, uint16(v))
				} else {
					out = binary.LittleEndian.AppendUint16(out, uint16(v))
				}
			default:
				if f.BigEndian {
					out = binary.BigEndian.AppendUint32(out, v)
				} else {
					out = binary.LittleEndian.AppendUint32(out, v)
				}
			}
		}
	}
	return out
}
