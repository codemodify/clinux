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
	Drop    bool     `json:",omitempty"`
	Key     string   `json:",omitempty"` // a shortcut
	Visit   int      `json:",omitempty"` // a workspace chosen on the panel, from 1
	Let     bool     `json:",omitempty"` // Alt, Super and the like are up again after a shortcut
}

// Hello is the first report.
type Hello struct {
	Screens []Screen        // never none
	Windows []Window        // bottom to top
	Note    json.RawMessage `json:",omitempty"` // the last one the logic gave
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
	What   string // "maximize", "fullscreen", "minimize", "turn" (maximize or not), "activate"
	On     bool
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
}

// Scene is the whole arrangement.
type Scene struct {
	Windows []Place // bottom to top; a window not named is not shown
	Focus   uint32  // the window with the keyboard, or 0
	Guide   *Rect   `json:",omitempty"` // where a dragged window is about to go
	Choice  *Choice `json:",omitempty"`
	All     []Where // in the order they came
	Space   int     // the workspace on the screens, from 1
	Note    json.RawMessage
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
