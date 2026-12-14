// Command coda-display is the part of CodaLinux's window manager that has the screens,
// the keyboard and the mouse, and shows the windows of apps. It is started on a console,
// as the program of a session. What follows its options is the first app to start.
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
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/codemodify/codalinux/window-manager/internal/apps"
	"github.com/codemodify/codalinux/window-manager/internal/input"
	"github.com/codemodify/codalinux/window-manager/internal/kms"
	"github.com/codemodify/codalinux/window-manager/internal/seat"
	"github.com/codemodify/codalinux/window-manager/internal/shared"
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

	desk      *apps.Desk
	logic     *logic
	wallpaper *paint2d.Image
	held      map[uint32]bool // for the display's own shortcuts
	quit      bool
}

func main() {
	log.SetFlags(0)
	wallpaper := flag.String("wallpaper", "/usr/share/backgrounds/codalinux/default.png", "picture `file` behind everything")
	flag.Parse()
	// The graphics driver belongs to the thread that started it.
	runtime.LockOSThread()
	// Each pixel painted once, not four times: what we draw ourselves is smooth anyway.
	os.Setenv(paint2d.EnvPaintMSAA, "0")
	if err := run(*wallpaper, flag.Args()); err != nil {
		log.Fatalf("coda-display: %v", err)
	}
}

func run(wallpaper string, first []string) error {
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
	main := d.screens[0]
	d.desk, err = apps.New(os.Getenv("XDG_RUNTIME_DIR"), main.Name, image.Pt(main.w, main.h), main.Mode.Refresh())
	if err != nil {
		return err
	}
	defer d.desk.Server.Close()
	if err := d.share(main); err != nil {
		log.Printf("apps cannot leave pictures in the graphics card's memory: %v", err)
	}
	d.desk.Point(0, float64(main.w)/2, float64(main.h)/2)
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

	d.logic = newLogic()
	defer d.logic.stop()
	d.logic.start(d.desk)
	if len(first) > 0 {
		d.start(first)
	}
	// Apps that only want to know when the next picture is shown are told at the pace of
	// the screen, without one.
	pace := time.NewTimer(time.Hour)
	for !d.quit {
		if d.active {
			for _, r := range d.desk.TakeDamage() {
				main.damage = append(main.damage, paint2d.XYWH(float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy())))
			}
			for i, s := range d.screens {
				drawn, err := s.paint(func(c *paint2d.Context, area, whole paint2d.Rect) { d.draw(c, area, whole, i == 0) })
				if drawn && i == 0 {
					d.desk.Painted()
				}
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
		if d.active && d.desk.Waiting() && !main.waiting {
			d.desk.Painted()
			pace.Reset(time.Second * 1000 / time.Duration(max(main.Mode.Refresh(), 1000)))
		}
		d.logic.tick(d.desk)
		d.desk.Server.Flush()
		select {
		case p := <-d.desk.Server.Packets:
			p.Handle()
		case a := <-d.logic.answers:
			d.logic.answer(d.desk, a)
			for _, program := range a.Run {
				d.start(program)
			}
		case err := <-d.logic.ended:
			d.logic.over(d.desk, err)
		case <-d.logic.timer.C:
			d.logic.late(d.desk)
		case <-pace.C:
			if !main.waiting {
				d.desk.Shown(now())
			}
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
						if s == main {
							d.desk.Shown(uint32(f.Micros / 1000))
						}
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

// share lets apps leave pictures in the card's memory. Where the processor paints there is
// no such memory, and apps do better without.
func (d *display) share(main *screen) error {
	if main.device.Software() {
		return nil
	}
	node, err := d.card.Node()
	if err != nil {
		return err
	}
	card, err := shared.New(main.device, node)
	if err != nil {
		return err
	}
	return d.desk.Share(card)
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
		d.desk.Away()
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
	x, y := d.desk.Pointer()
	switch e.Kind {
	case input.Motion:
		d.desk.Point(e.Time, x+e.X, y+e.Y)
	case input.Place:
		d.desk.Point(e.Time, e.X*float64(d.desk.Size.X), e.Y*float64(d.desk.Size.Y))
	case input.Button:
		d.desk.Button(e.Time, e.Code, e.Pressed)
	case input.Scroll:
		d.desk.Scroll(e)
	case input.Key:
		if !d.shortcut(e) {
			d.desk.Key(e.Time, e.Code, e.Pressed)
		}
	}
}

// shortcut carries out the display's own shortcuts, which apps do not see.
func (d *display) shortcut(e input.Event) bool {
	if !e.Pressed {
		delete(d.held, e.Code)
		return false
	}
	d.held[e.Code] = true
	if !d.held[keyLeftCtrl] || !d.held[keyLeftAlt] {
		return false
	}
	console := uint32(0)
	switch {
	case e.Code >= keyF1 && e.Code <= keyF10:
		console = e.Code - keyF1 + 1
	case e.Code == keyF11 || e.Code == keyF12:
		console = e.Code - keyF11 + 11
	case e.Code == keyBackspace:
		d.quit = true
		return true
	default:
		return false
	}
	if err := d.seat.Switch(console); err != nil {
		log.Printf("switch to console %d: %v", console, err)
	}
	return true
}

// start runs a program that shows its windows here.
func (d *display) start(command []string) {
	c := exec.Command(command[0], command[1:]...)
	own := slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, paint2d.EnvPaintMSAA+"=") })
	c.Env = append(own, "WAYLAND_DISPLAY="+d.desk.Server.Name, "XDG_SESSION_TYPE=wayland", "XDG_ACTIVATION_TOKEN="+d.desk.Pass())
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		log.Print(err)
		return
	}
	go c.Wait()
}

// now is the time events are told in: milliseconds of the machine's steady clock.
func now() uint32 {
	var t syscall.Timespec
	syscall.Syscall(syscall.SYS_CLOCK_GETTIME, 1, uintptr(unsafe.Pointer(&t)), 0)
	return uint32(t.Nano() / 1e6)
}

func (d *display) draw(c *paint2d.Context, area, whole paint2d.Rect, main bool) {
	w, h := whole.Max.X, whole.Max.Y
	part := image.Rect(int(area.Min.X), int(area.Min.Y), int(area.Max.X), int(area.Max.Y))
	if main && d.desk.Covered(part) {
		// nothing of it would be seen
	} else if img := d.wallpaper; img != nil {
		iw, ih := float32(img.Width), float32(img.Height)
		k := max(w/iw, h/ih)
		c.DrawImageRect(img, paint2d.XYWH(0, 0, iw, ih), paint2d.XYWH((w-k*iw)/2, (h-k*ih)/2, k*iw, k*ih))
	} else {
		c.DrawRect(whole, paint2d.Fill(paint2d.RGB(.03, .08, .10)))
	}
	if !main {
		return
	}
	d.desk.Draw(c, part)
	d.desk.DrawPointer(c)
}
