package applet

import (
	"os/exec"
	"syscall"
)

// orphanless ends the applet when the shell ends, however it ends.
func orphanless(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM} }
