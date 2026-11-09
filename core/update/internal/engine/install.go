package engine

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func install(args []string) error {
	fs := flag.NewFlagSet("coda-install", flag.ContinueOnError)
	disk := fs.String("disk", "", "disk to erase")
	user := fs.String("user", "user", "administrator account")
	passwordStdin := fs.Bool("password-stdin", false, "read account password from stdin")
	yes := fs.Bool("yes", false, "explicitly authorize erasing the selected disk")
	_ = fs.Bool("from-arch", true, "assemble from official Arch packages")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *disk == "" || !*yes {
		return errors.New("fresh installation requires --disk /dev/DEVICE and explicit --yes after reviewing the disk")
	}
	if !regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,30}$`).MatchString(*user) {
		return errors.New("invalid user name")
	}
	if !*passwordStdin {
		return errors.New("provide the initial user password with --password-stdin; root login stays locked")
	}
	password, err := bufio.NewReader(io.LimitReader(os.Stdin, 4096)).ReadString('\n')
	if err != nil && err != io.EOF {
		return err
	}
	password = strings.TrimSuffix(password, "\n")
	if password == "" || strings.ContainsAny(password, "\r\x00") {
		return errors.New("initial user password must be nonempty and contain no control delimiters")
	}
	diskPath, err := filepath.EvalSymlinks(*disk)
	if err != nil {
		return err
	}
	kind, err := output("lsblk", "-n", "-d", "-o", "TYPE", diskPath)
	if err != nil || kind != "disk" {
		return errors.New("target must be an explicit whole disk")
	}
	mounts, err := output("lsblk", "-n", "-r", "-o", "MOUNTPOINTS", diskPath)
	if err != nil {
		return err
	}
	if strings.TrimSpace(mounts) != "" {
		return errors.New("target disk contains mounted filesystems or swap; refusing to wipe it")
	}
	sizeText, err := output("blockdev", "--getsize64", diskPath)
	if err != nil {
		return err
	}
	var size int64
	if _, err = fmt.Sscan(sizeText, &size); err != nil {
		return err
	}
	if size < 34<<30 {
		return errors.New("Coda installation requires at least 34 GiB (1 GiB ESP, two 12 GiB system slots, and data)")
	}
	fmt.Println("Erasing explicitly selected installation disk:", diskPath)
	if err = run("sgdisk", "--zap-all", diskPath); err != nil {
		return err
	}
	if err = run("sgdisk", "-n", "1:0:+1G", "-t", "1:EF00", "-c", "1:coda-esp", "-n", "2:0:+12G", "-t", "2:8300", "-c", "2:coda-a", "-n", "3:0:+12G", "-t", "3:8300", "-c", "3:coda-b", "-n", "4:0:0", "-t", "4:8300", "-c", "4:coda-data", diskPath); err != nil {
		return err
	}
	if err = run("partprobe", diskPath); err != nil {
		return err
	}
	if err = run("udevadm", "settle"); err != nil {
		return err
	}
	i, err := discover(diskPath)
	if err != nil {
		return err
	}
	parts := map[string]string{}
	for key, uuid := range map[string]string{"esp": i.ESP, "a": i.Slots["a"], "b": i.Slots["b"], "data": i.Data} {
		p, err := resolvePartition(i, uuid)
		if err != nil {
			return err
		}
		parts[key] = p
		if key == "esp" {
			err = run("mkfs.fat", "-F32", p)
		} else {
			err = run("mkfs.ext4", "-F", "-L", "coda-"+key, p)
		}
		if err != nil {
			return err
		}
	}
	runtime, err := os.MkdirTemp("/run", "coda-install-")
	if err != nil {
		return err
	}
	// Remove only empty mountpoint directories during cleanup. A recursive
	// removal must never cross into the selected disk if an unmount fails.
	defer os.Remove(runtime)
	dataMount := filepath.Join(runtime, "data")
	root := filepath.Join(runtime, "root")
	for _, path := range []string{dataMount, root} {
		if err = os.MkdirAll(path, 0755); err != nil {
			return err
		}
	}
	defer os.Remove(dataMount)
	defer os.Remove(root)
	if err = run("mount", parts["data"], dataMount); err != nil {
		return err
	}
	defer func() { _ = run("umount", dataMount) }()
	work, err := os.MkdirTemp(dataMount, ".coda-install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	cache := filepath.Join(dataMount, "cache/arch")
	fmt.Println("Preparing fresh complete system installation; logs:", work)
	fmt.Println("Authenticated package cache:", cache)
	archives, err := acquireOffline(work, cache, "/usr/local/share/codalinux/offline-install")
	if err != nil {
		return err
	}
	if err = run("mount", parts["a"], root); err != nil {
		return err
	}
	defer func() { _ = run("umount", "-R", root) }()
	// Assemble directly in the selected system slot. The live ISO's RAM-backed
	// overlay is deliberately not used for either the tree or package archives.
	if err = assemble(root, work, archives, false); err != nil {
		return err
	}
	if err = installCodaPayload(root); err != nil {
		return err
	}
	if err = sandbox(root, "/usr/bin/useradd", "--create-home", "--groups", "wheel", "--shell", "/bin/bash", *user); err != nil {
		return err
	}
	c := sandboxCommand(context.Background(), root, "/usr/bin/chpasswd")
	c.Stdin = bytes.NewBufferString(*user + ":" + password + "\n")
	c.Stderr = os.Stderr
	if err = c.Run(); err != nil {
		return fmt.Errorf("setting initial password failed: %w", err)
	}
	password = ""
	if err = sandbox(root, "/usr/bin/passwd", "--lock", "root"); err != nil {
		return err
	}
	for p, content := range map[string]string{"etc/sudoers.d/coda-wheel": "%wheel ALL=(ALL:ALL) ALL\n", "etc/systemd/network/20-coda.network": "[Match]\nName=en* eth* wl*\n[Network]\nDHCP=yes\n", "etc/iwd/main.conf": "[General]\nEnableNetworkConfiguration=false\n", "etc/hostname": "coda\n", "etc/locale.conf": "LANG=C.UTF-8\n", "usr/lib/os-release": "NAME=CodaLinux\nID=codalinux\nID_LIKE=arch\nPRETTY_NAME=CodaLinux\n"} {
		mode := os.FileMode(0644)
		if strings.Contains(p, "sudoers") {
			mode = 0440
		}
		if err = durableWrite(filepath.Join(root, p), []byte(content), mode); err != nil {
			return err
		}
	}
	if err = sandbox(root, "/usr/bin/systemd-machine-id-setup"); err != nil {
		return err
	}
	for _, p := range []string{"boot", "coda/data"} {
		if err = os.MkdirAll(filepath.Join(root, p), 0755); err != nil {
			return err
		}
	}
	if err = run("mount", "-o", "umask=0077", parts["esp"], filepath.Join(root, "boot")); err != nil {
		return err
	}
	if err = run("mount", "--bind", dataMount, filepath.Join(root, "coda/data")); err != nil {
		return err
	}
	if err = copyTree(filepath.Join(root, "home"), filepath.Join(root, "coda/data/home")); err != nil {
		return err
	}
	if err = copyTree(filepath.Join(root, "srv"), filepath.Join(root, "coda/data/srv")); err != nil {
		return err
	}
	if err = run("bootctl", "--esp-path="+filepath.Join(root, "boot"), "--no-variables", "install"); err != nil {
		return err
	}
	if err = initialize(root, diskPath, "a"); err != nil {
		return err
	}
	transaction := filepath.Join(root, "coda/data/coda/update/initial-transaction")
	for _, name := range []string{"archives.json", "repositories.json", "package-urls.txt"} {
		if err = copyFile(filepath.Join(work, name), filepath.Join(transaction, name)); err != nil {
			return err
		}
	}
	if err = os.RemoveAll(work); err != nil {
		return err
	}
	if err = run("sync", "-f", dataMount); err != nil {
		return err
	}
	fmt.Println("Fresh Coda system installation complete. Remove the installer and reboot; log in as", *user)
	return nil
}
