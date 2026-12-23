package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// view is how the person likes the window, kept between runs.
type view struct {
	// HideMissing leaves the pages of devices the machine has none of out of the list.
	HideMissing bool `json:"hide_missing,omitempty"`
}

// viewFile is where it is kept: the person's own, beside the desktop's other settings.
func viewFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "clinux", "settings-window.json")
}

func loadView() (v view) {
	if f := viewFile(); f != "" {
		if data, err := os.ReadFile(f); err == nil {
			json.Unmarshal(data, &v)
		}
	}
	return v
}

func saveView(v view) {
	f := viewFile()
	if f == "" {
		return
	}
	data, _ := json.Marshal(v)
	if os.MkdirAll(filepath.Dir(f), 0o755) == nil {
		os.WriteFile(f, append(data, '\n'), 0o644)
	}
}
