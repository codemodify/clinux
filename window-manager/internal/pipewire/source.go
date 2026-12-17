package pipewire

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// The objects a connection has: PipeWire itself, this program, and the node.
const (
	coreID   = 0
	clientID = 1
	nodeID   = 2
)

// Methods and events (pipewire/core.h, client.h, extensions/client-node.h).
const (
	coreHello        = 1
	coreVersion      = 4 // below 4 the server says bound_id, not bound_props
	corePong         = 3
	coreCreateObject = 6

	clientUpdateProperties = 2

	coreEventPing       = 2
	coreEventError      = 3
	coreEventBoundID    = 5
	coreEventBoundProps = 8
	coreEventAddMem     = 6
	coreEventRemoveMem  = 7

	nodeUpdate     = 2
	nodePortUpdate = 3
	nodeSetActive  = 4

	nodeEventTransport     = 0
	nodeEventSetIO         = 2
	nodeEventCommand       = 4
	nodeEventPortSetParam  = 7
	nodeEventUseBuffers    = 8
	nodeEventPortSetIO     = 9
	nodeEventSetActivation = 10
)

// SPA's numbers (spa/param, spa/node, spa/buffer).
const (
	objectFormat  = 0x40003
	objectBuffers = 0x40004
	objectMeta    = 0x40005
	objectIO      = 0x40006

	paramEnumFormat = 3
	paramFormat     = 4
	paramBuffers    = 5
	paramMeta       = 6
	paramIO         = 7

	paramRead  = 1 << 1
	paramWrite = 1 << 2

	formatMediaType    = 1
	formatMediaSubtype = 2
	formatVideoFormat  = 0x20001
	formatVideoSize    = 0x20003
	formatFramerate    = 0x20004
	formatMaxFramerate = 0x20005

	mediaVideo = 2
	subtypeRaw = 1

	videoRGBx = 7
	videoBGRx = 8
	videoRGBA = 11
	videoBGRA = 12

	dataMemPtr = 1
	dataMemFd  = 2
	dataMemID  = 4

	metaHeader = 1

	ioBuffers  = 1
	ioPosition = 7

	commandSuspend = 0
	commandPause   = 1
	commandStart   = 2

	statusNeedData = 1
	statusHaveData = 2

	invalid = 0xffffffff
)

// Where things are in a node's activation, the memory the nodes of a graph wake each other
// with (struct pw_node_activation in PipeWire's src/pipewire/private.h, 1.x).
const (
	actStatus        = 0
	actStateStatus   = 8 // state[0]: status, required, pending
	actStatePending  = 16
	actSignalTime    = 32
	actAwakeTime     = 40
	actFinishTime    = 48
	actClientVersion = 540
	actServerVersion = 544
	actActiveDriver  = 548
	actSize          = 2312

	notTriggered = 0
	triggered    = 1
	awake        = 2
	finished     = 3
	inactive     = 4
)

// Options name a source and say what it shows.
type Options struct {
	Name        string // node.name
	Description string // what people see, such as "Screen HDMI-A-1"
	Width       int
	Height      int
	Rate        int // pictures a second, at most
}

// Source is a video source other programs can read the pictures of: Node is the number
// they ask PipeWire for. Put gives it a picture.
type Source struct {
	conn    *conn
	options Options

	node  uint32
	bound chan struct{}
	done  chan struct{}
	err   error
	once  sync.Once

	mu       sync.Mutex
	width    int
	height   int
	format   uint32 // what was agreed: videoRGBx and the rest, 0 if nothing
	stride   int
	memory   map[uint32]block
	maps     [][]byte
	self     []byte // our activation
	wake     *os.File
	targets  map[uint32]*target
	ios      map[uint32][]byte // each reader's, by mix
	buffers  []*buffer
	queued   int // a buffer with a picture, not yet given, or -1
	seq      uint64
	running  bool
	position []byte // the driver's, where the clock is
}

// block is memory PipeWire has shared: a file.
type block struct {
	fd    int
	kind  uint32
	flags uint32
}

// target is a node to wake once ours is done.
type target struct {
	act []byte
	fd  int
	v1  bool
}

// buffer is where a picture goes, in memory the reader maps too.
type buffer struct {
	data   []byte
	chunk  []byte // offset, size, stride, flags
	header []byte // spa_meta_header, if there is one
	out    int    // how many readers have it
}

