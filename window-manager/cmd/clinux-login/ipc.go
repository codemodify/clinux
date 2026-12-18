package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
)

// greetd's messages: the length of the JSON in the machine's byte order, then the JSON.

func readMessage(r io.Reader) (request, error) {
	var q request
	var size [4]byte
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return q, err
	}
	n := binary.NativeEndian.Uint32(size[:])
	if n > 1<<20 {
		return q, errors.New("too long a message")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return q, err
	}
	err := json.Unmarshal(data, &q)
	clear(data)
	return q, err
}

func writeMessage(w io.Writer, a response) error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	_, err = w.Write(append(binary.NativeEndian.AppendUint32(nil, uint32(len(data))), data...))
	return err
}

func nativeLength(n int) []byte    { return binary.NativeEndian.AppendUint32(nil, uint32(n)) }
func nativeUint32(b []byte) uint32 { return binary.NativeEndian.Uint32(b) }
