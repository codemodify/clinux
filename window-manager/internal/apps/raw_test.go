package apps

import (
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/layout"
	"github.com/codemodify/clinux/window-manager/internal/protocols"
	wayland "goframework.io/system-wayland"
)

// rawApp speaks from the descriptions alone, also what system-wayland has no calls for.
type rawApp struct {
	t     testing.TB
	conn  *net.UnixConn
	faces map[uint32]*wayland.Interface
	next  uint32
	made  uint32   // the last object that the display has made
	said  []string // the events, as "interface.event values"
	at    map[string][2]uint32
	rest  []byte
}

func (r *running) raw(t testing.TB) *rawApp { return r.rawOn(t, r.dial(t)) }

// trusted is a program that the display has started itself.
func (r *running) trusted(t testing.TB) *rawApp { return r.rawOn(t, r.open(t)) }

func (r *running) open(t testing.TB) *net.UnixConn {
	var f *os.File
	r.do(func() { f = must(r.Server.Open()) })
	defer f.Close()
	return must(net.FileConn(f)).(*net.UnixConn)
}

func (r *running) rawOn(t testing.TB, conn *net.UnixConn) *rawApp {
	a := &rawApp{t: t, conn: conn, faces: map[uint32]*wayland.Interface{1: protocols.Named("wl_display")}, next: 2, at: map[string][2]uint32{}}
	t.Cleanup(func() { a.conn.Close() })
	a.ask(1, "get_registry", nil)
	a.trip()
	return a
}

// ask sends a request. nil stands for a new object, whose number is returned.
func (a *rawApp) ask(id uint32, name string, args ...any) uint32 {
	a.t.Helper()
	made := uint32(0)
	for code, m := range a.faces[id].Requests {
		if m.Name != name {
			continue
		}
		values := make([]wayland.Value, len(args))
		for i, v := range args {
			switch v := v.(type) {
			case nil:
				made = a.next
				a.next++
				a.faces[made] = protocols.Named(m.Args[i].Interface)
				values[i] = wayland.NewID{ID: made, Interface: m.Args[i].Interface}
			case uint32:
				values[i] = v
				if m.Args[i].Type == wayland.ArgObject {
					values[i] = wayland.ObjectID(v)
				}
			case int:
				if values[i] = int32(v); m.Args[i].Type == wayland.ArgUint {
					values[i] = uint32(v)
				}
			case float64:
				values[i] = wayland.FixedFrom(v)
			default:
				values[i] = v
			}
		}
		body, fds, err := wayland.EncodeArgs(m, values)
		if err != nil {
			a.t.Fatal(name, err)
		}
		var oob []byte
		if len(fds) > 0 {
			oob = syscall.UnixRights(fds...)
		}
		if _, _, err := a.conn.WriteMsgUnix(wayland.AppendMessage(nil, id, uint16(code), body), oob, nil); err != nil {
			a.t.Log(err)
		}
		return made
	}
	a.t.Fatalf("%s has no %s", a.faces[id].Name, name)
	return 0
}

// bind takes a global of the display's.
func (a *rawApp) bind(face string) uint32 {
	a.t.Helper()
	g, ok := a.at[face]
	if !ok {
		a.t.Fatalf("there is no %s", face)
	}
	id := a.next
	a.next++
	a.faces[id] = protocols.Named(face)
	var b []byte
	b = binary.LittleEndian.AppendUint32(b, g[0])
	b = binary.LittleEndian.AppendUint32(b, uint32(len(face)+1))
	b = append(b, face...)
	b = append(b, make([]byte, 4-len(face)%4)...)
	b = binary.LittleEndian.AppendUint32(b, g[1])
	b = binary.LittleEndian.AppendUint32(b, id)
	a.conn.Write(wayland.AppendMessage(nil, 2, 0, b))
	return id
}

// trip waits until the display has answered all so far. It gives what was said since the
// last time.
func (a *rawApp) trip() []string {
	a.t.Helper()
	done, buffer := a.ask(1, "sync", nil), make([]byte, 1<<16)
	a.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		for len(a.rest) >= 8 {
			id, word := binary.LittleEndian.Uint32(a.rest), binary.LittleEndian.Uint32(a.rest[4:])
			size, code := int(word>>16), int(word&0xffff)
			if len(a.rest) < size {
				break
			}
			body := a.rest[8:size]
			a.rest = a.rest[size:]
			if id == done {
				said := a.said
				a.said = nil
				return said
			}
			a.event(id, code, body)
		}
		n, _, _, _, err := a.conn.ReadMsgUnix(buffer, make([]byte, 1024))
		if n == 0 || err != nil {
			return append(a.said, "ended")
		}
		a.rest = append(a.rest, buffer[:n]...)
	}
}

