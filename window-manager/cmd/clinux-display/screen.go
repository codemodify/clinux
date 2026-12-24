package main

import (
	"errors"
	"fmt"
	"image"
	"log"
	"math"
	"os"
	"strconv"
	"syscall"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/apps"
	"github.com/codemodify/clinux/window-manager/internal/kms"
	"github.com/codemodify/clinux/window-manager/internal/setup"
	paint2d "goframework.io/graphics-paint2d"
	gles "goframework.io/graphics-paint2d-gpu-gles"
)

// trace tells how long each picture took.
var trace = os.Getenv("CLINUX_TRACE") != ""

// CLINUX_SLOW=10 shows the effects ten times slower.
func init() {
	if n, err := strconv.Atoi(os.Getenv("CLINUX_SLOW")); err == nil && n > 0 {
		apps.Slow = time.Duration(n)
	}
}

// screen paints one screen and shows what it painted.
type screen struct {
	*kms.Screen
	is      *apps.Screen
	card    *kms.Card
	device  *gles.Device
	context *paint2d.Context
	w, h    int

	damage   []paint2d.Rect // what must be painted again
	waiting  bool           // a picture is on its way to the screen
	since    time.Time      // when it went
	pacing   bool           // it will say when the next one would have been
	trouble  error          // why the last picture was not shown
	shown    *paint2d.FrameBuffer
	next     *paint2d.FrameBuffer
	pictures map[uint64]*kms.Picture
	own      [2]*kms.Picture // where the painter has no buffers the card can show
	turn     int
	missed   [2][]paint2d.Rect
	frames   int

	// Night light, the gains of red, green and blue, and a colour filter: made by the
	// card when it can, else by mix and tint as pictures are copied.
	warmth   [3]float64
	filter   setup.Colours
	coloured bool // warmth and filter are on the screen
	tint     *[3][256]byte
	mix      *[3][3][256]int32 // each colour's part in each, times 256
}

// colour makes the screen's colours as warm as the gains say, through the filter, from
// its next picture.
func (s *screen) colour(gains [3]float64, filter setup.Colours) {
	if s.coloured && gains == s.warmth && filter == s.filter {
		return
	}
	s.warmth, s.filter, s.coloured, s.tint, s.mix = gains, filter, true, nil, nil
	matrix, invert := filter.Matrix()
	if !s.Colours(gains, invert, matrix) {
		s.Colours([3]float64{1, 1, 1}, false, kms.Identity) // all of it in the copying
		s.tint, s.mix = tints(gains, invert), mixes(matrix)
	}
	s.damageAll()
	for i := range s.missed {
		s.missed[i] = []paint2d.Rect{paint2d.XYWH(0, 0, float32(s.w), float32(s.h))}
	}
}

// tints are the gains, after turning round if invert says, as tables; nil for none.
func tints(gains [3]float64, invert bool) *[3][256]byte {
	if gains == [3]float64{1, 1, 1} && !invert {
		return nil
	}
	t := new([3][256]byte)
	for c, gain := range gains {
		for v := range 256 {
			in := v
			if invert {
				in = 255 - v
			}
			t[c][v] = byte(float64(in)*gain + .5)
		}
	}
	return t
}

// mixes are the matrix as tables; nil for the identity.
func mixes(matrix [9]float64) *[3][3][256]int32 {
	if matrix == kms.Identity {
		return nil
	}
	m := new([3][3][256]int32)
	for row := range 3 {
		for col := range 3 {
			for v := range 256 {
				m[row][col][v] = int32(math.Round(matrix[row*3+col] * float64(v) * 256))
			}
		}
	}
	return m
}

// mixed is a pixel's red, green and blue mixed by the tables.
func mixed(m *[3][3][256]int32, r, g, b byte) (byte, byte, byte) {
	var out [3]byte
	for row := range 3 {
		v := (m[row][0][r] + m[row][1][g] + m[row][2][b] + 128) >> 8
		out[row] = byte(min(max(v, 0), 255))
	}
	return out[0], out[1], out[2]
}

