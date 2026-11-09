#!/usr/bin/env python3
"""Fresh complete-system installation and real Arch A/B update in disposable local QEMU.

Requires a local Coda ISO with QGA, KVM (including nested KVM inside the guest),
OVMF, Go and the core payload build dependencies. Only a newly created regular
qcow2 file is exposed as /dev/vda. No host folders or block devices are shared.
Archive dates must contain different kernel versions to exercise a real update.
"""
from __future__ import annotations

import argparse
import datetime
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import secrets
import signal
import shutil
import subprocess
import sys
import tarfile
import time

ROOT = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location("coda_qemu_fixture", ROOT / "scripts/qemu-test.py")
fixture = importlib.util.module_from_spec(spec)
spec.loader.exec_module(fixture)


def sha256(path):
    digest = hashlib.sha256()
    with open(path, "rb") as stream:
        while chunk := stream.read(1024 * 1024):
            digest.update(chunk)
    return digest.hexdigest()


def archive_mirror(date):
    return "Server = https://archive.archlinux.org/repos/" + date.strftime("%Y/%m/%d") + "/$repo/os/$arch\n"


# This program is uploaded and runs only inside the freshly provisioned guest.
# Credential values stay in the guest; only fingerprints are returned.
GUEST_SNAPSHOT = r'''
import hashlib,json,os,pwd,stat,subprocess,sys
from pathlib import Path
mode,user,marker=sys.argv[1:]
account=pwd.getpwnam(user)
def digest(data): return hashlib.sha256(data).hexdigest()
paths=[Path(account.pw_dir)/'.coda-e2e-home',Path('/etc/coda/e2e-persistent.conf'),
       Path('/var/lib/iwd/coda-e2e-'+marker+'.psk'),Path('/var/lib/bluetooth/coda-e2e-marker'),
       Path('/var/lib/systemd/rfkill/coda-e2e-marker')]
if mode=='seed':
    for p in paths:
        p.parent.mkdir(parents=True,exist_ok=True)
        text=marker+'\n'
        if p.suffix=='.psk': text='[Security]\nPassphrase='+marker+'\n[Settings]\nAutoConnect=false\n'
        with p.open('x') as stream: stream.write(text)
        p.chmod(0o600 if p.suffix=='.psk' else 0o644)
        if p.parent==Path(account.pw_dir): os.chown(p,account.pw_uid,account.pw_gid)
result={'uid':account.pw_uid,'gid':account.pw_gid,'files':{}}
for p in paths+[Path('/etc/machine-id')]:
    info=p.stat()
    result['files'][str(p)]={'sha256':digest(p.read_bytes()),'uid':info.st_uid,'gid':info.st_gid,'mode':stat.S_IMODE(info.st_mode)}
for filename in ('passwd','shadow','subuid','subgid'):
    lines=[line for line in Path('/etc',filename).read_text().splitlines() if line.split(':',1)[0]==user]
    assert len(lines)==1,'missing or duplicate user identity in '+filename
    result[filename]=digest(lines[0].encode())
cmdline=dict(x.split('=',1) for x in Path('/proc/cmdline').read_text().split() if '=' in x)
state=json.loads(Path('/coda/data/coda/update/state.json').read_text())
deployment=json.loads(Path('/coda/data/coda/update/deployments',cmdline['coda.deployment']+'.json').read_text())
running={'deployment':deployment['id'],'core':deployment['core'],'kernel':os.uname().release,
         'slot':deployment['slot'],'package_inventory':digest(subprocess.check_output(['pacman','-Q']))}
print(json.dumps({'persistent':result,'running':running,'state':state,'deployment':deployment}))
'''

