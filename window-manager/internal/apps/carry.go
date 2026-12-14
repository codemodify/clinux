package apps

import (
	"image"

	"github.com/codemodify/codalinux/window-manager/internal/wire"
	wayland "goframework.io/system-wayland"
)

const (
	doCopy = wayland.WlDataDeviceManagerDndActionCopy
	doMove = wayland.WlDataDeviceManagerDndActionMove
	doAsk  = wayland.WlDataDeviceManagerDndActionAsk
)

// What the error events of dragging can say.
const (
	carryRole      = 0 // wl_data_device
	carryFinish    = 0 // wl_data_offer
	carryMask      = 1
	carryAction    = 2
	carryAllChoice = doCopy | doMove | doAsk
)

// carry is something dragged from one app to another with the mouse.
type carry struct {
	desk   *Desk
	clip   *clip // nil if it is the app's own business
	origin *Surface
	icon   *Surface

	over    *Surface
	offers  []*wire.Object // to the app it is over
	accepts bool
	can     uint32 // what that app can do with it
	prefers uint32
	action  uint32
	dropped bool
	over1   bool // the app has an old version, which cannot say what it does
}

func (d *Desk) startCarry(r *wire.Request) {
	var c *clip
	if o := r.Other(0); o != nil {
		c = o.Data.(*clip)
	}
	origin, icon := surfaceOf(r.Other(1)), surfaceOf(r.Other(2))
	if icon != nil && icon.kind != "" && icon.kind != "icon" {
		r.Object.Error(carryRole, "the surface has another use")
		return
	}
	p := &d.point
	if d.carry != nil || p.held == 0 || p.lost || p.over == nil || p.over.object.Client != r.Object.Client || origin.object.Client != r.Object.Client || c != nil && c.carry != nil {
		if c != nil { // the button is up already
			c.object.Send("cancelled")
		}
		return
	}
	k := &carry{desk: d, clip: c, origin: origin, icon: icon}
	if c != nil {
		c.carry = k
	}
	if icon != nil {
		icon.kind, icon.role, icon.hot = "icon", partRole{}, image.Point{}
	}
	old, n := p.over, d.Server.Serial()
	d.tell(old, func(o *wire.Object) {
		o.Send("leave", n, old.object)
		o.Send("frame")
	})
	d.damagePointer()
	p.over, p.look, p.hidden, p.shape = nil, nil, false, 0
	d.carry = k
	d.damagePointer()
	k.move(p.time)
}

// iconArea is where the picture of what is dragged goes.
func (k *carry) iconArea() image.Rectangle {
	if k.icon == nil {
		return image.Rectangle{}
	}
	at := round(k.desk.point.x, k.desk.point.y).Add(k.icon.hot)
	return image.Rectangle{Min: at, Max: at.Add(k.icon.size)}
}

// tell calls fn for all the ways the app under the pointer hears of it.
func (k *carry) tell(fn func(device *wire.Object)) {
	for _, o := range k.desk.copies.devices {
		if k.over != nil && o.Client == k.over.object.Client {
			fn(o)
		}
	}
}

// move tells the app under the pointer.
func (k *carry) move(time uint32) {
	d := k.desk
	p := &d.point
	s := d.find(round(p.x, p.y)).surface
	if k.clip == nil && s != nil && s.object.Client != k.origin.object.Client {
		s = nil
	}
	p.moved = false
	if s == k.over {
		if s != nil {
			at, _ := d.position(s)
			k.tell(func(o *wire.Object) {
				o.Send("motion", time, wayland.FixedFrom(p.x-float64(at.X)), wayland.FixedFrom(p.y-float64(at.Y)))
			})
			k.choose()
		}
		return
	}
	k.leave()
	if k.over = s; s == nil {
		return
	}
	at, _ := d.position(s)
	n := d.Server.Serial()
	k.tell(func(o *wire.Object) {
		var offer *wire.Object
		if k.clip != nil {
			offer = k.offer(o)
		}
		o.Send("enter", n, s.object, wayland.FixedFrom(p.x-float64(at.X)), wayland.FixedFrom(p.y-float64(at.Y)), offer)
	})
}

