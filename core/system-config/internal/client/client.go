// Package client stages settings through system-configd and submits machine
// plans directly to the root executor with the original caller's identity.
package client

import (
	"encoding/json"
	"fmt"
	"github.com/codemodify/codalinux/core/system-config/internal/applyexec"
	"time"

	"github.com/codemodify/codalinux/core/system-config/internal/protocol"
	"github.com/codemodify/codalinux/core/system-config/internal/rpc"
	"github.com/codemodify/codalinux/core/system-config/internal/sockpath"
)

type Client struct {
	*rpc.Client
}

func Dial(socket string) (*Client, error) {
	if socket == "" {
		socket = sockpath.Daemon()
	}
	c, err := rpc.Dial(socket)
	if err != nil {
		return nil, fmt.Errorf("system-configd: %w", err)
	}
	return &Client{Client: c}, nil
}

func (c *Client) Get(path string) (protocol.Response, error) {
	return c.Call(protocol.Request{Op: protocol.OpGet, Path: path})
}

func (c *Client) Set(path string, data json.RawMessage) (protocol.Response, error) {
	return c.Call(protocol.Request{Op: protocol.OpSet, Path: path, Data: data})
}

func (c *Client) Refresh(path string) (protocol.Response, error) {
	return c.Call(protocol.Request{Op: protocol.OpRefresh, Path: path})
}

func (c *Client) Apply(path string) (protocol.Response, error) {
	resp, err := c.Call(protocol.Request{Op: protocol.OpApply, Path: path})
	if err != nil || !resp.OK || resp.Plan == nil {
		return resp, err
	}
	pl := *resp.Plan
	if err := applyexec.ValidatePlan(pl); err != nil {
		return protocol.Response{OK: false, Error: err.Error()}, nil
	}
	var machine, session protocol.Plan
	machine.Path, session.Path = path, path
	for _, op := range pl.Ops {
		if protocol.SessionOp(op.Type) {
			session.Ops = append(session.Ops, op)
		} else {
			machine.Ops = append(machine.Ops, op)
		}
	}
	if len(machine.Ops) > 0 {
		stop, err := authenticationAgent()
		if err != nil {
			return protocol.Response{}, err
		}
		defer stop()
		a, err := rpc.Dial(sockpath.Apply())
		if err != nil {
			return protocol.Response{}, fmt.Errorf("privileged settings service: %w", err)
		}
		defer a.Close()
		// Allow the user time to authenticate; the helper itself limits polkit
		// to two minutes. Ordinary model queries keep the shorter RPC timeout.
		a.Timeout = 150 * time.Second
		res, err := a.Call(protocol.Request{Op: protocol.OpExec, Plan: &machine})
		if err != nil || !res.OK {
			return res, err
		}
	}
	if len(session.Ops) > 0 {
		if err := applyexec.New().Exec(session); err != nil {
			return protocol.Response{OK: false, Error: err.Error()}, nil
		}
	}
	completed, _ := json.Marshal(map[string]string{"id": pl.ID})
	updated, err := c.Call(protocol.Request{Op: protocol.OpApplied, Path: path, Data: completed})
	if err == nil && !updated.OK {
		updated = protocol.Response{OK: true, Path: path, Note: "applied; observation refresh unavailable"}
	}
	return updated, err
}

func (c *Client) Watch(path string) (protocol.Response, error) {
	return c.Call(protocol.Request{Op: protocol.OpWatch, Path: path})
}

// WatchFollow sends watch with follow=true and returns the first snapshot.
// Call Next to read later observed/desired events on this connection.
func (c *Client) WatchFollow(path string) (protocol.Response, error) {
	data, _ := json.Marshal(protocol.WatchOpts{Follow: true})
	return c.Call(protocol.Request{Op: protocol.OpWatch, Path: path, Data: data})
}

// WatchFollowTimeout is WatchFollow with a server-side stream deadline.
func (c *Client) WatchFollowTimeout(path string, timeout time.Duration) (protocol.Response, error) {
	ms := int(timeout / time.Millisecond)
	if ms < 1 {
		ms = 1
	}
	data, _ := json.Marshal(protocol.WatchOpts{Follow: true, TimeoutMS: ms})
	return c.Call(protocol.Request{Op: protocol.OpWatch, Path: path, Data: data})
}