// NewSource connects to PipeWire and offers a source. It returns once PipeWire has
// numbered it.
func NewSource(ctx context.Context, o Options) (*Source, error) {
	if o.Width <= 0 || o.Height <= 0 {
		return nil, errors.New("pipewire: a source has no size")
	}
	if o.Rate <= 0 {
		o.Rate = 60
	}
	c, err := dial(socketPath())
	if err != nil {
		return nil, fmt.Errorf("pipewire: %w", err)
	}
	s := &Source{conn: c, options: o, width: o.Width, height: o.Height, bound: make(chan struct{}), done: make(chan struct{}),
		memory: map[uint32]block{}, targets: map[uint32]*target{}, ios: map[uint32][]byte{}, queued: -1}
	if err := s.introduce(); err != nil {
		c.close()
		return nil, fmt.Errorf("pipewire: %w", err)
	}
	go s.listen()
	select {
	case <-s.bound:
		return s, nil
	case <-s.done:
		return nil, s.err
	case <-ctx.Done():
		s.Close()
		return nil, ctx.Err()
	}
}

// Node is the number of the source in PipeWire.
func (s *Source) Node() uint32 { return s.node }

// Done is closed when the source is over; Err says why.
func (s *Source) Done() <-chan struct{} { return s.done }

func (s *Source) Err() error {
	select {
	case <-s.done:
		return s.err
	default:
		return nil
	}
}

// Close ends the source.
func (s *Source) Close() { s.fail(nil) }

func (s *Source) fail(err error) {
	s.once.Do(func() {
		s.err = err
		if err == nil {
			s.err = errors.New("pipewire: the source is closed")
		}
		s.mu.Lock()
		s.stop()
		wake := s.wake
		s.wake = nil
		s.mu.Unlock()
		s.conn.close()
		if wake != nil {
			wake.Close()
		}
		close(s.done)
		s.mu.Lock()
		s.clear()
		s.mu.Unlock()
	})
}

// clear lets go of every memory and file shared.
func (s *Source) clear() {
	for _, t := range s.targets {
		syscall.Close(t.fd)
	}
	s.targets = map[uint32]*target{}
	for _, b := range s.memory {
		syscall.Close(b.fd)
	}
	s.memory = map[uint32]block{}
	for _, m := range s.maps {
		syscall.Munmap(m)
	}
	s.maps, s.self, s.position, s.buffers, s.ios = nil, nil, nil, nil, map[uint32][]byte{}
}

