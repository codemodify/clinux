package apps

import (
	"image"
	"os"
	"slices"

	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/wire"
	wayland "goframework.io/system-wayland"
)

// layer is a surface of the shell: the panel, the launcher, a notification. It says itself
// where on the screen it belongs, is above all windows, and has no title bar. Only programs
// that the display has started can have one, so that no app can pass for the system.
type layer struct {
	desk    *Desk
	surface *Surface
	object  *wire.Object
	output  *wire.Object // of the app's choice, or nil
	on      string       // the name of the screen it is on
	host    *shell       // has its menus
	level   uint32       // the layer it asked for: background and bottom are below the windows

	next, is layerPlace
	last     image.Point // the size it was told
	asked    bool
	answered bool
	serials  []uint32
}

type layerPlace struct {
	size   image.Point
	anchor uint32
	margin [4]int // top, right, bottom, left
	keys   uint32
}

const layersAll = wayland.ZwlrLayerSurfaceV1AnchorTop | wayland.ZwlrLayerSurfaceV1AnchorBottom | wayland.ZwlrLayerSurfaceV1AnchorLeft | wayland.ZwlrLayerSurfaceV1AnchorRight

func (d *Desk) bindLayers(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name != "get_layer_surface" {
			return
		}
		made, s := r.Made(0), surfaceOf(r.Other(1))
		if s.kind != "" && s.kind != "layer" || s.role != nil || s.parent != nil {
			o.Error(wayland.ZwlrLayerShellV1ErrorRole, "the surface has another use")
			return
		}
		if s.drawn() {
			o.Error(2, "the surface has a picture already") // already_constructed
			return
		}
		x := &layer{desk: d, surface: s, object: made, output: r.Other(2), on: d.used().Name, level: min(r.Uint(3), wayland.ZwlrLayerShellV1LayerOverlay)}
		for _, on := range d.screens {
			if x.output != nil && slices.Contains(on.outputs, x.output) {
				x.on = on.Name
			}
		}
		x.host = &shell{desk: d, surface: s, layer: x}
		s.kind, s.role = "layer", x
		d.layers = append(d.layers, x)
		made.Handle = x.request
		made.Gone = x.gone
	}
}

func (x *layer) request(r *wire.Request) {
	n := &x.next
	switch r.Name {
	case "set_size":
		n.size = image.Pt(int(min(r.Uint(0), 1<<15)), int(min(r.Uint(1), 1<<15)))
	case "set_anchor":
		if r.Uint(0)&^layersAll != 0 {
			x.object.Error(wayland.ZwlrLayerSurfaceV1ErrorInvalidAnchor, "there are four edges")
			return
		}
		n.anchor = r.Uint(0)
	case "set_margin":
		n.margin = [4]int{r.Int(0), r.Int(1), r.Int(2), r.Int(3)}
	case "set_layer":
		if r.Uint(0) > wayland.ZwlrLayerShellV1LayerOverlay {
			x.object.Error(wayland.ZwlrLayerShellV1ErrorInvalidLayer, "there are four layers")
			return
		}
		if x.level != r.Uint(0) {
			x.level = r.Uint(0)
			x.desk.damageTree(x.surface)
		}
	case "set_keyboard_interactivity":
		n.keys = r.Uint(0)
	case "get_popup":
		if m, ok := r.Other(0).Data.(*Menu); ok && !m.asked {
			m.parent = x.host
			x.host.menus = append(x.host.menus, m)
			m.put()
		}
	case "ack_configure":
		i := slices.Index(x.serials, r.Uint(0))
		if i < 0 {
			x.object.Error(wayland.ZwlrLayerSurfaceV1ErrorInvalidSurfaceState, "no size was given with number %d", r.Uint(0))
			return
		}
		x.serials, x.answered = x.serials[i+1:], true
	}
}

func (x *layer) gone() {
	d := x.desk
	for len(x.host.menus) > 0 {
		x.host.menus[len(x.host.menus)-1].dismiss()
	}
	if x.surface.role == role(x) {
		d.damageTree(x.surface)
		x.surface.role = nil
	}
	d.layers = slices.DeleteFunc(d.layers, func(o *layer) bool { return o == x })
	d.settle()
}

func (x *layer) screen() *Screen {
	for _, s := range x.desk.screens {
		if s.Name == x.on {
			return s
		}
	}
	return nil
}

// area is where it is on the screen, given its size.
func (x *layer) area(size image.Point) image.Rectangle {
	s := x.screen()
	if s == nil {
		return image.Rectangle{}
	}
	a, m := s.area, x.is.margin
	along := func(from, to, size int, low, high bool, before, after int) int {
		switch {
		case low && !high:
			return from + before
		case high && !low:
			return to - size - after
		}
		return from + (to-from-size)/2
	}
	has := func(edge uint32) bool { return x.is.anchor&edge != 0 }
	at := image.Pt(
		along(a.Min.X, a.Max.X, size.X, has(wayland.ZwlrLayerSurfaceV1AnchorLeft), has(wayland.ZwlrLayerSurfaceV1AnchorRight), m[3], m[1]),
		along(a.Min.Y, a.Max.Y, size.Y, has(wayland.ZwlrLayerSurfaceV1AnchorTop), has(wayland.ZwlrLayerSurfaceV1AnchorBottom), m[0], m[2]))
	return image.Rectangle{Min: at, Max: at.Add(size)}
}

