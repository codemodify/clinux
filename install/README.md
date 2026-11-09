# CodaLinux installation

`coda-install` performs a fresh offline installation through the Coda generation
engine. The ISO contains one coherent set of signed official Arch packages and
builds a complete terminal and desktop system without network access. The live
ISO also supplies the installer and authored Coda tools; its mutable root is not
the installed system image.

This path creates a new installation and erases the explicitly selected disk.
It does not migrate legacy mutable Coda installations or their real data.

## Requirements and layout

Use an Intel/AMD x86-64 UEFI machine or a disposable QEMU guest. Local update
verification requires KVM and OVMF; testing an update inside QEMU requires nested
KVM as well. A Coda ISO must contain the current installer, generation engine
and core payload. An older ISO needs a freshly staged payload for development
tests, as the harness below does.

The generation installer requires at least 34 GiB and creates:

| Partition | Filesystem | Size | Role |
| --- | --- | --- | --- |
| `coda-esp` | FAT32 | 1 GiB | UEFI boot loader and generation boot assets. |
| `coda-a` | ext4 | 12 GiB | Initial immutable complete system. |
| `coda-b` | ext4 | 12 GiB | Inactive complete-system slot, initially unused. |
| `coda-data` | ext4 | Remainder | Home, persistent state, sandboxes, package cache and update work. |

The minimum is a layout floor, not a capacity estimate for applications and
updates. The disposable integration harness defaults to a 64 GiB virtual disk.
Shared data currently has no per-sandbox byte/inode quota; see
[storage limits](../docs/system-storage-limits.md) before treating app isolation
as protection against disk exhaustion.

System roots are read-only after construction. Machine configuration overrides
live on data, above each generation's package defaults. Version-sensitive
`/var`, including the package database, is private to a state generation. Home,
iwd credentials, Bluetooth pairings, rfkill settings and logs are shared
explicitly. See [generation state](../core/update/README.md#state-and-identity)
for the directory layout.

## Interactive installation

Boot the live ISO in UEFI mode. Internet access is not required; the installer
does not contact package mirrors. It uses the signed Arch transaction embedded
in the ISO.
Inspect the disks before choosing the disk to erase:

```bash
lsblk -o NAME,SIZE,MODEL,MOUNTPOINTS
sudo coda-install --user alice
```

The installer lists writable, unmounted whole disks large enough for Coda and
asks which one to erase. It displays the chosen disk again, asks for explicit
erase confirmation, and securely prompts twice for the new account password.
It never silently chooses the first disk. For automation, pass
`--disk /dev/DEVICE --yes --password-stdin`; targets with mounted filesystems or
swap are refused. After confirmation, the installer partitions and formats the
chosen disk, copies the ISO's authenticated package snapshot to `coda-data`, and
assembles the initial system directly in `coda-a`. The live ISO's RAM-backed
writable layer is not used for the package tree.

After installation, remove the installation medium and reboot. ReGreet presents
a graphical login and launches the selected Coda Hyprland session after
authentication. The supplied account uses Bash and is an administrator through
`wheel`; root login remains locked. There is no installed autologin or shipped
default password.

The installation is the package snapshot carried by that ISO. Later
`coda-update` runs resolve current signed packages from Arch's rolling
repositories; rebuilding ISO releases does not gate installed-system updates.

Every installed slot includes Foot, Bash, tmux and the current Hyprland/AGS
desktop. In the graphical session, `Super+Return` opens Foot with the user's
Bash shell.
The retired `--terminal` and `--desktop` split is rejected. Authored native
components must link against the resolved Arch packages or installation fails.
Commander and worldR are not implemented yet.

For controlled automation, `--yes --password-stdin` explicitly accepts erasing
the selected disk and reads one password line from standard input. Arrange
stdin through a protected secret source; do not place the password in arguments
or environment variables. There is no `CODA_INSTALL_DISK=auto` path.

## Terminal operation and updates

The installed system includes Foot, Bash, tmux, `system-config`,
`system-config-tui`, systemd-networkd, iwd, resolved and ordinary
service/device administration tools.
The configuration services run without a graphical session. For Wi-Fi,
`system-config wifi connect INTERFACE 'SSID'` prompts for the secret and
administrator authentication. See [system-config](../core/system-config/README.md)
for supported settings and recovery tools.

```bash
sudo coda-update status
sudo coda-update
```

The update command rebuilds the inactive complete-system slot from official Arch
packages. The desktop travels with that slot, eliminating a separate compatibility
matrix. Local QEMU verification must pass before a trial is scheduled. A pending
trial cannot be overwritten by a second update.

Preparation leaves the running kernel and confirmed default unchanged. Reboot
when ready; boot health assessment automatically confirms the trial or selects
the protected fallback. There is no manual `--promote` step. `pacman -Syu` on the
running host, `--from-iso`, and manual `coda-slot` mutation are not supported
update paths. Read the [updater reference](../core/update/README.md) for the
transaction and recovery behavior.

Applications are installed as a regular user through
[`coda-sandbox`](../docs/sandbox.md). Their stores live in persistent home, and
their package transactions do not modify the core.

## Local QEMU integration

The harness requires an explicit existing local ISO and a new output directory.
It creates its own regular qcow2 disk, uses guest `/dev/vda`, and shares no host
folders or block devices. It requires host KVM/nested KVM, OVMF, Go and the core
payload build dependencies. Choose two available Arch Archive snapshots with
different kernel versions so the test exercises an actual kernel transition.

```bash
./scripts/qemu-install-e2e.sh \
  --iso /absolute/path/to/codalinux.iso \
  --out out/generation-e2e-new \
  --baseline-date 2026-09-17 \
  --update-date 2026-09-27
```

The launcher runs `scripts/qemu-generation-e2e.py`. It stages the current core
payload, downloads from the selected snapshots, installs a fresh complete
system, and boots it. It then checks installed system/services, real terminal
administrator authentication and two-user isolation before exercising
`coda-update --yes` and normal reboot-based confirmation. It checks that
preparation leaves the running kernel unchanged, a second pending update
is refused, and account credentials, machine settings and data survive the
transition. Another normal reboot checks that the confirmed default persists.
The harness then prepares and locally verifies another candidate, deliberately
damages only that disposable inactive slot, and proves that the failed one-shot
boot returns to the confirmed deployment. It verifies that the pending state is
cleared, the failed operation is recorded, credentials/data remain unchanged,
and a further reboot still selects the confirmed default.

The output directory contains serial/command logs, verifier evidence, state
snapshots and `result.json`. A generated guest password is saved only in the
private output directory for fixture access. The VM is stopped on completion
or failure unless `--keep` is explicit. `--dry-run` checks arguments and prints
the plan without creating a VM or output directory; `--help` lists options.

A passing harness run establishes that specific fixture's complete-system installation,
successful update transition and one initramfs-level automatic fallback. It does
not establish physical device support, every desktop interaction, every interruption
point, firmware failure mode or storage fault. Engine fault tests cover more
transaction boundaries; retain actual logs when recording a test result.

## Historical files

`user_configuration.json`, `packages.txt` and `profiles/codalinux.py` are retained
archinstall references. They are not the first-install driver or a source of
current credential, locale, service or update policy. The active public entry
point is [`scripts/coda-install`](../scripts/coda-install), which invokes the
generation engine. [How Coda works](../how-it-works.md) describes the current
core, terminal, desktop, app and persistent-state responsibilities.
