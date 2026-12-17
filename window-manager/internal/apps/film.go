package apps

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	"log"
	"math"
	"runtime/debug"
	"slices"
	"syscall"
	"time"

	"github.com/codemodify/codalinux/window-manager/internal/protocols"
	"github.com/codemodify/codalinux/window-manager/internal/wire"
	paint2d "goframework.io/graphics-paint2d"
	wayland "goframework.io/system-wayland"
)

// Any program can film a screen, or one window alone: the display keeps nobody from it.
// The portal does so for apps that share their screen in a call, and picks what they see.

// Canvas paints the pictures of one film. It keeps the last one.
type Canvas interface {
	// Paint has the areas that changed drawn anew, and gives the whole picture.
	Paint(areas []image.Rectangle, draw func(c *paint2d.Context, area image.Rectangle)) (*paint2d.Image, error)
	Close()
}

// filmed is what a film is of: a screen or a window.
type filmed struct {
	output *wire.Object
	screen string // a screen by its name, for a stream
	window *Window
	gone   bool
}

// Stream takes the pictures of a film that no program asks for one by one: a PipeWire
// source, which apps read when they share the screen.
type Stream interface {
	Wants() bool                     // a picture would be read now
	Put(pix []byte, stride int) bool // a picture, red first, 4 bytes a pixel
	Resize(width, height int) error
}

// Streamed is a film made for a stream.
type Streamed struct{ f *film }

// film is one that is being made: ext_image_copy_capture_session_v1.
type film struct {
	desk    *Desk
	object  *wire.Object
	of      *filmed
	pointer bool
	size    image.Point // that the program knows
	canvas  Canvas
	damage  []image.Rectangle // since the last picture, in pixels
	frame   *frame
	last    int64 // when the last picture was made
	ended   bool
	stream  Stream
	over    func() // the stream is told that what it shows is gone
	wanted  bool
}

// Programs get no more pictures than this, in millionths of a second from one to the next.
const filmPace = 15000

// frame is a picture the program has asked for.
type frame struct {
	object *wire.Object
	film   *film
	buffer *buffer
	areas  []image.Rectangle // what else is out of date in the buffer
	asked  bool
	done   bool
}

func (d *Desk) bindScreenFilms(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name == "create_source" {
			r.Made(0).Data = &filmed{output: r.Other(1)}
		}
	}
}

func (d *Desk) bindWindowFilms(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name == "create_source" {
			w, _ := r.Other(1).Data.(*Window)
			r.Made(0).Data = &filmed{window: w, gone: w == nil}
		}
	}
}

func (d *Desk) bindFilms(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		switch r.Name {
		case "create_session":
			if r.Uint(2)&^protocols.ExtImageCopyCaptureManagerV1OptionsPaintCursors != 0 {
				o.Error(protocols.ExtImageCopyCaptureManagerV1ErrorInvalidOption, "option %#x is not known", r.Uint(2))
				return
			}
			f := &film{desk: d, object: r.Made(0), pointer: r.Uint(2) != 0}
			f.of, _ = r.Other(1).Data.(*filmed)
			d.films = append(d.films, f)
			f.object.Handle = f.request
			f.object.Gone = func() {
				d.films = slices.DeleteFunc(d.films, func(o *film) bool { return o == f })
				if f.canvas != nil {
					f.canvas.Close()
				}
			}
			f.look()
		case "create_pointer_cursor_session": // the pointer is in the picture or nowhere
			r.Made(0).Handle = func(r *wire.Request) {
				if r.Name == "get_capture_session" {
					made := r.Made(0)
					made.Handle = func(r *wire.Request) {
						if r.Name == "create_frame" {
							failing(r.Made(0))
						}
					}
					made.Send("stopped")
				}
			}
		}
	}
}

