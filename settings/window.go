package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/alinux/system-config/engine"
	"github.com/codemodify/alinux/system-config/rpc"
	"github.com/codemodify/alinux/system-config/settings"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// window is the areas at the left and the chosen one's page at the right.
type window struct {
	closed  chan struct{} // closed with the window: what follows the service stops
	service rpc.Service
	post    func(func()) // runs work on the window's thread
	root    *widgets.FlexBox
	areas   []settings.Area
	rows    []row // the sidebar: the groups' headings and the pages
	list    *widgets.ListView
	find    *widgets.TextField
	index   []settings.Area // all pages as read for a search; nil until then
	looking bool            // the pages are being read for one
	title   *widgets.Label
	help    *widgets.Label
	status  *widgets.Label
	page    *widgets.FlexBox
	scroll  *widgets.ScrollView
	shown   settings.Area
	current string // the area shown, or to show first
	part    string // the section to bring into view once the page is drawn, as a link names it
	asked   int    // counts pages asked for, so that a late one is dropped
	working int    // changes on their way
	leave   func() // stops watching the area shown
	waiting bool   // the question whether to keep a change shows
	// running is the long changes on their way, by area: one sent to the
	// background is opened again rather than started twice.
	running map[string]*progress
	again   *widgets.Button // opens a long change sent to the background
	// held are the values set on the page and not applied yet, by section: they
	// outlast the page being drawn again.
	held   map[string]settings.Values
	wrongs map[string]*settings.Error // what was wrong with them, by formKey
	forms  map[string]*form           // the records shown, by formKey
	picked map[string]string          // the device shown of each section of devices
	bar    *widgets.FlexBox           // Reset and Apply
	put    *widgets.Button            // Apply
	tryIt  *widgets.Button            // Try: apply for now
	// approval says how long an administrator's approval of this program's changes
	// still holds; approved is until when, as the service said after the last change.
	approval     *widgets.Label
	approved     time.Time
	approvalTick *time.Timer
	trying       bool // the next Apply is a Try
	// trial tells of a change tried for now, with Keep and Undo.
	trial     *widgets.FlexBox
	trialText *widgets.Label
	tried     *engine.Pending // the change tried, while it is
	revert    *widgets.Button // Reset
	// command is the change not applied yet, as a command line.
	command *widgets.TextField
	// hideMissing leaves out the pages of devices the machine has none of.
	hideMissing bool
}

// form is a section's fields on the page.
type form struct {
	a       settings.Area
	s       settings.Section
	r       settings.Record
	entries []*entry
}

// row is a line of the sidebar: a page, or a group's heading (area is -1).
type row struct {
	title string
	area  int
	under bool   // a page under its group's heading, drawn offset to the right
	group string // a heading's group
}

// sidebar lists the pages under their groups' headings. A group of one page of the
// same name needs no heading. With hide, pages about devices the machine has none of
// are left out.
func sidebar(areas []settings.Area, hide bool) []row {
	var rows []row
	last := ""
	for i, a := range areas {
		if hide && a.Absent {
			continue
		}
		if a.Group == "" || a.Group == last {
			rows = append(rows, row{a.Title, i, a.Group != "" && len(rows) > 0 && rows[len(rows)-1].under, ""})
			continue
		}
		last = a.Group
		alone := (i+1 == len(areas) || areas[i+1].Group != a.Group) && a.Title == a.GroupTitle
		if !alone {
			rows = append(rows, row{a.GroupTitle, -1, false, a.Group})
		}
		rows = append(rows, row{a.Title, i, !alone, ""})
	}
	return rows
}

// relist shows a list of pages, the page shown still chosen in it.
func (w *window) relist(areas []settings.Area) {
	w.areas, w.rows = areas, sidebar(areas, w.hideMissing)
	w.list.Count, w.list.Selected = len(w.rows), 0
	for i, r := range w.rows {
		if r.area >= 0 && areas[r.area].ID == w.current {
			w.list.Selected = i
		}
	}
	w.list.RequestLayout()
	w.list.Invalidate()
}

// machineGroup is the group whose heading has the button that hides missing devices.
const machineGroup = "hardware"

// headingButtons are a heading's own buttons: This Machine's hides the pages of devices
// the machine has none of, or shows them again.
func (w *window) headingButtons(i int) []widgets.RowAction {
	if i >= len(w.rows) || w.rows[i].group != machineGroup || !slices.ContainsFunc(w.areas, func(a settings.Area) bool { return a.Absent }) {
		return nil
	}
	if w.hideMissing {
		return []widgets.RowAction{{Icon: style.IconEyeOff, Tip: "Show pages of devices this machine does not have", OnClick: w.toggleMissing}}
	}
	return []widgets.RowAction{{Icon: style.IconEye, Tip: "Hide pages of devices this machine does not have", OnClick: w.toggleMissing}}
}

func (w *window) toggleMissing() {
	w.hideMissing = !w.hideMissing
	saveView(view{HideMissing: w.hideMissing})
	w.relist(w.areas)
}

// Rows wider than this are hard to follow from their name to their button.
const pageWidth = 960

