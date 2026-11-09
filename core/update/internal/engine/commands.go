package engine

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func command(ctx context.Context, name string, args ...string) error {
	c := exec.CommandContext(ctx, name, args...)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s failed: %w", name, err)
	}
	return nil
}
func output(name string, args ...string) (string, error) {
	b, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(b)))
	}
	return strings.TrimSpace(string(b)), nil
}
func run(name string, args ...string) error { return command(context.Background(), name, args...) }
func exists(p string) bool                  { _, err := os.Stat(p); return err == nil }
func copyTree(src, dst string) error {
	if err := os.MkdirAll(dst, 0755); err != nil {
		return err
	}
	return run("rsync", "-aHAX", "--numeric-ids", src+"/", dst+"/")
}
func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	return run("cp", "--reflink=auto", "--preserve=all", "--no-dereference", "--", src, dst)
}
func rootOnly() error {
	if os.Geteuid() != 0 {
		return errors.New("run this command as root (sudo coda-update)")
	}
	return nil
}
func cmdline() map[string]string {
	b, _ := os.ReadFile("/proc/cmdline")
	m := map[string]string{}
	for _, arg := range strings.Fields(string(b)) {
		k, v, ok := strings.Cut(arg, "=")
		if ok {
			m[k] = v
		}
	}
	return m
}

func Main(args []string) error {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "help" || args[0] == "-h") {
		fmt.Println("Usage: coda-update [status] [--yes]\n\nBuild one complete system from current signed Arch packages, verify the inactive slot in local QEMU, and schedule it for your next reboot.\nThe running system and sandbox applications are not modified.")
		return nil
	}
	if len(args) > 0 && strings.HasPrefix(args[0], "internal-") {
		intent := args[0]
		args = args[1:]
		if err := rootOnly(); err != nil {
			return err
		}
		switch intent {
		case "internal-init":
			fs := flag.NewFlagSet(intent, flag.ContinueOnError)
			root := fs.String("root", "", "installation root")
			disk := fs.String("disk", "", "installation disk")
			slot := fs.String("slot", "a", "initial slot")
			if err := fs.Parse(args); err != nil {
				return err
			}
			return initialize(*root, *disk, *slot)
		case "internal-install":
			return install(args)
		case "internal-health":
			return health()
		case "internal-verify":
			return guestVerify()
		case "internal-watchdog":
			return watchdog()
		default:
			return errors.New("unknown internal command")
		}
	}
	intent := "system"
	for _, arg := range args {
		switch arg {
		case "--yes":
			assumeYes = true
		case "status":
			if intent != "system" {
				return errors.New("status may be specified only once")
			}
			intent = "status"
		case "core", "desktop":
			return fmt.Errorf("%s is no longer a separate update target; run coda-update for the complete system", arg)
		default:
			return errors.New("expected status or --yes")
		}
	}
	if intent == "status" && assumeYes {
		return errors.New("--yes is only valid when preparing an update")
	}
	s := Store{Metadata}
	st, err := s.state()
	if err != nil {
		return err
	}
	if intent == "status" {
		return status(s, st)
	}
	if err := rootOnly(); err != nil {
		return err
	}
	lock, err := s.lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	st, err = s.state()
	if err != nil {
		return err
	}
	if err = reconcileBoot(s, &st); err != nil {
		return err
	}
	return update(s, st, intent)
}

func status(s Store, st State) error {
	fmt.Println("Coda system updates")
	for _, r := range []struct{ label, id string }{{"Running", cmdline()["coda.deployment"]}, {"Confirmed", st.Confirmed}, {"Next boot", st.Pending}, {"Fallback", st.Fallback}} {
		if r.id == "" {
			continue
		}
		d, err := s.deployment(r.id)
		if err != nil {
			return err
		}
		fmt.Printf("  %s: system %s (slot %s, kernel %s)\n", r.label, d.Core, d.Slot, d.Kernel)
	}
	if st.Operation != nil {
		fmt.Printf("  Operation: %s — %s\n", st.Operation.Intent, st.Operation.Phase)
		if st.Operation.Error != "" {
			fmt.Println("  Last error:", st.Operation.Error)
		}
	}
	if st.Pending != "" {
		fmt.Println("  Ready for your next reboot; successful boot health checks confirm it automatically.")
	}
	return nil
}

func running(s Store) (Deployment, error) {
	id := cmdline()["coda.deployment"]
	if id == "" {
		return Deployment{}, errors.New("not booted from a generation installation; legacy mutation is unsupported")
	}
	d, err := s.deployment(id)
	if err != nil {
		return d, err
	}
	b, err := os.ReadFile("/usr/lib/coda/core-id")
	if err != nil || strings.TrimSpace(string(b)) != d.Core {
		return d, errors.New("running immutable core identity does not match deployment")
	}
	actual, err := output("findmnt", "-n", "-o", "PARTUUID", "/")
	if err != nil {
		return d, err
	}
	if !strings.EqualFold(actual, d.PartUUID) {
		return d, errors.New("running root partition differs from deployment")
	}
	opts, err := output("findmnt", "-n", "-o", "OPTIONS", "/")
	if err != nil {
		return d, err
	}
	if !strings.Contains(","+opts+",", ",ro,") {
		return d, errors.New("running core is writable; reliable verification requires an immutable root")
	}
	return d, nil
}

var assumeYes bool

