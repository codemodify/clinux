package wire

import (
	"fmt"
	"log"
	"slices"
	"syscall"

	wayland "goframework.io/system-wayland"
)

// Object is one thing an app made: a surface, a window, a keyboard.
type Object struct {
	Client    *Client
	ID        uint32
	Interface *wayland.Interface
	Version   uint32

	// Handle carries out a request. Without it requests do nothing.
	Handle func(r *Request)
	// Gone is called once, when the object ends or its app does.
	Gone func()
	// Data is what the object stands for.
	Data any

	dead bool
}

// Alive says whether the app can still hear about the object.
func (o *Object) Alive() bool { return o != nil && !o.dead }

// Send tells the app about an event. An app too old to know the event is not told.
// Numbers are int32, uint32 or wayland.Fixed, as the protocol has them; files stay the
// caller's.
func (o *Object) Send(event string, args ...any) {
	if !o.Alive() || o.Client.ended {
		return
	}
	for code, m := range o.Interface.Events {
		if m.Name != event {
			continue
		}
		if m.Since > o.Version {
			return
		}
		values := make([]wayland.Value, len(args))
		for i, a := range args {
			switch a := a.(type) {
			case *Object:
				id := uint32(0)
				if a.Alive() {
					id = a.ID
				}
				if m.Args[i].Type == wayland.ArgNewID { // always there
					values[i] = wayland.NewID{ID: id, Interface: a.Interface.Name, Version: a.Version}
				} else {
					values[i] = wayland.ObjectID(id)
				}
			case string:
				values[i] = a
				if a == "" && m.Args[i].Nullable { // no text, which EncodeArgs cannot say (R800)
					m.Args = slices.Clone(m.Args)
					m.Args[i].Type, values[i] = wayland.ArgUint, uint32(0)
				}
			default:
				values[i] = a
			}
		}
		body, fds, err := wayland.EncodeArgs(m, values)
		if err != nil {
			log.Printf("event %s.%s: %v", o.Interface.Name, event, err) // a mistake of ours
			return
		}
		c := o.Client
		for _, fd := range fds {
			d, _, e := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_DUPFD_CLOEXEC, 0)
			if e != 0 {
				c.end(e)
				return
			}
			c.outFDs = append(c.outFDs, int(d))
		}
		c.out = wayland.AppendMessage(c.out, o.ID, uint16(code), body)
		return
	}
	log.Printf("%s has no event %s", o.Interface.Name, event)
}

// Error tells the app it broke the rules, which ends its connection.
func (o *Object) Error(code uint32, format string, args ...any) {
	c, text := o.Client, fmt.Sprintf(format, args...)
	if c.ended {
		return
	}
	if d := c.objects[1]; d != nil {
		d.Send("error", o, code, text)
	}
	c.end(fmt.Errorf("%s: %s", o.Interface.Name, text))
}

// Destroy ends the object.
func (o *Object) Destroy() {
	if o.dead {
		return
	}
	c := o.Client
	delete(c.objects, o.ID)
	o.gone()
	if d := c.objects[1]; d != nil && o.ID < firstServerID {
		d.Send("delete_id", o.ID)
	}
}

func (o *Object) gone() {
	if o.dead {
		return
	}
	o.dead = true
	if o.Gone != nil {
		o.Gone()
	}
}

// Request is what an app asks of an object. Its arguments are read by their place.
type Request struct {
	Name   string
	Object *Object
	values []wayland.Value
	taken  []bool
}

func (r *Request) Int(i int) int { return int(r.values[i].(int32)) }

func (r *Request) Uint(i int) uint32 { return r.values[i].(uint32) }

func (r *Request) Fixed(i int) float64 { return float64(r.values[i].(wayland.Fixed)) / 256 }

func (r *Request) Text(i int) string { return r.values[i].(string) }

// Other is another object of the app, or nil where the protocol allows none.
func (r *Request) Other(i int) *Object { return r.values[i].(*Object) }

// Made is the object the request makes.
func (r *Request) Made(i int) *Object { return r.values[i].(*Object) }

// FD is a file the app sent, from now on the caller's to close.
func (r *Request) FD(i int) int {
	r.taken[i] = true
	return int(r.values[i].(wayland.FD))
}

func (r *Request) closeFDs() {
	for i, v := range r.values {
		if fd, ok := v.(wayland.FD); ok && !r.taken[i] {
			syscall.Close(int(fd))
		}
	}
}
