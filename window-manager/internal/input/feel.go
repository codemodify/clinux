package input

import (
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/codemodify/alinux/system-config/devices"
	"github.com/codemodify/clinux/window-manager/internal/setup"
	dl "goframework.io/system-native-dl"
)

// The feel of a device is set with libinput's own settings, each as a key of the device
// files (setup.DeviceKeys). A device has only the keys of what it can do.
var feelNames = []string{"libinput_device_has_capability",
	"libinput_device_config_send_events_get_modes", "libinput_device_config_send_events_set_mode",
	"libinput_device_config_send_events_get_mode",
	"libinput_device_config_left_handed_is_available", "libinput_device_config_left_handed_get",
	"libinput_device_config_accel_is_available", "libinput_device_config_accel_get_speed",
	"libinput_device_config_accel_get_profiles", "libinput_device_config_accel_get_profile",
	"libinput_device_config_scroll_has_natural_scroll", "libinput_device_config_scroll_get_natural_scroll_enabled",
	"libinput_device_config_scroll_get_methods", "libinput_device_config_scroll_set_method",
	"libinput_device_config_scroll_get_method", "libinput_device_config_scroll_get_default_method",
	"libinput_device_config_middle_emulation_is_available", "libinput_device_config_middle_emulation_set_enabled",
	"libinput_device_config_middle_emulation_get_enabled", "libinput_device_config_middle_emulation_get_default_enabled",
	"libinput_device_config_tap_get_enabled", "libinput_device_config_tap_set_drag_enabled",
	"libinput_device_config_tap_get_drag_enabled", "libinput_device_config_tap_get_default_drag_enabled",
	"libinput_device_config_tap_set_drag_lock_enabled", "libinput_device_config_tap_get_drag_lock_enabled",
	"libinput_device_config_tap_get_default_drag_lock_enabled", "libinput_device_config_tap_set_button_map",
	"libinput_device_config_tap_get_button_map", "libinput_device_config_tap_get_default_button_map",
	"libinput_device_config_dwt_is_available", "libinput_device_config_dwt_get_enabled",
	"libinput_device_config_click_get_methods", "libinput_device_config_click_set_method",
	"libinput_device_config_click_get_method", "libinput_device_config_click_get_default_method",
	"libinput_device_config_rotation_is_available", "libinput_device_config_rotation_set_angle",
	"libinput_device_config_rotation_get_angle", "libinput_device_config_rotation_get_default_angle"}

// libinput's capabilities.
const (
	capKeyboard = 0
	capPointer  = 1
	capTouch    = 2
	capTablet   = 3
)

// libinput's numbers for its choices.
const (
	sendEnabled, sendDisabled, sendOffForMouse = 0, 1, 2
	profileFlat, profileAdaptive               = 1, 2
	scrollFingers, scrollEdge, scrollButton    = 1, 2, 4
	clickAreas, clickFingers                   = 1, 2
)

var scrollMethods = map[string]uint32{"none": 0, "fingers": scrollFingers, "edge": scrollEdge, "button": scrollButton}
var clickMethods = map[string]uint32{"none": 0, "areas": clickAreas, "fingers": clickFingers}

