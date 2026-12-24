package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/codemodify/alinux/system-config/settings"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/widget"
)

// dialog is a card over the window with a button to accept and one to leave.
type dialog struct {
	overlay *widgets.Overlay
	panel   *widgets.Panel
	accept  *widgets.Button
	leave   *widgets.Button
	closed  bool
}

// showDialog opens one. accepted does not close it; leaving does, then runs left,
// which may be nil. An empty accept leaves that button out.
func (w *window) showDialog(title string, body widget.Component, accept, leave string, accepted, left func()) *dialog {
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
	d.accept.Primary = true
	if accept != "" {
		box.AddButton(d.accept, widgets.RoleAccept)
	}
	box.AddButton(d.leave, widgets.RoleReject)
	content := widgets.DialogContent(body, box)
	if s := widgets.DialogScroll(content); s != nil {
		s.ShrinkWidth, s.MaxWidth = true, 860
	}
	d.panel = widgets.NewPanel(title, content)
	d.panel.Window, d.panel.OnClose = true, away
	d.overlay = widgets.NewOverlay(d.panel)
	d.overlay.Modal, d.overlay.MinCardW = true, 420
	d.overlay.OnClose = func() { // Escape
		if !d.closed {
			d.closed = true
			if left != nil {
				left()
			}
		}
	}
	widget.ShowOverlay(w.root, d.overlay)
	return d
}

func (d *dialog) close() {
	if !d.closed {
		d.closed = true
		widget.DismissOverlay(d.panel)
	}
}

// entry is one field of a form: what shows it and how its value is read.
type entry struct {
	field settings.Field
	shown widget.Component
	wrong *widgets.Label
	value func() (string, error)
	// slider is the level, where the field is one: what is said beside it holds the unit.
	slider *widgets.Slider
}

// Choices of more options than this can be typed, to find one.
const manyOptions = 12

