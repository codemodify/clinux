package main

import (
	"github.com/codemodify/blinux/display/pam"
)

// service is the file in pam.d that says how a person is recognised.
const service = "clinux-lock"

// check says whether it is the password of a person, and what PAM has to say about it.
// The password is not kept. blinux's pam does it, the Terminal Workspace's lock's too.
func check(user string, password []byte) (said string, err error) {
	return pam.Check(service, user, password, nil)
}

// selfTest is for the health check of a new system: all that is needed is there.
func selfTest() error { return pam.Usable(service) }