func (k *carry) offer(device *wire.Object) *wire.Object {
	o := device.Client.New("wl_data_offer", device.Version)
	k.offers = append(k.offers, o)
	k.over1 = device.Version < 3
	o.Handle = func(r *wire.Request) { k.request(r) }
	o.Gone = func() {
		if k.holds(o) && k.dropped { // it will not finish
			k.finish("cancelled")
		}
	}
	device.Send("data_offer", o)
	for _, form := range k.clip.forms {
		o.Send("offer", form)
	}
	o.Send("source_actions", k.clip.actions)
	return o
}

// holds says whether the offer is for where the drag is now.
func (k *carry) holds(offer *wire.Object) bool {
	for _, o := range k.offers {
		if o == offer {
			return true
		}
	}
	return false
}

func (k *carry) request(r *wire.Request) {
	if !k.holds(r.Object) || k.clip == nil {
		return // it has left that app
	}
	switch r.Name {
	case "receive":
		k.clip.request(r)
	case "accept":
		if k.dropped {
			return
		}
		form := r.Text(1)
		k.accepts = form != ""
		if k.accepts {
			k.clip.object.Send("target", form)
		} else {
			k.clip.object.Send("target", "")
		}
		k.choose()
	case "set_actions":
		can, prefers := r.Uint(0), r.Uint(1)
		if can&^carryAllChoice != 0 {
			r.Object.Error(carryMask, "actions %#x", can)
			return
		}
		if prefers != 0 && prefers != doCopy && prefers != doMove && prefers != doAsk {
			r.Object.Error(carryAction, "a preferred action %#x", prefers)
			return
		}
		k.can, k.prefers = can, prefers
		k.choose()
	case "finish":
		if !k.dropped || !k.accepts || k.action == 0 {
			r.Object.Error(carryFinish, "nothing was dropped")
			return
		}
		k.finish("dnd_finished")
	}
}

// choose decides what will be done: what the user's keys ask for, or what the app prefers.
func (k *carry) choose() {
	if k.clip == nil {
		return
	}
	both, action := k.can&k.clip.actions, uint32(0)
	if k.over1 {
		both = k.clip.actions & doCopy
	}
	keys := k.desk.keys
	for _, a := range []struct {
		action uint32
		wanted bool
	}{{doMove, !k.dropped && keys.holds(modShift)}, {doCopy, !k.dropped && keys.holds(modCtrl)}, {k.prefers, true}, {doCopy, true}, {doMove, true}, {doAsk, true}} {
		if a.wanted && both&a.action != 0 {
			action = a.action
			break
		}
	}
	if action == k.action {
		return
	}
	k.action = action
	k.desk.damagePointer() // it shows what will be done
	for _, o := range k.offers {
		o.Send("action", action)
	}
	k.clip.object.Send("action", action)
}

// leave takes the drag away from the app it is over.
func (k *carry) leave() {
	if k.over == nil {
		return
	}
	if k.over.object.Alive() {
		k.tell(func(o *wire.Object) { o.Send("leave") })
	}
	if k.clip != nil && k.accepts {
		k.clip.object.Send("target", "")
	}
	k.over, k.offers, k.accepts, k.can, k.prefers = nil, nil, false, 0, 0
	k.choose()
}

// drop lets go of it where it is.
func (k *carry) drop() {
	if k.over == nil || k.clip != nil && (!k.accepts || k.action == 0) {
		k.stop()
		return
	}
	k.tell(func(o *wire.Object) { o.Send("drop") })
	k.dropped = true
	if k.clip != nil {
		k.clip.object.Send("dnd_drop_performed")
	}
	k.off()
}

// stop ends the drag without a drop.
func (k *carry) stop() {
	k.leave()
	if k.clip != nil {
		k.clip.carry = nil
		k.clip.object.Send("cancelled")
	}
	k.off()
}

// off takes it off the pointer.
func (k *carry) off() {
	d := k.desk
	if d.carry != k {
		return
	}
	d.damagePointer()
	d.carry = nil
	if k.icon != nil {
		k.icon.role = nil
	}
	d.damagePointer()
	d.point.moved = true
	d.locate(d.point.time)
}

// finish tells the app it came from how a drop went.
func (k *carry) finish(how string) {
	k.offers = nil
	if k.clip != nil {
		k.clip.carry = nil
		k.clip.object.Send(how)
	}
}

// lost is called when what was dragged is gone.
func (k *carry) lost() {
	k.leave()
	k.clip.carry, k.clip, k.offers = nil, nil, nil
	k.off()
}
