package apps

import (
	"encoding/binary"
	"slices"
	"unsafe"

	"github.com/codemodify/codalinux/window-manager/internal/link"
	dl "goframework.io/system-native-dl"
)

// The keys that make a shortcut, as keyboard layouts number them.
const (
	modShift = 1
	modCtrl  = 4
	modAlt   = 8
	modSuper = 64
)

// holds says whether any of these is held.
func (k *keyboard) holds(mods uint32) bool { return (k.mods[0]|k.mods[1])&mods != 0 }

// names are what a key may be called in a shortcut: what it types without Shift, in the
// layout in use and in the others, so that Super+Q is there on a Greek keyboard too.
func (k *keyboard) names(code uint32) []string {
	var out []string
	if code >= 2 && code <= 11 { // the digits, also where they need Shift
		out = append(out, string(rune('0'+(code-1)%10)))
	}
	count := uint32(k.call("xkb_keymap_num_layouts", k.layout))
	for i := range min(count, 4) {
		layout := (k.mods[3] + i) % count
		list := new(uintptr)
		if int32(k.call("xkb_keymap_key_get_syms_by_level", k.layout, uintptr(code+8), uintptr(layout), 0, uintptr(unsafe.Pointer(list)))) < 1 {
			continue
		}
		name := make([]byte, 64)
		k.call("xkb_keysym_get_name", uintptr(binary.NativeEndian.Uint32(dl.Bytes(*list, 4))), uintptr(unsafe.Pointer(&name[0])), 64)
		if n := dl.GoString(uintptr(unsafe.Pointer(&name[0]))); !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// shortcut carries out a key that is one, and keeps it from the app.
func (d *Desk) shortcut(code uint32, pressed bool) bool {
	k := d.keys
	if !pressed {
		i := slices.Index(k.ours, code)
		if i >= 0 {
			k.ours = slices.Delete(k.ours, i, i+1)
		}
		return i >= 0
	}
	if d.Report == nil || len(d.shortcuts) == 0 || d.lock != nil {
		return false
	}
	held, prefix := k.mods[0]|k.mods[1], ""
	for _, m := range []struct {
		mod  uint32
		name string
	}{{modSuper, "Super+"}, {modCtrl, "Ctrl+"}, {modAlt, "Alt+"}, {modShift, "Shift+"}} {
		if held&m.mod != 0 {
			prefix += m.name
		}
	}
	for _, name := range k.names(code) {
		if d.shortcuts[prefix+name] {
			k.ours = append(k.ours, code)
			d.armed = k.holds(modCtrl | modAlt | modSuper)
			d.Report(link.Report{Key: prefix + name})
			return true
		}
	}
	return false
}
