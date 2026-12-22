// Package rdp is an RDP server ([MS-RDPBCGR]): Windows' Remote Desktop Connection,
// FreeRDP and Remmina see the pictures it is given and pass on the keys and the pointer
// of the person connected. The connection is TLS, with the server's own certificate; the
// password comes in it, in the client's logon information (no NLA yet). Pictures are
// sent as uncompressed bitmaps of the squares that changed, by fast-path updates.
//
// It knows nothing of screens or windows: Put, Resize and Wants are those of the
// window manager's film streams.
package rdp

import (
	"bufio"
	"bytes"
	"crypto/subtle"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"time"
	"unicode/utf16"
)

// Input takes what the person connected does: keys and buttons as Linux input codes.
type Input interface {
	Move(x, y int)                 // the pointer, in the picture's pixels
	Button(code uint32, down bool) // BTN_LEFT and the like
	Wheel(dx, dy int)              // 120 for a step, down and right positive
	Key(code uint32, down bool)    // KEY_A and the like
	Gone()                         // someone left: what they held is to be let go
}

// Server shows its picture to everyone who connects with the password.
type Server struct {
	Password func() string // "" lets nobody in
	Input    Input
	tls      *tls.Config

	mu      sync.Mutex
	changed *sync.Cond
	pix     []byte // blue, green, red and one byte more for each pixel, as RDP has them
	width   int
	height  int
	serial  uint64
	ready   bool // a picture of this size came
	clients map[*client]bool
	closed  bool
}

// New makes a server with the TLS certificate it shows.
func New(cert tls.Certificate, password func() string, input Input) *Server {
	s := &Server{Password: password, Input: input, clients: map[*client]bool{},
		tls: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}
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
	defer s.mu.Unlock()
	s.closed = true
	for c := range s.clients {
		c.conn.Close()
	}
	s.changed.Broadcast()
}

// Wants says whether a picture would be looked at now.
func (s *Server) Wants() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.clients {
		if c.active {
			return true
		}
	}
	return false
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
		from, to := pix[y*stride:y*stride+row], s.pix[y*row:(y+1)*row]
		for i := 0; i < row; i += 4 {
			to[i], to[i+1], to[i+2], to[i+3] = from[i+2], from[i+1], from[i], 0xff
		}
	}
	s.serial++
	s.ready = true
	s.changed.Broadcast()
	return true
}

// Resize is the size of the pictures to come.
func (s *Server) Resize(width, height int) error {
	if width <= 0 || height <= 0 || width > 8192 || height > 8192 {
		return fmt.Errorf("rdp: a picture of %dx%d", width, height)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if width != s.width || height != s.height {
		s.width, s.height, s.pix = width, height, make([]byte, width*height*4)
		s.ready = false
		s.serial++
		s.changed.Broadcast()
	}
	return nil
}

// The ids of the MCS channels.
const (
	userBase      = 1001
	ioChannel     = 1003
	userChannel   = 1007
	serverChannel = 1002 // the pduSource of what the server sends
	shareID       = 0x103ea
)

type client struct {
	s      *Server
	conn   net.Conn
	in     *bufio.Reader
	out    sync.Mutex // whole PDUs at a time
	asked  uint32     // the protocols the client asked for
	joined []uint16   // its static channels

	// With the server held:
	active    bool // the screen is shown
	full      bool // the next update is the whole picture
	paused    bool // the client asked for no updates (minimised)
	size      [2]int
	shown     []byte
	shownSize [2]int
	serial    uint64
	held      map[uint32]bool // keys and buttons down
}

func (s *Server) serve(raw net.Conn) {
	c := &client{s: s, conn: raw, held: map[uint32]bool{}}
	raw.SetDeadline(time.Now().Add(30 * time.Second))
	who := raw.RemoteAddr()
	err := c.connect()
	if err != nil {
		raw.Close()
		log.Printf("rdp: %s: %v", who, err)
		return
	}
	c.conn.SetDeadline(time.Time{})
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		c.conn.Close()
		return
	}
	s.clients[c] = true
	s.mu.Unlock()
	log.Printf("rdp: %s connected", who)
	done := make(chan struct{})
	go func() { c.write(); close(done) }()
	err = c.read()
	c.conn.Close()
	s.mu.Lock()
	delete(s.clients, c)
	s.changed.Broadcast()
	s.mu.Unlock()
	<-done
	if s.Input != nil {
		s.Input.Gone()
	}
	log.Printf("rdp: %s left: %v", who, err)
}

