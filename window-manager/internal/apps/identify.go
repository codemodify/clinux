package apps

import (
	"image"

	fonts "goframework.io/graphics-fonts/goframeworkui"
	paint2d "goframework.io/graphics-paint2d"
	glyphs "goframework.io/graphics-paint2d-glyphs"
)

// Identify shows on each screen, large in its middle, what names it, so that a person
// can tell which screen is which; nil takes the names away. names are by screen name.
func (d *Desk) Identify(names map[string]string) {
	for _, s := range d.screens {
		if _, ok := d.names[s.Name]; ok {
			d.damage(d.nameBox(s))
		}
		if _, ok := names[s.Name]; ok {
			d.damage(d.nameBox(s))
		}
	}
	d.names = names
}

// nameBox is where the name of a screen is shown, in the measure of windows.
func (d *Desk) nameBox(s *Screen) image.Rectangle {
	size := image.Pt(min(560, s.area.Dx()*8/10), 180)
	at := s.area.Min.Add(s.area.Size().Sub(size).Div(2))
	return image.Rectangle{Min: at, Max: at.Add(size)}
}

const nameHeight = 56

func (d *Desk) drawName(c *paint2d.Context, on *Screen, area image.Rectangle) {
	name, ok := d.names[on.Name]
	r := d.nameBox(on)
	if !ok || !area.Overlaps(r) {
		return
	}
	c.Save()
	defer c.Restore()
	c.ClipRoundRect(box(r), 20, 20)
	c.BackdropBlur(box(r), blur)
	c.DrawRect(box(r), paint2d.Fill(paint2d.RGBA(.08, .10, .13, .78)))
	line := accent
	line.A = .9
	c.DrawRoundRect(box(r.Inset(2)), 18, 18, paint2d.StrokePaint(line, 3))
	k := d.scale()
	f, err := glyphs.NewFace(fonts.MediumTTF(), 0, nameHeight*k)
	if err != nil {
		return
	}
	text := fit(f, name, float32(r.Dx()-40)*k)
	middle := r.Min.Add(r.Size().Div(2))
	c.Scale(1/k, 1/k)
	f.Draw(c, text, paint2d.Pt(float32(middle.X)*k-f.Advance(text)/2, float32(middle.Y)*k-f.Height()/2), ink)
}
