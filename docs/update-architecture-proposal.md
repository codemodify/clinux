# Core and desktop update architecture — proposal

Status: historical design proposal, now informing the replacement implementation. Consult [the updater reference](../core/update/README.md) and [architecture](../architecture.md) for the current implementation. Based on the user's requested `coda-update core` and `coda-update desktop` behavior and the [local audit](robustness-audit-2026-09-27.md). Unresolved alternatives below are proposal history, not newly accepted requirements.

Implementation is now authorized following the selected design choices. The first implementation targets fresh installations and disposable QEMU disks; existing prototype installations/data remain untouched and automatic migration is deferred. Until the mechanisms and integration tests land, the guarantees below remain target requirements rather than implemented claims.

## Product contract

- Target x86-64 Intel/AMD processors, initially with a limited physical validation set plus local QEMU.
- Users run `coda-update` instead of performing `pacman -Syu` on the running host. Coda fetches official Arch packages and constructs candidates locally; hosted Coda system images are not the selected delivery model.
- Plain `coda-update` reviews, prepares and verifies core plus the installed desktop in one coordinated operation. On a terminal-only installation it updates core only. Sandbox app updates remain separate.
- Keep two bootable Arch core partitions. Rebuild or replace the expendable inactive slot from scratch.
- Keep desktop payloads on data. Core and desktop retain independent release versions and schedules.
- Follow the accepted [layer responsibilities](layer-responsibilities.md): the installed system must be usable and configurable from Bash/tmux without a desktop. Commander and worldR integration remain on hold. The desktop is optional, and a core update must support a terminal-only boot configuration.
- Both commands automatically stage, check compatibility, run local QEMU verification and schedule a valid next boot. Users do not manage slot letters or run a separate promotion command.
- Activation is at the next user-initiated reboot for both core and desktop-only updates, as selected by the user. Do not replace the running session's files/libraries or reboot automatically.
- A successful VM boot permits a physical trial boot; successful physical health checks finalize it. The previous known-good boot configuration remains protected through the trial.
- Keep `coda-update status` as the read-only explanation of running, scheduled and fallback versions, progress, errors and reboot requirements.

## The unit selected for boot

A boot configuration identifies an exact combination:

```text
deployment ID
  core generation + partition PARTUUID
  kernel + modules + initramfs + boot-artifact identities
  desktop generation on data, or none for a terminal-only system
  compatibility record and state/configuration schema
  verification result bound to those identities
```

Core and desktop generations may advance independently. Selecting a tested combination does not require advancing both in every transaction. Coda may verify a newly assembled core against an existing desktop without rebuilding the desktop if the complete dependency and compatibility checks permit it.

"Works with the next kernel" is necessary but insufficient. Compatibility covers core userspace libraries, compositor/plugin ABI, system service interfaces, required kernel features and configuration/state schemas. This matters because the current desktop merges into the host runtime. Package-version ranges alone are not proof of compatibility.

Each boot configuration selects its own desktop generation. Do not use one mutable `desktop/current` pointer shared by both core boot entries. A desktop-only trial and fallback may reference the same core partition with different desktop generations.

## Direct Arch package acquisition

Pacman remains the package engine. Coda owns planning, isolated construction, compatibility, verification, activation and recovery. It must not implement updates by running `pacman -Syu` on the active root and checking afterward.

Resolve a coherent complete dependency graph for the proposed host combination against a fixed set of repository metadata. Record exact package versions, architectures and integrity information in an operation manifest. Download the required packages and verify official package signatures and expected integrity before retiring an old core or writing a candidate. Retain the resolved package set for retries/reconstruction; do not refresh metadata halfway through installation. If a required package disappears or a mirror cannot provide the resolved set, restart resolution coherently or use another source for the identical artifacts rather than mix versions opportunistically.

The `core` and `desktop` subcommands choose update intent; they do not authorize inconsistent partial changes to one shared runtime. Resolve their actual dependency closure together with the component being retained. A component may remain unchanged only if the resulting complete composition is supported and passes the compatibility contract. If a safe change needs both components, follow the explicit dependency policy rather than forcing independent versions.

