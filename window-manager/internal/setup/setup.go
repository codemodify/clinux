// Package setup decides how screens are set up: from what their owner wants, and where
// nothing was said from what the screens are.
package setup

import (
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/language"
	"github.com/codemodify/clinux/window-manager/internal/link"
)

// Screen is how a screen is set up, in the form that system-config has too.
type Screen struct {
	On       bool    `json:"on"`
	Mode     string  `json:"mode"` // 1920x1080@60.00
	Scale    float64 `json:"scale"`
	X        int     `json:"x"`
	Y        int     `json:"y"`
	Rotation int     `json:"rotation"` // quarter turns
	// Main is the screen the pointer starts on, shown first over remote graphics.
	// Without one, the machine's own screen is.
	Main bool `json:"main,omitempty"`
}

// Input is how mice, touchpads and keyboards behave.
type Input struct {
	Speed       float64 `json:"speed"` // -1 to 1
	Flat        bool    `json:"flat"`  // the same distance at any speed
	LeftHanded  bool    `json:"left_handed"`
	Natural     bool    `json:"natural"`
	PadTap      bool    `json:"pad_tap"`
	PadNatural  bool    `json:"pad_natural"`
	PadQuiet    bool    `json:"pad_quiet"` // off while typing
	RepeatRate  int     `json:"repeat_rate"`
	RepeatDelay int     `json:"repeat_delay"`
	NumLock     bool    `json:"num_lock"`
	// NumLockLast has Num Lock as it was when the desktop ended, in the place of NumLock.
	NumLockLast bool `json:"num_lock_last,omitempty"`
	NoRepeat    bool `json:"no_repeat,omitempty"` // held keys do not repeat
	// Model is the kind of keyboard, as "pc105"; "" is the machine's.
	Model string `json:"model,omitempty"`
	// PointerSize is how much larger than usual the pointer is drawn: 0 or 1 is usual.
	PointerSize float64 `json:"pointer_size,omitempty"`
	// Languages can be typed in besides those of the machine's keyboard.
	Languages []string `json:"languages,omitempty"`
	// StickyKeys holds Shift, Ctrl, Alt or Super pressed alone for the next key.
	StickyKeys bool `json:"sticky_keys,omitempty"`
	// SlowKeys is how long, in milliseconds, a key is held before it counts; 0 is at once.
	SlowKeys int `json:"slow_keys,omitempty"`
	// BounceKeys is how long, in milliseconds, after a key is let go pressing it again
	// is left out; 0 is never.
	BounceKeys int `json:"bounce_keys,omitempty"`
}

// Usual is how they behave until something else is wanted.
var Usual = Input{PadTap: true, PadNatural: true, PadQuiet: true, RepeatRate: 25, RepeatDelay: 600}

// Idle is what happens when nobody touches the machine, in minutes; 0 is never.
type Idle struct {
	Lock int `json:"lock"`
	Dark int `json:"dark"`
}

// UsualIdle holds until something else is wanted.
var UsualIdle = Idle{Lock: 10, Dark: 15}

// Effects are how windows come and go. The cube turns between workspaces in the place of
// sliding.
type Effects struct {
	Fade   bool `json:"fade"`   // windows that come are faded in
	Slide  bool `json:"slide"`  // workspaces slide sideways
	Cube   bool `json:"cube"`   // workspaces turn as the sides of a cube
	Wobbly bool `json:"wobbly"` // a window that is dragged wobbles
	// Vertical turns the cube up and down: the next workspace comes from below.
	Vertical bool `json:"vertical,omitempty"`
	// Genie pours a window put away into its picture on the dock; else it shrinks there.
	Genie bool `json:"genie,omitempty"`
}

// UsualEffects hold until something else is wanted.
var UsualEffects = Effects{Fade: true, Slide: true}

// Wanted is what the owner has set. Screens are named by "desc:" and their model, or by
// their socket.
type Wanted struct {
	Screens map[string]Screen `json:"screens,omitempty"`
	Input   *Input            `json:"input,omitempty"`
	Idle    *Idle             `json:"idle,omitempty"`
	Effects *Effects          `json:"effects,omitempty"`
	// Wallpaper is what is behind the windows; nil is the desktop's own picture.
	Wallpaper *Wallpaper `json:"wallpaper,omitempty"`
	// Night makes the screens warmer in the evening; nil is never.
	Night *Night `json:"night,omitempty"`
	// Remote shows the desktop to others; nil is to nobody.
	Remote *Remote `json:"remote,omitempty"`
	// Frames are how windows whose title bar is ours are framed; nil is our own.
	Frames *Frames `json:"frames,omitempty"`
	// Keys are the shortcuts changed; nil is the desktop's own.
	Keys *link.Keys `json:"keys,omitempty"`
	// Arrange is how a workspace arranges its windows at first: "" floating, "tile",
	// "strip" or "stages".
	Arrange string `json:"arrange,omitempty"`
	// Colours change every colour on the screens, for those who see some badly; nil is
	// as they are.
	Colours *Colours `json:"colours,omitempty"`
}

