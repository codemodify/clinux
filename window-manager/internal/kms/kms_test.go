package kms

import (
	"encoding/binary"
	"slices"
	"testing"
	"unsafe"
)

// The kernel finds a request by the size of its argument, so each must be exact.
func TestSizes(t *testing.T) {
	for name, s := range map[string][2]uintptr{
		"mode":         {unsafe.Sizeof(Mode{}), 68},
		"resources":    {unsafe.Sizeof(resources{}), 64},
		"encoder":      {unsafe.Sizeof(getEncoder{}), 20},
		"connector":    {unsafe.Sizeof(getConnector{}), 80},
		"property":     {unsafe.Sizeof(getProperty{}), 64},
		"blob":         {unsafe.Sizeof(getBlob{}), 16},
		"new blob":     {unsafe.Sizeof(createBlob{}), 16},
		"dumb buffer":  {unsafe.Sizeof(createDumb{}), 32},
		"map":          {unsafe.Sizeof(mapDumb{}), 16},
		"planes":       {unsafe.Sizeof(planeResources{}), 16},
		"plane":        {unsafe.Sizeof(getPlane{}), 32},
		"frame buffer": {unsafe.Sizeof(addFB{}), 104},
		"properties":   {unsafe.Sizeof(objectProperties{}), 32},
		"atomic":       {unsafe.Sizeof(atomic{}), 56},
		"prime":        {unsafe.Sizeof(primeHandle{}), 12},
	} {
		if s[0] != s[1] {
			t.Errorf("%s: %d bytes, the kernel's has %d", name, s[0], s[1])
		}
	}
}

func words(list ...uint32) []byte {
	var b []byte
	for _, w := range list {
		b = binary.LittleEndian.AppendUint32(b, w)
	}
	return b
}

func TestParseFormats(t *testing.T) {
	// Three formats at 24, two layouts at 40: the first for formats 0 and 2, the second for 1.
	table := words(1, 0, 3, 24, 2, 40,
		100, 200, 300, 0,
		0b101, 0, 0, 0, 7, 0,
		0b1, 0, 1, 0, 9, 0)
	got := parseFormats(table)
	if len(got) != 3 || got[0].Fourcc != 100 || got[2].Fourcc != 300 ||
		!slices.Equal(got[0].Modifiers, []uint64{7}) || !slices.Equal(got[1].Modifiers, []uint64{9}) || !slices.Equal(got[2].Modifiers, []uint64{7}) {
		t.Errorf("got %+v", got)
	}
	for n := range table {
		parseFormats(table[:n]) // must not panic
	}
}

func TestParseFlips(t *testing.T) {
	other := words(1, 16, 0, 0)
	flip := words(eventFlipComplete, 32, 41, 0, 2, 500, 9, 41)
	got := parseFlips(append(slices.Clone(other), flip...))
	if len(got) != 1 || got[0].Screen != 41 || got[0].Micros != 2000500 {
		t.Errorf("got %+v", got)
	}
	if got := parseFlips(flip[:20]); got != nil {
		t.Errorf("half an event gave %+v", got)
	}
	if got := parseFlips(words(eventFlipComplete, 0)); got != nil {
		t.Errorf("an event without length gave %+v", got)
	}
}

func TestScreenEvent(t *testing.T) {
	if !screenEvent([]byte("change@/devices/x/drm/card0\x00ACTION=change\x00SUBSYSTEM=drm\x00HOTPLUG=1\x00")) {
		t.Error("a screen was plugged in, and nobody noticed")
	}
	if screenEvent([]byte("add@/devices/usb1\x00ACTION=add\x00SUBSYSTEM=usb\x00")) || screenEvent(nil) {
		t.Error("that was no screen")
	}
}

func TestDescribe(t *testing.T) {
	if maker, model := describe([]byte("nothing")); maker != "" || model != "" {
		t.Errorf("%q %q", maker, model)
	}
	if got := clean(" A\x1b[31m \n monitor\xff "); got != "A[31m monitor" {
		t.Errorf("%q", got)
	}
}

func TestFixed(t *testing.T) {
	for v, want := range map[float64]uint64{1: 1 << 32, 0: 0, -0.5: 1<<63 | 1<<31, 0.25: 1 << 30} {
		if got := fixed(v); got != want {
			t.Errorf("%v: %#x, not %#x", v, got, want)
		}
	}
}
