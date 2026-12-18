// Package own is what our own programs on the screen, the shell and the lock screen, do
// before their first window.
package own

import (
	"errors"
	"os"
	"syscall"

	"goframework.io/desktop-ui/platform"
)

// Connect takes the private connection that the display has handed over, so that every
// window goes over it, and keeps it open when there is no window. It comes before anything
// else that asks for the screen. What the program starts itself gets neither this connection
// nor the line to the display.
//
// desktop-ui tries a connection before it uses one, and the private one is used up by the
// trying (goframework R807). So it tries the ordinary one, and the first window gets ours.
func Connect() error {
	for _, fd := range []int{3, 4} {
		syscall.CloseOnExec(fd)
	}
	private := os.Getenv("WAYLAND_SOCKET")
	if private == "" {
		return errors.New("this program is started by clinux-display")
	}
	os.Unsetenv("WAYLAND_SOCKET")
	screen := platform.Default(false)
	os.Setenv("WAYLAND_SOCKET", private)
	first, err := screen.NewSurface(platform.WindowOptions{Width: 1, Height: 1, Hidden: true})
	if err != nil {
		return err
	}
	held = first
	if os.Getenv("WAYLAND_SOCKET") != "" {
		return errors.New("the screen is not reached through the display's own connection")
	}
	return nil
}

var held platform.Surface

// Let goes of the surface that held the connection, once a window of the program's own
// holds it. Nobody reads that surface's events, and the window loop counts them as work
// still to do: kept, it never waited, and the program took a whole processor.
func Let() {
	if held != nil {
		held.Close()
		held = nil
	}
}
