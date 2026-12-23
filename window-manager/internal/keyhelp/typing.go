// Package keyhelp helps people who find keys hard to press: sticky keys hold Shift, Ctrl,
// Alt and Super for the next key, slow keys count only keys held a while, and bounce
// keys leave out a key pressed again too soon. It stands between the keyboards and the
// rest of the desktop, and knows nothing of either.
package keyhelp

import (
	"slices"
	"time"
)

// Help is what of it is on.
type Help struct {
	// Sticky holds a modifier pressed alone for the next key; pressed twice, until it is
	// pressed a third time.
	Sticky bool
	// Slow is how long a key is held before it counts; 0 is at once.
	Slow time.Duration
	// Bounce is how long after a key is let go pressing it again is left out; 0 is never.
	Bounce time.Duration
}

// Key is a key pressed or let go, by its Linux code, at its event's time.
type Key struct {
	Time    uint32
	Code    uint32
	Pressed bool
}

// Modifier codes: Ctrl, Shift, Alt and Super, left and right.
var modifiers = []uint32{29, 97, 42, 54, 56, 100, 125, 126}

// IsModifier says whether a key is one sticky keys hold.
func IsModifier(code uint32) bool { return slices.Contains(modifiers, code) }

type stick int

const (
	loose  stick = iota
	held         // pressed alone and let go: held for the next key
	locked       // pressed alone twice: held until pressed again
)

// Filter is the keys as people mean them.
type Filter struct {
	help Help
	// Now is the time, for slow and bounce keys.
	Now func() time.Time

	waiting map[uint32]time.Time // slow keys pressed and not yet counted
	counted map[uint32]bool      // keys pressed that went through
	left    map[uint32]time.Time // when each key was let go, for bounce keys
	bounced map[uint32]bool      // keys left out: their letting go is too

	sticks map[uint32]stick
	down   map[uint32]bool // modifiers down on the keyboard
	used   map[uint32]bool // modifiers down while another key was pressed
}

// New makes a filter with all of it off.
func New() *Filter {
	return &Filter{Now: time.Now, waiting: map[uint32]time.Time{}, counted: map[uint32]bool{}, left: map[uint32]time.Time{},
		bounced: map[uint32]bool{}, sticks: map[uint32]stick{}, down: map[uint32]bool{}, used: map[uint32]bool{}}
}

// Set changes what is on. What it held is let go.
func (f *Filter) Set(h Help) (out []Key) {
	if h.Sticky != f.help.Sticky && !h.Sticky {
		out = f.unstick(0, true)
	}
	if h.Slow == 0 {
		clear(f.waiting)
	}
	f.help = h
	return out
}

// On says whether any of it is on.
func (f *Filter) On() bool { return f.help != Help{} }

// Key takes a key from a keyboard and gives what the rest of the desktop is to have.
func (f *Filter) Key(k Key) []Key {
	now := f.Now()
	if f.help.Bounce > 0 {
		if k.Pressed {
			if at, ok := f.left[k.Code]; ok && now.Sub(at) < f.help.Bounce {
				f.bounced[k.Code] = true
				return nil
			}
		} else {
			if f.bounced[k.Code] {
				delete(f.bounced, k.Code)
				return nil
			}
			f.left[k.Code] = now
		}
	}
	if f.help.Slow > 0 {
		if k.Pressed {
			if !f.counted[k.Code] {
				if _, ok := f.waiting[k.Code]; !ok {
					f.waiting[k.Code] = now
				}
			}
			return nil
		}
		if _, ok := f.waiting[k.Code]; ok { // let go too soon
			delete(f.waiting, k.Code)
			return nil
		}
	}
	return f.counts(k)
}

// counts passes a key that counts on to sticky keys.
func (f *Filter) counts(k Key) []Key {
	if k.Pressed {
		f.counted[k.Code] = true
	} else {
		delete(f.counted, k.Code)
	}
	if !f.help.Sticky {
		return []Key{k}
	}
	if IsModifier(k.Code) {
		if k.Pressed {
			f.down[k.Code] = true
			delete(f.used, k.Code)
			if f.sticks[k.Code] != loose {
				return nil // down already
			}
			return []Key{k}
		}
		delete(f.down, k.Code)
		if f.used[k.Code] { // pressed with another key: as usual
			delete(f.used, k.Code)
			if f.sticks[k.Code] == loose {
				return []Key{k}
			}
			return nil
		}
		switch f.sticks[k.Code] {
		case loose:
			f.sticks[k.Code] = held
		case held:
			f.sticks[k.Code] = locked
		case locked:
			delete(f.sticks, k.Code)
			return []Key{k}
		}
		return nil
	}
	if k.Pressed {
		for code := range f.down {
			f.used[code] = true
		}
		return []Key{k}
	}
	return append([]Key{k}, f.unstick(k.Time, false)...)
}

// unstick lets go of the modifiers held for the next key, and with all those locked too.
func (f *Filter) unstick(time uint32, all bool) (out []Key) {
	for _, code := range modifiers {
		if s := f.sticks[code]; s == held || (all && s == locked) {
			delete(f.sticks, code)
			if !f.down[code] {
				out = append(out, Key{Time: time, Code: code})
			}
		}
	}
	return out
}

// Due is when slow keys next count a key held; zero for none waiting.
func (f *Filter) Due() (at time.Time) {
	for _, since := range f.waiting {
		if t := since.Add(f.help.Slow); at.IsZero() || t.Before(at) {
			at = t
		}
	}
	return at
}

// Wake counts the slow keys held long enough, at the event time given.
func (f *Filter) Wake(time uint32) (out []Key) {
	now := f.Now()
	for _, code := range sortedKeys(f.waiting) {
		if now.Sub(f.waiting[code]) >= f.help.Slow {
			delete(f.waiting, code)
			out = append(out, f.counts(Key{Time: time, Code: code, Pressed: true})...)
		}
	}
	return out
}

// Held are the modifiers sticky keys hold, and whether each is locked: for the panel to
// show them.
func (f *Filter) Held() map[uint32]bool {
	out := map[uint32]bool{}
	for code, s := range f.sticks {
		out[code] = s == locked
	}
	return out
}

func sortedKeys(m map[uint32]time.Time) []uint32 {
	out := make([]uint32, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