COPY_CACHE = r'''
import hashlib,json,subprocess
from pathlib import Path
mount=Path('/mnt/coda-e2e-cache')
mount.mkdir(exist_ok=True)
assert subprocess.check_output(['blkid','-s','LABEL','-o','value','/dev/vda4'],text=True).strip()=='coda-data'
subprocess.run(['mount','/dev/vda4',str(mount)],check=True)
try:
    dest=mount/'cache/arch';dest.mkdir(parents=True,exist_ok=True)
    count=0
    manifest=mount/'coda/update/initial-transaction/archives.json'
    for name,want in json.loads(manifest.read_text()).items():
        assert Path(name).name==name
        source=dest/name
        h=hashlib.sha256()
        with source.open('rb') as stream:
            while chunk:=stream.read(1024*1024): h.update(chunk)
        assert h.hexdigest()==want,'cache changed after authenticated install'
        assert Path(str(source)+'.sig').is_file(),'missing authenticated archive signature'
        count+=1
    assert count>0,'no verified install archives found'
    subprocess.run(['sync','-f',str(mount)],check=True)
    print(json.dumps({'retained_archives':count}))
finally:
    subprocess.run(['umount',str(mount)],check=True)
'''

# Run only against the disposable /dev/vda owned by this harness. Removing this
# deployment marker makes the candidate fail in the initramfs before it can
# mount persistent state, which exercises the firmware one-shot fallback.
BREAK_CANDIDATE = r'''
set -euo pipefail
pending="$1"
partuuid="$2"
slot="$3"
test "$slot" = a -o "$slot" = b
device="$(readlink -f "/dev/disk/by-partuuid/$partuuid")"
test -b "$device"
test "$(lsblk -dn -o PKNAME "$device" | xargs)" = vda
test "$(blkid -s LABEL -o value "$device")" = "coda-$slot"
test "$(readlink -f "$(findmnt -n -o SOURCE /)")" != "$device"
actual="$(python3 -c 'import json,sys; print(json.load(open("/coda/data/coda/update/state.json"))["pending"])')"
test "$actual" = "$pending"
mountpoint="$(mktemp -d /run/coda-failed-trial.XXXXXX)"
cleanup() { mountpoint -q "$mountpoint" && umount "$mountpoint"; rmdir "$mountpoint"; }
trap cleanup EXIT
mount "$device" "$mountpoint"
test -f "$mountpoint/usr/lib/coda/data-partuuid"
mv "$mountpoint/usr/lib/coda/data-partuuid" \
   "$mountpoint/usr/lib/coda/data-partuuid.e2e-broken"
sync -f "$mountpoint"
test ! -e "$mountpoint/usr/lib/coda/data-partuuid"
umount "$mountpoint"
rmdir "$mountpoint"
trap - EXIT
echo "deliberately broke disposable candidate $pending on $device"
'''


