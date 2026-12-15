package apps

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"unsafe"

	"github.com/codemodify/codalinux/window-manager/internal/link"
	"github.com/codemodify/codalinux/window-manager/internal/wire"
	dl "goframework.io/system-native-dl"
	wayland "goframework.io/system-wayland"
)

// keyboard knows the layout and which keys are down. The layouts come from libxkbcommon.
type keyboard struct {
	lib     dl.Library
	context uintptr
	layout  uintptr
	state   uintptr
	ours    []uint32 // keys held for a shortcut, which apps do not see
	file    *os.File // the layout, for apps
	size    uint32
	mods    [4]uint32 // held, latched, locked, and the layout in use
	down    []uint32
	told    []uint32 // keys that are down as the app knows
	objects []*wire.Object
	focus   *Surface
	entered uint32
	rate    [2]int32 // repeating: how often in a second, after how many milliseconds
}

func newKeyboard() (*keyboard, error) {
	lib, err := dl.Open("libxkbcommon.so.0")
	if err != nil {
		return nil, err
	}
	k := &keyboard{lib: lib, rate: [2]int32{25, 600}}
	if k.context = k.call("xkb_context_new", 0); k.context == 0 {
		return nil, fmt.Errorf("libxkbcommon did not start")
	}
	return k, k.load(Keymap{})
}

// Keymap says which layouts the keyboard has. Of those that are not given, the usual
// ones are taken, from XKB_DEFAULT_LAYOUT and the like if they are there.
type Keymap struct {
	Model, Options string
	Layouts        []string // at most four: "us", or "us:dvorak" for a variant
}

// load puts another keymap in place of the one before, or leaves all as it was.
func (k *keyboard) load(m Keymap) error {
	var layouts, variants []string
	for _, l := range m.Layouts {
		layout, variant, _ := strings.Cut(l, ":")
		layouts, variants = append(layouts, layout), append(variants, variant)
	}
	var names [5]uintptr // rules, model, layout, variant, options
	var keep [][]byte
	for i, text := range []string{"", m.Model, strings.Join(layouts, ","), strings.Join(variants, ","), m.Options} {
		if text != "" && len(layouts) > 0 {
			keep = append(keep, append([]byte(text), 0))
			names[i] = uintptr(unsafe.Pointer(&keep[len(keep)-1][0]))
		}
	}
	layout := k.call("xkb_keymap_new_from_names", k.context, uintptr(unsafe.Pointer(&names)), 0)
	runtime.KeepAlive(keep)
	if layout == 0 {
		return fmt.Errorf("there is no such keyboard layout: %v", m)
	}
	state := k.call("xkb_state_new", layout)
	const textV1 = 1
	text := k.call("xkb_keymap_get_as_string", layout, textV1)
	if state == 0 || text == 0 {
		return fmt.Errorf("the keyboard layout cannot be used")
	}
	data := []byte(dl.GoString(text) + "\x00")
	file, err := sealed("keyboard", data)
	if err != nil {
		return err
	}
	if k.file != nil {
		k.file.Close()
		k.call("xkb_state_unref", k.state)
		k.call("xkb_keymap_unref", k.layout)
	}
	k.layout, k.state, k.file, k.size = layout, state, file, uint32(len(data))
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
	return k.look()
}

// look takes note of Shift, the layout and the like, and says whether they are different.
func (k *keyboard) look() bool {
	before := k.mods
	for i, part := range []uintptr{1, 2, 4} {
		k.mods[i] = uint32(k.call("xkb_state_serialize_mods", k.state, part))
	}
	k.mods[3] = uint32(k.call("xkb_state_serialize_layout", k.state, 128))
	return k.mods != before
}

// SetKeys says how keys repeat, and whether Num Lock is on.
func (d *Desk) SetKeys(rate, delay int, numLock bool) {
	k := d.keys
	if now := [2]int32{int32(rate), int32(delay)}; now != k.rate {
		k.rate = now
		for _, o := range k.objects {
			o.Send("repeat_info", now[0], now[1])
		}
	}
	const numLockKey = 69
	if on := d.Lights()&1 != 0; on != numLock {
		k.press(numLockKey, true)
		k.press(numLockKey, false)
		d.sendMods()
	}
}

// Lights are those to be lit on keyboards: 1 for Num Lock, 2 for Caps Lock, 4 for Scroll
// Lock.
func (d *Desk) Lights() int {
	out := 0
	for i, light := range []string{"Num Lock", "Caps Lock", "Scroll Lock"} {
		name := dl.CString(light)
		if int32(d.keys.call("xkb_state_led_name_is_active", d.keys.state, uintptr(unsafe.Pointer(name)))) == 1 {
			out |= 1 << i
		}
		runtime.KeepAlive(name)
	}
	return out
}

