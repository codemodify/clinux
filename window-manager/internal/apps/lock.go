package apps

import (
	"image"
	"time"

	"github.com/codemodify/codalinux/window-manager/internal/protocols"
	"github.com/codemodify/codalinux/window-manager/internal/wire"
	paint2d "goframework.io/graphics-paint2d"
)

// lock is in effect from the moment the screen is locked until the lock program says that
// the password was right. Nothing of any app is drawn meanwhile, and none gets a key. When
// the lock program ends without a word, the screens stay dark and locked, and the next
// one takes over.
type lock struct {
	object   *wire.Object // the lock program's, or nil while there is none
	surfaces map[*lockSurface]bool
	told     bool            // it knows that the screens show nothing of the apps
	painted  map[string]bool // by the name of the screen: its dark picture is on its way
	seen     map[string]bool // and is there
}

// Lock locks the screens at once. A lock program must be started to unlock them.
func (d *Desk) Lock() {
	if d.lock != nil {
		return
	}
	d.lock = &lock{surfaces: map[*lockSurface]bool{}, painted: map[string]bool{}, seen: map[string]bool{}}
	for len(d.grabs) > 0 {
		d.grabs[len(d.grabs)-1].dismiss()
	}
	if d.carry != nil {
		d.carry.stop()
	}
	d.release()
	d.setChoice(nil)
	d.relock()
}

// Locked says whether the screens are locked.
func (d *Desk) Locked() bool { return d.lock != nil }

// LockSeen says whether every screen shows nothing of the apps any more.
func (d *Desk) LockSeen() bool {
	if d.lock == nil {
		return false
	}
	for _, s := range d.screens {
		if !d.lock.seen[s.Name] {
			return false
		}
	}
	return true
}

// relock shows all anew after something about the lock has changed.
func (d *Desk) relock() {
	d.News = true
	d.Damage = append(d.Damage[:0], d.whole())
	d.rescreen()
	d.settle()
}

func (d *Desk) unlock() {
	d.lock = nil
	d.Touched(time.Now())
	d.relock()
	if d.Unlocked != nil {
		d.Unlocked()
	}
}

func (d *Desk) bindLock(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "lock" {
			return
		}
		made := r.Made(0)
		if d.lock != nil && d.lock.object != nil { // else the one before has ended
			made.Handle = func(r *wire.Request) {
				if r.Name == "get_lock_surface" {
					(&lockSurface{desk: d, object: r.Made(0)}).useless()
				}
			}
			made.Send("finished") // another lock program is there
			return
		}
		d.Lock()
		l, done := d.lock, false
		l.object, l.told = made, false
		made.Handle = func(r *wire.Request) {
			switch r.Name {
			case "get_lock_surface":
				d.newLockSurface(l, r)
			case "unlock_and_destroy":
				if !l.told {
					made.Error(protocols.ExtSessionLockV1ErrorInvalidUnlock, "it is not locked yet")
					return
				}
				done = true
			case "destroy":
				if l.told {
					made.Error(protocols.ExtSessionLockV1ErrorInvalidDestroy, "it is locked")
					return
				}
				done = true
			}
		}
		made.Gone = func() {
			l.object = nil
			if done && d.lock == l {
				d.unlock()
			}
		}
		d.tellLocked()
	}
}

// tellLocked tells the lock program once nothing of the apps can be seen.
func (d *Desk) tellLocked() {
	if l := d.lock; l != nil && l.object != nil && !l.told && d.LockSeen() {
		l.told = true
		l.object.Send("locked")
	}
}

// lockSurface is what the lock program shows on one screen.
type lockSurface struct {
	desk    *Desk
	lock    *lock
	surface *Surface
	object  *wire.Object
	output  *wire.Object
	asked   map[uint32]image.Point // sizes it was told, by number
	size    image.Point            // that it has taken up
	last    image.Point
}

func (s *lockSurface) useless() { s.object.Handle = func(*wire.Request) {} }

