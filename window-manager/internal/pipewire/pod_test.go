package pipewire

import (
	"bytes"
	"testing"
)

// The bytes libpipewire writes for spa_pod_builder_add_struct(b, SPA_POD_Int(3)).
func TestStructOfInt(t *testing.T) {
	w := &writer{}
	w.Struct(func() { w.Int(3) })
	want := []byte{16, 0, 0, 0, 14, 0, 0, 0, 4, 0, 0, 0, 4, 0, 0, 0, 3, 0, 0, 0, 0, 0, 0, 0}
	if !bytes.Equal(w.b, want) {
		t.Fatalf("got % x\nwant % x", w.b, want)
	}
}

func TestRoundTrip(t *testing.T) {
	w := &writer{}
	w.Struct(func() {
		w.Int(-7)
		w.String("client-node")
		w.Dict([][2]string{{"a", "b"}, {"media.class", "Video/Source"}})
		w.Object(objectFormat, paramEnumFormat, func() {
			w.Prop(formatVideoFormat, 0)
			w.Choice(choiceEnum, podID, 4, videoRGBx, videoRGBx, videoBGRx)
			w.Prop(formatVideoSize, 0)
			w.Rectangle(1920, 1080)
		})
		w.Long(1 << 40)
		w.Bool(true)
		w.None()
	})
	p, rest, err := readPOD(w.b)
	if err != nil || len(rest) != 0 {
		t.Fatalf("read: %v, %d left", err, len(rest))
	}
	f, err := p.fields()
	if err != nil || len(f) != 7 {
		t.Fatalf("fields: %v, %d", err, len(f))
	}
	if v, ok := f[0].Int(); !ok || v != -7 {
		t.Errorf("int %d %v", v, ok)
	}
	if v, ok := f[1].String(); !ok || v != "client-node" {
		t.Errorf("string %q", v)
	}
	inner, err := f[2].fields()
	if err != nil {
		t.Fatal(err)
	}
	m, left, err := dict(inner)
	if err != nil || len(left) != 0 || m["media.class"] != "Video/Source" || m["a"] != "b" {
		t.Errorf("dict %v %v %d", m, err, len(left))
	}
	kind, id, props, err := f[3].object()
	if err != nil || kind != objectFormat || id != paramEnumFormat || len(props) != 2 {
		t.Fatalf("object %x %d %d %v", kind, id, len(props), err)
	}
	if v, ok := props[0].value.ID(); !ok || v != videoRGBx {
		t.Errorf("choice's first %d %v", v, ok)
	}
	if a, b, ok := props[1].value.Rectangle(); !ok || a != 1920 || b != 1080 {
		t.Errorf("rectangle %d %d", a, b)
	}
	if v, ok := f[4].Long(); !ok || v != 1<<40 {
		t.Errorf("long %d", v)
	}
	if v, ok := f[5].Bool(); !ok || !v {
		t.Error("bool")
	}
	if s, ok := f[6].String(); !ok || s != "" {
		t.Error("none as a string")
	}
}

func TestBadPOD(t *testing.T) {
	for _, b := range [][]byte{nil, {1, 0, 0}, {200, 0, 0, 0, 4, 0, 0, 0, 1, 2}} {
		if _, _, err := readPOD(b); err == nil {
			t.Errorf("% x was read", b)
		}
	}
}

// A cycle hands the waiting picture to the reader and wakes the next node.
func TestCycle(t *testing.T) {
	s := &Source{width: 2, height: 2, format: videoBGRx, stride: 8, running: true, queued: -1,
		self: make([]byte, actSize), ios: map[uint32][]byte{0: make([]byte, 8)}, targets: map[uint32]*target{}}
	s.buffers = []*buffer{{data: make([]byte, 16), chunk: make([]byte, 16), header: make([]byte, 32)}, {data: make([]byte, 16), chunk: make([]byte, 16)}}
	next := make([]byte, actSize)
	store32(next, actStatePending, 1)
	s.targets[9] = &target{act: next, fd: -1, v1: true}
	pix := []byte{1, 2, 3, 255, 4, 5, 6, 255, 7, 8, 9, 255, 10, 11, 12, 255}
	if !s.Put(pix, 8) {
		t.Fatal("not taken")
	}
	if got := s.buffers[0].data[:4]; !bytes.Equal(got, []byte{3, 2, 1, 255}) {
		t.Errorf("not in BGR order: %v", got)
	}
	store32(s.self, actStatus, triggered)
	s.cycle()
	io := s.ios[0]
	if load32(io, 0) != statusHaveData || load32(io, 4) != 0 {
		t.Errorf("io %d %d", load32(io, 0), load32(io, 4))
	}
	if load32(s.self, actStatus) != finished {
		t.Errorf("status %d", load32(s.self, actStatus))
	}
	if load32(next, actStatus) != triggered {
		t.Errorf("the next node is not woken: %d", load32(next, actStatus))
	}
	if s.buffers[0].out != 1 {
		t.Error("the buffer is not counted out")
	}
	// The reader is done and gives it back; the next picture goes in the other buffer.
	store32(io, 0, statusNeedData)
	if !s.Put(pix, 8) || s.queued != 1 {
		t.Fatalf("the second picture went to %d", s.queued)
	}
	store32(s.self, actStatus, triggered)
	store32(next, actStatus, notTriggered)
	store32(next, actStatePending, 1)
	s.cycle()
	if s.buffers[0].out != 0 || s.buffers[1].out != 1 || load32(io, 4) != 1 {
		t.Errorf("out %d %d, io %d", s.buffers[0].out, s.buffers[1].out, load32(io, 4))
	}
}
