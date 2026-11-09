package engine

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const installedGreetdConfig = `[terminal]
vt = 1

[default_session]
command = "/usr/bin/dbus-run-session /usr/bin/cage -s -mlast -d -- /usr/bin/regreet"
user = "greeter"
`

func packageSeeds(desktop bool) ([]string, error) {
	dir := "/usr/local/share/codalinux/packages"
	names := []string{"base.txt", "core-slot.txt", "network.txt", "sandbox.txt"}
	if desktop {
		if exists(filepath.Join(dir, "system.txt")) {
			names = []string{"system.txt"}
		} else {
			names = append(names, "desktop.txt", "hardware.txt")
		}
	}
	seen := map[string]bool{}
	var pkgs []string
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
			if line != "" && !seen[line] {
				seen[line] = true
				pkgs = append(pkgs, line)
			}
		}
	}
	return pkgs, nil
}

// acquireOffline copies and verifies the signed package transaction embedded
// in the installation ISO. It performs no repository access or name resolution.
func acquireOffline(work, cache, source string) ([]string, error) {
	var hashes map[string]string
	if err := readJSON(filepath.Join(source, "archives.json"), &hashes); err != nil {
		return nil, fmt.Errorf("ISO offline package manifest is unavailable: %w", err)
	}
	if len(hashes) < 5 {
		return nil, errors.New("ISO offline package set is unexpectedly small")
	}
	if !filepath.IsAbs(cache) {
		return nil, errors.New("offline package cache must be an absolute path")
	}
	for _, path := range []string{work, filepath.Join(work, "db/sync"), cache} {
		if err := os.MkdirAll(path, 0755); err != nil {
			return nil, err
		}
	}
	names := make([]string, 0, len(hashes))
	var required uint64
	for name, want := range hashes {
		if filepath.Base(name) != name || !strings.Contains(name, ".pkg.tar.") || strings.HasSuffix(name, ".sig") || want == "" {
			return nil, fmt.Errorf("invalid ISO package manifest entry %q", name)
		}
		for _, suffix := range []string{"", ".sig"} {
			path := filepath.Join(source, "packages", name+suffix)
			info, err := os.Lstat(path)
			if err != nil || !info.Mode().IsRegular() {
				return nil, fmt.Errorf("ISO package artifact is missing or unsafe: %s", name+suffix)
			}
			required += uint64(info.Size())
		}
		got, err := hashFile(filepath.Join(source, "packages", name))
		if err != nil {
			return nil, err
		}
		if got != want {
			return nil, fmt.Errorf("ISO package hash mismatch: %s", name)
		}
		names = append(names, name)
	}
	if err := requireSpace(cache, required+(256<<20), uint64(len(names)*2+4096), "offline Arch package cache"); err != nil {
		return nil, err
	}
	sort.Strings(names)
	archives := make([]string, 0, len(names))
	for _, name := range names {
		for _, suffix := range []string{"", ".sig"} {
			if err := copyFile(filepath.Join(source, "packages", name+suffix), filepath.Join(cache, name+suffix)); err != nil {
				return nil, err
			}
		}
		archives = append(archives, filepath.Join(cache, name))
	}
	if err := os.Symlink(cache, filepath.Join(work, "cache")); err != nil && !os.IsExist(err) {
		return nil, err
	}
	for _, name := range []string{"archives.json", "repositories.json", "package-urls.txt"} {
		if err := copyFile(filepath.Join(source, name), filepath.Join(work, name)); err != nil {
			return nil, err
		}
	}
	return archives, nil
}

// acquire resolves and downloads into an empty package database. The same
// repository metadata and exact authenticated archives are used for installation.
// It never refreshes metadata after acquiring any part of this transaction.
func acquire(work string, desktop bool) ([]string, error) {
	return acquireWithCache(work, desktop, "")
}

func acquireWithCache(work string, desktop bool, cache string) ([]string, error) {
	pkgs, err := packageSeeds(desktop)
	if err != nil {
		return nil, err
	}
	return acquirePackagesWithCache(work, pkgs, cache)
}

func acquirePackages(work string, pkgs []string) ([]string, error) {
	return acquirePackagesWithCache(work, pkgs, "")
}

