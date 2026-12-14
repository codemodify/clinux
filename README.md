# CodaLinux

A desktop Linux distribution for Intel and AMD machines. It is built on
[Baseline Linux](https://github.com/codemodify/baselinelinux), which brings the latest
Arch, updates that are checked before they are used and can be taken back, sandboxed apps
and one tool for every setting. CodaLinux adds the desktop.

This is an early version for its developers, tested in virtual machines only. Do not
install it on a disk whose contents matter.

## What is here

| Folder | Contents |
|---|---|
| `distro.json` | What makes this CodaLinux: its name, its packages, its disk sizes |
| `desktop/` | The window manager's settings, the panel, the lock screen, see [its readme](desktop/README.md) |
| `settings/` | The settings window, which shows whatever `system-config` offers |
| `packaging/` | The packages `codalinux-desktop` and `commander`, the file manager |
| `branding/` | The wallpaper |
| `scripts/` | Build the packages, try the desktop in a VM, test an installation |
| `core/system-config/` | The former settings tool. It goes once Baseline's can also set up printers and hibernation |

Installing, updating, sandboxes and the settings themselves are Baseline's. A setting that
is missing is added there, and then shows up in the settings window by itself.

## Build

Baseline Linux must be in the folder next to this one, or named with `BASELINE`.

```sh
scripts/build-packages.sh                     # into build/packages
cd ../baselinelinux
scripts/build-iso.sh --distro ../codalinux/distro.json --packages ../codalinux/build/packages
```

The settings window and Commander also need goframework and Commander beside it; the
top of `scripts/build-packages.sh` says where they are expected.

## Test and try

```sh
scripts/qemu-desktop-test.py --iso IMAGE --out build/desktop   # install, log in, use it
scripts/try-vm.py start                                        # use it by hand in a window
scripts/try-vm.py change                                       # bring changes into that VM
```

The choices behind the first prototype are in
[docs/design-choice-log.md](docs/design-choice-log.md). Where they differ, Baseline's
`design.md` is what counts.