func newWindow(post func(func())) *window {
	w := &window{closed: make(chan struct{}), post: post, title: widgets.NewTitle("Settings"), help: widgets.NewLabel(""), status: widgets.NewLabel("")}
	w.list = widgets.NewListView(0, func(i int) string { return w.rows[i].title }, func(i int) {
		if a := w.rows[i].area; a >= 0 {
			w.leaving(func() { w.show(w.areas[a].ID) })
		}
	})
	w.list.Header = func(i int) bool { return i < len(w.rows) && w.rows[i].area < 0 }
	w.list.Sidebar, w.list.Frameless = true, true
	// As KDE's System Settings: a line after each group's heading, its pages one
	// step in, each with its icon.
	style.UseToolIcons()
	w.list.HeaderRule = true
	w.list.Indent = func(i int) int {
		if i < len(w.rows) && w.rows[i].under {
			return 1
		}
		return 0
	}
	w.list.ItemIcon = func(i int) style.ToolIcon {
		if i >= len(w.rows) || w.rows[i].area < 0 {
			return style.IconNone
		}
		return pageIcons[w.areas[w.rows[i].area].ID]
	}
	w.list.RowActions = w.headingButtons
	w.hideMissing = loadView().HideMissing
	w.list.SetAccessibleName("Areas")
	w.find = widgets.NewTextField("", "Search settings", nil)
	w.find.OnInput = w.search
	w.find.OnEscape = func() { w.find.SetText(""); w.search("") }
	w.help.Tone, w.status.Tone = widgets.ToneMuted, widgets.ToneMuted
	w.help.Wrap = true
	w.page = widgets.NewColumn().WithGap(22).WithPadding(24, 4, 24, 24).WithAlign(layout.AlignStretch)
	w.scroll = widgets.NewScrollView(widgets.NewColumn(widgets.NewWidthBoxShare(pageWidth, 1, w.page)).WithAlign(layout.AlignStart))
	w.running = map[string]*progress{}
	w.again = widgets.NewButton("Show progress", w.showRunning)
	w.again.Tip = "See the change still on its way"
	w.again.SetVisible(false)
	changes := widgets.NewButton("Changes…", w.history)
	changes.Tip = "See what was changed, and undo it"
	heading := widgets.NewColumn(w.title, w.help).WithGap(2)
	top := widgets.NewRow().WithGap(12).WithPadding(24, 18, 24, 12).WithAlign(layout.AlignCenter)
	top.AddFlex(heading, 1)
	top.Add(w.status)
	w.approval = muted("")
	w.approval.SetVisible(false)
	top.Add(w.approval)
	top.Add(w.again)
	top.Add(changes)
	w.held, w.wrongs, w.forms, w.picked = map[string]settings.Values{}, map[string]*settings.Error{}, map[string]*form{}, map[string]string{}
	w.revert = widgets.NewButton("Reset", w.reset)
	w.revert.Tip = "Show the settings as they are again"
	w.put = widgets.NewButton("Apply", func() { w.applyHeld("", nil) })
	w.put.Primary = true
	w.tryIt = widgets.NewButton("Try", func() { w.trying = true; w.applyHeld("", nil) })
	w.tryIt.Tip = "Change it for now: it goes back when you log out, unless you keep it"
	w.bar = widgets.NewRow().WithGap(10).WithPadding(24, 10, 24, 14).WithAlign(layout.AlignCenter)
	// The same change as a command, to copy into a script.
	w.command = widgets.NewTextField("", "", nil)
	w.command.ReadOnly = true
	w.command.SetAccessibleName("The same as a command")
	w.command.SetVisible(false)
	w.bar.AddFlex(w.command, 1)
	w.bar.Add(w.revert)
	w.bar.Add(w.tryIt)
	w.bar.Add(w.put)
	right := widgets.NewColumn(top, w.newTrial()).WithAlign(layout.AlignStretch)
	right.AddFlex(w.scroll, 1)
	right.Add(w.bar)
	w.marks()
	left := widgets.NewColumn(w.find).WithGap(10).WithPadding(8, 14, 8, 8).WithAlign(layout.AlignStretch)
	left.AddFlex(w.list, 1)
	w.root = widgets.NewRow(widgets.NewWidthBoxShare(300, 0.35, left)).WithAlign(layout.AlignStretch)
	w.root.AddFlex(right, 1)
	return w
}

// background works off the window's thread, then shows the result on it.
func (w *window) background(work func() func()) {
	go func() {
		if show := work(); show != nil {
			w.post(show)
		}
	}()
}

func (w *window) start() {
	w.say("Reading…")
	w.background(func() func() {
		areas, err := w.service.Areas(context.Background())
		_, pending, _ := w.service.History(context.Background())
		return func() {
			w.say("")
			if err != nil {
				w.message(settings.Area{Title: "Settings"}, sentence(err.Error()))
				return
			}
			w.areas, w.rows = areas, sidebar(areas, w.hideMissing)
			chosen := -1
			for i, r := range w.rows {
				if r.area >= 0 && (chosen < 0 || areas[r.area].ID == w.current || slices.Contains(was(w.current), areas[r.area].ID)) {
					chosen = i
				}
			}
			w.list.Count, w.list.Selected = len(w.rows), max(chosen, 0)
			w.list.RequestLayout()
			w.list.Invalidate()
			if chosen >= 0 {
				w.show(areas[w.rows[chosen].area].ID)
			}
			w.settle(pending)
			go w.followPages(pagesEvery)
		}
	})
}

// pagesEvery is how often the list of pages is read again: a page of devices comes
// when one is plugged in, and goes when the last is taken out.
var pagesEvery = 3 * time.Second

// followPages reads the list of pages again and again, and shows it where it changed.
func (w *window) followPages(every time.Duration) {
	for {
		select {
		case <-w.closed:
			return
		case <-time.After(every):
		}
		areas, err := w.service.Areas(context.Background())
		if err != nil {
			continue
		}
		w.post(func() {
			same := len(areas) == len(w.areas)
			for i := 0; same && i < len(areas); i++ {
				same = areas[i].ID == w.areas[i].ID && areas[i].Absent == w.areas[i].Absent
			}
			if !same {
				w.relist(areas)
			}
		})
	}
}

// was is the page an old area's name opens now: "screens" opens Monitors.
func was(id string) []string {
	if _, p, ok := settings.PageOf(id); ok {
		return []string{p.ID}
	}
	return nil
}

func (w *window) say(text string) { w.status.SetText(text) }

// search shows the settings whose names fit what was typed, wherever they are. The
// pages are read once, at the first search.
func (w *window) search(typed string) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		w.show(w.current)
		return
	}
	w.asked++ // a page on its way is not drawn over the results
	if w.leave != nil {
		w.leave()
		w.leave = nil
	}
	w.title.SetText("Search")
	w.help.SetText("Settings that fit “" + typed + "”")
	w.shown = settings.Area{}
	w.page.ClearChildren()
	clear(w.forms)
	w.marks()
	w.scroll.OffsetY = 0
	defer w.page.RequestLayout()
	if w.index == nil {
		w.page.Add(widgets.NewLabel("Looking…"))
		if !w.looking {
			w.looking = true
			areas := w.areas
			w.background(func() func() {
				var all []settings.Area
				for _, a := range areas {
					if full, err := w.service.Read(context.Background(), a.ID); err == nil {
						all = append(all, full)
					} else {
						all = append(all, a) // its name can still be found
					}
				}
				return func() {
					w.index, w.looking = all, false
					if now := strings.TrimSpace(w.find.Text); now != "" {
						w.search(now)
					}
				}
			})
		}
		return
	}
	hits := settings.Search(w.index, typed)
	if len(hits) == 0 {
		w.page.Add(widgets.NewLabel("No setting is called that."))
		return
	}
	for i, h := range hits {
		if i == 40 {
			break
		}
		open := widgets.NewButton(h.Title, func() { w.open(h.Area) })
		where := widgets.NewLabel(h.Where)
		where.Tone = widgets.ToneMuted
		line := widgets.NewRow(open, where).WithGap(12).WithAlign(layout.AlignCenter)
		w.page.Add(line)
	}
}