// configure tells the size. Where the app has asked for none it is that of the screen.
func (x *layer) configure() {
	size := x.is.size
	if s := x.screen(); s != nil {
		if size.X == 0 {
			size.X = max(s.area.Dx()-x.is.margin[1]-x.is.margin[3], 1)
		}
		if size.Y == 0 {
			size.Y = max(s.area.Dy()-x.is.margin[0]-x.is.margin[2], 1)
		}
	}
	if x.asked && size == x.last {
		return
	}
	x.asked, x.last = true, size
	n := x.desk.Server.Serial()
	x.serials = append(x.serials, n)
	x.object.Send("configure", n, uint32(size.X), uint32(size.Y))
}

func (x *layer) before(c *change) bool {
	if c.attached && c.buffer != nil && !x.answered {
		x.object.Error(wayland.ZwlrLayerSurfaceV1ErrorInvalidSurfaceState, "a picture before a size was given and answered")
		return false
	}
	return true
}

func (x *layer) after(c *change) {
	d := x.desk
	if x.is != x.next {
		d.damageTree(x.surface)
		x.is = x.next
		d.damageTree(x.surface)
	}
	if !x.surface.drawn() && x.answered { // taken away; it may come back
		x.asked, x.answered, x.serials = false, false, nil
	} else {
		x.configure()
	}
	d.rescreen()
	d.settle()
}

// strip says whether it is the panel or the dock, which have room at an edge that
// windows leave free.
func (x *layer) strip() bool {
	s := x.screen()
	return s != nil && s.edges.Holds(s.area, x.area(x.surface.size))
}

// place is where its corner is, if it is on the screen.
func (x *layer) place() (image.Point, bool) {
	s := x.screen()
	if s == nil || !x.surface.drawn() || (x.desk.lock != nil) != x.lock() {
		return image.Point{}, false
	}
	if x.desk.lock == nil && x.strip() && x.desk.filled(s) {
		return image.Point{}, false // under a window that fills the screen
	}
	return x.area(x.surface.size).Min, true
}

// lock says whether it belongs to the lock screen.
func (x *layer) lock() bool {
	return x.desk.locker != nil && x.object.Client == x.desk.locker
}

// filled says whether the uppermost window on a screen fills it.
func (d *Desk) filled(s *Screen) bool {
	for _, w := range slices.Backward(d.windows) {
		if w.visible && w.frame().Overlaps(s.area) {
			return w.fullscreen
		}
	}
	return false
}

// below says the layer is under the windows: the desktop's own, on the wallpaper.
func (x *layer) below() bool { return x.level < wayland.ZwlrLayerShellV1LayerTop }

// eachLayer goes through the layers above the windows, from the bottom.
func (d *Desk) eachLayer(fn func(s *Surface, at image.Point)) { d.layersOf(false, fn) }

// eachBelow goes through the layers under the windows, from the bottom.
func (d *Desk) eachBelow(fn func(s *Surface, at image.Point)) { d.layersOf(true, fn) }

func (d *Desk) layersOf(below bool, fn func(s *Surface, at image.Point)) {
	for _, x := range d.layers {
		if x.below() != below {
			continue
		}
		if _, ok := x.place(); ok {
			x.host.each(fn)
		}
	}
}

// layerOf is the layer that a surface with this role is on, or nil.
func layerOf(r role) *layer {
	switch r := r.(type) {
	case *layer:
		return r
	case *shell:
		for r.menu != nil && r.menu.parent != nil {
			r = r.menu.parent
		}
		return r.layer
	}
	return nil
}

func (d *Desk) layerAt(p image.Point) *Surface { return d.layerOf(false, p) }

// belowAt is what a layer under the windows has at a point, or nil.
func (d *Desk) belowAt(p image.Point) *Surface { return d.layerOf(true, p) }

func (d *Desk) layerOf(below bool, p image.Point) *Surface {
	for _, x := range slices.Backward(d.layers) {
		if x.below() != below {
			continue
		}
		if _, ok := x.place(); ok {
			if s, _ := x.host.at(p); s != nil {
				return s
			}
		}
	}
	return nil
}

// layerKeys is the surface of the shell that has the keyboard, or nil.
func (d *Desk) layerKeys() *Surface {
	for _, x := range slices.Backward(d.layers) {
		at, ok := x.place()
		if !ok || x.is.keys == 0 {
			continue
		}
		if x.lock() || d.keysAt != nil && d.keysAt.In(image.Rectangle{Min: at, Max: at.Add(x.surface.size)}) {
			return x.surface
		}
	}
	return nil
}

// KeysAt gives the keyboard to what the shell has at a point, now or soon. nil gives it
// back to the windows.
func (d *Desk) KeysAt(p *image.Point) {
	d.keysAt = p
	d.settle()
}

// work is the part of a screen that windows can have.
func (s *Screen) work() image.Rectangle {
	return s.edges.Inside(s.area)
}

// SetStrips says how much room at the edges of each screen is the panel's and the dock's.
func (d *Desk) SetStrips(edges map[string]link.Edges) {
	d.strips = edges
	changed := false
	for _, s := range d.screens {
		if e := edges[s.Name].Fit(s.area.Size()); e != s.edges {
			s.edges, changed = e, true
		}
	}
	if changed && d.Report != nil {
		d.Report(link.Report{Screens: d.about()})
	}
}

// Trusted connects a program of our own, and says which client it is.
func (d *Desk) Trusted(locks bool) (*os.File, error) {
	f, c, err := d.Server.OpenAs()
	if err == nil && locks {
		d.locker = c
	}
	return f, err
}

// Unlock opens the screens. The caller has made sure who is there.
func (d *Desk) Unlock() {
	if d.lock != nil {
		d.unlock()
	}
}
