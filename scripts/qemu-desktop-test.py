#!/usr/bin/env python3
"""Install CodaLinux in disposable QEMU, log in on its login screen and use the desktop.

Keys are pressed on the virtual machine's keyboard, and what happened is read from
the panel. Screenshots go to the output folder. BASELINE is the baselinelinux folder,
by default next to this repository.
"""
from __future__ import annotations

import argparse
import importlib.util
import json
import os
from pathlib import Path
import shlex
import time

ROOT = Path(__file__).resolve().parent.parent
BASELINE = Path(os.environ.get("BASELINE", ROOT.parent / "baselinelinux"))
spec = importlib.util.spec_from_file_location("baseline_settings_e2e", BASELINE / "scripts/qemu-settings-e2e.py")
base = importlib.util.module_from_spec(spec)
spec.loader.exec_module(base)


# The apps of the goframework suite that distro.json installs, and how many windows they
# have in the menu.
DEFAULT_APPS = [p for p in json.loads((ROOT / "distro.json").read_text())["packages"]
                if (ROOT.parent / p / "appkatalog-app.json").is_file() and p != "commander"]
GUIS = [c["name"] for p in DEFAULT_APPS for c in json.loads((ROOT.parent / p / "appkatalog-app.json").read_text())["commands"]
        if "menu" in c and not c["menu"].get("terminal")]

MACHINE = {
    "video": "virtio-vga,xres=1920,yres=1080",
    # Fixed slots: the disk must stay where the firmware found it.
    "devices": ["-device", "virtio-keyboard-pci,addr=0x10", "-audiodev", "none,id=sound",
                "-device", "intel-hda,addr=0x11", "-device", "hda-output,audiodev=sound"],
}