// open shows a page found by a search, and marks it in the sidebar.
func (w *window) open(area string) {
	w.leaving(func() { w.opened(area) })
}

func (w *window) opened(area string) {
	w.find.SetText("")
	for i, r := range w.rows {
		if r.area >= 0 && w.areas[r.area].ID == area {
			w.list.Selected = i
			w.list.Invalidate()
		}
	}
	w.show(area)
}

func (w *window) refresh() { w.show(w.current) }

// show draws an area's page, and again whenever it changes.
func (w *window) show(area string) {
	if area == "" {
		return
	}
	w.current = area
	w.asked++
	asked := w.asked
	if w.working == 0 {
		w.say("Reading…")
	}
	if area != w.shown.ID {
		// The page of another area must not stay under this one's name.
		for _, known := range w.areas {
			if known.ID == area {
				w.message(known, "")
			}
		}
		w.scroll.OffsetY = 0
	}
	if w.leave != nil {
		w.leave()
	}
	watching, leave := context.WithCancel(context.Background())
	w.leave = leave
	// say runs on the window's thread, unless another page was asked for since.
	say := func(show func()) {
		w.post(func() {
			if asked != w.asked {
				return
			}
			if w.working == 0 {
				w.say("")
			}
			show()
		})
	}
	go func() {
		again := false // whether this page was drawn since it was asked for
		for {
			err := w.service.Watch(watching, area, func(a settings.Area) {
				say(func() {
					if again {
						w.update(a)
					} else {
						w.draw(a)
					}
					again = true
				})
			})
			if watching.Err() != nil {
				return
			}
			say(func() {
				a := settings.Area{ID: area}
				for _, known := range w.areas {
					if known.ID == area {
						a = known
					}
				}
				w.message(a, sentence(err.Error()))
			})
			select { // it may come back, as after an update
			case <-watching.Done():
				return
			case <-time.After(tryAgain):
			}
		}
	}()
}

const tryAgain = 3 * time.Second

func (w *window) message(a settings.Area, text string) {
	w.title.SetText(a.Title)
	w.help.SetText(a.Help)
	w.shown = a
	w.page.ClearChildren()
	clear(w.forms)
	w.marks()
	l := widgets.NewLabel(text)
	l.Wrap = true
	w.page.Add(l)
	w.page.RequestLayout()
}

// draw replaces the page, which stays where it was scrolled.
func (w *window) draw(a settings.Area) {
	if len(a.Sections) == 0 {
		w.message(a, "This machine has nothing to set here.")
		return
	}
	w.title.SetText(a.Title)
	w.help.SetText(a.Help)
	w.shown = a
	w.page.ClearChildren()
	clear(w.forms)
	var wanted widget.Component
	for _, s := range a.Sections {
		box := w.section(a, s)
		if s.ID == w.part {
			wanted = box
		}
		w.page.Add(box)
	}
	if len(a.Related) > 0 {
		w.page.Add(w.related(a))
	}
	w.page.RequestLayout()
	w.marks()
	w.part = ""
	if wanted != nil {
		w.bringTop(wanted)
	}
}

// related are links to the pages people look for next, at a page's end.
func (w *window) related(a settings.Area) widget.Component {
	title := widgets.NewLabel("Related settings")
	title.Bold = true
	var links []widget.Component
	for _, r := range a.Related {
		link := widgets.NewLinkButton(r.Title, settings.Link(r.ID, ""))
		link.OnOpen = func(uri string) {
			if page, part, ok := settings.ParseLink(uri); ok {
				w.openLink(page, part)
			}
		}
		links = append(links, link)
	}
	return widgets.NewColumn(title, widgets.NewWrap(links...)).WithGap(8).WithAlign(layout.AlignStretch)
}

// bringTop scrolls the page so that a section starts at the top of the view, once the
// window is laid out.
func (w *window) bringTop(c widget.Component) {
	if h, ok := w.root.Host().(interface{ Layout() }); ok {
		h.Layout()
	}
	top := float32(0)
	for p := c; p != nil && p != widget.Component(w.scroll); p = p.Parent() {
		top += p.Bounds().Min.Y
	}
	w.scroll.ScrollTo(w.scroll.OffsetY + top - 8)
}

// openLink shows the page a settings link names, at its section.
func (w *window) openLink(page, part string) {
	w.part = part
	w.open(page)
}

// update draws only the sections that changed, so that news does not take the
// keyboard or the chosen row from somebody at work on the page.
func (w *window) update(a settings.Area) {
	if a.ID == w.shown.ID {
		came, went := settings.DevicesChanged(w.shown.Sections, a.Sections)
		for _, d := range came {
			widgets.ShowToast(w.root, "Connected: "+d, widgets.ToastInfo, 0)
		}
		for _, d := range went {
			widgets.ShowToast(w.root, "Removed: "+d, widgets.ToastInfo, 0)
		}
	}
	old, boxes := w.shown.Sections, w.page.Children()
	same := func(x, y settings.Section) bool { return x.ID == y.ID }
	if len(w.shown.Related) > 0 {
		boxes = boxes[:len(boxes)-1] // the links at the end
	}
	if a.ID != w.shown.ID || len(a.Sections) == 0 || len(boxes) != len(old) || !slices.EqualFunc(old, a.Sections, same) || !slices.Equal(a.Related, w.shown.Related) {
		w.draw(a)
		return
	}
	w.shown = a
	for i, s := range a.Sections {
		if reflect.DeepEqual(old[i], s) {
			continue
		}
		if w.heldIn(a, s) {
			continue // what is being set stays as it is, until applied or reset
		}
		box := boxes[i].(*widgets.FlexBox)
		focused := slices.Index(widget.Focusables(box), widget.FocusOwner(box))
		before := tableIn(box)
		box.ClearChildren()
		w.fill(box, a, s)
		if after := tableIn(box); before != nil && after != nil {
			if row := before.Selected; row >= 0 && row < len(old[i].Records) {
				key := old[i].Records[row].Key
				if row = slices.IndexFunc(s.Records, func(r settings.Record) bool { return r.Key == key }); row >= 0 {
					after.SelectCell(row, 0)
				}
			}
			after.OffsetY = before.OffsetY
		}
		if now := widget.Focusables(box); focused >= 0 && len(now) > 0 {
			if c, ok := now[min(focused, len(now)-1)].(interface{ RequestFocus() }); ok {
				c.RequestFocus()
			}
		}
		box.RequestLayout()
	}
}

