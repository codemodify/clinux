package keyhelp

import (
	"slices"
	"testing"
	"time"
)

const shift, ctrl, a, b = 42, 29, 30, 48

type clock struct{ now time.Time }

func (c *clock) after(d time.Duration) { c.now = c.now.Add(d) }

func filter(h Help) (*Filter, *clock) {
	c := &clock{now: time.Unix(1000, 0)}
	f := New()
	f.Now = func() time.Time { return c.now }
	f.Set(h)
	return f, c
}

func press(f *Filter, code uint32) []Key   { return f.Key(Key{Code: code, Pressed: true}) }
func release(f *Filter, code uint32) []Key { return f.Key(Key{Code: code}) }

func same(t *testing.T, what string, got []Key, want ...Key) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: %v, not %v", what, got, want)
	}
}

func down(code uint32) Key { return Key{Code: code, Pressed: true} }
func up(code uint32) Key   { return Key{Code: code} }

func TestOff(t *testing.T) {
	f, _ := filter(Help{})
	same(t, "a", press(f, a), down(a))
	same(t, "a up", release(f, a), up(a))
	same(t, "shift", press(f, shift), down(shift))
	same(t, "shift up", release(f, shift), up(shift))
}

func TestSticky(t *testing.T) {
	f, _ := filter(Help{Sticky: true})
	same(t, "shift", press(f, shift), down(shift))
	same(t, "shift let go: held", release(f, shift))
	same(t, "a", press(f, a), down(a))
	same(t, "a let go, shift with it", release(f, a), up(a), up(shift))
	same(t, "b alone", press(f, b), down(b))
	same(t, "b up", release(f, b), up(b))

	// Twice: locked, until a third time.
	press(f, ctrl)
	release(f, ctrl)
	same(t, "ctrl again", press(f, ctrl))
	same(t, "ctrl locked", release(f, ctrl))
	press(f, a)
	same(t, "a with ctrl locked", release(f, a), up(a))
	press(f, b)
	same(t, "b with ctrl locked", release(f, b), up(b))
	press(f, ctrl)
	same(t, "ctrl a third time", release(f, ctrl), up(ctrl))

	// Held with another key: as usual.
	press(f, shift)
	press(f, a)
	release(f, a)
	same(t, "shift used", release(f, shift), up(shift))

	// Turned off: what is held is let go.
	press(f, ctrl)
	release(f, ctrl)
	same(t, "off", f.Set(Help{}), up(ctrl))
}

func TestSlow(t *testing.T) {
	f, c := filter(Help{Slow: 300 * time.Millisecond})
	same(t, "a pressed", press(f, a))
	c.after(100 * time.Millisecond)
	same(t, "a let go too soon", release(f, a))
	if !f.Due().IsZero() {
		t.Error("waits for nothing:", f.Due())
	}
	press(f, b)
	if want := c.now.Add(300 * time.Millisecond); !f.Due().Equal(want) {
		t.Errorf("due %v, not %v", f.Due(), want)
	}
	c.after(200 * time.Millisecond)
	same(t, "not yet", f.Wake(7))
	press(f, b) // a repeat from the keyboard changes nothing
	c.after(100 * time.Millisecond)
	same(t, "b counts", f.Wake(7), Key{Time: 7, Code: b, Pressed: true})
	same(t, "b up", release(f, b), up(b))
}

func TestBounce(t *testing.T) {
	f, c := filter(Help{Bounce: 200 * time.Millisecond})
	press(f, a)
	same(t, "a up", release(f, a), up(a))
	c.after(50 * time.Millisecond)
	same(t, "a again too soon", press(f, a))
	same(t, "and its letting go", release(f, a))
	same(t, "b is not a", press(f, b), down(b))
	c.after(300 * time.Millisecond)
	same(t, "a later", press(f, a), down(a))
}