class Desktop(base.Settings):
    def step(self, text):
        print("desktop-test:", text, flush=True)

    def until(self, what, check, timeout=40):
        deadline = time.monotonic() + timeout
        while True:
            try:
                value = check()
            except (AssertionError, ValueError):
                value = None
            if value:
                return value
            if time.monotonic() > deadline:
                self.screen("missing")
                raise AssertionError(what + " did not happen: " + self.guest(
                    "journalctl -b --no-pager -n 60 -t coda-session -t coda-login -t greetd -u codalinux-login").decode(errors="replace"))
            time.sleep(0.5)

    def user(self, script):
        """Run a command inside the person's desktop session."""
        return self.guest(f"""pgrep -x -u {base.USER} coda-shell >/dev/null || exit 9
            r=/run/user/$(id -u {base.USER}); w=$(basename $(ls -d $r/wayland-? | head -1))
            exec runuser -u {base.USER} -- env HOME=/home/{base.USER} XDG_RUNTIME_DIR=$r WAYLAND_DISPLAY=$w \
            DBUS_SESSION_BUS_ADDRESS=unix:path=$r/bus bash -c {shlex.quote(script)}""").decode()

    def state(self):
        """What the panel knows: the screens, the windows, the card that is open."""
        return json.loads(self.user("coda-shell state"))

    def window(self, app):
        return next((w for w in self.state()["Windows"] or [] if w["App"] == app), None)

    def card(self, name, *keys):
        self.key(*keys)
        self.until("the card " + name, lambda: self.state()["Open"] == name)
        time.sleep(1)
        self.screen(name)

    def closed(self):
        self.until("closing the card", lambda: not self.state()["Open"])

    def running(self, name, who=None):
        return self.run(f"pgrep -x {'-u ' + who if who else ''} {name}")[1].strip()

    def login(self):
        self.step("log in on the login screen")
        self.until("the login screen", lambda: self.running("coda-lock", "greeter"), 90)
        time.sleep(3)
        self.screen("login")
        self.type("wrong\n")
        time.sleep(5)
        self.screen("login-wrong")
        assert not self.running("coda-shell"), "a wrong password was enough"
        self.type(base.PASSWORD + "\n")
        self.until("the session", lambda: self.state()["Panels"], 60)
        time.sleep(3)
        self.screen("desktop")

    def session(self):
        self.step("the session is complete and has no errors")
        for name in ("wireplumber", "pipewire-pulse", "polkit-gnome-au", "xdg-desktop-por"):
            self.until(name, lambda: self.guest(f"pgrep -u {base.USER} {name}"))
        assert self.user("systemctl --user --failed --plain --no-legend") == ""
        self.same("systemctl --failed --plain --no-legend", "")
        self.same("systemctl is-active getty@tty1", "active")
        assert "baseline-" not in self.user("gio mount -l"), "the file manager offers the system's own partitions"
        self.until("sound", lambda: self.state()["Machine"]["Sound"])
        assert self.state()["Machine"]["Net"] == "wired"

        self.step("terminal, launcher, settings and files")
        self.key("meta_l", "ret")
        self.until("the terminal", lambda: self.window("foot"))
        self.type("touch typed\n")
        self.until("typing in the terminal", lambda: self.guest(f"ls /home/{base.USER}/typed"))
        self.card("launcher", "meta_l")
        self.type("settings")
        time.sleep(1)
        self.screen("launcher-typed")
        self.key("ret")
        self.until("settings", lambda: self.window("coda-settings"))
        self.closed()
        time.sleep(3)
        self.screen("settings")
        self.key("meta_l", "e")
        self.until("the file manager", lambda: self.window("commander"))
        assert len(self.state()["Windows"]) == 3

        self.step("what the panel opens")
        for name, key in (("quick", "a"), ("keys", "slash"), ("leave", "esc")):
            self.card(name, "meta_l", key)
            self.key("esc")
            self.closed()
        self.user("notify-send -a Test 'A notification' 'with a text'")
        self.until("a notification", lambda: self.state()["Notifications"])
        time.sleep(1)
        self.screen("notification")
        self.user("printf 'copied text' | wl-copy >/dev/null 2>&1")
        self.card("clipboard", "meta_l", "v")
        self.key("esc")
        self.closed()
        pictures = f"ls /home/{base.USER}/Pictures/Screenshots | wc -l"
        self.key("print")
        self.until("a picture of the screen", lambda: self.guest(pictures).split()[0] == b"1")
        self.key("alt", "print")
        self.until("a picture of a window", lambda: self.guest(pictures).split()[0] == b"2")
        self.key("volumedown")
        self.until("the volume", lambda: self.state()["Machine"]["Volume"] < 100)

        self.step("windows: halves, minimized, workspaces, closing")
        full = self.state()["Screens"][0]["Area"]
        self.key("meta_l", "left")
        self.until("the left half", lambda: abs(self.window("commander")["Place"]["W"] - full["W"] // 2) < 3)
        assert self.window("commander")["Place"]["Y"] >= 36, "a window is under the panel"
        self.screen("half")
        self.key("meta_l", "shift", "3")
        self.until("sending a window away", lambda: self.window("commander")["Space"] == 3)
        self.key("meta_l", "3")
        self.until("following it", lambda: self.state()["Space"] == 3)
        self.key("meta_l", "q")
        self.until("closing a window", lambda: not self.window("commander"))
        self.key("meta_l", "1")
        self.until("going back", lambda: self.state()["Space"] == 1)

        self.step("arranging: tiled, the overview, tabs")
        self.key("meta_l", "t")
        self.until("tiled", lambda: self.state().get("Mode") == "tile")
        tall = lambda app: self.window(app)["Place"]["H"] > full["H"] - 100  # all but the panel and the gaps
        self.until("side by side", lambda: tall("foot") and tall("coda-settings") and
                   self.window("foot")["Place"]["X"] != self.window("coda-settings")["Place"]["X"])
        self.screen("tiled")
        self.key("meta_l", "w")
        time.sleep(2)
        self.screen("overview")
        self.key("esc")
        self.key("meta_l", "g")
        time.sleep(2)
        self.screen("tabs")
        self.key("meta_l", "shift", "g")

        self.step("the panel and the window logic are killed, and no app closes")
        for name in ("coda-shell", "coda-windows"):
            first = self.running(name)
            self.guest("pkill -9 -x " + name)
            self.until("a new " + name, lambda: self.running(name) not in ("", first))
            self.until("the same windows", lambda: self.window("foot") and self.window("coda-settings") and self.state()["Panels"])
        assert self.state().get("Mode") == "tile", "the window logic forgot how the windows are arranged"
        for _ in range(3):
            self.key("meta_l", "t")
        self.until("stacked again", lambda: not self.state().get("Mode"))
        self.no_crashes()

        self.step("commands for scripts, private windows")
        watched = self.user("timeout 6 coda-shell watch & sleep 1; coda-shell key Super+4; sleep 2; "
                            "coda-shell key Super+1; wait; true")
        seen = [json.loads(line)["Space"] for line in watched.splitlines() if line.strip()]
        assert 4 in seen and seen[-1] == 1, f"a shortcut from a script, as coda-shell watch saw it: {seen}"
        self.key("meta_l", "alt", "p")
        time.sleep(1)
        self.screen("private")
        self.key("meta_l", "alt", "p")

        self.step("lock and unlock")
        lock = lambda: self.running("coda-lock", base.USER)
        self.key("meta_l", "l")
        self.until("the lock screen", lock)
        time.sleep(3)
        self.screen("locked")
        self.unlock("unlocked")
        self.no_crashes()

        self.step("a lock that crashes is replaced, and the screen stays locked")
        self.key("meta_l", "l")
        first = self.until("the lock screen", lock)
        time.sleep(3)
        self.guest("pkill -9 -x coda-lock")
        self.until("a new lock", lambda: lock() not in ("", first))
        time.sleep(3)
        self.type("touch leaked\n")  # a wrong password, never a command
        time.sleep(8)
        assert self.run(f"ls /home/{base.USER}/leaked")[0], "keys reached the desktop while it was locked"
        self.unlock("again")

    def install(self):
        """The image's own installer window, with keys only, as Baseline's test does with
        the one in text. Its log tells when it is done."""
        self.step("install with the installer window")
        log = "/tmp/coda-install.log"
        self.until("the installer window", lambda: self.run(f"pgrep -x coda-install && grep -q 'painted by' {log}")[0] == 0, 180)
        time.sleep(5)
        self.screen("installer")
        self.key("tab"), self.key("tab"), self.key("ctrl", "a")  # the time zone
        self.type("Europe/Lisbon\t")
        self.key("ctrl", "a")
        self.type("attic\t" + base.USER + "\t" + base.PASSWORD + "\t" + base.PASSWORD)
        for _ in range(4):  # the disk, encryption, Quit, Install
            self.key("tab")
        self.key("ret")
        time.sleep(2)
        self.screen("erase")
        self.key("ret")  # the safe answer
        time.sleep(2)
        assert self.run("pgrep -x baseline-update")[0], "Enter alone erased the disk"
        self.key("ret"), time.sleep(2)
        self.key("shift", "tab"), self.key("ret")
        def done():
            if self.run(f"grep -q 'coda-install: the installation stopped' {log}")[0] == 0:
                raise RuntimeError("the installation stopped: " + self.guest(f"tail -40 {log}").decode(errors="replace"))
            return self.run(f"grep -q 'coda-install: installed' {log}")[0] == 0
        self.until("the installation", done, 900)
        self.screen("installed")
        self.vm.stop()
        self.vm.start()
        self.vm.wait(420)

    def apps(self):
        self.step("every default app opens its window, and opens its file types")
        entries = self.user("grep -l '^Terminal=false' /usr/share/applications/*.desktop | xargs grep -h '^Exec=' | cut -d= -f2 | cut -d' ' -f1")
        programs = [p for p in entries.split() if p not in ("coda-settings", "commander-gui", "thunar", "foot", "nwg-look")]
        programs = [p for p in programs if self.run("pacman -Qoq /usr/bin/" + p)[1].decode().strip() in DEFAULT_APPS]
        assert len(programs) == len(GUIS), f"the default apps' windows: {programs}"
        for program in programs:
            before = len(self.state()["Windows"] or [])
            self.user(f"setsid -f {program} >/tmp/{program}.log 2>&1")
            self.until(program + "'s window", lambda: len(self.state()["Windows"] or []) > before, 60)
            time.sleep(2)
            self.screen("app-" + program)
            self.user(f"pkill -x {program[:15]}")  # the kernel keeps 15 letters of a name
            self.until(program + " to close", lambda: len(self.state()["Windows"] or []) == before)
        for mime, entry in (("image/png", "media-player-image.desktop"), ("audio/mpeg", "media-player-music.desktop"),
                            ("video/mp4", "media-player-video.desktop"), ("application/vnd.oasis.opendocument.text", "office-documents-gui.desktop")):
            found = self.user(f"XDG_CURRENT_DESKTOP=CodaLinux xdg-mime query default {mime}").strip()
            assert found == entry, f"{mime} opens with {found!r}, not {entry}"

    def no_crashes(self):
        assert self.run("coredumpctl list --no-legend --no-pager | grep .")[0], self.guest("coredumpctl list --no-pager").decode()

    def unlock(self, name):
        self.type(base.PASSWORD + "\n")
        self.until("unlocking", lambda: not self.running("coda-lock", base.USER))
        # Only typing in the terminal proves that it opened.
        for _ in range(4):
            if (self.window("foot") or {}).get("Active"):
                break
            self.key("alt", "tab")
            time.sleep(1)
        self.type("touch " + name + "\n")
        self.until("typing after unlocking", lambda: self.guest(f"ls /home/{base.USER}/{name}"))

    def logout(self):
        self.step("log out, and the login screen is back")
        self.key("meta_l", "esc")
        self.until("the card leave", lambda: self.state()["Open"] == "leave")
        for name in ("tab", "tab", "ret"):  # Lock, Sleep, Log out
            time.sleep(0.5)
            self.key(name)
        self.until("the login screen", lambda: self.running("coda-lock", "greeter"), 60)
        assert not self.running("coda-display", base.USER), "the desktop goes on after logging out"
        time.sleep(3)
        self.screen("login-again")

    def check(self):
        self.step("the check that every update must pass")
        self.guest("/usr/lib/baseline/health.d/50-codalinux-desktop boot", 70)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--iso")
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--only", nargs="*", help="run these steps on an installed test machine that is running")
    args = parser.parse_args()
    test = Desktop(args.out, ROOT / "distro.json")
    if args.only is None:
        # A sound card that nobody hears, a full size screen, and a keyboard as on USB: the
        # older kind sends Alt+Print in a way that the kernel keeps to itself.
        begin = test.vm.start

        def start(iso=False):
            path = test.vm.out / "vm.json"
            path.write_text(json.dumps(json.loads(path.read_text()) | MACHINE, indent=2) + "\n")
            begin(iso=iso)

        test.vm.start = start
        test.vm.create(args.iso, "64G", "6G", 4)
        test.vm.wait(300)
    try:
        for name in ["install", "check", "login", "session", "apps", "check", "logout"] if args.only is None else args.only:
            getattr(test, name)()
        print("desktop-test: passed")
    finally:
        if args.only is None:  # a machine of its own, passed or not, is not left running
            try:
                test.vm.stop()
            finally:
                stop_for_sure(args.out / "qemu.pid")


def stop_for_sure(pid_file):
    """Ends the machine's QEMU if it is still there, so that no failed run leaves one behind."""
    try:
        pid = int(pid_file.read_text().strip())
        os.kill(pid, 15)
        for _ in range(20):
            time.sleep(0.5)
            os.kill(pid, 0)
        os.kill(pid, 9)
    except (OSError, ValueError):
        pass


if __name__ == "__main__":
    main()
