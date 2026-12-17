// Package pipewire is the part of PipeWire's own protocol the display speaks: it offers a
// video source, a node other programs read the screen from, over the user's PipeWire
// socket. Nothing of libpipewire is used: the messages, the memory the nodes share and the
// wake-ups between them are written here, as PipeWire 1.x has them.
package pipewire

import (
	"encoding/binary"
	"errors"
	"math"
)

// The kinds of values in a POD, PipeWire's way of writing them (spa/utils/type.h).
const (
	podNone      = 1
	podBool      = 2
	podID        = 3
	podInt       = 4
	podLong      = 5
	podFloat     = 6
	podDouble    = 7
	podString    = 8
	podBytes     = 9
	podRectangle = 10
	podFraction  = 11
	podArray     = 13
	podStruct    = 14
	podObject    = 15
	podFd        = 18
	podChoice    = 19
)

// The kinds of choices.
const (
	choiceNone  = 0
	choiceRange = 1
	choiceEnum  = 3
	choiceFlags = 4
)

var le = binary.LittleEndian

// writer writes PODs. Every value is padded to 8 bytes.
type writer struct {
	b    []byte
	open []int // where the containers being written begin
}

func (w *writer) u32(v uint32) { w.b = le.AppendUint32(w.b, v) }

func (w *writer) pad() {
	for len(w.b)%8 != 0 {
		w.b = append(w.b, 0)
	}
}

func (w *writer) Int(v int32) {
	w.u32(4)
	w.u32(podInt)
	w.u32(uint32(v))
	w.pad()
}

func (w *writer) ID(v uint32) {
	w.u32(4)
	w.u32(podID)
	w.u32(v)
	w.pad()
}

func (w *writer) Bool(v bool) {
	w.u32(4)
	w.u32(podBool)
	if v {
		w.u32(1)
	} else {
		w.u32(0)
	}
	w.pad()
}

func (w *writer) Long(v int64) {
	w.u32(8)
	w.u32(podLong)
	w.b = le.AppendUint64(w.b, uint64(v))
}

func (w *writer) String(s string) {
	w.u32(uint32(len(s) + 1))
	w.u32(podString)
	w.b = append(append(w.b, s...), 0)
	w.pad()
}

func (w *writer) None() {
	w.u32(0)
	w.u32(podNone)
}

func (w *writer) Rectangle(width, height uint32) {
	w.u32(8)
	w.u32(podRectangle)
	w.u32(width)
	w.u32(height)
}

func (w *writer) Fraction(num, denom uint32) {
	w.u32(8)
	w.u32(podFraction)
	w.u32(num)
	w.u32(denom)
}

// begin starts a container: a struct or an object. end finishes the last one begun.
func (w *writer) begin(kind uint32) {
	w.open = append(w.open, len(w.b))
	w.u32(0)
	w.u32(kind)
}

func (w *writer) end() {
	at := w.open[len(w.open)-1]
	w.open = w.open[:len(w.open)-1]
	le.PutUint32(w.b[at:], uint32(len(w.b)-at-8))
	w.pad()
}

func (w *writer) Struct(body func()) {
	w.begin(podStruct)
	body()
	w.end()
}

// Object writes an object of a type and id, whose body writes its properties with Prop.
func (w *writer) Object(kind, id uint32, body func()) {
	w.begin(podObject)
	w.u32(kind)
	w.u32(id)
	body()
	w.end()
}

// Prop begins a property of an object: its value is the next POD written.
func (w *writer) Prop(key, flags uint32) {
	w.u32(key)
	w.u32(flags)
}

// Choice writes a choice of values of one kind, each size bytes, as words of 4 bytes.
func (w *writer) Choice(kind, child, size uint32, values ...uint32) {
	per := int(size / 4)
	w.u32(16 + size*uint32(len(values)/per))
	w.u32(podChoice)
	w.u32(kind)
	w.u32(0)
	w.u32(size)
	w.u32(child)
	for _, v := range values {
		w.u32(v)
	}
	w.pad()
}

// Dict writes properties as PipeWire's protocol has them: a struct of the count, then the
// keys and values.
func (w *writer) Dict(props [][2]string) {
	w.Struct(func() { w.dictItems(props) })
}

func (w *writer) dictItems(props [][2]string) {
	w.Int(int32(len(props)))
	for _, p := range props {
		w.String(p[0])
		w.String(p[1])
	}
}