// newEntry shows a field holding value. changed, which may be nil, hears each edit.
func newEntry(f settings.Field, value string, changed func()) *entry {
	e := &entry{field: f, wrong: widgets.NewLabel("")}
	e.wrong.Tone, e.wrong.Wrap = widgets.ToneDanger, true
	e.wrong.SetVisible(false)
	edited := func() {
		if changed != nil {
			changed()
		}
	}
	switch {
	case f.Kind == settings.Switch:
		s := widgets.NewSwitch("", value == settings.On, nil)
		s.SetAccessibleName(f.Title)
		s.OnInput = func(bool) { edited() }
		e.shown, e.value = s, func() (string, error) { return settings.SwitchValue(s.On), nil }
	case f.Kind == settings.Secret:
		s := widgets.NewSecretField(value)
		s.SetAccessibleName(f.Title)
		s.PreferredWidth = 320
		s.OnChange = func(*widgets.SecretField) { edited() }
		e.shown, e.value = s, func() (string, error) { return string(s.Bytes()), nil }
	case f.Kind == settings.File:
		// A file the person picks; the window reads it with their rights, and sends what
		// it holds.
		name := widgets.NewTextField("", "No file chosen", nil)
		name.ReadOnly = true
		name.SetAccessibleName(f.Title)
		held := ""
		var choose *widgets.Button
		choose = widgets.NewButton("Choose…", func() {
			widgets.ShowFileDialog(choose, widgets.FileDialogOptions{Title: f.Title, Mode: widgets.FileOpen, OnPick: func(path string) {
				text, err := readSmall(path)
				e.wrong.SetVisible(err != nil)
				if err != nil {
					e.wrong.SetText(sentence(err.Error()))
					return
				}
				held = text
				name.SetText(filepath.Base(path))
				edited()
			}})
		})
		row := widgets.NewRow().WithGap(8).WithAlign(layout.AlignCenter)
		row.AddFlex(name, 1)
		row.Add(choose)
		e.shown, e.value = widgets.NewWidthBox(320, row), func() (string, error) { return held, nil }
	case f.Kind == settings.Number && f.Required && f.Max > f.Min && f.Slide:
		// A level: a slider, and what it reads beside it.
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			n = f.Min
		}
		reading := func(v float32) string { return strconv.Itoa(int(math.Round(float64(v)))) + f.Unit }
		s := widgets.NewSlider(float32(f.Min), float32(f.Max), float32(n), nil)
		s.Step, s.Page, s.Format = 1, float32(max((f.Max-f.Min)/10, 1)), reading
		s.SetAccessibleName(f.Title)
		s.SetPreferred(260, 28)
		shows := widgets.NewLabel(reading(s.Value))
		s.OnInput = func(float32) {
			shows.SetText(reading(s.Value))
			edited()
		}
		e.shown = widgets.NewRow(s, widgets.NewWidthBox(56, shows)).WithGap(10).WithAlign(layout.AlignCenter)
		e.slider = s
		e.value = func() (string, error) { return strconv.Itoa(int(math.Round(float64(s.Value)))), nil }
	case f.Kind == settings.Number && f.Required && f.Max > f.Min:
		// A number that is always there, from its least to its most: a spinner.
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			n = f.Min
		}
		s := widgets.NewNumberField(float64(f.Min), float64(f.Max), float64(n), 1, nil)
		s.SetAccessibleName(f.Title)
		s.OnInput = func(float64) { edited() }
		e.shown, e.value = s, func() (string, error) { return strconv.FormatInt(int64(s.Value), 10), nil }
	case f.Kind == settings.Choice:
		labels, chosen := make([]string, len(f.Options)), -1
		for i, o := range f.Options {
			labels[i] = o.Label()
			if o.Value == value {
				chosen = i
			}
		}
		c := widgets.NewComboBox(labels, chosen, nil)
		c.Placeholder, c.MinWidth, c.MaxWidth = "Choose…", 320, 420
		c.SetAccessibleName(f.Title)
		c.OnInput = func(int) { edited() }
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
		c.OnEdit = func(string) { edited() }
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
			return text, settings.Errorf(f.ID, "%q is not in the list", text)
		}
	default:
		// A number is typed as text, because it may also be left out.
		t := widgets.NewTextField(value, "", nil)
		t.PreferredWidth = 320
		t.SetAccessibleName(f.Title)
		t.OnInput = func(string) { edited() }
		e.shown, e.value = t, func() (string, error) {
			text := strings.TrimSpace(t.Text)
			if f.Kind == settings.Number && text != "" {
				if _, err := strconv.ParseInt(text, 10, 64); err != nil {
					return text, settings.Errorf(f.ID, "%s must be a number", f.Title)
				}
			}
			return text, nil
		}
	}
	return e
}

func (e *entry) component() widget.Component {
	shown := e.shown
	if _, spins := shown.(*widgets.NumberField); spins {
		shown = widgets.NewWidthBox(140, shown)
	}
	if e.field.Unit != "" && e.slider == nil {
		shown = widgets.NewRow(shown, widgets.NewLabel(e.field.Unit)).WithGap(6).WithAlign(layout.AlignCenter)
	}
	c := widgets.NewColumn(shown).WithGap(3).WithAlign(layout.AlignStart)
	if e.field.Help != "" {
		c.Add(widgets.NewWidthBox(320, muted(e.field.Help)))
	}
	c.Add(e.wrong)
	return c
}

// enable lets the field be changed, or greys it.
func (e *entry) enable(on bool) {
	if s, ok := e.shown.(interface{ SetEnabled(bool) }); ok {
		s.SetEnabled(on)
	}
	if e.slider != nil {
		e.slider.SetEnabled(on)
	}
}

func (e *entry) say(text string) {
	e.wrong.SetText(text)
	e.wrong.SetVisible(text != "")
	e.wrong.RequestLayout()
}