func word(m map[string]uint32, n uint32) string {
	for k, v := range m {
		if v == n {
			return k
		}
	}
	return "none"
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func (in *Input) flag(name string, device uintptr) bool { return int32(in.call(name, device)) != 0 }

// usual is what a device has without a file of its own: libinput's defaults, with what
// is set for all devices over them.
func (in *Input) usual(device uintptr) map[string]string {
	out := map[string]string{}
	pad := in.pad(device)
	modes := uint32(in.call("libinput_device_config_send_events_get_modes", device))
	if modes&sendDisabled != 0 {
		out["Enabled"] = "yes"
	}
	if modes&sendOffForMouse != 0 {
		out["MouseOff"] = "no"
	}
	if in.flag("libinput_device_config_left_handed_is_available", device) {
		out["LeftHanded"] = yesNo(in.set.LeftHanded)
	}
	if in.flag("libinput_device_config_accel_is_available", device) {
		out["Speed"] = strconv.Itoa(int(math.Round(in.set.Speed * 100)))
		if uint32(in.call("libinput_device_config_accel_get_profiles", device))&profileFlat != 0 {
			out["Flat"] = yesNo(in.set.Flat)
		}
	}
	if in.flag("libinput_device_config_scroll_has_natural_scroll", device) {
		out["Natural"] = yesNo(in.set.Natural)
		if pad {
			out["Natural"] = yesNo(in.set.PadNatural)
		}
	}
	if methods := uint32(in.call("libinput_device_config_scroll_get_methods", device)); methods != 0 {
		out["ScrollMethod"] = word(scrollMethods, uint32(in.call("libinput_device_config_scroll_get_default_method", device)))
	}
	if in.pointer(device) {
		out["ScrollSpeed"] = "1"
	}
	if in.flag("libinput_device_config_middle_emulation_is_available", device) {
		out["MiddleClick"] = yesNo(in.flag("libinput_device_config_middle_emulation_get_default_enabled", device))
	}
	if pad {
		out["Tap"] = yesNo(in.set.PadTap)
		out["TapDrag"] = yesNo(in.flag("libinput_device_config_tap_get_default_drag_enabled", device))
		out["TapLock"] = yesNo(in.flag("libinput_device_config_tap_get_default_drag_lock_enabled", device))
		out["TapButtons"] = map[bool]string{false: "lrm", true: "lmr"}[in.flag("libinput_device_config_tap_get_default_button_map", device)]
	}
	if in.flag("libinput_device_config_dwt_is_available", device) {
		out["TypingOff"] = yesNo(in.set.PadQuiet)
	}
	if methods := uint32(in.call("libinput_device_config_click_get_methods", device)); methods != 0 {
		out["ClickMethod"] = word(clickMethods, uint32(in.call("libinput_device_config_click_get_default_method", device)))
	}
	if in.flag("libinput_device_config_rotation_is_available", device) {
		out["Rotation"] = strconv.Itoa(int(uint32(in.call("libinput_device_config_rotation_get_default_angle", device))))
	}
	if in.absolute(device) {
		out["Screen"] = "" // the main one
	}
	if int32(in.call("libinput_device_has_capability", device, capTablet)) != 0 {
		out["PenPressure"], out["PenButton"], out["PenButton2"] = "usual", "right", "middle"
	}
	if int32(in.call("libinput_device_has_capability", device, capKeyboard)) != 0 && !in.pointer(device) {
		out["Layout"] = "" // the language in use, which Super+Space changes
	}
	return out
}

// absolute tells whether a device points at a place on a screen: a touchscreen, a
// drawing tablet.
func (in *Input) absolute(device uintptr) bool {
	return int32(in.call("libinput_device_has_capability", device, capTouch)) != 0 ||
		int32(in.call("libinput_device_has_capability", device, capTablet)) != 0
}

func (in *Input) pointer(device uintptr) bool {
	return int32(in.call("libinput_device_has_capability", device, capPointer)) != 0
}

// said is what the device files say of a device: the machine's
// (/etc/system-config/devices), then the person's own.
func (in *Input) said(device uintptr) (map[string]string, devices.InputDevice) {
	d, ok := devices.Root("").Input(dl.GoString(in.call("libinput_device_get_sysname", device)))
	if !ok {
		return nil, d
	}
	dirs := []string{devices.FilesDir}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, devices.UserDir))
	}
	files, err := devices.ReadFiles(dirs...)
	if err != nil {
		log.Printf("device files: %v", err)
	}
	return devices.Settings(files, d.Properties()), d
}

// wanted is what a device is to have: what it has without a file of its own, and what
// the files say over it, where it is a value the device can take.
func (in *Input) wanted(device uintptr) map[string]string {
	out := in.usual(device)
	said, d := in.said(device)
	if len(said) > 0 {
		log.Printf("%s (%s, %s): device files say %v", d.Event, d.Name, d.Kind, said)
	}
	for key, value := range said {
		if _, has := out[key]; has && setup.DeviceValue(key, value) {
			if key != "Screen" && key != "Layout" { // as they are: HDMI-A-1, fr(bepo)
				value = strings.ToLower(value)
			}
			out[key] = value
		}
	}
	return out
}