// introduce says hello, names this program and makes the node with its one port.
func (s *Source) introduce() error {
	c := s.conn
	if err := c.send(coreID, coreHello, func(w *writer) { w.Struct(func() { w.Int(coreVersion) }) }); err != nil {
		return err
	}
	app := [][2]string{{"application.name", "CodaLinux"}, {"application.process.id", strconv.Itoa(os.Getpid())}}
	if err := c.send(clientID, clientUpdateProperties, func(w *writer) { w.Struct(func() { w.Dict(app) }) }); err != nil {
		return err
	}
	props := [][2]string{
		{"node.name", s.options.Name},
		{"node.description", s.options.Description},
		{"media.class", "Video/Source"},
		{"media.type", "Video"},
		{"media.category", "Capture"},
		{"media.role", "Screen"},
		{"node.want-driver", "true"},
	}
	err := c.send(coreID, coreCreateObject, func(w *writer) {
		w.Struct(func() {
			w.String("client-node")
			w.String("PipeWire:Interface:ClientNode")
			w.Int(6)
			w.Dict(props)
			w.Int(nodeID)
		})
	})
	if err != nil {
		return err
	}
	err = c.send(nodeID, nodeUpdate, func(w *writer) {
		w.Struct(func() {
			w.Int(1<<0 | 1<<1) // params, info
			w.Int(0)
			w.Struct(func() {
				w.Int(0) // inputs
				w.Int(1) // outputs
				// flags and params; never the props bit with no props:
				// the server then updates from a NULL dict and crashes.
				w.Long(1 | 4)
				w.Long(1) // in real time
				w.Int(0)  // props, given already
				w.Int(0)  // params
			})
		})
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	err = s.updatePort()
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return c.send(nodeID, nodeSetActive, func(w *writer) { w.Struct(func() { w.Bool(true) }) })
}

// updatePort says what the port offers, and what was agreed.
func (s *Source) updatePort() error {
	type param struct {
		id    uint32
		flags uint32
		write func(w *writer)
	}
	params := []param{
		{paramEnumFormat, paramRead, s.enumFormat},
		{paramMeta, paramRead, func(w *writer) {
			w.Object(objectMeta, paramMeta, func() {
				w.Prop(1, 0)
				w.ID(metaHeader)
				w.Prop(2, 0)
				w.Int(32)
			})
		}},
		{paramIO, paramRead, func(w *writer) {
			w.Object(objectIO, paramIO, func() {
				w.Prop(1, 0)
				w.ID(ioBuffers)
				w.Prop(2, 0)
				w.Int(8)
			})
		}},
	}
	formatFlags, buffersFlags := uint32(paramWrite), uint32(0)
	if s.format != 0 {
		formatFlags |= paramRead
		buffersFlags = paramRead
		params = append(params, param{paramFormat, 0, s.agreed}, param{paramBuffers, 0, s.wantBuffers})
	}
	return s.conn.send(nodeID, nodePortUpdate, func(w *writer) {
		w.Struct(func() {
			w.Int(1) // output
			w.Int(0) // port 0
			w.Int(1<<0 | 1<<1)
			w.Int(int32(len(params)))
			for _, p := range params {
				p.write(w)
			}
			w.Struct(func() {
				w.Long(1 | 2 | 4 | 8) // flags, rate, props, params
				w.Long(0)
				w.Int(0)
				w.Int(1)
				w.Int(1)
				w.String("port.name")
				w.String("video")
				w.Int(5)
				for _, p := range []struct{ id, flags uint32 }{
					{paramEnumFormat, paramRead}, {paramMeta, paramRead}, {paramIO, paramRead},
					{paramFormat, formatFlags}, {paramBuffers, buffersFlags},
				} {
					w.ID(p.id)
					w.Int(int32(p.flags))
				}
			})
		})
	})
}

// enumFormat is the pictures offered: raw video, in the display's own byte order first.
func (s *Source) enumFormat(w *writer) {
	w.Object(objectFormat, paramEnumFormat, func() {
		w.Prop(formatMediaType, 0)
		w.ID(mediaVideo)
		w.Prop(formatMediaSubtype, 0)
		w.ID(subtypeRaw)
		w.Prop(formatVideoFormat, 0)
		w.Choice(choiceEnum, podID, 4, videoRGBx, videoRGBx, videoRGBA, videoBGRx, videoBGRA)
		w.Prop(formatVideoSize, 0)
		w.Rectangle(uint32(s.width), uint32(s.height))
		w.Prop(formatFramerate, 0)
		w.Fraction(0, 1)
		w.Prop(formatMaxFramerate, 0)
		r := uint32(s.options.Rate)
		w.Choice(choiceRange, podFraction, 8, r, 1, 1, 1, r, 1)
	})
}

func (s *Source) agreed(w *writer) {
	w.Object(objectFormat, paramFormat, func() {
		w.Prop(formatMediaType, 0)
		w.ID(mediaVideo)
		w.Prop(formatMediaSubtype, 0)
		w.ID(subtypeRaw)
		w.Prop(formatVideoFormat, 0)
		w.ID(s.format)
		w.Prop(formatVideoSize, 0)
		w.Rectangle(uint32(s.width), uint32(s.height))
		w.Prop(formatFramerate, 0)
		w.Fraction(0, 1)
		w.Prop(formatMaxFramerate, 0)
		w.Fraction(uint32(s.options.Rate), 1)
	})
}

func (s *Source) wantBuffers(w *writer) {
	w.Object(objectBuffers, paramBuffers, func() {
		w.Prop(1, 0)
		w.Choice(choiceRange, podInt, 4, 8, 2, 16)
		w.Prop(2, 0)
		w.Int(1)
		w.Prop(3, 0)
		w.Int(int32(s.stride * s.height))
		w.Prop(4, 0)
		w.Int(int32(s.stride))
		w.Prop(6, 0)
		w.Choice(choiceFlags, podInt, 4, 1<<dataMemFd|1<<dataMemPtr)
	})
}

// listen handles what PipeWire says, until the connection is over.
func (s *Source) listen() {
	for {
		m, err := s.conn.receive()
		if err != nil {
			s.fail(err)
			return
		}
		files := m.files
		err = s.handle(m)
		for _, fd := range files {
			if fd >= 0 {
				syscall.Close(fd)
			}
		}
		if err != nil {
			s.fail(err)
			return
		}
	}
}

// take is a file a message brought, which is then no longer closed after it.
func take(m message, at int64) int {
	if at < 0 || at >= int64(len(m.files)) {
		return -1
	}
	fd := m.files[at]
	m.files[at] = -1
	return fd
}

func (s *Source) handle(m message) error {
	p, _, err := readPOD(m.body)
	if err != nil {
		return err
	}
	f, err := p.fields()
	if err != nil {
		return err
	}
	ints := func(n int) ([]uint32, bool) {
		if len(f) < n {
			return nil, false
		}
		v := make([]uint32, n)
		for i := range n {
			x, ok := f[i].Int()
			if !ok {
				if id, ok2 := f[i].ID(); ok2 {
					x, ok = int32(id), true
				}
			}
			if !ok {
				return nil, false
			}
			v[i] = uint32(x)
		}
		return v, true
	}
	switch {
	case m.id == coreID && m.op == coreEventPing:
		v, ok := ints(2)
		if !ok {
			return errPOD
		}
		return s.conn.send(coreID, corePong, func(w *writer) { w.Struct(func() { w.Int(int32(v[0])); w.Int(int32(v[1])) }) })
	case m.id == coreID && m.op == coreEventError:
		v, _ := ints(3)
		text := ""
		if len(f) > 3 {
			text, _ = f[3].String()
		}
		if len(v) == 3 && (v[0] == coreID || v[0] == nodeID) {
			return fmt.Errorf("pipewire: %s (%d)", text, int32(v[2]))
		}
	case m.id == coreID && (m.op == coreEventBoundProps || m.op == coreEventBoundID):
		v, ok := ints(2)
		if ok && v[0] == nodeID && s.node == 0 {
			s.node = v[1]
			close(s.bound)
		}
	case m.id == coreID && m.op == coreEventAddMem:
		if len(f) < 4 {
			return errPOD
		}
		id, ok1 := f[0].Int()
		kind, ok2 := f[1].ID()
		at, ok3 := f[2].Fd()
		flags, ok4 := f[3].Int()
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return errPOD
		}
		s.mu.Lock()
		if old, ok := s.memory[uint32(id)]; ok {
			syscall.Close(old.fd)
		}
		s.memory[uint32(id)] = block{fd: take(m, at), kind: kind, flags: uint32(flags)}
		s.mu.Unlock()
	case m.id == coreID && m.op == coreEventRemoveMem:
		v, ok := ints(1)
		if !ok {
			return errPOD
		}
		s.mu.Lock()
		if b, ok := s.memory[v[0]]; ok {
			syscall.Close(b.fd)
			delete(s.memory, v[0])
		}
		s.mu.Unlock()
	case m.id == nodeID:
		return s.nodeEvent(m, f, ints)
	}
	return nil
}

func (s *Source) nodeEvent(m message, f []pod, ints func(int) ([]uint32, bool)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch m.op {
	case nodeEventTransport:
		if len(f) < 5 {
			return errPOD
		}
		r, ok1 := f[0].Fd()
		w, ok2 := f[1].Fd()
		mem, ok3 := f[2].Int()
		off, ok4 := f[3].Int()
		size, ok5 := f[4].Int()
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
			return errPOD
		}
		act, err := s.mapMemory(uint32(mem), uint32(off), uint32(size))
		if err != nil {
			return err
		}
		if len(act) < actSize {
			return errors.New("pipewire: the activation is too small")
		}
		s.self = act
		store32(act, actClientVersion, 1)
		if s.running {
			store32(act, actStatus, finished)
		}
		s.followDriver()
		readfd, writefd := take(m, r), take(m, w)
		if writefd >= 0 {
			syscall.Close(writefd) // for drivers that are profiled
		}
		if readfd < 0 {
			return errors.New("pipewire: no file to be woken by")
		}
		syscall.SetNonblock(readfd, true)
		if s.wake != nil {
			s.wake.Close()
		}
		s.wake = os.NewFile(uintptr(readfd), "pipewire-wake")
		go s.cycles(s.wake)
		return s.conn.send(nodeID, nodeSetActive, func(w *writer) { w.Struct(func() { w.Bool(true) }) })
	case nodeEventSetIO:
		v, ok := ints(4)
		if !ok {
			return errPOD
		}
		if v[0] == ioPosition {
			s.position = nil
			if v[1] != invalid {
				p, err := s.mapMemory(v[1], v[2], v[3])
				if err != nil {
					return err
				}
				s.position = p
			}
			s.followDriver()
		}
	case nodeEventCommand:
		if len(f) < 1 {
			return errPOD
		}
		kind, id, _, err := f[0].object()
		if err != nil || kind != 0x30002 {
			return nil
		}
		switch id {
		case commandStart:
			s.running = true
			if s.self != nil {
				store32(s.self, actStatus, finished)
			}
		case commandPause, commandSuspend:
			s.stop()
		}
	case nodeEventPortSetParam:
		if len(f) < 5 {
			return errPOD
		}
		id, _ := f[2].ID()
		if id != paramFormat {
			return nil
		}
		s.agree(f[4])
		return s.updatePort()
	case nodeEventUseBuffers:
		return s.useBuffers(f)
	case nodeEventPortSetIO:
		v, ok := ints(7)
		if !ok {
			return errPOD
		}
		mix, id := v[2], v[3]
		if id != ioBuffers {
			return nil
		}
		delete(s.ios, mix)
		if v[4] != invalid {
			io, err := s.mapMemory(v[4], v[5], v[6])
			if err != nil {
				return err
			}
			if len(io) < 8 {
				return errPOD
			}
			s.ios[mix] = io
		}
	case nodeEventSetActivation:
		if len(f) < 5 {
			return errPOD
		}
		node, ok1 := f[0].Int()
		at, ok2 := f[1].Fd()
		mem, ok3 := f[2].Int()
		off, ok4 := f[3].Int()
		size, ok5 := f[4].Int()
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
			return errPOD
		}
		if old, ok := s.targets[uint32(node)]; ok {
			syscall.Close(old.fd)
			delete(s.targets, uint32(node))
		}
		if uint32(mem) == invalid {
			return nil
		}
		act, err := s.mapMemory(uint32(mem), uint32(off), uint32(size))
		if err != nil {
			return err
		}
		if len(act) < actSize {
			return errors.New("pipewire: an activation is too small")
		}
		fd := take(m, at)
		if fd < 0 {
			return errors.New("pipewire: no file to wake a node by")
		}
		s.targets[uint32(node)] = &target{act: act, fd: fd, v1: load32(act, actServerVersion) >= 1}
	}
	return nil
}

