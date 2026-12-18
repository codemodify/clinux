package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	ui "goframework.io/desktop-ui"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
)

// choosePick is clinux-shell pick: the toolkit's file dialog in a window, for an app that
// asked the portal. What was chosen goes out as a JSON list of paths; nothing chosen ends
// it with 1.
func choosePick() error {
	var k pick
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 1<<20)).Decode(&k); err != nil {
		return err
	}
	o := widgets.FileDialogOptions{Title: k.Title, Path: k.Path, Name: k.Name, Filter: k.Filter, Multiple: k.Multiple}
	switch {
	case k.Save:
		o.Mode = widgets.FileSave
		if o.Path == "" {
			o.Path = widgets.SaveFolder()
		}
	case k.Folder:
		o.Mode = widgets.FileOpenFolder
	}
	if o.Path == "" {
		o.Path, _ = os.UserHomeDir()
	}
	var chosen []string
	o.OnPickMany = func(paths []string) { chosen = paths }
	o.OnPick = func(path string) {
		if chosen == nil {
			chosen = []string{path}
		}
	}
	app := ui.New(ui.Options{AppID: "clinux-pick"})
	fd := widgets.NewFileDialog(o)
	title := fd.Title()
	if title == "" {
		title = "Choose a file"
	}
	w, err := app.NewWindow(platform.WindowOptions{Title: title, Width: 760, Height: 520, MinWidth: 420, MinHeight: 300})
	if err != nil {
		return err
	}
	content := fd.WindowContent(func() { w.Close() })
	w.SetOnCloseRequest(func() bool { fd.Cancel(); return true })
	w.SetContent(content)
	if err := app.Run(); err != nil {
		return err
	}
	for i, p := range chosen {
		chosen[i], _ = filepath.Abs(p)
	}
	if len(chosen) == 0 {
		os.Exit(1)
	}
	return json.NewEncoder(os.Stdout).Encode(chosen)
}