// configure sets up a device as it is wanted. Each of them ignores what it does not have.
func (in *Input) configure(device uintptr) {
	w := in.wanted(device)
	on := func(key string) uintptr {
		if setup.Yes(w[key]) {
			return 1
		}
		return 0
	}
	has := func(key string) bool { _, ok := w[key]; return ok }
	in.call("libinput_device_led_update", device, uintptr(in.lit))
	mode := uintptr(sendEnabled)
	if has("Enabled") && !setup.Yes(w["Enabled"]) {
		mode = sendDisabled
	} else if setup.Yes(w["MouseOff"]) {
		mode = sendOffForMouse
	}
	in.call("libinput_device_config_send_events_set_mode", device, mode)
	if has("LeftHanded") {
		in.call("libinput_device_config_left_handed_set", device, on("LeftHanded"))
	}
	if has("Natural") {
		in.call("libinput_device_config_scroll_set_natural_scroll_enabled", device, on("Natural"))
	}
	if has("Flat") {
		profile := uintptr(profileAdaptive)
		if setup.Yes(w["Flat"]) {
			profile = profileFlat
		}
		in.call("libinput_device_config_accel_set_profile", device, profile)
	}
	if has("Speed") {
		n, _ := strconv.Atoi(w["Speed"])
		f := dl.Frame{Fn: in.lib["libinput_device_config_accel_set_speed"]}
		f.Ints[0], f.Floats[0] = device, math.Float64bits(float64(n)/100)
		f.Call()
	}
	if has("ScrollMethod") {
		in.call("libinput_device_config_scroll_set_method", device, uintptr(scrollMethods[w["ScrollMethod"]]))
	}
	if has("MiddleClick") {
		in.call("libinput_device_config_middle_emulation_set_enabled", device, on("MiddleClick"))
	}
	if has("Tap") {
		in.call("libinput_device_config_tap_set_enabled", device, on("Tap"))
		in.call("libinput_device_config_tap_set_drag_enabled", device, on("TapDrag"))
		in.call("libinput_device_config_tap_set_drag_lock_enabled", device, on("TapLock"))
		in.call("libinput_device_config_tap_set_button_map", device, map[string]uintptr{"lrm": 0, "lmr": 1}[w["TapButtons"]])
	}
	if has("TypingOff") {
		in.call("libinput_device_config_dwt_set_enabled", device, on("TypingOff"))
	}
	if has("ClickMethod") {
		in.call("libinput_device_config_click_set_method", device, uintptr(clickMethods[w["ClickMethod"]]))
	}
	if has("Rotation") {
		n, _ := strconv.Atoi(w["Rotation"])
		in.call("libinput_device_config_rotation_set_angle", device, uintptr((n%360+360)%360))
	}
	in.screen[device] = w["Screen"]
	in.layout[device] = w["Layout"]
	if _, tablet := w["PenPressure"]; tablet {
		in.pens[device] = newPenFeel(w)
	}
	in.scroll[device] = 1
	if f, err := strconv.ParseFloat(w["ScrollSpeed"], 64); err == nil {
		in.scroll[device] = f
	}
}