// tpkt reads one X.224 packet: what follows its headers.
func readTPKT(in *bufio.Reader) ([]byte, error) {
	head := make([]byte, 4)
	if _, err := io.ReadFull(in, head); err != nil {
		return nil, err
	}
	if head[0] != 3 {
		return nil, fmt.Errorf("not a TPKT: %x", head[0])
	}
	n := int(binary.BigEndian.Uint16(head[2:]))
	if n < 7 {
		return nil, errors.New("a TPKT too short")
	}
	body := make([]byte, n-4)
	_, err := io.ReadFull(in, body)
	return body, err
}

func tpkt(payload []byte) []byte {
	b := []byte{3, 0, 0, 0}
	binary.BigEndian.PutUint16(b[2:], uint16(4+len(payload)))
	return append(b, payload...)
}

// x224Data wraps an MCS PDU in an X.224 data TPDU.
func x224Data(mcs []byte) []byte { return tpkt(append([]byte{2, 0xf0, 0x80}, mcs...)) }

func (c *client) send(b []byte) error {
	c.out.Lock()
	defer c.out.Unlock()
	_, err := c.conn.Write(b)
	return err
}

// perLength writes a PER length.
func perLength(n int) []byte {
	if n < 0x80 {
		return []byte{byte(n)}
	}
	return []byte{byte(n>>8) | 0x80, byte(n)}
}

func berLength(n int) []byte {
	switch {
	case n < 0x80:
		return []byte{byte(n)}
	case n < 0x100:
		return []byte{0x81, byte(n)}
	}
	return []byte{0x82, byte(n >> 8), byte(n)}
}

// sendData sends a PDU on a channel: MCS Send Data Indication.
func (c *client) sendData(channel uint16, data []byte) error {
	b := []byte{0x68, 0, 0, 0, 0, 0x70}
	binary.BigEndian.PutUint16(b[1:], userChannel-userBase)
	binary.BigEndian.PutUint16(b[3:], channel)
	b = append(append(b, perLength(len(data))...), data...)
	return c.send(x224Data(b))
}

func le16(b []byte, v int) []byte { return binary.LittleEndian.AppendUint16(b, uint16(v)) }
func le32(b []byte, v int) []byte { return binary.LittleEndian.AppendUint32(b, uint32(v)) }

// connect goes from the first packet to the logon: [MS-RDPBCGR] 1.3.1.1.
func (c *client) connect() error {
	c.in = bufio.NewReader(c.conn)
	// X.224 Connection Request, with RDP's negotiation.
	cr, err := readTPKT(c.in)
	if err != nil {
		return err
	}
	if len(cr) < 7 || cr[1] != 0xe0 {
		return errors.New("no X.224 connection request")
	}
	if n := len(cr); n >= 15 && cr[n-8] == 1 && cr[n-6] == 8 { // RDP_NEG_REQ ends it
		c.asked = binary.LittleEndian.Uint32(cr[n-4:])
	}
	if c.asked&1 == 0 { // TLS was not asked for: only standard RDP security
		c.conn.Write(tpkt([]byte{0x0e, 0xd0, 0, 0, 0x12, 0x34, 0, 3, 0, 8, 0, 1, 0, 0, 0}))
		return errors.New("the client offers no TLS")
	}
	if _, err := c.conn.Write(tpkt([]byte{0x0e, 0xd0, 0, 0, 0x12, 0x34, 0, 2, 0x01, 8, 0, 1, 0, 0, 0})); err != nil {
		return err
	}
	t := tls.Server(c.conn, c.s.tls)
	if err := t.Handshake(); err != nil {
		return fmt.Errorf("TLS: %w", err)
	}
	c.conn, c.in = t, bufio.NewReader(t)
	// MCS Connect Initial, with the client's data.
	ci, err := readTPKT(c.in)
	if err != nil {
		return err
	}
	if err := c.clientData(ci); err != nil {
		return err
	}
	if err := c.send(x224Data(c.connectResponse())); err != nil {
		return err
	}
	// Erect Domain, Attach User, and a Channel Join for each channel, then the logon.
	for {
		p, err := readTPKT(c.in)
		if err != nil {
			return err
		}
		if len(p) < 4 {
			return errors.New("an MCS PDU too short")
		}
		mcs := p[3:]
		switch mcs[0] >> 2 {
		case 1: // Erect Domain Request
		case 10: // Attach User Request
			b := []byte{0x2e, 0}
			b = binary.BigEndian.AppendUint16(b, userChannel-userBase)
			if err := c.send(x224Data(b)); err != nil {
				return err
			}
		case 14: // Channel Join Request
			if len(mcs) < 5 {
				return errors.New("a channel join too short")
			}
			id := binary.BigEndian.Uint16(mcs[3:])
			b := []byte{0x3e, 0}
			b = binary.BigEndian.AppendUint16(b, userChannel-userBase)
			b = binary.BigEndian.AppendUint16(b, id)
			b = binary.BigEndian.AppendUint16(b, id)
			if err := c.send(x224Data(b)); err != nil {
				return err
			}
		case 25: // Send Data Request: the Client Info PDU
			data, err := sendDataRequest(mcs)
			if err != nil {
				return err
			}
			if err := c.logon(data); err != nil {
				return err
			}
			return c.demandActive()
		case 8: // Disconnect Provider Ultimatum
			return io.EOF
		}
	}
}

