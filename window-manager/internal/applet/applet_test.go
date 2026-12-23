package applet

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestInstalled(t *testing.T) {
	mine, system := t.TempDir(), t.TempDir()
	put := func(dir, name, text string) { os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644) }
	put(mine, "weather.json", `{"title":"Mine","command":["w"]}`)
	put(system, "weather.json", `{"title":"System's","command":["w"]}`)
	put(system, "clock.json", `{"title":"Clock","command":["c"],"sandbox":"clock","place":"middle"}`)
	put(system, "bad.json", `{"title":"Bad"}`)
	put(system, "Odd Name.json", `{"title":"x","command":["x"]}`)
	found, wrong := Installed([]string{mine, system})
	if len(found) != 2 || found[0].Title != "Mine" || found[1].Name != "clock" || len(wrong) != 2 {
		t.Fatal(found, wrong)
	}
	if s := strings.Join(found[1].Start(), " "); s != "system-sandbox run clock c" {
		t.Fatal(s)
	}
	if s := strings.Join(found[0].Start(), " "); s != "w" {
		t.Fatal(s)
	}
}

func TestRead(t *testing.T) {
	var got []Look
	in := `{"mark":"cloud","text":"12°"}` + "\nnot json\n" + `{"hidden":true}` + "\n"
	if err := Read(strings.NewReader(in), func(l Look) { got = append(got, l) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Text != "12°" || !got[1].Hidden {
		t.Fatal(got)
	}
	if err := Read(strings.NewReader(strings.Repeat("x", 70<<10)), func(Look) {}); err == nil {
		t.Fatal("a line of 70 KiB was read")
	}
}

// An applet in Go, with Serve, and the shell's end, with Keep, talk.
func TestServe(t *testing.T) {
	looks := make(chan Look, 1)
	var events []Event
	var mu sync.Mutex
	in, feed := io.Pipe()
	var out bytes.Buffer
	done := make(chan error)
	go func() {
		done <- Serve(in, &out, looks, func(e Event) { mu.Lock(); events = append(events, e); mu.Unlock() })
	}()
	looks <- Look{Mark: "bell", Text: "2"}
	feed.Write([]byte(`{"do":"menu","id":"quiet"}` + "\n"))
	close(looks)
	if err := <-done; err != nil || out.String() != `{"mark":"bell","text":"2"}`+"\n" {
		t.Fatal(err, out.String())
	}
	for range 100 {
		mu.Lock()
		n := len(events)
		mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(events) != 1 || events[0].ID != "quiet" {
		t.Fatal(events)
	}
}

// Keep shows what the program says, passes events on, and starts it again when it ends.
func TestKeep(t *testing.T) {
	firstWait = 10 * time.Millisecond
	shown := make(chan Look, 10)
	// The applet says hello, then says each event it is told, and ends after one.
	r := Keep(Manifest{Name: "echo", Command: []string{"sh", "-c", `echo '{"text":"hello"}'; read line; echo "{\"text\":\"got\"}"`}},
		func(l Look) { shown <- l })
	defer r.Stop()
	next := func() Look {
		select {
		case l := <-shown:
			return l
		case <-time.After(5 * time.Second):
			t.Fatal("the applet said nothing")
		}
		return Look{}
	}
	if l := next(); l.Text != "hello" {
		t.Fatal(l)
	}
	for range 100 {
		r.Send(Event{Do: "click"})
		time.Sleep(5 * time.Millisecond)
		if len(shown) > 0 {
			break
		}
	}
	if l := next(); l.Text != "got" {
		t.Fatal(l)
	}
	if l := next(); !l.Hidden {
		t.Fatal("not hidden when it ended", l)
	}
	if l := next(); l.Text != "hello" {
		t.Fatal("not started again", l)
	}
}