// failing is a frame that will not be filled.
func failing(o *wire.Object) {
	o.Handle = func(r *wire.Request) {
		if r.Name == "capture" {
			o.Send("failed", uint32(protocols.ExtImageCopyCaptureFrameV1FailureReasonStopped))
		}
	}
}

func (f *film) request(r *wire.Request) {
	if r.Name != "create_frame" {
		return
	}
	made := r.Made(0)
	if f.ended {
		failing(made)
		return
	}
	// One at a time is the rule, but the portal forgets the frame it waits for when the
	// app that watches pauses, and asks for another. It takes whatever comes for the new
	// one, so the old one is never answered.
	s := &frame{object: made, film: f}
	f.frame = s
	made.Gone = func() {
		if f.frame == s {
			f.frame = nil
		}
	}
	made.Handle = s.request
}

func (s *frame) request(r *wire.Request) {
	if r.Name == "destroy" {
		return
	}
	if s.asked {
		s.object.Error(protocols.ExtImageCopyCaptureFrameV1ErrorAlreadyCaptured, "the picture was asked for already")
		return
	}
	switch r.Name {
	case "attach_buffer":
		s.buffer, _ = r.Other(0).Data.(*buffer)
	case "damage_buffer":
		if r.Int(0) < 0 || r.Int(1) < 0 || r.Int(2) <= 0 || r.Int(3) <= 0 {
			s.object.Error(protocols.ExtImageCopyCaptureFrameV1ErrorInvalidBufferDamage, "an area of %dx%d at %d,%d", r.Int(2), r.Int(3), r.Int(0), r.Int(1))
			return
		}
		s.areas = append(s.areas, rect(r, 0))
	case "capture":
		if s.buffer == nil {
			s.object.Error(protocols.ExtImageCopyCaptureFrameV1ErrorNoBuffer, "there is no memory for the picture")
			return
		}
		s.asked = true
	}
}

func (s *frame) fail(reason uint32) {
	s.done = true
	s.object.Send("failed", reason)
}

// view is the film's own screen: what it shows, upright and by itself.
func (f *film) view() (*Screen, bool) {
	if f.of == nil || f.of.gone {
		return nil, false
	}
	if w := f.of.window; w != nil {
		if w.surface == nil || !w.shown || !slices.Contains(f.desk.windows, w) {
			return nil, false
		}
		on := f.desk.home(w.surface)
		if on == nil {
			return nil, false
		}
		v := &Screen{Name: on.Name, Scale: on.Scale, area: w.frame()}
		v.Pixels = image.Pt(int(math.Ceil(float64(v.area.Dx())*v.Scale)), int(math.Ceil(float64(v.area.Dy())*v.Scale)))
		return v, !v.area.Empty()
	}
	for _, s := range f.desk.screens {
		if f.of.screen != "" && s.Name == f.of.screen || f.of.output != nil && slices.Contains(s.outputs, f.of.output) {
			return s.upright(), true
		}
	}
	return nil, false
}

// StreamSize is the size of the pictures of a window, or of a screen by its name.
func (d *Desk) StreamSize(window uint32, screen string) (image.Point, bool) {
	f := &film{desk: d, of: d.filmedFor(window, screen)}
	v, ok := f.view()
	if !ok {
		return image.Point{}, false
	}
	return v.Pixels, true
}

func (d *Desk) filmedFor(window uint32, screen string) *filmed {
	if window != 0 {
		w := d.window(window)
		return &filmed{window: w, gone: w == nil}
	}
	return &filmed{screen: screen}
}

// StreamFilm films a window, or a screen by its name, for a stream. over is called once
// what is filmed is gone.
func (d *Desk) StreamFilm(window uint32, screen string, pointer bool, s Stream, over func()) *Streamed {
	f := &film{desk: d, of: d.filmedFor(window, screen), pointer: pointer, stream: s, over: over}
	d.films = append(d.films, f)
	f.look()
	return &Streamed{f}
}