func (d *Desk) newLockSurface(l *lock, r *wire.Request) {
	made, s, output := r.Made(0), surfaceOf(r.Other(1)), r.Other(2)
	x := &lockSurface{desk: d, lock: l, surface: s, object: made, output: output, asked: map[uint32]image.Point{}}
	switch {
	case s.kind != "" && s.kind != "lock" || s.role != nil || s.parent != nil:
		l.object.Error(protocols.ExtSessionLockV1ErrorRole, "the surface has another use")
		return
	case s.drawn() || s.next.buffer != nil:
		l.object.Error(protocols.ExtSessionLockV1ErrorAlreadyConstructed, "the surface has a picture already")
		return
	}
	for o := range l.surfaces {
		if o.output == output {
			l.object.Error(protocols.ExtSessionLockV1ErrorDuplicateOutput, "this screen has a surface already")
			return
		}
	}
	s.kind, s.role = "lock", x
	l.surfaces[x] = true
	made.Handle = func(r *wire.Request) {
		if r.Name != "ack_configure" {
			return
		}
		size, ok := x.asked[r.Uint(0)]
		if !ok {
			made.Error(protocols.ExtSessionLockSurfaceV1ErrorInvalidSerial, "nothing was asked with number %d", r.Uint(0))
			return
		}
		for n := range x.asked {
			if n <= r.Uint(0) {
				delete(x.asked, n)
			}
		}
		x.size = size
	}
	made.Gone = x.surfaceGone
	x.configure()
}

// screen is where the surface is shown, or nil when that screen is gone.
func (x *lockSurface) screen() *Screen {
	if !x.lock.surfaces[x] || x.desk.lock != x.lock {
		return nil
	}
	for _, s := range x.desk.screens {
		for _, o := range s.outputs {
			if o == x.output {
				return s
			}
		}
	}
	return nil
}

func (x *lockSurface) configure() {
	if s := x.screen(); s != nil && s.area.Size() != x.last {
		x.last = s.area.Size()
		n := x.desk.Server.Serial()
		x.asked[n] = x.last
		x.object.Send("configure", n, uint32(x.last.X), uint32(x.last.Y))
	}
}

func (x *lockSurface) before(c *change) bool {
	switch {
	case !x.object.Alive():
		return true
	case x.size == (image.Point{}):
		x.object.Error(protocols.ExtSessionLockSurfaceV1ErrorCommitBeforeFirstAck, "it has not taken up its size")
		return false
	case c.attached && c.buffer == nil:
		x.object.Error(protocols.ExtSessionLockSurfaceV1ErrorNullBuffer, "the screen would be empty")
		return false
	}
	return true
}

func (x *lockSurface) after(c *change) {
	if s := x.surface; c.attached && s.drawn() && s.size != x.size {
		x.object.Error(protocols.ExtSessionLockSurfaceV1ErrorDimensionsMismatch, "%v instead of %v", s.size, x.size)
		return
	}
	x.desk.settle()
}

func (x *lockSurface) surfaceGone() {
	if x.lock.surfaces[x] {
		delete(x.lock.surfaces, x)
		if x.surface.role == role(x) {
			x.surface.role = nil
		}
		if x.desk.lock == x.lock {
			x.desk.relock()
		}
	}
}

// on is the surface for a screen, or nil.
func (l *lock) on(s *Screen) *lockSurface {
	for x := range l.surfaces {
		if on := x.screen(); x.surface.drawn() && on != nil && on.Name == s.Name {
			return x
		}
	}
	return nil
}

// lockKeys is the surface that gets the keyboard: on the screen with the pointer, or any.
func (d *Desk) lockKeys() *Surface {
	if x := d.lock.on(d.used()); x != nil {
		return x.surface
	}
	for _, s := range d.screens {
		if x := d.lock.on(s); x != nil {
			return x.surface
		}
	}
	return nil
}

func (d *Desk) drawLock(c *paint2d.Context, on *Screen, area image.Rectangle) {
	a := on.area
	// The wallpaper is darker then, so that it is seen that the screen is locked.
	c.DrawRect(paint2d.XYWH(float32(a.Min.X), float32(a.Min.Y), float32(a.Dx()+1), float32(a.Dy()+1)), paint2d.Fill(paint2d.RGBA(.01, .02, .03, .45)))
	if x := d.lock.on(on); x != nil {
		x.surface.each(a.Min, func(s *Surface, at image.Point) { d.drawSurface(c, s, at, area) })
	}
}

// lockAt is what is under a point while the screens are locked.
func (d *Desk) lockAt(p image.Point) *Surface {
	var found *Surface
	for _, s := range d.screens {
		x := d.lock.on(s)
		if x == nil || !p.In(s.area) {
			continue
		}
		x.surface.each(s.area.Min, func(part *Surface, at image.Point) {
			if q := p.Sub(at); q.In(image.Rectangle{Max: part.size}) && (part.input == nil || part.input.has(q)) {
				found = part
			}
		})
	}
	return found
}
