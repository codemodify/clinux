package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A login screen that cannot start is most often a graphics card its driver cannot
// drive yet. Tried again and again, it takes the screen and the keyboard each time, and
// the text consoles cannot be used either. After a few quick ends in a row, clinux-login
// stops trying, gives the screen back to a text console, and turns on basic graphics for
// the next start: the card's own drivers are kept from loading, and the desktop is shown
// as the machine's firmware set the screen up, painted by the processor.
const (
	quickEnd     = 20 * time.Second // a login screen that ends sooner has failed
	tries        = 3                // quick ends in a row before giving up
	textConsole  = 1                // where the screen goes back to
	basicFile    = "/etc/modprobe.d/clinux-basic-graphics.conf"
	messageFile  = "/run/issue.d/50-clinux-login.issue"
	sysfs        = "/sys"
	displayClass = "0x03"
)

// failures counts the login screen's quick ends in a row.
type failures struct{ n int }

// ended counts how a login screen ended, and says when it is time to give up.
func (f *failures) ended(lasted time.Duration, chose bool, err error) bool {
	if err == nil && (chose || lasted >= quickEnd) {
		f.n = 0
		return false
	}
	f.n++
	return f.n >= tries
}

// giveUp hands the screen back to a text console, says why there and in the log, and
// waits until the service is stopped or restarted.
func giveUp() {
	message := basicGraphics(sysfs, basicFile, time.Now())
	log.Print("clinux-login: ", strings.ReplaceAll(message, "\n", " "))
	if err := activate(textConsole); err != nil {
		log.Printf("clinux-login: console %d: %v", textConsole, err)
	}
	// Shown above the login prompt of every text console from now on, and once now.
	text := "\n" + message + "\n\n"
	if err := os.MkdirAll(filepath.Dir(messageFile), 0o755); err == nil {
		os.WriteFile(messageFile, []byte(text), 0o644)
	}
	if tty, err := os.OpenFile(fmt.Sprintf("/dev/tty%d", textConsole), os.O_WRONLY, 0); err == nil {
		tty.WriteString(strings.ReplaceAll(text, "\n", "\r\n"))
		tty.Close()
	}
	select {}
}

// basicGraphics turns basic graphics on, unless they already are, and says what
// happened, for people to read.
func basicGraphics(sys, file string, now time.Time) string {
	const details = "What happened: journalctl -b -u clinux-login"
	if _, err := os.Stat(file); err == nil {
		return "The desktop could not start, even with basic graphics.\n" + details +
			"\nTo try the graphics card's own driver again: sudo rm " + file + ", then restart."
	}
	modules := displayModules(sys)
	if len(modules) == 0 {
		return "The desktop could not start.\n" + details
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Basic graphics, turned on by clinux-login on %s: the login screen\n", now.Format("2 Jan 2006 15:04"))
	fmt.Fprintf(&b, "# could not start %d times in a row with these drivers of the graphics card.\n", tries)
	b.WriteString("# The screen is then shown as the machine's firmware set it up, painted by the\n")
	b.WriteString("# processor. Delete this file and restart to try the card's drivers again.\n")
	for _, m := range modules {
		fmt.Fprintf(&b, "blacklist %s\ninstall %s /bin/false\n", m, m)
	}
	if err := writeFile(file, b.String()); err != nil {
		return fmt.Sprintf("The desktop could not start with this machine's graphics card (%s), and basic graphics could not be turned on: %v.\n%s",
			strings.Join(modules, ", "), err, details)
	}
	return fmt.Sprintf("The desktop could not start with this machine's graphics card (%s).\n"+
		"Basic graphics are on from the next start: restart the machine (sudo reboot).\n%s\n"+
		"To try the card's own driver again later: sudo rm %s, then restart.", strings.Join(modules, ", "), details, file)
}

// displayModules names the kernel modules that drive the machine's screens: the one
// behind each graphics device the kernel shows (/sys/class/drm), and, for each graphics
// card on the PCI bus, the one it is bound to and those that would be loaded for it, as
// a driver that failed leaves its card unbound. Only graphics drivers count: a card may
// be bound to a bus's own driver (virtio_pci in a virtual machine), which the rest of
// the machine needs.
func displayModules(sys string) []string {
	var out []string
	cards, _ := filepath.Glob(filepath.Join(sys, "class/drm/card*/device/driver/module"))
	for _, link := range cards {
		if m, err := os.Readlink(link); err == nil {
			out = append(out, filepath.Base(m))
		}
	}
	entries, _ := os.ReadDir(filepath.Join(sys, "bus/pci/devices"))
	for _, e := range entries {
		dir := filepath.Join(sys, "bus/pci/devices", e.Name())
		class, _ := os.ReadFile(filepath.Join(dir, "class"))
		if !strings.HasPrefix(strings.TrimSpace(string(class)), displayClass) {
			continue
		}
		var found []string
		if m, err := os.Readlink(filepath.Join(dir, "driver/module")); err == nil {
			found = append(found, filepath.Base(m))
		}
		if alias, err := os.ReadFile(filepath.Join(dir, "modalias")); err == nil {
			more, _ := exec.Command("modprobe", "-R", strings.TrimSpace(string(alias))).Output()
			found = append(found, strings.Fields(string(more))...)
		}
		out = append(out, slices.DeleteFunc(found, func(m string) bool { return !graphicsDriver(m) })...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// graphicsDriver says whether a module drives screens: it is built on the kernel's
// graphics layer, or it is NVIDIA's own, whose core module is not.
var graphicsDriver = func(module string) bool {
	if strings.HasPrefix(module, "nvidia") {
		return true
	}
	out, err := exec.Command("modinfo", "-F", "depends", module).Output()
	return err == nil && slices.ContainsFunc(strings.Split(strings.TrimSpace(string(out)), ","), func(d string) bool {
		return d == "drm" || strings.HasPrefix(d, "drm_")
	})
}

// writeFile replaces a file whole: a power cut leaves the old one or the new one.
func writeFile(name, text string) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), ".clinux-login-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.WriteString(text); err == nil {
		err = f.Sync()
	}
	if err2 := f.Close(); err == nil {
		err = err2
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(f.Name(), name)
	}
	return err
}
