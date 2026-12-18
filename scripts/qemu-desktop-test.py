#!/usr/bin/env python3
"""Install clinux in disposable QEMU, log in on its login screen and use the desktop.

Keys are pressed on the virtual machine's keyboard, and what happened is read from
the panel. Screenshots go to the output folder. ALINUX is the alinux folder,
by default next to this repository.

  --card 3d       a graphics card with 3D, backed by the real one (virtio-vga-gl); the
                  default is the plain one, painted by the processor
  --disk plain    install without encryption; the default encrypts the disk
  --secure-boot   firmware that enforces Secure Boot once the installer gave it the
                  machine's keys
  --channel DIR   update to the release in DIR (made by scripts/release.sh) after
                  installing, before using the desktop: the image in --iso is then the
                  release before, and its update channel must be CHANNEL_URL

scripts/test-matrix.sh runs the combinations that every release must pass.
"""
from __future__ import annotations

import argparse
import functools
import http.server
import importlib.util
import json
import os
from pathlib import Path
import shlex
import subprocess
import tempfile
import threading
import time

ROOT = Path(__file__).resolve().parent.parent
ALINUX = Path(os.environ.get("ALINUX", ROOT.parent / "alinux"))
spec = importlib.util.spec_from_file_location("alinux_settings_e2e", ALINUX / "scripts/qemu-settings-e2e.py")
base = importlib.util.module_from_spec(spec)
spec.loader.exec_module(base)


# The apps of the goframework suite that distro.json installs, and how many windows they
# have in the menu.
DEFAULT_APPS = [p for p in json.loads((ROOT / "distro.json").read_text())["packages"]
                if (ROOT.parent / p / "appkatalog-app.json").is_file() and p != "commander"]
GUIS = [(p, c["name"]) for p in DEFAULT_APPS for c in json.loads((ROOT.parent / p / "appkatalog-app.json").read_text())["commands"]
        if "menu" in c and not c["menu"].get("terminal")]

# Where a machine reaches the host in QEMU's own network; an image made for --channel
# follows this address.
CHANNEL_PORT = 8737
CHANNEL_URL = f"http://10.0.2.2:{CHANNEL_PORT}"

MACHINE = {
    "video": "virtio-vga,xres=1920,yres=1080",
    # Fixed slots: the disk must stay where the firmware found it.
    "devices": ["-device", "virtio-keyboard-pci,addr=0x10", "-audiodev", "none,id=sound",
                "-device", "intel-hda,addr=0x11", "-device", "hda-output,audiodev=sound"],
}