class Harness:
    def __init__(self, args):
        self.args = args
        self.out = args.out.resolve()
        self.vm = fixture.VM(self.out)
        self.started = False
        self.phase = "setup"
        self.marker = secrets.token_hex(16)
        self.password = secrets.token_urlsafe(32)

    def note(self, phase):
        self.phase = phase
        print("coda-generation-e2e:", phase, flush=True)

    def write_json(self, name, value):
        (self.out / name).write_text(json.dumps(value, indent=2) + "\n")

    def guest(self, args, data=None, timeout=120):
        code, stdout, stderr = self.vm.execute(args, data=data, timeout=timeout)
        if code:
            raise RuntimeError(f"{self.phase}: guest command failed ({code}): " + stderr.decode(errors="replace")[-4000:])
        return stdout

    def python(self, source, *args, timeout=120):
        return self.guest(["/usr/bin/python3", "-c", source, *args], timeout=timeout)

    def download(self, remote, name, optional=False):
        target = self.out / name
        temporary = target.with_name(target.name + ".partial")
        try:
            self.vm.download(remote, temporary)
            temporary.replace(target)
        except (OSError, RuntimeError):
            temporary.unlink(missing_ok=True)
            if not optional:
                raise

    def logged(self, command, name, stdin=None, timeout=120):
        remote = "/tmp/coda-e2e-" + name
        # Arguments remain positional: neither archive dates nor passwords are
        # interpolated into shell source. Password data is only process stdin.
        argv = ["/bin/bash", "-c", 'log=$1; shift; exec "$@" >"$log" 2>&1', "coda-e2e", remote, *command]
        try:
            self.guest(argv, data=stdin, timeout=timeout)
        finally:
            self.download(remote, name, optional=True)

    def mirror(self, date):
        self.python("import pathlib,sys; p=pathlib.Path('/etc/pacman.d/mirrorlist'); p.write_text(sys.argv[1]); p.chmod(0o644)", archive_mirror(date))

    def snapshot(self, mode, name):
        data = json.loads(self.python(GUEST_SNAPSHOT, mode, self.args.user, self.marker))
        self.write_json(name, data)
        return data

    def check_password(self):
        source = r'''
import ctypes,ctypes.util,hmac,sys
from pathlib import Path
entry=next(line.split(':')[1] for line in Path('/etc/shadow').read_text().splitlines() if line.split(':',1)[0]==sys.argv[1])
assert entry and entry[0] not in ('!','*'),'installed account password is locked'
library=ctypes.util.find_library('crypt')
assert library,'password verifier unavailable'
crypt=ctypes.CDLL(library).crypt
crypt.argtypes=[ctypes.c_char_p,ctypes.c_char_p];crypt.restype=ctypes.c_char_p
password=sys.stdin.buffer.read().rstrip(b'\n')
actual=crypt(password,entry.encode())
assert actual and hmac.compare_digest(actual,entry.encode()),'installed password differs from supplied credential'
print('Supplied account password verified without exposing its value.')
'''
        self.guest(["/usr/bin/python3", "-c", source, self.args.user], data=(self.password + "\n").encode())

    def wait_healthy(self):
        deadline = time.monotonic() + self.args.boot_timeout
        probe = r'''
import json,sys
from pathlib import Path
try:
    cmd=dict(x.split('=',1) for x in Path('/proc/cmdline').read_text().split() if '=' in x)
    state=json.loads(Path('/coda/data/coda/update/state.json').read_text())
    d=json.loads(Path('/coda/data/coda/update/deployments',cmd['coda.deployment']+'.json').read_text())
    sys.exit(0 if state['confirmed']==d['id'] and not state.get('pending') and d.get('physical_healthy') else 1)
except (OSError,ValueError,KeyError): sys.exit(1)
'''
        while time.monotonic() < deadline:
            try:
                code, _, _ = self.vm.execute(["/usr/bin/python3", "-c", probe], timeout=20)
                if code == 0:
                    return
            except (OSError, RuntimeError):
                pass
            time.sleep(2)
        raise RuntimeError("boot health did not automatically confirm the running deployment")

    def boot_disk(self, previous):
        self.vm.stop()
        serial = self.out / "serial-disk.log"
        if serial.is_file():
            shutil.copyfile(serial, self.out / ("serial-" + previous + ".log"))
        self.vm.start()
        self.vm.wait(self.args.boot_timeout)
        self.wait_healthy()

    def check(self, slot, name):
        self.vm.upload(ROOT / "scripts/check-installed-core.py", "/tmp/coda-check-installed.py")
        result = json.loads(self.guest(["/usr/bin/python3", "/tmp/coda-check-installed.py", "--user", self.args.user, "--slot", slot], timeout=180))
        self.write_json(name, result)
        return result

    def artifacts(self):
        try:
            self.guest(["/bin/bash", "-c", "journalctl -b --no-pager -u coda-update-health.service -u coda-update-watchdog.service -u system-config-apply.service >/tmp/coda-e2e-services.log"], timeout=30)
            self.download("/tmp/coda-e2e-services.log", "services-" + self.phase + ".log", optional=True)
            self.download("/coda/data/coda/update/state.json", "final-state.json", optional=True)
        except (OSError, RuntimeError):
            pass

    def run(self):
        self.note("boot-live-iso")
        self.vm.create(str(self.args.iso), self.args.disk_size, self.args.ram, self.args.cpus)
        self.started = True
        password_path = self.out / "account-password"
        with os.fdopen(os.open(password_path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as f:
            f.write(self.password + "\n")
        self.write_json("fixtures.json", {"baseline": str(self.args.baseline_date), "update": str(self.args.update_date),
                                         "user": self.args.user, "iso": str(self.args.iso), "iso_sha256": sha256(self.args.iso)})
        self.vm.wait(self.args.boot_timeout)
        self.python("import pathlib,subprocess; assert 'ID=codalinux' in pathlib.Path('/etc/os-release').read_text(); assert subprocess.check_output(['systemd-detect-virt','--vm'],text=True).strip() in ('qemu','kvm'); assert subprocess.check_output(['lsblk','-dn','-o','TYPE','/dev/vda'],text=True).strip()=='disk'; assert pathlib.Path('/dev/kvm').exists(), 'nested KVM is required for local update verification'")

        self.note("stage-core-payload")
        payload = self.out / "payload"
        with (self.out / "payload-build.log").open("wb") as log:
            subprocess.run([str(ROOT / "scripts/stage-core-payload.sh"), str(payload)], cwd=ROOT, check=True, stdout=log, stderr=subprocess.STDOUT)
        archive = self.out / "payload.tar.gz"
        def root_owned(info):
            info.uid = info.gid = 0
            info.uname = info.gname = "root"
            return info
        with tarfile.open(archive, "w:gz", dereference=False) as tar:
            # Do not include '.' metadata: extracting must not alter guest /.
            for path in sorted(payload.iterdir()):
                tar.add(path, arcname=path.name, filter=root_owned)
        self.write_json("payload.json", {"sha256": sha256(archive)})
        self.vm.upload(archive, "/tmp/coda-e2e-payload.tar.gz")
        self.guest(["/bin/bash", "-se"], data=b"systemctl stop greetd.service system-config-apply.service || true\ntar --no-same-owner -C / -xzf /tmp/coda-e2e-payload.tar.gz\nsystemctl daemon-reload\n")
        self.mirror(self.args.baseline_date)

        self.note("fresh-arch-install")
        self.logged(["/usr/local/bin/coda-install", "--disk", "/dev/vda", "--user", self.args.user,
                     "--yes", "--from-arch", "--password-stdin"], "install.log",
                    stdin=(self.password + "\n").encode(), timeout=self.args.install_timeout)
        self.write_json("retained-cache.json", json.loads(self.python(COPY_CACHE, timeout=300)))

        self.note("first-boot-slot-a")
        self.boot_disk("installer")
        baseline = self.check("a", "first-boot.json")
        self.check_password()
        self.vm.upload(ROOT / "core/system-config/scripts/guest-auth-check.py", "/tmp/coda-guest-auth-check.py")
        self.logged(["/usr/bin/python3", "/tmp/coda-guest-auth-check.py", "--guest"], "installed-auth.log", timeout=240)
        before = self.snapshot("seed", "before-update.json")
        self.mirror(self.args.update_date)

        self.note("prepare-and-verify-slot-b")
        self.logged(["/usr/local/bin/coda-update", "--yes"],
                    "update.log", timeout=self.args.update_timeout)
        scheduled = self.snapshot("check", "scheduled.json")
        assert scheduled["persistent"] == before["persistent"], "preparing update changed persistent identity/data"
        assert scheduled["running"] == before["running"], "preparing update changed live kernel/core/package database"
        state = scheduled["state"]
        pending = state.get("pending")
        assert pending and pending != baseline["deployment"] and state["confirmed"] == baseline["deployment"], "candidate was not scheduled while keeping the running default"
        assert re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,95}", pending)
        self.download("/coda/data/coda/update/deployments/" + pending + ".json", "candidate.json")
        candidate = json.loads((self.out / "candidate.json").read_text())
        assert candidate["verified"] and not candidate["physical_healthy"] and candidate["slot"] == "b", "candidate bypassed trial health"
        assert candidate["kernel"] != baseline["kernel"], "archive dates did not produce a different kernel; choose dates spanning a kernel update"
        verify_dir = "/coda/data/coda/update/operations/" + pending + "/verify/"
        for name in ("result.json", "qemu.log", "serial.log"):
            self.download(verify_dir + name, "verification-" + name)
        verification = json.loads((self.out / "verification-result.json").read_text())
        assert verification["passed"] and verification["deployment"] == pending, "local QEMU verification evidence does not match the scheduled deployment"
        code, stdout, stderr = self.vm.execute(["/usr/local/bin/coda-update", "--yes"], timeout=60)
        (self.out / "second-core-refusal.log").write_bytes(stdout + stderr)
        assert code != 0, "second core update was allowed to overwrite a pending candidate"
        after_refusal = self.snapshot("check", "after-refusal.json")
        assert after_refusal["state"]["pending"] == pending and after_refusal["state"]["confirmed"] == baseline["deployment"], "refused update changed boot selection"

        self.note("trial-boot-and-auto-confirm-slot-b")
        self.boot_disk("slot-a")
        trial = self.check("b", "confirmed-slot-b.json")
        retained = self.snapshot("check", "after-update.json")
        self.check_password()
        assert trial["deployment"] == pending and trial["kernel"] == candidate["kernel"], "booted a different candidate"
        assert retained["persistent"] == before["persistent"], "update lost credentials, ownership or persistent data"
        assert retained["state"].get("fallback") == baseline["deployment"], "confirmed update lost the previous fallback"

        self.note("reboot-confirmed-default")
        self.boot_disk("slot-b-trial")
        final = self.check("b", "confirmed-default.json")
        assert final["deployment"] == pending, "automatic confirmation did not persist across reboot"
        assert self.snapshot("check", "final-snapshot.json")["persistent"] == before["persistent"], "confirmed reboot lost persistent data"

        self.note("prepare-deliberately-failed-trial")
        self.logged(["/usr/local/bin/coda-update", "--yes"],
                    "fallback-update.log", timeout=self.args.update_timeout)
        failed_scheduled = self.snapshot("check", "fallback-scheduled.json")
        failed_pending = failed_scheduled["state"].get("pending")
        assert failed_pending and failed_pending != pending, "fallback fixture candidate was not scheduled"
        assert failed_scheduled["state"]["confirmed"] == pending, "known-good default changed before failed trial"
        assert re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,95}", failed_pending)
        self.download("/coda/data/coda/update/deployments/" + failed_pending + ".json", "fallback-candidate.json")
        failed_candidate = json.loads((self.out / "fallback-candidate.json").read_text())
        assert failed_candidate["verified"] and not failed_candidate["physical_healthy"], "failed-trial fixture bypassed local verification"
        assert failed_candidate["slot"] != final["slot"], "failed-trial fixture targeted the running slot"
        failed_verify_dir = "/coda/data/coda/update/operations/" + failed_pending + "/verify/"
        for name in ("result.json", "qemu.log", "serial.log"):
            self.download(failed_verify_dir + name, "fallback-verification-" + name)
        failed_verification = json.loads((self.out / "fallback-verification-result.json").read_text())
        assert failed_verification["passed"] and failed_verification["deployment"] == failed_pending
        self.guest(["/bin/bash", "-se", "--", failed_pending, failed_candidate["partuuid"], failed_candidate["slot"]],
                   data=BREAK_CANDIDATE.encode())

        self.note("automatic-fallback-from-broken-trial")
        self.boot_disk("confirmed-before-failed-trial")
        shutil.copyfile(self.out / "serial-disk.log", self.out / "serial-failed-trial.log")
        serial = (self.out / "serial-failed-trial.log").read_bytes()
        assert b"Coda state could not be mounted. Rebooting to the protected fallback." in serial
        fallback = self.check(final["slot"], "fallback-confirmed.json")
        after_fallback = self.snapshot("check", "after-fallback.json")
        assert fallback["deployment"] == pending, "failed trial did not return to the confirmed deployment"
        assert after_fallback["persistent"] == before["persistent"], "failed trial changed persistent identity/data"
        failed_state = after_fallback["state"]
        assert not failed_state.get("pending"), "failed candidate remained pending after fallback"
        assert failed_state["confirmed"] == pending, "failed candidate replaced the confirmed deployment"
        assert failed_state["operation"]["id"] == failed_pending and failed_state["operation"]["phase"] == "failed"

        self.note("reboot-confirmed-default-after-fallback")
        self.boot_disk("failed-trial-and-fallback")
        fallback_final = self.check(final["slot"], "fallback-confirmed-default.json")
        assert fallback_final["deployment"] == pending, "fallback did not remain the durable default"
        assert self.snapshot("check", "after-fallback-reboot.json")["persistent"] == before["persistent"]
        self.write_json("result.json", {"result": "passed", "baseline": baseline, "confirmed": final,
                                        "failed_candidate": failed_pending, "fallback": fallback_final,
                                        "scope": "fresh complete graphical system, local QEMU update verification, automatic confirmation and fallback, persistent state and authentication"})
        print("PASS: installed slot A, verified and confirmed an Arch update in slot B, rejected a broken trial in slot A, retained credentials/data.")
        print("Artifacts:", self.out)


