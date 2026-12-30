// clinux-install-graphics starts the installer window on the graphics driver that
// works on this machine. On the installer image no graphics driver loads by itself:
// the screen the firmware set up stays until a driver is chosen. It tries the best one
// for the card first (NVIDIA's own on GeForce 16 / RTX 20 and later), then the others
// that fit it, and a driver counts only when the window has painted a screen and is
// still up a while later. When none does, the machine starts again into the image's
// basic graphics entry, where the installer is painted by the processor on the
// firmware's screen. Only when that fails too does it give up, and the image starts the
// installer in text.
//
// Usage: clinux-install-graphics -- DISPLAY [ARGUMENTS...]
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

const (
	displayClass = "0x03"
	// painted is what the display logs when it shows a screen.
	painted = ", painted by the "
	// up is how long the window must stay after painting; ready how long a driver has
	// to show a screen, and to paint it.
	up, ready = 20 * time.Second, 30 * time.Second
	logFile   = "/tmp/clinux-install.log"
	// systemd-boot's variables.
	loaderGUID = "4a67b082-0a4c-41cf-b6c7-440b29bb8c4f"
)

// Where the machine is described; tests change them.
var (
	sys               = "/sys"
	cmdline           = "/proc/cmdline"
	out     io.Writer = os.Stdout
)

func main() {
	args := os.Args[1:]
	if len(args) < 2 || args[0] != "--" {
		fmt.Fprintln(os.Stderr, "Usage: clinux-install-graphics -- DISPLAY [ARGUMENTS...]")
		os.Exit(2)
	}
	log, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		out = io.MultiWriter(os.Stdout, log)
	}
	os.Exit(start(args[1:]))
}

// start tries the drivers in turn and returns the window's exit code, or 1 when none
// works. When it had to fall back, the installed system is told, so that it starts on
// what worked here and not on what did not.
func start(display []string) int {
	if basicBoot() {
		say("Basic graphics: the installer is painted by the processor on the firmware's screen.")
		if wait, ok := show(display); ok {
			keep(basicFile, "basic graphics", modulesOf(choices(cards())))
			return wait()
		}
		say("The installer window does not work in basic graphics either.")
		return 1
	}
	var failed []string
	for _, d := range choices(cards()) {
		say("Trying the graphics driver %s.", d.module)
		if err := d.load(); err != nil {
			say("%s does not load: %v", d.module, err)
		} else if err := d.wait(); err != nil {
			say("%s: %v", d.module, err)
		} else if wait, shown := show(display); shown {
			if len(failed) > 0 {
				keep(driverFile, d.module, failed)
			}
			return wait()
		} else {
			say("The installer window does not work on %s.", d.module)
		}
		failed = append(failed, d.modules()...)
		d.unload()
	}
	// The firmware's screen, if no driver has taken it.
	if firmwareScreen() {
		say("Trying basic graphics, painted by the processor on the firmware's screen.")
		if wait, ok := show(display); ok {
			keep(basicFile, "basic graphics", failed)
			return wait()
		}
	} else if entry := basicEntry(); entry != "" {
		say("No graphics driver works here; starting again in basic graphics.")
		if err := oneShot(entry); err == nil {
			time.Sleep(3 * time.Second)
			if exec.Command("systemctl", "reboot").Run() == nil {
				select {}
			}
		} else {
			say("basic graphics: %v", err)
		}
	}
	return 1
}

// Files the installed system gets in /etc (see system-install): what the installer
// found about the graphics card. basicFile is the one clinux-login writes itself when
// the login screen cannot start, so that one way out serves both.
var (
	found      = "/run/system-install/etc"
	basicFile  = "modprobe.d/clinux-basic-graphics.conf"
	driverFile = "modprobe.d/clinux-graphics.conf"
)

// keep tells the installed system to leave the drivers that did not work here.
func keep(file, worked string, failed []string) {
	if len(failed) == 0 {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# The installer found that %s works on this machine's graphics card, and these\n", worked)
	b.WriteString("# drivers do not: they are kept from loading. Delete this file and restart to try\n")
	b.WriteString("# them again.\n")
	for _, m := range failed {
		fmt.Fprintf(&b, "blacklist %s\ninstall %s /bin/false\n", m, m)
	}
	name := filepath.Join(found, file)
	err := os.MkdirAll(filepath.Dir(name), 0o755)
	if err == nil {
		err = os.WriteFile(name, []byte(b.String()), 0o644)
	}
	// NVIDIA's driver keeps nouveau from loading; when nouveau is what works, that goes.
	if err == nil && worked == "nouveau" {
		err = os.WriteFile(filepath.Join(found, "modprobe.d/nvidia-utils.conf"),
			[]byte("# The installer found that nouveau works here and NVIDIA's driver does not.\n"), 0o644)
	}
	if err != nil {
		say("telling the system what works here: %v", err)
		return
	}
	say("The installed system will use %s, as here.", worked)
}

func modulesOf(ds []driver) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d.modules()...)
	}
	return out
}

