# Coda generation updater

`coda-update` is the installed Go transaction engine. Run it with root privileges;
the source-tree script is only a launcher. It fetches official Arch packages and
builds on the installed machine. It never upgrades the running root with pacman.

Commands are `coda-update` and `coda-update status`. The update builds one complete
system slot. `--yes` accepts the displayed change plan
for automation; it never bypasses compatibility, local QEMU or physical health.
Activation waits for a user-initiated reboot. Manual slot writes and promotion
are retired. Legacy mutable installations are refused.

Fresh installation uses an explicit disk, explicit erase confirmation and a
user-supplied password. Root login remains locked. Use a disk of at least 34 GiB;
the layout has a 1 GiB ESP, two 12 GiB complete-system slots and the remaining
data space. Every installed system includes the terminal and Coda desktop.

Construction and local verification also require free data space and inodes;
34 GiB is an installation floor, not a guarantee of space for every future
transaction. Use 64 GiB or larger for the current disposable test workflow.
The engine checks storage before construction, slot replacement and publication;
these checks do not reserve capacity against concurrent writers.

## State and identity

- Core partitions are immutable after construction. `/usr/lib/coda/core-id` is
  deployment-owned identity, independent of persistent machine settings.
- `/coda/data/coda/update` stores schema-versioned installation identity,
  deployment manifests, the transaction journal and boot selections.
- `/coda/data/state/etc-overrides` contains writable machine overrides above each
  selected system's package defaults. Initial seeding copies accounts,
  credentials and deliberate machine settings, not an old fstab or os-release.
- `/coda/data/state/cores/<state-generation>/var` is private version-sensitive
  state, including pacman's database; the `cores` directory name is historical.
- Shared state explicitly includes `/home`, `/srv`, iwd credentials, Bluetooth pairings,
  rfkill settings and logs. They are not rolled back with a software generation.
- A boot entry selects one complete system and its state generation. The initramfs
  mounts persistent state before starting PID 1.

Exact repository metadata and authenticated package archives are retained for a
transaction. The installed package cache is on data, root-owned and not exposed
writable to sandbox applications. Fresh installation always constructs on the
confirmed target disk, copies its signed package transaction from the ISO, and
places that cache on the target disk's data partition without network access.
`CODA_PACKAGE_CACHE` can select an absolute cache path for disposable update
integration fixtures.

## Verification

The runtime verifier requires local KVM and OVMF. It creates a sparse UEFI fixture
from an exact byte copy of the immutable candidate and isolated state copies. Copied production PARTUUIDs
are never registered as host loop partitions. QEMU runs as the dedicated verifier
account inside private namespaces, with only fixture images, virtual networking
and `/dev/kvm`. Production data is never attached to the guest writable.

Checks include root/kernel/package identity, console administration, required
services, an isolated graphical login, AGS/GJS and a responsive compositor. Physical boot assessment confirms
a deployment automatically or selects its protected fallback. Boot journal and
interruption tests live next to the engine; systemd timer and watchdog assets
support bounded trial assessment.

If an Arch ABI changes underneath a bundled native Coda component, linker checks
or QEMU verification must reject the update. Neither check establishes support
for untested physical hardware.

Coda-authored helper and native desktop delivery remains limited: builds retain
the explicitly installed Coda helpers, while the candidate updater is copied from
the executable conducting the transaction. There is no signed Coda helper release
download/build channel yet. A helper ABI incompatibility must fail verification;
it does not authorize silently substituting an untracked binary. Matching native
desktop rebuilds are likewise a remaining release-engineering requirement.

Run `go test -race ./...` here and `scripts/check-core.sh` at the repository root.
The root QEMU harness records integration evidence separately; passing unit tests
alone does not establish that an install/update/rollback sequence has passed.
