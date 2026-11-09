# CodaLinux architecture

This describes the replacement implementation for **fresh installs**, not the retired prototype layout. Accepted choices are recorded in [docs/design-choice-log.md](docs/design-choice-log.md). Test evidence must be distinguished from the intended guarantees: unit tests and one QEMU model cannot certify arbitrary physical machines or every Arch application.

## Responsibilities

| Layer | Owns |
| --- | --- |
| Core | Install, boot, update coordination, networking, devices, services and terminal administration |
| Terminal | Bash, tmux and configuration clients; future Commander interface deferred |
| Desktop | Graphical session and graphical configuration clients inside each system slot; future worldR work deferred |
| Apps | Official Arch packages inside named multi-app sandboxes |
| Persistent state | Machine identity, credentials, configuration overrides, homes and app data |

`system-config` is available without a desktop. Its privileged helper authenticates the original calling process through polkit, accepts narrowly validated machine operations and keeps session operations unprivileged. See [core/system-config/README.md](core/system-config/README.md).

## Disk and boot identity

A fresh GPT installation uses a 1 GiB FAT32 EFI partition, two 12 GiB ext4 complete-system slots and an ext4 data partition consuming the remainder. Minimum disk size is 34 GiB; 64 GiB is the practical development size. Destructive operations resolve installation-specific disk and partition UUIDs and reject mismatches.

Each deployment names an exact system slot and private `/var` state generation. The desktop is part of the same system image. Boot artifacts are stored under `/boot/coda/<system-generation>/`; every kernel is paired with its own modules and initramfs.

| Runtime path | Source |
| --- | --- |
| `/` | Selected complete-system partition, read-only |
| `/boot` | EFI partition |
| `/coda/data` | Persistent data partition |
| `/usr` | Arch system, Coda terminal, desktop and configuration clients in the selected slot |
| `/etc` | Selected package defaults with persistent machine overrides above them |
| `/var` | Private state generation, including its own pacman database |
| `/home` | Shared persistent home directories |
| `/srv` | Shared persistent service data |
| iwd/Bluetooth/rfkill state and logs | Explicit shared paths under persistent data |
| `/tmp` | Temporary memory filesystem |

The initramfs composes these mounts before starting systemd. Package databases are never hidden beneath an unrelated shared `/var`. Machine accounts and credentials are retained; genuinely new service accounts are reconciled with collision checks. Persistent overrides require care: retaining an old configuration can prevent a new service from working, which is why candidate verification uses an isolated copy of current configuration.

## Complete-system transactions

`coda-update` resolves official Arch packages using one frozen repository metadata snapshot, verifies signatures and reviews the full change plan. It builds the complete system in isolation, checks bundled native Coda components against the resolved libraries, prepares private state, formats only the expendable inactive slot, and writes the candidate. Running and protected fallback slots are not update targets during an unresolved trial. Sandbox app updates are separate.

The local verifier uses a private disk fixture containing an exact byte copy of the candidate slot, copied boot files and private test state. QEMU runs as a dedicated unprivileged account with private namespaces and no writable production data attached. It checks boot identity, package consistency, required services, terminal readiness, greetd, Hyprland and AGS. The verifier requires KVM and OVMF.

After verification, content hashes are checked again before boot publication. The candidate receives a one-shot boot selection while the confirmed deployment remains the persistent default. A user-initiated reboot starts the trial. Automatic physical boot checks either confirm it or request a return to the fallback. Durable transaction records reconcile interruption around firmware selection and confirmation. A timer bounds assessment; the configured hardware watchdog adds protection where a functioning watchdog is available.

Power loss, unavailable firmware variables, broken storage and unsupported hardware can still require recovery media. QEMU boot success does not prove physical GPU, Wi-Fi, suspend or firmware compatibility. These need a defined hardware test matrix.

## Sandbox boundary

Each sandbox has minimal Arch userland, read-only installed software and private writable state. Multiple programs inside the same sandbox share a trust boundary. Bubblewrap, seccomp, user namespaces and systemd resource controls isolate them from the host; they share the host kernel and are not virtual machines.

Programs start offline. Internet, LAN and host-service access are separate grants, with namespace-local network enforcement. Host folders/devices and supported desktop communication are explicitly granted. Managed installation can download packages while ordinary app networking remains disabled. Package hooks execute in an isolated candidate; they do not gain unrestricted host access.

Package operations resolve coherent updates and present additions, upgrades, replacements and removals before confirmation. A successfully prepared generation becomes active only at the required idle boundary. Running apps are offered graceful shutdown; timeout aborts the operation without an automatic force-kill. Background services start only when explicitly requested.

Internal data is persistent across package operations. Deleting a sandbox removes that data after confirmation. Cloning copies internal credentials and data, then asks whether to copy external-access grants. Shared external folders are never recursively deleted or cloned. See [docs/sandbox.md](docs/sandbox.md) for commands and the actual enforcement limits.

## Scope and remaining validation

Fresh installations and disposable QEMU disks are the implementation target. Prototype migration, a hosted Coda binary repository, Commander/worldR UI development and universal hardware support are outside this first implementation.

The historical [robustness audit](docs/robustness-audit-2026-09-27.md) and [sandbox review](docs/sandbox-review-2026-09-27.md) describe faults in the old implementation. Source checks run with `scripts/check-core.sh`; the local QEMU harness exercises installation and generation transitions. The [2026-10-01 validation record](docs/validation-2026-10-01.md) separates the paths exercised in QEMU from remaining hardware and release-engineering gaps.
