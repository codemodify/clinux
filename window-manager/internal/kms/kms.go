package kms

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	paint2d "goframework.io/graphics-paint2d"
	edid "goframework.io/system-info-source-shared-edid"
)

// Card is a graphics card that has screens.
type Card struct {
	file  *os.File
	fd    int
	names map[uint32]string // of properties
	last  uint64            // number given to a way through the card
}

// Screen is a connected screen and the part of the card that feeds it.
type Screen struct {
	Name              string
	Make, Model       string // as it tells, or ""
	Mode              Mode
	Preferred         Mode
	Modes             []Mode
	WidthMM, HeightMM int
	// Formats the screen takes pictures in, as a painter needs them.
	Formats []paint2d.FrameFormat

	card                   *Card
	connector, crtc, plane uint32
	connectorProps         map[string]uint32
	crtcProps, planeProps  map[string]uint32
	modeBlob               uint32
	gammaSize              uint64 // entries in the card's gamma table, 0 if it has none
	gammaBlob              uint32 // the table shown, or waiting to be
	gammaDue               bool   // the next picture brings the table with it
	ctm                    bool   // the card mixes colours by a matrix
	ctmBlob                uint32 // the matrix shown, or waiting to be; 0 for none
	lit                    bool
	number                 uint64 // flips carry it
	told                   []byte // what the monitor says about itself
	failed                 bool   // the cable could not carry the picture any more
}

// Open uses a card's device file, which must come from the seat.
func Open(file *os.File) (*Card, error) {
	c := &Card{file: file, fd: int(file.Fd()), names: map[uint32]string{}}
	for _, capability := range []uint64{clientUniversal, clientAtomic} {
		if err := ioctl(c.fd, write, 0x0d, &clientCap{capability, 1}); err != nil {
			return nil, fmt.Errorf("this graphics card cannot change pictures as a whole (atomic): %w", err)
		}
	}
	return c, nil
}

// FD is the card's descriptor.
func (c *Card) FD() int { return c.fd }

// Node is the number of the device file that apps draw with: the one for drawing only, if
// the card has it.
func (c *Card) Node() (uint64, error) {
	var s syscall.Stat_t
	if err := syscall.Fstat(c.fd, &s); err != nil {
		return 0, err
	}
	major, minor := s.Rdev>>8&0xfff, s.Rdev&0xff|s.Rdev>>12&0xfff00
	found, _ := filepath.Glob(fmt.Sprintf("/sys/dev/char/%d:%d/device/drm/renderD*", major, minor))
	for _, path := range found {
		var r syscall.Stat_t
		if syscall.Stat("/dev/dri/"+filepath.Base(path), &r) == nil {
			return r.Rdev, nil
		}
	}
	return s.Rdev, nil
}

var connectorKinds = []string{"Unknown", "VGA", "DVI-I", "DVI-D", "DVI-A", "Composite", "SVIDEO", "LVDS", "Component",
	"DIN", "DP", "HDMI-A", "HDMI-B", "TV", "eDP", "Virtual", "DSI", "DPI", "Writeback", "SPI", "USB"}

