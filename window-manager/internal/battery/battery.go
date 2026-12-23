// Package battery says how full the machine's batteries are.
package battery

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Folder is where Linux tells of what powers the machine.
const Folder = "/sys/class/power_supply"

// Read is how full the batteries of the machine are, not those of a mouse: -1 with none.
func Read(folder string) (percent int, charging bool) {
	all, _ := os.ReadDir(folder)
	total, n := 0, 0
	for _, e := range all {
		dir := filepath.Join(folder, e.Name())
		kind, _ := os.ReadFile(filepath.Join(dir, "type"))
		scope, _ := os.ReadFile(filepath.Join(dir, "scope"))
		if strings.TrimSpace(string(kind)) != "Battery" || strings.TrimSpace(string(scope)) == "Device" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, "capacity"))
		v, err2 := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil || err2 != nil {
			continue
		}
		total, n = total+min(max(v, 0), 100), n+1
		state, _ := os.ReadFile(filepath.Join(dir, "status"))
		if s := strings.TrimSpace(string(state)); s == "Charging" || s == "Full" || s == "Not charging" {
			charging = true
		}
	}
	if n == 0 {
		return -1, false
	}
	return total / n, charging
}
