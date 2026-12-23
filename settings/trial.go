package main

import (
	"context"

	"github.com/codemodify/alinux/system-config/engine"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
)

// newTrial is the line above the page that tells of a change tried for now, with Undo
// and Keep.
func (w *window) newTrial() *widgets.FlexBox {
	w.trialText = widgets.NewLabel("")
	w.trialText.Wrap = true
	answer := func(work func(ctx context.Context, p *engine.Pending) error) {
		p := w.tried
		if p == nil {
			return
		}
		w.tried = nil
		w.trial.SetVisible(false)
		w.background(func() func() {
			err := work(context.Background(), p)
			return func() {
				if err != nil {
					widgets.Warn(w.root, "Settings", sentence(err.Error()), nil)
				}
				w.refresh()
			}
		})
	}
	undo := widgets.NewButton("Undo", func() {
		answer(func(ctx context.Context, p *engine.Pending) error { return w.service.Undo(ctx, p.ID, true) })
	})
	keep := widgets.NewButton("Keep", func() {
		answer(func(ctx context.Context, _ *engine.Pending) error { return w.service.Keep(ctx) })
	})
	keep.Primary = true
	w.trial = widgets.NewRow().WithGap(10).WithPadding(24, 8, 24, 8).WithAlign(layout.AlignCenter)
	w.trial.AddFlex(w.trialText, 1)
	w.trial.Add(undo)
	w.trial.Add(keep)
	w.trial.SetVisible(false)
	return w.trial
}

// showTrial tells of a change tried for now: kept, it stays; undone, or at the end of
// the session, it goes back.
func (w *window) showTrial(p *engine.Pending) {
	w.tried = p
	w.trialText.SetText("Trying: " + p.Title + ". It goes back when you log out, unless you keep it.")
	w.trial.SetVisible(true)
	w.trial.RequestLayout()
}