Build into clean, isolated candidate roots with package hooks unable to modify live mounts, machine state or active ESP paths. Preserve required directories, owners and modes as well as package files. Candidate package metadata must describe the installed candidate; it must not be hidden by the old shared `/var/lib/pacman` at boot.

Coda-specific components currently built outside Arch, including AGS/Astal and hyprbars in this repository, still require a managed version/build manifest and an update or matched rebuild procedure. The Arch package transaction alone does not maintain these binaries. Require their compatibility with the candidate libraries/compositor and include them in verification. The exact delivery/build mechanism for those components remains a separate implementation decision; silently retaining arbitrary old `/usr/local` binaries is not acceptable.

## Command behavior

### Selected bare command: `coda-update`

The user selected coordinated system update as the no-subcommand behavior. Review the complete core/installed-desktop change plan, prepare and verify the selected combination as one operation, and publish only a valid boot configuration. Preserve `core` and `desktop` for targeted requests and `status` for inspection. Do not install a desktop on a terminal-only system or update sandbox applications through this command.

### Selected required-dependency policy

If `coda-update core` needs a compatible desktop update, show the combined core/desktop change plan and wait for confirmation before proceeding with that combined change. This applies only when a desktop is installed and the existing desktop cannot safely be retained. Declining preserves the boot selection that existed before the request, including any already scheduled verified configuration. Independent release timing does not permit an incompatible composition, and a terminal-only system must not gain a desktop because of this policy.

### `coda-update core`

1. Acquire the updater lock; inspect durable state and the actual running root/boot entry. Refuse a new core build while a prior core trial is unresolved or its candidate slot remains scheduled.
2. Resolve and download the exact Arch package set for the candidate, then reserve space for installation, boot artifacts, verification scratch space and retained desktop generations.
3. Locate the inactive partition by recorded parent disk identity and PARTUUID; recheck immediately before formatting/writing. Never overwrite the running core or the last known-good core during a trial.
4. Populate the inactive partition from clean inputs. Keep its package metadata private. Prepare its own kernel, modules and initramfs without touching active boot files or running account provisioning.
5. Select the pending desktop if one is already scheduled, otherwise the current desktop. If no desktop is installed/selected, build a terminal-only configuration; do not require or install a GUI. For a selected desktop, resolve a required compatible desktop dependency according to the policy below.
6. Verify the exact candidate core/desktop combination in isolated local QEMU.
7. After verification passes and artifacts are durable, publish a trial boot configuration. Report the versions and that reboot is required. Do not reboot automatically.

Repeated requests for the same already-scheduled core should report its status without formatting it again. A different core request must first resolve/cancel the earlier pending operation through the same transaction engine; it must not silently erase a referenced candidate.

### `coda-update desktop`

1. Acquire the same lock and inspect the same durable state. Resolve the core selected for the next normal Coda boot: the scheduled core, or the running confirmed core if no core change is pending.
2. Fetch/build the newest supported desktop compatible with that core, including matching Coda shell, libraries and compositor plugins. Do not silently advance the core to satisfy a desktop-only request.
3. Write a new immutable desktop generation alongside the existing generations on data. Do not modify the currently used desktop tree.
4. Check compatibility and QEMU-boot the exact selected core plus the new desktop using disposable VM state.
5. Publish the new trial boot configuration only after success. Preserve the former scheduled configuration if preparation or verification fails.
6. Activate on the next reboot in the proposed v1 workflow; leave the current graphical session untouched.

If no compatible desktop update is available, report why and leave the boot selection intact. Do not install the latest incompatible package set merely because it is newer.

### Ordering examples

Let `A/C1 + D1` be the confirmed running configuration.

| Operation | Proposed next boot | Failure behavior |
| --- | --- | --- |
| `core` builds `B/C2` | Test and schedule `B/C2 + D1`, or an authorized compatible desktop dependency | Keep `A/C1 + D1` selected if no prior update was pending |
| Then `desktop` stages `D2` | Test and schedule `B/C2 + D2` | Keep the already-verified `B/C2 + D1` pending |
| `desktop` first stages `D2` | Test and schedule `A/C1 + D2` | Keep `A/C1 + D1` |
| Then `core` builds `B/C2` | Test and schedule `B/C2 + D2` | Keep the already-verified `A/C1 + D2` pending |
| A desktop-only physical trial fails | Return to `A/C1 + D1` | No core partition swap is required |
| A physical trial with `B/C2 + D2` fails | Return to `A/C1 + D1` | Preserve both fallback components and their boot files |

