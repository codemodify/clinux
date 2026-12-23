package main

import (
	"errors"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/apps"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	_ "goframework.io/codecs-container-matroska" // WebM
	_ "goframework.io/codecs-video-vp9/encoder"  // VP9
	encode "goframework.io/video-encode"
)

// recording is a screen filmed into a video file: VP9 in WebM, by goframework's
// video-encode, its pictures encoded apart from the display's loop (live mode).
type recording struct {
	path  string
	file  *os.File
	enc   *encode.Encoder
	film  *apps.Streamed
	size  image.Point // even: what the encoder takes
	start time.Time
	last  time.Time
	err   error // the first failure; the recording ends at it
}

// recordFPS is how many pictures a second a recording takes at most; none while nothing
// changes, each picture lasting until the next.
const recordFPS = 30

func (r *recording) Wants() bool {
	return r.err == nil && time.Since(r.last) >= time.Second/recordFPS
}

func (r *recording) Put(pix []byte, stride int) bool {
	if r.err != nil {
		return true
	}
	now := time.Now()
	img := &image.RGBA{Pix: pix, Stride: stride, Rect: image.Rectangle{Max: r.size}}
	switch err := r.enc.WriteFrame(img, now.Sub(r.start)); {
	case errors.Is(err, encode.ErrDropped): // the encoder is behind: the picture before lasts
	case err != nil:
		r.err = err
	}
	r.last = now
	return true
}

func (r *recording) Resize(width, height int) error {
	if width&^1 != r.size.X || height&^1 != r.size.Y {
		r.err = errors.New("the screen changed its size")
		return r.err
	}
	return nil
}

// record starts filming a screen into a file, and tells the shell.
func (d *display) record(o talk.Record) {
	tell := func(r talk.Recorded) { d.shell.line.tell(talk.News{Recorded: &r}) }
	if d.recording != nil {
		tell(talk.Recorded{Error: "the screen is being recorded already"})
		return
	}
	r, err := d.newRecording(o)
	if err != nil {
		log.Printf("recording: %v", err)
		tell(talk.Recorded{Error: err.Error()})
		return
	}
	d.recording = r
	d.desk.News = true
	r.film = d.desk.StreamFilm(0, o.Screen, true, r, func() { d.stopRecording() })
	log.Printf("recording screen %s into %s, %dx%d", o.Screen, r.path, r.size.X, r.size.Y)
	tell(talk.Recorded{Path: r.path, Started: true})
}

func (d *display) newRecording(o talk.Record) (*recording, error) {
	if !filepath.IsAbs(o.File) {
		return nil, errors.New("a recording needs a place to go")
	}
	size, ok := d.desk.StreamSize(0, o.Screen)
	if !ok {
		return nil, errors.New("there is no such screen")
	}
	size = image.Pt(size.X&^1, size.Y&^1) // 4:2:0 pictures are of even sizes
	if size.X < 2 || size.Y < 2 {
		return nil, errors.New("the screen is too small")
	}
	if err := os.MkdirAll(filepath.Dir(o.File), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(o.File, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	enc, err := encode.NewEncoder(f, encode.Options{
		Container: encode.WebM,
		Video:     encode.Video{Width: size.X, Height: size.Y, FPS: recordFPS, Queue: 4, Drop: true},
	})
	if err != nil {
		f.Close()
		os.Remove(o.File)
		return nil, err
	}
	now := time.Now()
	return &recording{path: o.File, file: f, enc: enc, size: size, start: now, last: now.Add(-time.Second)}, nil
}

// stopRecording ends the recording, if there is one: the file is finished apart from the
// display's loop, and the shell told where it is.
func (d *display) stopRecording() {
	r := d.recording
	if r == nil {
		return
	}
	d.recording = nil
	d.desk.News = true // the shell's state no longer names it
	r.film.Stop()
	go func() {
		done := r.finish()
		d.saved <- func() { d.shell.line.tell(talk.News{Recorded: &done}) }
	}()
}

// finishRecording ends a recording and waits until its file is whole: the display ends.
func (d *display) finishRecording() {
	if r := d.recording; r != nil {
		d.recording = nil
		r.film.Stop()
		r.finish()
	}
}

// finish encodes what is queued and writes the file's indexes.
func (r *recording) finish() talk.Recorded {
	err := errors.Join(r.err, r.enc.Close(), r.file.Close())
	log.Printf("recording %s: ended, %d pictures dropped: %v", r.path, r.enc.Queue().Dropped, err)
	done := talk.Recorded{Path: r.path, Over: true}
	if err != nil {
		done.Error = fmt.Sprintf("the recording broke off: %v", err)
	}
	return done
}
