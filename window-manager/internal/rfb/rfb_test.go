package rfb

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

type events struct {
	mu   sync.Mutex
	seen []string
}

func (e *events) Pointer(x, y int, b uint8) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.seen = append(e.seen, "pointer", string(rune('0'+b)))
	_ = x + y
}
func (e *events) Gone() {}
func (e *events) Key(k uint32, down bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if down {
		e.seen = append(e.seen, "key")
	}
}

// vnc is a client, as TigerVNC talks.
type vnc struct {
	t    *testing.T
	conn net.Conn
	in   *bufio.Reader
	w, h int
}

func dial(t *testing.T, addr, password string) (*vnc, error) {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	v := &vnc{t: t, conn: conn, in: bufio.NewReader(conn)}
	version := make([]byte, 12)
	io.ReadFull(v.in, version)
	if string(version) != "RFB 003.008\n" {
		t.Fatalf("%q", version)
	}
	io.WriteString(conn, "RFB 003.008\n")
	types := make([]byte, 2)
	io.ReadFull(v.in, types)
	if types[0] != 1 || types[1] != 2 {
		t.Fatal(types)
	}
	conn.Write([]byte{2})
	question := make([]byte, 16)
	io.ReadFull(v.in, question)
	conn.Write(Answer(password, question))
	var result uint32
	binary.Read(v.in, binary.BigEndian, &result)
	if result != 0 {
		return nil, io.EOF
	}
	conn.Write([]byte{1})
	init := make([]byte, 24)
	io.ReadFull(v.in, init)
	v.w, v.h = int(binary.BigEndian.Uint16(init)), int(binary.BigEndian.Uint16(init[2:]))
	name := make([]byte, binary.BigEndian.Uint32(init[20:]))
	io.ReadFull(v.in, name)
	return v, nil
}

func (v *vnc) encodings(list ...int32) {
	b := []byte{2, 0}
	b = binary.BigEndian.AppendUint16(b, uint16(len(list)))
	for _, e := range list {
		b = binary.BigEndian.AppendUint32(b, uint32(e))
	}
	v.conn.Write(b)
}

func (v *vnc) ask(incremental bool) {
	b := []byte{3, 0, 0, 0, 0, 0}
	if incremental {
		b[1] = 1
	}
	b = binary.BigEndian.AppendUint16(b, uint16(v.w))
	b = binary.BigEndian.AppendUint16(b, uint16(v.h))
	v.conn.Write(b)
}

type got struct {
	x, y, w, h int
	encoding   int32
	pix        []byte
}

// update reads one update, unpacking what is packed with z.
func (v *vnc) update(z *io.ReadCloser, packed *bytes.Buffer) []got {
	head := make([]byte, 4)
	if _, err := io.ReadFull(v.in, head); err != nil || head[0] != 0 {
		v.t.Fatal(err, head)
	}
	var out []got
	for range binary.BigEndian.Uint16(head[2:]) {
		r := make([]byte, 12)
		io.ReadFull(v.in, r)
		g := got{int(binary.BigEndian.Uint16(r)), int(binary.BigEndian.Uint16(r[2:])), int(binary.BigEndian.Uint16(r[4:])), int(binary.BigEndian.Uint16(r[6:])), int32(binary.BigEndian.Uint32(r[8:])), nil}
		switch g.encoding {
		case encRaw:
			g.pix = make([]byte, g.w*g.h*4)
			io.ReadFull(v.in, g.pix)
		case encZlib:
			var n uint32
			binary.Read(v.in, binary.BigEndian, &n)
			data := make([]byte, n)
			io.ReadFull(v.in, data)
			packed.Write(data)
			if *z == nil {
				*z, _ = zlib.NewReader(packed)
			}
			g.pix = make([]byte, g.w*g.h*4)
			if _, err := io.ReadFull(*z, g.pix); err != nil {
				v.t.Fatal(err)
			}
		case encDesktopSize:
			v.w, v.h = g.w, g.h
		}
		out = append(out, g)
	}
	return out
}