func acquirePackagesWithCache(work string, pkgs []string, cache string) ([]string, error) {
	var err error
	for _, p := range []string{"root", "db/local"} {
		if err = os.MkdirAll(filepath.Join(work, p), 0755); err != nil {
			return nil, err
		}
	}
	if cache == "" {
		cache = os.Getenv("CODA_PACKAGE_CACHE")
	}
	if cache == "" {
		cache = "/var/cache/coda-update/packages"
		if exists(Metadata + "/installation.json") {
			cache = Data + "/cache/arch"
		}
	}
	if !filepath.IsAbs(cache) {
		return nil, errors.New("package cache must be an absolute path")
	}
	if err = os.MkdirAll(cache, 0755); err != nil {
		return nil, err
	}
	if err = requireSpace(cache, 1<<30, 4096, "Arch package downloads"); err != nil {
		return nil, err
	}
	if err = os.Symlink(cache, filepath.Join(work, "cache")); err != nil && !os.IsExist(err) {
		return nil, err
	}
	conf := "[options]\nArchitecture = x86_64\nParallelDownloads = 5\nDisableDownloadTimeout\nSigLevel = Required DatabaseOptional\nLocalFileSigLevel = Required\nDownloadUser = root\n[core]\nInclude = /etc/pacman.d/mirrorlist\n[extra]\nInclude = /etc/pacman.d/mirrorlist\n"
	if err = durableWrite(filepath.Join(work, "pacman.conf"), []byte(conf), 0600); err != nil {
		return nil, err
	}
	baseArgs := []string{"--config", filepath.Join(work, "pacman.conf"), "--root", filepath.Join(work, "root"), "--dbpath", filepath.Join(work, "db"), "--cachedir", filepath.Join(work, "cache"), "--gpgdir", "/etc/pacman.d/gnupg", "--logfile", filepath.Join(work, "pacman.log"), "--noconfirm"}
	if err = syncRepositoryMetadata(append(append([]string(nil), baseArgs...), "-Sy")); err != nil {
		return nil, fmt.Errorf("repository metadata acquisition failed; no boot selection changed: %w", err)
	}
	metadataHash, err := treeHash(filepath.Join(work, "db/sync"))
	if err != nil {
		return nil, err
	}
	if err = writeJSON(filepath.Join(work, "repositories.json"), map[string]string{"metadata_sha256": metadataHash}); err != nil {
		return nil, err
	}
	planArgs := append([]string(nil), baseArgs...)
	planArgs = append(planArgs, "-Sp", "--print-format", "%l")
	planArgs = append(planArgs, pkgs...)
	planOut, err := exec.Command("pacman", planArgs...).Output()
	if err != nil {
		return nil, fmt.Errorf("cannot record exact resolved package plan: %w", err)
	}
	var files []string
	for _, line := range strings.Split(strings.TrimSpace(string(planOut)), "\n") {
		u, e := url.Parse(strings.TrimSpace(line))
		if e != nil {
			return nil, e
		}
		name := filepath.Base(u.Path)
		if !strings.Contains(name, ".pkg.tar.") {
			return nil, fmt.Errorf("invalid package URL in plan: %s", line)
		}
		files = append(files, filepath.Join(work, "cache", name))
	}
	if err = durableWrite(filepath.Join(work, "package-urls.txt"), planOut, 0600); err != nil {
		return nil, err
	}
	downloadArgs := append(append([]string(nil), baseArgs...), "-Sw")
	downloadArgs = append(downloadArgs, pkgs...)
	for attempt := 1; attempt <= 3; attempt++ {
		if err = run("pacman", downloadArgs...); err == nil {
			break
		}
		if attempt < 3 {
			fmt.Fprintf(os.Stderr, "Retrying package acquisition (%d/3) against the same frozen metadata.\n", attempt+1)
			time.Sleep(time.Duration(attempt) * time.Second)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("Arch package acquisition failed after bounded retries; no boot selection changed: %w", err)
	}
	afterHash, e := treeHash(filepath.Join(work, "db/sync"))
	if e != nil {
		return nil, e
	}
	if afterHash != metadataHash {
		return nil, errors.New("repository metadata changed during acquisition")
	}
	var archives []string
	hashes := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, ".sig") || strings.HasSuffix(f, ".part") {
			continue
		}
		if !exists(f + ".sig") {
			return nil, fmt.Errorf("signature missing for %s", filepath.Base(f))
		}
		h, err := hashFile(f)
		if err != nil {
			return nil, err
		}
		hashes[filepath.Base(f)] = h
		archives = append(archives, f)
	}
	if len(archives) < 5 {
		return nil, errors.New("resolved package set is unexpectedly small")
	}
	sort.Strings(archives)
	if err = writeJSON(filepath.Join(work, "archives.json"), hashes); err != nil {
		return nil, err
	}
	return archives, nil
}

