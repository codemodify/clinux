package main

import (
	"log"
	"slices"

	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// endParts are the parts at the end of the panel that can be dragged into another order,
// in the order they have at first. The clock is in the middle unless dragged among them.
var endParts = []string{"media", "language", "network", "bluetooth", "sound", "battery", "notifications", "quick"}

// order is the order of the parts at the end: as dragged, the clock among them or not,
// any part left out of it at its first place.
func (pp panelPrefs) order() []string {
	var out []string
	for _, id := range pp.Order {
		if (slices.Contains(endParts, id) || id == "clock") && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for i, id := range endParts {
		if slices.Contains(out, id) {
			continue
		}
		at := len(out)
		if i > 0 { // after the one before it at first
			if j := slices.Index(out, endParts[i-1]); j >= 0 {
				at = j + 1
			}
		}
		out = slices.Insert(out, at, id)
	}
	return out
}

// endTile is a part at the end of the panel, by its name.
func (p *panel) endTile(id string) *tile {
	switch id {
	case "media":
		return p.media
	case "language":
		return p.language
	case "network":
		return p.network
	case "bluetooth":
		return p.bluetooth
	case "sound":
		return p.sound
	case "battery":
		return p.battery
	case "notifications":
		return p.bell
	case "quick":
		return p.quick
	case "clock":
		return p.clock
	}
	return nil
}

// arrangeEnd puts the parts at the end in their order, and the clock in the middle or
// among them.
func (p *panel) arrangeEnd(order []string) {
	want := []widget.Component{p.focus, p.fold, p.appletRows["end"], p.recording, p.filming, p.film}
	for _, id := range order {
		if t := p.endTile(id); t != nil {
			want = append(want, t)
		}
	}
	middle := []widget.Component{p.appletRows["middle"]}
	if !slices.Contains(order, "clock") {
		middle = slices.Insert(middle, 0, widget.Component(p.clock))
	}
	for _, c := range []struct {
		box  interface{ Children() []widget.Component }
		want []widget.Component
	}{{p.bar.end, want}, {p.bar.middle, middle}} {
		if slices.Equal(c.box.Children(), c.want) {
			continue
		}
		box := c.box.(interface {
			ClearChildren()
			Add(widget.Component)
		})
		box.ClearChildren()
		for _, k := range c.want {
			box.Add(k)
		}
	}
	p.bar.RequestLayout()
}

// dragPart moves a part at the end as it is dragged; let go, the order is kept. The clock
// dragged out of the end goes back to the middle.
func (p *panel) dragPart(id string, at paint2d.Point, done bool) {
	order := slices.DeleteFunc(slices.Clone(p.dragging), func(x string) bool { return x == id })
	if p.dragging == nil {
		order = slices.DeleteFunc(p.prefs.order(), func(x string) bool { return x == id })
	}
	along := func(r paint2d.Rect) (float32, float32) {
		if p.prefs.upright() {
			return r.Min.Y, r.Max.Y
		}
		return r.Min.X, r.Max.X
	}
	pos := at.X
	if p.prefs.upright() {
		pos = at.Y
	}
	end := widget.ToWindow(p.bar.end, p.bar.end.LocalBounds())
	from, _ := along(end)
	i := 0
	for ; i < len(order); i++ {
		t := p.endTile(order[i])
		if t == nil || !t.Visible() {
			continue
		}
		a, b := along(widget.ToWindow(t, t.LocalBounds()))
		if pos < (a+b)/2 {
			break
		}
	}
	if id != "clock" || pos >= from-12 {
		order = slices.Insert(order, i, id)
	}
	p.dragging = order
	p.arrangeEnd(order)
	if !done {
		return
	}
	p.dragging = nil
	pp := p.s.panelPrefs
	pp.Order = order
	if slices.Equal(order, endParts) {
		pp.Order = nil
	}
	if err := p.s.savePanelPrefs(pp); err != nil {
		log.Printf("the panel's settings: %v", err)
	}
}
