package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/style"
)

// rulesFile is where the window manager reads how the windows of an app are put
// (clinux-windows' rules), in the settings folder beside the panel's.
func rulesFile() string { return filepath.Join(filepath.Dir(panelFile()), "rules.json") }

// readRules are the rules as they are written, each kept whole: what the shell does not
// know of a rule stays.
func readRules() []map[string]any {
	var out []map[string]any
	if data, err := os.ReadFile(rulesFile()); err == nil {
		json.Unmarshal(data, &out)
	}
	return out
}

// opensOn is where an app's windows open, by its rule: 0 where the person is, -1 on every
// workspace, or a workspace from 1.
func opensOn(app string) int {
	for _, r := range readRules() {
		if r["App"] != app || r["Title"] != nil {
			continue
		}
		if r["Sticky"] == true {
			return -1
		}
		if n, ok := r["Space"].(float64); ok {
			return int(n)
		}
	}
	return 0
}

// setOpensOn writes where an app's windows open into its rule, made or taken away as
// needed.
func setOpensOn(app string, on int) error {
	rules := readRules()
	i := slices.IndexFunc(rules, func(r map[string]any) bool { return r["App"] == app && r["Title"] == nil })
	if i < 0 {
		rules = append(rules, map[string]any{"App": app})
		i = len(rules) - 1
	}
	r := rules[i]
	delete(r, "Space")
	delete(r, "Sticky")
	switch {
	case on < 0:
		r["Sticky"] = true
	case on > 0:
		r["Space"] = on
	}
	if len(r) == 1 {
		rules = slices.Delete(rules, i, i+1)
	}
	data, err := json.MarshalIndent(rules, "", "\t")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(rulesFile()), 0o755); err != nil {
		return err
	}
	tmp := rulesFile() + ".new"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, rulesFile())
}

// windowApp is the name an app's windows call themselves by, which rules go by: that of
// one of its windows, or else its id.
func (s *shell) windowApp(id string) string {
	for _, w := range s.windowsOf(id) {
		if w.App != "" {
			return w.App
		}
	}
	return id
}

// opensOnMenu is the choice of where an app's windows open: where the person is, on
// every workspace, or on one.
func (s *shell) opensOnMenu(id string) *widgets.MenuItem {
	app := s.windowApp(id)
	now := opensOn(app)
	set := func(on int) func() {
		return func() {
			if err := setOpensOn(app, on); err != nil {
				s.sayBubble("Opens on", err.Error())
			}
		}
	}
	group := "opens " + app
	sub := []*widgets.MenuItem{
		{Text: "The workspace in use", RadioGroup: group, Checked: now == 0, OnClick: set(0)},
		{Text: "Every workspace", RadioGroup: group, Checked: now < 0, OnClick: set(-1)},
		{Separator: true},
	}
	for i := 1; i <= s.spacesShown(); i++ {
		sub = append(sub, &widgets.MenuItem{Text: fmt.Sprintf("Workspace %d", i), RadioGroup: group, Checked: now == i, OnClick: set(i)})
	}
	return &widgets.MenuItem{Text: "Opens on", Icon: style.IconWindows, Submenu: sub}
}

// spacesShown is how many workspaces the menus offer: those in use and one more, at
// least four.
func (s *shell) spacesShown() int {
	n := max(4, s.state.Space)
	for _, o := range s.state.Windows {
		n = max(n, o.Space)
	}
	return min(n+1, 10)
}
