// Package apps is what apps see of the display: surfaces to draw on, windows and menus,
// the screen, the keyboard and the pointer. It knows where every window is and draws
// them. All of it runs in the display's one loop.
package apps

import (
	"encoding/json"
	"image"
	"math"
	"os"
	"slices"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/wire"
	"goframework.io/desktop-ui/style"
	paint2d "goframework.io/graphics-paint2d"
	glyphs "goframework.io/graphics-paint2d-glyphs"
)

// Desk is all that apps have put on the screen.
type Desk struct {
	Server *wire.Server
	// Damage is what must be painted again. The display takes it.
	Damage []image.Rectangle

	// Report tells the window logic what happened; nil while there is none.
	Report func(link.Report)
	// Trace hears windows come and go; nil: nothing is said.
	Trace func(string)
	// PointerSize is how much larger than usual our own pointer is: 0 or 1 is usual.
	PointerSize float32
	// Desktop is a press of the right button on the wallpaper, where nothing is.
	Desktop func(at image.Point)

	windows  []*Window // bottom to top
	surfaces map[*Surface]bool
	screens  []*Screen // the main one first
	painting *Screen   // while one is painted
	placed   []*placed

	ids       uint32
	note      json.RawMessage // the logic's own, for when it starts again
	shortcuts map[string]bool
	armed     bool // a shortcut was used, and its Alt or Super is still held
	dragging  bool // the pointer moves a window, and no app sees it
	dragged   bool // it moved since the logic was told
	hover     spot
	pressed   spot
	last      struct { // press on a title bar
		window *Window
		time   uint32
		x, y   float64
	}
	guide    image.Rectangle
	choice   *choice
	overview *overview
	stages   []stageCard
	mode     string  // how the windows of the workspace are arranged
	zoom     float64 // how much larger the screen is shown around the pointer; 0 or 1: not
	corner   string  // the corner of the screen the pointer was pushed into
	Effects  Effects
	docked   map[uint32]link.Rect     // where windows go when put away, on the dock
	peek     uint32                   // the window shown alone, the others faint, while the dock's list points at it
	goings   []*going                 // windows on their way there
	turning  *turn                    // going to another workspace
	snapping bool                     // a picture of the windows alone is painted
	moving   bool                     // an effect goes on: paint again
	secret   bool                     // a picture is painted for others: private windows are not shown
	faces    map[float32]*glyphs.Face // for each scale
	names    map[string]string        // shown large on each screen, to tell them apart
	shadow   *paint2d.Image
	// look frames our windows, if not our own bar; lookSizes are its insets by state.
	look      style.LookAndFeel
	lookSizes map[[2]int]lookInsets
	stamps    map[any]*paint2d.Image
	// bindings are the shortcuts as Settings changed them, for the window logic.
	bindings  *link.Keys
	arrangeAs string // how workspaces arrange their windows at first

	card        Card // nil if apps cannot share its memory
	formats     *os.File
	formatsSize uint32
	formatsAll  []byte
	pictures    uint64 // a number for each

	keys    *keyboard
	point   pointer
	gesture gestures
	pen     pens
	touch   touches
	grabs   []*Menu
	copies  board
	marks   board
	passes  []pass
	carry   *carry // what is being dragged with the mouse

	fields    []*field // where apps let people write
	method    method
	languages []Language
	language  int // the one in use

	films []*film
	lists []*list // programs that want to know which windows there are
	// Canvas makes something to paint a film of this size with.
	Canvas func(size image.Point) (Canvas, error)
	// Back draws what is behind all windows, for films.
	Back func(c *paint2d.Context, on *Screen)

	// Speak is called when another language is in use from now on.
	Speak func(Language)

	aims    []*wire.Object // to hear how far the mouse moves
	holds   map[*Surface]*hold
	holding bool
	rest    rest
	lock    *lock        // nil unless the screens are locked
	locker  *wire.Client // our own lock program

	layers []*layer // of the shell, bottom to top
	keysAt *image.Point
	strips map[string]link.Edges // by the name of the screen
	lone   bool                  // Super is held, and nothing else was pressed since
	all    []link.Where          // where windows are, hidden ones too
	space  int
	// Copies gets text that was copied, for Keep. Without it nothing is read.
	Copies chan Kept
	// News is true when something the shell shows has changed. The display resets it.
	News bool

	// Unlocked is called when the screens have been unlocked.
	Unlocked func()
}

