package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
)

// fingerSocket is where alinux's system-fingerprint answers.
const fingerSocket = "/run/system-fingerprint/socket"

// fingerReply is what system-fingerprint answers (alinux system-config/fingerprint's Reply).
type fingerReply struct {
	Finger string `json:"finger"`
	Done   bool   `json:"done"`
	Error  string `json:"error"`
	Code   string `json:"code"` // no-match, no-reader, retry
}

// fingerLoop waits for a finger of the person's until one matches, three that do not,
// or no reader or finger to wait for. tell says what to do; unlocked is called once.
func fingerLoop(ctx context.Context, socket string, tell func(string), unlocked func()) {
	for wrong := 0; wrong < 3; {
		tell("Or touch the fingerprint reader")
		switch r := askFinger(ctx, socket); {
		case r.Done:
			tell("")
			unlocked()
			return
		case r.Code == "no-match":
			wrong++
			tell("That finger is not known: try again")
		case r.Code == "retry":
			tell("The touch could not be read: again")
		default: // no reader, no finger enrolled, no service: the password alone
			tell("")
			return
		}
	}
	tell("The finger was not known: type the password.")
}

func askFinger(ctx context.Context, socket string) fingerReply {
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", socket)
	if err != nil {
		return fingerReply{Error: err.Error()}
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if _, err := c.Write([]byte(`{"op":"verify"}` + "\n")); err != nil {
		return fingerReply{Error: err.Error()}
	}
	in := bufio.NewScanner(c)
	for in.Scan() {
		var r fingerReply
		if json.Unmarshal(in.Bytes(), &r) == nil && (r.Done || r.Error != "") {
			return r
		}
	}
	return fingerReply{Error: "the reader service went away"}
}
