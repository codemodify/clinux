package apps

import (
	"github.com/codemodify/codalinux/window-manager/internal/protocols"
	"github.com/codemodify/codalinux/window-manager/internal/wire"
)

// bindMoments lets apps ask when exactly a picture of theirs was seen. Films keep step
// with their sound by it.
func (d *Desk) bindMoments(o *wire.Object) {
	const steady = 1 // the clock that never jumps
	o.Send("clock_id", uint32(steady))
	o.Handle = func(r *wire.Request) {
		if r.Name == "feedback" {
			s := surfaceOf(r.Other(0))
			s.next.moments = append(s.next.moments, r.Made(1))
		}
	}
}

// unseen says that pictures were replaced before they reached a screen.
func unseen(moments []*wire.Object) {
	for _, o := range moments {
		o.Send("discarded")
		o.Destroy()
	}
}

// seen tells when pictures reached a screen: in millionths of a second, and whether it
// was with the screen's own beat.
func (s *Screen) seen(moments []*wire.Object, micros int64, beat bool) {
	flags := uint32(0)
	if beat {
		s.beats++
		flags = protocols.WpPresentationFeedbackKindVsync | protocols.WpPresentationFeedbackKindHwClock | protocols.WpPresentationFeedbackKindHwCompletion
	}
	every := uint32(0)
	if s.Refresh > 0 {
		every = uint32(1e12 / int64(s.Refresh))
	}
	seconds := uint64(micros / 1e6)
	for _, o := range moments {
		for _, w := range s.outputs {
			if w.Client == o.Client {
				o.Send("sync_output", w)
			}
		}
		o.Send("presented", uint32(seconds>>32), uint32(seconds), uint32(micros%1e6*1000), every, uint32(s.beats>>32), uint32(s.beats), flags)
		o.Destroy()
	}
}
