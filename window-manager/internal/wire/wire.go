// Package wire is the display's side of Wayland, the language apps speak to it: it
// listens for apps, reads their requests and sends them events. Everything an app has
// made is an Object; what its requests do is decided by the Object's Handle.
//
// Each app has one goroutine that reads and one that writes. All handling happens in one
// place: the loop that takes Packets from the Server and calls their Handle.
package wire

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/codemodify/codalinux/window-manager/internal/protocols"
	wayland "goframework.io/system-wayland"
)

const (
	firstServerID = 0xff000000
	maxFDs        = 28      // in one message, as everywhere on Wayland
	maxWaiting    = 8 << 20 // bytes an app may leave unread
)

// Global is something every app can reach.
type Global struct {
	Interface string
	Version   uint32
	Bind      func(o *Object)

	gone    bool
	trusted bool
}

// Trust keeps the global from all but programs started with Open.
func (g *Global) Trust() { g.trusted = true }

func (g *Global) there(c *Client) bool { return !g.gone && (c.trusted || !g.trusted) }

type Server struct {
	// Name is what apps find in WAYLAND_DISPLAY.
	Name string
	// Packets are what apps sent. The loop calls Handle on each.
	Packets chan Packet

	listener *net.UnixListener
	lock     *os.File
	globals  []*Global
	clients  map[*Client]bool
	serial   uint32
}

// Listen opens the first free place in folder for apps to connect to.
func Listen(folder string) (*Server, error) {
	for i := 1; i < 100; i++ {
		name := fmt.Sprintf("wayland-%d", i)
		path := filepath.Join(folder, name)
		lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return nil, err
		}
		if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			lock.Close()
			continue
		}
		os.Remove(path) // left by a display that was killed
		l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		if err != nil {
			lock.Close()
			return nil, err
		}
		s := &Server{Name: name, listener: l, lock: lock, Packets: make(chan Packet, 16), clients: map[*Client]bool{}}
		go s.accept()
		return s, nil
	}
	return nil, errors.New("no free place for apps to connect to")
}

// Close ends the connection to every app.
func (s *Server) Close() {
	s.listener.Close()
	for c := range s.clients {
		c.end(nil)
	}
	os.Remove(s.lock.Name())
	s.lock.Close()
}

// Add offers a global, also to the apps that are there already.
func (s *Server) Add(name string, version uint32, bind func(o *Object)) *Global {
	g := &Global{Interface: name, Version: version, Bind: bind}
	s.globals = append(s.globals, g)
	for c := range s.clients {
		for _, r := range c.registries {
			r.Send("global", uint32(len(s.globals)), name, version)
		}
	}
	return g
}

// Remove takes a global away. What apps have made of it stays, and does nothing new.
func (s *Server) Remove(g *Global) {
	for i, o := range s.globals {
		if o != g || g.gone {
			continue
		}
		g.gone = true
		for c := range s.clients {
			for _, r := range c.registries {
				r.Send("global_remove", uint32(i+1))
			}
		}
	}
}

// Find is the number and the version of a global, 0 if there is none.
func (s *Server) Find(name string) (number, version uint32) {
	for i, g := range s.globals {
		if g.Interface == name && !g.gone {
			return uint32(i + 1), g.Version
		}
	}
	return 0, 0
}

// Serial numbers events, so that an app can say which one it answers.
func (s *Server) Serial() uint32 {
	s.serial++
	return s.serial
}

// Flush sends all events made since the last Flush.
func (s *Server) Flush() {
	for c := range s.clients {
		c.flush()
	}
}

func (s *Server) accept() {
	for {
		conn, err := s.listener.AcceptUnix()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			log.Printf("apps: %v", err)
			continue
		}
		c := s.client(conn)
		s.Packets <- Packet{client: c, new: true}
		go c.receive()
		go c.transmit()
	}
}

func (s *Server) client(conn *net.UnixConn) *Client {
	c := &Client{Server: s, conn: conn, objects: map[uint32]*Object{}, nextID: firstServerID, read: make(chan struct{})}
	c.wake = sync.NewCond(&c.mu)
	c.objects[1] = &Object{Client: c, ID: 1, Interface: protocols.Named("wl_display"), Version: 1, Handle: c.display}
	return c
}

// Open connects one program that may use what others do not get, such as the one that
// locks the screen. It finds its end in WAYLAND_SOCKET. The caller closes the file once
// the program has it. Open is called from the loop.
func (s *Server) Open() (*os.File, error) {
	f, _, err := s.OpenAs()
	return f, err
}

