// Package input reads keyboards, mice and touchpads through libinput, the library every
// Linux desktop uses for the feel of touchpads and the speed of mice. It is loaded when
// the program starts.
package input

import (
	"errors"
	"fmt"
	"log"
	"os"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/codemodify/clinux/window-manager/internal/seat"
	"github.com/codemodify/clinux/window-manager/internal/setup"
	dl "goframework.io/system-native-dl"
)

type Kind int

const (
	Key     Kind = iota // Code, Pressed
	Motion              // X, Y: how far
	Place               // X, Y: where, from 0 to 1 of the screen
	Button              // Code, Pressed
	Scroll              // X, Y
	Devices             // a device came or went
	Gesture             // Gesture, Phase, Fingers; X, Y how far; Scale, Angle of a pinch
	Pen                 // Pen, Tool, Tablet; X, Y where, from 0 to 1 of the screen
	Touch               // Phase, Slot, Cancelled; X, Y where, from 0 to 1 of the screen
)

// What a pen did: came near or went (Pressed), touched or left (Pressed), moved, or a
// button of its own (Code, Pressed).
const (
	PenNear = iota
	PenTip
	PenMoved
	PenButton
)

// Gestures, and their phases.
const (
	Swipe = iota
	Pinch
	Hold
)

const (
	Begin = iota
	Update
	End
)

type Event struct {
	Kind       Kind
	Time       uint32 // milliseconds
	Code       uint32
	Pressed    bool
	X, Y       float64
	RawX, RawY float64 // of Motion: what the mouse itself moved
	Micros     uint64  // of Motion: the time in millionths of a second
	Source     int     // of Scroll: one of the three below
	Across     bool    // Scroll sideways was told, even if it is 0: fingers came to rest
	Along      bool    // the same for up and down
	Gesture    int     // of Gesture: Swipe, Pinch or Hold
	Phase      int     // Begin, Update or End
	Fingers    int
	Cancelled  bool    // of End: the fingers did something else after all
	Scale      float64 // of a pinch: how far apart the fingers are, from 1 at the beginning
	Angle      float64 // of a pinch: degrees turned since the last update
	Pen        int     // of Pen: PenNear, PenTip, PenMoved or PenButton
	Tool       Tool
	Tablet     Tablet
	Pressure   float64 // from 0 to 1
	Distance   float64 // from 0 to 1
	TiltX      float64 // degrees
	TiltY      float64
	Slot       int    // of Touch: which finger, from 0
	Screen     string // of Place, Pen and Touch: the screen the device is set to; "" the main one
	Layout     string // of Key: the language the keyboard types in; "" the one in use
}

// Tool is what touches a tablet: a pen, its eraser, a brush and the like.
type Tool struct {
	ID       uintptr // the same for the same tool
	Type     int     // as tablet-v2 counts: 0x140 a pen, 0x141 an eraser, and so on
	Serial   uint64
	Pressure bool
	Tilt     bool
	Distance bool
}

// Tablet is the device it is used on.
type Tablet struct {
	ID              uintptr
	Name            string
	Vendor, Product uint32
}

const (
	Wheel  = iota // X and Y count 120 for each step
	Finger        // ends with a 0
	Other
)

// Input is the devices of a seat.
type Input struct {
	Events chan Event

	seat    *seat.Seat
	lib     map[string]uintptr
	udev    uintptr
	context uintptr
	fd      int
	files   map[int]device
	orders  chan order
	wake    [2]int
	done    chan struct{}

	known  map[uintptr]bool    // libinput's devices
	scroll map[uintptr]float64 // how much more each scrolls than libinput says
	screen map[uintptr]string  // the screen a touchscreen or a tablet is set to; "" the main one
	layout map[uintptr]string  // the language a keyboard types in; "" the one in use
	pens   map[uintptr]penFeel // how a drawing tablet's pens press and what their buttons do
	set    setup.Input
	lit    int
	pads   atomic.Int32
}

type device struct {
	file         *os.File
	major, minor uint32
}

type order struct {
	fn   func()
	done chan struct{}
}

// libinput keeps this address: the functions it opens and closes devices with.
var functions [2]uintptr

// The one reader; libinput's calls back into Go find it here.
var current *Input

