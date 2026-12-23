package apps

import (
	"slices"
)

// Language is something to type in: a layout of the keyboard, and for some languages a
// method of the input method too.
type Language struct {
	ID     string
	Layout int    // in the keymap
	Method string // "" if keys are letters
}

// SetLanguages says what can be typed in. The one in use stays if it is still there.
func (d *Desk) SetLanguages(m Keymap, list []Language) error {
	k := d.keys
	lights := d.Lights()
	if err := k.load(m); err != nil {
		return err
	}
	for _, o := range slices.Concat(k.objects, d.grabbed()) {
		k.describe(o)
	}
	for _, code := range k.down {
		k.call("xkb_state_update_key", k.state, uintptr(code+8), 1)
	}
	for i, code := range []uint32{69, 58, 70} { // Num Lock, Caps Lock, Scroll Lock
		if lights&(1<<i) != d.Lights()&(1<<i) && !slices.Contains(k.down, code) {
			k.press(code, true)
			k.press(code, false)
		}
	}
	used := ""
	if d.language < len(d.languages) {
		used = d.languages[d.language].ID
	}
	d.languages = list
	d.use(max(slices.IndexFunc(list, func(l Language) bool { return l.ID == used }), 0))
	return nil
}

// LanguageIDs are those there are to type in, in their order.
func (d *Desk) LanguageIDs() []string {
	var out []string
	for _, l := range d.languages {
		out = append(out, l.ID)
	}
	return out
}

// Language is the one in use, and how many there are.
func (d *Desk) Language() (Language, int) {
	if len(d.languages) == 0 {
		return Language{}, 0
	}
	return d.languages[d.language], len(d.languages)
}

func (d *Desk) use(i int) {
	d.language, d.News = i, true
	l, _ := d.Language()
	k := d.keys
	m := k.mods
	k.call("xkb_state_update_mask", k.state, uintptr(m[0]), uintptr(m[1]), uintptr(m[2]), 0, 0, uintptr(l.Layout))
	k.look()
	if d.method.wanted = l.Method != ""; d.method.wanted {
		d.writtenAll()
	} else if t := d.method.talk; t != nil {
		d.endTalk(t.field, true)
	}
	d.sendMods()
	if d.Speak != nil {
		d.Speak(l)
	}
}

// switches goes to the next language with Super+Space, and back with Shift. That works on
// locked screens too, where a password may need another layout.
func (d *Desk) switches(code uint32) bool {
	const space = 57
	k := d.keys
	if n := len(d.languages); code != space || n < 2 || (k.mods[0]|k.mods[1])&^modShift&0xff&^uint32(lockMods) != modSuper {
		return false
	} else if k.holds(modShift) {
		d.use((d.language + n - 1) % n)
	} else {
		d.use((d.language + 1) % n)
	}
	k.ours = append(k.ours, code)
	return true
}

const lockMods = 2 | 16 // Caps Lock and Num Lock