def arguments(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--iso", type=Path, required=True, help="explicit local Coda ISO with QGA")
    parser.add_argument("--out", type=Path, required=True, help="new artifact directory; existing paths are rejected")
    parser.add_argument("--baseline-date", type=datetime.date.fromisoformat, required=True, help="Arch Archive YYYY-MM-DD for initial installation")
    parser.add_argument("--update-date", type=datetime.date.fromisoformat, required=True, help="later Arch Archive YYYY-MM-DD with a different kernel")
    parser.add_argument("--user", default="coda-test")
    parser.add_argument("--ram", default="12G")
    parser.add_argument("--cpus", type=int, default=4)
    parser.add_argument("--disk-size", default="64G")
    parser.add_argument("--boot-timeout", type=int, default=600)
    parser.add_argument("--install-timeout", type=int, default=7200)
    parser.add_argument("--update-timeout", type=int, default=7200)
    parser.add_argument("--keep", action="store_true", help="leave the isolated VM running, including after failure")
    parser.add_argument("--dry-run", action="store_true", help="validate arguments and print the plan without builds or a VM")
    args = parser.parse_args(argv)
    args.iso = args.iso.resolve()
    if not args.iso.is_file(): parser.error("--iso must be an existing local regular file")
    if args.out.exists() or args.out.is_symlink(): parser.error("--out must not already exist")
    if args.update_date <= args.baseline_date: parser.error("--update-date must be later than --baseline-date")
    if not re.fullmatch(r"[a-z_][a-z0-9_-]{0,30}", args.user) or args.user in ("root", "live"):
        parser.error("--user must be a new ordinary account name")
    if min(args.cpus, args.boot_timeout, args.install_timeout, args.update_timeout) <= 0:
        parser.error("CPU count and timeouts must be positive")
    return args


def main(argv=None):
    args = arguments(argv)
    if args.dry_run:
        print(json.dumps({"iso": str(args.iso), "out": str(args.out.resolve()), "guest_disk": "/dev/vda",
                          "baseline_mirror": archive_mirror(args.baseline_date).strip(),
                          "update_mirror": archive_mirror(args.update_date).strip(),
                          "phases": ["stage Coda tools", "fresh Arch complete-system install", "first boot and real authentication",
                                     "verify inactive core in nested local QEMU", "refuse overwrite of pending core",
                                     "trial boot and automatic confirmation", "reboot confirmed default and check persistent state",
                                     "verify and deliberately break another inactive candidate", "automatic fallback",
                                     "reboot protected default and recheck persistent state"]}, indent=2))
        return 0
    harness = Harness(args)
    def interrupted(signum, frame):
        raise KeyboardInterrupt
    signal.signal(signal.SIGTERM, interrupted)
    try:
        harness.run()
        return 0
    except KeyboardInterrupt:
        if harness.started:
            harness.write_json("result.json", {"result": "interrupted", "phase": harness.phase})
        print("coda-generation-e2e: interrupted", file=sys.stderr)
        return 130
    except (OSError, RuntimeError, AssertionError, ValueError, KeyError, subprocess.SubprocessError) as error:
        if harness.out.is_dir():
            harness.write_json("result.json", {"result": "failed", "phase": harness.phase, "error": str(error)})
        print("coda-generation-e2e:", error, file=sys.stderr)
        return 1
    finally:
        if harness.started:
            harness.artifacts()
            if not args.keep:
                harness.vm.stop()


if __name__ == "__main__":
    sys.exit(main())