// ask shows fields and applies what is entered. The form stays until the change is
// made, so that a mistake can be corrected.
func (w *window) ask(title, submit string, fields []settings.Field, values settings.Values, request settings.Request, long bool) {
	grid := widgets.NewForm()
	var entries []*entry
	for _, f := range fields {
		if f.Holds() {
			e := newEntry(f, f.Start(values), nil)
			entries = append(entries, e)
			grid.AddRow(f.Title, e.component())
		}
	}
	var d *dialog
	showError := func(err error) bool {
		var known *settings.Error
		if !errors.As(err, &known) || known.Field == "" {
			return false
		}
		for _, e := range entries {
			if e.field.ID == known.Field {
				e.say(sentence(known.Message))
				widget.FocusFirstIn(e.shown)
				return true
			}
		}
		return false
	}
	d = w.showDialog(title, grid, submit, "Cancel", func() {
		if !d.accept.Enabled() {
			return
		}
		request.Values = settings.Values{}
		for _, e := range entries {
			e.say("")
		}
		for _, e := range entries {
			value, err := e.value()
			if err == nil && (value != "" || e.field.Required) {
				err = e.field.Check(value)
			}
			if err != nil {
				showError(err)
				return
			}
			request.Values[e.field.ID] = value
		}
		if long {
			d.close()
			w.apply(request, title, true, nil)
			return
		}
		d.accept.SetEnabled(false)
		w.apply(request, title, false, func(err error) bool {
			d.accept.SetEnabled(true)
			if err == nil {
				d.close()
				return true
			}
			return showError(err)
		})
	}, nil)
}

// progress is the output of something that takes minutes. It outlives its window:
// one sent to the background keeps its lines, and opens again with them.
type progress struct {
	*dialog
	text  *widgets.TextArea
	title string
	done  bool
	lines []string
	rest  string
}

// The newest lines are enough to follow along.
const progressLines = 500

func (w *window) showProgress(title string) *progress {
	p := &progress{title: title}
	w.openProgress(p)
	return p
}

func (w *window) openProgress(p *progress) {
	p.text = widgets.NewMonoTextView(strings.Join(p.lines, "\n"), "Starting…")
	p.text.SetAccessibleName("Progress")
	leave := "Continue in the background"
	if p.done {
		leave = "Close"
	}
	p.dialog = w.showDialog(p.title, widgets.NewWidthBox(640, widgets.NewHeightBox(320, p.text)), "", leave, nil, nil)
	p.text.ScrollTo(1e9)
}

func (p *progress) add(text string) {
	all := strings.Split(p.rest+text, "\n")
	p.rest = all[len(all)-1]
	for _, line := range all[:len(all)-1] {
		// A program redraws a line by starting it over; the last state counts.
		line = strings.TrimSuffix(line, "\r")
		p.lines = append(p.lines, line[strings.LastIndexByte(line, '\r')+1:])
	}
	if extra := len(p.lines) - progressLines; extra > 0 {
		p.lines = p.lines[extra:]
	}
	if !p.closed {
		p.text.SetText(strings.Join(p.lines, "\n"))
		p.text.ScrollTo(1e9)
	}
}

func (p *progress) finish(title string) {
	p.title, p.done = title, true
	if p.closed {
		return
	}
	p.panel.SetTitle(title)
	p.leave.Text = "Close"
	p.leave.RequestLayout()
	p.leave.Invalidate()
}

// askPassword answers the policy service, from a goroutine of its own.
func (w *window) askPassword(ctx context.Context, question string) ([]byte, bool) {
	answer := make(chan []byte, 1)
	opened := make(chan *dialog, 1)
	w.post(func() {
		input := widgets.NewSecretField("")
		input.SetAccessibleName(question)
		input.PreferredWidth = 360
		var d *dialog
		send := func() {
			password := append([]byte{}, input.Bytes()...)
			d.close()
			answer <- password
		}
		input.OnSubmit = func(*widgets.SecretField) { send() }
		why := widgets.NewLabel("Changing the machine's settings needs an administrator.")
		why.Wrap = true
		d = w.showDialog("Approval", widgets.NewColumn(why, widgets.NewLabel(strings.TrimRight(question, ": ")+":"), input).WithGap(10),
			"Approve", "Cancel", send, func() { answer <- nil })
		input.RequestFocus()
		opened <- d
	})
	select {
	case password := <-answer:
		return password, password != nil
	case <-ctx.Done():
		w.post(func() { (<-opened).close() })
		return nil, false
	}
}

// readSmall reads a file no larger than a settings file may be.
func readSmall(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Size() > settings.MaxFile {
		return "", fmt.Errorf("%s is too large for a settings file", filepath.Base(path))
	}
	text, err := os.ReadFile(path)
	return string(text), err
}