// tableIn is the table of a long list, or nil.
func tableIn(c widget.Component) *widgets.TableView {
	if t, ok := c.(*widgets.TableView); ok {
		return t
	}
	for _, child := range c.Children() {
		if t := tableIn(child); t != nil {
			return t
		}
	}
	return nil
}

func muted(text string) *widgets.Label {
	l := widgets.NewLabel(text)
	l.Tone, l.Wrap = widgets.ToneMuted, true
	return l
}

func (w *window) section(a settings.Area, s settings.Section) widget.Component {
	column := widgets.NewColumn().WithGap(8).WithAlign(layout.AlignStretch)
	w.fill(column, a, s)
	return column
}

// adminPassword is said of what asks for an administrator's password.
const adminPassword = "Asks for an administrator's password"

// actionButton runs an action; a lock marks one that asks for a password.
func (w *window) actionButton(a settings.Area, s settings.Section, r settings.Record, action settings.Action) *widgets.Button {
	b := widgets.NewButton(action.Title, func() { w.do(a, s, r, action) })
	b.Tip = action.Help
	if action.Admin {
		b.Icon = style.IconLock
		b.Tip = strings.TrimPrefix(b.Tip+". "+adminPassword, ". ")
	}
	return b
}

// adminNote says what in a section asks for an administrator's password, if anything.
func adminNote(s settings.Section) string {
	admin := func(a settings.Action) bool { return a.Admin }
	actions := slices.ContainsFunc(s.Actions, admin) ||
		slices.ContainsFunc(s.Records, func(r settings.Record) bool { return slices.ContainsFunc(r.Actions, admin) })
	switch {
	case s.Admin && (len(s.Fields) > 0 || actions):
		return "Changes here ask for an administrator's password"
	case actions:
		return "Some actions here ask for an administrator's password"
	}
	return ""
}

// showApproval says how long the approval of changes still holds, and says it again
// each minute until it ends.
func (w *window) showApproval() {
	if w.approvalTick != nil {
		w.approvalTick.Stop()
	}
	left := time.Until(w.approved)
	w.approval.SetVisible(left > 0)
	if left > 0 {
		minutes := int((left + time.Minute - 1) / time.Minute)
		text := "Approved for another minute"
		if minutes > 1 {
			text = fmt.Sprintf("Approved for %d more minutes", minutes)
		}
		w.approval.SetText(text)
		w.approvalTick = time.AfterFunc(min(left, time.Minute), func() { w.post(w.showApproval) })
	}
	w.put.Icon = style.IconNone
	w.put.Tip = ""
	if left <= 0 && w.heldAdmin() {
		w.put.Icon, w.put.Tip = style.IconLock, adminPassword
	}
	w.bar.RequestLayout()
}

// heldAdmin tells whether something set on the page asks for a password to apply.
func (w *window) heldAdmin() bool {
	for _, s := range w.shown.Sections {
		if !s.Admin {
			continue
		}
		for _, r := range s.Records {
			if len(w.held[formKey(w.shown, s, r)]) > 0 {
				return true
			}
		}
	}
	return false
}

func (w *window) fill(column *widgets.FlexBox, a settings.Area, s settings.Section) {
	if s.Title != a.Title {
		title := widgets.NewLabel(s.Title)
		title.Bold = true
		column.Add(title)
	}
	if s.Help != "" {
		column.Add(muted(s.Help))
	}
	if note := adminNote(s); note != "" {
		column.Add(muted(note))
	}
	var buttons []widget.Component
	switch {
	case s.Pick && len(s.Records) > 0:
		r := w.chosen(a, s)
		if s.Arrange {
			column.Add(w.arrangement(a, s, r))
		}
		column.Add(w.fields(a, s, r))
		if len(r.Defaults) > 0 {
			b := widgets.NewButton("Defaults", func() { w.defaults(a, s, r) })
			b.Tip = "The values " + r.Title + " has of itself"
			buttons = append(buttons, b)
		}
		for _, action := range r.Actions {
			buttons = append(buttons, w.actionButton(a, s, r, action))
		}
	case s.Each && len(s.Records) > 0:
		for _, r := range s.Records {
			column.Add(widgets.NewLabel(r.Title))
			column.Add(w.fields(a, s, r))
			var own []widget.Component
			for _, action := range r.Actions {
				own = append(own, w.actionButton(a, s, r, action))
			}
			if len(own) > 0 {
				column.Add(widgets.NewWrap(own...))
			}
		}
	case s.List:
		w.records(column, a, s)
	case len(s.Records) > 0:
		r := s.Records[0]
		column.Add(w.fields(a, s, r))
		for _, action := range r.Actions {
			buttons = append(buttons, w.actionButton(a, s, r, action))
		}
	}
	for _, action := range s.Actions {
		buttons = append(buttons, w.actionButton(a, s, settings.Record{}, action))
	}
	if len(buttons) > 0 {
		column.Add(widgets.NewWrap(buttons...))
	}
}

// arrangement shows the records of a section standing together, as screens do. A box
// clicked is the record shown; one dragged has its new place wait for Apply, where the
// service puts it beside the others.
func (w *window) arrangement(a settings.Area, s settings.Section, r settings.Record) widget.Component {
	held := map[string]settings.Values{}
	for _, one := range s.Records {
		held[one.Key] = w.held[formKey(a, s, one)]
	}
	view := newArrangement(s, r.Key, held)
	view.onPick = func(key string) {
		w.picked[a.ID+"/"+s.ID] = key
		w.draw(w.shown)
	}
	view.onMoved = func(key string, x, y int) {
		one, ok := s.Record(key)
		if !ok {
			return
		}
		form := formKey(a, s, one)
		values := w.held[form]
		if values == nil {
			values = settings.Values{}
		}
		for id, v := range map[string]int{"x": x, "y": y} {
			if value := strconv.Itoa(v); value != one.Values[id] {
				values[id] = value
			} else {
				delete(values, id)
			}
		}
		delete(w.held, form)
		if len(values) > 0 {
			w.held[form] = values
		}
		delete(w.wrongs, form)
		w.picked[a.ID+"/"+s.ID] = key
		w.draw(w.shown)
		w.marks()
	}
	return view
}

