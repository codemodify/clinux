#!/usr/bin/env python3
"""Read a suite app's App Katalog manifest (appkatalog-app.json) for its package.

  manifest.py depends APP_FOLDER          the Arch packages it needs, one a line
  manifest.py summary APP_FOLDER          its one-line summary
  manifest.py install APP_FOLDER PKGDIR   put its programs, menu entries, icon and
                                          license in PKGDIR, from APP_FOLDER/dist
  manifest.py defaults FOLDER...          a mimeapps.list: these apps open the file
                                          types they say they open; the first one
                                          named wins a type

Every program is installed but the browser UIs (-wui), which a desktop does not need.
A program with a menu entry gets one; a terminal UI's opens in a terminal. Each app
also gets a profile for blinux's sandbox: it is part of the system, every user gets
it, and it runs in a sandbox of its own with the access its manifest declares.
"""
import json
import shutil
import struct
import sys
from pathlib import Path


def read(folder):
    return json.loads((folder / "appkatalog-app.json").read_text())


def short(m):
    return m["app"].rsplit("/", 1)[-1]


def depends(m):
    found = ["glibc"]
    if any(c.get("ui") == "gui" or c["name"].endswith("-gui") for c in m["commands"]):
        found.append("mesa")  # the windows paint with the graphics card
    for library in m.get("system_libraries", {}).get("linux", []):
        name = library.get("packages", {}).get("pacman")
        if name and name not in found:
            found.append(name)
    return found


def mimes(c):
    found = []
    for t in c.get("opens", {}).get("file_types", []):
        if t.get("mime") and t["mime"] not in found:
            found.append(t["mime"])
    return found


def defaults(folders):
    """The first app that opens a type is its default; the apps are taken in order."""
    chosen = {}
    for folder in folders:
        if not (folder / "appkatalog-app.json").is_file():
            continue  # a library, such as office-shared
        for c in read(folder)["commands"]:
            if "menu" in c:
                for mime in mimes(c):
                    chosen.setdefault(mime, c["name"] + ".desktop")
    return "[Default Applications]\n" + "".join(f"{m}={d}\n" for m, d in sorted(chosen.items()))


# The manifest's permissions, as the sandbox's words. "devices" (security keys) and
# "autostart" have none: such apps run without them for now.
ACCESS = {
    "network": ["internet", "local"],
    "files-all": ["documents", "downloads", "music", "pictures", "videos"],
    "files-home": ["documents", "downloads", "music", "pictures", "videos"],
    "notifications": ["notifications"],
}


def profile(m):
    access = ["screen", "graphics"]
    name = short(m)
    if name.startswith(("media-player-", "comms-")):
        access.append("sound")  # players play, and chats ring
    for permission in m.get("permissions") or []:
        for word in ACCESS.get(permission, []):
            if word not in access:
                access.append(word)
    main = next((c for c in m["commands"] if c.get("main") and "menu" in c), None)
    p = {"title": m["title"]["en"], "packages": [name], "access": access, "system": True, "default": True}
    if main:
        p["start"] = main["name"]
    return p


def entry(m, c, icon):
    menu = c["menu"]
    lines = ["[Desktop Entry]", "Type=Application", "Name=" + menu["title"]["en"]]
    if "comment" in menu:
        lines.append("Comment=" + menu["comment"]["en"])
    types = mimes(c)
    lines += ["Exec=" + Path(c["path"]["linux"]).name + (" %F" if types else ""), "Icon=" + icon,
              "Terminal=" + ("true" if menu.get("terminal") else "false")]
    if types:
        lines.append("MimeType=" + ";".join(types) + ";")
    if menu.get("categories"):
        lines.append("Categories=" + ";".join(menu["categories"]) + ";")
    return "\n".join(lines) + "\n"


def install(folder, out):
    m, name = read(folder), None
    name = short(m)
    dist = folder / m["dist"].replace("{os}", "linux").replace("{arch}", "amd64")
    for c in m["commands"]:
        if c.get("ui") == "wui" or c["name"].endswith("-wui"):
            continue
        program = dist / c["path"]["linux"]
        target = out / "usr/bin" / program.name
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(program, target)
        target.chmod(0o755)
        if "menu" in c:
            desktop = out / "usr/share/applications" / (c["name"] + ".desktop")
            desktop.parent.mkdir(parents=True, exist_ok=True)
            desktop.write_text(entry(m, c, name))
    target = out / "usr/share/system-sandbox/apps.d" / (name + ".json")
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_text(json.dumps(profile(m), indent=2) + "\n")
    icon = folder / m["media"]["icon"]
    head = icon.read_bytes()[:24]
    if head[:8] != b"\x89PNG\r\n\x1a\n":
        raise SystemExit(f"{icon}: not a PNG picture")
    width, height = struct.unpack(">II", head[16:24])
    target = out / f"usr/share/icons/hicolor/{width}x{height}/apps/{name}.png"
    target.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(icon, target)
    for license in ("license", "LICENSE", "license.md"):
        if (folder / license).is_file():
            target = out / "usr/share/licenses" / name / "license"
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(folder / license, target)
            break


def main():
    if len(sys.argv) < 3 or sys.argv[1] not in ("depends", "summary", "install", "defaults"):
        sys.exit(__doc__)
    if sys.argv[1] == "defaults":
        print(defaults([Path(f) for f in sys.argv[2:]]), end="")
        return
    folder = Path(sys.argv[2])
    m = read(folder)
    if sys.argv[1] == "depends":
        print("\n".join(depends(m)))
    elif sys.argv[1] == "summary":
        print(m["summary"]["en"])
    else:
        install(folder, Path(sys.argv[3]))


if __name__ == "__main__":
    main()