Do not mutate either component while a physical trial is awaiting its health result. With only two core slots, a second core build cannot safely overwrite the protected fallback. Desktop generations referenced by running, pending or fallback configurations are never garbage-collected.

Two slots do not preserve unlimited history. Before reusing an older inactive core after the running core has been confirmed, durably retire the older core's selectable boot references and associated historical fallback record. Only then may its partition be formatted. The confirmed running configuration stays protected throughout construction and becomes the fallback for the new trial. Do not leave a boot entry pointing at a partition being rebuilt.

## One internal engine

Recommend one Go transaction engine behind both commands, with shared modules for:

- Durable operation state, locking, cancellation/recovery and logs.
- Manifest/source resolution and authentication.
- Disk identity, space checks and candidate construction.
- Desktop storage and full-runtime compatibility selection.
- QEMU lifecycle, guest health protocol, deadlines and evidence.
- Boot artifact publication, trial selection, physical health acceptance and rollback.

Suggested operation states:

```text
preparing -> verifying -> verified -> scheduled -> trial -> confirmed
                    failure -> prior boot selection retained
                                            trial failure -> fallback
```

Separate operation state from references to running, pending and fallback configurations. Both commands use the same state and lock. A concurrent caller receives an understandable "update already in progress" response/status, never races another writer.

Write and flush immutable artifacts before publishing their references. Selection spans filesystems and possibly firmware variables: a JSON rename alone is not an atomic boot transaction. Specify and fault-test the write ordering, journal, reconciliation and safe fallback for each interruption point before claiming power-loss safety. Reconcile interrupted operations on startup and before another update.

Core package databases and version-sensitive system state cannot be hidden by one shared `/var`. Preserve user identities, credentials, machine identity and writable configuration through an explicit persistent-state model. Schema migrations must remain compatible with protected rollback configurations or use isolated/restorable system state; rollback must not undo user documents.

## Verification and acceptance

The runtime verifier uses private firmware variables and a disposable virtual disk view of the candidate. Candidate inputs are closed/quiescent before copying or using a copy-on-write backing view. Never attach production data or the active system read-write; never allow the VM to modify the artifacts it is supposed to certify. Use controlled writable overlays and consistent, appropriately isolated system-state fixtures/copies.

For a desktop-only update, the tested core may be the running core. A copy-on-write VM overlay does not make an actively changing backing partition consistent. Require immutable/read-only core generations with mutable state relocated, or a supported consistent snapshot/copy procedure. The current writable-root implementation does not yet meet this prerequisite.

Checks include bootloader/kernel/initramfs consistency, root selection, required mounts, account mapping, writable configuration, console administration, recovery access and required services. A selected desktop adds desktop-generation selection, shell readiness and representative graphical application/session startup; terminal-only configurations must pass without graphics. Use environment-appropriate network checks; lack of Internet access or a disconnected laptop must not by itself prove a bad physical boot. VM fixtures may exercise virtual networking without changing production network state.

Bind the verification result to artifact identities and compatibility-sensitive configuration. A changed core, desktop, plugin, boot file or relevant schema invalidates the previous result and requires verification again. Ordinary user documents are outside this artifact certification.

If QEMU cannot run or times out, ordinary update commands leave activation unchanged and provide diagnostics. Do not expose an ordinary `--no-boot-test` success path. Installation must provision the supported verifier dependencies and preflight resources; any slow software-emulation fallback needs its own tested deadlines.

Physical boot acceptance must check Coda's required services and console usability, adding graphical usability when a desktop is selected. Reaching a generic systemd target alone is insufficient. A missing login should remain pending rather than count as an automatic desktop failure. Set explicit readiness deadlines once a login/session is attempted. Retain recovery access when the desktop is unavailable. Terminal-only boot acceptance has its own non-graphical health profile.

