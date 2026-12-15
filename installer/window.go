package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/codemodify/baselinelinux/installer/install"
	"github.com/codemodify/baselinelinux/system-config/settings"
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
	choices install.Choices
	busy    bool // installing: nothing may stop it
	log     func(string)
}

// Rows wider than this are hard to follow from their name to their field.
const pageWidth = 760

func newWindow(post func(func()), d install.Distro, m install.Machine) *window {
	w := &window{post: post, quit: func() {}, distro: d, machine: m, log: func(string) {}}
	w.page = widgets.NewColumn().WithGap(18).WithPadding(32, 28, 32, 16).WithAlign(layout.AlignStretch)
	scroll := widgets.NewScrollView(widgets.NewColumn(widgets.NewWidthBoxShare(pageWidth, 1, w.page)).WithAlign(layout.AlignCenter))
	w.buttons = widgets.NewRow().WithGap(12).WithPadding(32, 12, 32, 20).WithAlign(layout.AlignCenter)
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
	w.buttons.ClearChildren()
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

func (w *window) questions(c install.Choices) {
	w.choices = c
	w.heading("Install "+w.distro.Name, "Answer these, then the disk you choose is erased and "+w.distro.Name+" is installed on it. It takes some minutes.")
	fields, start := install.Questions(w.distro, c)
	form := widgets.NewForm()
	w.entries = nil
	for _, f := range fields {
		e := newEntry(f, start[f.ID])
		w.entries = append(w.entries, e)
		form.AddRow(f.Title, e.component())
		if f.ID == "keyboard" {
			e.changed = w.keyboard
		}
	}
	w.page.Add(form)
	w.page.RequestLayout()
	w.setButtons(widgets.NewButton("Quit", w.leave), widgets.NewButton("Install…", w.check))
	widget.FocusFirstIn(w.entries[0].shown)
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

// answers reads the form, and shows what is wrong next to its field.
func (w *window) answers() (settings.Values, bool) {
	v := settings.Values{}
	ok := true
	wrong := func(err error) {
		var known *settings.Error
		if errors.As(err, &known) {
			for _, e := range w.entries {
				if e.field.ID == known.Field {
					if ok {
						widget.FocusFirstIn(e.shown)
					}
					e.say(sentence(known.Message))
				}
			}
		}
		ok = false
	}
	for _, e := range w.entries {
		e.say("")
	}
	for _, e := range w.entries {
		value, err := e.value()
		if err == nil && (value != "" || e.field.Required) {
			err = e.field.Check(value)
		}
		if err != nil {
			wrong(err)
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
	w.heading("Installing "+w.distro.Name, "This takes some minutes. Please wait; the machine must stay on.")
	text := widgets.NewMonoTextView("", "Starting…")
	text.SetAccessibleName("Progress")
	w.page.AddFlex(widgets.NewHeightBox(420, text), 1)
	w.page.RequestLayout()
	waiting := widgets.NewButton("Please wait", nil)
	waiting.SetEnabled(false)
	w.setButtons(waiting)
	p := &progress{text: text}
	go func() {
		err := w.machine.Install(context.Background(), v, func(s string) {
			w.log(s) // the session's log has it too, for whoever looks from elsewhere
			w.post(func() { p.add(s) })
		})
		w.post(func() {
			w.busy = false
			if err != nil {
				w.log("coda-install: the installation stopped: " + err.Error() + "\n")
				w.title.SetText("The installation stopped")
				w.help.SetText("The messages below say why. Nothing starts from the disk yet; you can try again.")
				w.setButtons(widgets.NewButton("Quit", w.leave), widgets.NewButton("Try again", w.start))
				return
			}
			w.log("coda-install: installed\n")
			w.title.SetText("Installed")
			w.help.SetText(w.distro.Name + " is installed. Remove the installer medium when the machine restarts, then log in as " + v["user"] + ".")
			restart := widgets.NewButton("Restart now", func() {
				if err := w.machine.Restart(); err != nil {
					p.add("\nThe machine does not restart: " + err.Error() + "\n")
				}
			})
			w.setButtons(widgets.NewButton("Later", w.leave), restart)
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
