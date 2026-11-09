# How CodaLinux works

CodaLinux is a rolling Arch system for x86-64 UEFI machines. It constructs each
installed system from signed packages in the official Arch repositories. Users
run `coda-update`; they do not run `pacman -Syu` against the active root.

## Storage and boot

Fresh installation creates this GPT layout:

| Partition | Size | Purpose |
| --- | ---: | --- |
| `coda-esp` | 1 GiB | systemd-boot, kernels and initramfs files |
| `coda-a` | 12 GiB | complete system slot A |
| `coda-b` | 12 GiB | complete system slot B |
| `coda-data` | remainder | persistent state, homes, sandboxes, cache and update work |

A system slot contains Arch `/usr`, package defaults in `/etc`, Coda's terminal
tools, Hyprland/AGS and every component required to boot. The selected slot is
mounted read-only. The desktop is part of that slot, so the updater validates one
coherent package and native-library set rather than a core/desktop matrix.

The initramfs mounts persistent state before systemd starts:

- `/home` and `/srv` are shared from `coda-data`.
- `/etc` starts with the selected slot's defaults and receives explicit persistent
  machine/account overrides.
- `/var` is private to each deployment, including its pacman database.
- iwd credentials, Bluetooth pairing state, rfkill state and logs are shared
  explicitly.
- `/tmp` is temporary memory storage.

This keeps user data and machine identity through an OS replacement without
sharing version-sensitive package/service state between two systems.

## Install and administer

Boot the Coda live ISO, inspect the target disk and
run:

```bash
lsblk -o NAME,SIZE,MODEL,MOUNTPOINTS
sudo coda-install --disk /dev/DEVICE --user alice
```

Installation requires at least 34 GiB, erases only the explicitly selected disk
after confirmation, and asks for a new account password. Root login remains
locked. Bash, tmux, `system-config`, networkd, iwd and resolved work without a
graphical session. Commander and worldR integration remain deferred.

## Update the system

```bash
sudo coda-update status
sudo coda-update
```

The updater freezes one Arch repository metadata snapshot, verifies package
signatures, shows the complete change plan and builds a new system from scratch.
Only the inactive slot is formatted. It generates that slot's kernel and
initramfs, checks bundled Coda native components against the selected Arch
libraries, and hashes the resulting files.

Before publishing, it builds a private UEFI disk containing an exact byte copy
of the candidate, its boot files and an isolated copy of current state. QEMU runs
under a dedicated unprivileged account in private namespaces. Production data
partitions are never attached writable. A successful guest must report the
expected deployment identity and one-time nonce.

Verification schedules the candidate for one boot; it does not reboot the
machine or replace the persistent default. On a user-initiated reboot, system
health checks confirm the trial and make it the default. If early boot or health
assessment fails, firmware returns to the previous confirmed system and the
transaction is recorded as failed. Another update cannot overwrite a protected
pending trial.

Local verification requires KVM and OVMF. It proves the candidate boots in that
virtual machine; physical GPU, Wi-Fi, audio, suspend and firmware support still
need tests on Coda's supported hardware set.

## Install applications

Run sandbox commands as an ordinary user:

```bash
coda-sandbox new tools
coda-sandbox install tools curl jq
coda-sandbox run tools jq --version
coda-sandbox shell tools
coda-sandbox update tools
```

One sandbox may contain multiple official Arch packages. Programs inside it
share a trust boundary and private data. Installed software is read-only at
runtime; Internet, LAN, host services, folders, devices and desktop integration
require explicit grants. Package installation can download independently of an
application's runtime network permission. Sandboxes use Bubblewrap and the host
kernel rather than a VM.

See [architecture.md](architecture.md), the [updater reference](core/update/README.md),
the [sandbox reference](docs/sandbox.md) and the current dated validation record
for implementation details and tested limits.
