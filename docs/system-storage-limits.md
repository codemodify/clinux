# Persistent storage limits

Status: residual robustness gap and proposed hardening. This document does not
describe implemented quotas or completed disk-exhaustion tests.

## Current boundary

Core slots are separate from persistent data, but home, sandbox stores, desktop
generations, shared machine state, package caches and update work share the data
filesystem. Sandbox launches have CPU, memory and process limits, and their
supervised background logs are bounded. They do not yet have persistent byte or
inode quotas. A confined program can fill its private home/cache, or a writable
external folder it was explicitly granted. Many small files can exhaust inodes
before free bytes run out. Read-only app software does not prevent either case.

A full data filesystem can prevent settings, logs, update journals and normal
applications from writing. Separate core slots protect their stored files, but
do not guarantee a usable system when required persistent state is unavailable.
Writable grants on another filesystem can exhaust that filesystem instead.

## Recommended first implementation

Use ext4 project quotas on fresh data filesystems, retaining ordinary directory
storage. Enable the `project` and `quota` filesystem features and initialize
project quotas at formatting. A narrow privileged allocator should assign a
project ID to each sandbox root before any content is created, enable project
inheritance, and set both byte and inode hard limits. These mechanisms are
provided by [mke2fs](https://man.archlinux.org/man/mke2fs.8.en),
[chattr](https://man.archlinux.org/man/chattr.1.en) and
[setquota](https://man.archlinux.org/man/setquota.8.en).

Include private data/cache/logs and candidate, current and retained software
generations in capacity accounting. Updates and clones need temporary room in
addition to their final installed size. Shared package caches need a separate
bounded policy. Never delete user data automatically to make an update fit.

Project quotas do not provide nested pool budgets. The allocator must bound the
sum of assigned limits, leaving capacity for core update work and shared state.
Ordinary home writes and writable external grants need their own budget too;
charging only sandbox-private directories cannot preserve system-wide space.
Grant writes are charged to the destination file's project, not automatically
to the originating sandbox. Capacity increases should be explicit and should
report how much update/recovery headroom remains.

The [kernel's attribute permission checks](https://github.com/torvalds/linux/blob/master/fs/file_attr.c)
reject changes to project IDs and project inheritance from noninitial user
namespaces. That fits confinement of apps running in the sandbox user namespace.
It does not make the project policy tamper-proof against a trusted owner acting
outside the sandbox in the initial user namespace. Verify the actual shipped
kernel and runtime path before treating this as an enforced boundary.

Per-sandbox ext4 loop images are an alternative, but require privileged mount,
unmount, filesystem recovery and resize management. A sparse image's maximum
size is not a reservation of physical space. Project quotas better match the
current directory-based implementation; this is an engineering recommendation,
not a measured performance comparison.

Ext4 also supports superuser-reserved blocks, with a default percentage
documented by [mke2fs](https://man.archlinux.org/man/mke2fs.8.en). This can help
root-owned recovery services after unprivileged writes fill ordinary space.
It does not reserve inodes or prevent privileged package operations consuming
the reserve, and is insufficient as the complete storage policy.

## Update failure requirements

The updater now checks free bytes and inodes before acquisition, construction
and verifier fixture creation, and checks boot-file capacity before retiring a
slot. These are early rejection checks, not reservations. Retained generations,
package archives, extracted candidates, isolated state copies and verifier
temporary writes all consume capacity. A snapshot of free space cannot prevent
concurrent consumers; only enforced budgets or reservations provide that protection.

Every write must still handle `ENOSPC` and `EDQUOT`. A rejected update must leave
the confirmed deployment and its boot assets intact, preserve any earlier
pending desktop selection, and avoid publishing a candidate with incomplete
files or metadata. Reconciliation and fallback must remain possible when the
data partition cannot accept writes. Cleanup must target owned temporary
artifacts only. Exhaustion fault evidence remains required;
the minimum installation disk size is not an update-capacity guarantee.

## Required disposable-QEMU evidence

- Byte exhaustion and inode exhaustion independently return quota errors while
  unrelated sandbox and system writes retain their allocated capacity.
- Limits survive remount/reboot; app processes cannot clear project inheritance
  or reassign project IDs through either ioctl or newer attribute syscalls.
- Clone and candidate-generation peak usage stays within the intended budget;
  concurrent sandbox creation cannot overallocate the shared pool.
- Writable external grants are charged and bounded at their destination, with
  their behavior clearly distinguished from private sandbox storage.
- Force exhaustion during acquisition, candidate copying, verifier execution,
  journal publication and trial confirmation. Check retained boot selections,
  cleanup, fallback and recovery after reboot, including unwritable data.

Until implementation and those tests exist, persistent disk/inode exhaustion
remains an explicit limit of the [sandbox](sandbox.md) and
[generation updater](../core/update/README.md).