var names = []string{"libinput_udev_create_context", "libinput_udev_assign_seat", "libinput_unref",
	"libinput_get_fd", "libinput_dispatch", "libinput_get_event", "libinput_event_destroy", "libinput_event_get_type",
	"libinput_suspend", "libinput_resume",
	"libinput_event_get_keyboard_event", "libinput_event_keyboard_get_time", "libinput_event_keyboard_get_key",
	"libinput_event_keyboard_get_key_state", "libinput_event_keyboard_get_seat_key_count",
	"libinput_event_get_pointer_event", "libinput_event_pointer_get_time", "libinput_event_pointer_get_dx",
	"libinput_event_pointer_get_dx_unaccelerated", "libinput_event_pointer_get_dy_unaccelerated", "libinput_event_pointer_get_time_usec",
	"libinput_event_pointer_get_dy", "libinput_event_pointer_get_absolute_x_transformed",
	"libinput_event_pointer_get_absolute_y_transformed", "libinput_event_pointer_get_button",
	"libinput_event_pointer_get_button_state", "libinput_event_pointer_get_seat_button_count",
	"libinput_event_pointer_has_axis", "libinput_event_pointer_get_scroll_value", "libinput_event_pointer_get_scroll_value_v120",
	"libinput_event_get_device", "libinput_device_ref", "libinput_device_unref",
	"libinput_device_config_tap_get_finger_count", "libinput_device_config_tap_set_enabled",
	"libinput_device_config_dwt_set_enabled", "libinput_device_config_left_handed_set",
	"libinput_device_config_scroll_set_natural_scroll_enabled", "libinput_device_config_accel_set_profile",
	"libinput_device_config_accel_set_speed", "libinput_device_led_update",
	"libinput_event_get_gesture_event", "libinput_event_gesture_get_time", "libinput_event_gesture_get_finger_count",
	"libinput_event_gesture_get_cancelled", "libinput_event_gesture_get_dx", "libinput_event_gesture_get_dy",
	"libinput_event_gesture_get_scale", "libinput_event_gesture_get_angle_delta",
	"libinput_event_get_tablet_tool_event", "libinput_event_tablet_tool_get_time", "libinput_event_tablet_tool_get_x_transformed",
	"libinput_event_tablet_tool_get_y_transformed", "libinput_event_tablet_tool_get_pressure", "libinput_event_tablet_tool_get_distance",
	"libinput_event_tablet_tool_get_tilt_x", "libinput_event_tablet_tool_get_tilt_y", "libinput_event_tablet_tool_get_proximity_state",
	"libinput_event_tablet_tool_get_tip_state", "libinput_event_tablet_tool_get_button", "libinput_event_tablet_tool_get_button_state",
	"libinput_event_tablet_tool_get_tool", "libinput_tablet_tool_get_type", "libinput_tablet_tool_get_serial",
	"libinput_tablet_tool_has_pressure", "libinput_tablet_tool_has_tilt", "libinput_tablet_tool_has_distance",
	"libinput_device_get_name", "libinput_device_get_id_vendor", "libinput_device_get_id_product",
	"libinput_device_get_sysname", "libinput_event_get_touch_event", "libinput_event_touch_get_time",
	"libinput_event_touch_get_seat_slot", "libinput_event_touch_get_x_transformed", "libinput_event_touch_get_y_transformed"}

// Open starts reading every device of the seat.
func Open(s *seat.Seat) (*Input, error) {
	if current != nil {
		return nil, errors.New("input is already open")
	}
	in := &Input{Events: make(chan Event, 1024), seat: s, lib: map[string]uintptr{}, files: map[int]device{},
		orders: make(chan order), done: make(chan struct{}),
		known: map[uintptr]bool{}, scroll: map[uintptr]float64{}, screen: map[uintptr]string{}, layout: map[uintptr]string{}, pens: map[uintptr]penFeel{}, set: setup.Usual}
	library, err := dl.Open("libinput.so.10")
	if err != nil {
		return nil, err
	}
	for _, name := range append(names, feelNames...) {
		if in.lib[name] = library.Symbol(name); in.lib[name] == 0 {
			return nil, fmt.Errorf("libinput has no %s", name)
		}
	}
	udev, err := dl.Open("libudev.so.1")
	if err != nil {
		return nil, err
	}
	if functions[0], err = dl.NewCallback(func(a *dl.CallbackArgs) {
		a.R1 = uintptr(current.open(dl.GoString(a.Ints[0]), int(int32(a.Ints[1]))))
	}); err != nil {
		return nil, err
	}
	if functions[1], err = dl.NewCallback(func(a *dl.CallbackArgs) { current.close(int(int32(a.Ints[0]))) }); err != nil {
		return nil, err
	}
	if err := syscall.Pipe2(in.wake[:], syscall.O_CLOEXEC|syscall.O_NONBLOCK); err != nil {
		return nil, err
	}
	in.udev = dl.Call(udev.Symbol("udev_new"))
	current = in
	ready := make(chan error)
	go in.read(ready)
	if err := <-ready; err != nil {
		current = nil
		return nil, err
	}
	return in, nil
}

