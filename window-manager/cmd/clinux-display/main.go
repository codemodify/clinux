// Command clinux-display is the part of clinux's window manager that has the screens,
// the keyboard and the mouse, and shows the windows of apps. It is started on a console,
// as the program of a session. What follows its options is the first app to start.
package main

import (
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
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/codemodify/clinux/window-manager/internal/apps"
	"github.com/codemodify/clinux/window-manager/internal/input"
	"github.com/codemodify/clinux/window-manager/internal/keyhelp"
	"github.com/codemodify/blinux/display/kms"
	"github.com/codemodify/blinux/display/seat"
	"github.com/codemodify/clinux/window-manager/internal/setup"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	paint2d "goframework.io/graphics-paint2d"
)

type display struct {
	frameLook string // the look windows are framed in now
	seat      *seat.Seat
	card      *kms.Card   // the main one: it paints films, and takes apps' pictures
	others    []*kms.Card // more cards with screens, each painting its own
	major     uint32
	minor     uint32
	input     *input.Input
	active    bool
	stale     bool // the screens may have changed while they were not ours

	connected []*kms.Screen
	chosen    map[*kms.Screen]setup.Screen
	refused   map[*kms.Screen]map[string]bool // modes that did not work
	screens   []*screen                       // those that are on, the main one first
	paces     chan *screen
	// numLockSet is the Num Lock setting last set: Num Lock is set again only when it changes.
	numLockSet *[2]bool
	// identified counts the times the screens showed their names.
	identified int
	settings   setup.Wanted
	lights     int

	lastX, lastY float64 // of a tablet
	locking
	typing
	helpers   helpers
	shell     shell
	films     int
	saved     chan func() // a picture of the screen is saved, or not; a screen is shared
	shares    map[uint32]*sharing
	recording *recording  // the screen filmed into a file
	vnc       *vnc        // VNC viewers see the desktop
	rdp       *rdpServing // and RDP ones
	greeter   bool        // nobody is logged in: there is the login screen only

	desk      *apps.Desk
	logic     *logic
	x11       *x11 // nil if it is not there
	wallpaper *paint2d.Image
	picture   string          // the wallpaper's file, shown when the owner has chosen none
	shown     string          // the file of the picture in wallpaper
	held      map[uint32]bool // for the display's own shortcuts
	keyHelp   *keyhelp.Filter // sticky, slow and bounce keys
	quit      bool
	alone     bool       // only the first app is shown; the display ends with it
	pictures  int        // painted since the last minute, for the installer's log
	firstOver chan error // the first app ended, and how
}

func main() {
	log.SetFlags(0)
	wallpaper := flag.String("wallpaper", "/usr/share/backgrounds/clinux/default.png", "picture `file` behind everything")
	locker := flag.String("lock", "clinux-lock", "`program` that asks for the password when the screens are locked")
	shell := flag.String("shell", "clinux-shell", "`program` with the panel and the launcher; \"\" for none")
	login := flag.Bool("login", false, "be the login screen: locked from the start, and nothing else can be used")
	alone := flag.Bool("alone", false, "show only the first app, never lock, and end when it ends; for an installer")
	flag.Parse()
	if *alone {
		*shell = ""
	}
	// The graphics driver belongs to the thread that started it.
	runtime.LockOSThread()
	// Each pixel painted once, not four times: what we draw ourselves is smooth anyway.
	os.Setenv(paint2d.EnvPaintMSAA, "0")
	if err := run(*wallpaper, *locker, *shell, *login, *alone, flag.Args()); err != nil {
		log.Fatalf("clinux-display: %v", err)
	}
}