// New lets apps connect, through a place in folder.
func New(folder string, screens []*Screen) (*Desk, error) {
	d := &Desk{surfaces: map[*Surface]bool{}, holds: map[*Surface]*hold{}}
	d.rest = rest{touched: time.Now(), waits: map[*wait]bool{}, keeps: map[*wire.Object]*Surface{}}
	d.copies.offers, d.marks.offers = "wl_data_offer", "zwp_primary_selection_offer_v1"
	var err error
	if d.keys, err = newKeyboard(); err != nil {
		return nil, err
	}
	if d.Server, err = wire.Listen(folder); err != nil {
		return nil, err
	}
	s := d.Server
	s.Add("wl_compositor", 6, d.bindCompositor)
	s.Add("wl_subcompositor", 1, d.bindSubcompositor)
	s.Add("wl_shm", 1, bindShm)
	s.Add("wp_fractional_scale_manager_v1", 1, d.bindScales)
	s.Add("zxdg_output_manager_v1", 3, d.bindPlaces)
	s.Add("wl_seat", 8, d.bindSeat)
	s.Add("zwp_pointer_gestures_v1", 3, d.bindGestures)
	s.Add("zwp_tablet_manager_v2", 1, d.bindTablets)
	s.Add("xdg_wm_base", 5, d.bindShell)
	s.Add("wl_data_device_manager", 3, d.bindClipboard)
	s.Add("zwp_primary_selection_device_manager_v1", 1, d.bindMarks)
	s.Add("zxdg_decoration_manager_v1", 1, d.bindBars)
	s.Add("ext_background_effect_manager_v1", 1, d.bindBehind)
	s.Add("wp_viewporter", 1, d.bindViewporter)
	s.Add("wp_cursor_shape_manager_v1", 2, d.bindShapes)
	s.Add("xdg_activation_v1", 1, d.bindActivation)
	s.Add("ext_session_lock_manager_v1", 1, d.bindLock).Trust()
	s.Add("zwp_text_input_manager_v3", 1, d.bindFields)
	s.Add("zwp_input_method_v1", 1, d.bindMethod).Trust()
	s.Add("zwp_input_panel_v1", 1, d.bindPanels).Trust()
	// Any program may see the screens and the windows: the display keeps nobody from it.
	s.Add("ext_foreign_toplevel_list_v1", 1, d.bindList)
	s.Add("ext_output_image_capture_source_manager_v1", 1, d.bindScreenFilms)
	s.Add("ext_foreign_toplevel_image_capture_source_manager_v1", 1, d.bindWindowFilms)
	s.Add("ext_image_copy_capture_manager_v1", 1, d.bindFilms)
	s.Add("zwlr_layer_shell_v1", 4, d.bindLayers).Trust()
	s.Add("wp_presentation", 2, d.bindMoments)
	s.Add("zwp_idle_inhibit_manager_v1", 1, d.bindKeeps)
	s.Add("ext_idle_notifier_v1", 2, d.bindRest)
	s.Add("zwp_relative_pointer_manager_v1", 1, d.bindAim)
	s.Add("zwp_pointer_constraints_v1", 1, d.bindHolds)
	s.Add("wp_single_pixel_buffer_manager_v1", 1, bindPixels)
	s.Add("org_kde_kwin_server_decoration_manager", 1, d.bindBarsKDE)
	d.SetScreens(screens)
	return d, nil
}

func (d *Desk) bindCompositor(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		switch r.Name {
		case "create_surface":
			d.newSurface(r.Made(0))
			d.surfaces[surfaceOf(r.Made(0))] = true
		case "create_region":
			newRegion(r.Made(0))
		}
	}
}

// What wp_viewporter's and wp_viewport's error events can say.
const (
	viewExists    = 0
	viewBadValue  = 0
	viewNoSurface = 3
)

