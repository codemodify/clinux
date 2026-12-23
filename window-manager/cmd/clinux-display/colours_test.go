package main

import (
	"testing"

	"github.com/codemodify/clinux/window-manager/internal/kms"
	"github.com/codemodify/clinux/window-manager/internal/setup"
)

func TestColourTables(t *testing.T) {
	if mixes(kms.Identity) != nil || tints([3]float64{1, 1, 1}, false) != nil {
		t.Error("tables where nothing changes")
	}
	grey, _ := setup.Colours{Filter: "grey"}.Matrix()
	r, g, b := mixed(mixes(grey), 0, 255, 0)
	if r != g || g != b || g < 170 || g > 190 {
		t.Errorf("green is %d %d %d", r, g, b)
	}
	if r, g, b := mixed(mixes(grey), 255, 255, 255); r != 255 || g != 255 || b != 255 {
		t.Errorf("white is %d %d %d", r, g, b)
	}
	tint := tints([3]float64{1, 1, 0.5}, true)
	if tint[0][0] != 255 || tint[0][255] != 0 || tint[2][0] != 128 {
		t.Errorf("turned round: %d %d %d", tint[0][0], tint[0][255], tint[2][0])
	}
}
