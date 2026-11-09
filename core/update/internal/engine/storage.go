package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func resolvePartition(i Installation, uuid string) (string, error) {
	p, err := filepath.EvalSymlinks("/dev/disk/by-partuuid/" + uuid)
	if err != nil {
		return "", err
	}
	parent, err := output("lsblk", "-n", "-d", "-o", "PKNAME", p)
	if err != nil {
		return "", err
	}
	if parent == "" {
		return "", errors.New("partition has no parent disk")
	}
	got, err := output("lsblk", "-n", "-d", "-o", "PTUUID", "/dev/"+parent)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(got, i.DiskUUID) {
		return "", fmt.Errorf("partition %s belongs to another disk; refusing", uuid)
	}
	return p, nil
}

func discover(disk string) (Installation, error) {
	i := Installation{Schema: Schema, Slots: map[string]string{}}
	uuid, err := output("lsblk", "-n", "-d", "-o", "PTUUID", disk)
	if err != nil {
		return i, err
	}
	i.DiskUUID = uuid
	rows, err := output("lsblk", "-n", "-r", "-o", "PATH,TYPE,PARTLABEL,PARTUUID", disk)
	if err != nil {
		return i, err
	}
	for _, row := range strings.Split(rows, "\n") {
		f := strings.Fields(row)
		if len(f) != 4 || f[1] != "part" {
			continue
		}
		switch f[2] {
		case "coda-a":
			i.Slots["a"] = f[3]
		case "coda-b":
			i.Slots["b"] = f[3]
		case "coda-esp":
			i.ESP = f[3]
		case "coda-data":
			i.Data = f[3]
		}
	}
	if i.DiskUUID == "" || i.ESP == "" || i.Data == "" || i.Slots["a"] == "" || i.Slots["b"] == "" {
		return i, errors.New("selected disk lacks the complete Coda partition layout")
	}
	return i, nil
}

func mountedDevice(p string) bool {
	o, err := output("findmnt", "-n", "-S", p)
	return err == nil && o != ""
}

func safeCoreDevice(s Store, st State, i Installation, d Deployment) (string, error) {
	p, err := resolvePartition(i, d.PartUUID)
	if err != nil {
		return "", err
	}
	if i.Slots[d.Slot] != d.PartUUID {
		return "", errors.New("slot does not match installation partition")
	}
	for _, id := range []string{st.Confirmed, st.Pending} {
		if id == "" {
			continue
		}
		protected, err := s.deployment(id)
		if err != nil {
			return "", err
		}
		if protected.PartUUID == d.PartUUID {
			return "", errors.New("refusing to overwrite a confirmed or scheduled core")
		}
	}
	if mountedDevice(p) {
		return "", errors.New("target core partition is mounted; refusing to format")
	}
	return p, nil
}

func retireOldSlot(s Store, st *State, slot string) error {
	dirs, err := os.ReadDir(filepath.Join(s.Root, "deployments"))
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		if !strings.HasSuffix(dir.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(dir.Name(), ".json")
		d, err := s.deployment(id)
		if err != nil {
			return err
		}
		if d.Slot != slot {
			continue
		}
		if id == st.Confirmed || id == st.Pending {
			return errors.New("cannot retire a selected deployment")
		}
		if err = os.Remove("/boot/loader/entries/coda-" + id + ".conf"); err != nil && !os.IsNotExist(err) {
			return err
		}
		if st.Fallback == id {
			st.Fallback = ""
		}
	}
	if err = run("sync", "-f", "/boot"); err != nil {
		return err
	}
	return s.save(*st)
}

