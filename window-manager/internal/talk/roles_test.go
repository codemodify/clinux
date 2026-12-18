package talk

import (
	"slices"
	"testing"
)

func TestExpand(t *testing.T) {
	t.Setenv("CLINUX_TERMINAL", "baseline-sandbox open apps --  terminal")
	t.Setenv("CLINUX_BROWSER", "")
	got, err := Expand([]string{Terminal, "--title", "Top", "top"})
	if want := []string{"baseline-sandbox", "open", "apps", "--", "terminal", "--title", "Top", "top"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := Expand([]string{Browser}); err == nil {
		t.Fatal("an empty role started something")
	}
	if got, err := Expand([]string{"wpctl", "set-mute"}); err != nil || !slices.Equal(got, []string{"wpctl", "set-mute"}) {
		t.Fatalf("%q %v", got, err)
	}
}
