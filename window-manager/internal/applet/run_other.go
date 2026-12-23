//go:build !linux

package applet

import "os/exec"

func orphanless(*exec.Cmd) {}
