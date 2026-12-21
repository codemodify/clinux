package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/alinux/installer/install"
	"github.com/codemodify/alinux/system-config/settings"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/widget"
)

// window asks the questions, then shows the installation going on.
type window struct {
	post    func(func()) // runs work on the window's thread
	quit    func()
	distro  install.Distro
	machine install.Machine
	root    *widgets.FlexBox
	page    *widgets.FlexBox
	title   *widgets.Label
	help    *widgets.Label
	buttons *widgets.FlexBox
	entries []*entry
	pages   []*widgets.Form // one for each of install.Pages
	at      int             // the page shown
	choices install.Choices
	busy    bool // installing: nothing may stop it
	log     func(string)
}

// Rows wider than this are hard to follow from their name to their field.
const pageWidth = 760

func newWindow(post func(func()), d install.Distro, m install.Machine) *window {
	w := &window{post: post, quit: func() {}, distro: d, machine: m, log: func(string) {}}
	w.page = widgets.NewColumn().WithGap(10).WithPadding(28, 16, 28, 8).WithAlign(layout.AlignStretch)
	scroll := widgets.NewScrollView(widgets.NewColumn(widgets.NewWidthBoxShare(pageWidth, 1, w.page)).WithAlign(layout.AlignCenter))
	w.buttons = widgets.NewRow().WithGap(12).WithPadding(28, 10, 28, 12).WithAlign(layout.AlignCenter)
	w.root = widgets.NewColumn().WithAlign(layout.AlignStretch)
	w.root.AddFlex(scroll, 1)
	w.root.Add(widgets.NewSeparator())
	w.root.Add(w.buttons)
	return w
}

func muted(text string) *widgets.Label {
	l := widgets.NewLabel(text)
	l.Tone, l.Wrap = widgets.ToneMuted, true
	return l
}

func (w *window) heading(title, text string) {
	w.page.ClearChildren()
	w.title, w.help = widgets.NewTitle(title), muted(text)
	w.page.Add(w.title)
	w.page.Add(w.help)
	w.page.RequestLayout()
}

// setButtons puts buttons at the bottom right; the last one is the main one.
func (w *window) setButtons(buttons ...*widgets.Button) {
	w.setButtonsBeside(nil, buttons...)
}

// setButtonsBeside is setButtons with one more button at the bottom left, such as
// Show details: always in sight, however small the screen.
func (w *window) setButtonsBeside(left *widgets.Button, buttons ...*widgets.Button) {
	w.buttons.ClearChildren()
	if left != nil {
		w.buttons.Add(left)
	}
	w.buttons.AddFlex(widgets.NewLabel(""), 1)
	for i, b := range buttons {
		b.Primary = i == len(buttons)-1 && len(buttons) > 1
		w.buttons.Add(b)
	}
	w.buttons.RequestLayout()
}

func (w *window) start() {
	w.heading("Install "+w.distro.Name, "Looking at this machine…")
	w.setButtons(widgets.NewButton("Quit", w.leave))
	go func() {
		c, err := w.machine.Choices()
		w.post(func() {
			switch {
			case err != nil:
				w.heading("Install "+w.distro.Name, "The installer can not look at this machine: "+err.Error())
			case len(c.Disks) == 0:
				w.heading("Install "+w.distro.Name, fmt.Sprintf("There is no disk to install to. %s needs a disk of at least %d GiB that is not in use.", w.distro.Name, w.distro.MinimumDisk()))
			default:
				w.questions(c)
			}
		})
	}()
}

// leave quits to the console, where the installer in text is at hand.
func (w *window) leave() {
	if !w.busy {
		w.quit()
	}
}

// questions asks install.Questions a page at a time: each page is checked before the
// next, and the last one leads to the installation.
func (w *window) questions(c install.Choices) {
	w.choices = c
	fields, start := install.Questions(w.distro, c)
	w.entries, w.pages = nil, nil
	byID := map[string]*entry{}
	for _, f := range fields {
		e := newEntry(f, start[f.ID])
		w.entries = append(w.entries, e)
		byID[f.ID] = e
		if f.ID == "keyboard" {
			e.changed = w.keyboard
		}
	}
	for _, p := range install.Pages {
		form := widgets.NewForm()
		for _, id := range p.Fields {
			if e := byID[id]; e != nil {
				form.AddRow(e.field.Title, e.component())
			}
		}
		w.pages = append(w.pages, form)
	}
	w.show(0)
}

// show puts page i of the questions in the window.
func (w *window) show(i int) {
	w.at = i
	p := install.Pages[i]
	w.heading(p.Title, fmt.Sprintf("Step %d of %d. %s", i+1, len(install.Pages), p.Text))
	w.page.Add(w.pages[i])
	w.page.RequestLayout()
	back := widgets.NewButton("Back", func() { w.show(w.at - 1) })
	if i == 0 {
		back = widgets.NewButton("Quit", w.leave)
	}
	next := widgets.NewButton("Next", w.next)
	if i == len(install.Pages)-1 {
		next = widgets.NewButton("Install…", w.check)
	}
	w.setButtons(back, next)
	widget.FocusFirstIn(w.pages[i])
}

// next goes on when the page's answers are right.
func (w *window) next() {
	if _, ok := w.answers(install.Pages[w.at].Fields...); ok {
		w.show(w.at + 1)
	}
}

// pageOf is the page that asks a field.
func pageOf(id string) int {
	for i, p := range install.Pages {
		for _, f := range p.Fields {
			if f == id {
				return i
			}
		}
	}
	return 0
}

