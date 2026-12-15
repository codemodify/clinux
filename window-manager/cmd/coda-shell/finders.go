package main

import (
	"os/exec"
	"strings"
	"unicode"

	"github.com/codemodify/codalinux/window-manager/internal/entries"
	"github.com/codemodify/codalinux/window-manager/internal/talk"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// finder is a field to type in above a list of what fits.
func (s *shell) finder(width int, hint, help string, list *rows, find func(typed string)) *card {
	field := widgets.NewTextField("", hint, nil)
	field.OnInput = find
	field.OnEscape = s.close
	field.OnKey(list.key)
	all := column(10, field, list)
	if help != "" {
		all.Add(muted(help))
	}
	c := s.show(width, 440, inMiddle, all, field)
	if c != nil {
		find("")
	}
	return c
}

// launcher starts apps, and whatever else was typed.
func (s *shell) launcher() *card {
	if s.refresh != nil {
		s.refresh()
	}
	var found []entries.App
	var command []string
	list := newRows(48, 8, nil)
	list.pick = func(i int) {
		s.close()
		if i < len(found) {
			s.start(found[i])
		} else {
			s.run(command...)
		}
	}
	typed := ""
	find := func(text string) {
		typed = text
		found, command = entries.Find(s.apps, text, s.used), nil
		var lines []row
		for _, a := range found {
			r := row{title: a.Name, detail: a.Comment, picture: s.pictures.of(a.Icon)}
			if r.detail == "" {
				r.detail = a.Generic
			}
			if r.picture == nil {
				r.mark = style.IconWindows
			}
			lines = append(lines, r)
		}
		if words := strings.Fields(text); len(words) > 0 {
			if _, err := exec.LookPath(words[0]); err == nil {
				command = []string{"sh", "-c", text}
				lines = append(lines, row{title: text, detail: "Run this command", mark: style.IconTerminal})
			}
		}
		list.set(lines)
	}
	c := s.finder(560, "Type the name of an app", "", list, find)
	if c != nil {
		n := len(s.apps)
		c.update = func() {
			if len(s.apps) != n { // they were read meanwhile
				n = len(s.apps)
				find(typed)
			}
		}
	}
	return c
}

const mostCopied = 60

// remember keeps what was copied, until the session ends.
func (s *shell) remember(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	kept := []string{text}
	for _, t := range s.copied {
		if t != text && len(kept) < mostCopied {
			kept = append(kept, t)
		}
	}
	s.copied = kept
}

// clipboard has what was copied before.
func (s *shell) clipboard() *card {
	var found []string
	list := newRows(40, 9, func(i int) {
		text := found[i]
		s.close()
		s.remember(text)
		s.send(talk.Order{Copy: &text})
	})
	typed := ""
	find := func(text string) {
		typed, found = text, nil
		var lines []row
		for _, t := range s.copied {
			if strings.Contains(strings.ToLower(t), strings.ToLower(text)) {
				found = append(found, t)
				r := row{title: oneLine(t), mark: style.IconCopy}
				if n := strings.Count(strings.TrimSpace(t), "\n"); n > 0 {
					r.note = plural(n+1, "line")
				}
				lines = append(lines, r)
			}
		}
		list.set(lines)
	}
	list.remove = func(i int) {
		gone := found[i]
		var left []string
		for _, t := range s.copied {
			if t != gone {
				left = append(left, t)
			}
		}
		s.copied = left
		find(typed)
		list.move(i)
	}
	if len(s.copied) == 0 {
		return s.show(420, 120, inMiddle, column(8, heading("Nothing was copied yet"), muted("What you copy is kept here until you log out.")), nil)
	}
	return s.finder(560, "Search what was copied", "Enter copies it again, Ctrl+D forgets it", list, find)
}

func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s[:min(len(s), 300)])
	return strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
}

// pick answers the screen sharing program at once, nobody asked: an app may see the
// screen, as it may on paper. Of what it can be shown, it gets the screen with the
// pointer, or where it only wants a window, the window in use.
func (s *shell) pick(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	var window string
	for _, w := range s.state.Windows {
		if w.Active {
			window = w.Title
		}
	}
	screens, windows := 0, 0
	for _, l := range lines {
		kind, rest, _ := strings.Cut(l, ": ")
		switch {
		case strings.EqualFold(kind, "monitor"):
			if rest == s.screen().Name {
				return l
			}
			screens++
		case strings.EqualFold(kind, "window"):
			windows++
		}
	}
	for _, l := range lines {
		kind, rest, _ := strings.Cut(l, ": ")
		if screens > 0 && strings.EqualFold(kind, "monitor") {
			return l
		}
		if screens == 0 && window != "" && strings.EqualFold(kind, "window") && rest == window {
			return l
		}
	}
	return lines[0]
}

var _ widget.Component = (*rows)(nil)
