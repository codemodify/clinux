package apps

import (
	"encoding/binary"
	"image"
	"slices"
	"unsafe"

	"github.com/codemodify/clinux/window-manager/internal/wire"
	dl "goframework.io/system-native-dl"
	wayland "goframework.io/system-wayland"
)

// Languages that need more than one key for a letter are typed with an input method: a
// program of its own, which gets the keys while somebody is writing in a text field, and
// gives the field the text. The display carries words between the two, and shows the
// method's list of words to choose from beside the text cursor.

// field is an app's side of the writing in its windows: zwp_text_input_v3.
type field struct {
	object  *wire.Object
	on      *Surface // the surface it may write in, the one with the keyboard
	next    writing  // until the app commits
	now     writing
	commits uint32
}

// writing is what the app says about the text field in use.
type writing struct {
	on             bool
	fresh          bool // it has just been turned on, anew perhaps
	told           bool // text, cursor and anchor are known
	text           string
	cursor, anchor uint32
	hint, purpose  uint32
	place          image.Rectangle // of the text cursor, on the surface
}

// method is the input method.
type method struct {
	object *wire.Object // zwp_input_method_v1, or nil while there is none
	wanted bool         // the language in use needs it
	talk   *talk
	panels []*panel
}

// talk is the method's side of one text field: zwp_input_method_context_v1. It ends when
// the field is left.
type talk struct {
	desk    *Desk
	object  *wire.Object
	field   *field
	grabs   []*wire.Object // the method's keyboards
	cursor  int32          // in the text being composed
	compose bool           // the field shows such a text
	left    string         // to be written if the field is left now
	cut     *[2]uint32     // what to take away with the next text, before and after the cursor
}

// panel is a window of the input method: the words to choose from.
type panel struct {
	desk    *Desk
	surface *Surface
	object  *wire.Object
	beside  bool // it belongs beside the text cursor
}

func (d *Desk) bindFields(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "get_text_input" {
			return
		}
		f := &field{object: r.Made(0)}
		d.fields = append(d.fields, f)
		f.object.Handle = func(r *wire.Request) { d.write(f, r) }
		f.object.Gone = func() {
			d.endTalk(f, false)
			d.fields = slices.DeleteFunc(d.fields, func(o *field) bool { return o == f })
		}
		if s := d.keys.focus; s != nil && d.lock == nil && s.object.Client == f.object.Client {
			f.enter(s)
		}
	}
}

func (f *field) enter(s *Surface) {
	f.on, f.now, f.next = s, writing{}, writing{}
	f.object.Send("enter", s.object)
}

// enterFields tells the app that its text fields may be written in.
func (d *Desk) enterFields(s *Surface) {
	if s == nil || d.lock != nil {
		return // passwords are nothing for an input method
	}
	for _, f := range d.fields {
		if f.object.Client == s.object.Client {
			f.enter(s)
		}
	}
}

func (d *Desk) leaveFields() {
	for _, f := range d.fields {
		if f.on != nil {
			d.endTalk(f, true)
			if f.on.object.Alive() {
				f.object.Send("leave", f.on.object)
			}
			f.on, f.now, f.next = nil, writing{}, writing{}
		}
	}
}

func (d *Desk) write(f *field, r *wire.Request) {
	n := &f.next
	switch r.Name {
	case "enable":
		*n = writing{on: true, fresh: true}
	case "disable":
		*n = writing{}
	case "set_surrounding_text":
		text, cursor, anchor := r.Text(0), r.Int(1), r.Int(2)
		if n.told = cursor >= 0 && anchor >= 0 && max(cursor, anchor) <= len(text); n.told {
			n.text, n.cursor, n.anchor = text, uint32(cursor), uint32(anchor)
		}
	case "set_content_type":
		n.hint, n.purpose = r.Uint(0), r.Uint(1)
	case "set_cursor_rectangle":
		n.place = rect(r, 0)
	case "commit":
		f.commits++
		d.damagePanels()
		f.now = *n
		n.fresh = false
		if f.on != nil {
			d.written(f)
		}
		if d.method.talk != nil {
			d.damagePanels()
			d.rescreen()
		}
	}
}

