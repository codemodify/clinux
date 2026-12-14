package apps

import (
	"fmt"
	"os"
	"slices"
	"syscall"
	"unsafe"

	"github.com/codemodify/codalinux/window-manager/internal/link"
	"github.com/codemodify/codalinux/window-manager/internal/wire"
	dl "goframework.io/system-native-dl"
	wayland "goframework.io/system-wayland"
)

// keyboard knows the layout and which keys are down. The layouts come from libxkbcommon.
type keyboard struct {
	lib     dl.Library
	layout  uintptr
	state   uintptr
	ours    []uint32 // keys held for a shortcut, which apps do not see
	file    *os.File // the layout, for apps
	size    uint32
	mods    [4]uint32 // held, latched, locked, and the layout in use
	down    []uint32
	objects []*wire.Object
	focus   *Surface
	entered uint32
}

func newKeyboard() (*keyboard, error) {
	lib, err := dl.Open("libxkbcommon.so.0")
	if err != nil {
		return nil, err
	}
	k := &keyboard{lib: lib}
	context := k.call("xkb_context_new", 0)
	if context == 0 {
		return nil, fmt.Errorf("libxkbcommon did not start")
	}
	layout := k.call("xkb_keymap_new_from_names", context, 0, 0) // from XKB_DEFAULT_LAYOUT and the like
	if layout == 0 {
		return nil, fmt.Errorf("there is no such keyboard layout")
	}
	k.layout = layout
	k.state = k.call("xkb_state_new", layout)
	const textV1 = 1
	text := k.call("xkb_keymap_get_as_string", layout, textV1)
	if k.state == 0 || text == 0 {
		return nil, fmt.Errorf("the keyboard layout cannot be used")
	}
	return k, k.share(dl.GoString(text) + "\x00")
}

// share puts the layout in memory that apps can read and nobody can change.
func (k *keyboard) share(text string) error {
	name := dl.CString("keyboard")
	const closeOnExec, allowSealing, addSeals, allSeals = 1, 2, 1033, 1 | 2 | 4 | 8
	fd, _, e := syscall.Syscall(memfdCreate, uintptr(unsafe.Pointer(name)), closeOnExec|allowSealing, 0)
	if e != 0 {
		return e
	}
	k.file, k.size = os.NewFile(fd, "keyboard"), uint32(len(text))
	if _, err := k.file.WriteString(text); err != nil {
		return err
	}
	if _, _, e := syscall.Syscall(syscall.SYS_FCNTL, fd, addSeals, allSeals); e != 0 {
		return e
	}
	return nil
}

func (k *keyboard) call(name string, args ...uintptr) uintptr {
	fn := k.lib.Symbol(name)
	if fn == 0 {
		return 0
	}
	return dl.Call(fn, args...)
}

// press changes the state, and says whether Shift, the layout or the like are different.
func (k *keyboard) press(code uint32, pressed bool) bool {
	way := uintptr(0)
	if pressed {
		way = 1
		k.down = append(k.down, code)
	} else {
		k.down = slices.DeleteFunc(k.down, func(c uint32) bool { return c == code })
	}
	k.call("xkb_state_update_key", k.state, uintptr(code+8), way)
	before := k.mods
	for i, part := range []uintptr{1, 2, 4} {
		k.mods[i] = uint32(k.call("xkb_state_serialize_mods", k.state, part))
	}
	k.mods[3] = uint32(k.call("xkb_state_serialize_layout", k.state, 128))
	return k.mods != before
}

func (d *Desk) newKeys(o *wire.Object) {
	k := d.keys
	k.objects = append(k.objects, o)
	o.Gone = func() { k.objects = without(k.objects, o) }
	o.Send("keymap", uint32(wayland.WlKeyboardKeymapFormatXkbV1), wayland.FD(int(k.file.Fd())), k.size)
	o.Send("repeat_info", int32(25), int32(600))
	if k.focus != nil && k.focus.object.Client == o.Client {
		k.enter(o)
	}
}

func (k *keyboard) enter(o *wire.Object) {
	o.Send("enter", k.entered, k.focus.object, numbers(k.down...))
	o.Send("modifiers", k.entered, k.mods[0], k.mods[1], k.mods[2], k.mods[3])
}

func (k *keyboard) tell(fn func(o *wire.Object)) {
	if k.focus == nil {
		return
	}
	for _, o := range k.objects {
		if o.Client == k.focus.object.Client {
			fn(o)
		}
	}
}

// focusKeys gives the keyboard to s, or to nobody.
func (d *Desk) focusKeys(s *Surface) {
	k := d.keys
	if k.focus == s {
		return
	}
	n := d.Server.Serial()
	k.tell(func(o *wire.Object) { o.Send("leave", n, k.focus.object) })
	from := k.focus
	k.focus, k.entered = s, d.Server.Serial()
	if s != nil && (from == nil || from.object.Client != s.object.Client) {
		d.offerFocused()
	}
	k.tell(k.enter)
}

// Key presses or releases a key.
func (d *Desk) Key(time, code uint32, pressed bool) {
	k := d.keys
	if pressed == slices.Contains(k.down, code) {
		return
	}
	if d.shortcut(code, pressed) {
		return
	}
	changed, n := k.press(code, pressed), d.Server.Serial()
	state := uint32(wayland.WlKeyboardKeyStateReleased)
	if pressed {
		state = wayland.WlKeyboardKeyStatePressed
	}
	defer func() {
		if d.armed && !pressed && !k.holds(modCtrl|modAlt|modSuper) {
			d.armed = false
			if d.Report != nil {
				d.Report(link.Report{Let: true})
			}
		}
	}()
	k.tell(func(o *wire.Object) {
		o.Send("key", n, time, code, state)
		if changed {
			o.Send("modifiers", n, k.mods[0], k.mods[1], k.mods[2], k.mods[3])
		}
	})
}

// Away lets go of all keys and buttons: another console is in front.
func (d *Desk) Away() {
	focus := d.keys.focus
	d.focusKeys(nil)
	for _, code := range slices.Clone(d.keys.down) {
		d.keys.press(code, false)
	}
	d.keys.ours = nil
	if d.armed && d.Report != nil {
		d.Report(link.Report{Let: true})
	}
	d.armed, d.pressed = false, spot{}
	d.endDrag()
	d.focusKeys(focus)
	d.point.held, d.point.lost = 0, false
	d.locate(d.point.time)
}
