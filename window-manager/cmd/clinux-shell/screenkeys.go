package main

import (
	"log"
	"slices"
	"strings"

	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	ui "goframework.io/desktop-ui"
)

// screenKey is a key of the keyboard on the screen: what it shows, with Shift held too,
// its Linux code, and how wide it is in keys.
type screenKey struct {
	text, shifted string
	code          uint32
	wide          float32
}

// screenRows are an English keyboard's rows. What a key types is the keyboard's language's,
// as a real key's is.
var screenRows = func() [][]screenKey {
	keys := func(text, shifted string, first uint32) []screenKey {
		var out []screenKey
		for i, r := range strings.Split(text, "") {
			out = append(out, screenKey{text: r, shifted: strings.Split(shifted, "")[i], code: first + uint32(i), wide: 1})
		}
		return out
	}
	return [][]screenKey{
		slices.Concat([]screenKey{{"`", "~", 41, 1}}, keys("1234567890-=", "!@#$%^&*()_+", 2), []screenKey{{"⌫", "⌫", 14, 2}}),
		slices.Concat([]screenKey{{"Tab", "Tab", 15, 1.5}}, keys("qwertyuiop[]", "QWERTYUIOP{}", 16), []screenKey{{`\`, "|", 43, 1.5}}),
		slices.Concat([]screenKey{{"Caps", "Caps", 58, 1.75}}, keys("asdfghjkl;'", `ASDFGHJKL:"`, 30), []screenKey{{"Enter", "Enter", 28, 2.25}}),
		slices.Concat([]screenKey{{"Shift", "Shift", 42, 2.25}}, keys("zxcvbnm,./", "ZXCVBNM<>?", 44), []screenKey{{"Shift", "Shift", 54, 2.75}}),
		{{"Ctrl", "Ctrl", 29, 1.25}, {"Super", "Super", 125, 1.25}, {"Alt", "Alt", 56, 1.25}, {"", "", 57, 5}, {"Alt", "Alt", 100, 1.25},
			{"Esc", "Esc", 1, 1}, {"←", "←", 105, 1}, {"↓", "↓", 108, 1}, {"↑", "↑", 103, 1}, {"→", "→", 106, 1}},
	}
}()

// modifier says whether a key is held for the next one, as Shift is.
func modifier(code uint32) bool { return slices.Contains([]uint32{29, 42, 54, 56, 100, 125}, code) }

// screenKeys is the keyboard on the screen, for those who can not use a real one. It
// never takes the keyboard from the windows: what it types goes where a real key's would.
type screenKeys struct {
	s     *shell
	win   *ui.Window
	held  []uint32 // modifiers pressed, let go after the next key
	tiles map[uint32][]*tile
}

// keySize is a key's height and the width of a key of 1, in points.
const keySize = 44

func (s *shell) toggleScreenKeys() {
	if s.keyboard != nil {
		s.keyboard.close()
		s.keyboard = nil
		return
	}
	s.keyboard = s.newScreenKeys()
}

func (s *shell) newScreenKeys() *screenKeys {
	k := &screenKeys{s: s, tiles: map[uint32][]*tile{}}
	rows := column(4)
	for _, row := range screenRows {
		l := line(4)
		for _, key := range row {
			t := newTile(0, key.text, "", func() { k.press(key.code) })
			t.height, t.width, t.raised = keySize, key.wide*keySize+(key.wide-1)*4, true
			k.tiles[key.code] = append(k.tiles[key.code], t)
			l.Add(t)
		}
		rows.Add(l)
	}
	on := s.screen().Area
	width, height := 15*keySize+14*4+2*framePad+2, 5*keySize+4*4+2*framePad+2
	at := link.Rect{X: on.X + (on.W-width)/2, Y: on.Y + on.H - height - 8, W: width, H: height}
	w, err := s.window("keyboard", at, s.frame(rows, round), round, false)
	if err != nil {
		log.Printf("the keyboard on the screen: %v", err)
		return nil
	}
	w.SetOnCloseRequest(func() bool { s.toggleScreenKeys(); return false })
	k.win = w
	return k
}

// press types a key: a modifier is held until the next key is, or until it is pressed again.
func (k *screenKeys) press(code uint32) {
	if modifier(code) {
		if i := slices.Index(k.held, code); i >= 0 {
			k.held = slices.Delete(k.held, i, i+1)
			k.send(code, false)
		} else {
			k.held = append(k.held, code)
			k.send(code, true)
		}
		k.show()
		return
	}
	k.send(code, true)
	k.send(code, false)
	for _, m := range slices.Backward(k.held) {
		k.send(m, false)
	}
	k.held = nil
	k.show()
}

func (k *screenKeys) send(code uint32, down bool) {
	k.s.send(talk.Order{Press: &talk.Press{Code: code, Down: down}})
}

// show marks the modifiers held, and the keys as Shift has them.
func (k *screenKeys) show() {
	shift := slices.Contains(k.held, 42) || slices.Contains(k.held, 54)
	for _, row := range screenRows {
		for _, key := range row {
			text := key.text
			if shift {
				text = key.shifted
			}
			for _, t := range k.tiles[key.code] {
				t.on = slices.Contains(k.held, key.code)
				t.set(0, text, "")
				t.Invalidate()
			}
		}
	}
}

func (k *screenKeys) close() {
	for _, m := range k.held {
		k.send(m, false)
	}
	if k.win != nil {
		k.win.Close()
	}
}
