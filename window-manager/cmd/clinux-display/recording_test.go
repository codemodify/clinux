package main

import (
	"bytes"
	"errors"
	"image"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	container "goframework.io/codecs-container-spec"
	encode "goframework.io/video-encode"
)

// A recording of a screen whose size is odd: the pictures are taken at most 30 a second,
// cut to an even size, and the file is a WebM with one VP9 stream of them, whole.
func TestRecording(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recording.webm")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	size := image.Pt(320, 240)
	enc, err := encode.NewEncoder(f, encode.Options{Container: encode.WebM,
		Video: encode.Video{Width: size.X, Height: size.Y, FPS: recordFPS, Queue: 4}})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	r := &recording{path: path, file: f, enc: enc, size: size, start: start, last: start.Add(-time.Second)}
	if r.Resize(321, 241) != nil {
		t.Fatal("the screen as it was, odd")
	}
	stride := 321 * 4
	pix := make([]byte, stride*241)
	put := 0
	for i := range 20 {
		for y := range 241 {
			for x := range 321 {
				o := y*stride + x*4
				pix[o], pix[o+1], pix[o+2], pix[o+3] = byte(x+i*8), byte(y), byte(i*12), 255
			}
		}
		if !r.Wants() {
			t.Fatalf("picture %d not wanted", i)
		}
		r.Put(pix, stride)
		put++
		r.last = time.Now()
		if r.Wants() {
			t.Fatal("a picture wanted at once after another")
		}
		r.last = r.last.Add(-time.Second / recordFPS) // as if a 30th of a second went by
	}
	done := r.finish()
	if done.Error != "" || !done.Over {
		t.Fatal(done)
	}

	raw, _ := os.ReadFile(path)
	if !bytes.Contains(raw, []byte{0x1c, 0x53, 0xbb, 0x6b}) {
		t.Error("the file has no cues: it cannot be seeked in")
	}
	data, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	demuxer, err := container.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	streams := demuxer.Streams()
	if len(streams) != 1 || streams[0].Codec != "vp9" || streams[0].Video.Width != 320 || streams[0].Video.Height != 240 {
		t.Fatalf("%+v", streams)
	}
	packets := 0
	var p container.Packet
	for {
		err := demuxer.Read(&p)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		packets++
	}
	if packets != put {
		t.Fatalf("%d pictures in the file, %d put", packets, put)
	}

	// A screen that changes its size ends the recording.
	if r.Resize(640, 480) == nil || r.Wants() {
		t.Error("a new size")
	}
}
