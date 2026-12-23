// Package protocols describes the Wayland protocols that system-wayland does not have yet.
package protocols

import wayland "goframework.io/system-wayland"

//go:generate go run ./gen generated.go /usr/share/wayland-protocols stable/presentation-time/presentation-time.xml unstable/idle-inhibit/idle-inhibit-unstable-v1.xml unstable/relative-pointer/relative-pointer-unstable-v1.xml unstable/pointer-constraints/pointer-constraints-unstable-v1.xml staging/ext-idle-notify/ext-idle-notify-v1.xml staging/single-pixel-buffer/single-pixel-buffer-v1.xml staging/ext-session-lock/ext-session-lock-v1.xml staging/security-context/security-context-v1.xml staging/xwayland-shell/xwayland-shell-v1.xml staging/ext-foreign-toplevel-list/ext-foreign-toplevel-list-v1.xml staging/ext-image-capture-source/ext-image-capture-source-v1.xml staging/ext-image-copy-capture/ext-image-copy-capture-v1.xml unstable/input-method/input-method-unstable-v1.xml

var ours = map[string]*wayland.Interface{}

func add(i *wayland.Interface) { ours[i.Name] = i }

// Named finds a description, or nil.
func Named(name string) *wayland.Interface {
	if i := wayland.InterfaceNamed(name); i != nil {
		return i
	}
	return ours[name]
}

// KDE's way of asking who draws the title bar, which GTK uses and no other. It has no XML
// file in wayland-protocols.
func init() {
	const manager, one = "org_kde_kwin_server_decoration_manager", "org_kde_kwin_server_decoration"
	mode := []wayland.Arg{{Name: "mode", Type: wayland.ArgUint}}
	add(&wayland.Interface{Name: manager, Version: 1,
		Requests: []wayland.Message{{Name: "create", Since: 1, Args: []wayland.Arg{
			{Name: "id", Type: wayland.ArgNewID, Interface: one}, {Name: "surface", Type: wayland.ArgObject, Interface: "wl_surface"}}}},
		Events: []wayland.Message{{Name: "default_mode", Since: 1, Args: mode}}})
	add(&wayland.Interface{Name: one, Version: 1,
		Requests: []wayland.Message{{Name: "release", Since: 1, Destructor: true}, {Name: "request_mode", Since: 1, Args: mode}},
		Events:   []wayland.Message{{Name: "mode", Since: 1, Args: mode}}})
}

const KdeModeNone, KdeModeClient, KdeModeServer = 0, 1, 2

// KDE's way for an app to say where the menus of a window are, on the session bus as
// com.canonical.dbusmenu has them, so that the panel can show them. Qt uses it. It has no
// XML file in wayland-protocols.
func init() {
	const manager, one = "org_kde_kwin_appmenu_manager", "org_kde_kwin_appmenu"
	add(&wayland.Interface{Name: manager, Version: 2,
		Requests: []wayland.Message{{Name: "create", Since: 1, Args: []wayland.Arg{
			{Name: "id", Type: wayland.ArgNewID, Interface: one}, {Name: "surface", Type: wayland.ArgObject, Interface: "wl_surface"}}},
			{Name: "release", Since: 2, Destructor: true}}})
	add(&wayland.Interface{Name: one, Version: 2,
		Requests: []wayland.Message{{Name: "set_address", Since: 1, Args: []wayland.Arg{
			{Name: "service_name", Type: wayland.ArgString}, {Name: "object_path", Type: wayland.ArgString}}},
			{Name: "release", Since: 2, Destructor: true}}})
}
