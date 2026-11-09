package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func buildBoot(root, esp string, d *Deployment) error {
	paths, err := filepath.Glob(filepath.Join(root, "usr/lib/modules/*/vmlinuz"))
	if err != nil {
		return err
	}
	if len(paths) != 1 {
		return fmt.Errorf("expected exactly one candidate kernel, found %d", len(paths))
	}
	d.Kernel = filepath.Base(filepath.Dir(paths[0]))
	if err = idOK(d.Kernel); err != nil {
		return err
	}
	inside := filepath.Join(root, "boot/coda", d.Core)
	if err = os.MkdirAll(inside, 0755); err != nil {
		return err
	}
	if err = copyFile(paths[0], filepath.Join(inside, "vmlinuz-linux")); err != nil {
		return err
	}
	if err = sandbox(root, "/usr/bin/depmod", "-a", d.Kernel); err != nil {
		return err
	}
	if err = sandbox(root, "/usr/bin/mkinitcpio", "-k", d.Kernel, "-g", "/boot/coda/"+d.Core+"/initramfs-linux.img"); err != nil {
		return err
	}
	dst := filepath.Join(esp, "coda", d.Core)
	if filepath.Clean(dst) != filepath.Clean(inside) {
		if err = copyTree(inside, dst); err != nil {
			return err
		}
	}
	d.BootHashes = map[string]string{}
	for _, name := range []string{"vmlinuz-linux", "initramfs-linux.img"} {
		h, err := hashFile(filepath.Join(dst, name))
		if err != nil {
			return err
		}
		d.BootHashes[name] = h
	}
	return nil
}

func entryText(d Deployment) string {
	return fmt.Sprintf("title CodaLinux %s\nlinux /coda/%s/vmlinuz-linux\ninitrd /coda/%s/initramfs-linux.img\noptions root=PARTUUID=%s ro rootfstype=ext4 panic=30 coda.deployment=%s coda.core=%s coda.state=%s console=tty0 console=ttyS0,115200\n", d.ID, d.Core, d.Core, d.PartUUID, d.ID, d.Core, d.StateOrCore())
}
func writeBootEntry(esp string, d Deployment) error {
	return durableWrite(filepath.Join(esp, "loader/entries", "coda-"+d.ID+".conf"), []byte(entryText(d)), 0644)
}

func publishTrial(s Store, i Installation, d Deployment) error {
	if !d.Verified {
		return errors.New("refusing activation without successful local verification")
	}
	dev, err := resolvePartition(i, d.PartUUID)
	if err != nil {
		return err
	}
	if d.CoreHash == "" {
		return errors.New("verified core content hash is missing")
	}
	coreHash, err := hashFile(dev)
	if err != nil {
		return err
	}
	if coreHash != d.CoreHash {
		return errors.New("core content changed after verification")
	}
	if _, err := resolvePartition(i, i.ESP); err != nil {
		return err
	}
	actual, err := output("findmnt", "-n", "-o", "PARTUUID", "/boot")
	if err != nil {
		return err
	}
	if !strings.EqualFold(actual, i.ESP) {
		return errors.New("mounted ESP differs from installation identity")
	}
	if len(d.BootHashes) != 2 || d.BootHashes["vmlinuz-linux"] == "" || d.BootHashes["initramfs-linux.img"] == "" {
		return errors.New("incomplete verified boot artifact manifest")
	}
	bootSource := filepath.Join(s.Root, "operations", d.ID, "boot/coda", d.Core)
	if exists(bootSource) {
		if err = bootPublicationSpace(bootSource); err != nil {
			return err
		}
	} else if err = requireSpace("/boot", 64<<10, 2, "system boot selection"); err != nil {
		return err
	}
	for name, want := range d.BootHashes {
		p := filepath.Join("/boot/coda", d.Core, name)
		src := filepath.Join(s.Root, "operations", d.ID, "boot/coda", d.Core, name)
		if !exists(src) {
			src = p
		}
		got, err := hashFile(src)
		if err != nil {
			return err
		}
		if got != want {
			return errors.New("boot artifact changed after verification")
		}
		if src != p {
			if err = copyFile(src, p); err != nil {
				return err
			}
		}
	}
	if err = run("sync", "-f", "/boot"); err != nil {
		return err
	}
	st, err := s.state()
	if err != nil {
		return err
	}
	trialEntry := strings.TrimSuffix(entryText(d), "\n") + " coda.trial=1 coda.fallback=" + st.Confirmed + "\n"
	if err = durableWrite(filepath.Join("/boot/loader/entries", entryID(d.ID)), []byte(trialEntry), 0644); err != nil {
		return err
	}
	if err = run("sync", "-f", "/boot"); err != nil {
		return err
	}
	o, err := observeBoot()
	if err != nil {
		return err
	}
	if o.OneShot != "" && o.OneShot != entryID(st.Pending) {
		return errors.New("another boot is selected outside Coda; previous selection retained")
	}
	j := bootJournal{Kind: "publishing", Target: d.ID, Confirmed: st.Confirmed, PreviousPending: st.Pending, PreviousFallback: st.Fallback, BootID: o.BootID}
	if err = writeJSON(journalPath(s), j); err != nil {
		return err
	}
	if err = writeJSON(trialPath(s), trialRecord{d.ID, o.BootID}); err != nil {
		return err
	}
	// Default always remains confirmed until real-machine health succeeds.
	if err = (firmwareSelection{}).setDefault(st.Confirmed); err != nil {
		return err
	}
	if err = (firmwareSelection{}).setOneShot(d.ID); err != nil {
		return err
	}
	st.Pending, st.Fallback = d.ID, st.Confirmed
	setOperationResult(&st, "scheduled", "")
	if err = s.save(st); err != nil {
		return err
	}
	return removeDurable(journalPath(s))
}