// written passes on to the method what the app has said about the field.
func (d *Desk) written(f *field) {
	t := d.method.talk
	if t != nil && t.field != f {
		if !f.now.on {
			return
		}
		d.endTalk(t.field, false)
		t = nil
	}
	if !f.now.on {
		d.endTalk(f, false)
		return
	}
	if d.method.object == nil || !d.method.wanted {
		return
	}
	if t == nil {
		t = &talk{desk: d, field: f, object: d.method.object.Client.New("zwp_input_method_context_v1", 1), cursor: -1}
		t.object.Handle = t.request
		d.method.talk = t
		d.method.object.Send("activate", t.object)
	} else if f.now.fresh {
		t.forget()
		t.object.Send("reset")
	}
	if f.now.told {
		t.object.Send("surrounding_text", f.now.text, f.now.cursor, f.now.anchor)
	}
	t.object.Send("content_type", f.now.hint, oldPurpose(f.now.purpose))
	t.object.Send("commit_state", f.commits)
}

// oldPurpose says what a field is for in the words of the method's older protocol.
func oldPurpose(p uint32) uint32 {
	switch {
	case p == wayland.ZwpTextInputV3ContentPurposePin:
		return wayland.ZwpTextInputV3ContentPurposePassword
	case p > wayland.ZwpTextInputV3ContentPurposePin:
		return p - 1
	}
	return p
}

// forget drops the text being composed, which the app has dropped already.
func (t *talk) forget() { t.compose, t.left, t.cut, t.cursor = false, "", nil, -1 }

// endTalk is called when the method has no more to do with f. If it is left, the text
// being composed is written as it is.
func (d *Desk) endTalk(f *field, left bool) {
	t := d.method.talk
	if t == nil || t.field != f {
		return
	}
	if left && t.compose && f.on.object.Alive() {
		if t.left != "" {
			f.object.Send("commit_string", t.left)
		}
		f.object.Send("done", f.commits)
	}
	d.damagePanels()
	d.method.talk = nil
	if d.method.object != nil && t.object.Alive() {
		d.method.object.Send("deactivate", t.object)
	}
	if len(t.grabs) > 0 {
		t.letGo()
	}
	d.rescreen()
	d.locate(d.point.time)
}

// letGo gives the keys back to the app, which may believe that some are still held.
func (t *talk) letGo() {
	t.grabs = nil
	k := t.desk.keys
	for _, code := range slices.Clone(k.told) {
		if !slices.Contains(k.down, code) {
			t.desk.sendKey(t.desk.point.time, code, false)
		}
	}
	t.desk.sendMods()
}

// grabbed are the method's keyboards, which get all keys while there are any.
func (d *Desk) grabbed() []*wire.Object {
	if d.method.talk == nil {
		return nil
	}
	return d.method.talk.grabs
}

func (d *Desk) bindMethod(o *wire.Object) {
	if d.method.object != nil {
		return // one at a time
	}
	d.method.object = o
	o.Gone = func() {
		d.method.object = nil
		if t := d.method.talk; t != nil {
			d.endTalk(t.field, true)
		}
	}
	d.writtenAll()
}

func (d *Desk) writtenAll() {
	for _, f := range d.fields {
		if f.on != nil && f.now.on {
			d.written(f)
		}
	}
}

func (t *talk) request(r *wire.Request) {
	d, f := t.desk, t.field
	if d.method.talk != t { // the field was left meanwhile
		return
	}
	switch r.Name {
	case "commit_string":
		text := r.Text(1)
		if t.cut != nil {
			f.object.Send("delete_surrounding_text", t.cut[0], t.cut[1])
		}
		if text != "" {
			f.object.Send("commit_string", text)
		}
		f.object.Send("done", f.commits)
		t.forget()
	case "preedit_cursor":
		t.cursor = int32(r.Int(0))
	case "preedit_string":
		text := r.Text(1)
		if text != "" {
			at := t.cursor
			if at < 0 || int(at) > len(text) {
				at = -1
			}
			f.object.Send("preedit_string", text, at, at)
		}
		if text != "" || t.compose {
			f.object.Send("done", f.commits)
		}
		t.compose, t.left, t.cursor = text != "", r.Text(2), -1
	case "delete_surrounding_text":
		from, length := r.Int(0), r.Uint(1)
		if from <= 0 && uint32(-from) <= length {
			t.cut = &[2]uint32{uint32(-from), length - uint32(-from)}
		}
	case "grab_keyboard":
		o, k := r.Made(0), d.keys
		t.grabs = append(t.grabs, o)
		o.Gone = func() {
			if t.grabs = without(t.grabs, o); len(t.grabs) == 0 && d.method.talk == t {
				t.letGo()
			}
		}
		k.describe(o)
		o.Send("modifiers", d.Server.Serial(), k.mods[0], k.mods[1], k.mods[2], k.mods[3])
	case "key":
		d.sendKey(r.Uint(1), r.Uint(2), r.Uint(3) != wayland.WlKeyboardKeyStateReleased)
	case "keysym":
		pressed := r.Uint(3) != wayland.WlKeyboardKeyStateReleased
		if code := d.keys.typing(r.Uint(2)); code != 0 {
			d.sendKey(r.Uint(1), code, pressed)
		} else if letter := rune(d.keys.call("xkb_keysym_to_utf32", uintptr(r.Uint(2)))); letter >= ' ' && pressed {
			f.object.Send("commit_string", string(letter))
			f.object.Send("done", f.commits)
		}
	case "modifiers":
		n := d.Server.Serial()
		d.keys.tell(func(o *wire.Object) { o.Send("modifiers", n, r.Uint(1), r.Uint(2), r.Uint(3), r.Uint(4)) })
	}
}