func (in *Input) call(name string, args ...uintptr) uintptr { return dl.Call(in.lib[name], args...) }

func (in *Input) number(name string, args ...uintptr) float64 {
	f := dl.Frame{Fn: in.lib[name]}
	copy(f.Ints[:], args)
	f.Call()
	return f.Float64()
}

func (in *Input) open(path string, flags int) int32 {
	major, minor, err := seat.Number(path)
	if err != nil {
		return -int32(syscall.ENODEV)
	}
	file, _, err := in.seat.Take(path)
	if err != nil {
		log.Printf("input: %v", err)
		return -int32(syscall.EACCES)
	}
	fd := int(file.Fd())
	syscall.SetNonblock(fd, flags&syscall.O_NONBLOCK != 0)
	in.files[fd] = device{file, major, minor}
	return int32(fd)
}

func (in *Input) close(fd int) {
	d, ok := in.files[fd]
	if !ok {
		return
	}
	delete(in.files, fd)
	d.file.Close()
	if err := in.seat.Return(d.major, d.minor); err != nil {
		log.Printf("input: give back a device: %v", err)
	}
}

type pollFD struct {
	fd      int32
	events  int16
	revents int16
}

// read owns libinput, which is not made for several threads.
func (in *Input) read(ready chan error) {
	runtime.LockOSThread()
	defer close(in.done)
	in.context = in.call("libinput_udev_create_context", uintptr(unsafe.Pointer(&functions)), 0, in.udev)
	if in.context == 0 {
		ready <- errors.New("libinput did not start")
		return
	}
	name := dl.CString("seat0")
	if int32(in.call("libinput_udev_assign_seat", in.context, uintptr(unsafe.Pointer(name)))) != 0 {
		ready <- errors.New("libinput found no seat")
		return
	}
	runtime.KeepAlive(name)
	in.fd = int(int32(in.call("libinput_get_fd", in.context)))
	ready <- nil
	const readable = 1
	for {
		in.drain()
		fds := [2]pollFD{{int32(in.fd), readable, 0}, {int32(in.wake[0]), readable, 0}}
		_, _, e := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&fds)), 2, 0, 0, 0, 0)
		if e != 0 && e != syscall.EINTR {
			log.Printf("input: wait: %v", e)
			return
		}
		if fds[1].revents != 0 {
			var b [16]byte
			syscall.Read(in.wake[0], b[:])
			select {
			case o := <-in.orders:
				o.fn()
				close(o.done)
				if in.context == 0 {
					return
				}
			case <-time.After(time.Second):
			}
		}
	}
}

// do runs fn where libinput is used.
func (in *Input) do(fn func()) {
	syscall.Write(in.wake[1], []byte{0})
	o := order{fn, make(chan struct{})}
	select {
	case in.orders <- o:
		<-o.done
	case <-in.done:
	}
}

// Set says how the devices behave, those here and those to come.
func (in *Input) Set(s setup.Input) {
	in.do(func() {
		in.set = s
		for d := range in.known {
			in.configure(d)
		}
	})
}

// Light lights keyboards: 1 for Num Lock, 2 for Caps Lock, 4 for Scroll Lock.
func (in *Input) Light(which int) {
	in.do(func() {
		in.lit = which
		for d := range in.known {
			in.call("libinput_device_led_update", d, uintptr(which))
		}
	})
}

// Touchpad says whether there is one.
func (in *Input) Touchpad() bool { return in.pads.Load() > 0 }

func (in *Input) pad(device uintptr) bool {
	return int32(in.call("libinput_device_config_tap_get_finger_count", device)) > 0
}

// Suspend gives all devices back while another console is in front.
func (in *Input) Suspend() { in.do(func() { in.call("libinput_suspend", in.context) }) }

// Resume takes them again.
func (in *Input) Resume() { in.do(func() { in.call("libinput_resume", in.context) }) }

// Close ends reading.
func (in *Input) Close() {
	in.do(func() {
		in.call("libinput_unref", in.context)
		in.context = 0
	})
	current = nil
}