func healthChecks(s Store) (Deployment, error) {
	d, err := running(s)
	if err != nil {
		return d, err
	}
	k, err := output("uname", "-r")
	if err != nil {
		return d, err
	}
	if k != d.Kernel {
		return d, fmt.Errorf("running kernel %s differs from tested kernel %s", k, d.Kernel)
	}
	for _, unit := range []string{"systemd-networkd.service", "systemd-resolved.service", "iwd.service", "getty@tty2.service", "system-config-apply.service"} {
		if _, err = output("systemctl", "is-active", "--quiet", unit); err != nil {
			return d, fmt.Errorf("required service %s is unhealthy", unit)
		}
	}
	pkgs, err := packageInventory("/")
	if err != nil {
		return d, err
	}
	for name, version := range d.Packages {
		if pkgs[name] != version {
			return d, fmt.Errorf("candidate package database mismatch: %s", name)
		}
	}
	for _, p := range []string{"/etc", "/var", "/home", "/srv"} {
		f, err := os.CreateTemp(p, ".coda-health-")
		if err != nil {
			return d, fmt.Errorf("required writable state %s: %w", p, err)
		}
		f.Close()
		os.Remove(f.Name())
		info, err := os.Stat(p)
		if err != nil {
			return d, err
		}
		owner, ok := info.Sys().(*syscall.Stat_t)
		if !info.IsDir() || !ok || owner.Uid != 0 || owner.Gid != 0 || info.Mode().Perm()&0022 != 0 {
			return d, fmt.Errorf("unsafe writable state directory %s", p)
		}
	}
	if _, err = output("/usr/bin/tmux", "-V"); err != nil {
		return d, errors.New("terminal administration baseline is incomplete")
	}
	if _, err = output("/usr/local/lib/codalinux/coda-sandbox", "--help"); err != nil {
		return d, errors.New("sandbox controller cannot start with the selected core libraries")
	}
	passwd, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return d, err
	}
	for _, line := range strings.Split(string(passwd), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) != 7 || !strings.HasPrefix(fields[5], "/home/") {
			continue
		}
		uid, parseErr := strconv.ParseUint(fields[2], 10, 32)
		if parseErr != nil {
			return d, parseErr
		}
		info, statErr := os.Stat(fields[5])
		if statErr != nil {
			return d, fmt.Errorf("account %s has no usable home: %w", fields[0], statErr)
		}
		owner, ok := info.Sys().(*syscall.Stat_t)
		if !info.IsDir() || !ok || uint64(owner.Uid) != uid {
			return d, fmt.Errorf("account %s home ownership is incorrect", fields[0])
		}
		if _, err = output("runuser", "-u", fields[0], "--", "/usr/bin/test", "-w", fields[5]); err != nil {
			return d, fmt.Errorf("account %s cannot write its home", fields[0])
		}
	}
	if _, err = output("systemctl", "is-active", "--quiet", "greetd.service"); err != nil {
		return d, errors.New("desktop greeter is unhealthy")
	}
	// A user need not log in to confirm a working greeter. The desktop and its
	// ABI smoke test are exercised in the isolated QEMU verification session.
	if err = desktopHealth(d, cmdline()["coda.verify"] != ""); err != nil {
		return d, err
	}
	return d, nil
}