var errPOD = errors.New("pipewire: a value is not written as it should be")

// pod is one value read.
type pod struct {
	kind uint32
	body []byte
}

// readPOD reads the value at the start of b, and what follows it.
func readPOD(b []byte) (pod, []byte, error) {
	if len(b) < 8 {
		return pod{}, nil, errPOD
	}
	size, kind := le.Uint32(b), le.Uint32(b[4:])
	end := 8 + int(size)
	if size > math.MaxInt32 || end > len(b) {
		return pod{}, nil, errPOD
	}
	p := pod{kind: kind, body: b[8:end]}
	if end = (end + 7) &^ 7; end > len(b) {
		end = len(b)
	}
	return p, b[end:], nil
}

// fields are the values in a struct.
func (p pod) fields() ([]pod, error) {
	if p.kind != podStruct {
		return nil, errPOD
	}
	var all []pod
	for b := p.body; len(b) > 0; {
		f, rest, err := readPOD(b)
		if err != nil {
			return nil, err
		}
		all, b = append(all, f), rest
	}
	return all, nil
}

// first is the value a choice prefers, or the value itself.
func (p pod) first() pod {
	if p.kind != podChoice || len(p.body) < 16 {
		return p
	}
	size, kind := le.Uint32(p.body[8:]), le.Uint32(p.body[12:])
	if int(16+size) > len(p.body) {
		return pod{}
	}
	return pod{kind: kind, body: p.body[16 : 16+size]}
}

func (p pod) u32(kind uint32) (uint32, bool) {
	p = p.first()
	if p.kind != kind || len(p.body) < 4 {
		return 0, false
	}
	return le.Uint32(p.body), true
}

func (p pod) Int() (int32, bool) {
	v, ok := p.u32(podInt)
	return int32(v), ok
}

func (p pod) ID() (uint32, bool) { return p.u32(podID) }

func (p pod) Long() (int64, bool) {
	p = p.first()
	if p.kind != podLong || len(p.body) < 8 {
		return 0, false
	}
	return int64(le.Uint64(p.body)), true
}

func (p pod) Bool() (bool, bool) {
	v, ok := p.u32(podBool)
	return v != 0, ok
}

func (p pod) String() (string, bool) {
	if p.kind == podNone {
		return "", true
	}
	if p.kind != podString || len(p.body) == 0 {
		return "", false
	}
	b := p.body
	for i, c := range b {
		if c == 0 {
			b = b[:i]
			break
		}
	}
	return string(b), true
}

// Fd is the place of a file among those the message came with.
func (p pod) Fd() (int64, bool) {
	if p.kind != podFd || len(p.body) < 8 {
		return 0, false
	}
	return int64(le.Uint64(p.body)), true
}

func (p pod) Rectangle() (uint32, uint32, bool) {
	p = p.first()
	if p.kind != podRectangle || len(p.body) < 8 {
		return 0, 0, false
	}
	return le.Uint32(p.body), le.Uint32(p.body[4:]), true
}

// prop is a property of an object.
type prop struct {
	key, flags uint32
	value      pod
}

// object is the type, id and properties of an object.
func (p pod) object() (kind, id uint32, props []prop, err error) {
	if p.kind != podObject || len(p.body) < 8 {
		return 0, 0, nil, errPOD
	}
	kind, id = le.Uint32(p.body), le.Uint32(p.body[4:])
	for b := p.body[8:]; len(b) > 0; {
		if len(b) < 8 {
			return 0, 0, nil, errPOD
		}
		key, flags := le.Uint32(b), le.Uint32(b[4:])
		v, rest, err := readPOD(b[8:])
		if err != nil {
			return 0, 0, nil, err
		}
		props, b = append(props, prop{key, flags, v}), rest
	}
	return kind, id, props, nil
}

// dict reads properties written as Dict writes them, from fields beginning at the count.
func dict(f []pod) (map[string]string, []pod, error) {
	if len(f) == 0 {
		return nil, nil, errPOD
	}
	n, ok := f[0].Int()
	if !ok || n < 0 || int(n)*2 > len(f)-1 {
		return nil, nil, errPOD
	}
	m := make(map[string]string, n)
	for i := range int(n) {
		k, ok1 := f[1+2*i].String()
		v, ok2 := f[2+2*i].String()
		if !ok1 || !ok2 {
			return nil, nil, errPOD
		}
		m[k] = v
	}
	return m, f[1+2*n:], nil
}