// Colours is a colour filter: one of Filters, by name.
type Colours struct {
	Filter string `json:"filter,omitempty"`
}

// Filters are the colour filters there are: greys, the colours turned round, and those
// that move the colours a kind of colour blindness mixes up to ones it tells apart.
var Filters = []string{"grey", "invert", "protanopia", "deuteranopia", "tritanopia"}

// seen is how each kind of colour blindness sees red, green and blue: Machado, Oliveira
// and Fernandes, 2009, at full severity.
var seen = map[string][9]float64{
	"protanopia":   {0.152286, 1.052583, -0.204868, 0.114503, 0.786281, 0.099216, -0.003882, -0.048116, 1.051998},
	"deuteranopia": {0.367322, 0.860646, -0.227968, 0.280085, 0.672501, 0.047413, -0.011820, 0.042940, 0.968881},
	"tritanopia":   {1.255528, -0.076749, -0.178779, -0.078411, 0.930809, 0.147602, 0.004733, 0.691367, 0.303900},
}

// Matrix is what the filter makes of red, green and blue, by rows, and whether the
// colours are then turned round (1 - each).
func (c Colours) Matrix() (m [9]float64, invert bool) {
	m = [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1}
	switch c.Filter {
	case "grey": // as bright as each colour looks
		for row := range 3 {
			m[row*3], m[row*3+1], m[row*3+2] = 0.2126, 0.7152, 0.0722
		}
	case "invert":
		invert = true
	default:
		s, ok := seen[c.Filter]
		if !ok {
			break
		}
		// What is lost, moved to where it is seen: the lost red into green and
		// blue (daltonising).
		shift := [9]float64{0, 0, 0, 0.7, 1, 0, 0.7, 0, 1}
		var lost [9]float64
		for i := range 9 {
			lost[i] = m[i] - s[i]
		}
		for row := range 3 {
			for col := range 3 {
				for k := range 3 {
					m[row*3+col] += shift[row*3+k] * lost[k*3+col]
				}
			}
		}
	}
	return m, invert
}

// Frames are the look of the frames round windows: their border, title bar and buttons.
// The apps draw what is inside.
type Frames struct {
	// Look is the name of one of goframework's looks ("win95", "aqua"); empty is the
	// desktop's own glass title bar.
	Look string `json:"look,omitempty"`
}

// Remote is the desktop shown over the network.
type Remote struct {
	// VNC lets VNC viewers see the main screen and use it, with the password, on
	// VNCPort. VNC counts only the first 8 letters of a password, and encrypts nothing.
	VNC bool `json:"vnc"`
	// RDP lets Remote Desktop clients in on RDPPort, by TLS, with the same password.
	RDP      bool   `json:"rdp,omitempty"`
	Password string `json:"password,omitempty"`
}

// RDPPort is the port of Remote Desktop.
const RDPPort = 3389

// VNCPort is the port VNC viewers connect to: display :0's.
const VNCPort = 5900