func run(wallpaper, locker, shell string, login, alone bool, first []string) error {
	if alone && len(first) == 0 {
		return fmt.Errorf("-alone needs the app to show")
	}
	d := &display{held: map[uint32]bool{}, keyHelp: keyhelp.New(), refused: map[*kms.Screen]map[string]bool{}, paces: make(chan *screen, 64)}
	d.alone, d.firstOver = alone, make(chan error, 1)
	d.helpers.sockets = make(chan chan *os.File)
	d.saved, d.greeter = make(chan func(), 8), login
	d.shell.ended, d.shell.timer = make(chan error, 1), time.NewTimer(time.Hour)
	d.shell.timer.Stop()
	var err error
	d.picture, d.shown = wallpaper, wallpaper
	if d.wallpaper, err = picture(wallpaper); err != nil {
		log.Printf("no wallpaper: %v", err)
	}
	if d.settings, err = loadSettings(); err != nil {
		log.Printf("settings: %v; the usual ones are used", err)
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
	d.setup()
	var screens []*apps.Screen
	for _, s := range d.screens {
		screens = append(screens, s.is)
	}
	if len(screens) == 0 { // something for apps to live on until one is plugged in
		screens = append(screens, &apps.Screen{Name: "none", Pixels: image.Pt(1920, 1080), Scale: 1, Refresh: 60000})
	}
	folder := os.Getenv("XDG_RUNTIME_DIR")
	if d.desk, err = apps.New(folder, screens); err != nil {
		return err
	}
	defer d.desk.Server.Close()
	d.desk.Canvas, d.desk.Back = d.canvas, d.background
	d.desk.Copies = make(chan apps.Kept, 16)
	d.desk.Desktop = func(at image.Point) { d.ask(fmt.Sprintf("desktop menu %d %d", at.X, at.Y)) }
	d.applyWallpaper() // the owner's, if they chose one
	if err := d.share(); err != nil {
		log.Printf("apps cannot leave pictures in the graphics card's memory: %v", err)
	}
	middle := screens[0].Area().Min.Add(screens[0].Area().Size().Div(2))
	d.desk.Point(0, float64(middle.X), float64(middle.Y))
	if d.input, err = input.Open(d.seat); err != nil {
		return err
	}
	defer d.input.Close()
	d.prepareLock(locker)
	requests := make(chan request)
	if l, err := listen(folder, requests); err != nil {
		log.Printf("settings cannot be changed: %v", err)
	} else {
		defer l.Close()
	}
	d.applyRemote()
	defer d.stopRemote()
	plugged, err := kms.Watch()
	if err != nil {
		log.Printf("screens plugged in later are not noticed: %v", err)
	}

	flips, broken := make(chan []kms.Flip, 4), make(chan error, 1)
	for _, card := range append([]*kms.Card{d.card}, d.others...) {
		go func() {
			for {
				f, err := card.Flips()
				if err != nil && card != d.card {
					log.Printf("a graphics card is gone: %v", err) // its screens go dark
					return
				}
				if err != nil {
					broken <- err
					return
				}
				flips <- f
			}
		}()
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)

	if login || alone {
		// No app has any business here, or only the one shown.
	} else if d.x11, err = openX11(d.desk.Server.Name); err != nil {
		log.Printf("apps made for X11 cannot run: %v", err)
	} else {
		defer d.x11.close()
	}
	d.helpers.env = []string{"WAYLAND_DISPLAY=" + d.desk.Server.Name, "WAYLAND_SOCKET=3", "XDG_SESSION_TYPE=wayland"}
	if d.x11 != nil {
		d.helpers.env = append(d.helpers.env, "DISPLAY="+d.x11.name)
	}
	d.applyInput()
	defer d.runMethod(nil)
	d.logic = newLogic()
	defer d.logic.stop()
	if login {
		d.lock()
	} else {
		d.logic.start(d.desk)
		if shell != "" {
			d.shell.command = strings.Fields(shell)
			d.startShell()
		}
	}
	if alone {
		// The installer's log tells what the window did, to find out why on machines
		// we do not have.
		d.desk.Trace = func(s string) { log.Print(s) }
	}
	if len(first) > 0 {
		var over func(error)
		if alone {
			over = func(err error) { d.firstOver <- err }
		}
		if !d.start(first, over) && alone {
			return fmt.Errorf("%s does not start", first[0])
		}
	}
	rest := time.NewTimer(time.Hour)
	minute := time.NewTicker(time.Minute) // night light comes and goes by the clock
	for !d.quit {
		if d.active && d.stale && !d.dark {
			d.setup()
		}
		for _, s := range d.screens {
			if s.lateFlip(time.Now()) {
				d.desk.Shown(s.is, now(), false)
			}
		}
		d.paint()
		d.logic.tick(d.desk)
		d.readyToSleep()
		next, film := d.desk.Rest(time.Now()), d.desk.Film(now())
		if r := d.recording; r != nil && r.err != nil {
			d.stopRecording()
		}
		if next == 0 || film > 0 && film < next {
			next = film
		}
		for _, s := range d.screens {
			if wait := s.flipDue(time.Now()); wait > 0 && (next == 0 || wait < next) {
				next = wait
			}
		}
		if due := d.keyHelp.Due(); !due.IsZero() { // a slow key held long enough
			if wait := max(time.Until(due), time.Millisecond); next == 0 || wait < next {
				next = wait
			}
		}
		if next > 0 {
			rest.Reset(next)
		} else {
			rest.Stop()
		}
		d.tellState()
		d.desk.Server.Flush()
		select {
		case p := <-d.desk.Server.Packets:
			p.Handle()
		case a := <-d.logic.answers:
			d.logic.answer(d.desk, a)
			for _, program := range a.Run {
				d.start(program, nil)
			}
			for _, what := range a.Shell {
				d.ask(what)
			}
		case o, open := <-d.shell.line.hear():
			if !open {
				d.shell.line.orders = nil // it is ending
				break
			}
			d.obey(o)
		case o, open := <-d.lockLine.hear():
			if !open {
				d.lockLine.orders = nil
				break
			}
			d.lockSays(o)
		case err := <-d.shell.ended:
			d.shellOver(err)
		case <-d.shell.timer.C:
			d.startShell()
		case done := <-d.saved:
			done()
		case k := <-d.desk.Copies:
			if d.desk.Keep(k) {
				d.shell.line.tell(talk.News{Copied: &k.Text})
			}
		case err := <-d.logic.ended:
			d.logic.over(d.desk, err)
		case <-d.logic.timer.C:
			d.logic.late(d.desk)
		case <-rest.C:
			d.keys(d.keyHelp.Wake(uint32(now() / 1000)))
		case <-minute.C:
			d.applyNight()
			if d.alone {
				log.Printf("a minute: %d pictures painted, screen on %v; %s", d.pictures, d.active && !d.dark, d.desk.Overview())
				d.pictures = 0
			}
		case a := <-d.seat.Asks:
			d.wanted(a)
		case answer := <-d.helpers.sockets:
			f, err := d.desk.Server.Open()
			if err != nil {
				log.Print(err)
			}
			answer <- f
		case <-d.lockerEnded:
			d.lockerOver()
		case <-d.lockTimer.C:
			d.lockLater()
		case s := <-d.paces:
			s.pacing = false
			if !s.waiting {
				d.desk.Shown(s.is, now(), false)
			}
		case r := <-requests:
			r.answer <- d.asked(r)
		case <-plugged:
			d.setup()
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
						d.desk.Shown(s.is, f.Micros, true)
					}
				}
			}
		case e := <-d.seat.Events:
			d.lent(e)
		case err := <-broken:
			return fmt.Errorf("the graphics card is gone: %w", err)
		case <-stop:
			d.quit = true
		case err := <-d.firstOver:
			if err != nil { // so that whoever started the display can try another way
				return fmt.Errorf("%s: %w", first[0], err)
			}
			d.quit = true
		}
	}
	d.finishRecording() // a recording going on is kept whole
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
				d.desk.Shown(s.is, now(), false)
			}
			s.damageAll()
		}
		d.stale = true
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
	if e.Kind != input.Devices {
		d.desk.Touched(time.Now())
	}
	switch e.Kind {
	case input.Motion:
		d.desk.Move(e.Micros, e.X, e.Y, e.RawX, e.RawY)
	case input.Place:
		// A tablet, or the mouse of a virtual machine: the screen it is set to.
		d.place(e)
	case input.Touch:
		// Apps that take touches are told of each finger; elsewhere one finger is the
		// mouse: it points, and holds the left button while down.
		s := d.screenOf(e.Screen)
		if s == nil {
			break
		}
		x, y := s.is.Onto(e.X, e.Y)
		if !d.desk.Touch(e, x, y) {
			break
		}
		if e.Phase != input.End {
			d.place(e)
		}
		if e.Phase != input.Update || e.Cancelled {
			d.desk.Button(e.Time, btnLeft, e.Phase == input.Begin)
		}
	case input.Button:
		d.desk.Button(e.Time, e.Code, e.Pressed)
	case input.Scroll:
		d.desk.Scroll(e)
	case input.Gesture:
		d.desk.Gesture(e)
	case input.Devices:
		if e.Tablet.ID != 0 {
			d.desk.Unplugged(e.Tablet.ID)
		}
	case input.Pen:
		if s := d.screenOf(e.Screen); s != nil {
			x, y := s.is.Onto(e.X, e.Y)
			d.desk.Pen(e, x, y)
		}
	case input.Key:
		if e.Pressed && e.Layout != "" {
			d.desk.UseLanguageOf(e.Layout) // this keyboard types in its own
		}
		if !d.keyHelp.On() {
			d.key(e)
			break
		}
		d.keys(d.keyHelp.Key(keyhelp.Key{Time: e.Time, Code: e.Code, Pressed: e.Pressed}))
	}
}

