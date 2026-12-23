// Command clinux-applet-load is a panel add-on: how busy the processor is, and the
// memory in use. It is an applet as any other (internal/applet): it only describes
// what it shows, and clinux-shell draws it.
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/applet"
)

func main() {
	looks := make(chan applet.Look)
	events := make(chan applet.Event)
	go func() {
		if err := applet.Serve(os.Stdin, os.Stdout, looks, func(e applet.Event) { events <- e }); err != nil {
			os.Exit(1)
		}
	}()
	memory := false
	last, _ := times(read("/proc/stat"))
	tick := time.NewTicker(2 * time.Second)
	for {
		select {
		case e := <-events:
			if e.Do == "menu" && e.ID == "memory" || e.Do == "click" {
				memory = !memory
			}
		case <-tick.C:
		}
		now, _ := times(read("/proc/stat"))
		looks <- look(busy(last, now), used(read("/proc/meminfo")), memory)
		last = now
	}
}

func read(name string) string {
	b, _ := os.ReadFile(name)
	return string(b)
}

// cpu is the processor's time so far: all of it, and that spent idle.
type cpu struct{ all, idle uint64 }

func times(stat string) (cpu, bool) {
	line, _, _ := strings.Cut(stat, "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return cpu{}, false
	}
	var c cpu
	for i, v := range f[1:] {
		n, _ := strconv.ParseUint(v, 10, 64)
		c.all += n
		if i == 3 || i == 4 { // idle, iowait
			c.idle += n
		}
	}
	return c, true
}

// busy is the percent of time the processor worked between two readings.
func busy(a, b cpu) int {
	if b.all <= a.all {
		return 0
	}
	return int(100 * (1 - float64(b.idle-a.idle)/float64(b.all-a.all)))
}

// used is the percent of memory in use.
func used(meminfo string) int {
	var total, available float64
	for _, line := range strings.Split(meminfo, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		n, _ := strconv.ParseFloat(f[1], 64)
		switch f[0] {
		case "MemTotal:":
			total = n
		case "MemAvailable:":
			available = n
		}
	}
	if total == 0 {
		return 0
	}
	return int(100 * (total - available) / total)
}

func look(cpu, memory int, both bool) applet.Look {
	l := applet.Look{Mark: "chart-column", Text: fmt.Sprintf("%d%%", cpu), Clicks: true, Alert: cpu >= 90,
		Tip:  fmt.Sprintf("Processor %d%% busy, memory %d%% in use", cpu, memory),
		Menu: []applet.Line{{ID: "memory", Text: "Show the memory too", Checked: both}},
		Card: &applet.Card{Title: "Load", Big: fmt.Sprintf("%d%%", cpu),
			Lines: []string{"of the processors is busy", fmt.Sprintf("Memory: %d%% in use", memory)}}}
	if both {
		l.Text += fmt.Sprintf("  %d%%", memory)
	}
	return l
}
