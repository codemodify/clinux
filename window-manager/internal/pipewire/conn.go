package pipewire

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// A message is 16 bytes of header, then its POD: the object it is for, the method or
// event with the size of the POD, a sequence number and how many files came with it.
const headerSize = 16

// The most files one message may bring.
const maxFiles = 28

type message struct {
	id    uint32
	op    uint8
	seq   uint32
	body  []byte
	files []int
}

// conn is the socket to PipeWire.
type conn struct {
	c *net.UnixConn

	mu  sync.Mutex // the writing
	seq uint32

	in    []byte // read, not yet taken
	files []int  // came, not yet taken by a message
}

// socketPath is PipeWire's socket, as libpipewire finds it.
func socketPath() string {
	name := os.Getenv("PIPEWIRE_REMOTE")
	if name == "" {
		name = "pipewire-0"
	}
	if filepath.IsAbs(name) {
		return name
	}
	dir := os.Getenv("PIPEWIRE_RUNTIME_DIR")
	if dir == "" {
		dir = os.Getenv("XDG_RUNTIME_DIR")
	}
	return filepath.Join(dir, name)
}

func dial(path string) (*conn, error) {
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	return &conn{c: c}, nil
}

// send writes a message: to the object id, its method op, with a body written by body.
func (c *conn) send(id uint32, op uint8, body func(w *writer)) error {
	w := &writer{b: make([]byte, headerSize, 256)}
	body(w)
	size := len(w.b) - headerSize
	if size > 0xffffff {
		return errors.New("pipewire: a message is too big")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	le.PutUint32(w.b, id)
	le.PutUint32(w.b[4:], uint32(op)<<24|uint32(size))
	le.PutUint32(w.b[8:], c.seq)
	le.PutUint32(w.b[12:], 0)
	c.seq = (c.seq + 1) & 0x7fffffff
	_, err := c.c.Write(w.b)
	return err
}

// receive reads the next message. Its files are the caller's to close.
func (c *conn) receive() (message, error) {
	for {
		if len(c.in) >= headerSize {
			size := int(le.Uint32(c.in[4:]) & 0xffffff)
			n := int(le.Uint32(c.in[12:]))
			if n > maxFiles || n > len(c.files) && len(c.in) >= headerSize+size {
				return message{}, fmt.Errorf("pipewire: a message names %d files, %d came", n, len(c.files))
			}
			if len(c.in) >= headerSize+size && n <= len(c.files) {
				m := message{
					id:   le.Uint32(c.in),
					op:   uint8(le.Uint32(c.in[4:]) >> 24),
					seq:  le.Uint32(c.in[8:]),
					body: append([]byte(nil), c.in[headerSize:headerSize+size]...),
				}
				m.files = append([]int(nil), c.files[:n]...)
				c.files = c.files[n:]
				c.in = c.in[headerSize+size:]
				return m, nil
			}
		}
		buf, oob := make([]byte, 64*1024), make([]byte, syscall.CmsgSpace(maxFiles*4))
		n, oobn, _, _, err := c.c.ReadMsgUnix(buf, oob)
		if oobn > 0 {
			if msgs, err := syscall.ParseSocketControlMessage(oob[:oobn]); err == nil {
				for _, m := range msgs {
					if fds, err := syscall.ParseUnixRights(&m); err == nil {
						for _, fd := range fds {
							syscall.CloseOnExec(fd)
						}
						c.files = append(c.files, fds...)
					}
				}
			}
		}
		if n > 0 {
			c.in = append(c.in, buf[:n]...)
			continue
		}
		if err == nil {
			err = errors.New("pipewire: the connection is over")
		}
		return message{}, err
	}
}

func (c *conn) close() {
	c.c.Close()
	for _, fd := range c.files {
		syscall.Close(fd)
	}
	c.files = nil
}
