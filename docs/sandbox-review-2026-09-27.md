# Arch sandbox follow-up review

Scope: current `scripts/coda-sandbox`, its launch/installation wiring, prior audit fixtures, and new disposable bubblewrap probes. No application packages, actual user credentials or real sandbox environments were modified. This follow-up did not perform a new full Arch app installation in QEMU.

**Assessment:** useful prototype for trusted multi-package Arch environments; not yet a robust ordinary-application isolation and management system. Official Arch sourcing and upstream bubblewrap can remain. The surrounding permission and lifecycle policy needs substantial work.

## Confirmed boundaries and failures

| Finding | Evidence | Implication |
| --- | --- | --- |
| Whole home directory is writable by default | `coda-sandbox`, lines 433–438; prior actual bubblewrap fixture in `out/audit-layers-20260927` | An app can reach user files and other sandbox trees under home |
| `--no-home` still grants writable runtime-directory access | Lines 450–451; prior and new fixture writes succeeded | Session/control sockets and runtime state are not isolated by this option |
| Running apps can write the shared sandbox package-verification directory | Keyring at `${cache}/gnupg-host`, lines 231–242; whole cache writable at line 418; new fixture write succeeded with `--no-home` | Future sandbox installation trust material is exposed to apps. This is the copied sandbox keyring, not proof that host `/etc/pacman.d/gnupg` was modified |
| Installed root is writable by app processes | Line 412; new fixture created a file under its own `/usr/local` | App code can mutate its installed environment; no immutable installed generation boundary |
| Host network/IPC remain shared | No network/IPC unshare in lines 406–420; fixture reached a dedicated host-loopback listener | Network access, including local host services, is broad rather than a per-app permission |
| Environment variables are inherited | No environment-clearing policy; a fixture-only token reached the process | Host environment values need a deliberate allowlist; no real secret was inspected |
| Failed bootstrap can be reported as successful | Lines 302–303 and conditional caller at 319; prior pacman stub exit 42 became create exit 0 | A broken environment can be registered as ready |
| Default desktop app launches bypass the sandbox | `desktop/ags/Launcher.tsx`, line 25, plus direct compositor bindings | Having `coda-sandbox` installed does not enforce sandboxed app launches |

The verification-directory fixture wrote a marker in a dummy `gnupg-host` directory. It demonstrates writable exposure of that mounted directory; no forged package, key import, signature bypass, session-bus escape or host privilege escalation was attempted.

Upstream [bubblewrap explicitly assigns security policy to its caller](https://github.com/containers/bubblewrap/blob/main/README.md#sandbox-security). Coda must specify the allowed mounts, sockets, devices, namespaces and environment rather than equating a separate root directory with confinement.

## Lifecycle gaps from source review

- **No environment upgrade operation.** Bootstrap synchronizes metadata with `-Sy`; subsequent install uses `-S`. There is no managed coherent security-update/rollback lifecycle for an existing environment. Stale metadata and incompatible partial operations need explicit handling.
- **No lifecycle lock or atomic publication.** Metadata is written before bootstrap; clone copies an environment directly; installation, execution, clone and destruction can overlap. Pacman's own database lock does not coordinate those other operations.
- **Application data can be removed with the root.** `destroy` deletes the whole environment without prompting or a separate persistent-data policy. Users are told to arrange their own binds. Everyday uninstall should preserve data unless its deletion is explicitly requested.
- **Broad package support remains unproven.** Only one UID is mapped during installation; packages requiring additional system identities and service setup need realistic tests. Current guest smoke testing can label failed creation as skipped rather than a release failure.
- **Argument forwarding is fragile.** The global parser consumes app flags such as `--help` unless callers insert `--` before the program arguments.
- **App management is currently desktop-owned.** The file classifier puts `coda-sandbox` in the desktop payload, contrary to the new terminal-first requirement.

## Proposed corrections

1. Separate trusted development environments from the selected ordinary-app permission boundary. A multi-package environment is one trust domain; it does not isolate its member applications from each other.
2. Place app-management functionality in the non-graphical system baseline. Route both terminal and future graphical launches through the selected policy.
3. Keep installation/download/key verification state outside app-visible mounts. Resolve a coherent exact package set and explicitly propagate every installation error.
4. Build/update in temporary roots; validate and publish completed generations atomically under per-environment lifecycle locks. Keep a previous usable generation for recovery.
5. Use read-only software roots for normal app execution and private writable app data. Grant project folders and other user files deliberately. Separate uninstall from data deletion.
6. Define explicit network/device permissions, filtered IPC and a clean environment. Expose only required session endpoints. Add portals when the graphical integration is implemented; terminal permissions must work before then.
7. Test actual representative Arch applications and services, package ownership/hooks, updates, interrupted creation, data-preserving removal, concurrent operations and denied access. Treat required failures as failures, not skips.

## Local evidence

- [New probe source](../out/audit-sandbox-followup-20260927/probe.py) and [results](../out/audit-sandbox-followup-20260927/results.json): real `coda-sandbox` and bubblewrap, disposable roots/cache/runtime directory, copied Bash/runtime dependencies, no package installation. All five exposure probes observed the described access with exit 0.
- [Prior fixture output](../out/audit-layers-20260927/reproduction-output.txt): full-home/runtime writes and false success after failed bootstrap.
- [Original audit](robustness-audit-2026-09-27.md): installed-system QEMU results, desktop dependency gaps and additional state/update findings.

The `out/` evidence directories are ignored by git. Findings are a combination of reproduced access/failure behavior and identified missing lifecycle controls; this is not an exhaustive sandbox escape assessment.