func (a *rawApp) event(id uint32, code int, body []byte) {
	face := a.faces[id]
	if face == nil {
		return
	}
	m := face.Events[code]
	var words []string
	var numbers []uint32
	for _, arg := range m.Args {
		if arg.Type == wayland.ArgNewID {
			a.made = binary.LittleEndian.Uint32(body)
			a.faces[a.made] = protocols.Named(arg.Interface)
		}
		switch arg.Type {
		case wayland.ArgFD:
		case wayland.ArgString, wayland.ArgArray:
			n := int(binary.LittleEndian.Uint32(body))
			words = append(words, strings.TrimRight(string(body[4:4+n]), "\x00"))
			numbers = append(numbers, 0)
			body = body[4+(n+3)/4*4:]
		default:
			v := binary.LittleEndian.Uint32(body)
			numbers = append(numbers, v)
			if arg.Type == wayland.ArgFixed {
				words = append(words, fmt.Sprint(float64(int32(v))/256))
			} else {
				words = append(words, fmt.Sprint(int32(v)))
			}
			body = body[4:]
		}
	}
	if face.Name == "wl_registry" && m.Name == "global" {
		a.at[words[1]] = [2]uint32{numbers[0], numbers[2]}
		return
	}
	if face.Name == "xdg_surface" && m.Name == "configure" {
		a.ask(id, "ack_configure", numbers[0])
	}
	if m.Name != "delete_id" {
		a.said = append(a.said, strings.TrimSpace(face.Name+"."+m.Name+" "+strings.Join(words, " ")))
	}
}

// window opens a window of 100x50 in one colour. It gives the surface.
func (a *rawApp) window() uint32 {
	compositor, shell, pixels, viewer := a.bind("wl_compositor"), a.bind("xdg_wm_base"), a.bind("wp_single_pixel_buffer_manager_v1"), a.bind("wp_viewporter")
	s := a.ask(compositor, "create_surface", nil)
	x := a.ask(shell, "get_xdg_surface", nil, s)
	a.ask(x, "get_toplevel", nil)
	a.ask(s, "commit")
	a.trip()
	b := a.ask(pixels, "create_u32_rgba_buffer", nil, uint32(1<<31), uint32(1<<30), uint32(1<<32-1), uint32(1<<32-1))
	a.ask(a.ask(viewer, "get_viewport", nil, s), "set_destination", 100, 50)
	a.ask(s, "attach", b, 0, 0)
	a.ask(s, "commit")
	a.trip()
	return s
}

func has(said []string, what string) bool {
	return slices.ContainsFunc(said, func(s string) bool { return strings.HasPrefix(s, what) })
}

func TestMoments(t *testing.T) {
	r := start(t)
	a := r.raw(t)
	s := a.window()
	r.do(func() {
		w := r.windows[0]
		if p := w.surface.image.Pix; [4]byte(p) != [4]byte{128, 64, 255, 255} || w.surface.size.X != 100 || !w.surface.solid {
			t.Errorf("one pixel: %v, shown at %v", p, w.surface.size)
		}
	})
	time := a.bind("wp_presentation")
	if !has(a.trip(), "wp_presentation.clock_id 1") {
		t.Error("no clock")
	}
	a.ask(time, "feedback", s, nil)
	a.ask(s, "commit")
	if said := append(a.trip(), a.trip()...); !has(said, "wp_presentation_feedback.presented 0 0 1000000 16666666 0 ") {
		t.Error(said)
	}
	a.ask(time, "feedback", s, nil) // and never commits it
	a.ask(s, "destroy")
	if said := a.trip(); !has(said, "wp_presentation_feedback.discarded") {
		t.Error(said)
	}
}

func TestRest(t *testing.T) {
	r := start(t)
	a := r.raw(t)
	s := a.window()
	a.ask(a.bind("ext_idle_notifier_v1"), "get_idle_notification", nil, 1000, a.bind("wl_seat"))
	keeper := a.bind("zwp_idle_inhibit_manager_v1")
	a.trip()
	now, next := time.Now(), time.Duration(0)
	rest := func(after time.Duration) []string {
		r.do(func() { now = now.Add(after); next = r.Rest(now) })
		return a.trip()
	}
	r.do(func() { r.Touched(now) })
	if said := rest(400 * time.Millisecond); has(said, "ext_idle_notification_v1") || next != 600*time.Millisecond {
		t.Error(said, next)
	}
	if said := rest(600 * time.Millisecond); !has(said, "ext_idle_notification_v1.idled") || next != 0 {
		t.Error(said, next)
	}
	r.do(func() { r.Touched(now) })
	if said := rest(0); !has(said, "ext_idle_notification_v1.resumed") {
		t.Error(said)
	}
	film := a.ask(keeper, "create_inhibitor", nil, s)
	a.trip()
	if said := rest(time.Hour); has(said, "ext_idle_notification_v1") {
		t.Error("idle though a film plays")
	}
	a.ask(film, "destroy")
	a.trip()
	if said := rest(500 * time.Millisecond); has(said, "ext_idle_notification_v1") {
		t.Error("idle right after a film")
	}
	if said := rest(600 * time.Millisecond); !has(said, "ext_idle_notification_v1.idled") {
		t.Error(said)
	}
}