// OpenAs is Open for a caller that wants to know the program again.
func (s *Server) OpenAs() (*os.File, *Client, error) {
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	ours, theirs := os.NewFile(uintptr(pair[0]), "app"), os.NewFile(uintptr(pair[1]), "display")
	conn, err := net.FileConn(ours)
	ours.Close()
	if err != nil {
		theirs.Close()
		return nil, nil, err
	}
	c := s.client(conn.(*net.UnixConn))
	c.trusted = true
	s.clients[c] = true
	go c.receive()
	go c.transmit()
	return theirs, c, nil
}

// Packet is what an app sent in one go.
type Packet struct {
	client *Client
	new    bool
	data   []byte
	fds    []int
	err    error
}

// Client is an app's connection.
type Client struct {
	Server *Server

	conn    *net.UnixConn
	objects map[uint32]*Object
	nextID  uint32
	rest    []byte
	fds     []int
	// registries are those the app has asked for, to hear of new globals.
	registries []*Object
	read       chan struct{} // the reader may use its buffer again
	ended      bool
	trusted    bool

	out    []byte // since the last Flush
	outFDs []int

	mu      sync.Mutex
	wake    *sync.Cond
	queue   []byte
	queued  []int
	closing bool
}

func (c *Client) receive() {
	buffer, oob := make([]byte, 64<<10), make([]byte, syscall.CmsgSpace(4*maxFDs))
	for {
		n, oobn, flags, _, err := c.conn.ReadMsgUnix(buffer, oob)
		p := Packet{client: c, data: buffer[:max(n, 0)], err: err}
		if n == 0 && err == nil {
			p.err = io.EOF
		}
		if oobn > 0 {
			messages, _ := syscall.ParseSocketControlMessage(oob[:oobn])
			for _, m := range messages {
				fds, _ := syscall.ParseUnixRights(&m)
				p.fds = append(p.fds, fds...)
			}
		}
		for _, fd := range p.fds {
			syscall.CloseOnExec(fd)
		}
		if flags&syscall.MSG_CTRUNC != 0 {
			p.err = errors.New("too many files at once")
		}
		c.Server.Packets <- p
		if p.err != nil {
			return
		}
		<-c.read
	}
}

func (c *Client) transmit() {
	for {
		c.mu.Lock()
		for len(c.queue) == 0 && !c.closing {
			c.wake.Wait()
		}
		data, fds, closing := c.queue, c.queued, c.closing
		c.queue, c.queued = nil, nil
		c.mu.Unlock()
		for len(data) > 0 {
			some := fds[:min(len(fds), maxFDs)]
			part := data
			if len(some) < len(fds) {
				part = data[:4] // the rest must come after the other files
			}
			var oob []byte
			if len(some) > 0 {
				oob = syscall.UnixRights(some...)
			}
			n, _, err := c.conn.WriteMsgUnix(part, oob, nil)
			if n > 0 || err != nil {
				for _, fd := range some {
					syscall.Close(fd)
				}
				fds = fds[len(some):]
			}
			if err != nil { // the reader finds out too
				break
			}
			data = data[n:]
		}
		for _, fd := range fds {
			syscall.Close(fd)
		}
		if closing {
			c.conn.Close()
			return
		}
	}
}

func (c *Client) flush() {
	if len(c.out) == 0 {
		return
	}
	c.mu.Lock()
	c.queue, c.queued = append(c.queue, c.out...), append(c.queued, c.outFDs...)
	waiting := len(c.queue)
	c.mu.Unlock()
	c.wake.Signal()
	c.out, c.outFDs = c.out[:0], c.outFDs[:0]
	if waiting > maxWaiting {
		c.end(errors.New("does not read its events"))
	}
}

// end closes the connection and takes away everything the app made.
func (c *Client) end(reason error) {
	if c.ended {
		return
	}
	c.ended = true
	if reason != nil && !errors.Is(reason, io.EOF) && !errors.Is(reason, syscall.ECONNRESET) {
		log.Printf("app %d: %v", c.Process(), reason)
	}
	delete(c.Server.clients, c)
	c.flush()
	for id, o := range c.objects {
		delete(c.objects, id)
		o.gone()
	}
	for _, fd := range c.fds {
		syscall.Close(fd)
	}
	c.fds = nil
	c.mu.Lock()
	c.closing = true
	c.mu.Unlock()
	c.wake.Signal()
}

// Trusted says whether the display has started the program itself.
func (c *Client) Trusted() bool { return c.trusted }

// Process is the app's process number, or 0.
func (c *Client) Process() int {
	raw, err := c.conn.SyscallConn()
	if err != nil {
		return 0
	}
	process := 0
	raw.Control(func(fd uintptr) {
		if cred, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED); err == nil {
			process = int(cred.Pid)
		}
	})
	return process
}