func (in *Input) drain() {
	in.call("libinput_dispatch", in.context)
	for {
		e := in.call("libinput_get_event", in.context)
		if e == 0 {
			return
		}
		if event, ok := in.event(e); ok {
			in.Events <- event
		}
		in.call("libinput_event_destroy", e)
	}
}

func (in *Input) event(e uintptr) (Event, bool) {
	kind := int32(in.call("libinput_event_get_type", e))
	switch {
	case kind == 1:
		d := in.call("libinput_device_ref", in.call("libinput_event_get_device", e))
		in.known[d] = true
		if in.pad(d) {
			in.pads.Add(1)
		}
		in.configure(d)
		return Event{Kind: Devices}, true
	case kind == 2:
		d := in.call("libinput_event_get_device", e)
		if in.known[d] {
			if in.pad(d) {
				in.pads.Add(-1)
			}
			delete(in.known, d)
			delete(in.scroll, d)
			delete(in.screen, d)
			delete(in.layout, d)
			delete(in.pens, d)
			in.call("libinput_device_unref", d)
		}
		return Event{Kind: Devices, Tablet: Tablet{ID: d}}, true // Tablet: what went
	case kind == 300:
		k := in.call("libinput_event_get_keyboard_event", e)
		pressed := int32(in.call("libinput_event_keyboard_get_key_state", k)) == 1
		held := uint32(in.call("libinput_event_keyboard_get_seat_key_count", k))
		// The same key on two keyboards counts once.
		return Event{Kind: Key, Time: uint32(in.call("libinput_event_keyboard_get_time", k)),
			Code: uint32(in.call("libinput_event_keyboard_get_key", k)), Pressed: pressed,
			Layout: in.layout[in.call("libinput_event_get_device", e)]}, pressed && held == 1 || !pressed && held == 0
	case kind >= 800 && kind <= 807:
		return in.gesture(e, int(kind-800)), true
	case kind >= 600 && kind <= 603:
		ev := in.pen(e, int(kind-600))
		d := in.call("libinput_event_get_device", e)
		ev.Screen = in.screen[d]
		return ev, in.pens[d].feel(&ev)
	case kind >= 500 && kind <= 503:
		return in.touch(e, int(kind-500)), true
	case kind < 400 || kind > 406:
		return Event{}, false
	}
	p := in.call("libinput_event_get_pointer_event", e)
	ev := Event{Time: uint32(in.call("libinput_event_pointer_get_time", p))}
	switch kind {
	case 400:
		ev.Kind, ev.X, ev.Y = Motion, in.number("libinput_event_pointer_get_dx", p), in.number("libinput_event_pointer_get_dy", p)
		ev.RawX, ev.RawY = in.number("libinput_event_pointer_get_dx_unaccelerated", p), in.number("libinput_event_pointer_get_dy_unaccelerated", p)
		ev.Micros = uint64(in.call("libinput_event_pointer_get_time_usec", p))
	case 401:
		ev.Kind = Place
		ev.Screen = in.screen[in.call("libinput_event_get_device", e)]
		ev.X = in.number("libinput_event_pointer_get_absolute_x_transformed", p, 1)
		ev.Y = in.number("libinput_event_pointer_get_absolute_y_transformed", p, 1)
	case 402:
		ev.Kind, ev.Code = Button, uint32(in.call("libinput_event_pointer_get_button", p))
		ev.Pressed = int32(in.call("libinput_event_pointer_get_button_state", p)) == 1
		held := uint32(in.call("libinput_event_pointer_get_seat_button_count", p))
		return ev, ev.Pressed && held == 1 || !ev.Pressed && held == 0
	case 404, 405, 406:
		ev.Kind, ev.Source = Scroll, int(kind-404)
		value := "libinput_event_pointer_get_scroll_value"
		if ev.Source == Wheel {
			value = "libinput_event_pointer_get_scroll_value_v120"
		}
		ev.Along = int32(in.call("libinput_event_pointer_has_axis", p, 0)) != 0
		ev.Across = int32(in.call("libinput_event_pointer_has_axis", p, 1)) != 0
		if ev.Along {
			ev.Y = in.number(value, p, 0)
		}
		if ev.Across {
			ev.X = in.number(value, p, 1)
		}
		if f, ok := in.scroll[in.call("libinput_event_get_device", e)]; ok && f > 0 {
			ev.X, ev.Y = ev.X*f, ev.Y*f
		}
	default:
		return ev, false // the older form of scrolling, sent beside the new one
	}
	return ev, true
}

