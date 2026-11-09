# Scripts

## Iteration phases

- **Desktop UX trial/error** (hypr configs, AGS, wallpaper): `./scripts/qemu-desktop-dev.sh` — GTK QEMU + virtio-9p share of the host tree. No ISO rebuild. An installed qcow2 comes later. virtio-vga is 1920x1080; Hyprland pins `1920x1080@60` (`preferred` on virtio EDID is 640x480@120).
- **ISO smoke** (boot, greetd, first paint): `./scripts/qemu-boot-test.sh` (same 1920x1080 virtio-vga default)
- **Install + A/B e2e** (abox, local ISO): `./scripts/qemu-install-e2e.sh` — explicit disposable disk, fresh Arch installation, local update verification, automatic physical health acceptance and a deliberately failed trial/fallback
- **Package / vendor / squashfs changes**: `./scripts/build-iso.sh`

## Inventory

| Script | Purpose |
| --- | --- |
| `compose-package-lists.sh` | Build `archiso/packages.x86_64`, `install/packages.txt`, and the `packages` array in `user_configuration.json` (needs `python3`) |
| `install-system-config.sh` | Build/install system-config* into DEST; helpers CGO=0, **GUI CGO=1** (refuses static/headless) |
| `system-config-gui` | Settings launcher: Wayland + `UITK_PAINT=cpu` (virtio EGL skip); execs CGO binary |
| `check-package-lists.sh` | Reject forbidden / unofficial names |
| `check-wrapper-modes.sh` | Assert coda-* wrappers are +x and listed in archiso `file_permissions` |
| `build-iso.sh` | Native/rootless `mkarchiso`, or Docker/Podman **without sudo**; vendors AGS |
| `vendor-ags.sh` | Compile pinned AGS/Astal into airootfs `/usr/local` (works unprivileged via a staging sysroot) |
| `vendor-hyprbars.sh` | Compile pinned hyprbars against official `hyprland` headers into `/usr/local/lib/hyprland` |
| `coda-install` | Fresh offline installer from the ISO's signed Arch snapshot: explicit disk/password, complete-system A/B slots |
| `stage-offline-install-cache.sh` | Resolve, verify and embed the signed package transaction used by fresh installation |
| `coda-install-layout.py` | Size planner + `check` / `minimums` (1 GiB ESP, two 12 GiB slots, at least 8 GiB data; 34 GiB minimum, 64 GiB recommended for QEMU) |
| `coda-install-split.py` | Retained prototype classifier; not used by the complete-system installer/update path |
| `coda-install-ab.sh` | Compatibility entry forwarding to the generation installer |
| `coda-install-post.sh` | Retired legacy entry; refuses mutation |
| `coda-update` | Go engine: complete-system generations, local QEMU verification, status and automatic boot health |
| `coda-slot` | Retired mutation commands; migration message and read-only status forwarding |
| `coda-install-verify.sh` | Retired entry; refuses legacy checks and directs callers to generation verification |
| `qemu-install-e2e.sh` | Disposable local QEMU install/update harness; explicit ISO, new output directory and two Arch Archive dates |
| `qemu-generation-e2e.py` | Fresh signed Arch install, real A/B update, nested-QEMU verification, automatic confirmation, deliberate failed trial and fallback evidence |
| `coda-pacman-init.sh` | Live keyring oneshot (after graphical; no-ops if already populated) |
| `coda-hyprland` | greetd session wrapper (VM-safe env, execs `start-hyprland`) |
| `coda-ags` | Start or message the vendored AGS shell (`ags run` / `ags toggle`); cds to `$HOME`/`/tmp` first |
| `coda-hypr-ws` | Workspace add/remove, tile↔overlapping-float, and taskbar focus/minimize |
| `coda-hyprlock` | Start hyprlock with `/etc/xdg/hypr/hyprlock.conf` |
| `coda-hyprpaper` | Start hyprpaper with the xdg config (`monitor = *`); log `/tmp/hyprpaper.log` + `/var/log` |
| `coda-wallpaper` | Session wallpaper: hyprpaper first, `swaybg` fallback; logs which backend won |
| `coda-sync-desktop-from-host.sh` | Guest helper: copy hypr / wallpaper / AGS from the 9p share; restart AGS as the seat user (tty2/root must not inherit `/run/user/0`) |
| `import-wallpaper.sh` | Copy a host still into `branding/wallpapers/default.png` (never generates) |
| `gen-wallpaper.py` | Fallback still only; refuses to overwrite a committed PNG |
| `coda-settings` | Settings hub helpers: display, hypr gaps/animations, workspaces, wallpaper, Wi-Fi, BT, audio, power, about |
| `coda-sandbox` | Named Arch sandboxes under `~/.coda/sandboxes-v2` with reviewed package transactions, explicit grants and foreground/background lifecycle controls |
| `qemu-sandbox-e2e.sh` | Disposable QEMU coverage for signed Arch installation, network separation, lifecycle, filtered IPC and failed-candidate isolation |
| `coda-live-setup.sh` | Creates `live` user, empty-password autologin, timezone/locale |
| `qemu-boot-test.sh` | Boot the live ISO under QEMU/KVM + OVMF (preferred automated ISO smoke path; serial + QMP screenshots; virtio-vga 1920x1080) |
| `qemu-desktop-dev.sh` | Interactive GTK QEMU + virtio-9p host share for desktop UX iteration (virtio-vga 1920x1080) |
| `hooks/nvidia.sh` | NVIDIA detect/install placeholder (no-op) |

Run compose + check after editing `packages/*.txt`.
