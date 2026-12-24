package main

import (
	"testing"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/kms"
)

// A card that never says a picture is shown does not stop the screen for good.
func TestLateFlip(t *testing.T) {
	start := time.Now()
	s := &screen{Screen: &kms.Screen{Name: "DP-1"}}
	if s.lateFlip(start) || s.flipDue(start) != 0 {
		t.Fatal("a screen that waits for nothing waits")
	}
	s.waiting, s.since = true, start
	if got := s.flipDue(start.Add(300 * time.Millisecond)); got != flipPatience-300*time.Millisecond {
		t.Fatalf("due in %v", got)
	}
	if s.lateFlip(start.Add(flipPatience/2)) || !s.waiting {
		t.Fatal("gone on before the word was overdue")
	}
	if !s.lateFlip(start.Add(flipPatience)) || s.waiting {
		t.Fatal("still waiting for a word that is overdue")
	}
	if s.lateFlip(start.Add(2 * flipPatience)) {
		t.Fatal("gone on twice")
	}
}