// sendDataRequest gives the data of an MCS Send Data Request.
func sendDataRequest(mcs []byte) ([]byte, error) {
	if len(mcs) < 7 {
		return nil, errors.New("a send data request too short")
	}
	n, at := int(mcs[6]), 7
	if n&0x80 != 0 {
		if len(mcs) < 8 {
			return nil, errors.New("a send data request too short")
		}
		n, at = int(mcs[6]&0x7f)<<8|int(mcs[7]), 8
	}
	if len(mcs) < at+n {
		return nil, errors.New("a send data request cut short")
	}
	return mcs[at : at+n], nil
}

// clientData reads the client's core and network data from MCS Connect Initial.
func (c *client) clientData(ci []byte) error {
	i := bytes.Index(ci, []byte("Duca"))
	if i < 0 {
		return errors.New("no client data")
	}
	b := ci[i+4:]
	if len(b) < 2 {
		return errors.New("client data cut short")
	}
	if b[0]&0x80 != 0 {
		b = b[2:]
	} else {
		b = b[1:]
	}
	for len(b) >= 4 {
		typ, n := binary.LittleEndian.Uint16(b), int(binary.LittleEndian.Uint16(b[2:]))
		if n < 4 || n > len(b) {
			return errors.New("client data of a wrong length")
		}
		block := b[4:n]
		switch typ {
		case 0xc001: // CS_CORE
			if len(block) >= 8 {
				c.size = [2]int{int(binary.LittleEndian.Uint16(block[4:])), int(binary.LittleEndian.Uint16(block[6:]))}
			}
		case 0xc003: // CS_NET
			if len(block) >= 4 {
				count := int(binary.LittleEndian.Uint32(block))
				for k := range count {
					if 4+k*12+12 <= len(block) {
						c.joined = append(c.joined, uint16(ioChannel+1+k))
					}
				}
			}
		}
		b = b[n:]
	}
	return nil
}

// connectResponse is MCS Connect Response with GCC's Conference Create Response, and
// the server's core, network and security data: TLS, no RDP encryption.
func (c *client) connectResponse() []byte {
	var data []byte
	data = le16(le16(data, 0x0c01), 16) // SC_CORE
	data = le32(le32(le32(data, 0x00080004), int(c.asked)), 0)
	net := le16(le16(nil, ioChannel), len(c.joined))
	for _, id := range c.joined {
		net = le16(net, int(id))
	}
	if len(c.joined)%2 == 1 {
		net = le16(net, 0)
	}
	data = append(le16(le16(data, 0x0c03), 4+len(net)), net...) // SC_NET
	data = le32(le32(le16(le16(data, 0x0c02), 12), 0), 0)       // SC_SECURITY: none
	gcc := []byte{0x14, 0x76, 0x0a, 0x01, 0x01, 0x00, 0x01, 0xc0, 0x00, 'M', 'c', 'D', 'n'}
	gcc = append(append(gcc, perLength(len(data))...), data...)
	user := append([]byte{0x00, 0x05, 0x00, 0x14, 0x7c, 0x00, 0x01}, perLength(len(gcc))...)
	user = append(user, gcc...)
	body := []byte{0x0a, 0x01, 0x00, 0x02, 0x01, 0x00}
	params := []byte{0x02, 0x01, 34, 0x02, 0x01, 3, 0x02, 0x01, 0, 0x02, 0x01, 1, 0x02, 0x01, 0, 0x02, 0x01, 1, 0x02, 0x03, 0x00, 0xff, 0xf8, 0x02, 0x01, 2}
	body = append(append(append(body, 0x30), berLength(len(params))...), params...)
	body = append(append(append(body, 0x04), berLength(len(user))...), user...)
	return append(append([]byte{0x7f, 0x66}, berLength(len(body))...), body...)
}

