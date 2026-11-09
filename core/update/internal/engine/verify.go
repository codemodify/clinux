package engine

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func firmware() (string, string, error) {
	for _, p := range []string{"/usr/share/edk2/x64/OVMF_CODE.4m.fd", "/usr/share/edk2/x64/OVMF_CODE.fd", "/usr/share/OVMF/OVMF_CODE_4M.fd", "/usr/share/OVMF/OVMF_CODE.fd"} {
		v := strings.Replace(p, "CODE", "VARS", 1)
		if exists(p) && exists(v) {
			return p, v, nil
		}
	}
	return "", "", errors.New("UEFI verification firmware is unavailable")
}

func qga(sock string, request any) (map[string]any, error) {
	c, err := net.DialTimeout("unix", sock, 3*time.Second)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if err = json.NewEncoder(c).Encode(request); err != nil {
		return nil, err
	}
	var reply map[string]any
	if err = json.NewDecoder(c).Decode(&reply); err != nil {
		return nil, err
	}
	if e, ok := reply["error"]; ok {
		return nil, fmt.Errorf("guest agent: %v", e)
	}
	return reply, nil
}

func guestCommand(sock string) (string, error) {
	r, err := qga(sock, map[string]any{"execute": "guest-exec", "arguments": map[string]any{"path": "/usr/local/bin/coda-update", "arg": []string{"internal-verify"}, "capture-output": true}})
	if err != nil {
		return "", err
	}
	v, ok := r["return"].(map[string]any)
	if !ok {
		return "", errors.New("invalid guest-exec reply")
	}
	pid := v["pid"]
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		r, err = qga(sock, map[string]any{"execute": "guest-exec-status", "arguments": map[string]any{"pid": pid}})
		if err != nil {
			return "", err
		}
		v, ok = r["return"].(map[string]any)
		if !ok {
			return "", errors.New("invalid guest status")
		}
		if exited, _ := v["exited"].(bool); exited {
			code, ok := v["exitcode"].(float64)
			out, _ := v["out-data"].(string)
			b, _ := base64.StdEncoding.DecodeString(out)
			if !ok || code != 0 {
				e, _ := v["err-data"].(string)
				eb, _ := base64.StdEncoding.DecodeString(e)
				return "", fmt.Errorf("guest health: %s %s", string(b), string(eb))
			}
			return string(b), nil
		}
		time.Sleep(time.Second)
	}
	return "", errors.New("guest health command timed out")
}