func health() error {
	if cmdline()["coda.verify"] != "" {
		return nil
	}
	s := Store{Metadata}
	lock, err := s.lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	st, err := s.state()
	if err != nil {
		return err
	}
	if err = reconcileBoot(s, &st); err != nil {
		return err
	}
	var d Deployment
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		d, err = healthChecks(s)
		if err == nil {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		if st.Pending == cmdline()["coda.deployment"] && st.Confirmed != st.Pending {
			return failTrial(s, &st, err)
		}
		return err
	}
	if st.Pending == "" || st.Pending != d.ID {
		if st.Confirmed != d.ID {
			return errors.New("healthy boot is neither confirmed nor scheduled")
		}
		d.PhysicalHealthy = true
		if err = s.put(d); err != nil {
			return err
		}
		if err = (firmwareSelection{}).setDefault(d.ID); err != nil {
			return err
		}
		return markBootHealthy(d.ID)
	}
	if !d.Verified {
		return errors.New("trial deployment lacks local QEMU verification")
	}
	o, err := observeBoot()
	if err != nil {
		return err
	}
	j := bootJournal{Kind: "confirming", Target: d.ID, Confirmed: st.Confirmed, PreviousPending: st.Pending, PreviousFallback: st.Fallback, BootID: o.BootID}
	if err = writeJSON(journalPath(s), j); err != nil {
		return err
	}
	setOperationResult(&st, "confirming", "")
	if err = s.save(st); err != nil {
		return err
	}
	// Keep the watchdog marker until confirmation is durable across both stores.
	if err = (firmwareSelection{}).setDefault(d.ID); err != nil {
		return err
	}
	d.PhysicalHealthy = true
	if err = s.put(d); err != nil {
		return err
	}
	st.Fallback, st.Confirmed, st.Pending = st.Confirmed, d.ID, ""
	setOperationResult(&st, "confirmed", "")
	if err = s.save(st); err != nil {
		return err
	}
	if err = writeBootEntry("/boot", d); err != nil {
		return err
	}
	if err = run("sync", "-f", "/boot"); err != nil {
		return err
	}
	if err = removeDurable(journalPath(s)); err != nil {
		return err
	}
	if err = removeDurable(trialPath(s)); err != nil {
		return err
	}
	fmt.Println("Coda deployment healthy and confirmed:", d.ID)
	return markBootHealthy(d.ID)
}

func markBootHealthy(id string) error {
	if err := durableWrite("/run/coda-update/healthy", []byte(id+"\n"), 0600); err != nil {
		return err
	}
	return run("systemctl", "stop", "--no-block", "coda-update-watchdog.timer")
}

func failTrial(s Store, st *State, cause error) error {
	if st.Pending == "" || st.Pending == st.Confirmed {
		return cause
	}
	fmt.Fprintln(os.Stderr, "Trial health failed; rebooting into the confirmed system:", cause)
	// Do not clear pending here: the next boot reconciles the consumed trial.
	setOperationResult(st, "failed", cause.Error())
	if err := s.save(*st); err != nil {
		fmt.Fprintln(os.Stderr, "Could not record trial failure:", err)
	}
	return rebootFallback(st.Confirmed, cause)
}

func rebootFallback(id string, cause error) error {
	if err := idOK(id); err != nil {
		return err
	}
	// Recovery must not depend on writable data or loader.conf. Try the UEFI
	// one-shot first, then repair the default. A full disk must not block reboot.
	if err := (firmwareSelection{}).setOneShot(id); err != nil {
		fmt.Fprintln(os.Stderr, "Could not set fallback one-shot:", err)
	}
	if err := (firmwareSelection{}).setDefault(id); err != nil {
		fmt.Fprintln(os.Stderr, "Could not repair fallback default:", err)
	}
	if err := run("systemctl", "reboot", "--no-block"); err != nil {
		return err
	}
	return cause
}

// A timer independent of the normal boot target catches a blocked health unit.
// Hardware watchdog support is additionally enabled through PID1's configuration;
// machines without a working hardware watchdog cannot recover every kernel hang.
func watchdog() error {
	c := cmdline()
	if c["coda.verify"] != "" || c["coda.trial"] != "1" {
		return nil
	}
	if b, err := os.ReadFile("/run/coda-update/healthy"); err == nil && strings.TrimSpace(string(b)) == c["coda.deployment"] {
		return nil
	}
	s := Store{Metadata}
	if !exists(filepath.Join(s.Root, "state.json")) {
		return rebootFallback(c["coda.fallback"], errors.New("trial state is unavailable"))
	}
	lock, err := s.lock()
	if err != nil {
		// Stop any blocked health writers before restoring boot selection.
		_ = run("systemctl", "kill", "--signal=KILL", "--kill-whom=all", "coda-update-health.service")
		return rebootFallback(c["coda.fallback"], errors.New("trial health exceeded its deadline"))
	}
	defer lock.Close()
	st, err := s.state()
	if err != nil {
		// The one-shot selection was consumed before this kernel started, so
		// even unavailable data does not require changing the fallback default.
		return rebootFallback(c["coda.fallback"], errors.New("trial state cannot be read"))
	}
	if st.Pending == c["coda.deployment"] {
		return failTrial(s, &st, errors.New("trial exceeded its boot-health deadline"))
	}
	return nil
}

func guestVerify() error {
	if cmdline()["coda.verify"] == "" {
		return errors.New("guest verification is available only in the isolated verifier VM")
	}
	s := Store{Metadata}
	d, err := healthChecks(s)
	if err != nil {
		return err
	}
	fmt.Printf("CODA_VERIFIED %s %s\n", d.ID, cmdline()["coda.verify"])
	return nil
}