// syncRepositoryMetadata keeps a resolver outage from turning into one error
// per configured mirror. Successful pacman output is still shown; failures are
// reduced to an actionable resolver diagnosis or a bounded command tail.
func syncRepositoryMetadata(args []string) error {
	out, err := exec.Command("pacman", args...).CombinedOutput()
	if err == nil {
		if len(out) != 0 {
			_, _ = os.Stdout.Write(out)
		}
		return nil
	}
	text := strings.TrimSpace(string(out))
	if strings.Contains(strings.ToLower(text), "could not resolve host") {
		return errors.New("network name resolution is unavailable; connect Ethernet or Wi-Fi, then rerun coda-update")
	}
	lines := strings.Split(text, "\n")
	if len(lines) > 8 {
		lines = lines[len(lines)-8:]
	}
	detail := strings.TrimSpace(strings.Join(lines, "\n"))
	if detail == "" {
		return fmt.Errorf("pacman failed: %w", err)
	}
	return fmt.Errorf("pacman failed: %w:\n%s", err, detail)
}

func sandboxCommand(ctx context.Context, root string, args ...string) *exec.Cmd {
	// A single-ID user namespace breaks package ownership and useradd silently:
	// service and login UIDs must remain their actual numeric identities on disk.
	// This outer namespace maps every valid UID/GID identically. Package root's
	// capabilities are confined to that namespace, while bwrap hides host mounts,
	// devices, processes, network and credentials without nesting another userns.
	b := []string{"--user", "--map-users=0:0:4294967295", "--map-groups=0:0:4294967295", "--setgroups=allow", "--", "bwrap", "--unshare-pid", "--unshare-net", "--unshare-ipc", "--unshare-uts", "--unshare-cgroup", "--die-with-parent", "--new-session", "--clearenv", "--cap-drop", "ALL"}
	for _, capability := range []string{"CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER", "CAP_FSETID", "CAP_SETGID", "CAP_SETUID", "CAP_SETFCAP", "CAP_SYS_CHROOT"} {
		b = append(b, "--cap-add", capability)
	}
	b = append(b, "--bind", root, "/", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/run", "--tmpfs", "/tmp", "--ro-bind", "/sys", "/sys", "--chdir", "/", "--setenv", "PATH", "/usr/local/bin:/usr/bin", "--setenv", "HOME", "/root")
	b = append(b, args...)
	return exec.CommandContext(ctx, "unshare", b...)
}

func sandbox(root string, args ...string) error {
	c := sandboxCommand(context.Background(), root, args...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	return c.Run()
}

func assemble(root, work string, archives []string, preserveAccounts bool) error {
	// Bootstrap executable files first. Package transactions then run inside this
	// filesystem with private /dev, /proc, /run and no physical ESP or live state.
	if err := os.MkdirAll(root, 0755); err != nil {
		return err
	}
	if err := os.Chmod(root, 0755); err != nil {
		return err
	}
	if err := assemblySpace(root, archives); err != nil {
		return err
	}
	for _, archive := range archives {
		if err := run("bsdtar", "-xpf", archive, "-C", root, "--exclude=.PKGINFO", "--exclude=.BUILDINFO", "--exclude=.MTREE", "--exclude=.INSTALL"); err != nil {
			return err
		}
	}
	if preserveAccounts {
		accountSource := "/etc"
		if exists(filepath.Join(work, "accounts")) {
			accountSource = filepath.Join(work, "accounts")
		}
		for _, name := range []string{"passwd", "shadow", "group", "gshadow", "subuid", "subgid"} {
			if exists(filepath.Join(accountSource, name)) {
				if err := copyFile(filepath.Join(accountSource, name), filepath.Join(root, "etc", name)); err != nil {
					return err
				}
			}
		}
	}
	for _, p := range []string{"proc", "sys", "dev", "run", "tmp", "var/lib/pacman/local", "var/cache/pacman/pkg", "etc/pacman.d/gnupg"} {
		if err := os.MkdirAll(filepath.Join(root, p), 0755); err != nil {
			return err
		}
	}
	if err := copyTree("/etc/pacman.d/gnupg", filepath.Join(root, "etc/pacman.d/gnupg")); err != nil {
		return err
	}
	if err := copyFile("/etc/pacman.d/mirrorlist", filepath.Join(root, "etc/pacman.d/mirrorlist")); err != nil {
		return err
	}
	if err := copyTree(filepath.Join(work, "db/sync"), filepath.Join(root, "var/lib/pacman/sync")); err != nil {
		return err
	}
	for _, archive := range archives {
		for _, source := range []string{archive, archive + ".sig"} {
			if err := copyFile(source, filepath.Join(root, "var/cache/pacman/pkg", filepath.Base(source))); err != nil {
				return err
			}
		}
	}
	// Bootstrap has not run sysusers yet, so the packaged DownloadUser=alpm
	// account may not exist. Use one explicit offline configuration; inheriting
	// duplicate packaged options could also weaken required local signatures.
	options := "[options]\nArchitecture = x86_64\nSigLevel = Required DatabaseOptional\nLocalFileSigLevel = Required\nDownloadUser = root\n"
	if preserveAccounts {
		options += "NoExtract = etc/passwd etc/shadow etc/group etc/gshadow etc/subuid etc/subgid\n"
	}
	if err := durableWrite(filepath.Join(root, "etc/coda-install-pacman.conf"), []byte(options), 0600); err != nil {
		return err
	}
	defer os.Remove(filepath.Join(root, "etc/coda-install-pacman.conf"))
	args := []string{"/usr/bin/pacman", "--config", "/etc/coda-install-pacman.conf", "--noconfirm", "--overwrite", "*", "-U"}
	for _, p := range archives {
		args = append(args, "/var/cache/pacman/pkg/"+filepath.Base(p))
	}
	if err := sandbox(root, args...); err != nil {
		return err
	}
	// Cached archives remain in the transaction cache, never consume core space.
	if err := os.RemoveAll(filepath.Join(root, "var/cache/pacman/pkg")); err != nil {
		return err
	}
	return os.MkdirAll(filepath.Join(root, "var/cache/pacman/pkg"), 0755)
}

func installCodaPayload(root string) error {
	// Coda artifacts have their own manifests. Do not copy arbitrary active-root
	// package files or kernel modules into the newly installed Arch filesystem.
	// Read our own executable in this process: spawning cp /proc/self/exe would
	// copy cp instead. A deliberately launched newer engine must construct the
	// candidate with the same engine that performed its transaction/verification.
	binary, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		return err
	}
	if err = durableWrite(filepath.Join(root, "usr/local/bin/coda-update"), binary, 0755); err != nil {
		return err
	}
	for _, p := range []string{
		"usr/local/bin/coda-update", "usr/local/bin/coda-install", "usr/local/bin/coda-sandbox",
		"usr/local/bin/system-config", "usr/local/bin/system-configd", "usr/local/bin/system-config-apply",
		"usr/local/bin/system-config-report", "usr/local/bin/system-config-tui", "usr/local/bin/system-config-gui",
		"usr/local/bin/coda-hyprland", "usr/local/bin/coda-hyprlock", "usr/local/bin/coda-hyprpaper",
		"usr/local/bin/coda-hypr-ws", "usr/local/bin/coda-wallpaper", "usr/local/bin/coda-ags",
		"usr/local/bin/coda-settings", "usr/local/bin/ags", "usr/local/bin/astal",
		"usr/local/lib/codalinux/coda-sandbox", "usr/local/lib/codalinux/coda-sandbox-init",
		"usr/local/lib/codalinux/system-config-apply-launch", "usr/local/lib/codalinux/system-config-gui",
		"usr/lib/initcpio/install/coda-state", "usr/lib/initcpio/hooks/coda-state",
		"usr/lib/systemd/system/coda-update-health.service", "usr/lib/systemd/system/coda-update-watchdog.service",
		"usr/lib/systemd/system/coda-update-watchdog.timer",
		"usr/share/wayland-sessions/codalinux-hyprland.desktop",
		"usr/share/backgrounds/codalinux/default.png",
	} {
		if p == "usr/local/bin/coda-update" {
			continue
		}
		src := "/" + p
		if exists(src) {
			if err := copyFile(src, filepath.Join(root, p)); err != nil {
				return err
			}
		}
	}
	if err := copyTree("/usr/local/share/codalinux/packages", filepath.Join(root, "usr/local/share/codalinux/packages")); err != nil {
		return err
	}
	for _, p := range []string{
		"usr/local/share/codalinux/ags", "usr/local/share/codalinux/input-help.txt",
		"usr/local/share/ags", "usr/local/share/glib-2.0", "usr/local/lib/girepository-1.0",
		"usr/local/lib/hyprland", "etc/xdg/hypr", "etc/greetd",
		"etc/ld.so.conf.d/codalinux-usr-local.conf",
		"etc/systemd/system/system-config-apply.service", "etc/systemd/user/system-configd.service",
		"etc/systemd/user/system-config-report.service", "etc/systemd/system/system-config-apply.service.d",
		"usr/share/polkit-1/actions/org.codalinux.system-config.policy",
		"usr/share/polkit-1/rules.d/49-codalinux-system-config.rules",
	} {
		src := "/" + p
		if !exists(src) {
			continue
		}
		info, err := os.Stat(src)
		if err != nil {
			return err
		}
		if info.IsDir() {
			err = copyTree(src, filepath.Join(root, p))
		} else {
			err = copyFile(src, filepath.Join(root, p))
		}
		if err != nil {
			return err
		}
	}
	for _, pattern := range []string{"/usr/local/lib/libastal*", "/usr/share/applications/coda*.desktop", "/usr/share/applications/system-config*.desktop"} {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			return err
		}
		for _, src := range matches {
			info, err := os.Stat(src)
			if err != nil {
				return err
			}
			dst := filepath.Join(root, strings.TrimPrefix(src, "/"))
			if info.IsDir() {
				err = copyTree(src, dst)
			} else {
				err = copyFile(src, dst)
			}
			if err != nil {
				return err
			}
		}
	}
	// The live ISO autologin is never valid on an installed machine. ReGreet
	// authenticates an ordinary account and launches the selected Coda session.
	if err := durableWrite(filepath.Join(root, "etc/greetd/config.toml"), []byte(installedGreetdConfig), 0644); err != nil {
		return err
	}
	if exists("/usr/lib/systemd/system.conf.d/60-coda-watchdog.conf") {
		if err := copyFile("/usr/lib/systemd/system.conf.d/60-coda-watchdog.conf", filepath.Join(root, "usr/lib/systemd/system.conf.d/60-coda-watchdog.conf")); err != nil {
			return err
		}
	}
	if err := sandbox(root, "/usr/bin/ldconfig"); err != nil {
		return fmt.Errorf("refresh candidate dynamic-linker cache: %w", err)
	}
	for _, p := range []string{"/usr/local/bin/ags", "/usr/local/bin/astal", "/usr/local/lib/codalinux/system-config-gui", "/usr/local/lib/hyprland/libhyprbars.so"} {
		if !exists(filepath.Join(root, strings.TrimPrefix(p, "/"))) {
			continue
		}
		cmd := sandboxCommand(context.Background(), root, "/usr/bin/ldd", p)
		out, err := cmd.CombinedOutput()
		if err != nil || strings.Contains(string(out), "not found") {
			return fmt.Errorf("Coda component is incompatible with resolved Arch libraries: %s: %s", p, strings.TrimSpace(string(out)))
		}
	}

	for _, p := range []string{"usr/local/bin/coda-update", "usr/local/bin/coda-hyprland", "usr/local/bin/coda-ags", "usr/local/bin/ags", "etc/xdg/hypr/hyprland.lua", "usr/lib/initcpio/hooks/coda-state", "usr/lib/systemd/system/coda-update-health.service"} {
		if !exists(filepath.Join(root, p)) {
			return fmt.Errorf("required Coda artifact missing: %s", p)
		}
	}
	if err := durableWrite(filepath.Join(root, "usr/lib/sysusers.d/coda-update.conf"), []byte("u coda-verify - \"Coda update verifier\" / /usr/bin/nologin\n"), 0644); err != nil {
		return err
	}
	return sandbox(root, "/usr/bin/systemd-sysusers")
}

