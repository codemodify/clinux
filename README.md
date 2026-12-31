# clinux

clinux is a desktop Linux distribution for PCs and laptops with Intel or AMD
processors. It is [blinux](https://github.com/codemodify/blinux) with a graphical
desktop. The desktop is written from scratch: its own window manager, drawing
straight on the graphics card, with no X11 desktop, GTK or Qt underneath.

clinux is part of **Coda Linux**, a family of three distributions. Each one contains the
one before it:

| Distribution | What it is | For | Repository |
|---|---|---|---|
| **alinux** | Arch Linux, with tools to install, update and configure it | servers, cloud machines, containers | [alinux](https://github.com/codemodify/alinux) |
| **blinux** | alinux, made hard to break: two system copies, sandboxed apps, encryption | machines used every day, from the terminal | [blinux](https://github.com/codemodify/blinux) |
| **clinux** | blinux, with a graphical desktop | desktop PCs and laptops | this one |

So a clinux machine also has everything blinux has: updates that are checked before they
are used and can be taken back, apps in sandboxes, an encrypted data partition, Secure
Boot and hibernation. Installing, updating and the settings themselves are alinux's and
blinux's; this repository adds the desktop.

> Early version, for developers. It has been tested mostly in virtual machines. Do not install it on a disk whose contents matter.

## Download, install, update

clinux is in **beta**. Get the installer image from the [latest release](https://github.com/codemodify/clinux/releases/latest): download all of its `.zip` parts into one folder and open the `.zip` with 7-Zip, Keka, The Unarchiver or `7z x`. Write the ISO to a USB stick and start the PC from it, with Secure Boot off (beta builds are signed with a development key). It installs from a window that finds the graphics driver that works on the PC. x86_64 PCs with UEFI.

If the installer does not work on a PC, its logs are already on the stick: during the beta the installer image adds a partition named CODA-LOGS to the stick, in the room after the image, and keeps every start's logs there in a folder of its own, also when the PC hangs and is switched off. Plug the stick into any computer, copy the folder of that start, and attach it to an [issue](https://github.com/codemodify/clinux/issues). Ctrl+Alt+F2 opens a shell on the installer image.

Installed machines update with `sudo system-update`, then a restart. Updates come from this repository's [update channel](https://github.com/codemodify/clinux/releases/tag/channel) and from Arch.

## Components

Each package below is built from this repository.

| Package | Program | What it does |
|---|---|---|
| `clinux-desktop` | `clinux-display` | The display server and window manager: owns the screens, keyboard and mouse, and draws every window and its frame on the graphics card (Wayland, and X11 apps through Xwayland) |
| | `clinux-windows` | Decides where windows go and what shortcuts do: stacked, tiled, in a strip or in stages, with workspaces and rules per app |
| | `clinux-shell` | The panel, dock, launcher, quick settings, notifications, tray, widgets, screenshots and the desktop portal apps talk to |
| | `clinux-lock` | The lock screen (password, PIN or fingerprint), and the login screen's password box |
| | `clinux-login` | Logs people in: runs the login screen and starts each person's session. If the login screen cannot start, it hands the screen back to a text console and turns on basic graphics for the next start |
| | `clinux-session` | A person's session: starts `clinux-display` and the desktop's services, until logout |
| | `clinux-settings` | The Settings window: shows and changes whatever `system-config` offers |
| | `clinux-open` | Opens links, folders and files in the right app (the desktop's `xdg-open` and `xdg-mime`) |
| | `clinux-applet-load` | A panel add-on: how busy the processor is and how much memory is used |
| | first login | At each person's first login, makes a sandbox named "apps" with App Katalog in it |
| | health check | Checks every new system copy before it is accepted, for example that the lock screen can check passwords |
| | hardware rules | The graphics drivers each card needs: Intel, AMD, nouveau for older NVIDIA cards, and NVIDIA's own driver for GeForce 16 / RTX 20 and later |
| `clinux-installer` | `clinux-install` | The installer window, on the installer image only. It asks the questions alinux's installer needs and lets that installer do the work |
| `terminal` | `terminal` | The Terminal window: shows blinux's `terminald` sessions as tabs |
| `file-explorer` | `file-explorer` | File Explorer: browses, opens, copies, moves, renames and trashes files, in tabs; also opens folders that other programs hand over ("Show in folder") |

`terminal` and `file-explorer` are built from their own repositories (Terminal, File
Explorer); `scripts/build-packages.gos` names the commit of each that was tested here.

### Apps

The system comes with two apps: Terminal and File Explorer. Every other app comes
from **App Katalog**, which runs in the "apps" sandbox made at the first login and
installs from the codemodify.net registry. Apps installed there are in the launcher and
open their file types.

## Folders

| Folder | Contents |
|---|---|
| `distro.json` | What makes this clinux: its name, its parent (blinux), its packages and its disk sizes |
| `window-manager/` | `clinux-display`, `clinux-windows`, `clinux-shell`, `clinux-lock`, `clinux-login`, `clinux-open` and the panel add-ons ([readme](window-manager/readme.md)) |
| `settings/` | `clinux-settings` |
| `installer/` | `clinux-install` |
| `packaging/` | The packages above, and the session's files |
| `branding/` | The wallpaper |
| `scripts/` | Builds, releases, the VM tests and a VM to try it by hand, in Go Script |
| `docs/` | The roadmap, the window manager's plan, and the studies behind the desktop |

## Build

blinux must be in the folder next to this one, or named with `BLINUX`. The desktop also
needs goframework, and the Terminal and File Explorer repositories, beside it.

```sh
scripts/gos.sh scripts/build-packages.gos      # the packages, into build/packages
cd ../blinux
../alinux/scripts/gos.sh scripts/build-iso.gos --distro ../clinux/distro.json --packages ../clinux/build/packages
```

The installer image starts the installer window. If the window cannot start, alinux's
text installer takes its place; quitting either leaves a shell, and
`clinux-install-session` starts the window again.

## Test and try

```sh
scripts/gos.sh scripts/test-matrix.gos                                         # what every release must pass
scripts/gos.sh scripts/qemu-desktop-test.gos --iso IMAGE --out build/desktop   # install, log in, use the desktop
scripts/gos.sh scripts/try-vm.gos start                                        # use it by hand in a window
scripts/gos.sh scripts/try-vm.gos change                                       # bring changes into that VM
```

`scripts/gos.sh` runs the scripts with the `gos` that blinux ships.

## Releases

```sh
scripts/gos.sh scripts/release.gos VERSION CHANNEL_URL
```

makes `build/release/VERSION`: the update channel (a signed package repository, to be
published at CHANNEL_URL), the installer image, whose machines follow that channel, and
signed checksums. `ALINUX_SIGNING_HOME` names the GnuPG folder of the release key;
without it, alinux's development key signs, as for the beta releases. Installed machines use
Secure Boot with keys of their own, so a release needs no key from anyone else.

What must be done before the first public release is listed at the end of
[docs/roadmap.md](docs/roadmap.md).

## License

[The Free License](license).
