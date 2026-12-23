package setup

import (
	"fmt"
	"image"
	"math/rand"
	"slices"
	"testing"
	"time"
)

func monitor(name, model string, wide, high, mmX, mmY int) Monitor {
	mode := fmt.Sprintf("%dx%d@60.00", wide, high)
	return Monitor{name, model, []string{mode, "1024x768@60.00", "1024x768@75.03"}, mode, mmX, mmY}
}

func TestScale(t *testing.T) {
	for _, c := range []struct {
		what      string
		m         Monitor
		low, high float64
	}{
		{"24 inch, full HD", monitor("DP-1", "", 1920, 1080, 531, 299), 1, 1},
		{"27 inch, 1440 lines", monitor("DP-1", "", 2560, 1440, 597, 336), 1, 1},
		{"27 inch, 4K", monitor("DP-1", "", 3840, 2160, 597, 336), 1.4, 1.6},
		{"32 inch, 4K", monitor("DP-1", "", 3840, 2160, 697, 392), 1.2, 1.35},
		{"27 inch, 5K", monitor("DP-1", "", 5120, 2880, 597, 336), 1.9, 2.1},
		{"laptop, 15.6 inch full HD", monitor("eDP-1", "", 1920, 1080, 344, 194), 1, 1.1},
		{"laptop, 13.3 inch full HD", monitor("eDP-1", "", 1920, 1080, 294, 165), 1.2, 1.3},
		{"laptop, 13.5 inch", monitor("eDP-1", "", 2256, 1504, 285, 190), 1.4, 1.6},
		{"laptop, 14 inch", monitor("eDP-1", "", 2880, 1800, 302, 189), 1.7, 1.9},
		{"television", monitor("HDMI-A-1", "", 3840, 2160, 160, 90), 1, 1},
		{"not told", monitor("Virtual-1", "", 1280, 800, 0, 0), 1, 1},
	} {
		s := c.m.Scale(c.m.Preferred)
		if s < c.low || s > c.high {
			t.Errorf("%s: %v", c.what, s)
		}
		size, _ := Size(c.m.Preferred)
		if m := (Screen{Mode: c.m.Preferred, Scale: s}).Measure(); float64(m.X)*s != float64(size.X) && fmt.Sprintf("%.3f", float64(m.X)*s) != fmt.Sprintf("%.3f", float64(size.X)) {
			t.Errorf("%s: %v does not divide it evenly", c.what, s)
		}
	}
}

func TestChoose(t *testing.T) {
	a, b, c := monitor("HDMI-A-1", "A", 1920, 1080, 531, 299), monitor("DP-1", "B", 1920, 1080, 531, 299), monitor("eDP-1", "C", 1920, 1080, 344, 194)
	at := func(list []Screen) (out []image.Point) {
		for _, s := range list {
			out = append(out, image.Pt(s.X, s.Y))
		}
		return
	}
	if got := at(Choose([]Monitor{a, c}, Wanted{})); !slices.Equal(got, []image.Point{{1920, 0}, {0, 0}}) {
		t.Errorf("the laptop's own screen is not the left one: %v", got)
	}
	full := func(x, y int) Screen { return Screen{On: true, Mode: a.Preferred, Scale: 1, X: x, Y: y} }
	w := Wanted{Screens: map[string]Screen{"desc:A": full(0, 0), "DP-1": full(1920, 0), "desc:C": full(3840, 0)}}
	if got := at(Choose([]Monitor{c, a, b}, w)); !slices.Equal(got, []image.Point{{3840, 0}, {0, 0}, {1920, 0}}) {
		t.Errorf("not where they were put: %v", got)
	}
	if got := at(Choose([]Monitor{a, c}, w)); !slices.Equal(got, []image.Point{{0, 0}, {1920, 0}}) {
		t.Errorf("a gap where the middle one was: %v", got)
	}
	w.Screens["desc:C"] = full(-1920, 100)
	if got := at(Choose([]Monitor{a, c}, w)); !slices.Equal(got, []image.Point{{1920, 0}, {0, 100}}) {
		t.Errorf("left of the first: %v", got)
	}
	for k, s := range w.Screens {
		s.On = false
		w.Screens[k] = s
	}
	if got := Choose([]Monitor{a, c}, w); !got[0].On || got[1].On {
		t.Errorf("all off: %v", got)
	}
	w = Wanted{Screens: map[string]Screen{"desc:A": {On: true, Mode: "1024x768@74.9", Scale: 1.25}, "desc:B": {On: true, Mode: "5x5@1", Scale: 1}}}
	got := Choose([]Monitor{a, b}, w)
	if got[0].Mode != "1024x768@75.03" || got[1].Mode != b.Preferred {
		t.Errorf("modes %s, %s", got[0].Mode, got[1].Mode)
	}
	b.Model = "A" // two of the same
	if got := Choose([]Monitor{a, b}, w); got[0].Mode != a.Preferred || got[1].Mode != a.Preferred {
		t.Errorf("twins took what was meant for one: %v", got)
	}
}