// followDriver tells the driver that we are its: it wakes only those that are.
func (s *Source) followDriver() {
	if s.self == nil || len(s.position) < 8 {
		return
	}
	store32(s.self, actActiveDriver, load32(s.position, 4)) // position.clock.id
}

// stop is the node no longer woken; what was waiting on it is woken.
func (s *Source) stop() {
	s.running = false
	if s.self == nil {
		return
	}
	old := swap32(s.self, actStatus, inactive)
	if old <= awake {
		now := monotonic()
		for _, t := range s.targets {
			t.trigger(now)
		}
	}
}

// agree takes the format a reader has chosen, or none.
func (s *Source) agree(p pod) {
	s.format, s.stride = 0, 0
	s.dropBuffers()
	_, _, props, err := p.object()
	if err != nil {
		return
	}
	format := uint32(0)
	w, h := uint32(s.width), uint32(s.height)
	for _, pr := range props {
		switch pr.key {
		case formatVideoFormat:
			format, _ = pr.value.ID()
		case formatVideoSize:
			if a, b, ok := pr.value.Rectangle(); ok {
				w, h = a, b
			}
		}
	}
	switch format {
	case videoRGBx, videoRGBA, videoBGRx, videoBGRA:
	default:
		return
	}
	if int(w) != s.width || int(h) != s.height {
		return // pictures of another size are not made
	}
	s.format, s.stride = format, s.width*4
}

