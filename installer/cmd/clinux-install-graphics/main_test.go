package main

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

// fakeCard makes a PCI display device in a fake /sys.
func fakeCard(t *testing.T, root, slot, vendor, device string, boot bool, alias string, children ...string) string {
	t.Helper()
	dir := filepath.Join(root, "bus/pci/devices", slot)
	put := func(name, text string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("class", "0x030000")
	put("vendor", vendor)
	put("device", device)
	put("modalias", alias)
	if boot {
		put("boot_vga", "1")
	}
	for _, c := range children {
		put(c+"/modalias", c)
	}
	return dir
}

func fakeModules(t *testing.T, table map[string][]string) {
	old, oldG := resolve, graphicsDriver
	resolve = func(alias string) []string { return table[alias] }
	graphicsDriver = func(m string) bool { return m != "virtio_pci" && m != "snd_hda_intel" }
	t.Cleanup(func() { resolve, graphicsDriver = old, oldG })
}

func names(ds []driver) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d.module)
	}
	return out
}

func TestChoices(t *testing.T) {
	root := t.TempDir()
	sys = root
	out = io.Discard
	fakeModules(t, map[string][]string{
		"rtx5060": {"nouveau", "nvidia"},
		"gtx1050": {"nouveau", "nvidia"},
		"intel":   {"i915", "xe"},
		"virtio":  {"virtio_pci"},
		"virtio1": {"virtio_gpu"},
	})
	fakeCard(t, root, "0000:01:00.0", "0x10de", "0x2d05", true, "rtx5060")
	if got := names(choices(cards())); !slices.Equal(got, []string{"nvidia_drm", "nouveau"}) {
		t.Errorf("RTX 5060: %v", got)
	}
	os.RemoveAll(filepath.Join(root, "bus"))
	fakeCard(t, root, "0000:01:00.0", "0x10de", "0x1c8d", true, "gtx1050")
	if got := names(choices(cards())); !slices.Equal(got, []string{"nouveau"}) {
		t.Errorf("GTX 1050: %v", got)
	}
	// A laptop: the firmware shows on Intel, NVIDIA is the second card.
	fakeCard(t, root, "0000:00:02.0", "0x8086", "0x46a6", false, "intel")
	os.Remove(filepath.Join(root, "bus/pci/devices/0000:01:00.0/boot_vga"))
	os.WriteFile(filepath.Join(root, "bus/pci/devices/0000:00:02.0/boot_vga"), []byte("1\n"), 0o644)
	if got := names(choices(cards())); !slices.Equal(got, []string{"i915", "xe", "nouveau"}) {
		t.Errorf("laptop: %v", got)
	}
	os.RemoveAll(filepath.Join(root, "bus"))
	fakeCard(t, root, "0000:00:01.0", "0x1af4", "0x1050", true, "virtio", "virtio1")
	if got := names(choices(cards())); !slices.Equal(got, []string{"virtio_gpu"}) {
		t.Errorf("virtual machine: %v", got)
	}
}

func TestScreens(t *testing.T) {
	root := t.TempDir()
	sys = root
	pci := fakeCard(t, root, "0000:00:01.0", "0x1af4", "0x1050", true, "virtio", "virtio1")
	drm := filepath.Join(root, "class/drm")
	os.MkdirAll(drm, 0o755)
	if screens(pci) != none {
		t.Fatal("a screen before any driver")
	}
	os.MkdirAll(filepath.Join(drm, "card0"), 0o755)
	os.Symlink(filepath.Join(pci, "virtio1"), filepath.Join(drm, "card0/device"))
	os.MkdirAll(filepath.Join(drm, "card0-Virtual-1"), 0o755)
	os.WriteFile(filepath.Join(drm, "card0-Virtual-1/status"), []byte("disconnected\n"), 0o644)
	if screens(pci) != noMonitor {
		t.Fatal("a monitor that is not there")
	}
	os.WriteFile(filepath.Join(drm, "card0-Virtual-1/status"), []byte("connected\n"), 0o644)
	if screens(pci) != connected {
		t.Fatal("the monitor is not seen")
	}
	if firmwareScreen() {
		t.Fatal("the firmware's screen is gone")
	}
	os.MkdirAll(filepath.Join(drm, "card1/device"), 0o755)
	os.MkdirAll(filepath.Join(root, "bus/platform/drivers/simple-framebuffer"), 0o755)
	os.Symlink(filepath.Join(root, "bus/platform/drivers/simple-framebuffer"), filepath.Join(drm, "card1/device/driver"))
	if !firmwareScreen() {
		t.Fatal("the firmware's screen is not seen")
	}
}

