#!/usr/bin/env python3
"""Build and test signed Arch sandboxes in a new disposable local QEMU guest.

Requires an existing Coda ISO with QGA enabled. The only formatted disk is the
new qcow2 created by qemu-test.py; no host directory or block device is shared.
"""
import argparse
import importlib.util
import hashlib
from pathlib import Path
import subprocess
import time

REPO = Path(__file__).resolve().parents[3]
spec = importlib.util.spec_from_file_location("coda_qemu", REPO / "scripts/qemu-test.py")
qemu = importlib.util.module_from_spec(spec)
spec.loader.exec_module(qemu)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--iso", required=True)
    parser.add_argument("--out", default=str(REPO / "out" / time.strftime("sandbox-e2e-%Y%m%d-%H%M%S")))
    parser.add_argument("--keep-running", action="store_true")
    args = parser.parse_args()
    vm = qemu.VM(args.out)
    vm.create(args.iso, "64G", "4096", 4)
    try:
        vm.wait()
        toolroot = vm.out / "toolroot"
        subprocess.run([str(REPO / "scripts/install-sandbox.sh"), str(toolroot)], check=True)

        def run(phase, argv, timeout=600):
            print(phase, flush=True)
            rc, out, err = vm.execute(argv, timeout=timeout)
            (vm.out / (phase + ".log")).write_bytes(out + err)
            if rc:
                raise RuntimeError(f"{phase} exited {rc}; see {vm.out / (phase + '.log')}")

        run("provision", ["/bin/bash", "-euc", """
            test -b /dev/vda
            test -z "$(lsblk -n -o MOUNTPOINTS /dev/vda | tr -d '[:space:]')"
            mkfs.ext4 -F /dev/vda
            mkdir /sandbox-data
            mount /dev/vda /sandbox-data
            useradd -m -U -s /bin/bash sandbox-test
            chown sandbox-test:sandbox-test /sandbox-data
            loginctl enable-linger sandbox-test
            systemctl start user@$(id -u sandbox-test).service
            # This is dependency provisioning in the disposable live test image.
            pacman -Sy --noconfirm --needed slirp4netns xdg-dbus-proxy nftables python-gobject
            install -d /usr/local/lib/codalinux
        """])
        hashes = {name: hashlib.sha256((toolroot / "usr/local/lib/codalinux" / name).read_bytes()).hexdigest() for name in ("coda-sandbox", "coda-sandbox-init")}
        (vm.out / "binary-sha256.txt").write_text("".join(f"{value}  {name}\n" for name, value in hashes.items()))
        for name in ("coda-sandbox", "coda-sandbox-init"):
            vm.upload(toolroot / "usr/local/lib/codalinux" / name, "/usr/local/lib/codalinux/" + name)
        for script in ("network-guest.sh", "lifecycle-guest.sh", "security-guest.sh", "postgres-guest.sh"):
            vm.upload(REPO / "core/sandbox/tests" / script, "/tmp/" + script)
        run("signed-arch-install", ["/bin/bash", "-euc", """
            chmod 755 /usr/local/lib/codalinux/coda-sandbox*
            uid=$(id -u sandbox-test)
            coda() { runuser -u sandbox-test -- env HOME=/home/sandbox-test XDG_RUNTIME_DIR=/run/user/$uid DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/$uid/bus /usr/local/lib/codalinux/coda-sandbox --store /sandbox-data/store --yes "$@"; }
            coda new demo
            coda install demo curl jq
        """], 900)
        for phase in ("network", "lifecycle", "security", "postgres"):
            run(phase, ["env", "CODA_SANDBOX_E2E_DISPOSABLE=1", "bash", "/tmp/" + phase + "-guest.sh"], 900)
        (vm.out / "PASS").write_text("Signed Arch install, IPv4/IPv6 network separation, address-change revocation, lifecycle, filtered bus and transaction-failure isolation passed.\n")
        print(f"PASS: evidence in {vm.out}", flush=True)
    finally:
        if not args.keep_running:
            vm.stop()


if __name__ == "__main__":
    main()
