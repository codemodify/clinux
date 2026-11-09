# Validation record — 2026-10-01

This records destructive tests of the first complete-system A/B architecture on
one local QEMU/KVM/OVMF machine model. Generated evidence is under
`out/system-slots-e2e-v4-20261001` and is excluded from source control. It is not
a claim of support for arbitrary physical hardware.

## Fresh installation and real Arch update

A new 64 GiB qcow2 disk was installed from signed official Arch Archive packages
dated 2026-09-17. The layout was a 1 GiB ESP, two 12 GiB system slots and the
remaining data partition.

- Slot A booted as deployment `20261001T065748-4f2ab31c676e9cf0` with Linux
  `7.2.6-arch2-1`.
- The initial run exposed a live-ISO greetd autologin configuration copied into
  an installed slot. Installation now writes a generic authenticated greetd
  configuration instead.
- An update resolved the 2026-09-27 Arch snapshot and built the complete terminal
  and desktop system in slot B with Linux `7.2.7-arch1-1`.
- A first verifier attempt safely refused publication when QEMU 11.1's modular
  `virtio-vga` device segfaulted under nested KVM. Direct device tests reproduced
  the host QEMU crash outside Bubblewrap. The verifier now uses emulated VGA;
  UEFI, the real candidate kernel/initramfs, graphical target, greetd,
  Hyprland/AGS and the authenticated guest nonce remain in the test.
- The repaired verifier passed, and only then published deployment
  `20261001T071414-2ebf70d95b1d4f56` for a one-shot boot.
- Slot B booted, passed automatic physical health assessment, became the durable
  default and booted again. Its root was read-only; its private `/var`, greetd,
  graphical target, required Arch packages and Coda desktop binary linkage
  passed `scripts/check-installed-core.py` plus explicit `ldd` checks.
- Hashes for the user home marker, machine override, iwd credential, Bluetooth
  and rfkill state, and machine ID were identical before and after the update.

The signed package cache was retained on data and reused by later candidate
builds. The active slot and its package database were never upgraded in place.

## Deliberately failed trial and fallback

The fixture built and locally verified deployment
`20261001T072642-6da1de83103fe6ec`, then removed its required data-partition
identity marker while it was still inactive. On the one-shot boot:

- initramfs printed `Coda state could not be mounted. Rebooting to the protected fallback.`;
- firmware returned to confirmed deployment `20261001T072049-0b59f32e73e5b2b8`;
- reconciliation cleared the pending selection and recorded the candidate as
  failed with `trial did not confirm; booted the previous known-good system`;
- all persistent-state hashes remained unchanged; and
- a further reboot selected the same confirmed fallback again.

Machine-readable evidence is in `automatic-fallback.json`,
`fallback-durable-boot.txt`, `broken-trial-2.json`, `successful-updated-boot.json`
and the update/serial logs in the fixture directory.

## Offline installation from the release image

The replacement image embeds one coherent signed Arch package transaction for
fresh installation. The build resolved 530 exact package archives from the
official repositories, retained all 530 detached signatures, and recorded a
SHA-256 digest for every archive. The manifest and all package/signature pairs
were independently counted inside the final SquashFS image.

A new 64 GiB qcow2 disk was then installed from that image with QEMU launched
using `-nic none`. Before installation, during installation, and after booting
the installed system, the guest exposed only `lo` and had zero routes. The full
installer completed without a network device, producing the 1 GiB ESP, two
12 GiB system slots, and 39 GiB data partition.

After forcibly ejecting the ISO and resetting the same VM, deployment
`20261002T025159-cde168645d0c2c51` booted Linux `7.2.8-arch1-1` from read-only
`/dev/vda2`; `/dev/vda4` supplied writable data. Automatic physical health
confirmation completed, greetd was active, no systemd units had failed, the
generation-private pacman state was mounted, and the retained data cache held
all 530 package archives and signatures. The installed-core checker in explicit
no-network mode passed its boot identity, mount, account, package, terminal,
desktop, service, and no-network assertions. Evidence is under
`out/offline-install-v6-20261001`.

### Graphical installed login

The next image replaced installed `agreety` with official Arch
`greetd-regreet` under the small Cage Wayland compositor. A separate fresh
64 GiB guest with `-nic none` installed its 535-package signed snapshot in 121
seconds. After ejecting the ISO, ReGreet and Cage owned tty1 and presented a
1920×1080 graphical login with user/session selectors and login, reboot, and
power controls. The Coda Hyprland session was available in the session selector;
tty2 remained available for console recovery. There were no failed units.

The installed-core checker now requires the ReGreet and Cage packages, the
graphical greetd configuration, and either a live ReGreet process or an
authenticated Hyprland session. The complete check passed with only loopback
networking. The framebuffer capture, machine-readable check, logs, and disk are
under `out/graphical-greeter-v7-20261001`.

### Installed graphical terminal correction

