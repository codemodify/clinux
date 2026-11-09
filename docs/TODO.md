# Remaining implementation and validation work

This list covers the replacement fresh-install design. Historical prototype
findings remain in the dated audits; they are not the status of the generation
updater or the `sandboxes-v2` implementation.

## Release engineering

- Define and operate a signed Coda release channel for the updater, sandbox
  controller and native desktop components. The current updater retains the
  explicitly installed helpers and fails verification on incompatibility.
- Add a managed native-component rebuild provider for desktop ABI changes, then
  exercise coordinated core/desktop updates end to end.
- Add bounded package-cache and operation-log retention policy. Core operation
  cleanup is implemented, but capacity checks cannot reserve space against an
  unrelated concurrent writer.
- Define Arch keyring-expiry and archive/repository outage recovery procedures.
- Publish recovery-media instructions and a backup/restore procedure for the
  data partition, which remains a shared failure domain for both core slots.

## Sandbox boundary

- Add persistent per-sandbox byte and inode quotas. Current resource controls
  cover processes at runtime, while free-space checks only protect package
  transaction preconditions.
- Reconcile or safely clean abandoned `.work` candidates after power loss.
- Test a broader GUI/browser/device matrix and add a desktop portal identity
  policy before presenting host integration as generally supported.
- Decide whether applications that require conventional writable `/etc` or
  `/var/lib` layouts receive app-specific adapters or a different container
  profile.

## Hardware and product surface

- Select a small x86-64 UEFI hardware matrix and test installation, Ethernet,
  Wi-Fi, Bluetooth, audio, suspend/resume, firmware updates, GPU sessions,
  watchdog behavior and repeated failed trials on every supported model.
- Validate recovery when UEFI variables are unavailable or reset, and document
  firmware-specific boot-menu recovery.
- Finish the optional desktop path and its physical GPU tests. Hyprland/AGS is
  still the authored prototype; worldR and Commander remain deliberately
  deferred.
- Decide and implement Secure Boot and full-disk/data encryption policy before
  calling the system suitable for general daily use.
- Add accessibility coverage and an optional printing profile if these are part
  of the supported first release.

## Compatibility and migration

- Fresh installations are the current target. If migration becomes a product
  requirement, design and test an explicit backup/restore migration from the
  retired prototype stores; do not silently adopt them.
- Keep direct host `pacman` mutation refused and test that policy in release
  images. Sandbox package management remains independent of system updates.
