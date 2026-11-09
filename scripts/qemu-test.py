#!/usr/bin/env python3
"""Disposable local QEMU fixture and QGA transport for Coda integration tests.

No host block devices are accepted. The output directory owns a newly created
qcow2 disk, firmware variables and logs. Boot an ISO to provision it, then use
boot-disk to test the installed system. No host directory is exposed to guests.
"""
from __future__ import annotations

import argparse
import base64
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import uuid


class RPC:
    def __init__(self, path: str, qmp: bool = False, timeout: float = 30):
        self.path, self.qmp, self.timeout = path, qmp, timeout

    def call(self, command: str, arguments: dict | None = None):
        with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as sock:
            sock.settimeout(self.timeout)
            sock.connect(self.path)
            stream = sock.makefile("rwb", buffering=0)

            def read():
                while True:
                    line = stream.readline(32 * 1024 * 1024)
                    if not line:
                        raise RuntimeError("guest connection closed")
                    if len(line) >= 32 * 1024 * 1024:
                        raise RuntimeError("guest response exceeds transport limit")
                    try:
                        return json.loads(line.lstrip(b"\xff"))
                    except ValueError:
                        continue

            def send(name, args):
                ident = uuid.uuid4().hex
                stream.write(json.dumps({"execute": name, "arguments": args or {}, "id": ident}).encode() + b"\n")
                # The QGA protocol deliberately sends no reply for shutdown.
                if name == "guest-shutdown":
                    return None
                while True:
                    reply = read()
                    if reply.get("id") != ident:
                        continue
                    if "error" in reply:
                        raise RuntimeError(f"{name}: {reply['error']}")
                    return reply.get("return")

            if self.qmp:
                if "QMP" not in read():
                    raise RuntimeError("QMP greeting missing")
                send("qmp_capabilities", {})
            else:
                # Clear a partial request from a previous disconnected client.
                stream.write(b"\xff")
                send("guest-sync-delimited", {"id": time.monotonic_ns()})
            return send(command, arguments)