// The order of a start: the first driver that shows the window wins; with none, the
// firmware's screen; without it, the basic graphics entry.
func TestStart(t *testing.T) {
	root := t.TempDir()
	sys = root
	out = io.Discard
	cmdline = filepath.Join(root, "cmdline")
	os.WriteFile(cmdline, []byte("archisobasedir=x quiet\n"), 0o644)
	fakeModules(t, map[string][]string{"rtx5060": {"nouveau", "nvidia"}})
	pci := fakeCard(t, root, "0000:01:00.0", "0x10de", "0x2d05", true, "rtx5060")
	drm := filepath.Join(root, "class/drm")
	var log []string
	loaded := ""
	oldM, oldS := modprobe, show
	t.Cleanup(func() { modprobe, show = oldM, oldS })
	modprobe = func(args ...string) error {
		log = append(log, strings.Join(args, " "))
		if args[0] != "-r" {
			loaded = args[0]
			os.MkdirAll(filepath.Join(drm, "card0"), 0o755)
			os.Symlink(pci, filepath.Join(drm, "card0/device"))
			os.MkdirAll(filepath.Join(drm, "card0-DP-1"), 0o755)
			os.WriteFile(filepath.Join(drm, "card0-DP-1/status"), []byte("connected\n"), 0o644)
		}
		return nil
	}
	works := map[string]bool{"nouveau": true}
	show = func([]string) (func() int, bool) {
		log = append(log, "show on "+loaded)
		return func() int { return 0 }, works[loaded]
	}
	found = filepath.Join(root, "found")
	if code := start([]string{"display"}); code != 0 {
		t.Fatal("exit", code)
	}
	told, _ := os.ReadFile(filepath.Join(found, driverFile))
	if !strings.Contains(string(told), "install nvidia /bin/false") || strings.Contains(string(told), "blacklist nouveau") {
		t.Fatalf("the system is told %q", told)
	}
	if _, err := os.Stat(filepath.Join(found, "modprobe.d/nvidia-utils.conf")); err != nil {
		t.Fatal("nouveau stays kept from loading:", err)
	}
	want := []string{"nvidia_drm modeset=1 fbdev=1", "show on nvidia_drm", "-r nvidia_drm nvidia_modeset nvidia_uvm nvidia", "nouveau", "show on nouveau"}
	if !slices.Equal(log, want) {
		t.Fatalf("got %q", log)
	}

	// Nothing works and a driver has taken the firmware's screen: the basic entry, once.
	works = map[string]bool{}
	log = nil
	efi := filepath.Join(root, "firmware/efi/efivars")
	os.MkdirAll(efi, 0o755)
	var entries []byte = []byte{6, 0, 0, 0}
	for _, u := range utf16.Encode([]rune("01-clinux.conf\x0002-basic-graphics.conf\x00")) {
		entries = append(entries, byte(u), byte(u>>8))
	}
	os.WriteFile(filepath.Join(efi, "LoaderEntries-"+loaderGUID), entries, 0o644)
	if got := basicEntry(); got != "02-basic-graphics.conf" {
		t.Fatalf("entry %q", got)
	}
	if err := oneShot("02-basic-graphics.conf"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(efi, "LoaderEntryOneShot-"+loaderGUID))
	if b[0] != 7 || !slices.Equal(utf16Strings(b[4:]), []string{"02-basic-graphics.conf"}) {
		t.Fatalf("one shot %v", b)
	}

	// Started in basic graphics: only the window, no driver.
	os.WriteFile(cmdline, []byte("archisobasedir=x nomodeset\n"), 0o644)
	log = nil
	loaded = "basic"
	works = map[string]bool{"basic": true}
	if code := start([]string{"display"}); code != 0 || !slices.Equal(log, []string{"show on basic"}) {
		t.Fatalf("basic: %d %q", code, log)
	}
	told, _ = os.ReadFile(filepath.Join(found, basicFile))
	if !strings.Contains(string(told), "blacklist nouveau") || !strings.Contains(string(told), "blacklist nvidia_drm") {
		t.Fatalf("basic graphics told %q", told)
	}
	works = map[string]bool{}
	if code := start([]string{"display"}); code != 1 {
		t.Fatal("basic graphics failing must leave it to the text installer")
	}
}
