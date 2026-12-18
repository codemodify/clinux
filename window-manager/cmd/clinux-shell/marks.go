package main

import (
	"math"

	"goframework.io/desktop-ui/style"
	paint2d "goframework.io/graphics-paint2d"
)

// Marks that the framework does not have. They are drawn in a box of 24 by 24.
var (
	markWifi       = [4]style.ToolIcon{drawn("clinux-wifi-0", wifi(0)), drawn("clinux-wifi-1", wifi(1)), drawn("clinux-wifi-2", wifi(2)), drawn("clinux-wifi-3", wifi(3))}
	markWired      = drawn("clinux-wired", wired)
	markOffline    = drawn("clinux-offline", offline)
	markBluetooth  = drawn("clinux-bluetooth", bluetooth)
	markSun        = drawn("clinux-brightness", sun)
	markPower      = drawn("clinux-power", power)
	markApps       = drawn("clinux-apps", squares)
	markMicrophone = drawn("clinux-microphone", microphone)
	markBattery    [11]style.ToolIcon
	markCharging   [11]style.ToolIcon
)

func init() {
	for i := range markBattery {
		name := string(rune('a' + i))
		markBattery[i] = drawn("clinux-battery-"+name, battery(i, false))
		markCharging[i] = drawn("clinux-charging-"+name, battery(i, true))
	}
}

func drawn(name string, draw func(p *pen)) style.ToolIcon {
	icon, err := style.RegisterIcon(name, func(ctx *paint2d.Context, b paint2d.Rect, col paint2d.Color) {
		draw(&pen{ctx, b, col, min(b.Dx(), b.Dy()) / 24})
	})
	if err != nil {
		panic(err)
	}
	return icon
}

type pen struct {
	ctx  *paint2d.Context
	box  paint2d.Rect
	ink  paint2d.Color
	unit float32
}

func (p *pen) at(x, y float32) paint2d.Point {
	return paint2d.Pt(p.box.Min.X+x*p.unit, p.box.Min.Y+y*p.unit)
}

func (p *pen) stroke() paint2d.Paint { return paint2d.StrokePaint(p.ink, 2*p.unit) }

func (p *pen) line(xy ...float32) {
	for i := 0; i+3 < len(xy); i += 2 {
		p.ctx.DrawLine(p.at(xy[i], xy[i+1]), p.at(xy[i+2], xy[i+3]), p.stroke())
	}
}

func (p *pen) dot(x, y, r float32) {
	p.ctx.DrawCircle(p.at(x, y), r*p.unit, paint2d.Fill(p.ink))
}

func (p *pen) arc(x, y, r, from, sweep float32) {
	p.ctx.DrawArc(p.at(x, y), r*p.unit, r*p.unit, from*math.Pi/180, sweep*math.Pi/180, p.stroke())
}

func (p *pen) rect(x, y, w, h, r float32, paint paint2d.Paint) {
	a, b := p.at(x, y), p.at(x+w, y+h)
	p.ctx.DrawRoundRect(paint2d.RectPts(a, b), r*p.unit, r*p.unit, paint)
}

// faint is for what is there but not in use.
func (p *pen) faint() *pen { q := *p; q.ink = p.ink.WithAlpha(p.ink.A * 0.3); return &q }

func wifi(bars int) func(p *pen) {
	return func(p *pen) {
		p.dot(12, 19, 1.8)
		for i := range 3 {
			q := p
			if i >= bars {
				q = p.faint()
			}
			q.arc(12, 19, 5+4.5*float32(i), 225, 90)
		}
	}
}

func wired(p *pen) {
	p.rect(4, 5, 16, 11, 2, p.stroke())
	p.line(12, 16, 12, 20)
	p.line(7, 20, 17, 20)
}

func offline(p *pen) {
	wired(p.faint())
	p.line(4, 21, 20, 3)
}

func bluetooth(p *pen) { p.line(7, 7.5, 17, 16.5, 12, 21, 12, 3, 17, 7.5, 7, 16.5) }

func sun(p *pen) {
	p.ctx.DrawCircle(p.at(12, 12), 4*p.unit, p.stroke())
	for i := range 8 {
		s, c := math.Sincos(float64(i) * math.Pi / 4)
		x, y := float32(c), float32(s)
		p.line(12+7.5*x, 12+7.5*y, 12+10*x, 12+10*y)
	}
}

func power(p *pen) {
	p.arc(12, 13, 8, -55, 290)
	p.line(12, 3, 12, 12)
}

func squares(p *pen) {
	for y := range 3 {
		for x := range 3 {
			p.rect(4+6.2*float32(x), 4+6.2*float32(y), 3.8, 3.8, 1, paint2d.Fill(p.ink))
		}
	}
}

func microphone(p *pen) {
	p.rect(9, 3, 6, 11, 3, p.stroke())
	p.arc(12, 11, 7, 0, 180)
	p.line(12, 18, 12, 21)
}

// battery is filled by tenths.
func battery(tenths int, charging bool) func(p *pen) {
	return func(p *pen) {
		p.rect(2, 7, 18, 10, 2.5, p.stroke())
		p.line(22.5, 10.5, 22.5, 13.5)
		q := p
		if charging {
			q = p.faint()
		}
		if tenths > 0 {
			q.rect(4.5, 9.5, 1.3*float32(tenths), 5, 1, paint2d.Fill(q.ink))
		}
		if charging {
			p.line(12.5, 8, 9, 12.5, 13, 12.5, 9.5, 16.5)
		}
	}
}