class VM:
    def __init__(self, out: str | Path):
        self.out = Path(out).resolve()

    def config(self):
        return json.loads((self.out / "vm.json").read_text())

    def rpc(self, qmp=False):
        cfg = self.config()
        return RPC(cfg["qmp" if qmp else "qga"], qmp=qmp)

    def create(self, iso: str, size: str, ram: str, cpus: int):
        iso_path = Path(iso).resolve(strict=True)
        if not iso_path.is_file():
            raise RuntimeError("ISO must be a regular file")
        self.out.mkdir(parents=True, exist_ok=False)
        os.chmod(self.out, 0o700)
        runtime = tempfile.mkdtemp(prefix="coda-qemu-")
        firmware = None
        for directory in ("/usr/share/edk2/x64", "/usr/share/edk2-ovmf/x64", "/usr/share/OVMF"):
            for suffix in (".4m.fd", "_4M.fd", ".fd"):
                code, variables = (Path(directory) / ("OVMF_" + kind + suffix) for kind in ("CODE", "VARS"))
                if code.is_file() and variables.is_file():
                    firmware = (code, variables)
                    break
            if firmware:
                break
        if not firmware:
            raise RuntimeError("OVMF firmware is required")
        shutil.copyfile(firmware[1], self.out / "OVMF_VARS.fd")
        subprocess.run(["qemu-img", "create", "-f", "qcow2", str(self.out / "disk.qcow2"), size], check=True)
        cfg = {"iso": str(iso_path), "firmware": str(firmware[0]), "ram": ram, "cpus": cpus,
               "runtime": runtime, "qga": runtime + "/qga.sock", "qmp": runtime + "/qmp.sock"}
        (self.out / "vm.json").write_text(json.dumps(cfg, indent=2) + "\n")
        self.start(iso=True)

    def start(self, iso=False):
        cfg = self.config()
        if self.running():
            raise RuntimeError("test VM is already running")
        for key in ("qga", "qmp"):
            Path(cfg[key]).unlink(missing_ok=True)
        (self.out / "qemu.pid").unlink(missing_ok=True)
        drive_path = str(self.out / "disk.qcow2")
        if not Path(drive_path).is_file():
            raise RuntimeError("test disk must be a regular file")
        args = ["qemu-system-x86_64", "-name", "coda-generation-test", "-machine", "q35,accel=kvm",
                "-cpu", "host", "-smp", str(cfg["cpus"]), "-m", cfg["ram"],
                "-drive", f"if=pflash,format=raw,readonly=on,file={cfg['firmware']}",
                "-drive", f"if=pflash,format=raw,file={self.out / 'OVMF_VARS.fd'}",
                "-drive", f"if=virtio,format=qcow2,cache=writeback,file={drive_path}",
                "-device", "virtio-vga", "-display", "none", "-device", "virtio-serial-pci",
                "-chardev", f"socket,path={cfg['qga']},server=on,wait=off,id=qga0",
                "-device", "virtserialport,chardev=qga0,name=org.qemu.guest_agent.0",
                "-netdev", "user,id=net0", "-device", "virtio-net-pci,netdev=net0",
                "-device", "i6300esb", "-watchdog-action", "reset",
                "-serial", f"file:{self.out / ('serial-iso.log' if iso else 'serial-disk.log')}",
                "-qmp", f"unix:{cfg['qmp']},server=on,wait=off",
                "-pidfile", str(self.out / "qemu.pid"), "-daemonize"]
        if iso:
            args += ["-cdrom", cfg["iso"], "-boot", "order=d"]
        else:
            args += ["-boot", "order=c"]
        (self.out / "qemu-command.json").write_text(json.dumps(args, indent=2) + "\n")
        subprocess.run(args, check=True)

    def running(self):
        try:
            self.rpc(qmp=True).call("query-status")
            return True
        except (OSError, RuntimeError):
            return False

    def wait(self, timeout=240):
        deadline = time.monotonic() + timeout
        last = ""
        while time.monotonic() < deadline:
            try:
                self.rpc().call("guest-ping")
                return
            except (OSError, RuntimeError) as err:
                last = str(err)
                time.sleep(1)
        raise RuntimeError(f"QGA did not become ready: {last}; see serial logs in {self.out}")

    def execute(self, args, data=None, timeout=600):
        payload = {"path": args[0], "arg": args[1:], "capture-output": True}
        if data is not None:
            payload["input-data"] = base64.b64encode(data).decode()
        pid = self.rpc().call("guest-exec", payload)["pid"]
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            result = self.rpc().call("guest-exec-status", {"pid": pid})
            if result.get("exited"):
                if result.get("out-truncated") or result.get("err-truncated"):
                    raise RuntimeError("QGA output truncated; redirect guest logs to files")
                return (result.get("exitcode", 128 + result.get("signal", 0)),
                        base64.b64decode(result.get("out-data", "")),
                        base64.b64decode(result.get("err-data", "")))
            time.sleep(0.5)
        raise RuntimeError(f"guest command PID {pid} timed out; it may still be running")

    def upload(self, local, guest):
        handle = self.rpc().call("guest-file-open", {"path": guest, "mode": "wb"})
        try:
            with open(local, "rb") as source:
                while chunk := source.read(128 * 1024):
                    offset = 0
                    while offset < len(chunk):
                        result = self.rpc().call("guest-file-write", {"handle": handle,
                            "buf-b64": base64.b64encode(chunk[offset:]).decode()})
                        if result["count"] <= 0:
                            raise RuntimeError("guest file write made no progress")
                        offset += result["count"]
            self.rpc().call("guest-file-flush", {"handle": handle})
        finally:
            self.rpc().call("guest-file-close", {"handle": handle})

    def stop(self):
        if not self.running():
            return
        try:
            self.rpc().call("guest-shutdown")
        except (OSError, RuntimeError):
            self.rpc(qmp=True).call("system_powerdown")
        deadline = time.monotonic() + 45
        while self.running() and time.monotonic() < deadline:
            time.sleep(0.5)
        if self.running():
            self.rpc(qmp=True).call("quit")

    def download(self, guest, local):
        handle = self.rpc().call("guest-file-open", {"path": guest, "mode": "rb"})
        try:
            with open(local, "xb") as destination:
                while True:
                    result = self.rpc().call("guest-file-read", {"handle": handle, "count": 128 * 1024})
                    destination.write(base64.b64decode(result.get("buf-b64", "")))
                    if result.get("eof"):
                        break
                    if result.get("count", 0) <= 0:
                        raise RuntimeError("guest file read made no progress")
        finally:
            self.rpc().call("guest-file-close", {"handle": handle})


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", required=True)
    sub = parser.add_subparsers(dest="command", required=True)
    start = sub.add_parser("start")
    start.add_argument("--iso", required=True)
    start.add_argument("--disk-size", default="64G")
    start.add_argument("--ram", default="12G")
    start.add_argument("--cpus", type=int, default=4)
    sub.add_parser("boot-disk")
    wait = sub.add_parser("wait")
    wait.add_argument("--timeout", type=int, default=240)
    exe = sub.add_parser("exec")
    exe.add_argument("--timeout", type=int, default=600)
    exe.add_argument("--script", action="store_true", help="read Bash script from stdin")
    exe.add_argument("argv", nargs=argparse.REMAINDER)
    up = sub.add_parser("upload")
    up.add_argument("local")
    up.add_argument("guest")
    down = sub.add_parser("download")
    down.add_argument("guest")
    down.add_argument("local")
    sub.add_parser("reboot")
    sub.add_parser("stop")
    sub.add_parser("status")
    args = parser.parse_args()
    vm = VM(args.out)
    if args.command == "start":
        vm.create(args.iso, args.disk_size, args.ram, args.cpus)
    elif args.command == "boot-disk":
        vm.stop()
        vm.start()
    elif args.command == "wait":
        vm.wait(args.timeout)
    elif args.command == "exec":
        argv = args.argv[1:] if args.argv[:1] == ["--"] else args.argv
        if args.script:
            argv, data = ["/bin/bash", "-se"], sys.stdin.buffer.read()
        else:
            data = None
        if not argv:
            parser.error("exec requires a command or --script")
        code, stdout, stderr = vm.execute(argv, data, args.timeout)
        sys.stdout.buffer.write(stdout)
        sys.stderr.buffer.write(stderr)
        return code
    elif args.command == "upload":
        vm.upload(args.local, args.guest)
    elif args.command == "stop":
        vm.stop()
    elif args.command == "reboot":
        vm.rpc().call("guest-shutdown", {"mode": "reboot"})
    elif args.command == "download":
        vm.download(args.guest, args.local)
    elif args.command == "status":
        print(json.dumps(vm.rpc(qmp=True).call("query-status")))
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, RuntimeError, subprocess.CalledProcessError) as exc:
        print(f"qemu-test: {exc}", file=sys.stderr)
        sys.exit(1)