class Desktop(base.Settings):
    graphics = "plain"
    disk = "encrypted"
    channel = None
    secure_boot = False
    pictureless = False

    def screen(self, name):
        # QEMU can not take a picture of a 3D card that shows nowhere: the test goes on
        # without it.
        try:
            super().screen(name)
        except RuntimeError as err:
            if self.graphics != "3d":
                raise
            if not self.pictureless:
                print("desktop-test: no pictures of the 3D card:", err, flush=True)
                self.pictureless = True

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
                    "journalctl -b --no-pager -n 60 -t clinux-session -t clinux-login -u clinux-login").decode(errors="replace"))
            time.sleep(0.5)

    def user(self, script, timeout=90):
        """Run a command inside the person's desktop session."""
        return self.guest(timeout=timeout, script=f"""pgrep -x -u {base.USER} clinux-shell >/dev/null || exit 9
            r=/run/user/$(id -u {base.USER}); w=$(basename $(ls -d $r/wayland-? | head -1))
            exec runuser -u {base.USER} -- env HOME=/home/{base.USER} XDG_RUNTIME_DIR=$r WAYLAND_DISPLAY=$w \
            DBUS_SESSION_BUS_ADDRESS=unix:path=$r/bus bash -c {shlex.quote(script)}""").decode()

    def state(self):
        """What the panel knows: the screens, the windows, the card that is open."""
        return json.loads(self.user("clinux-shell state"))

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
        self.until("the login screen", lambda: self.running("clinux-lock", "greeter"), 90)
        time.sleep(3)
        self.screen("login")
        self.type("wrong\n")
        time.sleep(5)
        self.screen("login-wrong")
        assert not self.running("clinux-shell"), "a wrong password was enough"
        # Super+E starts what the person's CLINUX_FILE_EXPLORER says, over the system's.
        conf = f"/home/{base.USER}/.config/environment.d"
        self.guest(f"runuser -u {base.USER} -- sh -c 'mkdir -p {conf} && "
                   f"echo CLINUX_FILE_EXPLORER=terminal --app-id files-role > {conf}/60-files.conf'")
        self.type(base.PASSWORD + "\n")
        self.until("the session", lambda: self.state()["Panels"], 60)
        time.sleep(3)
        self.screen("desktop")

    def session(self):
        self.step("the session is complete and has no errors")
        for name in ("wireplumber", "pipewire-pulse"):
            self.until(name, lambda: self.guest(f"pgrep -u {base.USER} {name}"))
        # The shell is the desktop portal, dark until the person chooses otherwise.
        portal = "org.freedesktop.portal.Desktop /org/freedesktop/portal/desktop org.freedesktop.portal."
        self.until("the portal", lambda: "Comm=clinux-shell" in self.user("busctl --user status org.freedesktop.portal.Desktop"))
        dark = self.user(f"busctl --user call {portal}Settings ReadOne ss org.freedesktop.appearance color-scheme").strip()
        assert dark == "v u 1", f"not dark: {dark!r}"
        assert not self.run("pgrep -f '^/usr/lib/xdg-desktop-portal$'")[1].strip(), "xdg-desktop-portal runs beside ours"
        assert self.user("systemctl --user --failed --plain --no-legend") == ""
        self.same("systemctl --failed --plain --no-legend", "")
        self.same("systemctl is-active getty@tty1", "active")
        assert self.guest("pacman -Qq thunar tumbler gvfs 2>/dev/null; true") == b"", "a GTK file manager is installed"
        self.until("sound", lambda: self.state()["Machine"]["Sound"])
        assert self.state()["Machine"]["Net"] == "wired"

        self.step("terminal, launcher, settings and files")
        self.key("meta_l", "ret")
        self.until("the terminal", lambda: self.window("net.codemodify.Terminal"))
        self.type("touch typed\n")
        self.until("typing in the terminal", lambda: self.guest(f"ls /home/{base.USER}/typed"))
        self.card("launcher", "meta_l")
        self.type("settings")
        time.sleep(1)
        self.screen("launcher-typed")
        self.key("ret")
        self.until("settings", lambda: self.window("clinux-settings"))
        self.closed()
        time.sleep(3)
        self.screen("settings")
        self.key("meta_l", "e")
        self.until("the files role", lambda: self.window("files-role"))
        windows = [(w["App"], w.get("Title")) for w in self.state()["Windows"]]
        assert len(windows) == 3, f"three windows, not {windows}"

        self.step("what the panel opens")
        for name, key in (("quick", "a"), ("keys", "slash"), ("leave", "esc")):
            self.card(name, "meta_l", key)
            self.key("esc")
            self.closed()
        # As any program does, on the session bus: no notify-send is installed.
        self.user("busctl --user call -- org.freedesktop.Notifications /org/freedesktop/Notifications "
                  "org.freedesktop.Notifications Notify susssasa{sv}i Test 0 '' 'A notification' 'with a text' 0 0 -1")
        self.until("a notification", lambda: self.state()["Notifications"])
        time.sleep(1)
        self.screen("notification")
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
        self.until("the left half", lambda: abs(self.window("files-role")["Place"]["W"] - full["W"] // 2) < 3)
        assert self.window("files-role")["Place"]["Y"] >= 36, "a window is under the panel"
        self.screen("half")
        self.key("meta_l", "shift", "3")
        self.until("sending a window away", lambda: self.window("files-role")["Space"] == 3)
        self.key("meta_l", "3")
        self.until("following it", lambda: self.state()["Space"] == 3)
        self.key("meta_l", "q")
        self.until("closing a window", lambda: not self.window("files-role"))
        self.key("meta_l", "1")
        self.until("going back", lambda: self.state()["Space"] == 1)

        self.step("folders and \"Show in folder\" open in File Explorer")
        explorer = lambda: next((w for w in self.state()["Windows"] or [] if "FileExplorer" in w["App"]), None)
        default = self.user("XDG_CURRENT_DESKTOP=clinux xdg-mime query default inode/directory").strip()
        assert default == "net.codemodify.FileExplorer.desktop", f"folders open in {default!r}"
        # As a browser does for a download: the bus starts File Explorer.
        self.user(f"busctl --user call -- org.freedesktop.FileManager1 /org/freedesktop/FileManager1 "
                  f"org.freedesktop.FileManager1 ShowItems ass 1 file:///home/{base.USER}/typed ''")
        self.until("File Explorer", explorer, 30)
        time.sleep(2)
        self.screen("show-in-folder")
        self.user("pkill -x file-explorer")
        self.until("File Explorer closed", lambda: not explorer())

        self.step("sharing the screen and a window, as an app does through the portal")
        # Read with libpipewire, PipeWire's own library: clinux-display's source is checked
        # against the real thing, as browsers read it.
        watch = Path(tempfile.mkdtemp()) / "screen-watch"
        subprocess.run(["gcc", "-O2", "-o", str(watch), str(ROOT / "scripts/screen-watch.c"),
                        *subprocess.run(["pkg-config", "--cflags", "--libs", "libpipewire-0.3", "libsystemd"],
                                        check=True, capture_output=True, text=True).stdout.split()], check=True)
        self.vm.upload(watch, "/tmp/screen-watch")
        self.guest("chmod 755 /tmp/screen-watch")
        assert not self.run("pacman -Q xdg-desktop-portal-wlr")[0] == 0, "the wlr part is installed"
        screen = self.state()["Screens"][0]
        # Only what changes is filmed, as on any desktop: a clock that ticks is shared, in
        # the active window.
        self.user("setsid -f terminal --app-id ticker -- bash -c 'while :; do date +%T.%N; sleep 0.05; done' "
                  ">/dev/null 2>&1 </dev/null")
        self.until("the ticking window", lambda: (self.window("ticker") or {}).get("Active"))
        # The nodes and links while the reader waits are shown if it fails.
        def watch(args):
            try:
                return self.user(f"""/tmp/screen-watch {args} >/tmp/sw.out 2>/tmp/sw.err & p=$!
                    sleep 4; {{ pw-link -lI; pw-cli ls Node | grep -E 'id |node.name|media.class'; }} >/tmp/sw.mid 2>&1
                    wait $p && cat /tmp/sw.out || {{ r=$?; cat /tmp/sw.out /tmp/sw.err /tmp/sw.mid >&2; exit $r; }}""").split()
            except AssertionError:
                print(self.run("journalctl -b --no-pager -o short-monotonic | grep -iE 'shar|pipewire|wireplumber|portal|clinux-shell|clinux-display|film' | grep -v 'qemu-ga' | tail -150")[1].decode(errors="replace"), flush=True)
                raise
        # The window first, then the screen: the second sharing of a session is checked too.
        got = watch("2 1")
        print(f"desktop-test: a window shared: {' '.join(got)}", flush=True)
        assert int(got[got.index("frames") + 1]) >= 10
        got = watch("1 2")
        print(f"desktop-test: the screen shared: {' '.join(got)}", flush=True)
        assert got[got.index("size") + 1] == f"{screen['Area']['W']}x{screen['Area']['H']}", f"not the screen's size: {got}"
        assert int(got[got.index("frames") + 1]) >= 10
        self.user("pkill -f -- '[-]-app-id ticker'")  # the brackets: never its own shell
        self.until("the ticking window closed", lambda: not self.window("ticker"))
        self.until("the films are over", lambda: self.state()["Films"] == 0, 20)

        self.step("arranging: tiled, the overview, tabs")
        self.key("meta_l", "t")
        self.until("tiled", lambda: self.state().get("Mode") == "tile")
        tall = lambda app: self.window(app)["Place"]["H"] > full["H"] - 100  # all but the panel and the gaps
        self.until("side by side", lambda: tall("net.codemodify.Terminal") and tall("clinux-settings") and
                   self.window("net.codemodify.Terminal")["Place"]["X"] != self.window("clinux-settings")["Place"]["X"])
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
        for name in ("clinux-shell", "clinux-windows"):
            first = self.running(name)
            self.guest("pkill -9 -x " + name)
            self.until("a new " + name, lambda: self.running(name) not in ("", first))
            self.until("the same windows", lambda: self.window("net.codemodify.Terminal") and self.window("clinux-settings") and self.state()["Panels"])
        assert self.state().get("Mode") == "tile", "the window logic forgot how the windows are arranged"
        for _ in range(3):
            self.key("meta_l", "t")
        self.until("stacked again", lambda: not self.state().get("Mode"))
        self.no_crashes()

        self.step("commands for scripts, private windows")
        watched = self.user("timeout 6 clinux-shell watch & sleep 1; clinux-shell key Super+4; sleep 2; "
                            "clinux-shell key Super+1; wait; true")
        seen = [json.loads(line)["Space"] for line in watched.splitlines() if line.strip()]
        assert 4 in seen and seen[-1] == 1, f"a shortcut from a script, as clinux-shell watch saw it: {seen}"
        self.key("meta_l", "alt", "p")
        time.sleep(1)
        self.screen("private")
        self.key("meta_l", "alt", "p")

        self.step("lock and unlock")
        lock = lambda: self.running("clinux-lock", base.USER)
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
        self.guest("pkill -9 -x clinux-lock")
        self.until("a new lock", lambda: lock() not in ("", first))
        time.sleep(3)
        self.type("touch leaked\n")  # a wrong password, never a command
        time.sleep(8)
        assert self.run(f"ls /home/{base.USER}/leaked")[0], "keys reached the desktop while it was locked"
        self.unlock("again")

    def install(self):
        """The image's own installer window, with keys only, as blinux's test does with
        the one in text. Its log tells when it is done."""
        self.step("install with the installer window")
        log = "/tmp/clinux-install.log"
        self.until("the installer window", lambda: self.run(f"pgrep -x clinux-install && grep -q 'painted by' {log}")[0] == 0, 180)
        time.sleep(5)
        self.screen("installer")
        # The running installer's own file: it is not in PATH.
        if self.run("grep -q 'Step %d of %d' /proc/$(pgrep -x clinux-install | head -1)/exe")[0]:
            self.install_one_page()  # a release from before the installer had pages
            return
        # Step 1: language, keyboard, time zone; then past Quit to Next.
        self.key("tab"), self.key("tab"), self.key("ctrl", "a")
        self.type("Europe/Lisbon\t")
        self.key("tab"), self.key("ret")
        time.sleep(1)
        # Step 2: the user, the password twice and the machine's name, over what the
        # form starts with; then past Back to Next.
        def replace(text):
            self.key("ctrl", "a")
            for _ in range(4):
                self.key("backspace")
            self.type(text + "\t")
        for text in (base.USER, base.PASSWORD, base.PASSWORD, "attic"):
            replace(text)
        self.screen("you")
        self.key("tab"), self.key("ret")
        time.sleep(1)
        # Step 3: the disk, encryption; then past Back to Install.
        self.key("tab")
        if self.disk == "plain":
            self.key("end")  # No
        self.key("tab"), self.key("tab")
        self.key("ret")
        time.sleep(2)
        self.screen("erase")
        self.key("ret")  # the safe answer
        time.sleep(2)
        assert self.run("pgrep -x system-update")[0], "Enter alone erased the disk"
        self.installing(log)

    def install_one_page(self):
        """The installer as it was before it had pages: everything on one page."""
        self.key("tab"), self.key("tab"), self.key("ctrl", "a")  # the time zone
        self.type("Europe/Lisbon\t")
        self.key("ctrl", "a")
        self.type("attic\t" + base.USER + "\t" + base.PASSWORD + "\t" + base.PASSWORD)
        self.key("tab"), self.key("tab")  # the disk, encryption
        if self.disk == "plain":
            self.key("end")  # No
        self.key("tab"), self.key("tab")  # Quit, Install
        self.key("ret")
        time.sleep(2)
        self.screen("erase")
        self.key("ret")  # the safe answer
        time.sleep(2)
        assert self.run("pgrep -x system-update")[0], "Enter alone erased the disk"
        self.installing("/tmp/clinux-install.log")

    def installing(self, log):
        """Past the question whether to erase the disk, then until it is installed."""
        self.key("ret"), time.sleep(2)
        self.key("shift", "tab"), self.key("ret")
        def done():
            if self.run(f"grep -q 'clinux-install: the installation stopped' {log}")[0] == 0:
                raise RuntimeError("the installation stopped: " + self.guest(f"tail -40 {log}").decode(errors="replace"))
            return self.run(f"grep -q 'clinux-install: installed' {log}")[0] == 0
        self.until("the installation", done, 900)
        self.screen("installed")
        self.vm.stop()
        self.vm.start()
        self.vm.wait(420)

    def painted(self):
        self.step(f"the desktop is painted as the {self.graphics} card should")
        # The guest agent logs the commands it runs, this one too.
        log = self.guest("journalctl -b --no-pager | grep -v guest-exec | grep -o 'painted by [a-z ]*' | tail -1").decode().strip()
        want = "painted by the graphics card" if self.graphics == "3d" else "painted by the processor"
        assert log.startswith(want), f"the desktop says {log!r}, not {want!r}"
        encrypted = self.run("lsblk -no TYPE | grep -qx crypt")[0] == 0
        assert encrypted == (self.disk == "encrypted"), f"the disk is {'' if encrypted else 'not '}encrypted"

    def secured(self):
        self.step("the firmware enforces Secure Boot, and the system it started is signed")
        status = json.loads(self.guest("system-update secure-boot status --json"))
        assert status == {"keys": True, "setup_mode": False, "enforced": True, "signed": True}, status

    def update(self):
        """The machine follows its update channel: the release in --channel is served
        where its image said, and the update takes it from there."""
        self.step("update to the new release from the update channel")
        before = self.guest("pacman -Q clinux-desktop").decode().split()[1]
        serve = functools.partial(http.server.SimpleHTTPRequestHandler, directory=str(self.channel))
        server = http.server.ThreadingHTTPServer(("127.0.0.1", CHANNEL_PORT), serve)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            code, out, err = self.run("system-update --yes >/var/tmp/update.log 2>&1", 3600)
            if code:
                raise AssertionError("the update failed: " + self.guest("tail -40 /var/tmp/update.log").decode(errors="replace"))
        finally:
            server.shutdown()
        self.vm.stop()
        self.vm.start()
        self.vm.wait(420)
        after = self.guest("pacman -Q clinux-desktop").decode().split()[1]
        assert after != before, f"the machine still has {before} after the update"
        self.step(f"updated from {before} to {after}")

    def apps(self):
        self.step("every default app opens its window in its own sandbox, and opens its file types")
        home = f"/home/{base.USER}"
        self.user(f"echo private >{home}/private-note")
        for package, name in GUIS:
            # The sandbox's entry takes the place of the package's, as the menu sees it.
            entry = self.user(f"cat {home}/.local/share/applications/{name}.desktop")
            command = next(line[5:] for line in entry.splitlines() if line.startswith("Exec="))
            assert command.split()[1:4] == ["open", package, "--"], f"{name} starts outside its sandbox: {command}"
            program = command.split()[4]
            command = " ".join(word for word in command.split() if not word.startswith("%"))
            before = len(self.state()["Windows"] or [])
            self.user(f"setsid -f {command} >/tmp/{name}.log 2>&1")
            self.until(program + "'s window", lambda: len(self.state()["Windows"] or []) > before, 60)
            time.sleep(2)
            self.screen("app-" + name)
            pid = self.guest(f"pgrep -n -x -u {base.USER} {program[:15]}").decode().split()[0]  # the kernel keeps 15 letters
            unit = self.guest(f"cat /proc/{pid}/cgroup").decode()
            assert f"-{package}-" in unit and "system-sandbox-" in unit, f"{program} runs outside its sandbox: {unit}"
            seen = self.run(f"ls /proc/{pid}/root{home}/private-note")[0] == 0
            assert not seen, f"{program} sees the person's home"
            self.user(f"system-sandbox stop {package} >/dev/null 2>&1 || pkill -x {program[:15]}")
            self.until(program + " to close", lambda: len(self.state()["Windows"] or []) == before)
        self.user(f"rm {home}/private-note")
        for mime, entry in (("image/png", "media-player-image.desktop"), ("audio/mpeg", "media-player-music.desktop"),
                            ("video/mp4", "media-player-video.desktop"), ("application/vnd.oasis.opendocument.text", "office-documents-gui.desktop")):
            found = self.user(f"XDG_CURRENT_DESKTOP=clinux xdg-mime query default {mime}").strip()
            assert found == entry, f"{mime} opens with {found!r}, not {entry}"

    def app_katalog(self):
        self.step("App Katalog is set up at the first login, and an app it installs is in the launcher")
        home = f"/home/{base.USER}"
        try:
            # Its sandbox, App Katalog checked against its publisher's key, and the registry.
            self.until("App Katalog's setup", lambda: "50-app-katalog" in self.run(
                f"cat {home}/.local/state/system-installer/done")[1].decode(), 1500)
        except AssertionError:
            print(self.run("journalctl -b --no-pager -n 80 _SYSTEMD_USER_UNIT=system-first-login.service")[1].decode(errors="replace"))
            raise
        def ak(commands, timeout):
            # One run, which ends App Katalog's daemon itself, as the first-login script does.
            stop = 'for p in /proc/[0-9]*; do [ "$(cat $p/comm 2>/dev/null)" = appkatalogd ] && kill ${p#/proc/}; done'
            return self.user("system-sandbox run apps /bin/sh -c " + shlex.quote(f"trap '{stop}' EXIT; ak=/usr/bin/appkatalog; {commands}"), timeout)
        assert "codemodify.net" in ak("$ak registry list", 300), "no codemodify.net registry"
        ak("$ak install codemodify.net/office-calculator --defaults", 1200)
        name = self.until("the calculator in the launcher", lambda: self.user(
            f"ls {home}/.local/share/applications | grep -m1 '^system-sandbox[.]apps[.].*office-calculator'").strip(), 30)
        entry = self.user(f"cat {home}/.local/share/applications/{name}")
        command = next(line[5:] for line in entry.splitlines() if line.startswith("Exec="))
        assert command.split()[1:4] == ["open", "apps", "--"], f"the calculator starts outside its sandbox: {command}"
        command = " ".join(word for word in command.split() if not word.startswith("%"))
        before = len(self.state()["Windows"] or [])
        self.user(f"setsid -f {command} >/tmp/calculator.log 2>&1")
        self.until("the calculator's window", lambda: len(self.state()["Windows"] or []) > before, 90)
        time.sleep(2)
        self.screen("app-katalog-calculator")
        self.user("system-sandbox stop apps >/dev/null 2>&1 || true")
        self.until("the calculator to close", lambda: len(self.state()["Windows"] or []) == before, 60)

    def no_crashes(self):
        assert self.run("coredumpctl list --no-legend --no-pager | grep .")[0], self.guest("coredumpctl list --no-pager").decode()

    def unlock(self, name):
        self.type(base.PASSWORD + "\n")
        self.until("unlocking", lambda: not self.running("clinux-lock", base.USER))
        # Only typing in the terminal proves that it opened.
        for _ in range(4):
            if (self.window("net.codemodify.Terminal") or {}).get("Active"):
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
        self.until("the login screen", lambda: self.running("clinux-lock", "greeter"), 60)
        assert not self.running("clinux-display", base.USER), "the desktop goes on after logging out"
        time.sleep(3)
        self.screen("login-again")

    def check(self):
        self.step("the check that every update must pass")
        self.guest("/usr/lib/system-update/health.d/50-clinux-desktop boot", 70)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--iso")
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--only", nargs="*", help="run these steps on an installed test machine; it is started if it is not running")
    parser.add_argument("--card", choices=("plain", "3d"), default="plain")
    parser.add_argument("--disk", choices=("encrypted", "plain"), default="encrypted")
    parser.add_argument("--channel", type=Path)
    parser.add_argument("--secure-boot", action="store_true")
    args = parser.parse_args()
    test = Desktop(args.out, ROOT / "distro.json")
    test.graphics, test.disk, test.channel = args.card, args.disk, args.channel
    test.secure_boot = test.vm.secure_boot = args.secure_boot
    machine = dict(MACHINE)
    if args.card == "3d":
        machine |= {"video": "virtio-vga-gl,xres=1920,yres=1080", "display": "egl-headless"}
    if args.only is None:
        # A sound card that nobody hears, a full size screen, and a keyboard as on USB: the
        # older kind sends Alt+Print in a way that the kernel keeps to itself.
        begin = test.vm.start

        def start(iso=False):
            path = test.vm.out / "vm.json"
            path.write_text(json.dumps(json.loads(path.read_text()) | machine, indent=2) + "\n")
            begin(iso=iso)

        test.vm.start = start
        test.vm.create(args.iso, "64G", "6G", 4)
        test.vm.wait(300)
    elif not test.vm.running():
        test.vm.start()
        test.vm.wait(420)
    try:
        secured = ["secured"] if args.secure_boot else []
        steps = ["install", "check"] + secured + (["update", "check"] + secured if args.channel else []) + ["login", "painted", "session", "apps", "app_katalog", "check", "logout"]
        for name in steps if args.only is None else args.only:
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
