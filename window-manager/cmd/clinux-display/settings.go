package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/keyhelp"
	"github.com/codemodify/clinux/window-manager/internal/kms"
	"github.com/codemodify/clinux/window-manager/internal/language"
	"github.com/codemodify/clinux/window-manager/internal/layout"
	"github.com/codemodify/clinux/window-manager/internal/setup"
)

// Settings are changed through a socket in the session's own folder, which programs in a
// sandbox do not see. system-config uses it. A request and its answer are a line of JSON:
//
//	{"ask": true}    what there is now
//	{"set": {...}}   from now on this, and nothing else that was set before
//	{"devices": true} the device files changed: each input device is set up again
//	{"identify": true} each screen shows its name for a few seconds
const settingsSocket = "desktop-settings"

type request struct {
	Ask bool          `json:"ask,omitempty"`
	Set *setup.Wanted `json:"set,omitempty"`
	// Devices has the input devices set up again, after their device files changed.
	Devices bool `json:"devices,omitempty"`
	// Identify shows each screen's name on it for a few seconds.
	Identify bool `json:"identify,omitempty"`

	answer chan answer
}

type answer struct {
	Error    string         `json:"error,omitempty"`
	Screens  []shown        `json:"screens,omitempty"`
	Input    *setup.Input   `json:"input,omitempty"`
	Touchpad bool           `json:"touchpad,omitempty"`
	Idle     *setup.Idle    `json:"idle,omitempty"` // also says that this desktop can lock
	Effects  *setup.Effects `json:"effects,omitempty"`
	// Languages are those that can be typed in, for input.languages.
	Languages []language.Language `json:"languages,omitempty"`
	// Typing are the IDs of those that the keyboard types in now, in their order: the
	// machine's, then those added. A keyboard may be set to one of them.
	Typing []string `json:"typing,omitempty"`
	// Devices are the input devices there are, and how each is set.
	Devices []setup.Device `json:"devices,omitempty"`
	// Frames is the look windows are framed in, and Looks those it can be.
	Frames *setup.Frames `json:"frames,omitempty"`
	Looks  []look        `json:"looks,omitempty"`
	// Shortcuts are all of the desktop's, with the keys that do them now.
	Shortcuts []layout.Binding `json:"shortcuts,omitempty"`
}

// shown is a connected screen as it is now.
type shown struct {
	Name  string   `json:"name"`
	Model string   `json:"model,omitempty"`
	Modes []string `json:"modes"`
	setup.Screen
}

// listen takes requests until the listener is closed.
func listen(folder string, requests chan<- request) (net.Listener, error) {
	path := filepath.Join(folder, settingsSocket)
	if c, err := net.Dial("unix", path); err == nil {
		c.Close()
		return nil, errors.New("another desktop of this user takes settings already")
	}
	os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go serve(c, requests)
		}
	}()
	return l, nil
}

func serve(c net.Conn, requests chan<- request) {
	defer c.Close()
	lines := bufio.NewScanner(c)
	lines.Buffer(nil, 1<<20)
	for {
		c.SetDeadline(time.Now().Add(time.Minute))
		if !lines.Scan() {
			return
		}
		r, a := request{}, answer{}
		if err := json.Unmarshal(lines.Bytes(), &r); err != nil {
			a.Error = err.Error()
		} else {
			r.answer = make(chan answer, 1)
			requests <- r
			a = <-r.answer
		}
		if json.NewEncoder(c).Encode(a) != nil {
			return
		}
	}
}

// stateFolder is where the display keeps what it needs the next time.
func stateFolder() (string, error) {
	folder := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(folder) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		folder = filepath.Join(home, ".local/state")
	}
	return filepath.Join(folder, "clinux-display"), nil
}

// settingsFile is where they are kept.
func settingsFile() (string, error) {
	folder, err := stateFolder()
	return filepath.Join(folder, "settings.json"), err
}

func loadSettings() (setup.Wanted, error) {
	w := setup.Wanted{}
	path, err := settingsFile()
	if err != nil {
		return w, err
	}
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return w, nil
	}
	if err == nil {
		if err = json.Unmarshal(text, &w); err == nil {
			err = w.Check()
		}
	}
	if err != nil {
		return setup.Wanted{}, err
	}
	return w, nil
}

