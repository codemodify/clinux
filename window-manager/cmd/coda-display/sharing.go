package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/codemodify/codalinux/window-manager/internal/apps"
	"github.com/codemodify/codalinux/window-manager/internal/pipewire"
	"github.com/codemodify/codalinux/window-manager/internal/talk"
)

// sharing is a screen or a window shared: a PipeWire video source the display fills,
// which apps read through the desktop portal.
type sharing struct {
	source *pipewire.Source // nil until it is made
	film   *apps.Streamed
	over   bool
}

// shareScreen makes a source for what the shell wants shared, and tells it the node.
func (d *display) shareScreen(s talk.Share) {
	if d.shares == nil {
		d.shares = map[uint32]*sharing{}
	}
	fail := func(why string) { d.shell.line.tell(talk.News{Shared: &talk.Shared{ID: s.ID, Error: why}}) }
	if d.shares[s.ID] != nil {
		fail("it is shared already")
		return
	}
	size, ok := d.desk.StreamSize(s.Window, s.Screen)
	if !ok {
		fail("there is nothing to see")
		return
	}
	name, description := "coda-screen-"+s.Screen, "Screen "+s.Screen
	if s.Window != 0 {
		name, description = fmt.Sprintf("coda-window-%d", s.Window), "A window"
	}
	sh := &sharing{}
	d.shares[s.ID] = sh
	go func() {
		ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		source, err := pipewire.NewSource(ctx, pipewire.Options{Name: name, Description: description, Width: size.X, Height: size.Y, Rate: 60})
		d.saved <- func() {
			if err != nil {
				log.Printf("sharing %s: %v", description, err)
				delete(d.shares, s.ID)
				fail(err.Error())
				return
			}
			if sh.over { // the shell no longer wants it
				source.Close()
				return
			}
			sh.source = source
			sh.film = d.desk.StreamFilm(s.Window, s.Screen, s.Pointer, source, func() { d.unshare(s.ID, true) })
			w, h := source.Size()
			log.Printf("sharing %s: node %d, %dx%d", description, source.Node(), w, h)
			d.shell.line.tell(talk.News{Shared: &talk.Shared{ID: s.ID, Node: source.Node(), Width: w, Height: h}})
			go func() {
				<-source.Done()
				d.saved <- func() {
					if d.shares[s.ID] == sh {
						log.Printf("sharing %s: over: %v", description, source.Err())
						d.unshare(s.ID, true)
					}
				}
			}()
		}
	}()
}

// unshare ends a sharing; tell says the shell is to be told, as it did not ask.
func (d *display) unshare(id uint32, tell bool) {
	sh := d.shares[id]
	if sh == nil {
		return
	}
	delete(d.shares, id)
	sh.over = true
	if sh.film != nil {
		sh.film.Stop()
	}
	if sh.source != nil {
		sh.source.Close()
	}
	log.Printf("sharing %d: ended", id)
	if tell {
		d.shell.line.tell(talk.News{Shared: &talk.Shared{ID: id, Over: true}})
	}
}

// unshareAll ends every sharing: the shell that asked for them is gone.
func (d *display) unshareAll() {
	for id := range d.shares {
		d.unshare(id, false)
	}
}
