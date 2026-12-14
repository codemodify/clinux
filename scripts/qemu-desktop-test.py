#!/usr/bin/env python3
"""Install CodaLinux in disposable QEMU, log in on its login screen and use the desktop.

Keys are pressed on the virtual machine's keyboard, and what happened is read from
Hyprland. Screenshots go to the output folder. BASELINE is the baselinelinux folder,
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
                    "journalctl -b --no-pager -n 60 -t coda-session -t greetd -u codalinux-login").decode(errors="replace"))
            time.sleep(0.5)

    def user(self, script):
        """Run a command inside the person's desktop session."""
        return self.guest(f"""p=$(pgrep -n -x -u {base.USER} Hyprland) || exit 9
            r=/run/user/$(id -u {base.USER}); w=$(basename $(ls $r/wayland-?)); s=$(ls $r/hypr | head -1)
            exec runuser -u {base.USER} -- env HOME=/home/{base.USER} XDG_RUNTIME_DIR=$r WAYLAND_DISPLAY=$w \
            HYPRLAND_INSTANCE_SIGNATURE=$s DBUS_SESSION_BUS_ADDRESS=unix:path=$r/bus bash -c {shlex.quote(script)}""").decode()

    def hypr(self, what):
        return json.loads(self.user("hyprctl -j " + what))

    def window(self, name):
        return next((c for c in self.hypr("clients") if c["class"] == name and c["mapped"]), None)

    def layers(self):
        return {l["namespace"] for screen in self.hypr("layers").values() for level in screen["levels"].values() for l in level}

    def login(self):
        self.step("log in on the login screen")
        self.until("the login screen", lambda: self.guest("pgrep -x regreet"), 90)
        time.sleep(5)
        self.screen("login")
        # The password field works once greetd has begun to check this person.
        workers = lambda: len(self.guest("pgrep -x greetd").split())
        before = workers()
        for _ in range(6):  # a slow screen may not take keys yet
            self.key("ret")
            deadline = time.monotonic() + 5
            while workers() <= before and time.monotonic() < deadline:
                time.sleep(0.5)
            if workers() > before:
                break
        self.until("the question for the password", lambda: workers() > before)
        time.sleep(3)
        self.type(base.PASSWORD + "\n")
        self.until("the session", lambda: self.hypr("monitors"), 60)
        self.until("the panel", lambda: "coda-bar" in self.layers(), 60)
        time.sleep(3)
        self.screen("desktop")

    def session(self):
        self.step("the session is complete and has no errors")
        errors = self.user("hyprctl configerrors").strip()
        assert errors in ("", "no errors"), errors
        assert "hyprbars" in self.user("hyprctl plugin list"), "the title bar plugin is not loaded"
        for name in ("swaybg", "hypridle", "wireplumber", "pipewire-pulse", "polkit-gnome-au"):
            self.until(name, lambda: self.guest(f"pgrep -u {base.USER} {name}"))
        assert self.user("systemctl --user --failed --plain --no-legend") == ""
        self.same("systemctl --failed --plain --no-legend", "")
        self.same("systemctl is-active getty@tty1", "active")
        assert "baseline-" not in self.user("gio mount -l"), "the file manager offers the system's own partitions"

        self.step("terminal, launcher, settings and files")
        self.key("meta_l", "ret")
        self.until("the terminal", lambda: self.window("foot"))
        self.type("touch typed\n")
        self.until("typing in the terminal", lambda: self.guest(f"ls /home/{base.USER}/typed"))
        before = self.layers()
        self.key("meta_l", "spc")
        self.until("the launcher", lambda: self.layers() - before)
        time.sleep(2)
        self.screen("launcher")
        self.type("settings")
        time.sleep(1)
        self.key("ret")
        self.until("settings", lambda: self.window("coda-settings"))
        time.sleep(3)
        self.screen("settings")
        self.key("meta_l", "e")
        self.until("the file manager", lambda: self.window("commander"))
        before = self.layers()
        self.key("meta_l", "comma")
        self.until("the control center", lambda: self.layers() - before)
        time.sleep(5)
        self.screen("control-center")
        self.key("meta_l", "comma")
        self.until("closing the control center", lambda: self.layers() == before)

        self.step("windows stack with title bars, and tile again")
        self.key("meta_l", "t")
        self.until("stacking", lambda: all(c["floating"] for c in self.hypr("clients")))
        time.sleep(2)
        self.screen("stacked")
        bar = self.hypr("monitors")[0]["reserved"][1]
        for c in self.hypr("clients"):
            assert c["at"][0] >= 0 and c["at"][1] - 28 >= bar, f"{c['class']} is off the screen or under the panel: {c['at']}"
        self.key("meta_l", "t")
        self.until("tiling", lambda: not any(c["floating"] for c in self.hypr("clients")))
        self.key("meta_l", "q")
        self.until("closing a window", lambda: len(self.hypr("clients")) == 2)

        self.step("lock and unlock")
        self.no_crashes()
        lock = lambda: self.guest("pgrep -x hyprlock").strip()
        self.key("meta_l", "l")
        self.until("the lock screen", lock)
        time.sleep(5)
        self.screen("locked")
        self.unlock("unlocked")
        self.no_crashes()

        self.step("a lock that crashes is replaced, and the screen stays locked")
        self.key("meta_l", "l")
        first = self.until("the lock screen", lock)
        time.sleep(5)
        self.guest("pkill -SEGV -x hyprlock")
        self.until("a new lock", lambda: lock() != first)
        time.sleep(5)
        self.type("touch leaked\n")  # a wrong password, never a command
        time.sleep(8)
        assert self.run(f"ls /home/{base.USER}/leaked")[0], "keys reached the desktop while it was locked"
        self.unlock("again")

    def no_crashes(self):
        assert self.run("coredumpctl list --no-legend --no-pager | grep .")[0], self.guest("coredumpctl list --no-pager").decode()

    def unlock(self, name):
        # A crashed lock is gone too: only typing in the terminal proves that it opened.
        self.type(base.PASSWORD + "\n")
        self.until("unlocking", lambda: self.run("pgrep -x hyprlock")[0] == 1)
        self.user("hyprctl dispatch 'hl.dsp.focus({ window = \"class:foot\" })'")
        self.type("touch " + name + "\n")
        self.until("typing after unlocking", lambda: self.guest(f"ls /home/{base.USER}/{name}"))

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
        test.vm.create(args.iso, "64G", "6G", 4)
        test.vm.wait(300)
    for name in ["install", "check", "login", "session"] if args.only is None else args.only:
        getattr(test, name)()
    print("desktop-test: passed")
    if args.only is None:
        test.vm.stop()


if __name__ == "__main__":
    main()
