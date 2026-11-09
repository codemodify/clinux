package peercred

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// StartTime binds a polkit subject to this process incarnation (proc stat #22).
func StartTime(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("invalid peer process")
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", fmt.Errorf("peer process no longer available")
	}
	i := strings.LastIndexByte(string(b), ')')
	if i < 0 {
		return "", fmt.Errorf("invalid process stat")
	}
	f := strings.Fields(string(b[i+1:]))
	if len(f) <= 19 {
		return "", fmt.Errorf("incomplete process stat")
	}
	if _, err := strconv.ParseUint(f[19], 10, 64); err != nil {
		return "", fmt.Errorf("invalid process start time")
	}
	return f[19], nil
}