// chosen is the record of a section of devices that is shown: the one chosen last,
// or the first.
func (w *window) chosen(a settings.Area, s settings.Section) settings.Record {
	key := w.picked[a.ID+"/"+s.ID]
	for _, r := range s.Records {
		if r.Key == key {
			return r
		}
	}
	return s.Records[0]
}

// defaults puts a device's own values in its fields, to be applied.
func (w *window) defaults(a settings.Area, s settings.Section, r settings.Record) {
	key := formKey(a, s, r)
	held := settings.Values{}
	for id, v := range r.Defaults {
		if r.Has(id) && r.Values[id] != v {
			held[id] = v
		}
	}
	delete(w.held, key)
	if len(held) > 0 {
		w.held[key] = held
	}
	delete(w.wrongs, key)
	if s.Instant {
		w.applyHeld(key, nil)
		return
	}
	w.draw(w.shown)
}

// fields shows a record's values, each ready to be changed. A change waits for Apply.
// A section of devices has the device to show chosen at its top.
func (w *window) fields(a settings.Area, s settings.Section, r settings.Record) widget.Component {
	key := formKey(a, s, r)
	f := &form{a: a, s: s, r: r}
	if s.Settable() {
		w.forms[key] = f
	}
	grid := widgets.NewForm()
	if s.Pick {
		titles, at := make([]string, len(s.Records)), 0
		for i, d := range s.Records {
			titles[i] = d.Title
			if d.Key == r.Key {
				at = i
			}
		}
		c := widgets.NewComboBox(titles, at, nil)
		c.MinWidth, c.MaxWidth = 320, 520
		c.SetAccessibleName("Device")
		c.SetEnabled(len(titles) > 1)
		c.OnInput = func(i int) {
			if i >= 0 && i < len(s.Records) {
				w.picked[a.ID+"/"+s.ID] = s.Records[i].Key
				w.draw(w.shown)
			}
		}
		grid.AddRow("Device", c)
	}
	var line *widgets.Wrap // the line of the field before, for one beside it; it folds where narrow
	for _, field := range r.Fields(s.Fields) {
		if !r.Has(field.ID) || field.Hidden {
			continue
		}
		switch {
		case field.Kind == settings.Try:
			t := widgets.NewTextField("", field.Help, nil)
			t.PreferredWidth = 420
			t.SetAccessibleName(field.Title)
			grid.AddRow(field.Title, t)
			line = nil
			continue
		case field.ReadOnly:
			if value := r.Values[field.ID]; value != "" && !field.Kind.Private() {
				l := widgets.NewLabel(field.Show(value))
				l.Wrap = true
				grid.AddRow(field.Title, l)
			}
			line = nil
			continue
		}
		start := field.Start(r.Values)
		if field.Kind.Private() {
			start = "" // never shown; left empty, it stays as it is
		}
		if v, ok := w.held[key][field.ID]; ok {
			start = v
		}
		var e *entry
		e = newEntry(field, start, func() { w.edited(f, e) })
		f.entries = append(f.entries, e)
		if wrong := w.wrongs[key]; wrong != nil && wrong.Field == field.ID {
			e.say(sentence(wrong.Message))
		}
		if field.Beside && line != nil {
			line.Add(widgets.NewRow(widgets.NewLabel(field.Title+":"), e.component()).WithGap(8).WithAlign(layout.AlignCenter))
			continue
		}
		line = widgets.NewWrap(e.component())
		line.Gap = 18
		grid.AddRow(field.Title, line)
	}
	f.grey()
	return grid
}

// grey greys each field that does not count with what the form holds now, as slow
// keys' time while slow keys are off: a change there would do nothing.
func (f *form) grey() {
	fields := f.r.Fields(f.s.Fields)
	values := settings.Values{}
	maps.Copy(values, f.r.Values)
	for _, e := range f.entries {
		if v, err := e.value(); err == nil && !e.field.Kind.Private() {
			values[e.field.ID] = v
		}
	}
	for _, e := range f.entries {
		if e.field.When != "" {
			e.enable(settings.Waits(fields, e.field, values) == "")
		}
	}
}

// formKey names a record's values set and not applied yet: "area/section/record".
func formKey(a settings.Area, s settings.Section, r settings.Record) string {
	return a.ID + "/" + s.ID + "/" + r.Key
}

// heldIn tells whether a section has values set and not applied yet, of any record.
func (w *window) heldIn(a settings.Area, s settings.Section) bool {
	prefix := a.ID + "/" + s.ID + "/"
	for key, values := range w.held {
		if strings.HasPrefix(key, prefix) && len(values) > 0 {
			return true
		}
	}
	return false
}

// edited keeps what was set in a field, unless it is what the field holds already.
func (w *window) edited(f *form, e *entry) {
	key := formKey(f.a, f.s, f.r)
	value, _ := e.value()
	was := f.r.Values[e.field.ID]
	if e.field.Kind.Private() {
		was = ""
	}
	held := w.held[key]
	if value == was {
		delete(held, e.field.ID)
	} else {
		if held == nil {
			held = settings.Values{}
			w.held[key] = held
		}
		held[e.field.ID] = value
	}
	if len(held) == 0 {
		delete(w.held, key)
	}
	e.say("")
	delete(w.wrongs, key)
	f.grey()
	if f.s.Instant && len(held) > 0 && !typed(f.r.Fields(f.s.Fields), held) {
		w.applyHeld(key, nil) // as a volume is: at once; a name typed waits for Apply
		return
	}
	w.marks()
}

// marks shows Apply and Reset where the page has something to set, ready when
// something was.
func (w *window) marks() {
	some := false
	for _, f := range w.forms {
		some = some || !f.s.Instant || slices.ContainsFunc(f.entries, func(e *entry) bool { return typed(f.s.Fields, settings.Values{e.field.ID: ""}) })
	}
	w.bar.SetVisible(some)
	changed := w.changed()
	w.put.SetEnabled(changed)
	w.revert.SetEnabled(changed)
	w.tryIt.SetEnabled(changed && w.heldParts() == 1) // one change is tried at a time
	w.command.SetText(w.asCommand())
	w.command.SetVisible(changed)
	w.showApproval()
}