// Screens finds the connected screens, each with its own way through the card. Those of
// now that are still there keep theirs, and are the same as before.
func (c *Card) Screens(now []*Screen) ([]*Screen, error) {
	var r resources
	if err := ioctl(c.fd, read|write, 0xa0, &r); err != nil {
		return nil, fmt.Errorf("list screens: %w", err)
	}
	crtcs, connectors := make([]uint32, r.countCRTCs), make([]uint32, r.countConnectors)
	r = resources{crtcs: address(crtcs), connectors: address(connectors), countCRTCs: r.countCRTCs, countConnectors: r.countConnectors}
	err := ioctl(c.fd, read|write, 0xa0, &r)
	runtime.KeepAlive(crtcs)
	if err != nil {
		return nil, err
	}
	planes, err := c.planes()
	if err != nil {
		return nil, err
	}
	var screens []*Screen
	used := map[uint32]bool{}
	type fresh struct {
		*Screen
		possible uint32
	}
	var found []fresh
	for _, id := range connectors {
		s, possible, err := c.connector(id)
		if err == syscall.ENOENT {
			continue // a dock has gone, and its sockets with it
		}
		if err != nil {
			return nil, err
		}
		if s == nil {
			continue
		}
		same := false
		for _, old := range now {
			if old.connector == id && bytes.Equal(old.told, s.told) && slices.Equal(old.Modes, s.Modes) {
				if s.failed {
					old.Forget()
				}
				screens, same = append(screens, old), true
				used[old.crtc], used[old.plane] = true, true
			}
		}
		if !same {
			found = append(found, fresh{s, possible})
		}
	}
	for _, f := range found {
		s, possible := f.Screen, f.possible
		for i, crtc := range crtcs {
			if used[crtc] || possible&(1<<i) == 0 {
				continue
			}
			for _, p := range planes {
				if p.possibleCRTCs&(1<<i) != 0 && p.primary && !used[p.id] {
					s.crtc, s.plane, s.planeProps, s.Formats = crtc, p.id, p.props, p.formats
					break
				}
			}
			if s.plane != 0 {
				break
			}
		}
		if s.plane == 0 {
			continue // more screens than the card can feed
		}
		used[s.crtc], used[s.plane] = true, true
		c.last++
		s.number = c.last
		var values map[string]uint64
		if s.crtcProps, values, err = c.properties(s.crtc, objectCRTC); err != nil {
			return nil, err
		}
		if _, ok := s.crtcProps["GAMMA_LUT"]; ok {
			s.gammaSize = values["GAMMA_LUT_SIZE"]
		}
		_, s.ctm = s.crtcProps["CTM"]
		screens = append(screens, s)
	}
	return screens, nil
}

func (c *Card) connector(id uint32) (*Screen, uint32, error) {
	q := getConnector{id: id}
	if err := ioctl(c.fd, read|write, 0xa7, &q); err != nil {
		return nil, 0, err
	}
	if q.connection != connected || q.countModes == 0 {
		return nil, 0, nil
	}
	modes, encoders := make([]Mode, q.countModes), make([]uint32, q.countEncoders)
	q = getConnector{id: id, modes: address(modes), encoders: address(encoders), countModes: q.countModes, countEncoders: q.countEncoders}
	if err := ioctl(c.fd, read|write, 0xa7, &q); err != nil {
		return nil, 0, err
	}
	modes = modes[:min(int(q.countModes), len(modes))]
	if len(modes) == 0 {
		return nil, 0, nil
	}
	kind := "Unknown"
	if int(q.kind) < len(connectorKinds) {
		kind = connectorKinds[q.kind]
	}
	s := &Screen{Name: fmt.Sprintf("%s-%d", kind, q.kindID), Mode: modes[0], Modes: modes, WidthMM: int(q.widthMM), HeightMM: int(q.heightMM), card: c, connector: id}
	for _, m := range modes {
		if m.kind&modePreferred != 0 {
			s.Mode = m
			break
		}
	}
	s.Preferred = s.Mode
	var possible uint32
	for _, e := range encoders {
		enc := getEncoder{id: e}
		if ioctl(c.fd, read|write, 0xa6, &enc) == nil {
			possible |= enc.possibleCRTCs
		}
	}
	props, values, err := c.properties(id, objectConnector)
	if err != nil {
		return nil, 0, err
	}
	s.connectorProps, s.failed = props, values["link-status"] == 1
	if blob := values["EDID"]; blob != 0 {
		if s.told, err = c.blob(uint32(blob)); err == nil {
			s.Make, s.Model = describe(s.told)
		}
	}
	return s, possible, nil
}

// describe reads who made a monitor and which one it is.
func describe(told []byte) (maker, model string) {
	e, err := edid.Parse(told)
	if err != nil {
		return "", ""
	}
	model = e.Name
	if model == "" {
		model = fmt.Sprintf("%04X", e.ProductCode)
	}
	serial := e.SerialText
	if serial == "" && e.SerialNumber != 0 {
		serial = fmt.Sprintf("%08X", e.SerialNumber)
	}
	return clean(e.VendorCode), clean(model + " " + serial)
}

// clean leaves what can be shown of a text that a monitor has made up.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// Use changes the mode. It shows with the next picture, which has the new size.
func (s *Screen) Use(m Mode) {
	s.freeMode()
	s.Mode, s.lit = m, false
	s.card.last++ // what is said about pictures of the old size is void
	s.number = s.card.last
}