// Night is night light: the screens show less blue, as warm as a light of Warmth kelvin,
// from From to To ("20:00" to "07:00"); with neither, all day.
type Night struct {
	Warmth int    `json:"warmth"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
}

// minutes is a time of day "15:04" as minutes after midnight.
func minutes(clock string) (int, bool) {
	t, err := time.Parse("15:04", clock)
	return t.Hour()*60 + t.Minute(), err == nil
}

// On says whether night light is on at the time.
func (n Night) On(now time.Time) bool {
	from, ok1 := minutes(n.From)
	to, ok2 := minutes(n.To)
	if !ok1 || !ok2 || from == to {
		return true
	}
	m := now.Hour()*60 + now.Minute()
	if from < to {
		return m >= from && m < to
	}
	return m >= from || m < to // over midnight
}

// Gains are how bright red, green and blue are, from 0 to 1, for a light of k kelvin
// against daylight (6500 K): Tanner Helland's fit of the black body's colours.
func Gains(k int) (r, g, b float64) {
	if k >= 6500 || k <= 0 {
		return 1, 1, 1
	}
	fit := func(t float64) (g, b float64) {
		g = (99.4708025861*math.Log(t) - 161.1195681661) / 255
		if t > 19 {
			b = (138.5177312231*math.Log(t-10) - 305.0447927307) / 255
		}
		return g, b
	}
	g, b = fit(float64(max(k, 1000)) / 100)
	// Daylight by the same fit is not quite white: as it, all three are 1.
	g65, b65 := fit(65)
	clamp := func(v float64) float64 { return min(max(v, 0), 1) }
	return 1, clamp(g / g65), clamp(b / b65)
}

// Wallpaper is a picture, or a plain colour when Color is set: "#203040".
type Wallpaper struct {
	File  string `json:"file,omitempty"`
	Color string `json:"color,omitempty"`
}

// RGB is the plain colour, from 0 to 1, and whether there is one.
func (w Wallpaper) RGB() (r, g, b float32, ok bool) {
	var x, y, z uint8
	if n, err := fmt.Sscanf(w.Color, "#%02x%02x%02x", &x, &y, &z); err != nil || n != 3 || len(w.Color) != 7 {
		return 0, 0, 0, false
	}
	return float32(x) / 255, float32(y) / 255, float32(z) / 255, true
}

// Check says what cannot be meant.
func (w Wanted) Check() error {
	if !slices.Contains([]string{"", "tile", "strip", "stages"}, w.Arrange) {
		return fmt.Errorf("windows can not be arranged as %q", w.Arrange)
	}
	for name, s := range w.Screens {
		if s.On && !(s.Scale >= .5 && s.Scale <= 10) {
			return fmt.Errorf("%s: a scale of %v", name, s.Scale)
		}
		if s.Rotation < 0 || s.Rotation > 3 {
			return fmt.Errorf("%s: %d quarter turns", name, s.Rotation)
		}
		if far := 1 << 20; s.X > far || s.X < -far || s.Y > far || s.Y < -far {
			return fmt.Errorf("%s: too far away", name)
		}
	}
	if i := w.Input; i != nil && (i.SlowKeys < 0 || i.SlowKeys > 5000 || i.BounceKeys < 0 || i.BounceKeys > 5000) {
		return fmt.Errorf("slow keys of %d ms, bounce keys of %d: each from 0 to 5000", i.SlowKeys, i.BounceKeys)
	}
	if c := w.Colours; c != nil && c.Filter != "" && !slices.Contains(Filters, c.Filter) {
		return fmt.Errorf("there is no colour filter %q", c.Filter)
	}
	if r := w.Remote; r != nil && (r.VNC || r.RDP) && r.Password == "" {
		return errors.New("showing the desktop needs a password")
	}
	if n := w.Night; n != nil {
		if n.Warmth < 1000 || n.Warmth > 6500 {
			return fmt.Errorf("night light of %d kelvin", n.Warmth)
		}
		_, from := minutes(n.From)
		_, to := minutes(n.To)
		if (n.From != "" || n.To != "") && !(from && to) {
			return fmt.Errorf("night light from %q to %q", n.From, n.To)
		}
	}
	if p := w.Wallpaper; p != nil {
		if _, _, _, ok := p.RGB(); p.Color != "" && !ok {
			return fmt.Errorf("%q is no colour", p.Color)
		}
		if p.File != "" && !strings.HasPrefix(p.File, "/") {
			return fmt.Errorf("the picture %q is not a full path", p.File)
		}
	}
	if i := w.Input; i != nil {
		if !(i.Speed >= -1 && i.Speed <= 1) {
			return fmt.Errorf("a mouse speed of %v", i.Speed)
		}
		if i.RepeatRate < 0 || i.RepeatRate > 1000 || i.RepeatDelay < 0 || i.RepeatDelay > 60000 {
			return fmt.Errorf("keys repeating %d times a second after %d ms", i.RepeatRate, i.RepeatDelay)
		}
		if i.PointerSize < 0 || i.PointerSize > 4 {
			return fmt.Errorf("a pointer %v times its size", i.PointerSize)
		}
		if i.Model != "" && (!language.Valid(i.Model) || strings.Contains(i.Model, ":")) {
			return fmt.Errorf("%q is no keyboard", i.Model)
		}
		if len(i.Languages) > 100 {
			return fmt.Errorf("%d languages", len(i.Languages))
		}
		for _, l := range i.Languages {
			if !language.Valid(l) {
				return fmt.Errorf("%q is no language", l)
			}
		}
	}
	if i := w.Idle; i != nil && (i.Lock < 0 || i.Dark < 0 || i.Lock > 1e6 || i.Dark > 1e6) {
		return fmt.Errorf("locking after %d minutes, dark after %d", i.Lock, i.Dark)
	}
	return nil
}

// Monitor is a connected screen.
type Monitor struct {
	Name, Model       string // the socket; what it is, "" if not known
	Modes             []string
	Preferred         string
	WidthMM, HeightMM int
}

func (m Monitor) wanted(w Wanted, twins bool) (Screen, bool) {
	if m.Model != "" && !twins {
		if s, ok := w.Screens["desc:"+m.Model]; ok {
			return s, true
		}
	}
	s, ok := w.Screens[m.Name]
	return s, ok
}

// Size takes a mode apart.
func Size(mode string) (size image.Point, rate float64) {
	fmt.Sscanf(mode, "%dx%d@%f", &size.X, &size.Y, &rate)
	return
}

// mode is the one the monitor has that is like the wanted one.
func (m Monitor) mode(wanted string) string {
	if slices.Contains(m.Modes, wanted) {
		return wanted
	}
	best, off := m.Preferred, math.Inf(1)
	size, rate := Size(wanted)
	for _, name := range m.Modes {
		if s, r := Size(name); s == size && math.Abs(r-rate) < off {
			best, off = name, math.Abs(r-rate)
		}
	}
	return best
}

const steps = 120 // of a scale, in 1

// Scale is a size of text and windows that suits a monitor, of those that divide its
// pixels evenly.
func (m Monitor) Scale(mode string) float64 {
	size, _ := Size(mode)
	if m.WidthMM < 60 || m.HeightMM < 60 || m.WidthMM == 160 && (m.HeightMM == 90 || m.HeightMM == 100) {
		return 1 // a beamer, or a television that tells only its shape
	}
	// Points on an inch that look right: a laptop is nearer to the eye than a monitor.
	right := 110.
	if math.Hypot(float64(m.WidthMM), float64(m.HeightMM)) < 20*25.4 {
		right = 135
	}
	full := math.Hypot(float64(size.X), float64(size.Y)) / math.Hypot(float64(m.WidthMM), float64(m.HeightMM)) * 25.4 / right
	best := steps
	for s := steps; s <= 3*steps; s++ {
		if size.X*steps%s == 0 && size.Y*steps%s == 0 && min(size.X, size.Y)*steps/s >= 600 &&
			math.Abs(float64(s)-full*steps) < math.Abs(float64(best)-full*steps) {
			best = s
		}
	}
	return float64(best) / steps
}

// Measure is the size of a screen for windows.
func (s Screen) Measure() image.Point {
	p, _ := Size(s.Mode)
	if s.Rotation%2 == 1 {
		p.X, p.Y = p.Y, p.X
	}
	return image.Pt(max(int(float64(p.X)/s.Scale+.5), 1), max(int(float64(p.Y)/s.Scale+.5), 1))
}

func (s Screen) area() image.Rectangle {
	at := image.Pt(s.X, s.Y)
	return image.Rectangle{Min: at, Max: at.Add(s.Measure())}
}

// Choose sets up the monitors. At least one is on. Those that are on form one area, so
// that the pointer reaches all of it.
func Choose(list []Monitor, w Wanted) []Screen {
	models := map[string]int{}
	for _, m := range list {
		models[m.Model]++
	}
	out := make([]Screen, len(list))
	var placed, loose []int // those with a wanted place, and the others
	for i, m := range list {
		s, known := m.wanted(w, models[m.Model] > 1)
		if !known {
			s.On = true
		}
		s.Mode = m.mode(s.Mode)
		if s.Scale = math.Round(s.Scale*steps) / steps; !(s.Scale > 0) {
			s.Scale = m.Scale(s.Mode)
		}
		out[i] = s
		if s.On && known {
			placed = append(placed, i)
		} else if s.On {
			loose = append(loose, i)
		}
	}
	if len(list) > 0 && len(placed)+len(loose) == 0 {
		out[0].On, placed = true, []int{0}
	}
	// A laptop's own screen comes first.
	slices.SortStableFunc(loose, func(a, b int) int { return builtin(list[a]) - builtin(list[b]) })
	var areas []image.Rectangle
	put := func(i int, at image.Point) {
		out[i].X, out[i].Y = at.X, at.Y
		areas = append(areas, out[i].area())
	}
	right := func() image.Point { // beside the one that is furthest to the right
		var at image.Point
		for i, a := range areas {
			if i == 0 || a.Max.X > at.X {
				at = image.Pt(a.Max.X, a.Min.Y)
			}
		}
		return at
	}
	for len(placed) > 0 {
		next := slices.IndexFunc(placed, func(i int) bool { return len(areas) == 0 || fits(out[i].area(), areas) })
		if next < 0 {
			next = 0
			put(placed[0], right())
		} else {
			put(placed[next], image.Pt(out[placed[next]].X, out[placed[next]].Y))
		}
		placed = slices.Delete(placed, next, next+1)
	}
	for _, i := range loose {
		put(i, right())
	}
	// The corner of it all is at 0, 0.
	var whole image.Rectangle
	for _, a := range areas {
		whole = whole.Union(a)
	}
	for i := range out {
		if out[i].On {
			out[i].X, out[i].Y = out[i].X-whole.Min.X, out[i].Y-whole.Min.Y
		}
	}
	return out
}

func builtin(m Monitor) int {
	if Builtin(m.Name) {
		return 0
	}
	return 1
}

// Builtin says whether a socket is inside the machine.
func Builtin(name string) bool {
	return strings.HasPrefix(name, "eDP") || strings.HasPrefix(name, "LVDS") || strings.HasPrefix(name, "DSI")
}

// fits says whether an area lies beside one of the others, and over none.
func fits(a image.Rectangle, others []image.Rectangle) bool {
	beside := false
	for _, o := range others {
		if a.Overlaps(o) {
			return false
		}
		beside = beside || a.Inset(-1).Intersect(o).Dx() > 1 || a.Inset(-1).Intersect(o).Dy() > 1
	}
	return beside
}

// Device is an input device as the display tells of it. Now and Usual are its settings
// in the keys of system-config's device files: what it has, and what it has without a
// file of its own. It has only the keys of what it can do.
type Device struct {
	Event   string            `json:"event"` // "event5"
	Name    string            `json:"name"`
	Kind    string            `json:"kind"` // "keyboard", "mouse", "touchpad", "touchscreen", "tablet", ...
	Vendor  string            `json:"vendor,omitempty"`
	Product string            `json:"product,omitempty"`
	Bus     string            `json:"bus,omitempty"` // "usb", "bluetooth", "ps2", ...
	Now     map[string]string `json:"now,omitempty"`
	Usual   map[string]string `json:"usual,omitempty"`
}

// SortDevices puts them in the order of their kinds and names.
func SortDevices(all []Device) {
	slices.SortFunc(all, func(a, b Device) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.Event, b.Event)
	})
}

// Yes reads a yes or no of a device file.
func Yes(value string) bool {
	switch strings.ToLower(value) {
	case "yes", "true", "on", "1":
		return true
	}
	return false
}

func yesOrNo(value string) bool {
	switch strings.ToLower(value) {
	case "yes", "true", "on", "1", "no", "false", "off", "0":
		return true
	}
	return false
}

// DeviceValue tells whether a device file's value is one that its key can take. Speed
// is from -100, slow, to 100, fast; ScrollSpeed how many times libinput's, from 0.1 to 20;
// Rotation degrees; the methods and the tap's buttons are words; the rest yes or no.
func DeviceValue(key, value string) bool {
	value = strings.ToLower(value)
	switch key {
	case "Speed":
		n, err := strconv.Atoi(value)
		return err == nil && n >= -100 && n <= 100
	case "ScrollSpeed":
		f, err := strconv.ParseFloat(value, 64)
		return err == nil && f >= 0.1 && f <= 20
	case "Rotation":
		n, err := strconv.Atoi(value)
		return err == nil && n >= 0 && n < 360
	case "ScrollMethod":
		return slices.Contains([]string{"none", "fingers", "edge", "button"}, value)
	case "ClickMethod":
		return slices.Contains([]string{"none", "areas", "fingers"}, value)
	case "TapButtons":
		return value == "lrm" || value == "lmr"
	case "Screen", "Layout": // a screen's socket, as DP-1; a language, as fr(bepo); "" for none
		return len(value) < 64 && !strings.ContainsFunc(value, func(r rune) bool { return r <= ' ' || r == 0x7f })
	case "PenPressure":
		return slices.Contains([]string{"soft", "usual", "firm"}, value)
	case "PenButton", "PenButton2":
		return slices.Contains([]string{"right", "middle", "none"}, value)
	case "Enabled", "MouseOff", "LeftHanded", "Flat", "Natural", "MiddleClick", "Tap", "TapDrag", "TapLock", "TypingOff":
		return yesOrNo(value)
	}
	return false
}
