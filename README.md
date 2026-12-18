# clinux

A desktop Linux distribution for Intel and AMD machines. It is built on
[blinux](https://github.com/codemodify/blinux), which brings the latest
Arch, updates that are checked before they are used and can be taken back, sandboxed apps
and one tool for every setting. clinux adds the desktop.

This is an early version for its developers, tested in virtual machines only. Do not
install it on a disk whose contents matter.

## What is here

| Folder | Contents |
|---|---|
| `distro.json` | What makes this clinux: its name, its packages, its disk sizes |
| `window-manager/` | Our own window manager, with the panel, the lock and the login screen, see [its readme](window-manager/readme.md) |
| `settings/` | The settings window, which shows whatever `system-config` offers |
| `installer/` | The installer window. The installer image shows it alone on our own display; blinux's installer does the work |
| `packaging/` | The packages `clinux-desktop`, `clinux-installer` (on the installer image only) and `commander`, the file manager; `suite/` packs every other default app from its App Katalog manifest |
| `branding/` | The wallpaper |
| `docs/window-manager.md` | The plan for the window manager, and how far it is |
| `scripts/` | Build the packages, try the desktop in a VM, test an installation |

Installing, updating, sandboxes and the settings themselves are blinux's. A setting that
is missing is added there, and then shows up in the settings window by itself.

## Build

blinux must be in the folder next to this one, or named with `BLINUX`.

```sh
scripts/gos.sh scripts/build-packages.gos      # into build/packages
cd ../blinux
scripts/build-iso.sh --distro ../clinux/distro.json --packages ../clinux/build/packages
```

The desktop and its apps also need goframework, Commander and the other apps of the
goframework suite beside it; `scripts/build-packages.gos` names them, and the commit of
each that was tested on this desktop.

## The default apps

Mail, team chat, LAN chat, music, videos, pictures, podcasts, documents, sheets,
presentations, the calculator and secretvault come installed: the goframework suite, each
built from its own commit with its own build script. Their menu entries, icons and file
types come from each app's App Katalog manifest; the desktop opens pictures, music,
videos and office files with them. Each runs in a sandbox of its own, on the system's
files, with only the access its manifest asks for (network, the person's folders,
notifications; sound for players and chats): `packaging/suite` writes a blinux sandbox
profile for each, and every user gets them at login. Settings shows them under Apps, as
part of the system, with that access.

## Releases

```sh
scripts/gos.sh scripts/release.gos VERSION CHANNEL_URL
```

makes `build/release/VERSION`: the update channel (a signed package repository, to be
published at CHANNEL_URL as it is), the installer image, whose machines follow that
channel, and signed checksums. `ALINUX_SIGNING_HOME` names the GnuPG folder of the
release key; without it alinux's development key signs, for tests only. Machines check
every package against that key. Installed machines use Secure Boot with keys of their own
(see blinux's design.md), so a release needs no key from anyone else.

## Test and try

```sh
scripts/gos.sh scripts/test-matrix.gos                                  # what every release must pass
scripts/gos.sh scripts/qemu-desktop-test.gos --iso IMAGE --out build/desktop   # install, log in, use it
scripts/gos.sh scripts/try-vm.gos start                                 # use it by hand in a window
scripts/gos.sh scripts/try-vm.gos change                                # bring changes into that VM
TRY=build/try2 scripts/gos.sh scripts/try-vm.gos install IMAGE          # the installer, in a second VM
```

The tests and scripts are in Go Script; `scripts/gos.sh` runs them, with the gos that
blinux ships, built into build/tools. A machine with gos on its PATH runs them directly.

The installer image starts the installer window on the first console. If our display
cannot start there, blinux's installer in text takes its place. Quitting either leaves
a shell; `clinux-install-session` starts the window again.

The choices behind the first prototype are in
[docs/design-choice-log.md](docs/design-choice-log.md). Where they differ, blinux's
`design.md` is what counts.