// KeyFor is the key that types an X keysym in the keyboard's layout now, 0 if none does.
func (d *Desk) KeyFor(sym uint32) uint32 {
	if d.keys == nil || d.keys.layout == 0 {
		return 0
	}
	return d.keys.typing(sym)
}

// typing is a key that can type sym, 0 if none can. Those in use come first.
func (k *keyboard) typing(sym uint32) uint32 {
	codes := append(slices.Clone(k.down), k.told...)
	for code := uint32(1); code < 248; code++ {
		codes = append(codes, code)
	}
	list := new(uintptr)
	for level := range uintptr(4) {
		for _, code := range codes {
			n := int32(k.call("xkb_keymap_key_get_syms_by_level", k.layout, uintptr(code+8), uintptr(k.mods[3]), level, uintptr(unsafe.Pointer(list))))
			if n > 0 && binary.NativeEndian.Uint32(dl.Bytes(*list, 4)) == sym {
				return code
			}
		}
	}
	return 0
}

func (d *Desk) bindPanels(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "get_input_panel_surface" {
			return
		}
		s := surfaceOf(r.Other(1))
		if s.kind != "" && s.kind != "panel" || s.role != nil || s.parent != nil {
			return // it has another use
		}
		p := &panel{desk: d, surface: s, object: r.Made(0)}
		s.kind, s.role = "panel", p
		d.method.panels = append(d.method.panels, p)
		p.object.Handle = func(r *wire.Request) {
			if r.Name == "set_overlay_panel" {
				p.beside = true
			}
		}
		p.object.Gone = func() {
			if s.role == role(p) {
				d.damageTree(s)
				s.role = nil
			}
			d.method.panels = slices.DeleteFunc(d.method.panels, func(o *panel) bool { return o == p })
		}
	}
}

func (p *panel) before(*change) bool { return true }

func (p *panel) after(c *change) {
	if c.attached {
		p.desk.locate(p.desk.point.time)
	}
}

// anchor is where the text cursor is, if somebody is writing.
func (d *Desk) anchor() (image.Rectangle, bool) {
	t := d.method.talk
	if t == nil || t.field.on == nil {
		return image.Rectangle{}, false
	}
	at, ok := d.position(t.field.on)
	place := t.field.now.place
	if place == (image.Rectangle{}) { // the app has not said: below the window
		place = image.Rect(0, t.field.on.size.Y, 1, t.field.on.size.Y)
	}
	return place.Add(at), ok
}

// place is where the panel is shown: below the text cursor, or above it if there is no
// room.
func (p *panel) place() (image.Point, bool) {
	at, ok := p.desk.anchor()
	if !ok || !p.beside || !p.surface.drawn() || len(p.desk.screens) == 0 {
		return image.Point{}, false
	}
	_, _, on := p.desk.nearest(float64(at.Min.X), float64(at.Min.Y))
	room, size, to := on.area, p.surface.size, image.Pt(at.Min.X, at.Max.Y)
	if to.Y+size.Y > room.Max.Y && at.Min.Y-size.Y >= room.Min.Y {
		to.Y = at.Min.Y - size.Y
	}
	to.X = max(min(to.X, room.Max.X-size.X), room.Min.X)
	to.Y = max(min(to.Y, room.Max.Y-size.Y), room.Min.Y)
	return to, true
}

// eachPanel calls fn for every part of the method's windows that is shown.
func (d *Desk) eachPanel(fn func(s *Surface, at image.Point)) {
	if d.lock != nil {
		return
	}
	for _, p := range d.method.panels {
		if at, ok := p.place(); ok {
			p.surface.each(at, fn)
		}
	}
}

func (d *Desk) damagePanels() {
	d.eachPanel(func(s *Surface, at image.Point) { d.damage(image.Rectangle{Min: at, Max: at.Add(s.size)}) })
}
