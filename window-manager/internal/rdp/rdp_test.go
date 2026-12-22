package rdp

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"image/png"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type events struct {
	mu   sync.Mutex
	seen []string
}

func (e *events) add(f string, a ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.seen = append(e.seen, fmt.Sprintf(f, a...))
}
func (e *events) Move(x, y int)              {}
func (e *events) Button(code uint32, d bool) { e.add("button %#x %v", code, d) }
func (e *events) Wheel(dx, dy int)           { e.add("wheel %d %d", dx, dy) }
func (e *events) Key(code uint32, down bool) { e.add("key %d %v", code, down) }
func (e *events) Gone()                      { e.add("gone") }
func (e *events) list() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.seen...)
}

// Keys arrive as Linux's codes, the E0 ones and the wheel included, in both of RDP's
// ways of sending input.
func TestInput(t *testing.T) {
	in := &events{}
	c := &client{s: &Server{Input: in}}
	c.scancode(0x1e, false, false, false) // A
	c.scancode(0x48, true, true, false)   // the up arrow, let go
	c.scancode(0x5b, false, true, false)  // the left Windows key
	c.mouse(0x8000|0x1000, 5, 5)          // the left button down
	c.mouse(0x0200|0x0078, 0, 0)          // the wheel a step away
	c.mouse(0x0200|0x0100|0x0188, 0, 0)   // a step back: -120 in nine bits
	c.mouseX(0x8000|0x0001, 0, 0)
	// A fast-path PDU of two events: the right Ctrl key, and the right button.
	body := []byte{0x02<<0 | 0<<5, 0x1d, 0x01 << 5}
	body = binary.LittleEndian.AppendUint16(body, 0x8000|0x2000)
	body = append(body, 0, 0, 0, 0)
	pdu := append([]byte{2 << 2, byte(2 + len(body))}, body...)
	c.in = bufioOf(pdu)
	if err := c.fastPath(); err != nil {
		t.Fatal(err)
	}
	want := []string{"key 30 true", "key 103 false", "key 125 true", "button 0x110 true", "wheel 0 -120", "wheel 0 120", "button 0x113 true", "key 97 true", "button 0x111 true"}
	if got := in.list(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%v\nwant %v", got, want)
	}
}

// FreeRDP connects with the password over TLS and shows the picture; a wrong password
// is refused. It runs with RDP_FREERDP=1, on a display of its own (Xvfb).
func TestFreeRDP(t *testing.T) {
	if os.Getenv("RDP_FREERDP") == "" {
		t.Skip("RDP_FREERDP=1 runs FreeRDP against the server")
	}
	folder := t.TempDir()
	cert, err := Certificate(filepath.Join(folder, "rdp.pem"), "test")
	if err != nil {
		t.Fatal(err)
	}
	in := &events{}
	s := New(cert, func() string { return "pass-1" }, in)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(l)
	defer s.Close()
	const w, h = 800, 600
	s.Resize(w, h)
	pix := make([]byte, w*h*4)
	for i := 0; i < len(pix); i += 4 {
		if i/4%w < w/2 {
			pix[i], pix[i+1], pix[i+2] = 200, 30, 30 // red on the left
		} else {
			pix[i], pix[i+1], pix[i+2] = 30, 30, 200 // blue on the right
		}
	}
	s.Put(pix, w*4)
	x := exec.Command("Xvfb", ":91", "-screen", "0", "1024x768x24", "-nolisten", "tcp")
	if err := x.Start(); err != nil {
		t.Fatal(err)
	}
	defer x.Process.Kill()
	time.Sleep(time.Second)
	env := []string{"HOME=" + folder, "PATH=" + os.Getenv("PATH"), "DISPLAY=:91"}
	run := func(password string) (*exec.Cmd, *bytes.Buffer) {
		var out bytes.Buffer
		c := exec.Command("xfreerdp3", "/v:"+l.Addr().String(), "/u:me", "/p:"+password, "/cert:ignore", "/sec:tls", "-clipboard", "/audio-mode:2")
		c.Env, c.Stdout, c.Stderr = env, &out, &out
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		return c, &out
	}
	bad, badOut := run("wrong")
	done := make(chan error, 1)
	go func() { done <- bad.Wait() }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		bad.Process.Kill()
		t.Fatalf("a wrong password was not refused:\n%s", badOut)
	}
	good, out := run("pass-1")
	defer good.Process.Kill()
	time.Sleep(6 * time.Second)
	shot := filepath.Join(folder, "shot.png")
	if b, err := exec.Command("import", "-display", ":91", "-window", "root", shot).CombinedOutput(); err != nil {
		t.Fatal(string(b), err)
	}
	f, err := os.Open(shot)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	// The window is placed by nobody: the picture is in its top left, inside it.
	var red, blue int
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			r, g, bl, _ := img.At(x, y).RGBA()
			switch {
			case r>>8 > 180 && g>>8 < 60 && bl>>8 < 60:
				red++
			case bl>>8 > 180 && r>>8 < 60 && g>>8 < 60:
				blue++
			}
		}
	}
	t.Logf("red %d, blue %d squares of 4 pixels", red, blue)
	if red < 5000 || blue < 5000 {
		t.Fatalf("FreeRDP does not show the picture (red %d, blue %d):\n%s", red, blue, out)
	}
	if !s.Wants() {
		t.Fatal("a client is shown the screen, and no picture is wanted")
	}
	// The desktop gets smaller: the client is told, and shows the new picture.
	s.Resize(640, 480)
	small := make([]byte, 640*480*4)
	for i := 0; i < len(small); i += 4 {
		small[i], small[i+1], small[i+2] = 30, 200, 30 // green
	}
	time.Sleep(time.Second)
	s.Put(small, 640*4)
	time.Sleep(4 * time.Second)
	if green, _ := count(t, shot+"2.png", 1); green != 640*480/16 {
		t.Fatalf("after a resize FreeRDP shows %d green squares, not %d:\n%s", green, 640*480/16, out)
	}
}

// count takes a picture of the display and counts the squares of 4 pixels of a colour:
// 0 red, 1 green, 2 blue.
func count(t *testing.T, file string, colour int) (int, int) {
	if b, err := exec.Command("import", "-display", ":91", "-window", "root", file).CombinedOutput(); err != nil {
		t.Fatal(string(b), err)
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	n, other := 0, 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			r, g, bl, _ := img.At(x, y).RGBA()
			c := [3]uint32{r >> 8, g >> 8, bl >> 8}
			if c[colour] > 180 && c[(colour+1)%3] < 60 && c[(colour+2)%3] < 60 {
				n++
			} else {
				other++
			}
		}
	}
	return n, other
}

func bufioOf(b []byte) *bufio.Reader { return bufio.NewReader(bytes.NewReader(b)) }
