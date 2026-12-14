// Command coda-windows decides where windows go. The display starts it, and starts it
// again if it ends; no app notices.
package main

import (
	"errors"
	"io"
	"log"
	"os"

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
