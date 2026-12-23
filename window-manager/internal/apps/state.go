package apps

import (
	"errors"
	"image"
	"os"
	"slices"
	"syscall"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/link"
	say "github.com/codemodify/clinux/window-manager/internal/talk"
)

// State is what the shell is told.
func (d *Desk) State() say.State {
	s := say.State{Space: max(d.space, 1), Mode: d.mode, Language: d.language, Films: d.Films(), Locked: d.lock != nil, Used: d.used().Name}
	for _, o := range d.screens {
		s.Screens = append(s.Screens, say.Screen{Name: o.Name, Area: link.From(o.area), Scale: o.Scale})
	}
	for _, l := range d.languages {
		s.Languages = append(s.Languages, l.ID)
	}
	for _, at := range d.all {
		w := d.window(at.ID)
		if w == nil || w.parent != nil && w.parent.shown { // a dialog belongs to its window
			continue
		}
		s.Windows = append(s.Windows, say.Window{ID: w.id, App: w.App, Title: w.Title, Space: at.Space, Screen: at.Screen,
			Place: link.From(w.frame()), Minimized: at.Minimized, Active: w.active, Private: w.private, Menus: w.surface.menus[0], MenusAt: w.surface.menus[1]})
	}
	return s
}

// CloseWindow asks an app to close a window.
func (d *Desk) CloseWindow(id uint32) {
	if w := d.window(id); w != nil {
		w.Close()
	}
}

// EndWindow ends the program of a window that does not answer: it is asked to stop,
// and made to a few seconds later. Programs of our own are never ended so.
func (d *Desk) EndWindow(id uint32) {
	w := d.window(id)
	if w == nil || w.object.Client.Trusted() {
		return
	}
	pid := w.object.Client.Process()
	if pid <= 1 || pid == os.Getpid() {
		return
	}
	// Found by a pidfd, so the second signal can not reach another program given the
	// same number since.
	p, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	p.Signal(syscall.SIGTERM)
	time.AfterFunc(3*time.Second, func() { p.Signal(syscall.SIGKILL); p.Release() })
}

// UseLanguage has a language typed in, by its place in the list.
func (d *Desk) UseLanguage(i int) {
	if i >= 0 && i < len(d.languages) {
		d.use(i)
	}
}

// UseLanguageOf goes to the language with this ID, as a keyboard set to type in it does
// at each key. It tells whether there is one.
func (d *Desk) UseLanguageOf(id string) bool {
	i := slices.IndexFunc(d.languages, func(l Language) bool { return l.ID == id })
	if i >= 0 && i != d.language {
		d.use(i)
	}
	return i >= 0
}

// Picture is what is on a screen now, on a part of the screens, or a window by itself. The
// pointer is not in it.
func (d *Desk) Picture(window uint32, area *link.Rect, screen string) (image.Image, error) {
	if d.lock != nil {
		return nil, errors.New("the screens are locked")
	}
	f, crop := &film{desk: d, of: &filmed{}}, image.Rectangle{}
	var v *Screen
	if window != 0 {
		if f.of.window = d.window(window); f.of.window != nil {
			v, _ = f.view()
		}
	} else {
		on := d.used()
		for _, s := range d.screens {
			if s.Name == screen {
				on = s
			}
		}
		if area != nil {
			if on = d.screenWith(area.Image()); on == nil {
				return nil, errors.New("there is no screen there")
			}
		}
		v = on.upright()
		if area != nil {
			crop = v.ToPixels(area.Image())
		}
	}
	if v == nil {
		return nil, errors.New("there is nothing to see")
	}
	f.size = v.Pixels
	img, err := f.paint(v)
	if f.canvas != nil {
		defer f.canvas.Close()
	}
	if err != nil {
		return nil, err
	}
	whole := image.Rect(0, 0, img.Width, img.Height)
	if crop = crop.Intersect(whole); crop.Empty() {
		crop = whole
	}
	out, stride := image.NewRGBA(image.Rectangle{Max: crop.Size()}), img.RowStride()
	for y := range crop.Dy() {
		row := out.Pix[y*out.Stride : (y+1)*out.Stride]
		copy(row, img.Pix[(crop.Min.Y+y)*stride+4*crop.Min.X:])
		for x := 3; x < len(row); x += 4 {
			row[x] = 255
		}
	}
	return out, nil
}

// upright is the screen as a person sees it, however it is turned.
func (s *Screen) upright() *Screen {
	v := &Screen{Name: s.Name, Scale: s.Scale, area: s.area, edges: s.edges, Pixels: s.Pixels}
	if s.Turn%2 == 1 {
		v.Pixels.X, v.Pixels.Y = v.Pixels.Y, v.Pixels.X
	}
	return v
}
