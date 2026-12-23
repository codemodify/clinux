// Package talk is how the display and our own programs on it talk, the shell and the lock
// screen: one line of JSON for each message, over a connection that the display hands to
// the program when it starts it.
package talk

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"

	"github.com/codemodify/clinux/window-manager/internal/link"
)

// Env names the open file that is the connection.
const Env = "CLINUX_DISPLAY_LINE"

// News is what the display says. One of its parts is set.
type News struct {
	State    *State    `json:",omitempty"`
	Do       string    `json:",omitempty"` // a shortcut for the shell was pressed: "launcher"
	Copied   *string   `json:",omitempty"` // an app has copied this text
	Picture  *Saved    `json:",omitempty"`
	Shared   *Shared   `json:",omitempty"`
	Recorded *Recorded `json:",omitempty"`
}

// State is all that the shell shows of the windows.
type State struct {
	Screens   []Screen // the main one first
	Used      string   // the screen with the pointer
	Space     int      // the workspace on the screens, from 1
	Mode      string   `json:",omitempty"` // how its windows are arranged: "", "tile", "strip", "stages"
	Windows   []Window // in the order they came
	Languages []string // that can be typed in
	Language  int      // the one in use, from 0
	Films     int      // how many programs film a screen or a window
	Locked    bool     `json:",omitempty"`
	Recording string   `json:",omitempty"` // the file a screen is being recorded into
}

type Screen struct {
	Name  string
	Area  link.Rect // all of it
	Scale float64
}

type Window struct {
	ID         uint32
	App, Title string
	Space      int
	Screen     string
	Place      link.Rect
	Minimized  bool `json:",omitempty"`
	Active     bool `json:",omitempty"`
	Private    bool `json:",omitempty"` // its title is not shown while the screen is shared
}

// Saved says where a picture of the screen is, or why there is none.
type Saved struct{ Path, Error string }

// Shared is how a screen or a window is shared: the PipeWire node apps read it from, or
// why it is not, or that it is over.
type Shared struct {
	ID            uint32
	Node          uint32 `json:",omitempty"`
	Width, Height int    `json:",omitempty"`
	Error         string `json:",omitempty"`
	Over          bool   `json:",omitempty"`
}

// Share is a screen or a window to share, as a PipeWire video source. ID is the shell's.
type Share struct {
	ID      uint32
	Window  uint32 `json:",omitempty"`
	Screen  string `json:",omitempty"`
	Pointer bool   `json:",omitempty"`
}

// Order is what the program wants. All its parts are carried out.
type Order struct {
	Strips map[string]link.Edges `json:",omitempty"` // the room the panel and the dock keep at the edges of each screen
	// Docked are where the windows' apps are on the dock, by window: a window put away goes
	// into its app's picture there. An empty map is none.
	Docked   map[uint32]link.Rect `json:",omitempty"`
	Keys     *link.Point          `json:",omitempty"` // what we show there gets the keyboard
	NoKeys   bool                 `json:",omitempty"` // the windows get it back
	Visit    int                  `json:",omitempty"` // a workspace
	Activate uint32               `json:",omitempty"` // a window
	Minimize uint32               `json:",omitempty"`
	// Wish is any other wish about a window, as a window's own menu makes it: to another
	// workspace, or the overview of its app's windows.
	Wish *link.Wish `json:",omitempty"`
	// Peek shows one window alone, the others faint, while the dock's list points at it;
	// 0 shows them all again.
	Peek          *uint32  `json:",omitempty"`
	Close         uint32   `json:",omitempty"`
	End           uint32   `json:",omitempty"` // a window whose program is to be ended: End task
	Language      *int     `json:",omitempty"`
	Run           []string `json:",omitempty"`
	Copy          *string  `json:",omitempty"`
	Picture       *Picture `json:",omitempty"`
	Share         *Share   `json:",omitempty"`
	Unshare       uint32   `json:",omitempty"` // a Share's ID
	Record        *Record  `json:",omitempty"`
	StopRecording bool     `json:",omitempty"`
	Lock          bool     `json:",omitempty"`
	Leave         bool     `json:",omitempty"` // ends the session
	Unlock        bool     `json:",omitempty"` // only from the lock screen
	Key           string   `json:",omitempty"` // a shortcut, as if it was pressed
	Press         *Press   `json:",omitempty"` // a key of the keyboard on the screen
}

// Record is a screen to record into a video file (WebM, VP9).
type Record struct {
	Screen string
	File   string // where to
}

// Recorded says a recording has begun, or is over and where it is, or why there is none.
type Recorded struct {
	Path    string `json:",omitempty"`
	Started bool   `json:",omitempty"`
	Over    bool   `json:",omitempty"`
	Error   string `json:",omitempty"`
}

// Picture is a picture to take: of a window, a part of the screens, or a screen.
type Picture struct {
	Window uint32     `json:",omitempty"`
	Area   *link.Rect `json:",omitempty"`
	Screen string     `json:",omitempty"`
	File   string     // where to
}

// Conn sends and receives messages.
type Conn struct {
	in  *json.Decoder
	out *json.Encoder
}

func New(c io.ReadWriter) *Conn { return &Conn{json.NewDecoder(c), json.NewEncoder(c)} }

func (c *Conn) Send(message any) error { return c.out.Encode(message) }

func (c *Conn) Receive(message any) error { return c.in.Decode(message) }

// Dial takes the connection that the display has handed over.
func Dial() (*Conn, error) {
	n, err := strconv.Atoi(os.Getenv(Env))
	if err != nil {
		return nil, errors.New("this program is started by clinux-display")
	}
	os.Unsetenv(Env) // not for what we start
	f := os.NewFile(uintptr(n), "display")
	if _, err := f.Stat(); err != nil {
		return nil, err
	}
	return New(f), nil
}

// Press is a key pressed or let go on the keyboard the shell shows, by its Linux code. It
// goes where a real key would.
type Press struct {
	Code uint32
	Down bool
}