func (s *Screen) freeMode() {
	if s.modeBlob != 0 {
		ioctl(s.card.fd, read|write, 0xbe, &s.modeBlob)
		s.modeBlob = 0
	}
}

type plane struct {
	id, possibleCRTCs uint32
	primary           bool
	props             map[string]uint32
	formats           []paint2d.FrameFormat
}

func (c *Card) planes() ([]plane, error) {
	var r planeResources
	if err := ioctl(c.fd, read|write, 0xb5, &r); err != nil {
		return nil, fmt.Errorf("list planes: %w", err)
	}
	ids := make([]uint32, r.count)
	r.planes = address(ids)
	if err := ioctl(c.fd, read|write, 0xb5, &r); err != nil {
		return nil, err
	}
	var out []plane
	for _, id := range ids {
		q := getPlane{id: id}
		if err := ioctl(c.fd, read|write, 0xb6, &q); err != nil {
			return nil, err
		}
		formats := make([]uint32, q.countFormats)
		q.formats = address(formats)
		if err := ioctl(c.fd, read|write, 0xb6, &q); err != nil {
			return nil, err
		}
		props, values, err := c.properties(id, objectPlane)
		if err != nil {
			return nil, err
		}
		p := plane{id: id, possibleCRTCs: q.possibleCRTCs, primary: values["type"] == 1, props: props}
		if blob := values["IN_FORMATS"]; blob != 0 {
			data, err := c.blob(uint32(blob))
			if err != nil {
				return nil, err
			}
			p.formats = parseFormats(data)
		} else {
			for _, f := range formats {
				p.formats = append(p.formats, paint2d.FrameFormat{Fourcc: f, Modifiers: []uint64{paint2d.DRMFormatModInvalid}})
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// parseFormats reads the kernel's table of picture formats and memory layouts.
func parseFormats(b []byte) []paint2d.FrameFormat {
	if len(b) < 24 {
		return nil
	}
	le := binary.LittleEndian
	count, at := int(le.Uint32(b[8:])), int(le.Uint32(b[12:]))
	mods, modsAt := int(le.Uint32(b[16:])), int(le.Uint32(b[20:]))
	if count > 4096 || mods > 4096 || at+4*count > len(b) || modsAt+24*mods > len(b) {
		return nil
	}
	out := make([]paint2d.FrameFormat, count)
	for i := range out {
		out[i].Fourcc = le.Uint32(b[at+4*i:])
	}
	for i := range mods {
		m := b[modsAt+24*i:]
		mask, first := le.Uint64(m), int(le.Uint32(m[8:]))
		for bit := range 64 {
			if mask&(1<<bit) != 0 && first+bit < count {
				f := &out[first+bit]
				f.Modifiers = append(f.Modifiers, le.Uint64(m[16:]))
			}
		}
	}
	return out
}

func (c *Card) blob(id uint32) ([]byte, error) {
	q := getBlob{id: id}
	if err := ioctl(c.fd, read|write, 0xac, &q); err != nil {
		return nil, err
	}
	data := make([]byte, q.length)
	q.data = address(data)
	err := ioctl(c.fd, read|write, 0xac, &q)
	runtime.KeepAlive(data)
	return data, err
}

// properties are an object's properties: their numbers and their values, by name.
func (c *Card) properties(object, kind uint32) (map[string]uint32, map[string]uint64, error) {
	q := objectProperties{object: object, kind: kind}
	if err := ioctl(c.fd, read|write, 0xb9, &q); err != nil {
		return nil, nil, fmt.Errorf("read properties: %w", err)
	}
	ids, values := make([]uint32, q.count), make([]uint64, q.count)
	q.props, q.values = address(ids), address(values)
	if err := ioctl(c.fd, read|write, 0xb9, &q); err != nil {
		return nil, nil, fmt.Errorf("read properties: %w", err)
	}
	numbers, now := map[string]uint32{}, map[string]uint64{}
	for i, id := range ids {
		name, ok := c.names[id]
		if !ok {
			p := getProperty{id: id}
			if err := ioctl(c.fd, read|write, 0xaa, &p); err != nil {
				return nil, nil, err
			}
			name, _, _ = strings.Cut(string(p.name[:]), "\x00")
			c.names[id] = name
		}
		numbers[name], now[name] = id, values[i]
	}
	return numbers, now, nil
}

// Picture is a buffer the card can show.
type Picture struct {
	card   *Card
	fb     uint32
	handle uint32
	dumb   bool
	// Pix is the picture's memory where the program writes it itself.
	Pix           []byte
	Stride        int
	Width, Height int
}

// Import makes a painter's buffer showable, without copying it.
func (c *Card) Import(b *paint2d.FrameBuffer) (*Picture, error) {
	q := addFB{width: uint32(b.Width), height: uint32(b.Height), format: b.Fourcc}
	opened := map[uint32]bool{}
	defer func() {
		for h := range opened {
			ioctl(c.fd, write, 0x09, &closeGEM{handle: h})
		}
	}()
	for i, p := range b.Planes {
		h := primeHandle{fd: int32(p.FD)}
		if err := ioctl(c.fd, read|write, 0x2e, &h); err != nil {
			return nil, fmt.Errorf("take the painter's buffer: %w", err)
		}
		opened[h.handle] = true
		q.handles[i], q.pitches[i], q.offsets[i] = h.handle, p.Stride, p.Offset
		if b.Modifier != paint2d.DRMFormatModInvalid {
			q.modifiers[i], q.flags = b.Modifier, framebufferMods
		}
	}
	if err := ioctl(c.fd, read|write, 0xb8, &q); err != nil {
		return nil, fmt.Errorf("show the painter's buffer: %w", err)
	}
	return &Picture{card: c, fb: q.id, Width: b.Width, Height: b.Height}, nil
}

// NewPicture is a picture in ordinary memory, for a machine whose painter has no
// buffers the card can show.
func (c *Card) NewPicture(w, h int) (*Picture, error) {
	d := createDumb{width: uint32(w), height: uint32(h), bpp: 32}
	if err := ioctl(c.fd, read|write, 0xb2, &d); err != nil {
		return nil, fmt.Errorf("make a picture: %w", err)
	}
	p := &Picture{card: c, handle: d.handle, dumb: true, Stride: int(d.pitch), Width: w, Height: h}
	q := addFB{width: uint32(w), height: uint32(h), format: paint2d.FourccXRGB8888}
	q.handles[0], q.pitches[0] = d.handle, d.pitch
	if err := ioctl(c.fd, read|write, 0xb8, &q); err != nil {
		p.Close()
		return nil, fmt.Errorf("make a picture: %w", err)
	}
	p.fb = q.id
	m := mapDumb{handle: d.handle}
	err := ioctl(c.fd, read|write, 0xb3, &m)
	if err == nil {
		p.Pix, err = syscall.Mmap(c.fd, int64(m.offset), int(d.size), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	}
	if err != nil {
		p.Close()
		return nil, fmt.Errorf("reach a picture's memory: %w", err)
	}
	return p, nil
}

// Close frees the picture. If it is on a screen, the screen goes dark.
func (p *Picture) Close() {
	if p.Pix != nil {
		syscall.Munmap(p.Pix)
		p.Pix = nil
	}
	if p.fb != 0 {
		ioctl(p.card.fd, read|write, 0xaf, &p.fb)
		p.fb = 0
	}
	if p.dumb && p.handle != 0 {
		ioctl(p.card.fd, read|write, 0xb4, &p.handle)
		p.handle = 0
	}
}

// change is a set of property changes the card makes together.
type change struct {
	objects, counts, props []uint32
	values                 []uint64
	missing                error
}

func (c *change) object(id uint32) { c.objects, c.counts = append(c.objects, id), append(c.counts, 0) }

func (c *change) set(props map[string]uint32, name string, value uint64) {
	id, ok := props[name]
	if !ok {
		c.missing = fmt.Errorf("the graphics card has no %s", name)
		return
	}
	c.props, c.values = append(c.props, id), append(c.values, value)
	c.counts[len(c.counts)-1]++
}

func (c *change) commit(fd int, flags uint32, user uint64) error {
	if c.missing != nil {
		return c.missing
	}
	a := atomic{flags: flags, countObjects: uint32(len(c.objects)), objects: address(c.objects), counts: address(c.counts),
		props: address(c.props), values: address(c.values), userData: user}
	err := ioctl(fd, read|write, 0xbc, &a)
	runtime.KeepAlive(c)
	return err
}

// ErrBusy means the previous picture has not reached the screen yet.
var ErrBusy = errors.New("the last picture is still on its way")

// Show puts a picture on the screen at its next refresh. fence, if it is not -1, is
// waited for by the card; Show does not close it. Flips tells when it has happened.
func (s *Screen) Show(p *Picture, fence int) error {
	var c change
	flags := uint32(atomicNonblock | pageFlipEvent)
	if !s.lit {
		flags = atomicAllowMode | pageFlipEvent
		if s.modeBlob == 0 {
			b := createBlob{data: uint64(uintptr(unsafe.Pointer(&s.Mode))), length: uint32(unsafe.Sizeof(s.Mode))}
			if err := ioctl(s.card.fd, read|write, 0xbd, &b); err != nil {
				return fmt.Errorf("choose the screen's size: %w", err)
			}
			s.modeBlob = b.id
		}
		c.object(s.connector)
		c.set(s.connectorProps, "CRTC_ID", uint64(s.crtc))
		if _, ok := s.connectorProps["link-status"]; ok {
			c.set(s.connectorProps, "link-status", 0) // try the cable anew
		}
		c.object(s.crtc)
		c.set(s.crtcProps, "MODE_ID", uint64(s.modeBlob))
		c.set(s.crtcProps, "ACTIVE", 1)
		if s.gammaBlob != 0 {
			c.set(s.crtcProps, "GAMMA_LUT", uint64(s.gammaBlob))
		}
		if s.ctmBlob != 0 {
			c.set(s.crtcProps, "CTM", uint64(s.ctmBlob))
		}
	} else if s.gammaDue {
		c.object(s.crtc)
		c.set(s.crtcProps, "GAMMA_LUT", uint64(s.gammaBlob))
		if s.ctm {
			c.set(s.crtcProps, "CTM", uint64(s.ctmBlob))
		}
	}
	c.object(s.plane)
	c.set(s.planeProps, "FB_ID", uint64(p.fb))
	c.set(s.planeProps, "CRTC_ID", uint64(s.crtc))
	w, h := uint64(s.Mode.Width), uint64(s.Mode.Height)
	for name, value := range map[string]uint64{"SRC_X": 0, "SRC_Y": 0, "SRC_W": w << 16, "SRC_H": h << 16,
		"CRTC_X": 0, "CRTC_Y": 0, "CRTC_W": w, "CRTC_H": h} {
		c.set(s.planeProps, name, value)
	}
	if _, ok := s.planeProps["IN_FENCE_FD"]; ok && fence >= 0 {
		c.set(s.planeProps, "IN_FENCE_FD", uint64(fence))
	}
	err := c.commit(s.card.fd, flags, s.number)
	if err == syscall.EBUSY {
		return ErrBusy
	}
	if err != nil {
		return fmt.Errorf("show a picture on %s: %w", s.Name, err)
	}
	s.lit, s.gammaDue = true, false
	return nil
}

// colourLUT is an entry of the card's gamma table, struct drm_color_lut.
type colourLUT struct{ red, green, blue, _ uint16 }

// Gains makes the screen's red, green and blue as bright as the gains say, from 0 to 1,
// with its next picture: night light. It says false when the card has no gamma table to
// do it with, and the painter must.
func (s *Screen) Gains(r, g, b float64) bool {
	return s.Colours([3]float64{r, g, b}, false, Identity)
}

// Identity is the matrix that leaves colours as they are.
var Identity = [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1}

// Colours changes the screen's colours with its next picture: first mixed by the matrix
// (by rows: red, green, blue), then turned round (1 - each) if invert says, then as
// bright as the gains say. It says false, changing nothing, when the card can not do it
// all, and the painter must.
func (s *Screen) Colours(gains [3]float64, invert bool, matrix [9]float64) bool {
	curve := gains != [3]float64{1, 1, 1} || invert
	if curve && (s.gammaSize < 2 || s.gammaSize > 1<<16) || matrix != Identity && !s.ctm {
		return false
	}
	gamma, ctm := uint32(0), uint32(0)
	if curve {
		table := make([]colourLUT, s.gammaSize)
		for i := range table {
			v := float64(i) / float64(s.gammaSize-1)
			if invert {
				v = 1 - v
			}
			v *= 0xffff
			table[i] = colourLUT{red: uint16(v * gains[0]), green: uint16(v * gains[1]), blue: uint16(v * gains[2])}
		}
		var ok bool
		if gamma, ok = s.blob(address(table), len(table)*int(unsafe.Sizeof(table[0]))); !ok {
			return false
		}
		runtime.KeepAlive(table)
	}
	if matrix != Identity {
		var m [9]uint64
		for i, v := range matrix {
			m[i] = fixed(v)
		}
		var ok bool
		ctm, ok = s.blob(address(m[:]), len(m)*8)
		runtime.KeepAlive(&m)
		if !ok {
			s.drop(gamma)
			return false
		}
	}
	s.drop(s.gammaBlob)
	s.drop(s.ctmBlob)
	s.gammaBlob, s.ctmBlob, s.gammaDue = gamma, ctm, true
	return true
}

// fixed is a number as DRM's colour matrix has it: S31.32, its sign apart.
func fixed(v float64) uint64 {
	n := uint64(math.Round(math.Abs(v) * (1 << 32)))
	if v < 0 {
		n |= 1 << 63
	}
	return n
}

// blob gives the card data to keep, by its id.
func (s *Screen) blob(data uint64, length int) (uint32, bool) {
	b := createBlob{data: data, length: uint32(length)}
	if err := ioctl(s.card.fd, read|write, 0xbd, &b); err != nil {
		return 0, false
	}
	return b.id, true
}

// drop lets the card forget a blob; 0 is none.
func (s *Screen) drop(id uint32) {
	if id != 0 {
		ioctl(s.card.fd, read|write, 0xbe, &id)
	}
}

// Forget makes the next Show set the screen up anew, after another program used it.
func (s *Screen) Forget() { s.lit = false }

// Lit says whether the screen is set up and shows pictures.
func (s *Screen) Lit() bool { return s.lit }

// Dark switches the screen off.
func (s *Screen) Dark() error {
	var c change
	c.object(s.connector)
	c.set(s.connectorProps, "CRTC_ID", 0)
	c.object(s.crtc)
	c.set(s.crtcProps, "MODE_ID", 0)
	c.set(s.crtcProps, "ACTIVE", 0)
	c.object(s.plane)
	c.set(s.planeProps, "FB_ID", 0)
	c.set(s.planeProps, "CRTC_ID", 0)
	s.lit = false
	err := c.commit(s.card.fd, atomicAllowMode, 0)
	s.freeMode()
	return err
}

// Flip says that a screen now shows the last picture given to it.
type Flip struct {
	card   *Card
	Screen uint64
	// Micros is when, on the clock that never jumps.
	Micros int64
}

// Is reports whether the flip was this screen's.
func (f Flip) Is(s *Screen) bool { return f.card == s.card && f.Screen == s.number }

// Flips reads what has happened; it waits until something has.
func (c *Card) Flips() ([]Flip, error) {
	buffer := make([]byte, 4096)
	n, err := c.file.Read(buffer)
	if err != nil {
		return nil, err
	}
	flips := parseFlips(buffer[:n])
	for i := range flips {
		flips[i].card = c
	}
	return flips, nil
}

// Card is the card the screen is on.
func (s *Screen) Card() *Card { return s.card }

func parseFlips(b []byte) []Flip {
	var out []Flip
	le := binary.LittleEndian
	for len(b) >= 8 {
		kind, length := le.Uint32(b), int(le.Uint32(b[4:]))
		if length < 8 || length > len(b) {
			break
		}
		if kind == eventFlipComplete && length >= 32 {
			out = append(out, Flip{Screen: le.Uint64(b[8:]), Micros: int64(le.Uint32(b[16:]))*1e6 + int64(le.Uint32(b[20:]))})
		}
		b = b[length:]
	}
	return out
}