func say(format string, a ...any) {
	fmt.Fprintf(out, "clinux-install-graphics: "+format+"\n", a...)
}

// card is a graphics card: its PCI folder, ids and the modules whose aliases match it
// or the devices on it.
type card struct {
	dir            string
	vendor, device uint64
	boot           bool
	modules        []string
}

func cards() []card {
	var found []card
	entries, _ := os.ReadDir(filepath.Join(sys, "bus/pci/devices"))
	for _, e := range entries {
		dir := filepath.Join(sys, "bus/pci/devices", e.Name())
		if !strings.HasPrefix(read(dir, "class"), displayClass) {
			continue
		}
		c := card{dir: dir, vendor: hex(read(dir, "vendor")), device: hex(read(dir, "device")), boot: read(dir, "boot_vga") == "1"}
		aliases, _ := filepath.Glob(filepath.Join(dir, "*/modalias"))
		for _, a := range append([]string{filepath.Join(dir, "modalias")}, aliases...) {
			if alias, err := os.ReadFile(a); err == nil {
				c.modules = append(c.modules, resolve(strings.TrimSpace(string(alias)))...)
			}
		}
		found = append(found, c)
	}
	// The card the firmware shows on first.
	slices.SortStableFunc(found, func(a, b card) int {
		switch {
		case a.boot && !b.boot:
			return -1
		case b.boot && !a.boot:
			return 1
		}
		return 0
	})
	return found
}

// resolve lists the modules an alias matches; the image keeps graphics drivers from
// loading by themselves, which does not hide them here.
var resolve = func(alias string) []string {
	b, _ := exec.Command("modprobe", "-R", alias).Output()
	return strings.Fields(string(b))
}

// graphicsDriver says whether a module drives screens: one of the kernel's graphics
// drivers (drivers/gpu), or NVIDIA's own.
var graphicsDriver = func(module string) bool {
	if strings.HasPrefix(module, "nvidia") {
		return true
	}
	b, err := exec.Command("modinfo", "-n", module).Output()
	return err == nil && strings.Contains(string(b), "/drivers/gpu/")
}

// driver is one way to drive a card.
type driver struct {
	module string
	card   string
}

const nvidia, turing = 0x10de, 0x1e00

// choices puts the drivers in the order to try: for each card, the best for it first.
// NVIDIA's own driver (nvidia-open) only drives GeForce 16 / RTX 20 and later, and does
// that better than nouveau, which drives the older ones.
func choices(cs []card) []driver {
	var list []driver
	seen := map[string]bool{}
	add := func(module, dir string) {
		if !seen[module] {
			seen[module] = true
			list = append(list, driver{module, dir})
		}
	}
	for _, c := range cs {
		var mods []string
		for _, m := range c.modules {
			if graphicsDriver(m) {
				mods = append(mods, m)
			}
		}
		if c.vendor == nvidia {
			own := slices.ContainsFunc(mods, func(m string) bool { return strings.HasPrefix(m, "nvidia") })
			mods = slices.DeleteFunc(mods, func(m string) bool { return strings.HasPrefix(m, "nvidia") })
			if own && c.device >= turing {
				mods = append([]string{"nvidia_drm"}, mods...)
			}
		}
		for _, m := range mods {
			add(m, c.dir)
		}
	}
	return list
}

var modprobe = func(args ...string) error {
	b, err := exec.Command("modprobe", args...).CombinedOutput()
	if err != nil && len(b) > 0 {
		return errors.New(strings.TrimSpace(string(b)))
	}
	return err
}

func (d driver) load() error {
	if d.module == "nvidia_drm" {
		return modprobe("nvidia_drm", "modeset=1", "fbdev=1")
	}
	return modprobe(d.module)
}

// modules are the driver's modules, those it needs first last.
func (d driver) modules() []string {
	if d.module == "nvidia_drm" {
		return []string{"nvidia_drm", "nvidia_modeset", "nvidia_uvm", "nvidia"}
	}
	return []string{d.module}
}

func (d driver) unload() {
	if err := modprobe(append([]string{"-r"}, d.modules()...)...); err != nil {
		say("unloading %s: %v", d.module, err)
	}
}

