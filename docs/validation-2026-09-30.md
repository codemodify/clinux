# Validation record — 2026-09-30

This records tests run against the replacement fresh-install architecture. It
is evidence for one local QEMU/KVM/OVMF machine model, not a hardware support
claim. Generated evidence is under `out/` and is intentionally excluded from
source control.

## Terminal core installation and update

The disposable fixture `out/generation-e2e-20260928` used a new 64 GiB qcow2
disk. A fresh online installation was built from signed Arch Archive packages
dated 2026-09-17, then updated from the 2026-09-27 archive.

- The first boot used slot A, deployment
  `20260930T054140-220c1bd9724ba99e`, Linux `7.2.6-arch2-1`.
- The updater constructed slot B, deployment
  `20260930T055222-a878b91edee44549`, Linux `7.2.7-arch1-1`.
- The candidate booted in the nested local verifier before publication. Its
  result, serial log and content hashes were retained.
- A second update request was refused while B was pending.
- The running A system and its package inventory did not change while B was
  prepared.
- The next boot selected B once. Automatic health checks confirmed it, changed
  the durable default, and kept A as fallback. A further reboot selected B.
- User identity, password/subordinate-ID records, machine ID, home marker, iwd
  credential, Bluetooth state, rfkill state and machine override hashes matched
  before and after the update.
- DNS, read-only root, private generation `/var`, bash, tmux, required units,
  polkit-backed CLI/TUI authorization and watchdog configuration passed.

The primary machine-readable results are
`out/generation-e2e-20260928/result-final.json`,
`confirmed-default-final.json`, `candidate-final.json`, and the
`verification-final-*` files.

Two defects were found without replacing the confirmed system during this run:
an unsupported `bootctl get-default` call and an unnecessary virtual GPU on the
terminal-only nested verifier. Both were corrected before the successful B
candidate. The installed B updater, a clean build from the final source tree,
and the updater in the final ISO are byte-for-byte identical with SHA-256
`6666c72ffd43b46e615f9daf1c57855adf7917496af077f311bea7f04d57984c`.

## Automatic failed-trial recovery

A second locally verified deployment,
`20260930T060233-e74c911e2440be8b`, was scheduled into inactive slot A. After
capturing its successful nested-QEMU evidence, the fixture deliberately removed
its data-partition identity marker. This damage was limited to the disposable
candidate.

The one-shot A boot stopped in the initramfs with `Invalid Coda data identity`
and rebooted. Firmware then selected confirmed B. Reconciliation cleared the
pending candidate and recorded the operation as failed; it did not promote A.
Package identity, credentials and all persistent-state hashes remained unchanged.
A further ordinary reboot again selected B. See
`out/generation-e2e-20260928/fallback-result.json`,
`serial-after-failed-trial.log`, `after-fallback.json`, and the
`fallback-verification-*` files.

The reusable `scripts/qemu-generation-e2e.py` harness now includes both the
successful A-to-B transition and this deliberately failed A trial.

## Sandboxes and system configuration

The disposable sandbox fixture under `out/sandbox-final-e2e-20260928` passed:

- signed official Arch package installation;
- offline, Internet, LAN and host-service network separation for IPv4 and IPv6;
- grant revocation after address changes;
- foreground and explicit background lifecycle controls;
- filtered message-bus access and failed package-candidate isolation;
- an offline PostgreSQL server/client round trip through the sandbox's shared
  private Unix socket, while TCP loopback remained unavailable.

The fresh installed system also passed real two-account CLI and TUI polkit
authorization checks for `system-config`; calls were tied to peer credentials
and secrets were not placed in command arguments.

## Final ISO

`out/final-iso/codalinux-2026.09.30-x86_64.iso` was built from the final source
tree and UEFI smoke-booted in a new QEMU fixture. Its size is 2,153,754,624 bytes
and its SHA-256 is
`6b0ddc9e793b6fcbcb0accdaaee64f6977bddced3111fcc79ef294ad125f83b4`.

The smoke boot reached Hyprland and AGS through greetd, had no failed systemd
units, resolved DNS, exposed the update and sandbox CLIs, and included OVMF,
`virtio-vga`, 9p modules and all sandbox runtime dependencies. The result is in
`out/final-iso-smoke-20260930/iso-smoke-result.json`.

Source validation passed `scripts/check-core.sh`, race-enabled Go tests, Go vet,
Python/shell checks, package-list checks, executable-mode checks and
`git diff --check`.

## What this does not establish

- No physical Intel/AMD machine has passed the proposed support matrix yet.
  GPU, Wi-Fi, Bluetooth, audio, suspend, firmware and watchdog behavior remain
  hardware-specific risks.
- The optional prototype desktop composition and managed native rebuild path
  have not passed a coordinated core/desktop generation update.
- There is no signed Coda-authored helper release channel yet.
- Sandboxes have runtime resource limits but no persistent byte/inode quotas or
  automatic abandoned-work recovery.
- The ESP and data partition remain shared failure domains. A/B roots do not
  replace backups, recovery media, Secure Boot policy or storage encryption.
- Prototype migration is deliberately outside the fresh-install scope.

The current terminal core is suitable for continued destructive QEMU testing
and a small physical-hardware bring-up. It should not be described as a proven
daily-driver release until the hardware, desktop, release-channel, quota and
recovery gaps above are closed.