// now is what a device has, as libinput says, in the keys of the device files.
func (in *Input) now(device uintptr) map[string]string {
	out := in.usual(device)
	mode := uint32(in.call("libinput_device_config_send_events_get_mode", device))
	for key := range out {
		switch key {
		case "Enabled":
			out[key] = yesNo(mode != sendDisabled)
		case "MouseOff":
			out[key] = yesNo(mode == sendOffForMouse)
		case "LeftHanded":
			out[key] = yesNo(in.flag("libinput_device_config_left_handed_get", device))
		case "Speed":
			out[key] = strconv.Itoa(int(math.Round(in.number("libinput_device_config_accel_get_speed", device) * 100)))
		case "Flat":
			out[key] = yesNo(uint32(in.call("libinput_device_config_accel_get_profile", device)) == profileFlat)
		case "Natural":
			out[key] = yesNo(in.flag("libinput_device_config_scroll_get_natural_scroll_enabled", device))
		case "ScrollMethod":
			out[key] = word(scrollMethods, uint32(in.call("libinput_device_config_scroll_get_method", device)))
		case "ScrollSpeed":
			out[key] = strconv.FormatFloat(in.scroll[device], 'f', -1, 64)
		case "MiddleClick":
			out[key] = yesNo(in.flag("libinput_device_config_middle_emulation_get_enabled", device))
		case "Tap":
			out[key] = yesNo(in.flag("libinput_device_config_tap_get_enabled", device))
		case "TapDrag":
			out[key] = yesNo(in.flag("libinput_device_config_tap_get_drag_enabled", device))
		case "TapLock":
			out[key] = yesNo(in.flag("libinput_device_config_tap_get_drag_lock_enabled", device))
		case "TapButtons":
			out[key] = map[bool]string{false: "lrm", true: "lmr"}[in.flag("libinput_device_config_tap_get_button_map", device)]
		case "TypingOff":
			out[key] = yesNo(in.flag("libinput_device_config_dwt_get_enabled", device))
		case "ClickMethod":
			out[key] = word(clickMethods, uint32(in.call("libinput_device_config_click_get_method", device)))
		case "Rotation":
			out[key] = strconv.Itoa(int(uint32(in.call("libinput_device_config_rotation_get_angle", device))))
		case "Screen":
			out[key] = in.screen[device]
		case "Layout":
			out[key] = in.layout[device]
		case "PenPressure", "PenButton", "PenButton2":
			out[key] = in.pens[device].said[key]
		}
	}
	return out
}

// Devices tells of the devices there are now, and how each is set.
func (in *Input) Devices() []setup.Device {
	var out []setup.Device
	in.do(func() {
		for device := range in.known {
			sysname := dl.GoString(in.call("libinput_device_get_sysname", device))
			d, _ := devices.Root("").Input(sysname)
			kind := d.Kind
			switch {
			case in.pad(device):
				kind = "touchpad"
			case kind == "" && int32(in.call("libinput_device_has_capability", device, capTouch)) != 0:
				kind = "touchscreen"
			case kind == "" && int32(in.call("libinput_device_has_capability", device, capTablet)) != 0:
				kind = "tablet"
			}
			out = append(out, setup.Device{Event: sysname, Name: dl.GoString(in.call("libinput_device_get_name", device)),
				Kind: kind, Vendor: d.Vendor, Product: d.Product, Bus: d.Bus, Now: in.now(device), Usual: in.usual(device)})
		}
	})
	setup.SortDevices(out)
	return out
}

// penFeel is how a drawing tablet's pens are taken: how hard they press, and what their
// two buttons do.
type penFeel struct {
	curve   float64   // the pressure is raised to it: below 1 a light touch counts more
	buttons [2]uint32 // what the lower and the upper button are; 0 for nothing
	said    map[string]string
	set     bool
}

const (
	btnStylus  = 0x14b // the lower button, a right click where an app has no pens
	btnStylus2 = 0x14c // the upper, a middle click
)

func newPenFeel(w map[string]string) penFeel {
	f := penFeel{curve: 1, said: map[string]string{}, set: true}
	for _, key := range []string{"PenPressure", "PenButton", "PenButton2"} {
		f.said[key] = w[key]
	}
	f.curve = map[string]float64{"soft": 0.6, "firm": 1.7}[w["PenPressure"]]
	if f.curve == 0 {
		f.curve = 1
	}
	as := map[string]uint32{"right": btnStylus, "middle": btnStylus2, "none": 0}
	for i, key := range []string{"PenButton", "PenButton2"} {
		code, ok := as[w[key]]
		if !ok {
			code = []uint32{btnStylus, btnStylus2}[i]
		}
		f.buttons[i] = code
	}
	return f
}

// feel makes a pen's event as its tablet is set: its pressure along the curve, its
// buttons as chosen. It tells whether the event is still one; a button set to do
// nothing is not.
func (f penFeel) feel(e *Event) bool {
	if !f.set {
		return true
	}
	if f.curve != 1 && e.Pressure > 0 {
		e.Pressure = math.Pow(e.Pressure, f.curve)
	}
	if e.Pen == PenButton && (e.Code == btnStylus || e.Code == btnStylus2) {
		e.Code = f.buttons[e.Code-btnStylus]
		return e.Code != 0
	}
	return true
}