func saveSettings(w setup.Wanted) error {
	path, err := settingsFile()
	if err != nil {
		return err
	}
	text, err := json.MarshalIndent(w, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// Whole or not at all, even if the power goes.
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(append(text, '\n'))
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// asked answers a request.
func (d *display) asked(r request) (a answer) {
	if r.Set != nil {
		if err := r.Set.Check(); err != nil {
			return answer{Error: err.Error()}
		}
		if _, _, err := layout.Bound(r.Set.Keys); err != nil {
			return answer{Error: err.Error()}
		}
		d.settings = *r.Set
		if bad := saveSettings(d.settings); bad != nil {
			log.Printf("settings: %v", bad)
			a.Error = bad.Error()
		}
		d.applyInput()
		d.applyIdle()
		d.applyEffects()
		d.applyFrames()
		d.desk.SetShortcuts(d.settings.Keys)
		d.desk.SetArrange(d.settings.Arrange)
		d.applyWallpaper()
		defer d.applyRemote() // once the screens are set up
		d.refused = map[*kms.Screen]map[string]bool{}
		d.setup()
	}
	if r.Devices && r.Set == nil {
		d.input.Set(d.inputSettings()) // reads each device's files again
	}
	if r.Identify {
		d.identify()
	}
	if r.Ask {
		a.Devices = d.input.Devices()
		i := d.inputSettings()
		a.Input, a.Touchpad, a.Languages, a.Typing = &i, d.input.Touchpad(), language.All(), d.desk.LanguageIDs()
		idle := d.idleSettings()
		a.Idle = &idle
		effects := d.effects()
		a.Effects = &effects
		frames := d.frames()
		a.Frames, a.Looks = &frames, looks()
		a.Shortcuts = layout.Catalog(d.settings.Keys)
		for _, s := range d.connected {
			m := d.monitor(s)
			if c, ok := d.chosen[s]; ok {
				c.Main = len(d.screens) > 0 && d.screens[0].Screen == s
				a.Screens = append(a.Screens, shown{Name: m.Name, Model: m.Model, Modes: m.Modes, Screen: c})
			}
		}
	}
	return a
}

func (d *display) inputSettings() setup.Input {
	if d.settings.Input != nil {
		return *d.settings.Input
	}
	return setup.Usual
}

func (d *display) applyInput() {
	i := d.inputSettings()
	d.input.Set(i)
	d.applyLanguages()
	rate := i.RepeatRate
	if i.NoRepeat {
		rate = 0 // as Wayland has it: no repeating
	}
	// Num Lock is set at the start, and when its setting changes; not when another
	// setting does, which would undo the key pressed since.
	numLock := i.NumLock
	if i.NumLockLast {
		numLock = lastNumLock()
	}
	if now := [2]bool{i.NumLock, i.NumLockLast}; d.numLockSet == nil || *d.numLockSet != now {
		d.numLockSet = &now
	} else {
		numLock = d.desk.Lights()&1 != 0
	}
	d.desk.SetKeys(rate, i.RepeatDelay, numLock)
	d.keys(d.keyHelp.Set(keyhelp.Help{Sticky: i.StickyKeys, Slow: time.Duration(i.SlowKeys) * time.Millisecond, Bounce: time.Duration(i.BounceKeys) * time.Millisecond}))
	if size := float32(i.PointerSize); size != d.desk.PointerSize {
		d.desk.PointerSize = size
		d.desk.Repaint()
	}
	d.light()
}

// applyNight makes the screens warmer while night light is on, and as they were when it
// is not, through the colour filter: when either is set, as screens come, and every minute.
func (d *display) applyNight() {
	r, g, b := 1.0, 1.0, 1.0
	if n := d.settings.Night; n != nil && n.On(time.Now()) {
		r, g, b = setup.Gains(n.Warmth)
	}
	filter := setup.Colours{}
	if c := d.settings.Colours; c != nil {
		filter = *c
	}
	for _, s := range d.screens {
		s.colour([3]float64{r, g, b}, filter)
	}
}

// light lights Caps Lock and the like on keyboards, and keeps Num Lock for the next
// start when it is to be as it was.
func (d *display) light() {
	if now := d.desk.Lights(); now != d.lights {
		if (now^d.lights)&1 != 0 && d.inputSettings().NumLockLast {
			keepNumLock(now&1 != 0)
		}
		d.lights = now
		d.input.Light(now)
	}
}

// numLockFile keeps Num Lock as it was last.
func numLockFile() (string, error) {
	folder, err := stateFolder()
	return filepath.Join(folder, "num-lock"), err
}

func lastNumLock() bool {
	path, err := numLockFile()
	if err != nil {
		return false
	}
	text, _ := os.ReadFile(path)
	return string(text) == "on\n"
}

func keepNumLock(on bool) {
	path, err := numLockFile()
	if err != nil {
		return
	}
	text := "off\n"
	if on {
		text = "on\n"
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err == nil {
		err = os.WriteFile(path, []byte(text), 0o600)
	}
	if err != nil {
		log.Printf("keep Num Lock: %v", err)
	}
}

// identifyFor is how long each screen shows its name.
const identifyFor = 4 * time.Second

// identify shows on each screen that is on its name, as Settings lists it, and takes
// the names away after a while.
func (d *display) identify() {
	names := map[string]string{}
	for _, s := range d.screens {
		m := d.monitor(s.Screen)
		names[s.is.Name] = m.Name
		if m.Model != "" {
			names[s.is.Name] = m.Model + " (" + m.Name + ")"
		}
	}
	d.desk.Identify(names)
	d.identified++
	n := d.identified
	time.AfterFunc(identifyFor, func() {
		d.saved <- func() {
			if d.identified == n { // not shown again since
				d.desk.Identify(nil)
			}
		}
	})
}