func newScreen(card *kms.Card, k *kms.Screen) (*screen, error) {
	s := &screen{Screen: k, card: card, w: int(k.Mode.Width), h: int(k.Mode.Height), pictures: map[uint64]*kms.Picture{}}
	var formats []paint2d.FrameFormat
	for _, f := range k.Formats {
		if f.Fourcc == paint2d.FourccXRGB8888 {
			formats = append(formats, f)
		}
	}
	var err error
	// Scanout: the card shows these buffers as they are; xe (Intel since Lunar Lake)
	// refuses any made without saying so (R1004).
	s.device, err = gles.NewDeviceFrames(paint2d.FramesOptions{Width: s.w, Height: s.h, Formats: formats, DeviceFD: card.FD(), Scanout: true, Presenter: s})
	if err != nil {
		return nil, fmt.Errorf("paint for %s: %w", k.Name, err)
	}
	s.context = paint2d.NewContextDevice(s.device)
	s.damageAll()
	return s, nil
}

// hurt notes pixels that must be painted again. What overlaps becomes one area.
func (s *screen) hurt(r image.Rectangle) {
	if r.Empty() {
		return
	}
	area := paint2d.XYWH(float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()))
	for i := 0; i < len(s.damage); i++ {
		o := s.damage[i]
		if o.Min.X < area.Max.X && area.Min.X < o.Max.X && o.Min.Y < area.Max.Y && area.Min.Y < o.Max.Y {
			area.Min.X, area.Min.Y = min(area.Min.X, o.Min.X), min(area.Min.Y, o.Min.Y)
			area.Max.X, area.Max.Y = max(area.Max.X, o.Max.X), max(area.Max.Y, o.Max.Y)
			s.damage = append(s.damage[:i], s.damage[i+1:]...)
			i = -1
		}
	}
	s.damage = append(s.damage, area)
}

func (s *screen) damageAll() {
	s.damage = []paint2d.Rect{paint2d.XYWH(0, 0, float32(s.w), float32(s.h))}
}

// errColoursCopied ends showing the painter's own buffers, for night light or a colour
// filter the card can not do.
var errColoursCopied = errors.New("colours are changed as pictures are copied")

// PresentBuffer shows a frame that is already in the card's memory.
func (s *screen) PresentBuffer(b *paint2d.FrameBuffer, _ []paint2d.Rect, fence int) error {
	if fence >= 0 {
		defer syscall.Close(fence)
	}
	if s.tint != nil || s.mix != nil {
		// The card can not change the colours itself: they change as pictures are copied.
		log.Printf("%s: the card can not change colours itself; copying pictures instead", s.Name)
		return errColoursCopied
	}
	p := s.pictures[b.ID]
	if p == nil {
		var err error
		if p, err = s.card.Import(b); err != nil {
			log.Printf("%s: %v; copying pictures instead", s.Name, err)
			return err
		}
		s.pictures[b.ID] = p
	}
	lit := s.Lit()
	if err := s.Show(p, fence); err != nil {
		if !lit && !errors.Is(err, syscall.EACCES) {
			return err // perhaps copying helps
		}
		s.trouble = err
		return paint2d.ErrFrameBusy // it is not the buffer's fault
	}
	s.next, s.waiting = b, true
	s.since = time.Now()
	return nil
}

