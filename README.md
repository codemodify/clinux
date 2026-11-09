# CodaLinux

CodaLinux is an experimental Arch Linux distribution for Intel/AMD x86-64 machines. Two immutable system slots each contain a complete Arch-based system, including the terminal and Coda desktop. Applications live in named Bubblewrap sandboxes on persistent storage.

The system and sandbox implementation have been rebuilt around reviewed, recoverable updates. It is **not yet a validated daily-driver release**. Existing prototype installations are not migrated.

## Current design

| Area | Choice |
| --- | --- |
| Platform | x86-64, UEFI, systemd-boot; QEMU validated, small physical support set pending |
| Core | Official Arch packages; two immutable ext4 system slots |
| Updates | `coda-update`; prepare the inactive slot, verify locally in QEMU, trial it on the next user-initiated reboot |
| Recovery | Keep the confirmed deployment as default until automatic boot health checks succeed |
| Persistent storage | Separate data partition for accounts, settings, homes, `/srv`, private `/var` generations and sandbox data |
| Terminal | Foot, Bash, tmux and `system-config`; Commander integration deferred |
| Networking | systemd-networkd, iwd and systemd-resolved |
| Desktop | Hyprland/AGS in each system slot; worldR integration deferred |
| Applications | Official Arch packages in named multi-app sandboxes; offline by default |
| Isolation | Bubblewrap namespaces, seccomp and resource controls; no per-app virtual machines |

See [architecture.md](architecture.md), the [accepted decisions](docs/design-choice-log.md), the [updater implementation](core/update/README.md), the [sandbox reference](docs/sandbox.md), and the [2026-10-01 validation record](docs/validation-2026-10-01.md). The [prototype audit](docs/robustness-audit-2026-09-27.md) records why the original implementation needed replacement.

## Build and checks

```bash
./scripts/compose-package-lists.sh
./scripts/check-package-lists.sh
./scripts/check-core.sh
./scripts/build-iso.sh
```

The build uses native Arch tooling or an already available container runtime. Package lists live in `packages/`. Coda's compiled tools and boot integration are staged into the ISO; Arch packages supply the operating system. `scripts/stage-core-payload.sh DEST` stages just Coda's own terminal tools for development fixtures.

The live ISO contains the current desktop and uses it as the authored payload for fresh complete-system slots. Building an ISO does not establish that installation, updates, recovery or physical hardware work. Use the local QEMU integration harness described in [scripts/README.md](scripts/README.md); it creates disposable disks and keeps evidence under `out/`.

## Fresh installation

Boot a freshly built Coda live ISO. Fresh installation is offline; identify the
target disk, then run:

```bash
sudo coda-install --user YOUR_USER
```

The interactive installer lists writable, unmounted disks large enough for Coda
and asks which one to erase. It shows that disk again for explicit confirmation
and prompts for a new password. `--disk /dev/DEVICE` remains available for
automation; Coda never silently picks the first disk. There is no default
installed password, and root login stays locked. The layout requires at least
34 GiB: a 1 GiB EFI partition, two 12 GiB complete-system slots and persistent
data. A 64 GiB disk is the practical QEMU development size.

After reboot, ReGreet presents a graphical authenticated login and launches the
Coda Hyprland session. Automatic login is not enabled on installed systems.
Press `Super+Return` in the desktop to open Foot. The terminal starts Bash; tmux
is also installed.

The ISO embeds the signed Arch package transaction used for installation. An
installed system reaches newer rolling Arch packages later through
`coda-update`; the installer does not contact mirrors.

## System updates

```bash
sudo coda-update status
sudo coda-update           # update the complete system
sudo coda-update status
```

The updater shows the complete package change plan for review. It resolves one coherent transaction from the current official Arch repositories, builds the inactive slot from scratch, and verifies the exact candidate system and boot artifacts in an isolated local QEMU/OVMF fixture before scheduling a one-shot boot. Local KVM and OVMF are required. Automatic health checks confirm a successful trial; the previous confirmed deployment remains the fallback until then.

Use these commands instead of `pacman -Syu` on the installed system. Sandbox package updates are separate. Manual slot promotion and the old `--from-iso` update path are retired.

## Applications

```bash
coda-sandbox new work
coda-sandbox install work git jq
coda-sandbox shell work
coda-sandbox run work jq --version
coda-sandbox update work
coda-sandbox remove work jq
coda-sandbox clone work work-copy
coda-sandbox del work-copy
```

One sandbox can contain multiple applications; those applications share its permissions and private data. Separate sandboxes are separate trust boundaries. Programs start offline, use read-only installed software and receive explicit grants for outside access. Managed package downloads are independent of app networking. Delete removes internal data after confirmation; clone asks whether to copy external-access grants.

New sandboxes use `~/.coda/sandboxes-v2`; old prototype stores are not adopted. See [docs/sandbox.md](docs/sandbox.md) for grants, background programs and limitations.

## Source layout

- `core/update/`: update transactions, installer and boot recovery.
- `core/sandbox/`: package transactions and app isolation.
- `core/system-config/`: terminal/GUI clients and authorized system configuration.
- `archiso/`, `packages/`, `scripts/`: image assembly and local verification.
- `desktop/`, `sessions/`: existing prototype desktop.
- `docs/`: decisions, audits and command contracts.

Report issues and hardware results through [GitHub issues](https://github.com/codemodify/codalinux/issues).
