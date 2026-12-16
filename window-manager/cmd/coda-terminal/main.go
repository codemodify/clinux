// coda-terminal is the desktop's terminal: a window with a program in a terminal, by
// default the person's shell. It is goframework's terminal view
// (desktop-ui-terminal) on a pseudo-terminal (terminal-pty).
//
//	coda-terminal [--app-id ID] [--title TITLE] [COMMAND ARGUMENT...]
//
// The window ends with its program. --app-id names the window for the window manager,
// as the drop-down terminal is named; --title keeps the window's title, where
// otherwise the program sets it.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"

	ui "goframework.io/desktop-ui"
	_ "goframework.io/desktop-ui-platform-all"
	terminal "goframework.io/desktop-ui-terminal"
	_ "goframework.io/desktop-ui-themes-desktop"
	"goframework.io/desktop-ui/platform"
	pty "goframework.io/terminal-pty"
)

func main() {
	flags := flag.NewFlagSet("coda-terminal", flag.ContinueOnError)
	appID := flags.String("app-id", "coda-terminal", "the name of the window, for the window manager")
	title := flags.String("title", "", "the window's title, kept whatever the program sets")
	flags.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: coda-terminal [--app-id ID] [--title TITLE] [COMMAND ARGUMENT...]")
		flags.PrintDefaults()
	}
	if err := flags.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}
	if err := run(*appID, *title, flags.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "coda-terminal:", err)
		os.Exit(1)
	}
}

// session is the pseudo-terminal, as the view wants it.
type session struct{ *pty.PTY }

func (s session) Resize(columns, rows int) error {
	return s.PTY.Resize(pty.Size{Columns: columns, Rows: rows})
}

// command is the program to run: the one given, or the person's shell.
func command(args []string) *exec.Cmd {
	if len(args) == 0 {
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/bash"
		}
		args = []string{shell}
	}
	c := exec.Command(args[0], args[1:]...)
	c.Env = terminal.Env(os.Environ())
	return c
}

func run(appID, title string, args []string) error {
	app := ui.New(ui.Options{AppID: appID})
	name := title
	if name == "" {
		name = "Terminal"
	}
	win, err := app.NewWindow(platform.WindowOptions{Title: name, Width: 820, Height: 520, MinWidth: 240, MinHeight: 120})
	if err != nil {
		return err
	}
	program, err := pty.Start(command(args), pty.Size{Columns: 100, Rows: 30})
	if err != nil {
		return err
	}
	view := terminal.New(session{program})
	if title == "" {
		view.OnTitle(func(t string) {
			if t == "" {
				t = name
			}
			win.SetTitle(t)
		})
	}
	view.OnExit(func(int, error) { win.Close() })
	// Closing the window ends the program, as a terminal's window does.
	win.SetOnCloseRequest(func() bool { view.Close(); return true })
	win.SetContent(view)
	win.RequestFocus(view)
	return app.Run()
}