// heldParts counts the records on the page with values not applied yet.
func (w *window) heldParts() int {
	n := 0
	for _, s := range w.shown.Sections {
		for _, r := range s.Records {
			if len(w.held[formKey(w.shown, s, r)]) > 0 {
				n++
			}
		}
	}
	return n
}

// asCommand is what was set on the page and not applied, as system-config commands.
func (w *window) asCommand() string {
	var lines []string
	for _, s := range w.shown.Sections {
		for _, r := range s.Records {
			if held := w.held[formKey(w.shown, s, r)]; len(held) > 0 {
				lines = append(lines, settings.Command(w.shown.ID, s, r.Key, held))
			}
		}
	}
	return strings.Join(lines, "; ")
}

// changed tells whether the page has values not applied yet.
func (w *window) changed() bool {
	for _, s := range w.shown.Sections {
		if w.heldIn(w.shown, s) {
			return true
		}
	}
	return false
}

// forget forgets what was set on the page and not applied.
func (w *window) forget() {
	prefix := w.shown.ID + "/"
	for key := range w.held {
		if strings.HasPrefix(key, prefix) {
			delete(w.held, key)
		}
	}
	for key := range w.wrongs {
		if strings.HasPrefix(key, prefix) {
			delete(w.wrongs, key)
		}
	}
}

// reset forgets what was set on the page and shows the values as they are.
func (w *window) reset() {
	w.forget()
	w.draw(w.shown)
}

// applyHeld applies what was set on the page, a record at a time, those of every device
// and not only of the one shown, and then runs next, which may be nil. A value that is
// wrong stops it, and is shown where it is. With only it applies that record alone.
func (w *window) applyHeld(only string, next func()) {
	if w.working > 0 && next == nil {
		return
	}
	// The page is drawn again after each, so what to apply is taken now.
	type part struct {
		key    string
		s      settings.Section
		r      settings.Record
		values settings.Values
	}
	var parts []part
	for _, s := range w.shown.Sections {
		for _, r := range s.Records {
			if key := formKey(w.shown, s, r); len(w.held[key]) > 0 && (only == "" || key == only) {
				parts = append(parts, part{key, s, r, w.held[key]})
			}
		}
	}
	// What cannot be read, as a number that is not one, is told where it is.
	for _, p := range parts {
		if f := w.forms[p.key]; f != nil {
			for _, e := range f.entries {
				if _, err := e.value(); err != nil {
					e.say(sentence(err.Error()))
					widget.FocusFirstIn(e.shown)
					return
				}
			}
		}
	}
	area := w.shown
	try := w.trying
	w.trying = false
	var one func(int)
	one = func(i int) {
		if i == len(parts) {
			w.marks()
			if next != nil {
				next()
			}
			return
		}
		p := parts[i]
		wrong := func(err error) bool {
			var known *settings.Error
			if !errors.As(err, &known) || known.Field == "" {
				return false
			}
			if field, ok := settings.FindField(p.r.Fields(p.s.Fields), known.Field); !ok || !p.r.Has(field.ID) || !field.Holds() || field.Hidden {
				return false // nowhere to show it: a message says it
			}
			w.wrongs[p.key] = known
			w.picked[area.ID+"/"+p.s.ID] = p.r.Key // the device it is about is shown
			if f := w.forms[p.key]; f != nil {
				for _, e := range f.entries {
					if e.field.ID == known.Field {
						e.say(sentence(known.Message))
						widget.FocusFirstIn(e.shown)
					}
				}
			}
			return true
		}
		for id, value := range p.values {
			if field, ok := settings.FindField(p.r.Fields(p.s.Fields), id); ok {
				if err := field.Check(value); err != nil {
					wrong(err)
					w.draw(w.shown)
					return
				}
			}
		}
		title := p.s.Title
		if p.s.Pick {
			title = p.r.Title
		}
		request := settings.Request{Area: area.ID, Section: p.s.ID, Key: p.r.Key, Values: p.values, Try: try}
		w.put.SetEnabled(false)
		w.apply(request, title, false, func(err error) bool {
			if err != nil {
				if p.s.Instant {
					delete(w.held, p.key) // it shows as it is, and is not tried again by itself
				}
				w.marks()
				return wrong(err)
			}
			delete(w.held, p.key)
			delete(w.wrongs, p.key)
			one(i + 1)
			return false
		})
	}
	one(0)
}

// typed tells whether some of the values are typed, and so may be half done.
func typed(fields []settings.Field, values settings.Values) bool {
	for id := range values {
		if f, ok := settings.FindField(fields, id); ok && (f.Kind == settings.Text || f.Kind == settings.Secret) {
			return true
		}
	}
	return false
}

// applyInstant applies what is set and not applied yet in sections that take changes
// at once.
func (w *window) applyInstant() {
	if w.working > 0 {
		return
	}
	for _, s := range w.shown.Sections {
		for _, r := range s.Records {
			if key := formKey(w.shown, s, r); s.Instant && len(w.held[key]) > 0 && w.wrongs[key] == nil && !typed(s.Fields, w.held[key]) {
				w.applyHeld(key, nil)
				return
			}
		}
	}
}

// leaving runs then, to show another page, once what was set on this one is applied
// or given up.
func (w *window) leaving(then func()) {
	if !w.changed() {
		then()
		return
	}
	title := w.shown.Title
	widgets.Confirm(w.root, "Not applied", "The changes on "+title+" are not applied yet.", func(yes bool) {
		if yes {
			w.applyHeld("", then)
			return
		}
		w.forget()
		then()
	}, widgets.ButtonLabels("Apply", "Discard"), widgets.DefaultButton(widgets.ResultYes))
}

// Lists longer than this are a table.
const manyRecords = 12

