// clinux-settings shows and changes the settings of this machine in a window. Like
// system-config-tui it draws what the settings engine describes, and knows no
// setting itself.
package main

import (
	"fmt"
	"os"

	"github.com/codemodify/alinux/system-config/open"
	"github.com/codemodify/alinux/system-config/settings"
	ui "goframework.io/desktop-ui"
	_ "goframework.io/desktop-ui-platform-all"
	_ "goframework.io/desktop-ui-themes-all" // every look Settings offers for everything (the owner, 2026-12-24)
	"goframework.io/desktop-ui/platform"
)

func main() {
	if len(os.Args) > 2 || len(os.Args) == 2 && len(os.Args[1]) > 0 && os.Args[1][0] == '-' {
		fmt.Fprintln(os.Stderr, "Usage: clinux-settings [PAGE[/SECTION] | settings:PAGE[/SECTION]]\n\nPAGE is the page to open, such as network; SECTION a part of it to show. system-config does the same from the command line.")
		os.Exit(2)
	}
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "clinux-settings:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	// The look is the one the desktop gives every goframework program.
	app := ui.New(ui.Options{AppID: "clinux-settings"})
	win, err := app.NewWindow(platform.WindowOptions{Title: "Settings", Width: 980, Height: 680, MinWidth: 640, MinHeight: 420})
	if err != nil {
		return err
	}
	w := newWindow(app.Post)
	service, err := open.Settings(w.askPassword)
	if err != nil {
		return err
	}
	w.service = service
	if len(args) == 1 {
		page, part, ok := settings.ParseLink(args[0])
		if !ok {
			return fmt.Errorf("%q is not a page of Settings", args[0])
		}
		w.current, w.part = page, part
	}
	win.SetContent(w.root)
	w.start()
	return app.Run()
}