func prepareCore(s Store, st *State, i Installation, d *Deployment, selected Deployment, work, intent string) error {
	archives, err := acquire(work, true)
	if err != nil {
		return err
	}
	// Construct on data first. Failure here leaves the old inactive slot intact.
	stage := filepath.Join(work, "candidate")
	if err = seedAccountFiles("/etc", filepath.Join(Data, "state/cores", selected.StateOrCore(), "account-additions"), work); err != nil {
		return err
	}
	if err = assemble(stage, work, archives, true); err != nil {
		return err
	}
	if err = installCodaPayload(stage); err != nil {
		return err
	}
	if err = writeCoreConfiguration(stage, i, d.Core, d.Slot); err != nil {
		return err
	}
	stateVar := filepath.Join(stage, "var")
	d.Packages, err = packageInventory(stage)
	if err != nil {
		return err
	}
	for name, version := range d.Packages {
		if old := selected.Packages[name]; old != "" && old != version {
			cmp, e := output("vercmp", version, old)
			if e != nil {
				return e
			}
			n, e := strconv.Atoi(cmp)
			if e != nil {
				return e
			}
			if n < 0 {
				return fmt.Errorf("repository would downgrade %s from %s to %s; choose a current coherent Arch source", name, old, version)
			}
		}
	}
	// Account databases/configuration remain overlays on data, never reprovisioned.
	if !reviewPlan(selected, *d) {
		return errors.New("update declined; previous boot selection retained")
	}
	if err = buildBoot(stage, filepath.Join(work, "boot"), d); err != nil {
		return err
	}
	if err = bootPublicationSpace(filepath.Join(work, "boot/coda", d.Core)); err != nil {
		return err
	}
	varPath := filepath.Join(Data, "state/cores", d.StateOrCore(), "var")
	if err = copyTree(stateVar, varPath); err != nil {
		return err
	}
	// D-Bus must use the retained machine identity instead of a bootstrap ID.
	dbusID := filepath.Join(varPath, "lib/dbus/machine-id")
	if err = os.Remove(dbusID); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err = os.Symlink("/etc/machine-id", dbusID); err != nil {
		return err
	}
	for _, name := range []string{"passwd", "shadow", "group", "gshadow"} {
		if err = copyFile(filepath.Join(stage, "etc", name), filepath.Join(Data, "state/cores", d.StateOrCore(), "accounts", name)); err != nil {
			return err
		}
	}
	if err = writeAccountAdditions(filepath.Join(work, "account-baseline"), filepath.Join(stage, "etc"), filepath.Join(Data, "state/cores", d.StateOrCore(), "account-additions")); err != nil {
		return err
	}
	for _, p := range sharedVarPaths {
		if err = os.MkdirAll(filepath.Join(varPath, p), 0755); err != nil {
			return err
		}
	}
	// Core contains immutable package metadata as well, for recovery inspection.
	if err = checkBootSelection(*st); err != nil {
		return err
	}
	if err = retireOldSlot(s, st, d.Slot); err != nil {
		return err
	}
	dev, err := safeCoreDevice(s, *st, i, *d)
	if err != nil {
		return err
	}
	bytes, err := output("blockdev", "--getsize64", dev)
	if err != nil {
		return err
	}
	capacity, err := strconv.ParseInt(bytes, 10, 64)
	if err != nil {
		return err
	}
	size, err := output("du", "-sx", "--block-size=1", stage)
	if err != nil {
		return err
	}
	used, err := strconv.ParseInt(strings.Fields(size)[0], 10, 64)
	if err != nil {
		return err
	}
	if used+512<<20 > capacity {
		return fmt.Errorf("candidate needs %d bytes plus 512 MiB reserve; core slot has %d", used, capacity)
	}
	if err = phase(s, st, "writing inactive core"); err != nil {
		return err
	}
	if err = run("mkfs.ext4", "-F", "-L", "coda-"+d.Slot, dev); err != nil {
		return err
	}
	mountpoint := filepath.Join(work, "mounted")
	if err = os.MkdirAll(mountpoint, 0755); err != nil {
		return err
	}
	if err = run("mount", dev, mountpoint); err != nil {
		return err
	}
	err = copyTree(stage, mountpoint)
	syncErr := run("sync", "-f", mountpoint)
	unmountErr := run("umount", mountpoint)
	if err != nil {
		return err
	}
	if syncErr != nil {
		return syncErr
	}
	if unmountErr != nil {
		return unmountErr
	}
	d.CoreHash, err = hashFile(dev)
	if err != nil {
		return err
	}
	// The immutable slot, boot artifacts and private state now hold the complete
	// candidate. Release construction copies before allocating the VM fixture.
	if err = os.RemoveAll(stage); err != nil {
		return err
	}
	return nil
}