func (w *window) records(column *widgets.FlexBox, a settings.Area, s settings.Section) {
	if len(s.Records) == 0 {
		column.Add(muted(cmp.Or(s.None, "None")))
		return
	}
	if len(s.Records) > manyRecords {
		column.Add(w.table(a, s))
		return
	}
	for _, r := range s.Records {
		name := widgets.NewLabel(r.Title)
		words := widgets.NewColumn(name).WithGap(2)
		if about := summary(s, r); about != "" {
			words.Add(muted(about))
		}
		row := widgets.NewRow().WithGap(12).WithAlign(layout.AlignCenter)
		row.AddFlex(words, 1)
		if items := w.options(a, s, r); len(items) == 1 {
			row.Add(widgets.NewButton(items[0].Text, items[0].OnClick))
		} else if len(items) > 1 {
			b := widgets.NewTextMenuButton("Options", items...)
			b.SetAccessibleName("Options for " + r.Title)
			row.Add(b)
		}
		column.Add(row)
		column.Add(widgets.NewSeparator())
	}
}

// summary says a record's values in one line. Switches count only when on.
func summary(s settings.Section, r settings.Record) string {
	var parts []string
	for _, f := range r.Fields(s.Fields) {
		value := r.Values[f.ID]
		switch {
		case value == "" || f.Kind.Private() || f.Show(value) == r.Title:
		case f.Kind == settings.Switch:
			if value == settings.On {
				parts = append(parts, f.Title)
			}
		default:
			parts = append(parts, f.Title+": "+f.Show(value))
		}
	}
	return strings.Join(parts, "  ·  ")
}

func (w *window) options(a settings.Area, s settings.Section, r settings.Record) []*widgets.MenuItem {
	var items []*widgets.MenuItem
	if s.Settable() {
		items = append(items, widgets.Item("Change…", func() { w.change(a, s, r) }))
	}
	for _, action := range r.Actions {
		items = append(items, widgets.Item(action.Title, func() { w.do(a, s, r, action) }))
	}
	return items
}

// table shows many records, with one menu for the row chosen.
func (w *window) table(a settings.Area, s settings.Section) widget.Component {
	columns := []widgets.TableColumn{{Title: "Name", MinWidth: 160}}
	var fields []settings.Field
	for _, f := range s.Fields {
		if !f.Kind.Private() {
			fields = append(fields, f)
			columns = append(columns, widgets.TableColumn{Title: f.Title, MinWidth: 70})
		}
	}
	options := widgets.NewTextMenuButton("Options")
	options.SetEnabled(false)
	t := widgets.NewTableView(columns, len(s.Records), func(row, column int) string {
		r := s.Records[row]
		if column == 0 {
			return r.Title
		}
		f := fields[column-1]
		if f.Kind == settings.Switch {
			return map[string]string{settings.On: "Yes"}[r.Values[f.ID]]
		}
		return f.Show(r.Values[f.ID])
	}, func(row int) {
		if row >= 0 && row < len(s.Records) {
			options.Items = w.options(a, s, s.Records[row])
			options.SetEnabled(len(options.Items) > 0)
		}
	})
	t.Selected = -1
	t.SetAccessibleName(s.Title)
	t.OnActivate = func(row int) {
		if s.Settable() {
			w.change(a, s, s.Records[row])
		}
	}
	return widgets.NewColumn(widgets.NewHeightBox(480, t), widgets.NewRow(options)).WithGap(8).WithAlign(layout.AlignStretch)
}

func (w *window) change(a settings.Area, s settings.Section, r settings.Record) {
	title := s.Title
	if s.List {
		title = r.Title
	}
	w.ask(title, "Apply", r.Fields(s.Fields), r.Values, settings.Request{Area: a.ID, Section: s.ID, Key: r.Key}, false)
}

func (w *window) do(a settings.Area, s settings.Section, r settings.Record, action settings.Action) {
	request := settings.Request{Area: a.ID, Section: s.ID, Key: r.Key, Action: action.ID}
	if p := w.running[a.ID]; p != nil && action.Long {
		w.reopen(p)
		return
	}
	next := func() {
		if len(action.Fields) == 0 {
			w.apply(request, action.Title, action.Long, nil)
			return
		}
		w.ask(action.Title, action.Title, action.Fields, nil, request, action.Long)
	}
	if action.Confirm == "" {
		next()
		return
	}
	widgets.Confirm(w.root, action.Title, action.Confirm, func(yes bool) {
		if yes {
			next()
		}
	}, widgets.ButtonLabels(action.Title, "Cancel"), widgets.DefaultButton(widgets.ResultNo))
}

// apply makes a change. handled, which may be nil, hears how it went and reports
// whether it showed an error itself.
func (w *window) apply(request settings.Request, title string, long bool, handled func(error) bool) {
	var p *progress
	if long {
		if p = w.running[request.Area]; p != nil {
			w.reopen(p)
			return
		}
		p = w.showProgress(title)
		w.running[request.Area] = p
		w.again.SetVisible(true)
	}
	w.working++
	w.say("Working…")
	w.background(func() func() {
		// Closing the window must not stop a change half way.
		pending, err := w.service.Apply(context.Background(), request, func(text string) {
			if p != nil {
				w.post(func() { p.add(text) })
			}
		})
		var left time.Duration
		if a, ok := w.service.(rpc.Approvals); ok {
			left, _ = a.Approval(context.Background())
		}
		return func() {
			w.approved = time.Now().Add(left)
			if w.working--; w.working == 0 {
				w.say("")
				// What was set in a section that takes changes at once while this one
				// was applied goes next.
				defer w.applyInstant()
			}
			if long {
				delete(w.running, request.Area)
				w.again.SetVisible(len(w.running) > 0)
				w.again.RequestLayout()
			}
			shown := handled != nil && handled(err)
			var known *settings.Error
			switch {
			case err == nil && long:
				p.finish(title + ": done")
				widgets.ShowToast(w.root, title+": done", widgets.ToastSuccess, 0)
			case err == nil || shown:
			case errors.As(err, &known) && known.Code == settings.ByHand:
				if p != nil {
					p.close()
				}
				widgets.Confirm(w.root, "Changed by hand", known.Message+".\n\nReplace it?", func(yes bool) {
					if yes {
						request.Replace = true
						w.apply(request, title, long, handled)
					} else {
						w.refresh()
					}
				}, widgets.ButtonLabels("Replace", "Leave it"), widgets.DefaultButton(widgets.ResultNo))
				return
			default:
				if p != nil {
					p.finish(title + ": stopped")
				}
				widgets.Warn(w.root, title, sentence(err.Error()), nil)
			}
			w.refresh()
			w.settle(pending)
		}
	})
}

// showRunning opens a long change on its way again, the newest first started.
func (w *window) showRunning() {
	for _, p := range w.running {
		w.reopen(p)
		return
	}
}