func (s *Source) dropBuffers() { s.buffers, s.queued = nil, -1 }

// useBuffers takes the buffers PipeWire has made for the port.
func (s *Source) useBuffers(f []pod) error {
	v := make([]uint32, 0, 8)
	next := 0
	num := func() (uint32, bool) {
		if next >= len(f) {
			return 0, false
		}
		p := f[next]
		next++
		if x, ok := p.Int(); ok {
			return uint32(x), true
		}
		return p.ID()
	}
	for range 5 {
		x, ok := num()
		if !ok {
			return errPOD
		}
		v = append(v, x)
	}
	count := v[4]
	if count > 64 {
		return errors.New("pipewire: too many buffers")
	}
	s.dropBuffers()
	var all []*buffer
	for range count {
		mem, ok1 := num()
		off, ok2 := num()
		size, ok3 := num()
		metas, ok4 := num()
		if !ok1 || !ok2 || !ok3 || !ok4 || metas > 16 {
			return errPOD
		}
		region, err := s.mapMemory(mem, off, size)
		if err != nil {
			return err
		}
		b := &buffer{}
		at := 0
		for range metas {
			kind, ok1 := num()
			msize, ok2 := num()
			if !ok1 || !ok2 {
				return errPOD
			}
			if at+int(msize) > len(region) {
				return errPOD
			}
			if kind == metaHeader && msize >= 32 {
				b.header = region[at : at+32]
			}
			at += (int(msize) + 7) &^ 7
		}
		datas, ok := num()
		if !ok || datas > 4 {
			return errPOD
		}
		for j := range datas {
			kind, ok1 := num()
			id, ok2 := num()
			_, ok3 := num() // flags
			mapoffset, ok4 := num()
			maxsize, ok5 := num()
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
				return errPOD
			}
			chunk := at + 16*int(j)
			if chunk+16 > len(region) {
				return errPOD
			}
			if j > 0 {
				continue // pictures have one plane
			}
			b.chunk = region[chunk : chunk+16]
			switch kind {
			case dataMemPtr:
				if uint64(id)+uint64(maxsize) > uint64(len(region)) {
					return errPOD
				}
				b.data = region[id : id+maxsize]
			case dataMemID, dataMemFd:
				data, err := s.mapMemory(id, mapoffset, maxsize)
				if err != nil {
					return err
				}
				b.data = data
			default:
				return fmt.Errorf("pipewire: memory of kind %d is not known", kind)
			}
		}
		if b.data == nil || b.chunk == nil {
			return errPOD
		}
		all = append(all, b)
	}
	s.buffers = all
	return nil
}