func desktopCompatible(id string, core map[string]string) (bool, error) {
	var d Desktop
	if err := idOK(id); err != nil {
		return false, err
	}
	if err := readJSON(filepath.Join(Data, "desktop-generations", id, "manifest.json"), &d); err != nil {
		return false, err
	}
	for name, version := range d.CorePackages {
		if name == "linux" || name == "linux-headers" || strings.HasSuffix(name, "-ucode") || strings.HasPrefix(name, "linux-firmware") {
			continue
		}
		if core[name] != version {
			return false, nil
		}
	}
	return true, nil
}

func prepareDesktop(s Store, d *Deployment, selected Deployment, work string) error {
	var prior Desktop
	if err := readJSON(filepath.Join(Data, "desktop-generations", selected.Desktop, "manifest.json"), &prior); err != nil {
		return err
	}
	// Never silently carry unversioned prototype native plugins into new ABIs.
	if !prior.Managed {
		return errors.New("installed desktop contains unmanaged prototype components; a managed desktop source/build manifest is required before upgrading it (current boot selection retained)")
	}
	oldRoot := filepath.Join(Data, "desktop-generations", selected.Desktop, "root")
	want := prior.TreeHash
	got, err := treeHash(oldRoot)
	if err != nil {
		return err
	}
	if got != want {
		return errors.New("installed desktop payload was modified outside its manifest")
	}
	archives, err := acquire(work, true)
	if err != nil {
		return err
	}
	stage := filepath.Join(work, "candidate")
	if !exists(filepath.Join(work, "accounts")) {
		if err = seedAccountFiles("/etc", filepath.Join(Data, "state/cores", selected.StateOrCore(), "account-additions"), work); err != nil {
			return err
		}
	}
	if err = assemble(stage, work, archives, true); err != nil {
		return err
	}
	packages, err := packageInventory(stage)
	if err != nil {
		return err
	}
	for name, version := range d.Packages {
		if packages[name] != version {
			return fmt.Errorf("desktop dependency %s requires %s but next core supplies %s; update core first", name, packages[name], version)
		}
	}
	for name, version := range prior.NativeDependencies {
		if packages[name] != version {
			return fmt.Errorf("Coda desktop native component requires a matched rebuild for %s (%s -> %s); current selection retained", name, version, packages[name])
		}
	}
	id := newID()
	destination := filepath.Join(Data, "desktop-generations", id, "root")
	if err = os.MkdirAll(destination, 0755); err != nil {
		return err
	}
	for _, name := range []string{"passwd", "shadow", "group", "gshadow"} {
		if err = copyFile(filepath.Join(stage, "etc", name), filepath.Join(filepath.Dir(destination), "accounts", name)); err != nil {
			return err
		}
	}
	paths, err := desktopPaths(stage, d.Packages)
	if err != nil {
		return err
	}
	copyCmd := exec.Command("rsync", "-aHAX", "--numeric-ids", "--no-recursive", "--files-from=-", stage+"/", destination+"/")
	copyCmd.Stdin = strings.NewReader(strings.Join(paths, "\n") + "\n")
	copyCmd.Stdout = os.Stdout
	copyCmd.Stderr = os.Stderr
	if err = copyCmd.Run(); err != nil {
		return err
	}
	// Custom artifacts may be retained only with exact recorded native dependency
	// identities. Package files and removed files always come from a clean tree.
	for _, p := range []string{"usr/local", "etc/xdg", "etc/greetd"} {
		src := filepath.Join(oldRoot, p)
		if exists(src) {
			if err = copyTree(src, filepath.Join(destination, p)); err != nil {
				return err
			}
		}
	}
	hash, err := treeHash(destination)
	if err != nil {
		return err
	}
	manifest := Desktop{Schema: Schema, ID: id, Packages: packages, CorePackages: d.Packages, TreeHash: hash, Managed: true, NativeDependencies: prior.NativeDependencies}
	if err = writeJSON(filepath.Join(filepath.Dir(destination), "manifest.json"), manifest); err != nil {
		return err
	}
	if err = run("sync", "-f", destination); err != nil {
		return err
	}
	d.Desktop = id
	if d.Core == selected.Core {
		if d.State == "" {
			d.State = d.ID
		}
		state := filepath.Join(Data, "state/cores", d.StateOrCore())
		if err = os.MkdirAll(filepath.Join(state, "var"), 0755); err != nil {
			return err
		}
		// Seed derived state from the isolated build, not a live daemon database.
		// Deliberate persistent identities/device state have separate shared mounts.
		if err = copyTree(filepath.Join(stage, "var"), filepath.Join(state, "var")); err != nil {
			return err
		}
		dbusID := filepath.Join(state, "var/lib/dbus/machine-id")
		if err = os.Remove(dbusID); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err = os.Symlink("/etc/machine-id", dbusID); err != nil {
			return err
		}
		for _, p := range []string{"var/log", "var/lib/iwd"} {
			if err = os.MkdirAll(filepath.Join(state, p), 0755); err != nil {
				return err
			}
		}
		if err = copyTree(filepath.Join(filepath.Dir(destination), "accounts"), filepath.Join(state, "accounts")); err != nil {
			return err
		}
		if err = writeAccountAdditions(filepath.Join(work, "account-baseline"), filepath.Join(stage, "etc"), filepath.Join(state, "account-additions")); err != nil {
			return err
		}
	}
	if d.Core == selected.Core && !reviewPlan(selected, *d) {
		return errors.New("desktop update declined; previous boot selection retained")
	}
	if d.Core == selected.Core {
		return os.RemoveAll(stage)
	}
	return nil
}