// touch reads a touchscreen's finger; n is libinput's kind: down, up, motion, cancel.
func (in *Input) touch(e uintptr, n int) Event {
	t := in.call("libinput_event_get_touch_event", e)
	ev := Event{Kind: Touch, Time: uint32(in.call("libinput_event_touch_get_time", t)),
		Slot: int(int32(in.call("libinput_event_touch_get_seat_slot", t))), Phase: []int{Begin, End, Update, End}[n], Cancelled: n == 3,
		Screen: in.screen[in.call("libinput_event_get_device", e)]}
	if n == 0 || n == 2 { // only these have a place
		ev.X = in.number("libinput_event_touch_get_x_transformed", t, 1)
		ev.Y = in.number("libinput_event_touch_get_y_transformed", t, 1)
	}
	return ev
}

// gesture reads a touchpad's gesture; n counts libinput's kinds from the swipe's beginning.
func (in *Input) gesture(e uintptr, n int) Event {
	g := in.call("libinput_event_get_gesture_event", e)
	ev := Event{Kind: Gesture, Time: uint32(in.call("libinput_event_gesture_get_time", g)),
		Fingers: int(int32(in.call("libinput_event_gesture_get_finger_count", g)))}
	if n < 6 {
		ev.Gesture, ev.Phase = n/3, n%3
	} else {
		ev.Gesture, ev.Phase = Hold, (n-6)*End
	}
	switch {
	case ev.Phase == End:
		ev.Cancelled = int32(in.call("libinput_event_gesture_get_cancelled", g)) != 0
	case ev.Phase == Update:
		ev.X, ev.Y = in.number("libinput_event_gesture_get_dx", g), in.number("libinput_event_gesture_get_dy", g)
		if ev.Gesture == Pinch {
			ev.Scale, ev.Angle = in.number("libinput_event_gesture_get_scale", g), in.number("libinput_event_gesture_get_angle_delta", g)
		}
	}
	return ev
}

// pen reads a tablet's tool; n is libinput's kind: moved, near, tip, button.
func (in *Input) pen(e uintptr, n int) Event {
	t := in.call("libinput_event_get_tablet_tool_event", e)
	ev := Event{Kind: Pen, Time: uint32(in.call("libinput_event_tablet_tool_get_time", t)),
		Pen: []int{PenMoved, PenNear, PenTip, PenButton}[n]}
	ev.X = in.number("libinput_event_tablet_tool_get_x_transformed", t, 1)
	ev.Y = in.number("libinput_event_tablet_tool_get_y_transformed", t, 1)
	ev.Pressure = in.number("libinput_event_tablet_tool_get_pressure", t)
	ev.Distance = in.number("libinput_event_tablet_tool_get_distance", t)
	ev.TiltX = in.number("libinput_event_tablet_tool_get_tilt_x", t)
	ev.TiltY = in.number("libinput_event_tablet_tool_get_tilt_y", t)
	switch ev.Pen {
	case PenNear:
		ev.Pressed = int32(in.call("libinput_event_tablet_tool_get_proximity_state", t)) == 1
	case PenTip:
		ev.Pressed = int32(in.call("libinput_event_tablet_tool_get_tip_state", t)) == 1
	case PenButton:
		ev.Code = uint32(in.call("libinput_event_tablet_tool_get_button", t))
		ev.Pressed = int32(in.call("libinput_event_tablet_tool_get_button_state", t)) == 1
	}
	tool := in.call("libinput_event_tablet_tool_get_tool", t)
	types := []int{0x140, 0x140, 0x141, 0x142, 0x143, 0x144, 0x146, 0x147, 0x140} // libinput's, from 1, as tablet-v2's
	kind := int(int32(in.call("libinput_tablet_tool_get_type", tool)))
	ev.Tool = Tool{ID: tool, Type: types[min(max(kind, 0), len(types)-1)], Serial: uint64(in.call("libinput_tablet_tool_get_serial", tool)),
		Pressure: in.call("libinput_tablet_tool_has_pressure", tool)&1 != 0, Tilt: in.call("libinput_tablet_tool_has_tilt", tool)&1 != 0,
		Distance: in.call("libinput_tablet_tool_has_distance", tool)&1 != 0}
	d := in.call("libinput_event_get_device", e)
	ev.Tablet = Tablet{ID: d, Name: dl.GoString(in.call("libinput_device_get_name", d)),
		Vendor: uint32(in.call("libinput_device_get_id_vendor", d)), Product: uint32(in.call("libinput_device_get_id_product", d))}
	return ev
}
