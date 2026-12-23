// Package link is how the display and the window logic talk: one line of JSON for each
// message, over a connection the display hands to the logic when it starts it.
//
// The display reports what happened. The logic answers each report with the whole
// arrangement, so neither can get out of step with the other, and a logic that is started
// anew needs nothing but the first report.
package link

import (
	"encoding/json"
	"image"
	"io"
)

type Rect struct{ X, Y, W, H int }

func From(r image.Rectangle) Rect { return Rect{r.Min.X, r.Min.Y, r.Dx(), r.Dy()} }

func (r Rect) Image() image.Rectangle { return image.Rect(r.X, r.Y, r.X+r.W, r.Y+r.H) }

func (r Rect) Has(x, y int) bool { return image.Pt(x, y).In(r.Image()) }

// The edges of a window, to be added up for corners. Wayland has the same numbers.
const (
	Top    = 1
	Bottom = 2
	Left   = 4
	Right  = 8
)

// Window is what the logic knows of an app's window.
type Window struct {
	ID         uint32
	App, Title string
	Parent     uint32 `json:",omitempty"`
	// Place is the window as it is, with its title bar.
	Place Rect
	// Least and Most are the sizes the app allows, with the title bar; 0 is no limit.
	LeastW, LeastH, MostW, MostH int  `json:",omitempty"`
	Shown                        bool // it has a place on the screen already
}

// Report is what the display says. One of its parts is set.
type Report struct {
	N       uint32   // to be named in the answer
	Hello   *Hello   `json:",omitempty"`
	Screens []Screen `json:",omitempty"` // plugged in, unplugged or set up anew
	Opened  *Window  `json:",omitempty"`
	At      *Point   `json:",omitempty"` // with Opened: where the pointer is
	Changed *Window  `json:",omitempty"`
	Closed  uint32   `json:",omitempty"`
	Wish    *Wish    `json:",omitempty"`
	Press   *Press   `json:",omitempty"`
	Drag    *Point   `json:",omitempty"`
	Zones   bool     `json:",omitempty"` // with Drag: Ctrl is held, so the window goes into a zone
	Drop    bool     `json:",omitempty"`
	Key     string   `json:",omitempty"` // a shortcut; while the overview is shown, any key; "Corner bottom-left" and the like
	Pick    uint32   `json:",omitempty"` // a window chosen in the overview or among the stages
	Visit   int      `json:",omitempty"` // a workspace chosen on the panel, from 1
	Let     bool     `json:",omitempty"` // Alt, Super and the like are up again after a shortcut
	Keys    *Keys    `json:",omitempty"` // the shortcuts changed in Settings, now
	Arrange *string  `json:",omitempty"` // how workspaces arrange their windows at first, now
}

// Keys are the shortcuts the person changed: other keys for the desktop's own, by the
// keys they came with ("" for none; several separated by commas), and shortcuts of
// their own that start a program.
type Keys struct {
	Changed map[string]string `json:"changed,omitempty"`
	Own     []OwnKey          `json:"own,omitempty"`
}

// OwnKey is a shortcut of the person's own.
type OwnKey struct {
	Title   string   `json:"title"`
	Keys    string   `json:"keys"`
	Command []string `json:"command"`
}

// Hello is the first report.
type Hello struct {
	Screens []Screen        // never none
	Windows []Window        // bottom to top
	Note    json.RawMessage `json:",omitempty"` // the last one the logic gave
	Keys    *Keys           `json:",omitempty"` // the shortcuts changed in Settings
	Arrange string          `json:",omitempty"` // how a workspace arranges its windows at first
}

type Point struct{ X, Y int }

// Screen is a monitor that is on. Its area is in the measure of windows, not in pixels.
type Screen struct {
	Name string
	Area Rect // without the panel
	Full Rect // all of it, for a window that fills the screen
}

// Wish is what an app or a button on the title bar asks for a window.
type Wish struct {
	Window uint32
	// What is "maximize", "fullscreen", "minimize", "turn" (maximize or not), "activate",
	// "space" (to workspace Space, from 1) or "expose" (the overview of its app's windows).
	What   string
	On     bool
	Space  int    `json:",omitempty"`
	Screen string `json:",omitempty"` // where to fill the screen, if the app has said
}

// Press is a button pressed on a window, or on what the display draws around it. After a
// press on a bar or an edge come Drags and one Drop.
type Press struct {
	Window uint32
	On     string // "window", "bar", "edge"
	Edge   int    `json:",omitempty"`
	X, Y   int
	Twice  bool `json:",omitempty"`
}

