// Command coda-windows decides where windows go. The display starts it, and starts it
// again if it ends; no app notices.
package main

import (
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/codemodify/codalinux/window-manager/internal/layout"
	"github.com/codemodify/codalinux/window-manager/internal/link"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("coda-windows: ")
	display := os.NewFile(3, "display")
	if _, err := display.Stat(); err != nil {
		log.Fatal("this program is started by coda-display")
	}
	conn, l := link.New(display), layout.New()
	l.Store, l.Now = files{}, time.Now
	for {
		var r link.Report
		if err := conn.Receive(&r); errors.Is(err, io.EOF) {
			return // the display has ended
		} else if err != nil {
			log.Fatal(err)
		}
		if err := conn.Send(l.Handle(r)); err != nil {
			log.Fatal(err)
		}
	}
}

// files keeps the session and the saved sets in the state folder, and reads the rules
// from the settings folder.
type files struct{}

func (files) path(name string) string {
	if name == "rules" {
		dir, _ := os.UserConfigDir()
		return filepath.Join(dir, "codalinux", "rules.json")
	}
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "codalinux", "windows-"+name+".json")
}

func (f files) Load(name string) []byte {
	data, _ := os.ReadFile(f.path(name))
	return data
}

func (f files) Save(name string, data []byte) {
	path := f.path(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		log.Print(err)
		return
	}
	// Whole or not at all, also when the machine goes off meanwhile.
	tmp := path + ".new"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		log.Print(err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		log.Print(err)
	}
}