func TestHold(t *testing.T) {
	r := start(t)
	a := r.raw(t)
	s := a.window()
	mouse := a.ask(a.bind("wl_seat"), "get_pointer", nil)
	a.ask(a.bind("zwp_relative_pointer_manager_v1"), "get_relative_pointer", nil, mouse)
	holds := a.bind("zwp_pointer_constraints_v1")
	a.trip()
	place := func() (x, y float64) { r.do(func() { x, y = r.Pointer() }); return }
	r.do(func() { r.Point(1, 500, 400) })
	lock := a.ask(holds, "lock_pointer", nil, s, mouse, uint32(0), protocols.ZwpPointerConstraintsV1LifetimePersistent)
	if said := a.trip(); !has(said, "zwp_locked_pointer_v1.locked") {
		t.Fatal(said)
	}
	r.do(func() { r.Move(5_000_000_000, 30, -2, 15, -1) })
	if said := a.trip(); !has(said, "zwp_relative_pointer_v1.relative_motion 1 705032704 30 -2 15 -1") || has(said, "wl_pointer.motion") {
		t.Error(said)
	}
	if x, y := place(); x != 500 || y != 400 {
		t.Errorf("it moved to %v,%v", x, y)
	}
	a.ask(lock, "set_cursor_position_hint", 10., 20.)
	a.trip()
	r.do(func() { r.focusKeys(nil) })
	if said := a.trip(); !has(said, "zwp_locked_pointer_v1.unlocked") {
		t.Error("held by a window that is not in use", said)
	}
	if x, y := place(); x != 460 || y != 395 {
		t.Errorf("not where the app had drawn it: %v,%v", x, y)
	}
	r.do(func() { r.focusKeys(r.windows[0].surface) })
	if said := a.trip(); !has(said, "zwp_locked_pointer_v1.locked") {
		t.Error("not again", said)
	}
	a.ask(lock, "destroy")
	a.ask(holds, "confine_pointer", nil, s, mouse, uint32(0), protocols.ZwpPointerConstraintsV1LifetimeOneshot)
	if said := a.trip(); !has(said, "zwp_confined_pointer_v1.confined") {
		t.Fatal(said)
	}
	r.do(func() { r.Move(1, 5000, 3, 0, 0) })
	if x, y := place(); x < 549 || x >= 550 || y != 398 {
		t.Errorf("outside the window at %v,%v", x, y)
	}
	a.ask(holds, "lock_pointer", nil, s, mouse, uint32(0), 1)
	if said := a.trip(); !has(said, "ended") && !has(said, "wl_display.error") {
		t.Error("held twice", said)
	}
	r.do(func() { r.Move(1, 100, 0, 0, 0) })
	if x, _ := place(); x < 600 {
		t.Error("still held by an app that is gone")
	}
}

func TestBarsKDE(t *testing.T) {
	r := start(t)
	a := r.raw(t)
	s := a.window()
	ours := func() (on bool) { r.do(func() { on = r.windows[0].ours }); return }
	bar := a.ask(a.bind("org_kde_kwin_server_decoration_manager"), "create", nil, s)
	if said := a.trip(); !has(said, "org_kde_kwin_server_decoration.mode 2") || !ours() {
		t.Error("no title bar of ours", said)
	}
	a.ask(bar, "request_mode", protocols.KdeModeClient)
	if said := a.trip(); !has(said, "org_kde_kwin_server_decoration.mode 1") || ours() {
		t.Error("two title bars", said)
	}
}

// An app says where a window's menus are; the shell is told, and told when they go.
func TestMenus(t *testing.T) {
	r := startWith(t, layout.New())
	a := r.raw(t)
	s := a.window()
	menus := func() (at [2]string) {
		r.do(func() {
			if w := r.State().Windows; len(w) == 1 {
				at = [2]string{w[0].Menus, w[0].MenusAt}
			}
		})
		return
	}
	m := a.ask(a.bind("org_kde_kwin_appmenu_manager"), "create", nil, s)
	a.ask(m, "set_address", ":1.42", "/MenuBar/1")
	a.trip()
	if got := menus(); got != [2]string{":1.42", "/MenuBar/1"} {
		t.Fatal(got)
	}
	a.ask(m, "set_address", ":1.42", "no path")
	a.trip()
	if got := menus(); got != ([2]string{}) {
		t.Error("a path that is none", got)
	}
	a.ask(m, "set_address", ":1.42", "/MenuBar/1")
	a.ask(m, "release")
	a.trip()
	if got := menus(); got != ([2]string{}) {
		t.Error("the menus stay after they went", got)
	}
}