// Answer is what the logic says.
type Answer struct {
	N         uint32
	Scene     *Scene     `json:",omitempty"`
	Shortcuts []string   `json:",omitempty"` // "Super+Shift+1"; once, with the first answer
	Close     []uint32   `json:",omitempty"`
	Run       [][]string `json:",omitempty"`
	Shell     []string   `json:",omitempty"` // what the shell is to do: "launcher"
	Zoom      string     `json:",omitempty"` // "in", "out" or "off": the screen made larger around the pointer
}

// Scene is the whole arrangement.
type Scene struct {
	Windows []Place // bottom to top; a window not named is not shown
	Focus   uint32  // the window with the keyboard, or 0
	Guide   *Rect   `json:",omitempty"` // where a dragged window is about to go
	Choice  *Choice `json:",omitempty"`
	All     []Where // in the order they came
	Space   int     // the workspace on the screens, from 1
	Mode    string  `json:",omitempty"` // how its windows are arranged: "", "tile", "strip", "stages"
	// Overview shows every window of the workspace side by side; the display then sends
	// every key, and a press on a window as Pick.
	Overview *Overview `json:",omitempty"`
	Stages   []Stage   `json:",omitempty"` // the groups of windows that are not in front
	Note     json.RawMessage
}

// Overview is where each window is shown, small, and which one is chosen.
type Overview struct {
	Cells  []Cell
	At     int
	Search string `json:",omitempty"` // what was typed, to find windows by
	// Depth shows the windows one behind the other, the one at At in front and those after
	// it further back; Cells are where each is drawn.
	Depth bool `json:",omitempty"`
}

type Cell struct {
	ID uint32
	Rect
}

// Stage is a group of windows shown small at the side, bottom to top.
type Stage struct {
	Rect
	Windows []uint32
}

// Where says where a window is, also one that is not shown.
type Where struct {
	ID        uint32
	Space     int
	Screen    string
	Minimized bool `json:",omitempty"`
}

type Place struct {
	ID uint32
	Rect
	Keep       int  `json:",omitempty"` // edges that stay if the app takes another size
	Maximized  bool `json:",omitempty"`
	Fullscreen bool `json:",omitempty"`
	Tiled      int  `json:",omitempty"` // edges that touch something
	// Clip is the part of the screen it may be seen in: a window in a strip goes on past
	// the edge of its screen.
	Clip *Rect    `json:",omitempty"`
	Tabs []uint32 `json:",omitempty"` // the windows that share its frame, as tabs, itself too
	Over bool     `json:",omitempty"` // it is kept above the others
	All  bool     `json:",omitempty"` // it is on every workspace
	// Private is not shown in what is shared with others: a screen that is filmed.
	Private bool `json:",omitempty"`
}

// Choice is the list shown while going through windows.
type Choice struct {
	Windows []uint32
	At      int
}

// Conn sends and receives messages.
type Conn struct {
	in  *json.Decoder
	out *json.Encoder
}

func New(c io.ReadWriter) *Conn { return &Conn{json.NewDecoder(c), json.NewEncoder(c)} }

func (c *Conn) Send(message any) error { return c.out.Encode(message) }

func (c *Conn) Receive(message any) error { return c.in.Decode(message) }

// Edges is room kept at each edge of a screen, in pixels: the panel's and the dock's,
// which windows leave free.
type Edges struct{ Top, Bottom, Left, Right int }

// Inside takes the edges from a rectangle.
func (e Edges) Inside(r image.Rectangle) image.Rectangle {
	r.Min.X += e.Left
	r.Min.Y += e.Top
	r.Max.X -= e.Right
	r.Max.Y -= e.Bottom
	return r
}

// Fit keeps each edge to at most half of a screen this large.
func (e Edges) Fit(size image.Point) Edges {
	c := func(v, most int) int { return min(max(v, 0), most/2) }
	return Edges{Top: c(e.Top, size.Y), Bottom: c(e.Bottom, size.Y), Left: c(e.Left, size.X), Right: c(e.Right, size.X)}
}

// Holds says whether r is wholly in the room of one of the edges of the screen at area.
func (e Edges) Holds(area, r image.Rectangle) bool {
	in := func(band image.Rectangle) bool { return !band.Empty() && r.In(band) }
	return in(image.Rect(area.Min.X, area.Min.Y, area.Max.X, area.Min.Y+e.Top)) ||
		in(image.Rect(area.Min.X, area.Max.Y-e.Bottom, area.Max.X, area.Max.Y)) ||
		in(image.Rect(area.Min.X, area.Min.Y, area.Min.X+e.Left, area.Max.Y)) ||
		in(image.Rect(area.Max.X-e.Right, area.Min.Y, area.Max.X, area.Max.Y))
}