func reviewPlan(before, after Deployment) bool {
	fmt.Println("Proposed system update:")
	for _, name := range sortedKeys(after.Packages) {
		if before.Packages[name] != after.Packages[name] {
			fmt.Printf("  %s: %s -> %s\n", name, before.Packages[name], after.Packages[name])
		}
	}
	for _, name := range sortedKeys(before.Packages) {
		if _, ok := after.Packages[name]; !ok {
			fmt.Println("  Remove", name)
		}
	}
	fmt.Printf("  Complete system %s; activate at your next reboot after QEMU verification.\n", after.Core)
	if assumeYes {
		return true
	}
	fmt.Print("Prepare this update? [y/N] ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	return err == nil && (strings.EqualFold(strings.TrimSpace(line), "y") || strings.EqualFold(strings.TrimSpace(line), "yes"))
}

func phase(s Store, st *State, name string) error {
	st.Operation.Phase = name
	fmt.Println("coda-update:", name)
	return s.save(*st)
}

func update(s Store, st State, intent string) (result error) {
	i, err := s.installation()
	if err != nil {
		return err
	}
	r, err := running(s)
	if err != nil {
		return err
	}
	if !r.PhysicalHealthy {
		return errors.New("initial boot health has not passed; inspect coda-update-health.service before updating")
	}
	if err = checkBootSelection(st); err != nil {
		return err
	}
	if st.Operation != nil && st.Operation.Phase == "publishing" {
		return errors.New("interrupted boot publication requires reconciliation before another update")
	}
	// The exclusive updater lock proves no prior constructor is still running.
	// Publication has its own journal; abandoned pre-publication work is failed
	// before artifact cleanup so it cannot remain protected as a live transaction.
	if st.Operation != nil {
		switch st.Operation.Phase {
		case "preparing", "writing inactive core", "verifying in local QEMU":
			st.Operation.Phase = "failed"
			st.Operation.Error = "Previous construction was interrupted before publication; boot selections retained."
			if err = s.save(st); err != nil {
				return err
			}
		}
	}
	if err = cleanupObsoleteArtifacts(s, st, r.ID); err != nil {
		return err
	}
	selected := r
	if st.Pending != "" {
		selected, err = s.deployment(st.Pending)
		if err != nil {
			return err
		}
	}
	if st.Pending == r.ID {
		return errors.New("this deployment is awaiting physical health assessment; previous configuration remains protected")
	}
	slot, err := s.coreTarget(st, r)
	if err != nil {
		return err
	}
	if err = checkTools(); err != nil {
		return err
	}
	if err = requireSpace(Data, 4<<30, 100000, "update construction and verification"); err != nil {
		return err
	}
	op := Operation{ID: newID(), Intent: intent, Phase: "preparing", Started: time.Now().UTC()}
	st.Operation = &op
	if err = s.save(st); err != nil {
		return err
	}
	defer func() {
		if result != nil {
			st.Operation.Error = result.Error()
			if st.Operation.Phase != "publishing" {
				st.Operation.Phase = "failed"
			}
			_ = s.save(st)
		}
	}()
	work := filepath.Join(s.Root, "operations", op.ID)
	if err = os.MkdirAll(work, 0700); err != nil {
		return err
	}
	if err = recordOperationWorkspace(work, op); err != nil {
		return err
	}
	d := Deployment{Schema: Schema, ID: op.ID, Core: op.ID, Slot: slot, PartUUID: i.Slots[slot], Packages: selected.Packages, BootHashes: selected.BootHashes, Created: time.Now().UTC()}
	d.State = op.ID
	if err = prepareCore(s, &st, i, &d, selected, work, intent); err != nil {
		return err
	}
	if err = phase(s, &st, "verifying in local QEMU"); err != nil {
		return err
	}
	if err = verifyVM(s, i, &d, work); err != nil {
		return err
	}
	d.Verified = true
	if err = s.put(d); err != nil {
		return err
	}
	if err = phase(s, &st, "publishing"); err != nil {
		return err
	}
	if err = publishTrial(s, i, d); err != nil {
		return err
	}
	st.Pending = d.ID
	st.Fallback = st.Confirmed
	st.Operation.Phase = "scheduled"
	if err = s.save(st); err != nil {
		return err
	}
	fmt.Println("Update verified. Reboot when ready; your previous system remains the fallback.")
	return nil
}

func checkBootSelection(st State) error {
	observation, err := observeBoot()
	if err != nil {
		return err
	}
	if observation.OneShot != "" && observation.OneShot != entryID(st.Pending) {
		return errors.New("another boot is selected outside Coda; refusing to replace a core or change the boot selection")
	}
	if err = checkDefaultSelection(entryID(st.Confirmed)); err != nil {
		return fmt.Errorf("cannot establish the protected default boot selection: %w", err)
	}
	return nil
}

func checkTools() error {
	for _, n := range []string{"pacman", "bwrap", "unshare", "setpriv", "rsync", "mkfs.ext4", "mkfs.fat", "sgdisk", "qemu-system-x86_64", "bootctl", "bsdtar"} {
		if _, err := exec.LookPath(n); err != nil {
			return fmt.Errorf("required updater tool %s is missing", n)
		}
	}
	if !exists("/dev/kvm") {
		return errors.New("local verification requires working KVM virtualization; activation is unchanged")
	}
	return nil
}
