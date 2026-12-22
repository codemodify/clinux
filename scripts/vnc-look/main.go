// vnc-look is a VNC viewer for the desktop test: it logs in with the password, takes one
// whole picture, prints its size and the colour of a pixel, and presses the keys given
// (X keysyms in hex), letting them go in turn.
//
//	vnc-look ADDRESS PASSWORD X Y [KEYSYM...]
//
// It prints "size W H pixel R G B", and exits 2 when the password is refused.
package main

import (
	"bufio"
	"crypto/des"
	"encoding/binary"
	"fmt"
	"io"
	"math/bits"
	"net"
	"os"
	"slices"
	"strconv"
	"time"
)

func main() {
	if len(os.Args) < 5 {
		fmt.Fprintln(os.Stderr, "vnc-look ADDRESS PASSWORD X Y [KEYSYM...]")
		os.Exit(1)
	}
	if err := look(os.Args[1], os.Args[2], os.Args[3], os.Args[4], os.Args[5:]); err != nil {
		fmt.Fprintln(os.Stderr, "vnc-look:", err)
		if err == errRefused {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

var errRefused = fmt.Errorf("the password was refused")

func look(address, password, atX, atY string, keys []string) error {
	conn, err := net.DialTimeout("tcp", address, 10*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(60 * time.Second))
	in := bufio.NewReader(conn)
	read := func(n int) ([]byte, error) {
		b := make([]byte, n)
		_, err := io.ReadFull(in, b)
		return b, err
	}
	version, err := read(12)
	if err != nil {
		return err
	}
	if string(version) != "RFB 003.008\n" {
		return fmt.Errorf("the server speaks %q", version)
	}
	conn.Write([]byte("RFB 003.008\n"))
	n, err := read(1)
	if err != nil {
		return err
	}
	types, err := read(int(n[0]))
	if err != nil || !slices.Contains(types, 2) {
		return fmt.Errorf("no VNC password offered: %v %v", types, err)
	}
	conn.Write([]byte{2})
	challenge, err := read(16)
	if err != nil {
		return err
	}
	key := make([]byte, 8)
	copy(key, password)
	for i := range key {
		key[i] = bits.Reverse8(key[i])
	}
	block, _ := des.NewCipher(key)
	answer := make([]byte, 16)
	block.Encrypt(answer, challenge)
	block.Encrypt(answer[8:], challenge[8:])
	conn.Write(answer)
	result, err := read(4)
	if err != nil {
		return err
	}
	if binary.BigEndian.Uint32(result) != 0 {
		return errRefused
	}
	conn.Write([]byte{1}) // shared
	init, err := read(24)
	if err != nil {
		return err
	}
	w, h := int(binary.BigEndian.Uint16(init)), int(binary.BigEndian.Uint16(init[2:]))
	if init[4] != 32 || init[7] != 1 {
		return fmt.Errorf("pixels of %d bits", init[4])
	}
	redShift, greenShift, blueShift := init[14], init[15], init[16]
	var order binary.ByteOrder = binary.LittleEndian
	if init[6] != 0 {
		order = binary.BigEndian
	}
	if _, err := read(int(binary.BigEndian.Uint32(init[20:]))); err != nil { // the name
		return err
	}
	conn.Write([]byte{2, 0, 0, 1, 0, 0, 0, 0}) // Raw only
	ask := []byte{3, 0, 0, 0, 0, 0}
	ask = binary.BigEndian.AppendUint16(ask, uint16(w))
	ask = binary.BigEndian.AppendUint16(ask, uint16(h))
	conn.Write(ask)
	x, _ := strconv.Atoi(atX)
	y, _ := strconv.Atoi(atY)
	x, y = min(max(x, 0), w-1), min(max(y, 0), h-1)
	var pixel uint32
	found := false
	for !found {
		head, err := read(4)
		if err != nil {
			return err
		}
		if head[0] != 0 {
			return fmt.Errorf("a message %d", head[0])
		}
		for range binary.BigEndian.Uint16(head[2:]) {
			r, err := read(12)
			if err != nil {
				return err
			}
			rx, ry := int(binary.BigEndian.Uint16(r)), int(binary.BigEndian.Uint16(r[2:]))
			rw, rh := int(binary.BigEndian.Uint16(r[4:])), int(binary.BigEndian.Uint16(r[6:]))
			switch int32(binary.BigEndian.Uint32(r[8:])) {
			case 0:
				pix, err := read(rw * rh * 4)
				if err != nil {
					return err
				}
				if x >= rx && x < rx+rw && y >= ry && y < ry+rh {
					pixel, found = order.Uint32(pix[((y-ry)*rw+x-rx)*4:]), true
				}
			case -223: // the new size: the picture follows
				w, h = rw, rh
			default:
				return fmt.Errorf("an encoding not asked for")
			}
		}
	}
	fmt.Printf("size %d %d pixel %d %d %d\n", w, h, pixel>>redShift&255, pixel>>greenShift&255, pixel>>blueShift&255)
	for _, k := range keys {
		sym, err := strconv.ParseUint(k, 16, 32)
		if err != nil {
			return err
		}
		conn.Write(binary.BigEndian.AppendUint32([]byte{4, 1, 0, 0}, uint32(sym)))
		time.Sleep(50 * time.Millisecond)
	}
	for _, k := range slices.Backward(keys) {
		sym, _ := strconv.ParseUint(k, 16, 32)
		conn.Write(binary.BigEndian.AppendUint32([]byte{4, 0, 0, 0}, uint32(sym)))
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	return nil
}
