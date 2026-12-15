package apps

import (
	"github.com/codemodify/codalinux/window-manager/internal/input"
	"github.com/codemodify/codalinux/window-manager/internal/wire"
	wayland "goframework.io/system-wayland"
)

// A drawing tablet's pen talks to an app that knows tablets as a pen, with its pressure
// and tilt (zwp_tablet_manager_v2). Over any other app, and over what the display draws
// itself, it is the mouse: the tip the left button, its buttons the right and the middle.
type pens struct {
	seats   []*wire.Object // the apps' zwp_tablet_seat_v2
	tablets map[uintptr]*knownTablet
	tools   map[uintptr]*knownTool
	over    *Surface // where a pen is near, for an app that knows tablets
	tool    *knownTool
	tablet  *knownTablet
	down    bool // the tip touches: the surface keeps the pen until it is lifted
	mouse   bool // the tip is the left button now
}

type knownTablet struct {
	input.Tablet
	objects map[*wire.Object]*wire.Object // by seat
}

type knownTool struct {
	input.Tool
	objects map[*wire.Object]*wire.Object // by seat
	tablet  uintptr                       // the last it was used on
}

// What the stylus' own buttons are, as the mouse.
const (
	btnLeft, btnRight, btnMiddle = 0x110, 0x111, 0x112
	btnStylus, btnStylus2        = 0x14b, 0x14c
)

func (d *Desk) bindTablets(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "get_tablet_seat" {
			return
		}
		seat := r.Made(0)
		seat.Handle = func(*wire.Request) {}
		p := &d.pen
		p.seats = append(p.seats, seat)
		seat.Gone = func() { p.seats = without(p.seats, seat) }
		for _, t := range p.tablets {
			t.tell(seat)
		}
		for _, t := range p.tools {
			t.tell(seat)
		}
	}
}

func (t *knownTablet) tell(seat *wire.Object) {
	o := seat.Client.New("zwp_tablet_v2", seat.Version)
	o.Handle = func(*wire.Request) {}
	t.objects[seat] = o
	seat.Send("tablet_added", o)
	o.Send("name", t.Name)
	if t.Vendor != 0 || t.Product != 0 {
		o.Send("id", t.Vendor, t.Product)
	}
	o.Send("done")
}

func (t *knownTool) tell(seat *wire.Object) {
	o := seat.Client.New("zwp_tablet_tool_v2", seat.Version)
	o.Handle = func(*wire.Request) {} // set_cursor: the display keeps its own
	t.objects[seat] = o
	seat.Send("tool_added", o)
	o.Send("type", uint32(t.Type))
	o.Send("hardware_serial", uint32(t.Serial>>32), uint32(t.Serial))
	for _, c := range []struct {
		has bool
		is  uint32
	}{{t.Tilt, wayland.ZwpTabletToolV2CapabilityTilt}, {t.Pressure, wayland.ZwpTabletToolV2CapabilityPressure}, {t.Distance, wayland.ZwpTabletToolV2CapabilityDistance}} {
		if c.has {
			o.Send("capability", c.is)
		}
	}
	o.Send("done")
}

// seatOf is an app's tablet seat, or nil where it knows no tablets.
func (p *pens) seatOf(s *Surface) *wire.Object {
	if s == nil || !s.object.Alive() {
		return nil
	}
	for _, seat := range p.seats {
		if seat.Client == s.object.Client {
			return seat
		}
	}
	return nil
}

