// clinux-install installs clinux, in a window. It asks what Baseline's installer needs
// to know and runs it; the questions, their checks and the work are Baseline's own,
// shared with its terminal installer. The installer image runs it alone on clinux-display.
package main

import (
	"fmt"
	"os"

	"github.com/codemodify/baselinelinux/installer/install"
	ui "goframework.io/desktop-ui"
	_ "goframework.io/desktop-ui-platform-all"
	_ "goframework.io/desktop-ui-themes-desktop"
	"goframework.io/desktop-ui/platform"
)

func main() {
	if len(os.Args) > 1 {
		fmt.Fprintln(os.Stderr, "Usage: clinux-install\n\nRun as root on the installer image; clinux-install-session shows it on its own display.")
		os.Exit(2)
	}
	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "clinux-install: run the installer as root")
		os.Exit(1)
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "clinux-install:", err)
		os.Exit(1)
	}
}

func run() error {
	distro := install.ReadDistro(install.DistroFile)
	app := ui.New(ui.Options{AppID: "clinux-install"})
	win, err := app.NewWindow(platform.WindowOptions{Title: "Install " + distro.Name, Width: 860, Height: 720, MinWidth: 600, MinHeight: 480})
	if err != nil {
		return err
	}
	w := newWindow(app.Post, distro, install.Live{SetKeyboard: install.Graphical})
	w.quit = win.Close
	w.log = func(s string) { os.Stderr.WriteString(s) }
	win.SetMaximized(true) // it is alone on the screen
	win.SetContent(w.root)
	w.start()
	return app.Run()
}