func desktopPaths(root string, core map[string]string) ([]string, error) {
	base := filepath.Join(root, "var/lib/pacman/local")
	dirs, err := os.ReadDir(base)
	if err != nil {
		return nil, err
	}
	paths := map[string]bool{}
	protected := map[string]bool{}
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		desc, err := os.ReadFile(filepath.Join(base, dir.Name(), "desc"))
		if err != nil {
			return nil, err
		}
		fields := descFields(string(desc))
		if len(fields["NAME"]) != 1 {
			return nil, errors.New("invalid package name metadata")
		}
		_, inCore := core[fields["NAME"][0]]
		files, err := os.ReadFile(filepath.Join(base, dir.Name(), "files"))
		if err != nil {
			return nil, err
		}
		for _, path := range descFields(string(files))["FILES"] {
			clean := filepath.Clean(path)
			if strings.HasPrefix(clean, "/") || clean == ".." || strings.HasPrefix(clean, "../") {
				return nil, errors.New("unsafe package file path")
			}
			if !strings.HasPrefix(clean, "usr/") && !strings.HasPrefix(clean, "etc/") && !strings.HasPrefix(clean, "opt/") {
				continue
			}
			info, err := os.Lstat(filepath.Join(root, clean))
			if err != nil {
				return nil, err
			}
			if inCore && !info.IsDir() {
				protected[clean] = true
			} else if !inCore {
				paths[clean] = true
			}
		}
	}
	var result []string
	for path := range paths {
		if !protected[path] {
			result = append(result, path)
		}
	}
	sort.Strings(result)
	return result, nil
}