// Pen is a tablet's tool, at x, y on the screens.
func (d *Desk) Pen(e input.Event, x, y float64) {
	p := &d.pen
	if p.tablets == nil {
		p.tablets, p.tools = map[uintptr]*knownTablet{}, map[uintptr]*knownTool{}
	}
	t := p.tablets[e.Tablet.ID]
	if t == nil {
		t = &knownTablet{Tablet: e.Tablet, objects: map[*wire.Object]*wire.Object{}}
		p.tablets[e.Tablet.ID] = t
		for _, seat := range p.seats {
			t.tell(seat)
		}
	}
	tool := p.tools[e.Tool.ID]
	if tool == nil {
		tool = &knownTool{Tool: e.Tool, objects: map[*wire.Object]*wire.Object{}}
		p.tools[e.Tool.ID] = tool
		for _, seat := range p.seats {
			tool.tell(seat)
		}
	}
	p.tool, p.tablet, tool.tablet = tool, t, t.ID
	away := e.Pen == input.PenNear && !e.Pressed
	under := p.over
	if !p.down && !p.mouse {
		under = nil
		if !away && d.carry == nil && d.point.held == 0 && !d.dragging {
			under = d.find(round(x, y)).surface
		}
		if p.seatOf(under) == nil {
			under = nil
		}
		if under != p.over {
			d.penLeaves(e.Time)
			if under != nil {
				p.over = under
				n := d.Server.Serial()
				d.tellPen(func(o, seat *wire.Object) { o.Send("proximity_in", n, t.objects[seat], under.object) })
			}
		}
	}
	if p.over == nil {
		d.penAsMouse(e, x, y)
		return
	}
	d.showPointerAt(x, y)
	at, _ := d.position(p.over)
	d.tellPen(func(o, _ *wire.Object) {
		o.Send("motion", wayland.FixedFrom(x-float64(at.X)), wayland.FixedFrom(y-float64(at.Y)))
		if tool.Pressure {
			o.Send("pressure", uint32(e.Pressure*65535))
		}
		if tool.Distance {
			o.Send("distance", uint32(e.Distance*65535))
		}
		if tool.Tilt {
			o.Send("tilt", wayland.FixedFrom(e.TiltX), wayland.FixedFrom(e.TiltY))
		}
		switch {
		case e.Pen == input.PenTip && e.Pressed:
			o.Send("down", d.Server.Serial())
		case e.Pen == input.PenTip:
			o.Send("up")
		case e.Pen == input.PenButton:
			state := uint32(wayland.ZwpTabletToolV2ButtonStateReleased)
			if e.Pressed {
				state = wayland.ZwpTabletToolV2ButtonStatePressed
			}
			o.Send("button", d.Server.Serial(), e.Code, state)
		}
		o.Send("frame", e.Time)
	})
	if e.Pen == input.PenTip {
		p.down = e.Pressed
		if e.Pressed {
			d.raiseUnder(p.over)
		}
	}
	if away {
		d.penLeaves(e.Time)
	}
}

// penLeaves tells the app a pen was near that it is gone.
func (d *Desk) penLeaves(time uint32) {
	p := &d.pen
	if p.over != nil {
		d.tellPen(func(o, _ *wire.Object) {
			o.Send("proximity_out")
			o.Send("frame", time)
		})
	}
	p.over, p.down = nil, false
}

// tellPen tells the app the pen is near, through each of its seats' tool.
func (d *Desk) tellPen(fn func(o, seat *wire.Object)) {
	p := &d.pen
	if p.over == nil || !p.over.object.Alive() || p.tool == nil {
		return
	}
	for seat, o := range p.tool.objects {
		if seat.Client == p.over.object.Client && seat.Alive() {
			fn(o, seat)
		}
	}
}

// penAsMouse moves the pointer, and presses its buttons.
func (d *Desk) penAsMouse(e input.Event, x, y float64) {
	d.Point(e.Time, x, y)
	switch {
	case e.Pen == input.PenTip:
		if e.Pressed != d.pen.mouse {
			d.pen.mouse = e.Pressed
			d.Button(e.Time, btnLeft, e.Pressed)
		}
	case e.Pen == input.PenButton && (e.Code == btnStylus || e.Code == btnStylus2):
		code := uint32(btnRight)
		if e.Code == btnStylus2 {
			code = btnMiddle
		}
		d.Button(e.Time, code, e.Pressed)
	case e.Pen == input.PenNear && !e.Pressed && d.pen.mouse: // lifted away with the tip down
		d.pen.mouse = false
		d.Button(e.Time, btnLeft, false)
	}
}

// showPointerAt draws the pointer where a pen is, without telling the apps.
func (d *Desk) showPointerAt(x, y float64) {
	p := &d.point
	x, y, _ = d.nearest(x, y)
	if x == p.x && y == p.y {
		return
	}
	d.damagePointer()
	p.x, p.y = x, y
	d.damagePointer()
	p.moved = true
}

// raiseUnder brings the window a pen touched to the front, as a click does.
func (d *Desk) raiseUnder(s *Surface) {
	top, _ := s.top()
	sh, ok := top.role.(*shell)
	if !ok || sh.window == nil || sh.window.active {
		return
	}
	if d.Report != nil {
		d.begin(sh.window, "window", 0, false) // the logic decides
	} else {
		d.Activate(sh.window)
	}
}

// Unplugged is a device gone. A tablet's tools go with it, unless used on another since.
func (d *Desk) Unplugged(id uintptr) {
	p := &d.pen
	t := p.tablets[id]
	if t == nil {
		return
	}
	if p.tablet == t {
		d.penLeaves(0)
		p.tool, p.tablet = nil, nil
	}
	for key, tool := range p.tools {
		if tool.tablet == id {
			for _, o := range tool.objects {
				if o.Alive() {
					o.Send("removed")
				}
			}
			delete(p.tools, key)
		}
	}
	for _, o := range t.objects {
		if o.Alive() {
			o.Send("removed")
		}
	}
	delete(p.tablets, id)
}