// keyboard uses the chosen layout at once, so that the password is typed with it.
func (w *window) keyboard(e *entry) {
	layout, err := e.value()
	if err != nil || layout == "" {
		return
	}
	go func() {
		err := w.machine.Keyboard(layout)
		w.post(func() {
			if err != nil {
				e.say("This keyboard can not be used yet: " + sentence(err.Error()))
			} else {
				e.say("")
			}
		})
	}()
}

// answers reads the form, and shows what is wrong next to its field: only the
// fields named, or all of them, with the first page that has a mistake shown.
func (w *window) answers(only ...string) (settings.Values, bool) {
	v := settings.Values{}
	ok := true
	asked := func(id string) bool { return len(only) == 0 || slices.Contains(only, id) }
	wrong := func(err error) {
		var known *settings.Error
		if errors.As(err, &known) {
			if !asked(known.Field) {
				return
			}
			for _, e := range w.entries {
				if e.field.ID == known.Field {
					if ok {
						if page := pageOf(e.field.ID); page != w.at {
							w.show(page)
						}
						widget.FocusFirstIn(e.shown)
					}
					e.say(sentence(known.Message))
				}
			}
		}
		ok = false
	}
	for _, e := range w.entries {
		if asked(e.field.ID) {
			e.say("")
		}
	}
	for _, e := range w.entries {
		value, err := e.value()
		if err == nil && asked(e.field.ID) && (value != "" || e.field.Required) {
			err = e.field.Check(value)
		}
		if err != nil {
			if asked(e.field.ID) {
				wrong(err)
			}
			continue
		}
		v[e.field.ID] = value
	}
	if !ok {
		return nil, false
	}
	for _, err := range install.Check(v) {
		wrong(err)
	}
	return v, ok
}

func (w *window) check() {
	v, ok := w.answers()
	if !ok {
		return
	}
	disk, _ := settings.FindOption(w.choices.Disks, v["disk"])
	body := widgets.NewColumn(widgets.NewLabel(disk.Label()), muted("Everything on this disk is erased and "+w.distro.Name+" is installed. This can not be undone.")).WithGap(10)
	var d *dialog
	d = showDialog(w.root, "Erase this disk?", body, "Erase and install", "Cancel", func() {
		d.close()
		w.install(v)
	}, nil)
	d.leave.RequestFocus() // the safe answer
}

func (w *window) install(v settings.Values) {
	w.busy = true
	w.heading("Installing "+w.distro.Name, "This takes a few minutes. Keep the machine on.")
	// The steps and one bar; the log only behind "Show details", or when a step fails.
	steps := &install.Steps{}
	list := widgets.NewColumn().WithGap(2).WithAlign(layout.AlignStretch)
	bar := widgets.NewProgressBar(0)
	barText := muted("")
	text := widgets.NewMonoTextView("", "Starting…")
	text.SetAccessibleName("Details")
	log := widgets.NewHeightBox(220, text)
	log.SetVisible(false)
	var details *widgets.Button
	showDetails := func(show bool) {
		log.SetVisible(show)
		details.SetText(map[bool]string{false: "Show details", true: "Hide details"}[show])
		w.page.RequestLayout()
	}
	details = widgets.NewButton("Show details", func() { showDetails(!log.Visible()) })
	w.page.Add(list)
	w.page.Add(bar)
	w.page.Add(barText)
	w.page.AddFlex(log, 1)
	w.page.RequestLayout()
	show := func() {
		list.ClearChildren()
		for _, r := range steps.Rows() {
			title := widgets.NewLabel(strings.Repeat("      ", r.Indent) + r.State.Mark() + "  " + r.Title)
			if r.State == install.Waiting {
				title.Tone = widgets.ToneMuted
			}
			row := widgets.NewRow(title)
			row.AddFlex(widgets.NewLabel(""), 1)
			if r.Count != "" {
				row.Add(muted(r.Count))
			}
			list.Add(row)
		}
		list.RequestLayout()
		bar.SetValue(float32(steps.Fraction()))
		barText.SetText(steps.BarText(time.Now()))
	}
	waiting := widgets.NewButton("Please wait", nil)
	waiting.SetEnabled(false)
	w.setButtonsBeside(details, waiting)
	p := &progress{text: text}
	go func() {
		err := w.machine.Install(context.Background(), v, func(s string) {
			w.log(s) // the session's log has it too, for whoever looks from elsewhere
			w.post(func() { p.add(s) })
		}, func(e install.Event) {
			w.post(func() { steps.Apply(e, time.Now()); show() })
		})
		w.post(func() {
			w.busy = false
			if err != nil {
				w.log("clinux-install: the installation stopped: " + err.Error() + "\n")
				where := ""
				if failed := steps.Fail(); failed != "" {
					where = " at \u201c" + failed + "\u201d"
				}
				show()
				showDetails(true)
				w.title.SetText("The installation stopped")
				w.help.SetText("It stopped" + where + ". The details below say why. Nothing starts from the disk yet; you can try again.")
				w.setButtonsBeside(details, widgets.NewButton("Quit", w.leave), widgets.NewButton("Try again", w.start))
				return
			}
			w.log("clinux-install: installed\n")
			steps.Finish()
			show()
			w.title.SetText("Installed")
			w.help.SetText(w.distro.Name + " is installed. Remove the installer medium when the machine restarts, then log in as " + v["user"] + ".")
			restart := widgets.NewButton("Restart now", func() {
				if err := w.machine.Restart(); err != nil {
					p.add("\nThe machine does not restart: " + err.Error() + "\n")
					showDetails(true)
				}
			})
			w.setButtonsBeside(details, widgets.NewButton("Later", w.leave), restart)
			restart.RequestFocus()
		})
	}()
}

// sentence starts with a capital and ends with a full stop.
func sentence(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return text
	}
	text = strings.ToUpper(text[:1]) + text[1:]
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return text
}
