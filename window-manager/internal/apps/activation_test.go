package apps

import (
	"testing"

	"github.com/codemodify/clinux/window-manager/internal/layout"
	wayland "goframework.io/system-wayland"
)

func (a *app) activation() *wayland.XdgActivationV1 {
	v := &wayland.XdgActivationV1{}
	registry := must(a.conn.Display().GetRegistry())
	registry.OnGlobal = func(name uint32, face string, version uint32) {
		if face == "xdg_activation_v1" {
			registry.Bind(name, v, version)
		}
	}
	a.trip()
	return v
}

// Only an app that is being used can bring a window to the front, and only once.
func TestActivation(t *testing.T) {
	r := start(t)
	a, b := r.app(t), r.app(t)
	a.show([4]byte{0, 0, 0, 255})
	b.show([4]byte{0, 0, 0, 255}) // in use now
	first, second := a.activation(), b.activation()
	pass := func(x *app, v *wayland.XdgActivationV1) (text string) {
		token := must(v.GetActivationToken())
		token.OnDone = func(s string) { text = s }
		token.Commit()
		x.trip()
		return text
	}
	var of *Surface
	r.do(func() { of = r.windows[0].surface })
	active := func() (yes bool) { r.do(func() { yes = r.Active().surface == of }); return }
	if active() {
		t.Fatal("the second window should be in use")
	}
	first.Activate(pass(a, first), a.surface)
	a.trip()
	if active() {
		t.Error("an app in the background came to the front by itself")
	}
	first.Activate("nonsense", a.surface)
	a.trip()
	if active() {
		t.Error("a made-up pass worked")
	}
	text := pass(b, second)
	first.Activate(text, a.surface)
	a.trip()
	if !active() {
		t.Error("the app in use could not hand over")
	}
	second.Activate(pass(a, first), b.surface)
	b.trip()
	first.Activate(text, a.surface)
	a.trip()
	if active() {
		t.Error("a pass worked twice")
	}
}

// With the window logic, as the desktop runs: a pass made for a program the user
// started (Pass) brings another app's window to the front.
func TestActivationWithLogic(t *testing.T) {
	r := startWith(t, layout.New())
	a, b := r.app(t), r.app(t)
	a.show([4]byte{0, 0, 0, 255})
	b.show([4]byte{0, 0, 0, 255}) // in use now
	first := a.activation()
	var of *Surface
	r.do(func() { of = r.windows[0].surface })
	active := func() (yes bool) { r.do(func() { yes = r.Active() != nil && r.Active().surface == of }); return }
	if active() {
		t.Fatal("the second window should be in use")
	}
	var text string
	r.do(func() { text = r.Pass() })
	first.Activate(text, a.surface)
	a.trip()
	a.trip()
	if !active() {
		t.Error("a pass made for a started program did not bring the window forward")
	}
}
