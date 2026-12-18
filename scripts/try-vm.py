#!/usr/bin/env python3
"""Try clinux by hand in a virtual machine with a window.

  scripts/try-vm.py new DISK_FOLDER   start from the installed disk of a desktop test
  scripts/try-vm.py install ISO       start on an empty disk, with the installer
  scripts/try-vm.py start | stop      the machine keeps its disk in build/try
  scripts/try-vm.py change            build our packages and put them in the running machine
  scripts/try-vm.py shot FILE.png     a picture of its screen
  scripts/try-vm.py simple            give a machine from `new` the easy login

A machine from `new` gets the easy login at once: the disk password is 1, and the
account is "user" with the password 1. It is for trying only, never for real use.

`change` lays the new files over /usr as a system extension, which survives restarts
of the machine. The system below it stays as it was installed. BLINUX is the
blinux folder, by default next to this repository. With HIDDEN=1 the machine
starts without its window. Where this machine's QEMU has a 3D card (virtio-vga-gl, with
virglrenderer) the machine gets one backed by the real card; GL=0 keeps the plain one.
With SCREENS=2 it has sockets for two screens; the second is plugged in
with `echo on > /sys/class/drm/card0-Virtual-2/status` in the machine. With CARDS=2
it has a second, plain graphics card (bochs-display, no 3D) with a screen of its own
(1280x800). TRY names another folder than build/try, for a second machine. With
SECURE_BOOT=1, `install` gives the machine firmware that enforces Secure Boot once the
installer has given it the machine's keys.
"""
from __future__ import annotations

import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent.parent
BLINUX = Path(os.environ.get("BLINUX", ROOT.parent / "blinux"))
ALINUX = Path(os.environ.get("ALINUX", ROOT.parent / "alinux"))
OUT = ROOT / os.environ.get("TRY", "build/try")
spec = importlib.util.spec_from_file_location("alinux_qemu", ALINUX / "scripts/qemu-test.py")
fixture = importlib.util.module_from_spec(spec)
spec.loader.exec_module(fixture)
spec = importlib.util.spec_from_file_location("alinux_settings_e2e", ALINUX / "scripts/qemu-settings-e2e.py")
tests = importlib.util.module_from_spec(spec)
spec.loader.exec_module(tests)

WINDOW = {
    # With the pointer in the window every key goes to the machine, the Super key too.
    "display": "gtk,zoom-to-fit=on,grab-on-hover=on,show-menubar=off",
    # Fixed slots: the disk must stay where the firmware found it.
    "devices": ["-device", "virtio-tablet-pci,addr=0x10", "-device", "qemu-xhci,id=usb,addr=0x12", "-audiodev", "pipewire,id=sound",
                "-device", "intel-hda,addr=0x11", "-device", "hda-output,audiodev=sound"],
}

# Runs in the machine. $1 is the package's files.
APPLY = r'''
set -e
tree=/var/lib/extensions/clinux-try
rm -rf $tree.new; mkdir -p $tree.new/usr/lib/extension-release.d
tar -xf /run/clinux-try.tar -C $tree.new usr; rm /run/clinux-try.tar
echo ID=_any > $tree.new/usr/lib/extension-release.d/extension-release.clinux-try
rm -rf $tree; mv $tree.new $tree
systemd-sysext unmerge 2>&1; systemd-sysext merge 2>&1
# What the package manager would do after an installation.
if glib-compile-schemas --targetdir=$tree/usr/share/glib-2.0/schemas /usr/share/glib-2.0/schemas; then systemd-sysext unmerge 2>&1; systemd-sysext merge 2>&1; fi
systemctl enable systemd-sysext.service 2>&1
systemctl daemon-reload
systemd-tmpfiles --create clinux.conf 2>&1 || true
pkill -x clinux-shell || true
'''

# Runs in the machine: the desktop test's login becomes the easy one. The old disk
# password comes on standard input.
SIMPLE = r'''
set -e
old=$(cat)
for disk in $(blkid -t TYPE=crypto_LUKS -o device); do
    printf %s "$old" > /run/clinux-old; printf 1 > /run/clinux-new
    cryptsetup luksChangeKey --batch-mode --key-file=/run/clinux-old $disk /run/clinux-new || echo "The disk password of $disk was not changed."
    rm -f /run/clinux-old /run/clinux-new
done
if id ann >/dev/null 2>&1; then
    loginctl terminate-user ann 2>/dev/null || true
    for i in $(seq 20); do pgrep -u ann >/dev/null || break; sleep 0.5; done
    pkill -9 -u ann || true; sleep 1
    usermod -l user -d /home/user -m ann
    groupmod -n user ann
    sed -i 's/^ann:/user:/' /etc/subuid /etc/subgid
    if [ -f /var/lib/clinux-login/last ]; then sed -i 's/\bann\b/user/' /var/lib/clinux-login/last; fi
fi
echo user:1 | chpasswd
echo "The disk password is 1; the account is user, password 1."
'''


def simplify(vm):
    code, out, err = vm.execute(["/bin/bash", "-c", SIMPLE], data=tests.PASSWORD.encode())
    print((out + err).decode(errors="replace").strip())
    if code:
        sys.exit(code)