func verifyVM(s Store, i Installation, d *Deployment, work string) (result error) {
	code, vars, err := firmware()
	if err != nil {
		return err
	}
	dev, err := resolvePartition(i, d.PartUUID)
	if err != nil {
		return err
	}
	// Candidate root is unmounted; a retained running root must be immutable.
	if mountedDevice(dev) {
		opts, err := output("findmnt", "-n", "-o", "OPTIONS", "-S", dev)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(opts, "\n") {
			if !strings.Contains(","+line+",", ",ro,") {
				return errors.New("cannot verify a mutable core backing device")
			}
		}
	}
	actualHash, err := hashFile(dev)
	if err != nil {
		return err
	}
	if d.CoreHash != "" && actualHash != d.CoreHash {
		return errors.New("core payload changed before verification")
	}
	d.CoreHash = actualHash
	vm := filepath.Join(work, "verify")
	if err = os.MkdirAll(vm, 0700); err != nil {
		return err
	}
	nonce := newID()
	raw := filepath.Join(vm, "disk.raw")
	sizeText, err := output("blockdev", "--getsize64", dev)
	if err != nil {
		return err
	}
	size, err := strconv.ParseInt(sizeText, 10, 64)
	if err != nil {
		return err
	}
	// Sparse GPT fixture: independent ESP, exact core byte copy, private state.
	dataSize, err := fixtureDataSize(*d)
	if err != nil {
		return err
	}
	// Core ext4 occupancy bounds its sparse byte copy; the fixture data exists
	// briefly both as an ext4 image and inside the complete virtual disk.
	if err = requireSpace(work, uint64(size+2*dataSize+(512<<20)), 4096, "local QEMU verification"); err != nil {
		return err
	}
	imageSize := size + dataSize + (1 << 30)
	f, err := os.OpenFile(raw, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	err = f.Truncate(imageSize)
	f.Close()
	if err != nil {
		return err
	}
	if err = run("sgdisk", "--clear", "-U", i.DiskUUID, "-n", "1:2048:+512M", "-t", "1:EF00", "-u", "1:"+i.ESP, "-n", "2:0:+"+strconv.FormatInt(size/512, 10), "-t", "2:8300", "-u", "2:"+d.PartUUID, "-n", "3:0:0", "-t", "3:8300", "-u", "3:"+i.Data, raw); err != nil {
		return err
	}
	espImage := filepath.Join(vm, "esp.img")
	dataImage := filepath.Join(vm, "data.img")
	for p, n := range map[string]int64{espImage: 512 << 20, dataImage: dataSize} {
		f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if e != nil {
			return e
		}
		e = f.Truncate(n)
		f.Close()
		if e != nil {
			return e
		}
	}
	if err = run("mkfs.fat", "-F32", espImage); err != nil {
		return err
	}
	if err = run("mkfs.ext4", "-F", dataImage); err != nil {
		return err
	}
	esp := filepath.Join(vm, "esp")
	data := filepath.Join(vm, "data")
	for _, p := range []string{esp, data} {
		if err = os.MkdirAll(p, 0755); err != nil {
			return err
		}
	}
	if err = run("mount", "-o", "loop", espImage, esp); err != nil {
		return err
	}
	espMounted := true
	defer func() {
		if espMounted {
			_ = run("umount", esp)
		}
	}()
	if err = run("mount", "-o", "loop", dataImage, data); err != nil {
		return err
	}
	dataMounted := true
	defer func() {
		if dataMounted {
			_ = run("umount", data)
		}
	}()
	if err = copyTree("/boot/EFI", filepath.Join(esp, "EFI")); err != nil {
		return err
	}
	bootSource := filepath.Join(work, "boot/coda", d.Core)
	if !exists(bootSource) {
		bootSource = filepath.Join("/boot/coda", d.Core)
	}
	if err = copyTree(bootSource, filepath.Join(esp, "coda", d.Core)); err != nil {
		return err
	}
	if err = durableWrite(filepath.Join(esp, "loader/entries", "coda-"+d.ID+".conf"), []byte(strings.TrimSuffix(entryText(*d), "\n")+" coda.verify="+nonce+"\n"), 0644); err != nil {
		return err
	}
	if err = durableWrite(filepath.Join(esp, "loader/loader.conf"), []byte("default coda-"+d.ID+".conf\ntimeout 0\n"), 0644); err != nil {
		return err
	}
	if err = fixtureState(s, *d, data); err != nil {
		return err
	}
	if err = run("sync", "-f", esp); err != nil {
		return err
	}
	if err = run("sync", "-f", data); err != nil {
		return err
	}
	if err = run("umount", data); err != nil {
		return err
	}
	dataMounted = false
	if err = run("umount", esp); err != nil {
		return err
	}
	espMounted = false
	// Copy filesystem images by byte offset. The production PARTUUIDs are never
	// exposed to host udev through loop-device partition scanning.
	for number, source := range map[int]string{1: espImage, 2: dev, 3: dataImage} {
		info, e := output("sgdisk", "-i", strconv.Itoa(number), raw)
		if e != nil {
			return e
		}
		match := regexp.MustCompile(`First sector: ([0-9]+)`).FindStringSubmatch(info)
		if len(match) != 2 {
			return errors.New("cannot locate fixture partition")
		}
		sector, e := strconv.ParseInt(match[1], 10, 64)
		if e != nil {
			return e
		}
		src, e := os.Open(source)
		if e != nil {
			return e
		}
		dst, e := os.OpenFile(raw, os.O_WRONLY, 0600)
		if e != nil {
			src.Close()
			return e
		}
		_, e = dst.Seek(sector*512, io.SeekStart)
		if e == nil {
			e = copySparse(dst, src)
		}
		src.Close()
		if e == nil {
			e = dst.Sync()
		}
		dst.Close()
		if e != nil {
			return e
		}
	}
	// All filesystem images are now unmounted and embedded in disk.raw.
	// Retaining duplicate allocation can exhaust small supported data partitions.
	if err = os.Remove(espImage); err != nil {
		return err
	}
	if err = os.Remove(dataImage); err != nil {
		return err
	}
	defer os.Remove(raw)
	varsCopy := filepath.Join(vm, "VARS.fd")
	if err = copyFile(vars, varsCopy); err != nil {
		return err
	}
	uidText, err := output("id", "-u", "coda-verify")
	if err != nil {
		return errors.New("dedicated verifier account is missing")
	}
	uid64, err := strconv.ParseUint(uidText, 10, 32)
	if err != nil || uid64 == 0 {
		return errors.New("invalid verifier account")
	}
	kvmInfo, err := os.Stat("/dev/kvm")
	if err != nil {
		return err
	}
	kvmStat, ok := kvmInfo.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("cannot inspect KVM access")
	}
	runtime, err := os.MkdirTemp("/run", "coda-verify-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(runtime)
	if err = os.Chown(runtime, int(uid64), int(kvmStat.Gid)); err != nil {
		return err
	}
	for _, p := range []string{raw, varsCopy} {
		if err = os.Chown(p, int(uid64), int(kvmStat.Gid)); err != nil {
			return err
		}
	}
	sock := filepath.Join(runtime, "qga.sock")
	serial := filepath.Join(vm, "serial.log")
	defer func() {
		if exists(filepath.Join(runtime, "serial.log")) {
			_ = copyFile(filepath.Join(runtime, "serial.log"), serial)
		}
	}()
	log, err := os.OpenFile(filepath.Join(vm, "qemu.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Minute)
	defer cancel()
	// Bubblewrap creates private mounts/devices/namespaces as the trusted
	// supervisor, then drops UID/GID and every capability before launching QEMU.
	args := []string{"--unshare-pid", "--unshare-net", "--unshare-ipc", "--unshare-uts", "--die-with-parent", "--new-session", "--clearenv", "--ro-bind", "/usr", "/usr", "--symlink", "usr/bin", "/bin", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib", "/lib64", "--dev", "/dev", "--dev-bind", "/dev/kvm", "/dev/kvm", "--proc", "/proc", "--tmpfs", "/tmp", "--dir", "/etc", "--ro-bind", "/etc/ld.so.cache", "/etc/ld.so.cache", "--bind", runtime, "/work", "--bind", raw, "/work/disk.raw", "--bind", varsCopy, "/work/VARS.fd", "--ro-bind", code, "/firmware.fd", "--cap-drop", "ALL", "--cap-add", "CAP_SETUID", "--cap-add", "CAP_SETGID", "--cap-add", "CAP_SETPCAP", "--chdir", "/", "/usr/bin/setpriv", "--reuid", uidText, "--regid", strconv.FormatUint(uint64(kvmStat.Gid), 10), "--clear-groups", "--bounding-set=-all", "--inh-caps=-all", "--ambient-caps=-all", "--no-new-privs", "--"}
	// Arch's modular QEMU 11.1 virtio-vga device crashes under nested KVM before
	// firmware starts. The emulated VGA device still gives the candidate a real
	// display adapter and exercises the graphical boot target without that host
	// QEMU defect.
	qemuArgs := []string{"/usr/bin/qemu-system-x86_64", "-nodefaults", "-no-user-config", "-machine", "q35,accel=kvm", "-cpu", "host", "-smp", "2", "-m", "3072", "-drive", "if=pflash,format=raw,readonly=on,file=/firmware.fd", "-drive", "if=pflash,format=raw,file=/work/VARS.fd", "-drive", "if=virtio,format=raw,file=/work/disk.raw", "-device", "VGA"}
	qemuArgs = append(qemuArgs, "-display", "none", "-serial", "file:/work/serial.log", "-device", "virtio-serial-pci", "-chardev", "socket,path=/work/qga.sock,server=on,wait=off,id=qga", "-device", "virtserialport,chardev=qga,name=org.qemu.guest_agent.0", "-netdev", "user,id=net0,restrict=on", "-device", "virtio-net-pci,netdev=net0")
	args = append(args, qemuArgs...)
	c := exec.CommandContext(ctx, "bwrap", args...)
	c.Stdout = log
	c.Stderr = log
	if err = c.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait(); close(done) }()
	defer func() { _ = c.Process.Kill(); <-done }()
	var last error
	for ctx.Err() == nil {
		select {
		case e := <-done:
			return fmt.Errorf("QEMU exited before verification: %v; see %s", e, filepath.Join(vm, "qemu.log"))
		default:
		}
		out, e := guestCommand(sock)
		if e == nil && strings.Contains(out, "CODA_VERIFIED "+d.ID+" "+nonce) {
			resultPath := filepath.Join(vm, "result.json")
			return writeJSON(resultPath, map[string]any{"deployment": d.ID, "nonce": nonce, "passed": true, "core_hash": d.CoreHash, "boot_hashes": d.BootHashes, "time": time.Now().UTC()})
		}
		last = e
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("local QEMU verification did not pass: %v; see %s", last, serial)
}

func fixtureDataSize(d Deployment) (int64, error) {
	paths := []string{Data + "/state/etc-overrides", filepath.Join(Data, "state/cores", d.StateOrCore())}
	var used int64
	for _, path := range paths {
		text, err := output("du", "-sx", "--block-size=1", path)
		if err != nil {
			return 0, err
		}
		fields := strings.Fields(text)
		if len(fields) < 1 {
			return 0, errors.New("cannot size verification state")
		}
		n, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			return 0, err
		}
		used += n
	}
	// Filesystem metadata, copied defaults and VM runtime writes need headroom.
	size := ((used + used/2 + (1 << 30) - 1) >> 30) << 30
	if size < 2<<30 {
		size = 2 << 30
	}
	return size, nil
}

func copySparse(dst io.WriteSeeker, src io.Reader) error {
	buffer := make([]byte, 1<<20)
	for {
		n, err := src.Read(buffer)
		if n > 0 {
			zero := true
			for _, b := range buffer[:n] {
				if b != 0 {
					zero = false
					break
				}
			}
			if zero {
				if _, e := dst.Seek(int64(n), io.SeekCurrent); e != nil {
					return e
				}
			} else if written, e := dst.Write(buffer[:n]); e != nil {
				return e
			} else if written != n {
				return io.ErrShortWrite
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func fixtureState(s Store, d Deployment, data string) error {
	state := filepath.Join(data, "state")
	for _, p := range []string{"etc-overrides", "etc-work", "shared/var/lib/iwd", "shared/var/lib/bluetooth", "shared/var/lib/systemd/rfkill", "shared/var/log", "cores/" + d.StateOrCore() + "/var"} {
		if err := os.MkdirAll(filepath.Join(state, p), 0755); err != nil {
			return err
		}
	}
	before, err := treeHash(Data + "/state/etc-overrides")
	if err != nil {
		return err
	}
	if err = copyTree(Data+"/state/etc-overrides", filepath.Join(state, "etc-overrides")); err != nil {
		return err
	}
	after, err := treeHash(Data + "/state/etc-overrides")
	if err != nil {
		return err
	}
	if before != after {
		return errors.New("machine configuration changed during snapshot; retry verification")
	}
	varSrc := filepath.Join(Data, "state/cores", d.StateOrCore(), "var")
	varDst := filepath.Join(state, "cores", d.StateOrCore(), "var")
	if err = run("rsync", "-aHAX", "--numeric-ids", "--exclude=/cache/", "--exclude=/log/", "--exclude=/tmp/", "--exclude=/lib/iwd/", "--exclude=/lib/bluetooth/", "--exclude=/lib/systemd/rfkill/", varSrc+"/", varDst+"/"); err != nil {
		return err
	}
	if err = copyTree(filepath.Join(Data, "state/cores", d.StateOrCore(), "accounts"), filepath.Join(state, "cores", d.StateOrCore(), "accounts")); err != nil {
		return err
	}
	if err = copyTree(filepath.Join(Data, "state/cores", d.StateOrCore(), "account-additions"), filepath.Join(state, "cores", d.StateOrCore(), "account-additions")); err != nil {
		return err
	}
	for _, p := range []string{"lib/iwd", "lib/bluetooth", "lib/systemd/rfkill", "log", "cache", "tmp"} {
		if err = os.MkdirAll(filepath.Join(varDst, p), 0755); err != nil {
			return err
		}
	}
	for _, path := range []string{filepath.Join(data, "home"), filepath.Join(data, "srv")} {
		if err = os.MkdirAll(path, 0755); err != nil {
			return err
		}
	}
	passwd, err := os.ReadFile(filepath.Join(state, "etc-overrides/passwd"))
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(passwd), "\n") {
		f := strings.Split(line, ":")
		if len(f) != 7 || !strings.HasPrefix(f[5], "/home/") {
			continue
		}
		uid, e := strconv.Atoi(f[2])
		if e != nil {
			return e
		}
		gid, e := strconv.Atoi(f[3])
		if e != nil {
			return e
		}
		home := filepath.Join(data, "home", filepath.Base(f[5]))
		if err = os.MkdirAll(home, 0700); err != nil {
			return err
		}
		if err = os.Chown(home, uid, gid); err != nil {
			return err
		}
		if uid >= 1000 && uid < 65534 {
			conf := "[terminal]\nvt = 1\n[default_session]\ncommand = \"/usr/bin/agreety --cmd /bin/bash\"\nuser = \"greeter\"\n[initial_session]\ncommand = \"/usr/local/bin/coda-hyprland\"\nuser = \"" + f[0] + "\"\n"
			if err = durableWrite(filepath.Join(state, "etc-overrides/greetd/config.toml"), []byte(conf), 0600); err != nil {
				return err
			}
		}
	}
	vmStore := Store{filepath.Join(data, "coda/update")}
	if err = vmStore.put(d); err != nil {
		return err
	}
	i, err := s.installation()
	if err != nil {
		return err
	}
	if err = writeJSON(filepath.Join(vmStore.Root, "installation.json"), i); err != nil {
		return err
	}
	return vmStore.save(State{Schema: Schema, Confirmed: d.ID})
}