func initialize(root, disk, slot string) error {
	root = filepath.Clean(root)
	if root == "." || root == "/" || !filepath.IsAbs(root) {
		return errors.New("internal-init needs an absolute mounted installation root, never /")
	}
	if slot != "a" && slot != "b" {
		return errors.New("invalid initial slot")
	}
	i, err := discover(disk)
	if err != nil {
		return err
	}
	actual, err := output("findmnt", "-n", "-o", "PARTUUID", "--target", root)
	if err != nil {
		return err
	}
	if !strings.EqualFold(actual, i.Slots[slot]) {
		return errors.New("installation root is not the chosen disk partition")
	}
	data := filepath.Join(root, "coda/data")
	meta := filepath.Join(data, "coda/update")
	if exists(filepath.Join(meta, "state.json")) {
		return errors.New("installation already has generation state")
	}
	id := newID()
	// Apply derived defaults before copying private /var. In particular D-Bus
	// must use the retained machine identity instead of a bootstrap-generated ID.
	if err = writeCoreConfiguration(root, i, id, slot); err != nil {
		return err
	}
	stateRoot := filepath.Join(data, "state")
	generationVar := filepath.Join(stateRoot, "cores", id, "var")
	for _, p := range []string{generationVar, filepath.Join(stateRoot, "etc-overrides"), filepath.Join(stateRoot, "etc-work"), filepath.Join(stateRoot, "shared/var/lib/iwd"), filepath.Join(stateRoot, "shared/var/log"), filepath.Join(data, "home"), filepath.Join(data, "srv"), filepath.Join(meta, "deployments")} {
		if err = os.MkdirAll(p, 0700); err != nil {
			return err
		}
	}
	// The data partition itself and root-owned package directories must be searchable
	// by services. Secrets retain their individual modes from the source.
	for _, p := range []string{data, filepath.Join(data, "home"), filepath.Join(data, "srv"), stateRoot, filepath.Join(stateRoot, "etc-overrides"), filepath.Join(stateRoot, "cores"), filepath.Dir(generationVar), generationVar, filepath.Join(stateRoot, "shared"), filepath.Join(stateRoot, "shared/var"), filepath.Join(stateRoot, "shared/var/lib")} {
		if err = os.Chmod(p, 0755); err != nil {
			return err
		}
	}
	if err = copyTree(filepath.Join(root, "var"), generationVar); err != nil {
		return err
	}
	for _, name := range []string{"passwd", "shadow", "group", "gshadow"} {
		if err = copyFile(filepath.Join(root, "etc", name), filepath.Join(stateRoot, "cores", id, "accounts", name)); err != nil {
			return err
		}
		if err = durableWrite(filepath.Join(stateRoot, "cores", id, "account-additions", name), nil, 0600); err != nil {
			return err
		}
	}
	for _, p := range sharedVarPaths {
		if err = os.MkdirAll(filepath.Join(stateRoot, "shared/var", p), 0700); err != nil {
			return err
		}
		src := filepath.Join(root, "var", p)
		if exists(src) {
			if err = copyTree(src, filepath.Join(stateRoot, "shared/var", p)); err != nil {
				return err
			}
		}
		if err = os.MkdirAll(filepath.Join(generationVar, p), 0755); err != nil {
			return err
		}
	}
	// Start with actual machine configuration only. Package defaults remain in
	// the read-only core and advance normally. Future user writes use the upper.
	for _, p := range []string{"passwd", "shadow", "group", "gshadow", "subuid", "subgid", "machine-id", "hostname", "locale.conf", "vconsole.conf", "localtime", "systemd/network", "iwd"} {
		src := filepath.Join(root, "etc", p)
		if !exists(src) {
			continue
		}
		info, err := os.Stat(src)
		if err != nil {
			return err
		}
		dst := filepath.Join(stateRoot, "etc-overrides", p)
		if info.IsDir() {
			err = copyTree(src, dst)
		} else {
			err = copyFile(src, dst)
		}
		if err != nil {
			return err
		}
	}
	// SSH package defaults remain in the generation; only generated host identity
	// keys belong to persistent overrides before the user makes any changes.
	keys, err := filepath.Glob(filepath.Join(root, "etc/ssh/ssh_host_*_key"))
	if err != nil {
		return err
	}
	for _, key := range keys {
		for _, source := range []string{key, key + ".pub"} {
			if exists(source) {
				if err = copyFile(source, filepath.Join(stateRoot, "etc-overrides/ssh", filepath.Base(source))); err != nil {
					return err
				}
			}
		}
	}
	pkgs, err := packageInventory(root)
	if err != nil {
		return err
	}
	d := Deployment{Schema: Schema, ID: id, Core: id, Slot: slot, PartUUID: i.Slots[slot], Packages: pkgs, Created: time.Now().UTC(), Verified: false}
	if err = buildBoot(root, filepath.Join(root, "boot"), &d); err != nil {
		return err
	}
	s := Store{meta}
	if err = writeJSON(filepath.Join(meta, "installation.json"), i); err != nil {
		return err
	}
	if err = s.put(d); err != nil {
		return err
	}
	if err = writeBootEntry(filepath.Join(root, "boot"), d); err != nil {
		return err
	}
	if err = durableWrite(filepath.Join(root, "boot/loader/loader.conf"), []byte("default coda-"+id+".conf\ntimeout 3\neditor no\n"), 0644); err != nil {
		return err
	}
	// Existing static slot entries refer to obsolete writable layouts.
	for _, name := range []string{"coda-a.conf", "coda-b.conf"} {
		if err = os.Remove(filepath.Join(root, "boot/loader/entries", name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if err = s.save(State{Schema: Schema, Confirmed: id}); err != nil {
		return err
	}
	if err = run("sync", "-f", root); err != nil {
		return err
	}
	fmt.Println("Initialized immutable Coda deployment", id)
	return nil
}

func writeCoreConfiguration(root string, i Installation, id, slot string) error {
	files := map[string]string{
		"usr/lib/coda/core-id": id + "\n", "usr/lib/coda/data-partuuid": i.Data + "\n", "usr/lib/coda/slot": slot + "\n",
		"etc/fstab":                fmt.Sprintf("# Coda root/state are mounted by the initramfs.\nPARTUUID=%s /boot vfat umask=0077 0 2\n", i.ESP),
		"etc/mkinitcpio.conf":      "MODULES=(overlay ext4 virtio_pci virtio_blk virtio_scsi)\nBINARIES=()\nFILES=()\nHOOKS=(base udev microcode modconf keyboard block filesystems fsck coda-state)\nCOMPRESSION=\"zstd\"\n",
		"etc/sudoers.d/coda-wheel": "%wheel ALL=(ALL:ALL) ALL\n",
		"usr/lib/os-release":       "NAME=CodaLinux\nID=codalinux\nID_LIKE=arch\nPRETTY_NAME=CodaLinux\n",
	}
	for p, c := range files {
		if err := durableWrite(filepath.Join(root, p), []byte(c), 0644); err != nil {
			return err
		}
	}
	if err := os.Chmod(filepath.Join(root, "etc/sudoers.d/coda-wheel"), 0440); err != nil {
		return err
	}
	for name, target := range map[string]string{"resolv.conf": "/run/systemd/resolve/stub-resolv.conf", "os-release": "../usr/lib/os-release"} {
		p := filepath.Join(root, "etc", name)
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.Symlink(target, p); err != nil {
			return err
		}
	}
	for _, p := range []string{"coda/data", "home", "srv", "var", "tmp", "boot", "etc/coda", "var/lib/iwd", "var/lib/bluetooth", "var/lib/systemd/rfkill", "var/lib/dbus", "var/log"} {
		if err := os.MkdirAll(filepath.Join(root, p), 0755); err != nil {
			return err
		}
	}
	dbusID := filepath.Join(root, "var/lib/dbus/machine-id")
	if err := os.Remove(dbusID); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Symlink("/etc/machine-id", dbusID); err != nil {
		return err
	}
	if err := os.Chmod(filepath.Join(root, "tmp"), 01777); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(root, "etc/systemd/system/multi-user.target.wants"), 0755); err != nil {
		return err
	}
	for _, unit := range []string{"coda-update-health.service", "systemd-networkd.service", "systemd-resolved.service", "iwd.service", "qemu-guest-agent.service"} {
		link := filepath.Join(root, "etc/systemd/system/multi-user.target.wants", unit)
		_ = os.Remove(link)
		if err := os.Symlink("/usr/lib/systemd/system/"+unit, link); err != nil {
			return err
		}
	}
	for _, unit := range []string{"getty@tty2.service"} {
		dir := filepath.Join(root, "etc/systemd/system/getty.target.wants")
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
		_ = os.Remove(filepath.Join(dir, unit))
		if err := os.Symlink("/usr/lib/systemd/system/getty@.service", filepath.Join(dir, unit)); err != nil {
			return err
		}
	}
	for _, unit := range []string{"coda-update-watchdog.timer"} {
		source := "/usr/lib/systemd/system/" + unit
		if exists(filepath.Join(root, "etc/systemd/system", unit)) {
			source = "/etc/systemd/system/" + unit
		}
		if exists(filepath.Join(root, source)) {
			target := "multi-user.target.wants"
			if strings.HasSuffix(unit, ".timer") {
				target = "sysinit.target.wants"
			}
			dir := filepath.Join(root, "etc/systemd/system", target)
			if err := os.MkdirAll(dir, 0755); err != nil {
				return err
			}
			_ = os.Remove(filepath.Join(dir, unit))
			if err := os.Symlink(source, filepath.Join(dir, unit)); err != nil {
				return err
			}
		}
	}
	for link, target := range map[string]string{
		"etc/systemd/system/default.target":          "/usr/lib/systemd/system/graphical.target",
		"etc/systemd/system/display-manager.service": "/usr/lib/systemd/system/greetd.service",
	} {
		path := filepath.Join(root, link)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		_ = os.Remove(path)
		if err := os.Symlink(target, path); err != nil {
			return err
		}
	}
	if exists(filepath.Join(root, "etc/systemd/system/system-config-apply.service")) {
		p := filepath.Join(root, "etc/systemd/system/multi-user.target.wants/system-config-apply.service")
		_ = os.Remove(p)
		if err := os.Symlink("/etc/systemd/system/system-config-apply.service", p); err != nil {
			return err
		}
	}
	for _, unit := range []string{"system-configd.service", "system-config-report.service"} {
		if exists(filepath.Join(root, "etc/systemd/user", unit)) {
			dir := filepath.Join(root, "etc/systemd/user/default.target.wants")
			if err := os.MkdirAll(dir, 0755); err != nil {
				return err
			}
			_ = os.Remove(filepath.Join(dir, unit))
			if err := os.Symlink("/etc/systemd/user/"+unit, filepath.Join(dir, unit)); err != nil {
				return err
			}
		}
	}
	return nil
}