// reopen shows a long change's progress again, unless it shows already.
func (w *window) reopen(p *progress) {
	if p.closed {
		w.openProgress(p)
	}
}

func sentence(s string) string {
	if s == "" {
		return s
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

// settle asks whether a risky change is kept. Without an answer it is reversed. A change
// tried for now is told of above the page, with Keep and Undo, until one is chosen.
func (w *window) settle(pending *engine.Pending) {
	if pending != nil && pending.Trial {
		w.showTrial(pending)
		return
	}
	if pending == nil || w.waiting {
		return
	}
	w.waiting = true
	left := func() int { return max(0, int(time.Until(pending.Until).Round(time.Second).Seconds())) }
	text := func() string {
		return fmt.Sprintf("Does everything still work? Without an answer this is reversed in %d seconds.", left())
	}
	countdown := widgets.NewLabel(text())
	countdown.Wrap = true
	what := widgets.NewLabel(pending.Title)
	what.Wrap = true
	stop := make(chan struct{})
	var d *dialog
	answer := func(work func(context.Context) error) {
		if !w.waiting {
			return
		}
		w.waiting = false
		close(stop)
		d.close()
		w.background(func() func() {
			err := work(context.Background())
			return func() {
				if err != nil {
					widgets.Warn(w.root, "Settings", sentence(err.Error()), nil)
				}
				w.refresh()
			}
		})
	}
	reverse := func(ctx context.Context) error { return w.service.Undo(ctx, pending.ID, true) }
	d = w.showDialog("Keep this change?", widgets.NewColumn(what, countdown).WithGap(10), "Keep", "Reverse it",
		func() { answer(w.service.Keep) }, func() { answer(reverse) })
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				w.post(func() {
					if !w.waiting {
						return
					}
					countdown.SetText(text())
					if left() == 0 {
						w.waiting = false
						close(stop)
						d.close()
						widgets.ShowToast(w.root, "Reversed: "+pending.Title, widgets.ToastWarning, 0)
						w.refresh()
					}
				})
			}
		}
	}()
}

// history lists the changes, and undoes the one chosen.
func (w *window) history() {
	w.background(func() func() {
		all, _, err := w.service.History(context.Background())
		return func() {
			if err != nil {
				widgets.Warn(w.root, "Changes", sentence(err.Error()), nil)
				return
			}
			if len(all) == 0 {
				widgets.Info(w.root, "Changes", "Nothing was changed yet.", nil)
				return
			}
			var d *dialog
			t := widgets.NewTableView([]widgets.TableColumn{{Title: "When", Width: 160}, {Title: "Who", Width: 90}, {Title: "What"}, {Title: "", Width: 80}},
				len(all), func(row, column int) string {
					e := all[row]
					switch column {
					case 0:
						return e.Time.Local().Format("2006-01-02 15:04")
					case 1:
						return e.User
					case 2:
						return e.Title
					}
					switch {
					case e.Undone:
						return "undone"
					case e.Undo == nil:
						return "final"
					}
					return ""
				}, func(row int) { d.accept.SetEnabled(row >= 0 && all[row].Undo != nil && !all[row].Undone) })
			t.Selected = -1
			t.SetAccessibleName("Changes")
			d = w.showDialog("Changes", widgets.NewWidthBoxShare(820, 1, widgets.NewHeightBox(300, t)), "Undo", "Close", func() {
				if t.Selected >= 0 {
					d.close()
					w.undo(all[t.Selected].ID, false)
				}
			}, nil)
			d.accept.SetEnabled(false)
			t.OnActivate = func(int) {}
		}
	})
}

func (w *window) undo(id int, replace bool) {
	w.background(func() func() {
		err := w.service.Undo(context.Background(), id, replace)
		return func() {
			var known *settings.Error
			if errors.As(err, &known) && known.Code == settings.ByHand && !replace {
				widgets.Confirm(w.root, "Undo", sentence(known.Message)+"\n\nUndo it anyway?", func(yes bool) {
					if yes {
						w.undo(id, true)
					}
				}, widgets.ButtonLabels("Undo", "Cancel"), widgets.DefaultButton(widgets.ResultNo))
				return
			}
			if err != nil {
				widgets.Warn(w.root, "Undo", sentence(err.Error()), nil)
			} else {
				widgets.ShowToast(w.root, "Undone", widgets.ToastSuccess, 0)
			}
			w.refresh()
		}
	})
}

// pageIcons is each page's icon, as KDE's System Settings puts one before each page.
var pageIcons = map[string]style.ToolIcon{
	"keyboard": style.IconKeyboard, "mouse": style.IconMouse, "touchpad": style.IconTouchpad,
	"touchscreen": style.IconTouchscreen, "tablet": style.IconTablet, "controllers": style.IconGamepad,
	"monitors": style.IconDisplay, "network": style.IconWifi, "bluetooth": style.IconBluetooth,
	"sound": style.IconVolume, "disks": style.IconDrive, "devices": style.IconUSB,
	"printers": style.IconPrint, "power": style.IconBattery,
	"theme": style.IconPalette, "cursor": style.IconPointer, "fonts": style.IconFont,
	"wallpaper": style.IconImage, "animations": style.IconMotion, "notifications": style.IconBell,
	"lock": style.IconLock, "permissions": style.IconKey, "install": style.IconDownload, "defaults": style.IconStar,
	"login": style.IconPlay, "accessibility": style.IconAccessibility, "language": style.IconLanguage, "time": style.IconClock,
	"users": style.IconUser, "groups": style.IconUsers, "firewall": style.IconShield, "remote": style.IconTerminal,
	"graphics": style.IconDisplay, "encryption": style.IconSafe, "vpn": style.IconGlobe,
	"shortcuts": style.IconKeyboard, "privacy": style.IconEye, "health": style.IconCheckCircle, "applets": style.IconLayout, "widgets": style.IconGrid, "panel": style.IconSidebar, "dock": style.IconLayout, "experience": style.IconStyles,
	"sharing": style.IconShare, "updates": style.IconUpdate, "services": style.IconSettings,
	"about": style.IconInfo, "signin": style.IconPassword, "firmware": style.IconAdvanced,
}

// close stops what follows the service.
func (w *window) close() {
	select {
	case <-w.closed:
	default:
		close(w.closed)
	}
	if w.leave != nil {
		w.leave()
	}
}