// Stop ends the film.
func (s *Streamed) Stop() {
	f := s.f
	d := f.desk
	d.films = slices.DeleteFunc(d.films, func(o *film) bool { return o == f })
	if f.canvas != nil {
		f.canvas.Close()
		f.canvas = nil
	}
	f.ended = true
}

// look tells the program the size of the pictures, or that there will be no more.
func (f *film) look() (*Screen, bool) {
	v, ok := f.view()
	if f.ended {
		return v, false
	}
	if !ok {
		f.ended = true
		if f.stream != nil {
			if f.over != nil {
				f.over()
			}
			return nil, false
		}
		if f.frame != nil && f.frame.asked && !f.frame.done {
			f.frame.fail(protocols.ExtImageCopyCaptureFrameV1FailureReasonStopped)
		}
		f.object.Send("stopped")
		return nil, false
	}
	if v.Pixels != f.size {
		f.size = v.Pixels
		f.damage = []image.Rectangle{{Max: f.size}}
		if f.canvas != nil {
			f.canvas.Close()
			f.canvas = nil
		}
		if f.stream != nil {
			if err := f.stream.Resize(f.size.X, f.size.Y); err != nil {
				log.Printf("film %s: %v", v.Name, err)
			}
			return v, true
		}
		f.object.Send("buffer_size", uint32(f.size.X), uint32(f.size.Y))
		// The display's own order first: those pictures need no swap.
		f.object.Send("shm_format", uint32(wayland.WlShmFormatXbgr8888))
		f.object.Send("shm_format", uint32(wayland.WlShmFormatAbgr8888))
		f.object.Send("shm_format", uint32(wayland.WlShmFormatXrgb8888))
		f.object.Send("shm_format", uint32(wayland.WlShmFormatArgb8888))
		f.object.Send("done")
	}
	return v, true
}

// hurtFilms notes what has changed on the screens.
func (d *Desk) hurtFilms(areas []image.Rectangle) {
	for _, f := range d.films {
		if f.of == nil || f.of.window != nil {
			continue // see hurtFilm
		}
		if v, ok := f.view(); ok {
			for _, r := range areas {
				f.hurt(v.ToPixels(r))
			}
		}
	}
}

func (f *film) hurt(r image.Rectangle) {
	if r.Empty() {
		return
	}
	for _, o := range f.damage {
		if r.In(o) {
			return
		}
	}
	if f.damage = append(f.damage, r); len(f.damage) > 8 {
		all := image.Rectangle{}
		for _, o := range f.damage {
			all = all.Union(o)
		}
		f.damage = append(f.damage[:0], all)
	}
}

// hurtFilm notes that a window has changed, which may be hidden.
func (d *Desk) hurtFilm(s *shell) {
	if len(d.films) == 0 {
		return
	}
	for s.menu != nil {
		s = s.menu.parent
	}
	for _, f := range d.films {
		if f.of != nil && f.of.window != nil && f.of.window == s.window {
			f.damage = append(f.damage[:0], image.Rectangle{Max: f.size})
		}
	}
}

// hurtPointer notes that the pointer has moved over a window that is filmed with it.
func (d *Desk) hurtPointer() {
	for _, f := range d.films {
		if f.pointer && f.of != nil && f.of.window != nil && d.point.over != nil {
			f.damage = append(f.damage[:0], image.Rectangle{Max: f.size})
		}
	}
}

// filming says whether the window is being filmed, and so must go on drawing.
func (d *Desk) filming(w *Window) bool {
	return w != nil && slices.ContainsFunc(d.films, func(f *film) bool { return !f.ended && f.of != nil && f.of.window == w })
}

// Films is how many films are being made.
func (d *Desk) Films() int {
	n := 0
	for _, f := range d.films {
		if !f.ended && f.canvas != nil {
			n++
		}
	}
	return n
}