Specify pre-login and session health separately. Proposed policy: after confirmed core/greeter readiness, waiting for login does not consume the failure budget and does not promote the deployment. Session failure after a login attempt does consume that budget. This requires deliberate boot-counter bookkeeping/reconciliation in addition to the standard systemd hooks; test repeated reboots without login and crashes before/after greeter readiness. Do not claim stock boot counting implements this policy by itself.

Reuse systemd's [automatic boot assessment](https://systemd.io/AUTOMATIC_BOOT_ASSESSMENT/) for boot counters and health-gated acceptance where appropriate. A new boot is necessary to use fallback: hangs require a validated reset/watchdog policy on supported hardware; boot counting alone does not reset a hung machine. Scope bootloader/global ESP updates separately so a normal core transaction cannot damage the shared recovery path.

## Keep, replace, retire

| Existing component | Proposed disposition |
| --- | --- |
| `coda-update core`, `desktop`, `status` | Keep the public interface; replace orchestration with the shared engine. |
| Public `coda-slot` update workflow | Retire after installer/recovery callers migrate. Keep needed offline restoration as internal functionality using the same safety rules. |
| `--promote` and standalone `boot-test` | Remove from ordinary usage; verification and health acceptance are automatic parts of the workflow. |
| Ordinary `--slot`, `--target`, `--no-boot-test` | Remove from the product interface. Diagnostic/recovery machinery must not become an unchecked normal update path. |
| `--from-iso` | Move to installer/recovery artifact handling instead of maintaining a separate updater algorithm. |
| `coda-install-ab.sh` and first-install provisioning | Keep their purpose, isolated from update transactions. Updates must not reset accounts, machine identity, locale or passwords. |
| `coda-install-lib.sh` | Replace progressively with explicit installation/update modules; do not delete it while installer and ISO packaging still depend on it. |
| `coda-install-verify.sh` | Replace shallow checks with a reusable guest/physical health protocol; keep the verification role. |
| `qemu-install-e2e.sh` | Keep as the developer integration harness. Extract suitable QEMU/QMP/QGA lifecycle ideas into the runtime verifier; do not run the destructive installer harness on a user's disk. |

Drop the active-root clone, online reuse of the running kernel's modules, in-place desktop rsync, untracked preservation of vendored binaries, wildcard compatibility acceptance, and installer account-creation calls from updates.

Installer/post-install scripts, ISO build copying, executable permissions, core-file classification, recovery documentation and tests all need migration before removing legacy helpers.

## Decisions still open

1. **Coda-specific component delivery/build:** define how components outside Arch are versioned and rebuilt/obtained for the resolved official Arch package set. Direct Arch assembly for the OS is now selected; hosted full-system images are not an open prerequisite.

Required desktop dependencies during a core update, bare-command behavior and reboot activation are settled by the selected policies above. The remaining component build/delivery details are engineering work, not a new user-facing update policy question.

Apps use official Arch repositories and named multi-app environments under the selected [sandbox contract](sandbox-command-contract.md). Commander/worldR frontend integration is deferred. Sandbox lifecycle updates remain separate from the core/desktop update commands. Networking and exact enforcement mechanisms are implementation work constrained by the selected terminal-first responsibilities and access policies.

## Implementation sequence and acceptance

1. Settle the remaining policy choices and reconcile design documentation. Define manifests, state ownership, partition sizing/headroom and boot publication protocol.
2. Implement candidate construction and preservation of identities/configuration using disposable disk fixtures. Separate installer provisioning and eliminate old clone/module-copy paths.
3. Implement versioned desktop storage, exact combination selection and the shared transaction engine. Prove both command orderings and locking behavior.
4. Integrate runtime QEMU verification, followed by physical boot assessment/fallback and clear CLI progress/status. No manual promotion in the normal path.
5. Migrate installer/recovery/ISO callers, then remove redundant public helpers and replace their tests.
6. Gate readiness on genuine updates across different package generations, both command orderings, desktop-only rollback, incompatible payload rejection, identity/config persistence, verification failure, QEMU resource failure, disk full, concurrent updates, duplicate disk labels, unresolved trials and power interruption at each publication boundary. Preserve the previous scheduled configuration when an attempted replacement fails. Validate real graphics/network/suspend behavior on the supported hardware separately.

Existing same-ISO A/B tests remain useful regression coverage, but do not substitute for these acceptance cases.