// mapMemory maps part of a memory PipeWire has shared.
func (s *Source) mapMemory(id, offset, size uint32) ([]byte, error) {
	b, ok := s.memory[id]
	if !ok || b.fd < 0 {
		return nil, fmt.Errorf("pipewire: memory %d is not known", id)
	}
	if size == 0 {
		return nil, errors.New("pipewire: memory of no size")
	}
	page := uint32(os.Getpagesize())
	from := offset / page * page
	m, err := syscall.Mmap(b.fd, int64(from), int(offset-from+size), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		return nil, fmt.Errorf("pipewire: memory %d: %w", id, err)
	}
	s.maps = append(s.maps, m)
	return m[offset-from:], nil
}

// Wants says whether a picture would be read: a reader has agreed to a format with the
// size given, and has buffers.
func (s *Source) Wants() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running && s.format != 0 && len(s.buffers) > 0 && len(s.ios) > 0
}

// Size is the size of the pictures.
func (s *Source) Size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.width, s.height
}

// Resize offers pictures of another size: the reader agrees again.
func (s *Source) Resize(width, height int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if width == s.width && height == s.height {
		return nil
	}
	s.width, s.height = width, height
	s.format, s.stride = 0, 0
	s.dropBuffers()
	return s.updatePort()
}

// Put gives the source a picture: width×height pixels of 4 bytes, red first, stride bytes a
// row apart. It is read at the next cycle of the graph. It returns false when nothing was
// taken, as no reader wants a picture or no buffer is free.
func (s *Source) Put(pix []byte, stride int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running || s.format == 0 || len(s.ios) == 0 {
		return false
	}
	at := s.queued
	if at < 0 {
		for i, b := range s.buffers {
			if b.out == 0 {
				at = i
				break
			}
		}
	}
	if at < 0 {
		return false
	}
	b := s.buffers[at]
	row := s.width * 4
	if len(b.data) < s.stride*(s.height-1)+row || len(pix) < stride*(s.height-1)+row {
		return false
	}
	swap := s.format == videoBGRx || s.format == videoBGRA
	for y := range s.height {
		to, from := b.data[y*s.stride:y*s.stride+row], pix[y*stride:y*stride+row]
		if !swap {
			copy(to, from)
			continue
		}
		for x := 0; x < row; x += 4 {
			to[x], to[x+1], to[x+2], to[x+3] = from[x+2], from[x+1], from[x], from[x+3]
		}
	}
	le.PutUint32(b.chunk[0:], 0)
	le.PutUint32(b.chunk[4:], uint32(s.stride*s.height))
	le.PutUint32(b.chunk[8:], uint32(s.stride))
	le.PutUint32(b.chunk[12:], 0)
	if b.header != nil {
		s.seq++
		le.PutUint32(b.header[0:], 0)
		le.PutUint32(b.header[4:], 0)
		le.PutUint64(b.header[8:], uint64(monotonic()))
		le.PutUint64(b.header[16:], 0)
		le.PutUint64(b.header[24:], s.seq)
	}
	s.queued = at
	return true
}

