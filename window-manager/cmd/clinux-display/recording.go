package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/apps"
	"github.com/codemodify/clinux/window-manager/internal/talk"
	_ "goframework.io/codecs-audio-opus" // Opus
	aspec "goframework.io/codecs-audio-spec"
	_ "goframework.io/codecs-container-matroska" // WebM
	_ "goframework.io/codecs-video-vp9/encoder"  // VP9
	pulse "goframework.io/system-audio-pulse"
	sound "goframework.io/system-audio-spec"
	encode "goframework.io/video-encode"
)

// recording is a screen filmed into a video file: VP9 in WebM, by goframework's
// video-encode, its pictures encoded apart from the display's loop (live mode), with
// what the machine plays as Opus: the sound of its output, never the microphone.
type recording struct {
	path  string
	file  *os.File
	enc   *encode.Encoder
	film  *apps.Streamed
	heard sound.Stream // what the machine plays; nil where there is no sound server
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
	sounds, monitor := pulse.New(pulse.Settings{}), ""
	if m, err := outputMonitor(sounds); err == nil {
		monitor = m
	} else {
		log.Printf("recording without sound: %v", err)
	}
	options := encode.Options{
		Container: encode.WebM,
		Video:     encode.Video{Width: size.X, Height: size.Y, FPS: recordFPS, Queue: 4, Drop: true},
	}
	if monitor != "" {
		options.Audio = &encode.Audio{Rate: soundRate, Channels: 2}
	}
	enc, err := encode.NewEncoder(f, options)
	if err != nil {
		f.Close()
		os.Remove(o.File)
		return nil, err
	}
	now := time.Now()
	r := &recording{path: o.File, file: f, enc: enc, size: size, start: now, last: now.Add(-time.Second)}
	if monitor != "" {
		if err := r.listen(sounds, monitor); err != nil {
			log.Printf("recording without sound: %v", err) // the file has a silent sound stream
		}
	}
	return r, nil
}

// soundRate and soundPeriod are how the sound is taken: Opus's own rate, in its 20 ms
// packets.
const (
	soundRate   = 48000
	soundPeriod = 20 * time.Millisecond
)

// outputMonitor names the capture device that records what the default output plays.
func outputMonitor(sounds sound.System) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	devices, err := sounds.Devices(ctx)
	if err != nil {
		return "", err
	}
	output := ""
	for _, d := range devices {
		if d.Default&sound.Playback != 0 && d.Directions&sound.Playback != 0 {
			output = d.ID
		}
	}
	for _, d := range devices {
		if output != "" && d.Monitor == output {
			return d.ID, nil
		}
	}
	return "", errors.New("no output whose sound can be recorded")
}

// listen records what the output plays into the file, from now until finish. Each
// period's sound began a period before it is handed over.
func (r *recording) listen(sounds sound.System, monitor string) error {
	stream, err := sounds.Open(context.Background(), sound.Settings{
		Directions: sound.Capture, Capture: monitor, Period: soundPeriod, Name: "Screen recording",
		Format: aspec.Format{Rate: soundRate, Channels: 2, Sample: aspec.F32},
	}, func(in, _ *aspec.Frame) {
		if in != nil && in.Samples > 0 {
			r.enc.WriteAudio(in, max(0, time.Since(r.start)-soundPeriod)) // a failure shows at Close
		}
	})
	if err != nil {
		return err
	}
	if err = stream.Start(); err != nil {
		stream.Close()
		return err
	}
	r.heard = stream
	return nil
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
	if r.heard != nil {
		r.heard.Close() // its last sound written before the file is closed
	}
	err := errors.Join(r.err, r.enc.Close(), r.file.Close())
	log.Printf("recording %s: ended, %d pictures dropped: %v", r.path, r.enc.Queue().Dropped, err)
	done := talk.Recorded{Path: r.path, Over: true}
	if err != nil {
		done.Error = fmt.Sprintf("the recording broke off: %v", err)
	}
	return done
}