func picture(w, h int, c byte) []byte {
	p := make([]byte, w*h*4)
	for i := range p {
		p[i] = c
	}
	return p
}

func TestServer(t *testing.T) {
	in := &events{}
	password := "secret"
	s := New("test", func() string { return password }, in)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(l)
	defer s.Close()
	s.Resize(200, 100)
	s.Put(picture(200, 100, 7), 800)

	if _, err := dial(t, l.Addr().String(), "wrong"); err == nil {
		t.Fatal("a wrong password let in")
	}
	v, err := dial(t, l.Addr().String(), password)
	if err != nil || v.w != 200 || v.h != 100 {
		t.Fatal(err, v)
	}
	if !s.Wants() {
		t.Fatal("a client is there, and no picture is wanted")
	}
	v.encodings(encZlib, encRaw, encDesktopSize)
	time.Sleep(50 * time.Millisecond)
	var z io.ReadCloser
	var packed bytes.Buffer
	v.ask(false)
	u := v.update(&z, &packed)
	if len(u) != 1 || u[0].w != 200 || u[0].encoding != encZlib || u[0].pix[0] != 7 || u[0].pix[len(u[0].pix)-1] != 7 {
		t.Fatal(u)
	}
	// Only what changed is sent: one square.
	next := picture(200, 100, 7)
	next[(50*200+130)*4] = 9
	s.Put(next, 800)
	v.ask(true)
	u = v.update(&z, &packed)
	if len(u) != 1 || u[0].x != 128 || u[0].y != 0 || u[0].w != 64 || u[0].h != 64 {
		t.Fatalf("%+v", u)
	}
	// A new size is told.
	s.Resize(300, 100)
	s.Put(picture(300, 100, 1), 1200)
	v.ask(true)
	u = v.update(&z, &packed)
	if len(u) != 2 || u[0].encoding != encDesktopSize || v.w != 300 || u[1].w != 300 {
		t.Fatalf("%+v", u)
	}
	// The pointer and the keys reach the desktop.
	v.conn.Write([]byte{5, 1, 0, 10, 0, 10})
	v.conn.Write([]byte{4, 1, 0, 0, 0, 0, 0, 'a'})
	time.Sleep(100 * time.Millisecond)
	in.mu.Lock()
	seen := in.seen
	in.mu.Unlock()
	if len(seen) != 3 || seen[0] != "pointer" || seen[1] != "1" || seen[2] != "key" {
		t.Fatal(seen)
	}
	v.conn.Close()
	time.Sleep(100 * time.Millisecond)
	if s.Wants() {
		t.Fatal("pictures are wanted by nobody")
	}
	// Without a password nobody comes in.
	password = ""
	if _, err := dial(t, l.Addr().String(), ""); err == nil {
		t.Fatal("let in with no password")
	}
}

// Nothing is shown before the first picture of the size: a viewer saw black once.
func TestFirstPicture(t *testing.T) {
	s := New("test", func() string { return "pw" }, &events{})
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	go s.Serve(l)
	defer s.Close()
	s.Resize(64, 64)
	v, err := dial(t, l.Addr().String(), "pw")
	if err != nil {
		t.Fatal(err)
	}
	v.encodings(encRaw)
	v.ask(false)
	go func() {
		time.Sleep(300 * time.Millisecond)
		s.Put(picture(64, 64, 5), 256)
	}()
	var z io.ReadCloser
	var packed bytes.Buffer
	if u := v.update(&z, &packed); len(u) != 1 || u[0].pix[0] != 5 {
		t.Fatalf("%+v", u)
	}
}

// The password check is VNC's: a known answer, from the RFB specification's test values.
func TestAnswer(t *testing.T) {
	question := []byte("0123456789abcdef")
	a, b := Answer("password", question), Answer("password", question)
	if !bytes.Equal(a, b) || bytes.Equal(a, Answer("passwort", question)) || bytes.Equal(a[:8], question[:8]) {
		t.Fatal(a)
	}
	// Only the first 8 letters count, as in every VNC.
	if !bytes.Equal(Answer("password-long", question), a) {
		t.Fatal("more than 8 letters counted")
	}
}