// Film gives the programs the pictures they wait for, where something has changed. micros
// is the time. It returns how long to wait before it is to be called again, or 0.
func (d *Desk) Film(micros int64) (wait time.Duration) {
	d.listWindows()
	for _, f := range slices.Clone(d.films) {
		v, ok := f.look()
		if f.stream != nil {
			if ok {
				if next := f.share(v, micros); wait == 0 || next < wait {
					wait = next
				}
			}
			continue
		}
		s := f.frame
		if !ok || s == nil || !s.asked || s.done || len(f.damage) == 0 || d.lock != nil && f.of.window != nil {
			continue
		}
		if f.last == 0 {
			f.last = micros // it often pauses just after it has begun
		}
		if next := time.Duration(f.last+filmPace-micros) * time.Microsecond; next > 0 && next <= filmPace*time.Microsecond {
			if wait == 0 || next < wait {
				wait = next
			}
			continue
		}
		if b := s.buffer; b.pool == nil || !b.object.Alive() || b.width != f.size.X || b.height != f.size.Y {
			s.fail(protocols.ExtImageCopyCaptureFrameV1FailureReasonBufferConstraints)
			continue
		}
		img, err := f.paint(v)
		if err == nil && !s.buffer.fill(img, append(s.areas, f.damage...)) {
			err = fmt.Errorf("the memory cannot be written")
		}
		if err != nil {
			log.Printf("film %s: %v", v.Name, err)
			s.fail(protocols.ExtImageCopyCaptureFrameV1FailureReasonUnknown)
			continue
		}
		s.object.Send("transform", uint32(wayland.WlOutputTransformNormal))
		for _, r := range f.damage {
			s.object.Send("damage", int32(r.Min.X), int32(r.Min.Y), int32(r.Dx()), int32(r.Dy()))
		}
		seconds := uint64(micros / 1e6)
		s.object.Send("presentation_time", uint32(seconds>>32), uint32(seconds), uint32(micros%1e6*1000))
		s.object.Send("ready")
		s.done, f.last, f.damage = true, micros, f.damage[:0]
	}
	return wait
}

// streamWait is how often a stream is looked at while nothing has changed: its reader may
// have begun to want pictures.
const streamWait = 50 * time.Millisecond

// share gives the stream a picture where something has changed and one is wanted. It
// returns when to look again.
func (f *film) share(v *Screen, micros int64) time.Duration {
	if !f.stream.Wants() {
		f.wanted = false
		return streamWait
	}
	if !f.wanted {
		f.wanted = true
		f.damage = append(f.damage[:0], image.Rectangle{Max: f.size})
	}
	if len(f.damage) == 0 || f.desk.lock != nil && f.of.window != nil {
		return streamWait
	}
	if next := time.Duration(f.last+filmPace-micros) * time.Microsecond; f.last != 0 && next > 0 && next <= filmPace*time.Microsecond {
		return next
	}
	img, err := f.paint(v)
	if err != nil {
		log.Printf("film %s: %v", v.Name, err)
		return streamWait
	}
	if !f.stream.Put(img.Pix, img.RowStride()) {
		return filmPace * time.Microsecond // no buffer is free yet
	}
	f.last, f.damage = micros, f.damage[:0]
	return streamWait
}

func (f *film) paint(v *Screen) (*paint2d.Image, error) {
	d := f.desk
	if f.canvas == nil {
		if d.Canvas == nil {
			return nil, fmt.Errorf("nothing to paint with")
		}
		var err error
		if f.canvas, err = d.Canvas(f.size); err != nil {
			return nil, err
		}
		f.damage = []image.Rectangle{{Max: f.size}}
	}
	d.secret = true
	defer func() { d.secret = false }()
	return f.canvas.Paint(f.damage, func(c *paint2d.Context, area image.Rectangle) {
		if w := f.of.window; w != nil {
			d.drawAlone(c, w, v, f.pointer)
			return
		}
		if d.lock != nil { // nobody else is to see who is asked for a password
			c.DrawRect(paint2d.XYWH(0, 0, float32(f.size.X), float32(f.size.Y)), paint2d.Fill(paint2d.RGB(.02, .04, .05)))
			return
		}
		d.draw(c, v, area, func(c *paint2d.Context) {
			if d.Back != nil {
				d.Back(c, v)
			}
		}, f.pointer)
	})
}