// keys are those sticky, slow and bounce keys let through.
func (d *display) keys(keys []keyhelp.Key) {
	for _, k := range keys {
		d.key(input.Event{Kind: input.Key, Time: k.Time, Code: k.Code, Pressed: k.Pressed})
	}
}

// key is a key as it is meant.
func (d *display) key(e input.Event) {
	if !d.shortcut(e) {
		d.desk.Key(e.Time, e.Code, e.Pressed)
		d.light()
	}
}

// btnLeft is the left mouse button, as a touch clicks it.
const btnLeft = 0x110

// screenOf is the screen a touchscreen or a tablet is set to, by its socket: the main
// one when it is set to none, or to one not there.
func (d *display) screenOf(name string) *screen {
	if len(d.screens) == 0 {
		return nil
	}
	for _, s := range d.screens {
		if name != "" && strings.EqualFold(s.is.Name, name) {
			return s
		}
	}
	return d.screens[0]
}

// place points at a place on a screen, from 0 to 1 of it.
func (d *display) place(e input.Event) {
	s := d.screenOf(e.Screen)
	if s == nil {
		return
	}
	x, y := s.is.Onto(e.X, e.Y)
	fromX, fromY := d.lastX, d.lastY
	if d.lastX, d.lastY = x, y; d.desk.Held() {
		d.desk.Move(uint64(e.Time)*1000, x-fromX, y-fromY, x-fromX, y-fromY)
	} else {
		d.desk.Point(e.Time, x, y)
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
	case e.Code == keyBackspace && !d.desk.Locked():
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

// start runs a program that shows its windows here, and says whether it started. over,
// if any, is called on another goroutine when the program has ended.
func (d *display) start(command []string, over func(error)) bool {
	command, err := talk.Expand(command)
	if err != nil {
		log.Print(err)
		return false
	}
	c := exec.Command(command[0], command[1:]...)
	own := slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, paint2d.EnvPaintMSAA+"=") })
	c.Env = append(own, "WAYLAND_DISPLAY="+d.desk.Server.Name, "XDG_SESSION_TYPE=wayland", "XDG_ACTIVATION_TOKEN="+d.desk.Pass())
	if d.x11 != nil {
		c.Env = append(c.Env, "DISPLAY="+d.x11.name)
	}
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		log.Print(err)
		return false
	}
	go func() {
		err := c.Wait()
		if over != nil {
			over(err)
		}
	}()
	return true
}

// now is the time on the machine's steady clock, in millionths of a second.
func now() int64 {
	var t syscall.Timespec
	syscall.Syscall(syscall.SYS_CLOCK_GETTIME, 1, uintptr(unsafe.Pointer(&t)), 0)
	return t.Nano() / 1e3
}