// PresentImage shows a frame by copying what changed into the card's memory.
func (s *screen) PresentImage(img *paint2d.Image, damage []paint2d.Rect) error {
	if damage == nil {
		damage = []paint2d.Rect{paint2d.XYWH(0, 0, float32(s.w), float32(s.h))}
	}
	for i := range s.missed {
		s.missed[i] = append(s.missed[i], damage...)
	}
	p := s.own[s.turn]
	if p == nil {
		var err error
		if p, err = s.card.NewPicture(s.w, s.h); err != nil {
			return err
		}
		s.own[s.turn] = p
		s.missed[s.turn] = []paint2d.Rect{paint2d.XYWH(0, 0, float32(s.w), float32(s.h))}
	}
	stride := img.Stride
	if stride == 0 {
		stride = img.Width * 4
	}
	for _, r := range s.missed[s.turn] {
		x0, y0 := max(0, int(r.Min.X)), max(0, int(r.Min.Y))
		x1, y1 := min(s.w, int(r.Max.X+.999)), min(s.h, int(r.Max.Y+.999))
		for y := y0; y < y1; y++ {
			from, to := img.Pix[y*stride+x0*4:y*stride+x1*4], p.Pix[y*p.Stride+x0*4:]
			if m := s.mix; m != nil {
				t := s.tint
				for i := 0; i+3 < len(from); i += 4 {
					r, g, b := mixed(m, from[i], from[i+1], from[i+2])
					if t != nil {
						r, g, b = t[0][r], t[1][g], t[2][b]
					}
					to[i], to[i+1], to[i+2], to[i+3] = b, g, r, 255
				}
				continue
			}
			if t := s.tint; t != nil {
				for i := 0; i+3 < len(from); i += 4 {
					to[i], to[i+1], to[i+2], to[i+3] = t[2][from[i+2]], t[1][from[i+1]], t[0][from[i]], 255
				}
				continue
			}
			for i := 0; i+3 < len(from); i += 4 { // the card's order is blue, green, red
				to[i], to[i+1], to[i+2], to[i+3] = from[i+2], from[i+1], from[i], 255
			}
		}
	}
	s.missed[s.turn] = nil
	if err := s.Show(p, -1); err != nil {
		return err
	}
	s.turn, s.waiting = 1-s.turn, true
	s.since = time.Now()
	return nil
}

// flipped is called when the last picture has reached the screen.
func (s *screen) flipped() {
	s.waiting = false
	if s.shown != nil && s.shown != s.next {
		s.device.ReleaseBuffer(s.shown)
	}
	s.shown = s.next
}

// paint draws what changed, unless the last picture is still on its way.
// It says whether there is a new picture.
func (s *screen) paint(draw func(c *paint2d.Context, area paint2d.Rect)) (bool, error) {
	if s.waiting || len(s.damage) == 0 {
		return false, nil
	}
	if trace {
		defer func(from time.Time, areas []paint2d.Rect) {
			log.Printf("%s: %v for %v", s.Name, time.Since(from).Round(10*time.Microsecond), areas)
		}(time.Now(), append([]paint2d.Rect(nil), s.damage...))
	}
	if err := s.device.BeginFrame(); err != nil {
		return false, err
	}
	for _, r := range s.damage {
		s.context.Save()
		s.context.ClipDeviceRect(r)
		draw(s.context, r)
		s.context.Restore()
	}
	if err := s.device.EndFrame(); err != nil {
		return false, err
	}
	s.device.SetPresentDamage(s.damage)
	s.trouble = nil
	err := s.device.Present()
	if s.trouble != nil {
		return false, s.trouble
	}
	if errors.Is(err, paint2d.ErrFrameBusy) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	s.damage = s.damage[:0]
	s.frames++
	return true, nil
}

// renew makes the pictures it copies to anew with the next paint. The card of a virtual
// machine loses them while the machine sleeps.
func (s *screen) renew() {
	for i, p := range s.own {
		if p != nil {
			p.Close()
			s.own[i] = nil
		}
	}
	s.Forget()
	s.damageAll()
}

func (s *screen) close() {
	s.Dark()
	for _, p := range s.pictures {
		p.Close()
	}
	s.renew()
	s.device.Close()
}

// flipPatience is how long a picture may take to reach the screen before the card is
// taken to have forgotten to say so. A screen waits for that word before it paints
// again, and one word lost would stop it for good: on a mini PC's first start the
// installer was never shown, and the pointer neither.
const flipPatience = time.Second

// flipDue is how long until the card's word is overdue; 0 for a screen that waits for
// nothing, or whose word is overdue already.
func (s *screen) flipDue(now time.Time) time.Duration {
	if !s.waiting {
		return 0
	}
	return max(0, flipPatience-now.Sub(s.since))
}

// lateFlip goes on without the card's word once it is overdue.
func (s *screen) lateFlip(now time.Time) bool {
	if !s.waiting || s.flipDue(now) > 0 {
		return false
	}
	log.Printf("%s: the card has not said for %v that the picture is shown; going on", s.Name, now.Sub(s.since).Round(time.Millisecond))
	s.flipped()
	return true
}