// drawAlone draws a window without what is around and over it.
func (d *Desk) drawAlone(c *paint2d.Context, w *Window, v *Screen, pointer bool) {
	d.painting = v
	defer func() { d.painting = nil }()
	c.Save()
	defer c.Restore()
	c.Transform(v.matrix())
	a := v.area
	c.DrawRect(paint2d.XYWH(float32(a.Min.X), float32(a.Min.Y), float32(a.Dx()+1), float32(a.Dy()+1)), paint2d.Fill(paint2d.RGB(.10, .13, .16)))
	d.drawWindow(c, w, a)
	if top := d.point.over; pointer && w.visible && top != nil {
		if top, _ = top.top(); top.role == role(w.shell) {
			d.DrawPointer(c)
		}
	}
}

// fill writes a picture into the memory of a program.
func (b *buffer) fill(img *paint2d.Image, areas []image.Rectangle) (ok bool) {
	if img.Width != b.width || img.Height != b.height {
		return false
	}
	// The pool's own view can only be read.
	page := syscall.Getpagesize()
	from := b.offset / page * page
	data, err := syscall.Mmap(b.pool.fd, int64(from), b.offset-from+b.stride*b.height, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		return false
	}
	defer syscall.Munmap(data)
	defer debug.SetPanicOnFault(debug.SetPanicOnFault(true))
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	to, stride := data[b.offset-from:], img.RowStride()
	for _, r := range areas {
		if r = r.Intersect(image.Rect(0, 0, b.width, b.height)); r.Empty() {
			continue
		}
		for y := r.Min.Y; y < r.Max.Y; y++ {
			move(to[y*b.stride+4*r.Min.X:y*b.stride+4*r.Max.X], img.Pix[y*stride+4*r.Min.X:], b.rgba, !b.rgba)
		}
	}
	return true
}

// list tells a program which windows there are: ext_foreign_toplevel_list_v1.
type list struct {
	object *wire.Object
	known  map[*Window]*listed
}

type listed struct {
	object     *wire.Object
	title, app string
}

// generation makes the names of windows different each time the display runs.
var generation = func() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}()

func (d *Desk) bindList(o *wire.Object) {
	l := &list{object: o, known: map[*Window]*listed{}}
	d.lists = append(d.lists, l)
	stop := func() { d.lists = slices.DeleteFunc(d.lists, func(o *list) bool { return o == l }) }
	o.Gone = stop
	o.Handle = func(r *wire.Request) {
		if r.Name == "stop" {
			stop()
			o.Send("finished")
		}
	}
	d.listWindows()
}

// listWindows tells what has changed about the windows there are.
func (d *Desk) listWindows() {
	for _, l := range d.lists {
		for w, is := range l.known {
			if !slices.Contains(d.windows, w) {
				is.object.Data = nil
				is.object.Send("closed")
				delete(l.known, w)
			}
		}
		for _, w := range d.windows {
			is := l.known[w]
			if is != nil && is.title == w.Title && is.app == w.App {
				continue
			}
			if is == nil {
				is = &listed{object: l.object.Client.New("ext_foreign_toplevel_handle_v1", l.object.Version)}
				is.object.Data = w
				l.known[w] = is
				l.object.Send("toplevel", is.object)
				is.object.Send("identifier", fmt.Sprintf("%s-%d", generation, w.id))
			}
			is.title, is.app = w.Title, w.App
			is.object.Send("title", w.Title)
			is.object.Send("app_id", w.App)
			is.object.Send("done")
		}
	}
}
