package input

import (
	"math"
	"testing"
)

func TestPenFeel(t *testing.T) {
	soft := newPenFeel(map[string]string{"PenPressure": "soft", "PenButton": "middle", "PenButton2": "none"})
	e := Event{Kind: Pen, Pen: PenMoved, Pressure: .25}
	if !soft.feel(&e) || e.Pressure <= .25 || e.Pressure >= 1 {
		t.Errorf("a light touch on a soft pen is %v", e.Pressure)
	}
	lower := Event{Kind: Pen, Pen: PenButton, Code: btnStylus, Pressed: true}
	if !soft.feel(&lower) || lower.Code != btnStylus2 {
		t.Errorf("the lower button is %#x, not a middle click", lower.Code)
	}
	upper := Event{Kind: Pen, Pen: PenButton, Code: btnStylus2, Pressed: true}
	if soft.feel(&upper) {
		t.Error("a button set to do nothing still did")
	}
	firm := newPenFeel(map[string]string{"PenPressure": "firm", "PenButton": "right", "PenButton2": "middle"})
	e = Event{Kind: Pen, Pen: PenMoved, Pressure: .5}
	if firm.feel(&e); math.Abs(e.Pressure-math.Pow(.5, 1.7)) > 1e-9 {
		t.Errorf("half way on a firm pen is %v", e.Pressure)
	}
	// A tablet never set up, and a pen of no tablet, are as they come.
	var none penFeel
	e = Event{Kind: Pen, Pen: PenButton, Code: btnStylus, Pressure: .5}
	if !none.feel(&e) || e.Code != btnStylus || e.Pressure != .5 {
		t.Error(e)
	}
}
