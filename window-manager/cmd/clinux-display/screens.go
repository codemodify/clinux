package main

import (
	"errors"
	"fmt"
	"image"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/apps"
	"github.com/codemodify/clinux/window-manager/internal/kms"
	"github.com/codemodify/clinux/window-manager/internal/seat"
	"github.com/codemodify/clinux/window-manager/internal/setup"
	"github.com/codemodify/clinux/window-manager/internal/shared"
	paint2d "goframework.io/graphics-paint2d"
	gles "goframework.io/graphics-paint2d-gpu-gles"
)

// openCard uses the first graphics card that has a screen connected, or else the first;
// a card that can draw comes before one that only shows (it paints films, and apps draw
// for it).
func (d *display) openCard() error {
	paths, _ := filepath.Glob("/dev/dri/card*")
	draws := func(path string) int {
		if found, _ := filepath.Glob("/sys/class/drm/" + filepath.Base(path) + "/device/drm/renderD*"); len(found) > 0 {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(paths, func(a, b string) int { return draws(a) - draws(b) })
	reason := errors.New("this machine has no graphics card")
	spare := ""
	try := func(path string, dark bool) bool {
		file, active, err := d.seat.Take(path)
		if err != nil {
			reason = err
			return false
		}
		major, minor, _ := seat.Number(path)
		card, err := kms.Open(file)
		if err == nil {
			var found []*kms.Screen
			if found, err = card.Screens(nil); err == nil && len(found) > 0 || err == nil && dark {
				d.card, d.active, d.major, d.minor = card, active, major, minor
				return true
			}
			if err == nil && spare == "" {
				spare = path
			}
		}
		if err != nil {
			reason = fmt.Errorf("%s: %w", path, err)
		}
		file.Close()
		d.seat.Return(major, minor)
		return false
	}
	for _, path := range paths {
		if try(path, false) {
			d.openOthers(paths, path)
			return nil
		}
	}
	if spare != "" && try(spare, true) {
		return nil
	}
	return reason
}

// openOthers takes every other card that has a screen connected: each paints its own.
func (d *display) openOthers(paths []string, main string) {
	for _, path := range paths {
		if path == main {
			continue
		}
		file, _, err := d.seat.Take(path)
		if err != nil {
			log.Printf("%s: %v", path, err)
			continue
		}
		card, err := kms.Open(file)
		if err == nil {
			var found []*kms.Screen
			if found, err = card.Screens(nil); err == nil && len(found) > 0 {
				log.Printf("%s has screens too", path)
				d.others = append(d.others, card)
				continue
			}
		}
		if err != nil {
			log.Printf("%s: %v", path, err)
		}
		file.Close()
		major, minor, _ := seat.Number(path)
		d.seat.Return(major, minor)
	}
}

// allScreens looks for the screens of every card. Those of another card that are named as
// one of the main card's are told apart by the card's number.
func (d *display) allScreens(before []*kms.Screen) ([]*kms.Screen, error) {
	var all []*kms.Screen
	for i, card := range append([]*kms.Card{d.card}, d.others...) {
		var mine []*kms.Screen
		for _, s := range before {
			if s.Card() == card {
				mine = append(mine, s)
			}
		}
		now, err := card.Screens(mine)
		if err != nil && i == 0 {
			return nil, err
		}
		if err != nil {
			log.Printf("look for the screens of card %d: %v", i+1, err)
			now = mine // as they were
		}
		for _, s := range now {
			if i > 0 && !strings.HasSuffix(s.Name, fmt.Sprintf("-card%d", i+1)) && slices.ContainsFunc(all, func(o *kms.Screen) bool { return o.Name == s.Name }) {
				s.Name = fmt.Sprintf("%s-card%d", s.Name, i+1)
			}
		}
		all = append(all, now...)
	}
	return all, nil
}

// setup looks which screens are connected, and sets them up as their owner wants.
func (d *display) setup() {
	defer d.applyNight() // screens new or set up anew are as warm as the rest
	defer d.applyRemote()
	if !d.active || d.dark {
		d.stale = true // once the screens are ours again
		return
	}
	d.stale = false
	var before []*kms.Screen
	for _, s := range d.connected {
		before = append(before, s)
	}
	now, err := d.allScreens(before)
	if err != nil {
		log.Printf("look for screens: %v", err)
		return
	}
	for _, s := range before {
		if !slices.Contains(now, s) {
			delete(d.refused, s)
			if i := slices.IndexFunc(d.screens, func(o *screen) bool { return o.Screen == s }); i >= 0 {
				log.Printf("%s is gone", s.Name)
				d.screens[i].close()
				d.screens = slices.Delete(d.screens, i, i+1)
			}
		}
	}
	// The machine's own screen is the main one.
	slices.SortStableFunc(now, func(a, b *kms.Screen) int {
		own := func(s *kms.Screen) int {
			if setup.Builtin(s.Name) {
				return 0
			}
			return 1
		}
		return own(a) - own(b)
	})
	d.connected = now
	for {
		again := false
		var usable []*kms.Screen
		var monitors []setup.Monitor
		for _, s := range now {
			if m := d.monitor(s); len(m.Modes) > 0 {
				usable, monitors = append(usable, s), append(monitors, m)
			}
		}
		d.chosen = map[*kms.Screen]setup.Screen{}
		var list []*screen
		for i, c := range setup.Choose(monitors, d.settings) {
			k := usable[i]
			d.chosen[k] = c
			at := slices.IndexFunc(d.screens, func(s *screen) bool { return s.Screen == k })
			if at >= 0 && c.On && k.Mode.Name() == c.Mode {
				list = append(list, d.screens[at])
				continue
			}
			if at >= 0 {
				d.screens[at].close()
				d.screens = slices.Delete(d.screens, at, at+1)
			}
			if !c.On {
				continue
			}
			k.Use(modes(k)[c.Mode])
			s, err := newScreen(k.Card(), k)
			if err != nil {
				log.Print(err)
				d.refuse(k)
				again = true
				break
			}
			log.Printf("%s: %v, %s", k.Name, k.Mode, how(s))
			list, d.screens = append(list, s), append(d.screens, s)
		}
		if !again {
			// The one chosen as the main screen comes first.
			slices.SortStableFunc(list, func(a, b *screen) int {
				main := func(s *screen) int {
					if d.chosen[s.Screen].Main {
						return 0
					}
					return 1
				}
				return main(a) - main(b)
			})
			d.screens = list
			break
		}
	}
	var shown []*apps.Screen
	for _, s := range d.screens {
		c := d.chosen[s.Screen]
		s.is = &apps.Screen{Name: s.Name, Make: s.Make, Model: s.Model, Place: image.Pt(c.X, c.Y), Pixels: image.Pt(s.w, s.h),
			Scale: c.Scale, Turn: c.Rotation, WidthMM: s.WidthMM, HeightMM: s.HeightMM, Refresh: s.Mode.Refresh()}
		shown = append(shown, s.is)
		s.damageAll()
	}
	if d.desk != nil {
		d.desk.SetScreens(shown)
	}
}

// modes are those a screen can be set to, by name.
func modes(s *kms.Screen) map[string]kms.Mode {
	out := map[string]kms.Mode{}
	for _, m := range s.Modes {
		if _, ok := out[m.Name()]; !ok && (!m.Interlaced() || m == s.Preferred) {
			out[m.Name()] = m
		}
	}
	return out
}

// monitor describes a screen, without the modes that did not work.
func (d *display) monitor(s *kms.Screen) setup.Monitor {
	m := setup.Monitor{Name: s.Name, Model: strings.TrimSpace(s.Make + " " + s.Model), WidthMM: s.WidthMM, HeightMM: s.HeightMM}
	have := modes(s)
	for _, mode := range append([]kms.Mode{s.Preferred}, s.Modes...) {
		if name := mode.Name(); !d.refused[s][name] && !slices.Contains(m.Modes, name) && have[name] == mode {
			m.Modes = append(m.Modes, name)
		}
	}
	if len(m.Modes) > 0 {
		m.Preferred = m.Modes[0]
	}
	return m
}

// refuse remembers that a screen could not be shown in the mode it has.
func (d *display) refuse(s *kms.Screen) {
	if d.refused[s] == nil {
		d.refused[s] = map[string]bool{}
	}
	d.refused[s][s.Mode.Name()] = true
}

// paint shows on every screen what has changed there.
func (d *display) paint() {
	if !d.active || d.dark {
		return
	}
	for _, r := range d.desk.TakeDamage() {
		for _, s := range d.screens {
			s.hurt(s.is.ToPixels(r))
		}
	}
	for _, s := range d.screens {
		drawn, err := s.paint(func(c *paint2d.Context, area paint2d.Rect) {
			part := image.Rect(int(area.Min.X), int(area.Min.Y), int(area.Max.X), int(area.Max.Y))
			d.desk.Draw(c, s.is, part, func(c *paint2d.Context) { d.background(c, s.is) })
		})
		switch {
		case errors.Is(err, syscall.EACCES):
			// Another console is in front already; the seat says so next, and again
			// when this one is back.
			d.active = false
			return
		case errors.Is(err, kms.ErrBusy):
			d.pace(s)
		case err != nil && s.Lit():
			log.Print(err)
			s.Forget() // it may have been unplugged, or need setting up anew
			d.pace(s)
		case err != nil:
			log.Print(err)
			d.refuse(s.Screen)
			d.setup()
			return
		case drawn:
			d.desk.Painted(s.is)
		case !s.waiting && !s.pacing && len(s.damage) == 0 && d.desk.Waiting(s.is):
			// Apps that only want to know when the next picture is shown are told at
			// the pace of the screen, without one.
			d.desk.Painted(s.is)
			d.pace(s)
		}
	}
}

// pace sends the screen to d.paces when its next picture would be shown.
func (d *display) pace(s *screen) {
	if !s.pacing {
		s.pacing = true
		time.AfterFunc(time.Second*1000/time.Duration(max(s.Mode.Refresh(), 1000)), func() { d.paces <- s })
	}
}

// applyWallpaper reads the picture the owner chose, or the desktop's own, and paints
// the screens again. A picture that cannot be read leaves the one before.
func (d *display) applyWallpaper() {
	file := d.picture
	if want := d.settings.Wallpaper; want != nil && want.File != "" {
		file = want.File
	}
	if file != d.shown {
		img, err := picture(file)
		if err != nil {
			log.Printf("wallpaper: %v", err)
		} else {
			d.wallpaper, d.shown = img, file
		}
	}
	d.desk.Repaint()
}

// background draws the wallpaper so that it covers the screen.
func (d *display) background(c *paint2d.Context, on *apps.Screen) {
	a := on.Area()
	x, y, w, h := float32(a.Min.X), float32(a.Min.Y), float32(a.Dx()+1), float32(a.Dy()+1)
	img := d.wallpaper
	if want := d.settings.Wallpaper; want != nil {
		if r, g, b, ok := want.RGB(); ok {
			c.DrawRect(paint2d.XYWH(x, y, w, h), paint2d.Fill(paint2d.RGB(r, g, b)))
			return
		}
	}
	if img == nil {
		c.DrawRect(paint2d.XYWH(x, y, w, h), paint2d.Fill(paint2d.RGB(.03, .08, .10)))
		return
	}
	iw, ih := float32(img.Width), float32(img.Height)
	k := max(w/iw, h/ih)
	c.DrawImageRect(img, paint2d.XYWH(0, 0, iw, ih), paint2d.XYWH(x+(w-k*iw)/2, y+(h-k*ih)/2, k*iw, k*ih))
}

func how(s *screen) string {
	switch {
	case s.device.Software():
		return "painted by the processor"
	case s.device.Buffers():
		return "painted by the graphics card"
	}
	return fmt.Sprintf("painted by the graphics card and copied (%v)", s.device.FramesReadbackReason())
}

// nobody is a painter's presenter that shows nothing.
type nobody struct{}

func (nobody) PresentBuffer(_ *paint2d.FrameBuffer, _ []paint2d.Rect, fence int) error {
	if fence >= 0 {
		syscall.Close(fence)
	}
	return nil
}

func (nobody) PresentImage(*paint2d.Image, []paint2d.Rect) error { return nil }

// share lets apps leave pictures in the card's memory. Where the processor paints there is
// no such memory, and apps do better without. It has a small painter of its own, as
// screens come and go.
func (d *display) share() error {
	formats := []paint2d.FrameFormat{{Fourcc: paint2d.FourccXRGB8888, Modifiers: []uint64{paint2d.DRMFormatModInvalid}}}
	device, err := gles.NewDeviceFrames(paint2d.FramesOptions{Width: 16, Height: 16, Formats: formats, DeviceFD: d.card.FD(), Presenter: nobody{}})
	if err != nil {
		return err
	}
	if device.Software() {
		return device.Close()
	}
	node, err := d.card.Node()
	if err != nil {
		return err
	}
	card, err := shared.New(device, node)
	if err != nil {
		return err
	}
	return d.desk.Share(card)
}

// canvas paints films, with the graphics card where there is one.
type canvas struct {
	device  *gles.Device
	context *paint2d.Context
	picture *paint2d.Image
}

func (c *canvas) PresentBuffer(*paint2d.FrameBuffer, []paint2d.Rect, int) error {
	return errors.New("a film is copied")
}

func (c *canvas) PresentImage(img *paint2d.Image, _ []paint2d.Rect) error {
	c.picture = img
	return nil
}

func (d *display) canvas(size image.Point) (apps.Canvas, error) {
	c := &canvas{}
	var err error
	if c.device, err = gles.NewDeviceFrames(paint2d.FramesOptions{Width: size.X, Height: size.Y, DeviceFD: d.card.FD(), Presenter: c}); err != nil {
		return nil, err
	}
	c.context = paint2d.NewContextDevice(c.device)
	return c, nil
}

func (c *canvas) Paint(areas []image.Rectangle, draw func(*paint2d.Context, image.Rectangle)) (*paint2d.Image, error) {
	if err := c.device.BeginFrame(); err != nil {
		return nil, err
	}
	var rects []paint2d.Rect
	for _, a := range areas {
		r := paint2d.XYWH(float32(a.Min.X), float32(a.Min.Y), float32(a.Dx()), float32(a.Dy()))
		rects = append(rects, r)
		c.context.Save()
		c.context.ClipDeviceRect(r)
		draw(c.context, a)
		c.context.Restore()
	}
	if err := c.device.EndFrame(); err != nil {
		return nil, err
	}
	c.device.SetPresentDamage(rects)
	if err := c.device.Present(); err != nil {
		return nil, err
	}
	return c.picture, nil
}

func (c *canvas) Close() { c.device.Close() }
