package setup

import (
	"math"
	"testing"
)

func TestColourFilters(t *testing.T) {
	apply := func(m [9]float64, rgb [3]float64) (out [3]float64) {
		for row := range 3 {
			out[row] = m[row*3]*rgb[0] + m[row*3+1]*rgb[1] + m[row*3+2]*rgb[2]
		}
		return out
	}
	if m, invert := (Colours{}).Matrix(); invert || m != [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1} {
		t.Error("no filter changes colours:", m, invert)
	}
	if _, invert := (Colours{Filter: "invert"}).Matrix(); !invert {
		t.Error("invert does not")
	}
	grey, _ := Colours{Filter: "grey"}.Matrix()
	if g := apply(grey, [3]float64{0, 1, 0}); g[0] != g[1] || g[1] != g[2] {
		t.Error("green is not grey:", g)
	}
	for _, name := range []string{"protanopia", "deuteranopia", "tritanopia"} {
		m, _ := Colours{Filter: name}.Matrix()
		// Grey stays grey: every row adds up to one.
		if w := apply(m, [3]float64{1, 1, 1}); math.Abs(w[0]-1) > 1e-3 || math.Abs(w[1]-1) > 1e-3 || math.Abs(w[2]-1) > 1e-3 {
			t.Errorf("%s: white becomes %v", name, w)
		}
	}
	// Red, lost to protanopia, moves into green and blue.
	m, _ := Colours{Filter: "protanopia"}.Matrix()
	if red := apply(m, [3]float64{1, 0, 0}); red[1] < 0.5 && red[2] < 0.5 {
		t.Error("red stays red:", red)
	}
	if (Wanted{Colours: &Colours{Filter: "sepia"}}).Check() == nil {
		t.Error("a filter there is not is taken")
	}
	for _, name := range Filters {
		if err := (Wanted{Colours: &Colours{Filter: name}}).Check(); err != nil {
			t.Error(err)
		}
	}
}