// cycles waits to be woken by the graph, and does our part each time.
func (s *Source) cycles(wake *os.File) {
	var b [8]byte
	for {
		if _, err := wake.Read(b[:]); err != nil {
			return
		}
		s.cycle()
	}
}

// cycle is our part of the graph's cycle: the picture waiting is handed to the readers,
// and the nodes after ours are woken (process_node in PipeWire's impl-node.c).
func (s *Source) cycle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.self
	if a == nil || !cas32(a, actStatus, triggered, awake) {
		return
	}
	now := monotonic()
	store64(a, actAwakeTime, now)
	status := uint32(statusNeedData)
	if s.running {
		status = s.produce()
	}
	store32(a, actStateStatus, status)
	now = monotonic()
	done := cas32(a, actStatus, awake, finished)
	store64(a, actFinishTime, now)
	if done {
		for _, t := range s.targets {
			t.trigger(now)
		}
	}
}

// produce hands each reader the picture waiting, and takes back the buffers it is done
// with (impl_node_process_output in PipeWire's stream.c).
func (s *Source) produce() uint32 {
	status := uint32(statusNeedData)
	for _, io := range s.ios {
		if load32(io, 0) == statusHaveData {
			status = statusHaveData
			continue
		}
		if id := load32(io, 4); id < uint32(len(s.buffers)) && s.buffers[id].out > 0 {
			s.buffers[id].out--
		}
		if s.queued >= 0 && s.queued < len(s.buffers) {
			s.buffers[s.queued].out++
			store32(io, 4, uint32(s.queued))
			store32(io, 0, statusHaveData)
			status = statusHaveData
		} else {
			store32(io, 4, invalid)
			store32(io, 0, statusNeedData)
		}
	}
	s.queued = -1
	return status
}

// trigger counts us done for the node, and wakes it when nothing else is awaited.
func (t *target) trigger(now int64) {
	if add32(t.act, actStatePending, -1) != 0 {
		return
	}
	if t.v1 {
		if !cas32(t.act, actStatus, notTriggered, triggered) {
			return
		}
	} else {
		store32(t.act, actStatus, triggered)
	}
	store64(t.act, actSignalTime, now)
	var one [8]byte
	le.PutUint64(one[:], 1)
	syscall.Write(t.fd, one[:])
}

// The activations are shared with other processes: they are read and written atomically.

func word(b []byte, at int) *uint32 { return (*uint32)(unsafe.Pointer(&b[at])) }

func load32(b []byte, at int) uint32 { return atomic.LoadUint32(word(b, at)) }

func store32(b []byte, at int, v uint32) { atomic.StoreUint32(word(b, at), v) }

func swap32(b []byte, at int, v uint32) uint32 { return atomic.SwapUint32(word(b, at), v) }

func cas32(b []byte, at int, old, v uint32) bool {
	return atomic.CompareAndSwapUint32(word(b, at), old, v)
}

func add32(b []byte, at int, delta int32) int32 {
	return atomic.AddInt32((*int32)(unsafe.Pointer(&b[at])), delta)
}

func store64(b []byte, at int, v int64) {
	atomic.StoreUint64((*uint64)(unsafe.Pointer(&b[at])), uint64(v))
}

// monotonic is the time as PipeWire counts it: CLOCK_MONOTONIC, in nanoseconds.
func monotonic() int64 {
	var ts syscall.Timespec
	if _, _, e := syscall.Syscall(syscall.SYS_CLOCK_GETTIME, 1, uintptr(unsafe.Pointer(&ts)), 0); e != 0 {
		return time.Now().UnixNano()
	}
	return ts.Nano()
}
