package apps

import (
	"image"
	"slices"
	"strings"
	"testing"
	"time"
)

// typist is an input method that has been given its place.
type typist struct {
	*rawApp
	method, panel, talk, keys uint32
}

func (r *running) typist(t *testing.T) *typist {
	a := &typist{rawApp: r.trusted(t)}
	r.do(func() { r.method.wanted = true })
	a.method = a.bind("zwp_input_method_v1")
	return a
}

// hear takes part in a talk that has begun, and takes the keys.
func (a *typist) hear() []string {
	said := a.trip()
	if has(said, "zwp_input_method_v1.activate") {
		a.talk = a.made
		a.keys = a.ask(a.talk, "grab_keyboard", nil)
		said = append(said, a.trip()...)
	}
	return said
}

// writer is an app with a text field in use.
func (r *running) writer(t *testing.T) (a *rawApp, surface, field uint32) {
	a = r.raw(t)
	surface = a.window()
	seat := a.bind("wl_seat")
	a.ask(seat, "get_keyboard", nil)
	field = a.ask(a.bind("zwp_text_input_manager_v3"), "get_text_input", nil, seat)
	if said := a.trip(); !has(said, "zwp_text_input_v3.enter") {
		t.Fatal("the field was not entered", said)
	}
	return a, surface, field
}

func (a *rawApp) enable(field uint32, text string, x, y int) {
	a.ask(field, "enable")
	a.ask(field, "set_surrounding_text", text, len(text), len(text))
	a.ask(field, "set_content_type", uint32(0x200), uint32(13))
	a.ask(field, "set_cursor_rectangle", x, y, 1, 12)
	a.ask(field, "commit")
}

func only(said []string, prefix string) []string {
	return slices.DeleteFunc(slices.Clone(said), func(s string) bool { return !strings.HasPrefix(s, prefix) })
}

