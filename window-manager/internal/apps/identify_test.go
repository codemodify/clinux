package apps

import "testing"

func TestIdentify(t *testing.T) {
	r := start(t)
	red := [4]byte{255, 0, 0, 255}
	if got := r.middle(); got != red {
		t.Fatalf("the screen's middle is %v before, not the background", got)
	}
	r.do(func() {
		r.TakeDamage()
		r.Identify(map[string]string{r.screens[0].Name: "Test screen (DP-1)"})
		if len(r.TakeDamage()) == 0 {
			t.Error("showing the name paints nothing again")
		}
	})
	if got := r.middle(); got == red {
		t.Error("the name is not shown in the screen's middle")
	}
	r.do(func() {
		r.Identify(nil)
		if len(r.TakeDamage()) == 0 {
			t.Error("taking the name away paints nothing again")
		}
	})
	if got := r.middle(); got != red {
		t.Errorf("after the name the middle is %v", got)
	}
}