The v7 image exposed a package-boundary error during manual desktop review:
Hyprland bound `Super+Return` to Foot, but Foot was classified as a live/demo
application and was omitted from the installed-system snapshot. The package is
now part of the desktop set, and both desktop health checks and the installed
system checker require `/usr/bin/foot`.

A new v8 image carried 538 signed packages in its offline installation
transaction. A blank 64 GiB guest was booted with `-nic none`, installed from
the embedded snapshot, and rebooted from disk after forcibly ejecting the ISO.
Deployment `20261002T041334-5f4b1533d4277883` booted Linux
`7.2.8-arch1-1` from read-only `/dev/vda2`. ReGreet and Cage started, the
installed-core checker passed with only loopback networking, and Foot reported
version `1.28.0`.

The graphical path was then exercised instead of inferred from package state:
the QEMU keyboard logged the test user into Hyprland and sent `Super+Return`.
Hyprland launched `/usr/bin/foot` as that user and displayed a working Bash
prompt. Framebuffer captures of ReGreet, the desktop, and Foot plus the checker,
boot information, serial log, and disk are under
`out/terminal-foot-v8-20261002`.

That fixture was initially launched with `-nic none` to preserve the offline
installation proof. Running `coda-update` in the interactive guest therefore
made Pacman print one name-resolution failure per configured mirror. Restarting
the same disk with a VirtIO network adapter acquired `10.0.2.15` by DHCP,
installed DNS `10.0.2.3`, resolved `archlinux.org`, and received HTTP 200 from
the Arch package mirror. The updater source now collapses a resolver outage to
one actionable message before returning; this follow-up change is newer than
the v8 image.

## Source checks and final image

`scripts/check-core.sh` and `go test -race ./...` for the updater passed after the
architecture changes. Updater tests include preservation of native-library
symbolic links.

The final image is
`out/system-slots-v8-iso/codalinux-2026.10.01-x86_64.iso`, 3,452,291,072 bytes,
SHA-256 `fdf144ecf46c68654f54553bd66d875c79fd14d292e59e3081b6e0d8977a1406`.
It UEFI-booted in a fresh VM and reached the 1920x1080 Coda desktop. The
installer now lists safe whole-disk candidates by path, size and model when no
`--disk` is supplied, then separately requires the erase confirmation. Its
candidate tests exclude read-only disks, undersized disks, mounted whole disks,
and disks with a mounted or swap-backed descendant. Greetd, Hyprland and AGS
were running; `coda-update` exposed only the complete-system interface,
`coda-sandbox` was available, and vendored Astal library links were intact. The
embedded updater SHA-256 is
`6170ed8dd7efe57b7ef4e75e2a7753ea9c0c0787fde0f2d4f9f64dc0e5266c2f`,
which matched a clean `CGO_ENABLED=0 go build -trimpath` from the updater source
used to assemble that image and the binary used for the successful offline
installation above.

### Installer construction-space correction

Interactive testing exposed that the v4 installer placed its complete package
tree under the live ISO's RAM-backed `/var/tmp`. It correctly refused when that
filesystem had only 2,849 MiB free against a 6,100 MiB preflight requirement,
but this made an ordinary 8 GiB-RAM installation unusable. Fresh installation
now partitions the confirmed target first, retains authenticated downloads on
`coda-data`, and assembles directly in `coda-a`. Cleanup removes only empty
mountpoint directories after unmount attempts, so an unmount failure cannot
turn cleanup into a recursive deletion across the target filesystem.

The corrected engine was injected into a fresh v4 live VM with 8 GiB RAM and a
blank 64 GiB disk. Installation completed from current signed Arch packages in
192 seconds. The installed system then UEFI-booted Linux 7.2.8 from read-only
`/dev/vda2`; `/dev/vda4` supplied writable data, greetd was active, no systemd
units had failed, and all 530 planned archives plus signatures were present in
the retained data-partition cache. Exact archive and repository manifests were
present under `coda/update/initial-transaction`.

That v5 test still acquired packages from live repositories and is retained as
the evidence that exposed the product mismatch. The v6 image supersedes it for
fresh installation and carries the authenticated package snapshot itself.

## Remaining limits

- No physical Intel/AMD machine has passed a support matrix. GPU, Wi-Fi,
  Bluetooth, audio, suspend, firmware and watchdog behavior remain unproven.
- The ESP and data partition are shared failure domains. A/B system roots do not
  replace backup, recovery media, encryption or a Secure Boot policy.
- Coda-authored native desktop components still need a signed binary release and
  rebuild channel when Arch ABI changes.
- Persistent `/etc` overrides can outlive compatible package defaults; more
  migration/conflict policy will be needed as real updates accumulate.
- Sandboxes still need physical desktop/device coverage and persistent byte/inode
  quota policy.
- Prototype installations are deliberately not migrated.

This is a sound destructive-QEMU baseline for the chosen architecture. It is not
yet a daily-driver release claim.
