// Command coda-display is the part of CodaLinux's window manager that has the screens,
// the keyboard and the mouse. It is started on a console, as the program of a session.
package main

import (
	"errors"
	"flag"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/codemodify/codalinux/window-manager/internal/input"
	"github.com/codemodify/codalinux/window-manager/internal/kms"
	"github.com/codemodify/codalinux/window-manager/internal/seat"
	paint2d "goframework.io/graphics-paint2d"
)

type display struct {
	seat    *seat.Seat
	card    *kms.Card
	major   uint32
	minor   uint32
	input   *input.Input
	screens []*screen
	active  bool

	wallpaper *paint2d.Image
	x, y      float64 // the pointer
	held      map[uint32]bool
	quit      bool
}

func main() {
	log.SetFlags(0)
	wallpaper := flag.String("wallpaper", "/usr/share/backgrounds/codalinux/default.png", "picture `file` behind everything")
	flag.Parse()
	// The graphics driver belongs to the thread that started it.
	runtime.LockOSThread()
	if err := run(*wallpaper); err != nil {
		log.Fatalf("coda-display: %v", err)
	}
}

func run(wallpaper string) error {
	d := &display{held: map[uint32]bool{}}
	var err error
	if d.wallpaper, err = picture(wallpaper); err != nil {
		log.Printf("no wallpaper: %v", err)
	}
	if d.seat, err = seat.Open(); err != nil {
		return err
	}
	defer d.seat.Close()
	if err := d.openCard(); err != nil {
		return err
	}
	defer func() {
		for _, s := range d.screens {
			s.close()
		}
	}()
	if d.input, err = input.Open(d.seat); err != nil {
		return err
	}
	defer d.input.Close()

	flips, broken := make(chan []kms.Flip, 4), make(chan error, 1)
	go func() {
		for {
			f, err := d.card.Flips()
			if err != nil {
				broken <- err
				return
			}
			flips <- f
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)

	d.x, d.y = float64(d.screens[0].w)/2, float64(d.screens[0].h)/2
	for !d.quit {
		if d.active {
			for _, s := range d.screens {
				err := s.paint(d.draw)
				if errors.Is(err, syscall.EACCES) {
					// Another console is in front already; the seat says so next, and
					// again when this one is back.
					d.active = false
					break
				}
				if err != nil {
					return fmt.Errorf("paint: %w", err)
				}
			}
		}
		select {
		case e := <-d.input.Events:
			d.event(e)
			for more := true; more; { // all there is, before the next picture
				select {
				case e := <-d.input.Events:
					d.event(e)
				default:
					more = false
				}
			}
		case list := <-flips:
			for _, f := range list {
				for _, s := range d.screens {
					if f.Is(s.Screen) {
						s.flipped()
					}
				}
			}
		case e := <-d.seat.Events:
			d.lent(e)
		case err := <-broken:
			return fmt.Errorf("the graphics card is gone: %w", err)
		case <-stop:
			d.quit = true
		}
	}
	for _, s := range d.screens {
		log.Printf("%s: %d pictures", s.Name, s.frames)
	}
	return nil
}

func picture(path string) (*paint2d.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	out := image.NewNRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(out, out.Bounds(), src, src.Bounds().Min, draw.Src)
	return paint2d.NewImageFromNRGBA(out), nil
}

// openCard uses the first graphics card that has a screen.
func (d *display) openCard() error {
	cards, _ := filepath.Glob("/dev/dri/card*")
	reason := errors.New("this machine has no graphics card")
	for _, path := range cards {
		file, active, err := d.seat.Take(path)
		if err != nil {
			reason = err
			continue
		}
		d.major, d.minor, _ = seat.Number(path)
		if d.card, err = kms.Open(file); err == nil {
			var found []*kms.Screen
			if found, err = d.card.Screens(); err == nil && len(found) == 0 {
				err = errors.New("no screen is connected")
			}
			for _, k := range found {
				var s *screen
				if s, err = newScreen(d.card, k); err != nil {
					break
				}
				log.Printf("%s: %v, %s", s.Name, s.Mode, how(s))
				d.screens = append(d.screens, s)
			}
			if err == nil {
				d.active = active
				return nil
			}
		}
		reason = fmt.Errorf("%s: %w", path, err)
		d.screens = nil
		file.Close()
		d.seat.Return(d.major, d.minor)
	}
	return reason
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

// lent handles another console coming to the front, and this one coming back.
func (d *display) lent(e seat.Event) {
	ours := e.Major == d.major && e.Minor == d.minor
	if e.File != nil {
		e.File.Close() // the same open device as before
	}
	if !ours {
		return // libinput opens its devices again itself
	}
	if d.active = e.File != nil; d.active {
		for _, s := range d.screens {
			s.Forget()
			if s.waiting { // the answer may never come
				s.flipped()
			}
			s.damageAll()
		}
		d.input.Resume()
	} else {
		clear(d.held)
		d.input.Suspend()
	}
}

const (
	keyBackspace = 14
	keyLeftCtrl  = 29
	keyLeftAlt   = 56
	keyF1        = 59
	keyF10       = 68
	keyF11       = 87
	keyF12       = 88
)

func (d *display) event(e input.Event) {
	s := d.screens[0]
	switch e.Kind {
	case input.Motion:
		d.point(d.x+e.X, d.y+e.Y)
	case input.Place:
		d.point(e.X*float64(s.w), e.Y*float64(s.h))
	case input.Key:
		if !e.Pressed {
			delete(d.held, e.Code)
			return
		}
		d.held[e.Code] = true
		if !d.held[keyLeftCtrl] || !d.held[keyLeftAlt] {
			return
		}
		console := uint32(0)
		switch {
		case e.Code >= keyF1 && e.Code <= keyF10:
			console = e.Code - keyF1 + 1
		case e.Code == keyF11 || e.Code == keyF12:
			console = e.Code - keyF11 + 11
		case e.Code == keyBackspace:
			d.quit = true
		}
		if console != 0 {
			if err := d.seat.Switch(console); err != nil {
				log.Printf("switch to console %d: %v", console, err)
			}
		}
	}
}

// point moves the pointer, and has the places it left and reached painted again.
func (d *display) point(x, y float64) {
	s := d.screens[0]
	x, y = min(max(x, 0), float64(s.w-1)), min(max(y, 0), float64(s.h-1))
	if x == d.x && y == d.y {
		return
	}
	s.damage = append(s.damage, arrowArea(d.x, d.y), arrowArea(x, y))
	if len(s.damage) > 16 {
		all := s.damage[0]
		for _, r := range s.damage[1:] {
			all.Min.X, all.Min.Y = min(all.Min.X, r.Min.X), min(all.Min.Y, r.Min.Y)
			all.Max.X, all.Max.Y = max(all.Max.X, r.Max.X), max(all.Max.Y, r.Max.Y)
		}
		s.damage = append(s.damage[:0], all)
	}
	d.x, d.y = x, y
}

func arrowArea(x, y float64) paint2d.Rect {
	// The outline reaches 4 past the tip.
	return paint2d.XYWH(float32(int(x))-5, float32(int(y))-5, 24, 32)
}

func (d *display) draw(c *paint2d.Context, whole paint2d.Rect) {
	w, h := whole.Max.X, whole.Max.Y
	if img := d.wallpaper; img != nil {
		iw, ih := float32(img.Width), float32(img.Height)
		k := max(w/iw, h/ih)
		c.DrawImageRect(img, paint2d.XYWH(0, 0, iw, ih), paint2d.XYWH((w-k*iw)/2, (h-k*ih)/2, k*iw, k*ih))
	} else {
		c.DrawRect(whole, paint2d.Fill(paint2d.RGB(.03, .08, .10)))
	}
	x, y := float32(int(d.x)), float32(int(d.y))
	p := paint2d.NewPath()
	for i, at := range [][2]float32{{0, 0}, {0, 17}, {4, 13}, {7, 20}, {10, 18.6}, {7, 12}, {12.5, 12}} {
		if i == 0 {
			p.MoveTo(x+at[0], y+at[1])
		} else {
			p.LineTo(x+at[0], y+at[1])
		}
	}
	p.Close()
	c.DrawPath(p, paint2d.StrokePaint(paint2d.RGB(0, 0, 0), 2.4))
	c.DrawPath(p, paint2d.Fill(paint2d.RGB(1, 1, 1)))
}
