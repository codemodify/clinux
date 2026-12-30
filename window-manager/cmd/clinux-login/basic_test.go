package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFailures(t *testing.T) {
	var f failures
	quick, slow, broke := time.Second, time.Minute, errors.New("no")
	for i, step := range []struct {
		lasted time.Duration
		chose  bool
		err    error
		stop   bool
	}{
		{quick, false, nil, false}, {quick, false, broke, false}, {slow, false, nil, false}, // a long one starts the count again
		{quick, false, nil, false}, {quick, true, nil, false}, // so does a login
		{quick, false, nil, false}, {slow, false, broke, false}, {quick, false, nil, true},
	} {
		if got := f.ended(step.lasted, step.chose, step.err); got != step.stop {
			t.Fatalf("step %d: %v", i, got)
		}
	}
}

func TestBasicGraphics(t *testing.T) {
	graphicsDriver = func(m string) bool { return m == "nouveau" || m == "virtio_gpu" || strings.HasPrefix(m, "nvidia") }
	sys := t.TempDir()
	pci := filepath.Join(sys, "bus/pci/devices")
	card := filepath.Join(pci, "0000:01:00.0")   // NVIDIA's card, bound to nouveau
	virtio := filepath.Join(pci, "0000:00:01.0") // a virtual machine's card, bound to the bus's driver
	other := filepath.Join(pci, "0000:00:14.0")  // not graphics
	for dir, class := range map[string]string{card: "0x030000\n", virtio: "0x030000\n", other: "0x0c0330\n"} {
		os.MkdirAll(filepath.Join(dir, "driver"), 0o755)
		os.WriteFile(filepath.Join(dir, "class"), []byte(class), 0o644)
	}
	os.Symlink("../../../../module/nouveau", filepath.Join(card, "driver/module"))
	os.Symlink("../../../../module/virtio_pci", filepath.Join(virtio, "driver/module"))
	os.Symlink("../../../../module/xhci_pci", filepath.Join(other, "driver/module"))
	drm := filepath.Join(sys, "class/drm/card1/device/driver")
	os.MkdirAll(drm, 0o755)
	os.Symlink("../../../../module/virtio_gpu", filepath.Join(drm, "module"))
	file := filepath.Join(t.TempDir(), "modprobe.d/clinux-basic-graphics.conf")
	msg := basicGraphics(sys, file, time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC))
	if !strings.Contains(msg, "(nouveau, virtio_gpu)") || !strings.Contains(msg, "restart") {
		t.Fatal(msg)
	}
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), "blacklist nouveau\ninstall nouveau /bin/false\nblacklist virtio_gpu\n") || strings.Contains(string(b), "xhci") || strings.Contains(string(b), "virtio_pci") {
		t.Fatal(string(b), err)
	}
	if msg = basicGraphics(sys, file, time.Now()); !strings.Contains(msg, "even with basic graphics") {
		t.Fatal(msg)
	}
	if msg = basicGraphics(t.TempDir(), filepath.Join(t.TempDir(), "x.conf"), time.Now()); msg != "The desktop could not start.\nWhat happened: journalctl -b -u clinux-login" {
		t.Fatal(msg)
	}
}