func (d *Desk) newKeys(o *wire.Object) {
	k := d.keys
	k.objects = append(k.objects, o)
	o.Gone = func() { k.objects = without(k.objects, o) }
	k.describe(o)
	if k.focus != nil && k.focus.object.Client == o.Client {
		k.enter(o)
	}
}

// describe tells an app about the layout.
func (k *keyboard) describe(o *wire.Object) {
	o.Send("keymap", uint32(wayland.WlKeyboardKeymapFormatXkbV1), wayland.FD(int(k.file.Fd())), k.size)
	o.Send("repeat_info", k.rate[0], k.rate[1])
}

func (k *keyboard) enter(o *wire.Object) {
	o.Send("enter", k.entered, k.focus.object, numbers(k.told...))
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
	defer d.hold()
	d.leaveFields()
	n := d.Server.Serial()
	k.tell(func(o *wire.Object) { o.Send("leave", n, k.focus.object) })
	from := k.focus
	k.focus, k.entered, k.told = s, d.Server.Serial(), slices.Clone(k.down)
	if s != nil && (from == nil || from.object.Client != s.object.Client) {
		d.offerFocused(&d.copies)
		d.offerFocused(&d.marks)
	}
	k.tell(k.enter)
	d.enterFields(s)
}

// sendMods tells who gets the keys which of Shift, Ctrl and the like are held.
func (d *Desk) sendMods() {
	k, n := d.keys, d.Server.Serial()
	say := func(o *wire.Object) { o.Send("modifiers", n, k.mods[0], k.mods[1], k.mods[2], k.mods[3]) }
	if to := d.grabbed(); len(to) > 0 {
		for _, o := range to {
			say(o)
		}
		return
	}
	k.tell(say)
}

// sendKey gives a key to the app, unless it knows already.
func (d *Desk) sendKey(time, code uint32, pressed bool) {
	k := d.keys
	i, state := slices.Index(k.told, code), uint32(wayland.WlKeyboardKeyStateReleased)
	if pressed == (i >= 0) {
		return
	}
	if pressed {
		state, k.told = wayland.WlKeyboardKeyStatePressed, append(k.told, code)
	} else {
		k.told = slices.Delete(k.told, i, i+1)
	}
	n := d.Server.Serial()
	k.tell(func(o *wire.Object) { o.Send("key", n, time, code, state) })
}

// Key presses or releases a key.
func (d *Desk) Key(time, code uint32, pressed bool) {
	k := d.keys
	if i := slices.Index(k.ours, code); i >= 0 { // it was held for a shortcut
		if !pressed {
			k.ours = slices.Delete(k.ours, i, i+1)
		}
		return
	}
	if pressed == slices.Contains(k.down, code) {
		return
	}
	const superLeft, superRight = 125, 126
	if super := code == superLeft || code == superRight; pressed {
		d.lone = super && len(k.down) == 0
	} else if super && d.lone && d.lock == nil && d.shortcuts["Super"] && d.Report != nil {
		defer d.Report(link.Report{Key: "Super"})
	}
	if pressed && (d.switches(code) || d.shortcut(code)) {
		return
	}
	if pressed && d.overview != nil && d.Report != nil && d.lock == nil { // every key is the overview's
		if names := k.names(code); len(names) > 0 {
			k.ours = append(k.ours, code)
			name := names[0]
			if k.holds(modShift) {
				name = "Shift+" + name
			}
			d.Report(link.Report{Key: name})
			return
		}
	}
	const escape = 1
	if d.carry != nil && code == escape && pressed {
		d.carry.stop()
		return
	}
	if d.carry != nil {
		defer func() {
			if d.carry != nil {
				d.carry.choose() // Ctrl copies, Shift moves
			}
		}()
	}
	changed := k.press(code, pressed)
	defer func() {
		if d.armed && !pressed && !k.holds(modCtrl|modAlt|modSuper) {
			d.armed = false
			if d.Report != nil {
				d.Report(link.Report{Let: true})
			}
		}
	}()
	to := d.grabbed()
	if len(to) == 0 || !pressed { // a key that went down for the app goes up for it too
		d.sendKey(time, code, pressed)
	}
	n, state := d.Server.Serial(), uint32(wayland.WlKeyboardKeyStateReleased)
	if pressed {
		state = wayland.WlKeyboardKeyStatePressed
	}
	for _, o := range to {
		o.Send("key", n, time, code, state)
	}
	if changed {
		d.sendMods()
	}
}

// Away lets go of all keys and buttons: another console is in front.
func (d *Desk) Away() {
	if d.carry != nil {
		d.carry.stop()
	}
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
	if focus != nil && focus.object.Alive() {
		d.focusKeys(focus)
	}
	d.point.held, d.point.lost = 0, false
	d.locate(d.point.time)
}