func TestTyping(t *testing.T) {
	r := start(t)
	a, _, field := r.writer(t)
	if _, there := a.at["zwp_input_method_v1"]; there {
		t.Fatal("any app could read what is typed")
	}
	key := func(code uint32, down bool) { r.do(func() { r.Key(1, code, down) }) }
	tap := func(code uint32) { key(code, true); key(code, false) }

	a.enable(field, "né", 20, 10)
	if said := a.trip(); has(said, "zwp_text_input_v3") {
		t.Error("nobody is there to say anything", said)
	}
	m := r.typist(t)
	if said := m.hear(); !has(said, "zwp_input_method_context_v1.surrounding_text né 3 3") ||
		!has(said, "zwp_input_method_context_v1.content_type 512 12") || !has(said, "zwp_input_method_context_v1.commit_state 1") ||
		!has(said, "wl_keyboard.keymap") || !has(said, "wl_keyboard.modifiers") {
		t.Fatal(said)
	}

	// The method gets the keys, and the app what it makes of them.
	tap(30)
	if said := a.trip(); has(said, "wl_keyboard.key") {
		t.Error("the app got the key too", said)
	}
	if said := only(m.trip(), "wl_keyboard.key"); len(said) != 2 {
		t.Error(said)
	}
	m.ask(m.talk, "preedit_cursor", 3)
	m.ask(m.talk, "preedit_string", uint32(1), "に", "に")
	m.trip()
	if said := a.trip(); !slices.Equal(only(said, "zwp_text"), []string{"zwp_text_input_v3.preedit_string に 3 3", "zwp_text_input_v3.done 1"}) {
		t.Error(said)
	}
	m.ask(m.talk, "delete_surrounding_text", -2, uint32(2))
	m.ask(m.talk, "commit_string", uint32(1), "日")
	m.trip()
	if said := a.trip(); !slices.Equal(only(said, "zwp_text"), []string{"zwp_text_input_v3.delete_surrounding_text 2 0", "zwp_text_input_v3.commit_string 日", "zwp_text_input_v3.done 1"}) {
		t.Error(said)
	}

	// A key it has no use for goes on to the app, once, in whatever way it is said.
	key(30, true)
	m.ask(m.talk, "key", uint32(5), uint32(7), uint32(30), uint32(1))
	m.ask(m.talk, "keysym", uint32(1), uint32(7), uint32('a'), uint32(1), uint32(0))
	m.trip()
	key(30, false)
	m.ask(m.talk, "key", uint32(5), uint32(8), uint32(30), uint32(0))
	m.trip()
	if said := only(a.trip(), "wl_keyboard.key"); len(said) != 2 || !strings.HasSuffix(said[0], " 7 30 1") || !strings.HasSuffix(said[1], " 30 0") {
		t.Error(said)
	}
	m.ask(m.talk, "keysym", uint32(1), uint32(7), uint32(0x100263a), uint32(1), uint32(0)) // on no key
	m.trip()
	if said := a.trip(); !has(said, "zwp_text_input_v3.commit_string ☺") {
		t.Error(said)
	}

	// What was begun is written when the field is left, and no key stays down.
	m.ask(m.talk, "preedit_string", uint32(1), "한", "한")
	m.ask(m.talk, "key", uint32(5), uint32(7), uint32(31), uint32(1))
	m.trip()
	a.trip()
	var focus *Surface
	r.do(func() { focus = r.keys.focus; r.focusKeys(nil) })
	said := a.trip()
	if !slices.Equal(only(said, "zwp_text")[:2], []string{"zwp_text_input_v3.commit_string 한", "zwp_text_input_v3.done 1"}) ||
		!has(said, "zwp_text_input_v3.leave") || len(only(said, "wl_keyboard.key")) != 1 {
		t.Error(said)
	}
	if said := m.trip(); !has(said, "zwp_input_method_v1.deactivate") {
		t.Error(said)
	}
	m.ask(m.talk, "commit_string", uint32(1), "late")
	m.trip()
	if said := a.trip(); has(said, "zwp_text") {
		t.Error("written in a field that was left", said)
	}

	// Without a method, and after it has crashed, keys go to the app.
	r.do(func() { r.focusKeys(focus) })
	a.enable(field, "", 20, 10)
	a.trip()
	if said := m.hear(); !has(said, "zwp_input_method_v1.activate") {
		t.Fatal(said)
	}
	m.conn.Close()
	for range 100 {
		gone := false
		if r.do(func() { gone = r.method.object == nil }); gone {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	a.trip()
	tap(30)
	if said := only(a.trip(), "wl_keyboard.key"); len(said) != 2 {
		t.Error(said)
	}
	a.ask(field, "disable")
	a.ask(field, "commit")
	a.trip()
}

func TestTypingLocked(t *testing.T) {
	r := start(t)
	a, _, field := r.writer(t)
	a.enable(field, "", 0, 0)
	a.trip()
	m := r.typist(t)
	m.hear()
	r.do(func() { r.Lock() })
	if said := m.trip(); !has(said, "zwp_input_method_v1.deactivate") {
		t.Error(said)
	}
	b := r.trusted(t)
	locker(r, b, 0)
	seat := b.bind("wl_seat")
	f := b.ask(b.bind("zwp_text_input_manager_v3"), "get_text_input", nil, seat)
	b.enable(f, "", 0, 0)
	if said := b.trip(); has(said, "zwp_text_input_v3.enter") {
		t.Error("the input method would see the password")
	}
	r.do(func() { r.Key(1, 30, true); r.Key(1, 30, false) })
	if said := m.trip(); len(said) != 0 {
		t.Error(said)
	}
}

func TestPanel(t *testing.T) {
	r := start(t)
	a, _, field := r.writer(t)
	m := r.typist(t)
	s := m.ask(m.bind("wl_compositor"), "create_surface", nil)
	p := m.ask(m.bind("zwp_input_panel_v1"), "get_input_panel_surface", nil, s)
	m.ask(p, "set_overlay_panel")
	b := m.ask(m.bind("wp_single_pixel_buffer_manager_v1"), "create_u32_rgba_buffer", nil, uint32(0), uint32(1<<32-1), uint32(0), uint32(1<<32-1))
	m.ask(m.ask(m.bind("wp_viewporter"), "get_viewport", nil, s), "set_destination", 60, 30)
	m.ask(s, "attach", b, 0, 0)
	m.ask(s, "commit")
	m.trip()
	where := func() (out image.Rectangle) {
		r.do(func() {
			r.eachPanel(func(s *Surface, at image.Point) { out = image.Rectangle{Min: at, Max: at.Add(s.size)} })
		})
		return
	}
	if at := where(); !at.Empty() {
		t.Error("shown though nobody writes", at)
	}
	a.enable(field, "", 20, 10)
	a.trip()
	m.hear()
	corner := image.Point{}
	r.do(func() { corner = r.windows[0].place })
	if at := where(); at != image.Rect(20, 22, 80, 52).Add(corner) {
		t.Errorf("at %v, the window at %v", at, corner)
	}
	if p := r.middle(); p != [4]byte{0, 255, 0, 255} {
		t.Errorf("%v in the middle instead of the panel", p)
	}
	m.ask(m.bind("wl_seat"), "get_pointer", nil)
	m.trip()
	r.do(func() { r.Point(1, float64(corner.X+25), float64(corner.Y+30)) })
	if said := m.trip(); !has(said, "wl_pointer.enter") {
		t.Error("it cannot be clicked", said)
	}
	// Near the lower right corner it goes above the text, and stays on the screen.
	r.do(func() {
		w := r.windows[0]
		r.damageShell(w.shell)
		w.place = image.Pt(960, 775)
		r.damageShell(w.shell)
	})
	if at := where(); at != image.Rect(940, 755, 1000, 785) {
		t.Error(at)
	}
	a.ask(field, "disable")
	a.ask(field, "commit")
	a.trip()
	if at := where(); !at.Empty() {
		t.Error("still shown", at)
	}
}

func TestLanguages(t *testing.T) {
	r := start(t)
	a, _, field := r.writer(t)
	a.enable(field, "", 0, 0)
	a.trip()
	var said []Language
	list := []Language{{ID: "us"}, {ID: "ru", Layout: 1}, {ID: "method:pinyin", Method: "pinyin"}}
	r.do(func() {
		r.Speak = func(l Language) { said = append(said, l) }
		if err := r.SetLanguages(Keymap{Layouts: []string{"us", "ru"}}, list); err != nil {
			t.Fatal(err)
		}
	})
	if said := a.trip(); !has(said, "wl_keyboard.keymap") || !has(said, "wl_keyboard.modifiers") {
		t.Error("the app does not know", said)
	}
	m := &typist{rawApp: r.trusted(t)}
	m.method = m.bind("zwp_input_method_v1")
	if said := m.hear(); len(said) != 0 {
		t.Error("the input method is asked for English", said)
	}
	const super, space, shift = 125, 57, 42
	next := func(keys ...uint32) Language {
		r.do(func() {
			r.Key(1, super, true)
			for _, k := range keys {
				r.Key(1, k, true)
			}
			for _, k := range keys {
				r.Key(1, k, false)
			}
			r.Key(1, super, false)
		})
		return said[len(said)-1]
	}
	if l := next(space); l.ID != "ru" {
		t.Error(l)
	}
	heard := a.trip()
	group := slices.ContainsFunc(only(heard, "wl_keyboard.modifiers"), func(s string) bool { return strings.HasSuffix(s, " 0 0 0 1") })
	if !group || slices.ContainsFunc(heard, func(s string) bool { return strings.HasSuffix(s, " 57 1") }) {
		t.Error("not in Russian, or the space reached the app", heard)
	}
	r.do(func() { // Cyrillic ef is on the key of A
		if code := r.keys.typing(0x6c6); code != 30 {
			t.Error(code)
		}
	})
	if l := next(space); l.Method != "pinyin" {
		t.Error(l)
	}
	if said := m.hear(); !has(said, "zwp_input_method_v1.activate") {
		t.Error(said)
	}
	if l := next(shift, space); l.ID != "ru" {
		t.Error("not back", l)
	}
	if said := m.trip(); !has(said, "zwp_input_method_v1.deactivate") {
		t.Error(said)
	}
	// The key is an ordinary one again.
	m.trip()
	a.trip()
	for range 2 {
		r.do(func() { r.Key(1, space, true); r.Key(1, space, false) })
		if said := only(a.trip(), "wl_keyboard.key"); len(said) != 2 {
			t.Error("the space does not arrive", said)
		}
	}
	if l := next(space); l.Method != "pinyin" {
		t.Error("switched only once", l)
	}
	next(shift, space)
	// The one in use stays when others come and go, and a bad layout changes nothing.
	r.do(func() {
		if r.SetLanguages(Keymap{Layouts: []string{"nonsense"}}, nil) == nil {
			t.Error("there is such a layout")
		}
		r.Key(1, 58, true)
		r.Key(1, 58, false)
		if err := r.SetLanguages(Keymap{Layouts: []string{"de", "ru:phonetic", "ru"}}, []Language{{ID: "de"}, {ID: "ru:phonetic", Layout: 1}, {ID: "ru", Layout: 2}}); err != nil {
			t.Error(err)
		}
		if l, n := r.Language(); l.ID != "ru" || n != 3 || r.keys.mods[3] != 2 || r.Lights() != 2 {
			t.Error(l, n, r.keys.mods, r.Lights())
		}
	})
}

// A keyboard set to type in one language goes to it at each key.
func TestLanguageOfAKeyboard(t *testing.T) {
	r := start(t)
	var said []string
	r.do(func() {
		r.Speak = func(l Language) { said = append(said, l.ID) }
		if err := r.SetLanguages(Keymap{Layouts: []string{"us", "ru"}}, []Language{{ID: "us"}, {ID: "ru", Layout: 1}}); err != nil {
			t.Fatal(err)
		}
		said = nil
		if !r.UseLanguageOf("ru") || r.UseLanguageOf("fr") {
			t.Error("a language there, or one not there")
		}
		r.UseLanguageOf("ru") // the same again: nothing new
		if l, _ := r.Language(); l.ID != "ru" || !slices.Equal(said, []string{"ru"}) {
			t.Error(l, said)
		}
	})
}