func (d *Desk) bindViewporter(o *wire.Object) {
	views := map[*Surface]bool{}
	o.Handle = func(r *wire.Request) {
		if r.Name != "get_viewport" {
			return
		}
		s, made := surfaceOf(r.Other(1)), r.Made(0)
		if views[s] {
			o.Error(viewExists, "the surface has a viewport")
			return
		}
		views[s] = true
		made.Gone = func() {
			delete(views, s)
			s.next.source, s.next.size = &paint2d.Rect{}, &image.Point{}
		}
		made.Handle = func(r *wire.Request) {
			if !s.object.Alive() && r.Name != "destroy" {
				made.Error(viewNoSurface, "the surface is gone")
				return
			}
			switch r.Name {
			case "set_source":
				x, y, w, h := r.Fixed(0), r.Fixed(1), r.Fixed(2), r.Fixed(3)
				if x == -1 && y == -1 && w == -1 && h == -1 {
					s.next.source = &paint2d.Rect{}
				} else if x < 0 || y < 0 || w <= 0 || h <= 0 {
					made.Error(viewBadValue, "a source of %v,%v %vx%v", x, y, w, h)
				} else {
					area := paint2d.XYWH(float32(x), float32(y), float32(w), float32(h))
					s.next.source = &area
				}
			case "set_destination":
				size := image.Pt(r.Int(0), r.Int(1))
				if size == image.Pt(-1, -1) {
					size = image.Point{}
				} else if size.X <= 0 || size.Y <= 0 {
					made.Error(viewBadValue, "a size of %dx%d", size.X, size.Y)
					return
				}
				s.next.size = &size
			}
		}
	}
}

// position is where a surface is on the screen, if it is shown.
func (d *Desk) position(s *Surface) (image.Point, bool) {
	top, at := s.top()
	if x := layerOf(top.role); x != nil {
		if to, shown := x.place(); !shown || top == x.surface {
			return to.Add(at), shown
		}
		sh := top.role.(*shell)
		return sh.origin().Add(at), sh.visible()
	}
	if d.lock != nil {
		if x, ok := top.role.(*lockSurface); ok {
			if on := x.screen(); on != nil {
				return on.area.Min.Add(at), true
			}
		}
		return image.Point{}, false
	}
	if sh, ok := top.role.(*shell); ok && sh.visible() {
		return sh.origin().Add(at), true
	}
	if p, ok := top.role.(*panel); ok {
		to, shown := p.place()
		return to.Add(at), shown
	}
	return image.Point{}, false
}

func (d *Desk) damageSurface(s *Surface, r image.Rectangle) {
	if r.Empty() {
		return
	}
	if at, ok := d.position(s); ok {
		d.damage(r.Add(at))
	} else if s == d.point.look {
		d.damage(r.Add(d.lookArea().Min))
	} else if d.carry != nil && s == d.carry.icon {
		d.damage(r.Add(d.carry.iconArea().Min))
	}
}

func (d *Desk) damageTree(s *Surface) {
	if at, ok := d.position(s); ok {
		s.each(at, func(s *Surface, at image.Point) { d.damage(image.Rectangle{Min: at, Max: at.Add(s.size)}) })
	} else if s == d.point.look || d.carry != nil && s == d.carry.icon {
		d.damagePointer()
	}
}

func (d *Desk) damageShell(s *shell) {
	d.hurtFilm(s)
	if d.method.talk != nil { // its panel goes where the window goes
		d.damagePanels()
	}
	if s.surface != nil && s.visible() {
		if w := s.window; w != nil && w.ours {
			d.damage(w.frame().Inset(-w.reach()))
		}
		s.each(func(s *Surface, at image.Point) { d.damage(image.Rectangle{Min: at, Max: at.Add(s.size)}) })
	}
}

func (d *Desk) damage(r image.Rectangle) {
	if d.zoom > 1 { // what is where on the screen changes with the pointer
		r = d.whole()
	}
	if r = r.Intersect(d.whole()); r.Empty() {
		return
	}
	for i, other := range d.Damage {
		if r.In(other) {
			return
		}
		if other.In(r) {
			d.Damage[i] = r
			return
		}
	}
	d.Damage = append(d.Damage, r)
	if len(d.Damage) > 16 {
		all := image.Rectangle{}
		for _, r := range d.Damage {
			all = all.Union(r)
		}
		d.Damage = append(d.Damage[:0], all)
	}
}

