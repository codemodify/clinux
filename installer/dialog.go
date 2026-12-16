package main

import (
	"strconv"
	"strings"

	"github.com/codemodify/baselinelinux/system-config/settings"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/widget"
)

// dialog is a card over the window with a button to accept and one to leave.
type dialog struct {
	panel  *widgets.Panel
	accept *widgets.Button
	leave  *widgets.Button
	closed bool
}

// showDialog opens one over root. accepted does not close it; leaving does, then runs
// left, which may be nil.
func showDialog(root widget.Component, title string, body widget.Component, accept, leave string, accepted, left func()) *dialog {
	d := &dialog{}
	away := func() {
		if !d.closed {
			d.close()
			if left != nil {
				left()
			}
		}
	}
	box := widgets.NewButtonBox()
	d.leave = widgets.NewButton(leave, away)
	d.accept = widgets.NewButton(accept, accepted)
	box.AddButton(d.accept, widgets.RoleAccept)
	box.AddButton(d.leave, widgets.RoleReject)
	content := widgets.DialogContent(body, box)
	if s := widgets.DialogScroll(content); s != nil {
		s.ShrinkWidth, s.MaxWidth = true, 640
	}
	d.panel = widgets.NewPanel(title, content)
	d.panel.Window, d.panel.OnClose = true, away
	overlay := widgets.NewOverlay(d.panel)
	overlay.Modal, overlay.MinCardW = true, 420
	overlay.OnClose = func() { // Escape
		if !d.closed {
			d.closed = true
			if left != nil {
				left()
			}
		}
	}
	widget.ShowOverlay(root, overlay)
	return d
}

func (d *dialog) close() {
	if !d.closed {
		d.closed = true
		widget.DismissOverlay(d.panel)
	}
}

// entry is one question: what shows it and how its value is read.
type entry struct {
	field   settings.Field
	shown   widget.Component
	wrong   *widgets.Label
	value   func() (string, error)
	changed func(*entry) // a choice was made, if anyone asks
}

// Choices of more options than this can be typed, to find one.
const manyOptions = 12

func newEntry(f settings.Field, value string) *entry {
	e := &entry{field: f, wrong: widgets.NewLabel("")}
	e.wrong.Tone, e.wrong.Wrap = widgets.ToneDanger, true
	e.wrong.SetVisible(false)
	switch f.Kind {
	case settings.Secret:
		s := widgets.NewSecretField("")
		s.SetBytes([]byte(value))
		s.SetAccessibleName(f.Title)
		s.PreferredWidth = 340
		e.shown, e.value = s, func() (string, error) { return string(s.Bytes()), nil }
	case settings.Choice:
		labels, chosen := make([]string, len(f.Options)), -1
		for i, o := range f.Options {
			labels[i] = o.Label()
			if o.Value == value {
				chosen = i
			}
		}
		c := widgets.NewComboBox(labels, chosen, func(int) {
			if e.changed != nil {
				e.changed(e)
			}
		})
		c.Placeholder, c.MinWidth, c.MaxWidth = "Choose…", 340, 460
		c.SetAccessibleName(f.Title)
		e.shown = c
		if len(labels) <= manyOptions {
			e.value = func() (string, error) {
				if c.Selected < 0 || c.Selected >= len(f.Options) {
					return "", nil
				}
				return f.Options[c.Selected].Value, nil
			}
			break
		}
		c.SetEditable(true)
		if chosen >= 0 {
			c.SetText(labels[chosen])
		}
		e.value = func() (string, error) {
			text := strings.TrimSpace(c.Text())
			if text == "" {
				return "", nil
			}
			for _, o := range f.Options {
				if strings.EqualFold(o.Label(), text) {
					return o.Value, nil
				}
			}
			return "", settings.Errorf(f.ID, "%q is not in the list", text)
		}
	default:
		t := widgets.NewTextField(value, "", nil)
		t.PreferredWidth = 340
		t.SetAccessibleName(f.Title)
		e.shown, e.value = t, func() (string, error) {
			text := strings.TrimSpace(t.Text)
			if f.Kind == settings.Number && text != "" {
				if _, err := strconv.ParseInt(text, 10, 64); err != nil {
					return "", settings.Errorf(f.ID, "%s must be a number", f.Title)
				}
			}
			return text, nil
		}
	}
	return e
}

func (e *entry) component() widget.Component {
	c := widgets.NewColumn(e.shown).WithGap(3).WithAlign(layout.AlignStart)
	if e.field.Help != "" {
		c.Add(widgets.NewWidthBox(340, muted(e.field.Help)))
	}
	c.Add(e.wrong)
	return c
}

func (e *entry) say(text string) {
	e.wrong.SetText(text)
	e.wrong.SetVisible(text != "")
	e.wrong.RequestLayout()
}

// progress is what the installation says meanwhile.
type progress struct {
	text  *widgets.TextArea
	lines []string
	rest  string
}

// The newest lines are enough to follow along.
const progressLines = 500

func (p *progress) add(text string) {
	all := strings.Split(p.rest+text, "\n")
	p.rest = all[len(all)-1]
	for _, line := range all[:len(all)-1] {
		p.lines = append(p.lines, plain(line))
	}
	if extra := len(p.lines) - progressLines; extra > 0 {
		p.lines = p.lines[extra:]
	}
	p.text.SetText(strings.Join(p.lines, "\n"))
	p.text.ScrollTo(1e9)
}

// plain is a line as a terminal would leave it. A program redraws a line by starting
// it over, or by stepping back and writing over what it wrote; the last state counts.
func plain(line string) string {
	line = strings.TrimSuffix(line, "\r")
	var out []rune
	at := 0
	put := func(r rune) {
		if at < len(out) {
			out[at] = r
		} else {
			out = append(out, r)
		}
		at++
	}
	for _, r := range line {
		switch {
		case r == '\r':
			at = 0
		case r == '\b':
			at = max(at-1, 0)
		case r == '\t':
			for put(' '); at%8 != 0; {
				put(' ')
			}
		case r < ' ' || r == 0x7f:
		default:
			put(r)
		}
	}
	return strings.TrimRight(string(out), " ")
}