// Handle carries out what an app asked for.
func (p Packet) Handle() {
	c := p.client
	if p.new {
		c.Server.clients[c] = true
		return
	}
	if c.ended {
		for _, fd := range p.fds {
			syscall.Close(fd)
		}
		if p.err == nil {
			c.read <- struct{}{}
		}
		return
	}
	c.fds = append(c.fds, p.fds...)
	data := p.data
	if len(c.rest) > 0 {
		c.rest = append(c.rest, data...)
		data = c.rest
	}
	err := p.err
	for !c.ended {
		id, opcode, body, size, whole, bad := wayland.SplitMessage(data)
		if bad != nil {
			err = bad
		}
		if !whole || bad != nil {
			break
		}
		c.request(id, opcode, body)
		data = data[size:]
	}
	c.rest = append(c.rest[:0:0], data...)
	if err == nil {
		c.read <- struct{}{}
	} else {
		c.end(err)
	}
}

// What wl_display's error event can say.
const (
	invalidObject = 0
	invalidMethod = 1
)

func (c *Client) request(id uint32, opcode uint16, body []byte) {
	display := c.objects[1]
	o := c.objects[id]
	if o == nil {
		display.Error(invalidObject, "there is no object %d", id)
		return
	}
	if int(opcode) >= len(o.Interface.Requests) || o.Interface.Requests[opcode].Since > o.Version {
		display.Error(invalidMethod, "%s has no request %d", o.Interface.Name, opcode)
		return
	}
	m := o.Interface.Requests[opcode]
	values, rest, err := wayland.DecodeArgs(m, body, c.fds)
	r := &Request{Name: m.Name, Object: o, values: values, taken: make([]bool, len(values))}
	c.fds = rest
	defer r.closeFDs()
	if err != nil {
		display.Error(invalidMethod, "%s.%s: %v", o.Interface.Name, m.Name, err)
		return
	}
	for i, v := range values {
		arg := m.Args[i]
		switch v := v.(type) {
		case wayland.ObjectID:
			if v == 0 && arg.Nullable {
				values[i] = (*Object)(nil)
				continue
			}
			other := c.objects[uint32(v)]
			if other == nil || arg.Interface != "" && other.Interface.Name != arg.Interface {
				display.Error(invalidObject, "%s.%s: object %d is not a %s", o.Interface.Name, m.Name, v, arg.Interface)
				return
			}
			values[i] = other
		case wayland.NewID:
			version := o.Version
			if arg.Interface == "" {
				version = v.Version
			}
			face := protocols.Named(v.Interface)
			if face == nil || v.ID == 0 || v.ID >= firstServerID || c.objects[v.ID] != nil {
				display.Error(invalidObject, "%s.%s: cannot make %s %d", o.Interface.Name, m.Name, v.Interface, v.ID)
				return
			}
			made := &Object{Client: c, ID: v.ID, Interface: face, Version: version}
			c.objects[v.ID] = made
			values[i] = made
		}
	}
	if o.Handle != nil {
		o.Handle(r)
	}
	if m.Destructor {
		o.Destroy()
	}
}

// display handles wl_display's requests, and those of the registry it gives out.
func (c *Client) display(r *Request) {
	switch r.Name {
	case "sync":
		done := r.Made(0)
		done.Send("done", c.Server.serial)
		done.Destroy()
	case "get_registry":
		registry := r.Made(0)
		registry.Handle = c.bind
		c.registries = append(c.registries, registry)
		for i, g := range c.Server.globals {
			if !g.there(c) {
				continue
			}
			registry.Send("global", uint32(i+1), g.Interface, g.Version)
		}
	}
}

func (c *Client) bind(r *Request) {
	o, n := r.Made(1), int(r.Uint(0))-1
	if n < 0 || n >= len(c.Server.globals) || c.Server.globals[n].Interface != o.Interface.Name ||
		o.Version == 0 || o.Version > c.Server.globals[n].Version {
		c.objects[1].Error(invalidObject, "there is no global %d of kind %s version %d", n+1, o.Interface.Name, o.Version)
		return
	}
	if g := c.Server.globals[n]; g.trusted && !c.trusted {
		c.objects[1].Error(invalidObject, "there is no global %d for this app", n+1)
	} else if !g.gone { // else the app has not heard yet
		g.Bind(o)
	}
}

// New makes an object of the display's own, to be told to the app in an event.
func (c *Client) New(face string, version uint32) *Object {
	o := &Object{Client: c, ID: c.nextID, Interface: protocols.Named(face), Version: version}
	c.nextID++
	c.objects[o.ID] = o
	return o
}
