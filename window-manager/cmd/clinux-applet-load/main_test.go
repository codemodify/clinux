package main

import "testing"

func TestLoad(t *testing.T) {
	a, _ := times("cpu  100 0 100 700 100 0 0 0 0 0\ncpu0 1 2 3\n")
	b, _ := times("cpu  200 0 200 750 150 0 0 0 0 0\n")
	if got := busy(a, b); got != 66 {
		t.Fatal(got)
	}
	if got := used("MemTotal: 1000 kB\nMemAvailable: 250 kB\n"); got != 75 {
		t.Fatal(got)
	}
	if l := look(95, 75, true); l.Text != "95%  75%" || !l.Alert || !l.Menu[0].Checked {
		t.Fatal(l)
	}
}