// logon checks the password in the Client Info PDU, and says the licence is good.
func (c *client) logon(data []byte) error {
	if len(data) < 4+18 || binary.LittleEndian.Uint16(data)&0x0040 == 0 {
		return errors.New("no client info")
	}
	info := data[4:]
	flags := binary.LittleEndian.Uint32(info[4:])
	if flags&0x10 == 0 { // INFO_UNICODE
		return errors.New("client info not in Unicode")
	}
	lengths := [5]int{}
	for k := range lengths {
		lengths[k] = int(binary.LittleEndian.Uint16(info[8+2*k:]))
	}
	at, fields := 18, [3]string{}
	for k := range 3 { // the domain, the user and the password, each ended by a 0
		end := at + lengths[k] + 2
		if lengths[k]%2 != 0 || end > len(info) {
			return errors.New("client info cut short")
		}
		fields[k] = utf16le(info[at : at+lengths[k]])
		at = end
	}
	want := c.s.Password()
	if want == "" || subtle.ConstantTimeCompare([]byte(fields[2]), []byte(want)) != 1 {
		time.Sleep(time.Second)
		return fmt.Errorf("a wrong password, for %q", fields[1])
	}
	// The licence: an error message that says the client may go on.
	lic := le16(le16(nil, 0x0080), 0)
	lic = append(lic, 0xff, 0x03)
	lic = le16(lic, 16)
	lic = le32(le32(lic, 7), 2)
	lic = le16(le16(lic, 4), 0)
	return c.sendData(ioChannel, lic)
}

func utf16le(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

// shareControl wraps a PDU in the Share Control Header.
func shareControl(pduType int, body []byte) []byte {
	b := le16(le16(le16(nil, 6+len(body)), pduType|0x10), serverChannel)
	return append(b, body...)
}

// shareData wraps a data PDU of a type in the Share Data Header.
func shareData(pduType2 int, body []byte) []byte {
	b := le32(nil, shareID)
	b = append(b, 0, 1)
	b = le16(b, len(body)+4)
	b = append(b, byte(pduType2), 0)
	b = le16(b, 0)
	return shareControl(7, append(b, body...))
}

// demandActive offers the server's capabilities, with the size of the picture.
func (c *client) demandActive() error {
	c.s.mu.Lock()
	w, h := c.s.width, c.s.height
	c.s.mu.Unlock()
	if w == 0 {
		w, h = 1024, 768
	}
	var caps [][]byte
	cap := func(typ int, body []byte) { caps = append(caps, append(le16(le16(nil, typ), 4+len(body)), body...)) }
	// General: fast-path output, long credentials, no compression header.
	cap(1, append(le16(le16(le16(le16(le16(le16(le16(le16(nil, 1), 3), 0x200), 0), 0), 0x0405), 0), 0), 0, 0, 1, 1)[:20])
	// Bitmap: 32 bits a pixel, the desktop's size, resizes.
	cap(2, append(le16(le16(le16(le16(le16(le16(le16(le16(le16(nil, 32), 1), 1), 1), w), h), 0), 1), 1), 0, 0, 1, 0, 0, 0))
	// Order: none drawn, only bitmaps.
	order := make([]byte, 84)
	binary.LittleEndian.PutUint16(order[20:], 1)
	binary.LittleEndian.PutUint16(order[22:], 20)
	binary.LittleEndian.PutUint16(order[26:], 1)
	binary.LittleEndian.PutUint16(order[30:], 0x22)
	binary.LittleEndian.PutUint32(order[72:], 230400)
	cap(3, order)
	cap(8, le16(le16(le16(nil, 1), 25), 25)) // Pointer
	input := le16(le16(nil, 0x2d), 0)        // scancodes, mouse X buttons, fast-path
	cap(13, append(input, make([]byte, 80)...))
	cap(20, le32(le32(nil, 0), 1600)) // Virtual Channel
	cap(9, le16(le16(nil, serverChannel), 0))
	cap(14, le16(le16(nil, 1), 0)) // Font
	cap(26, le32(nil, 0x3f0000))   // Multifragment Update
	all := bytes.Join(caps, nil)
	body := le32(nil, shareID)
	body = le16(le16(body, 4), 4+len(all))
	body = append(body, 'R', 'D', 'P', 0)
	body = le16(le16(body, len(caps)), 0)
	body = le32(append(body, all...), 0)
	c.s.mu.Lock()
	c.active = false
	c.s.mu.Unlock()
	return c.sendData(ioChannel, shareControl(1, body))
}