// Whatever is wanted, no screen covers another, and the pointer reaches all of them.
func TestOneArea(t *testing.T) {
	for seed := range int64(3000) {
		r := rand.New(rand.NewSource(seed))
		var list []Monitor
		w := Wanted{Screens: map[string]Screen{}}
		for i := range 1 + r.Intn(5) {
			m := monitor(fmt.Sprintf("DP-%d", i), "", 640+r.Intn(4000), 480+r.Intn(3000), r.Intn(900), r.Intn(500))
			list = append(list, m)
			if r.Intn(3) > 0 {
				w.Screens[m.Name] = Screen{On: r.Intn(4) > 0, Mode: m.Modes[r.Intn(3)], Scale: r.Float64()*3 + .5,
					X: r.Intn(8000) - 4000, Y: r.Intn(4000) - 2000, Rotation: r.Intn(4)}
			}
		}
		if err := w.Check(); err != nil {
			t.Fatal(err)
		}
		var areas []image.Rectangle
		for _, s := range Choose(list, w) {
			if s.On {
				areas = append(areas, s.area())
			}
		}
		if len(areas) == 0 {
			t.Fatalf("seed %d: all dark", seed)
		}
		reached := areas[:1:1]
		rest := slices.Clone(areas[1:])
		for len(rest) > 0 {
			i := slices.IndexFunc(rest, func(a image.Rectangle) bool { return fits(a, reached) })
			if i < 0 {
				t.Fatalf("seed %d: %v does not reach %v", seed, reached, rest)
			}
			reached, rest = append(reached, rest[i]), slices.Delete(rest, i, i+1)
		}
	}
}

func TestDeviceValue(t *testing.T) {
	for _, good := range [][2]string{{"Speed", "-50"}, {"ScrollSpeed", "1.5"}, {"Rotation", "90"}, {"ScrollMethod", "edge"}, {"ClickMethod", "Fingers"}, {"TapButtons", "lmr"}, {"Tap", "no"}, {"Screen", "HDMI-A-1"}, {"Screen", ""}} {
		if !DeviceValue(good[0], good[1]) {
			t.Errorf("%s=%s refused", good[0], good[1])
		}
	}
	for _, bad := range [][2]string{{"Speed", "300"}, {"ScrollSpeed", "0"}, {"Rotation", "360"}, {"ScrollMethod", "wheel"}, {"Tap", "maybe"}, {"Unknown", "yes"}, {"Screen", "DP 1"}} {
		if DeviceValue(bad[0], bad[1]) {
			t.Errorf("%s=%s taken", bad[0], bad[1])
		}
	}
}

func TestWallpaper(t *testing.T) {
	if r, g, b, ok := (Wallpaper{Color: "#ff8000"}).RGB(); !ok || r != 1 || g < .5 || g > .51 || b != 0 {
		t.Errorf("colour %v %v %v %v", r, g, b, ok)
	}
	for _, w := range []Wallpaper{{Color: "red"}, {Color: "#12345"}, {File: "relative.png"}} {
		if (Wanted{Wallpaper: &w}).Check() == nil {
			t.Errorf("%+v was taken", w)
		}
	}
	if err := (Wanted{Wallpaper: &Wallpaper{File: "/usr/share/backgrounds/clinux/default.png"}}).Check(); err != nil {
		t.Error(err)
	}
}

func TestNight(t *testing.T) {
	at := func(clock string) time.Time { x, _ := time.Parse("15:04", clock); return x }
	n := Night{Warmth: 3400, From: "20:00", To: "07:00"}
	for clock, on := range map[string]bool{"19:59": false, "20:00": true, "23:30": true, "03:00": true, "07:00": false, "12:00": false} {
		if n.On(at(clock)) != on {
			t.Error(clock, !on)
		}
	}
	if day := (Night{Warmth: 3400, From: "08:00", To: "18:00"}); !day.On(at("12:00")) || day.On(at("19:00")) {
		t.Error("in the day")
	}
	if !(Night{Warmth: 3400}).On(at("12:00")) {
		t.Error("all day")
	}
	if r, g, b := Gains(6500); r != 1 || g != 1 || b != 1 {
		t.Error(r, g, b)
	}
	r, g, b := Gains(3400)
	if r != 1 || !(g > .7 && g < .9) || !(b > .5 && b < .75) || b >= g {
		t.Error(r, g, b)
	}
	if _, g2, b2 := Gains(2700); g2 >= g || b2 >= b {
		t.Error("warmer is not less blue", g2, b2)
	}
	for _, bad := range []Night{{Warmth: 500}, {Warmth: 3400, From: "20:00"}, {Warmth: 3400, From: "25:00", To: "07:00"}} {
		if (Wanted{Night: &bad}).Check() == nil {
			t.Error("taken:", bad)
		}
	}
}
