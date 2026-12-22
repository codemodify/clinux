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
| `packaging/` | The packages `clinux-desktop`, `clinux-installer` (on the installer image only), `terminal` and `file-explorer` |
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
../alinux/scripts/gos.sh scripts/build-iso.gos --distro ../clinux/distro.json --packages ../clinux/build/packages
```

The desktop also needs goframework, and the Terminal and File Explorer repositories,
beside it; `scripts/build-packages.gos` names the commit of each that was tested on this
desktop.

## Apps

The system comes with two apps of the goframework suite: Terminal and File Explorer
(which opens the folders other programs hand over). Every other app comes from App
Katalog: at each person's first login, a sandbox named "apps" is made with App Katalog
in it, following the codemodify.net registry (`packaging/clinux-desktop/first-login`).
Apps installed there are in the launcher and open their file types.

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

Before the first release, the list at the end of docs/roadmap.md must be done.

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