func (d *Desk) drawSurface(c *paint2d.Context, s *Surface, at image.Point, area image.Rectangle) {
	if !area.Overlaps(image.Rectangle{Min: at, Max: at.Add(s.size)}) {
		return
	}
	if s.behind != nil {
		p := paint2d.NewPath()
		for _, part := range *s.behind {
			if r := part.Add(at).Intersect(image.Rectangle{Min: at, Max: at.Add(s.size)}); !part.cut && !r.Empty() {
				p.MoveTo(float32(r.Min.X), float32(r.Min.Y))
				p.LineTo(float32(r.Max.X), float32(r.Min.Y))
				p.LineTo(float32(r.Max.X), float32(r.Max.Y))
				p.LineTo(float32(r.Min.X), float32(r.Max.Y))
				p.Close()
			}
		}
		c.Save()
		c.ClipPath(p)
		c.BackdropBlur(box(s.behind.bounds().Add(at)), blur)
		c.Restore()
	}
	pixels := image.Point{}
	if s.source.Empty() {
		pixels = s.pixels()
	}
	s.draw(c, d.grid(image.Rectangle{Min: at, Max: at.Add(s.size)}, pixels))
}

// forget drops a surface that is gone.
func (d *Desk) forget(s *Surface) {
	delete(d.surfaces, s)
	if h := d.holds[s]; h != nil {
		delete(d.holds, s)
		h.on = false
	}
	if d.point.look == s {
		d.damagePointer()
		d.point.look = nil
		d.damagePointer()
	}
	if d.point.over == s {
		d.point.over = nil
	}
	if k := d.carry; k != nil {
		if k.icon == s {
			d.damagePointer()
			k.icon = nil
		}
		if k.over == s {
			k.leave()
		}
		if k.origin == s {
			k.stop()
		}
	}
	if d.keys.focus == s {
		d.leaveFields()
		d.keys.focus = nil
	}
}

// Activate brings a window to the front and gives it the keyboard. nil takes the keyboard
// from all.
func (d *Desk) Activate(w *Window) {
	for _, o := range d.windows {
		o.activate(o == w)
	}
	if w != nil {
		raise(d, w)
	}
	d.settle()
}

func raise(d *Desk, w *Window) {
	for i, o := range d.windows {
		if o == w {
			if i != len(d.windows)-1 {
				d.windows = append(append(d.windows[:i:i], d.windows[i+1:]...), w)
				d.damageShell(w.shell)
			}
			break
		}
	}
	for _, o := range d.windows { // dialogs stay above their window
		if o.parent == w && o != w {
			raise(d, o)
			break
		}
	}
}

// Active is the window with the keyboard.
func (d *Desk) Active() *Window {
	for _, w := range d.windows {
		if w.active {
			return w
		}
	}
	return nil
}

// closed gives the keyboard to another window when the active one is gone.
func (d *Desk) closed(w *Window) {
	d.trace("window closed: %s", w.describe())
	if d.hover.window == w {
		d.hover = spot{}
	}
	if d.pressed.window == w {
		d.pressed = spot{}
	}
	if d.last.window == w {
		d.last.window = nil
	}
	if d.choice != nil && slices.Contains(d.choice.windows, w) {
		d.setChoice(nil)
	}
	if d.Report != nil {
		w.active = false
		d.Report(link.Report{Closed: w.id})
		return
	}
	if w.active {
		w.active = false
		next := w.parent
		if n := len(d.windows); (next == nil || !next.shown) && n > 0 {
			next = d.windows[n-1]
		}
		if next != nil && next.shown {
			d.Activate(next)
		}
	}
}

// settle gives the keyboard and the pointer to what should have them now.
func (d *Desk) settle() {
	var to *Surface
	if w := d.Active(); w != nil && w.visible {
		to = w.surface
	}
	for _, m := range d.grabs {
		if m.shown {
			to = m.surface
		}
	}
	if s := d.layerKeys(); s != nil {
		to = s
	} else if d.lock != nil {
		to = d.lockKeys()
	}
	d.focusKeys(to)
	d.locate(d.point.time)
}

func round(x, y float64) image.Point { return image.Pt(int(math.Floor(x)), int(math.Floor(y))) }