// wait waits for the card to have a screen with a monitor on it.
func (d driver) wait() error {
	end := time.Now().Add(ready)
	for {
		switch screens(d.card) {
		case connected:
			return nil
		case noMonitor:
			if time.Now().After(end) {
				return errors.New("no monitor is connected to it")
			}
		default:
			if time.Now().After(end) {
				return errors.New("it shows no screen")
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
}

const (
	none = iota
	noMonitor
	connected
)

// screens says whether a card has screens, and whether a monitor is on one.
func screens(cardDir string) int {
	state := none
	links, _ := filepath.Glob(filepath.Join(sys, "class/drm/card[0-9]*"))
	for _, l := range links {
		name := filepath.Base(l)
		if strings.Contains(name, "-") {
			continue
		}
		dev, err := filepath.EvalSymlinks(filepath.Join(l, "device"))
		own, err2 := filepath.EvalSymlinks(cardDir)
		if err != nil || err2 != nil || (dev != own && !strings.HasPrefix(dev, own+"/")) {
			continue
		}
		state = max(state, noMonitor)
		outputs, _ := filepath.Glob(filepath.Join(sys, "class/drm", name+"-*/status"))
		for _, o := range outputs {
			if s, _ := os.ReadFile(o); strings.TrimSpace(string(s)) == "connected" {
				return connected
			}
		}
	}
	return state
}

// firmwareScreen says whether the firmware's screen is still there: no driver has
// taken it over.
func firmwareScreen() bool {
	links, _ := filepath.Glob(filepath.Join(sys, "class/drm/card[0-9]*/device/driver"))
	for _, l := range links {
		if t, err := os.Readlink(l); err == nil && filepath.Base(t) == "simple-framebuffer" {
			return true
		}
	}
	return false
}

// basicBoot says whether the machine started in basic graphics.
func basicBoot() bool {
	b, _ := os.ReadFile(cmdline)
	return slices.Contains(strings.Fields(string(b)), "nomodeset")
}

// show runs the installer window and says whether it works: it painted a screen and
// stayed. When it does, wait waits for it to end and gives its exit code.
var show = func(display []string) (wait func() int, ok bool) {
	cmd := exec.Command(display[0], display[1:]...)
	r, w, err := os.Pipe()
	if err != nil {
		return nil, false
	}
	cmd.Stdout, cmd.Stderr = w, w
	if err = cmd.Start(); err != nil {
		w.Close()
		r.Close()
		say("%v", err)
		return nil, false
	}
	w.Close()
	paintedAt := make(chan struct{})
	var once sync.Once
	go func() {
		lines := bufio.NewScanner(r)
		for lines.Scan() {
			fmt.Fprintln(logOnly(), lines.Text())
			if strings.Contains(lines.Text(), painted) {
				once.Do(func() { close(paintedAt) })
			}
		}
		r.Close()
	}()
	ended := make(chan int, 1)
	go func() {
		cmd.Wait()
		ended <- cmd.ProcessState.ExitCode()
	}()
	select {
	case <-paintedAt:
	case <-ended:
		return nil, false
	case <-time.After(ready):
		say("the window painted nothing")
		cmd.Process.Kill()
		<-ended
		return nil, false
	}
	select {
	case <-ended:
		return nil, false
	case <-time.After(up):
	}
	return func() int { return <-ended }, true
}

// logOnly is the log alone: the window's messages do not belong on the console.
func logOnly() io.Writer {
	if f, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		return closer{f}
	}
	return io.Discard
}

type closer struct{ f *os.File }

func (c closer) Write(p []byte) (int, error) { n, err := c.f.Write(p); c.f.Close(); return n, err }

// basicEntry is the boot menu's basic graphics entry, when systemd-boot started the
// machine and has one.
func basicEntry() string {
	b, err := os.ReadFile(filepath.Join(sys, "firmware/efi/efivars", "LoaderEntries-"+loaderGUID))
	if err != nil || len(b) < 4 {
		return ""
	}
	for _, id := range utf16Strings(b[4:]) {
		if strings.Contains(id, "basic-graphics") {
			return id
		}
	}
	return ""
}

// oneShot has systemd-boot start an entry once, at the next start.
func oneShot(entry string) error {
	data := []byte{7, 0, 0, 0} // non-volatile, boot and runtime access
	for _, u := range utf16.Encode([]rune(entry + "\x00")) {
		data = append(data, byte(u), byte(u>>8))
	}
	name := filepath.Join(sys, "firmware/efi/efivars", "LoaderEntryOneShot-"+loaderGUID)
	if _, err := os.Stat(name); err == nil {
		exec.Command("chattr", "-i", name).Run()
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// utf16Strings splits NUL-ended UTF-16LE strings.
func utf16Strings(b []byte) []string {
	var out []string
	var cur []uint16
	for i := 0; i+1 < len(b); i += 2 {
		u := uint16(b[i]) | uint16(b[i+1])<<8
		if u == 0 {
			if len(cur) > 0 {
				out = append(out, string(utf16.Decode(cur)))
			}
			cur = nil
			continue
		}
		cur = append(cur, u)
	}
	if len(cur) > 0 {
		out = append(out, string(utf16.Decode(cur)))
	}
	return out
}

func read(dir, name string) string {
	b, _ := os.ReadFile(filepath.Join(dir, name))
	return strings.TrimSpace(string(b))
}

func hex(s string) uint64 {
	v, _ := strconv.ParseUint(strings.TrimPrefix(s, "0x"), 16, 32)
	return v
}