if os.environ.get("HIDDEN"):
    WINDOW["display"] = "none"
    WINDOW["devices"] = WINDOW["devices"][:4]


def offers(kind, name):
    """Whether this machine's QEMU has a device or a display of that name."""
    found = subprocess.run(["qemu-system-x86_64", f"-{kind}", "help"], capture_output=True, text=True).stdout
    return f'"{name}"' in found or f"\n{name}\n" in found


# A 3D card backed by this machine's graphics card, where QEMU has one: the display then
# paints with the card, as on real hardware. GL=0 keeps the plain one.
video = "virtio-vga"
if os.environ.get("GL", "1") != "0" and offers("device", "virtio-vga-gl"):
    if WINDOW["display"] == "none" and offers("display", "egl-headless"):
        video, WINDOW["display"] = "virtio-vga-gl", "egl-headless"
    elif WINDOW["display"] != "none":
        video, WINDOW["display"] = "virtio-vga-gl", WINDOW["display"] + ",gl=on"
# The card sits behind a PCIe port, which takes the card's old slot (the disk keeps its
# own), so that it can keep what it shows over sleep: on the bus itself it is reset when
# the machine sleeps and forgets every picture the display gave it.
WINDOW["video"] = "pcie-root-port,id=video-port,bus=pcie.0,chassis=9,addr=0x1"
WINDOW["devices"] = WINDOW["devices"] + ["-device", f"{video},id=video,max_outputs={int(os.environ.get('SCREENS', 1))},"
                                         "xres=1920,yres=1080,bus=video-port,x-pcie-pm-no-soft-reset=on"]
if os.environ.get("CARDS", "1") == "2":
    WINDOW["devices"] = WINDOW["devices"] + ["-device", "bochs-display,id=video2,xres=1280,yres=800,addr=0x13"]


def configure(vm, **more):
    path = vm.out / "vm.json"
    path.write_text(json.dumps(json.loads(path.read_text()) | WINDOW | more, indent=2) + "\n")


def main():
    if len(sys.argv) < 2 or sys.argv[1] not in ("new", "install", "start", "stop", "change", "shot", "simple"):
        sys.exit(__doc__)
    command, vm = sys.argv[1], fixture.VM(OUT)
    if command in ("new", "install"):
        if OUT.exists():
            sys.exit(f"{OUT} exists: stop the machine and remove the folder first")
        source = Path(sys.argv[2]).resolve(strict=True)
    if command == "new":
        OUT.mkdir(mode=0o700)
        for name in ("disk.qcow2", "OVMF_VARS.fd"):
            subprocess.run(["cp", "--reflink=auto", source / name, OUT / name], check=True)
        runtime = tempfile.mkdtemp(prefix="clinux-try-")
        shutil.copyfile(source / "vm.json", OUT / "vm.json")
        configure(vm, runtime=runtime, qga=runtime + "/qga.sock", qmp=runtime + "/qmp.sock", cpus=6)
        vm = tests.Settings(OUT).vm  # it types the test's disk password once
        vm.start()
        vm.wait()
        simplify(vm)
    elif command == "install":
        # create() starts the machine, so give it the window first.
        begin, vm.start = vm.start, lambda iso: (configure(vm), begin(iso=iso))
        vm.secure_boot = os.environ.get("SECURE_BOOT") == "1"
        vm.create(str(source), "64G", "6G", 6)
    elif command == "start":
        Path(vm.config()["runtime"]).mkdir(mode=0o700, exist_ok=True)
        configure(vm)
        vm.start()
    elif command == "simple":
        simplify(vm)
    elif command == "stop":
        vm.stop()
    elif command == "shot":
        vm.rpc(qmp=True).call("screendump", {"filename": str(Path(sys.argv[2]).resolve()), "format": "png"})
    elif command == "change":
        packages = OUT / "packages"
        subprocess.run([ROOT / "scripts/build-packages.sh"], check=True, env=os.environ | {"CLINUX_PACKAGES": str(packages)})
        subprocess.run([BLINUX / "scripts/build-packages.sh"], check=True)
        files, tar = OUT / "files", OUT / "files.tar"
        shutil.rmtree(files, ignore_errors=True)
        files.mkdir()
        ours = ("system-sandbox-", "system-update-", "system-config-")
        for package in [*packages.glob("*.pkg.tar.zst"), *(BLINUX / "build/repository").glob("*.pkg.tar.zst")]:
            if package.parent == packages or package.name.startswith(ours):
                subprocess.run(["tar", "-xf", package, "-C", files, "usr"], check=True)
        subprocess.run(["tar", "-cf", tar, "--owner=0", "--group=0", "-C", files, "usr"], check=True)
        vm.upload(tar, "/run/clinux-try.tar")
        code, out, err = vm.execute(["/bin/bash", "-c", APPLY])
        print((out + err).decode(errors="replace").strip())
        if code:
            sys.exit(code)
        print("The new files are in. The panel has restarted; the rest shows after logging out and in.")


if __name__ == "__main__":
    main()
