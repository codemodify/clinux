# App isolation technology review

Research completed during the 2026-09-27 planning discussion. This is a recommendation, not an accepted technology migration. No sandbox implementation or host security policy was changed. The user's constraints are official Arch app packages, terminal-first management, low overhead, and no per-app virtual machines. The previously selected temporary QEMU verification of core updates is a separate use case.

Subsequent decision: the user selected named sandboxes that may contain multiple applications, with the interface in the [command contract](sandbox-command-contract.md). This supersedes the review's original one-ordinary-app-per-sandbox recommendation. Runtime selection remains open.

## Recommendation

Prototype and validate **bubblewrap as the ordinary-app isolation foundation**, with a new permission and lifecycle design. The existing wrapper is too permissive; the evidence does not justify rejecting upstream bubblewrap. Use private writable app data, read-only installed software, restricted namespaces, a tested seccomp policy, filtered session communication, and resource limits. Treat these as a single tested contract, not independent checkboxes.

AppArmor is a complementary enforcement layer, particularly worth evaluating for privileged Coda services and supported app profiles. Landlock is another useful supplement to evaluate for launch-time restrictions derived from granted paths. Applied restrictions cannot simply be widened later; newly granted files need broker/descriptor integration or a relaunch policy. Do not start by maintaining AppArmor, SELinux and Landlock policies simultaneously. None replaces app identity, safe installation or permission design.

The strongest ready-made desktop alternative among the options reviewed is **Flatpak**. It reduces Coda's integration and lifecycle work, but uses its own app/runtime delivery model. It is not a transparent launcher for arbitrary pacman roots. Keeping direct Arch app packaging is reasonable, but commits Coda to maintaining substantial app-platform functionality. Reconsider Flatpak if that tradeoff becomes unacceptable; do not silently change the selected package source.

## The technologies solve different problems

[FreeBSD jails](https://docs.freebsd.org/en/books/handbook/jails/) isolate environments while sharing the host kernel. Linux namespaces and containers occupy a similar category, although their details differ. [bhyve](https://docs.freebsd.org/en/books/handbook/virtualization/#virtualization-host-bhyve) is a virtual-machine hypervisor. AppArmor instead enforces rules on what processes may access; it can complement a container.

| Technology | What it provides | Fit for Coda |
| --- | --- | --- |
| [Bubblewrap](https://github.com/containers/bubblewrap/blob/main/README.md) | Small unprivileged namespace/mount launcher; caller defines policy | Leading ordinary-app foundation under the direct-Arch constraint. Coda must supply app management and desktop integration. Current upstream requires user namespaces; historical setuid mode was removed. |
| [AppArmor](https://www.apparmor.net/man/4.0/apparmor.d/) | Administrator-managed mandatory access profiles | Useful extra protection. Enable the LSM, load enforcing profiles and verify attachment. Installing the package or using complain mode does not establish confinement. |
| [SELinux](https://wiki.archlinux.org/title/SELinux) | Mandatory access control with labels and policy domains | Capable, but not the preferred initial Arch integration: userspace/policy provisioning and label maintenance add work, including unofficial packaging. No claim that it is intrinsically weaker than AppArmor. |
| [Landlock](https://docs.kernel.org/userspace-api/landlock.html) | Unprivileged restrictions inherited by child processes | Promising supplement for launch-time restrictions derived from granted paths. Probe the actual kernel ABI and available rights; it is not a complete desktop permission system. |
| [Firejail](https://github.com/netblue30/firejail/blob/master/src/man/firejail.1.in) | Application profiles plus namespace, syscall and other restrictions | Serious alternative with existing policy work to reuse. Its usual setuid architecture and custom-root/profile behavior need evaluation. It also supports alternate roots; the earlier blanket dismissal was inaccurate. |
| [Flatpak](https://docs.flatpak.org/en/latest/basic-concepts.html) | Desktop app/runtime distribution, updates and sandbox integration | Preferred ready-made desktop platform if the delivery constraint changes. Packaging Arch payloads into its model would still require maintained runtimes/apps. |
| [Rootless Podman](https://docs.podman.io/en/stable/) | OCI container lifecycle and images, without a root daemon | Useful for services, CLI workloads and development environments. On Linux it is daemonless and requires no VM. GUI integration is possible but does not supply Coda's desktop permission contract. |
| [LXC](https://linuxcontainers.org/lxc/introduction/), [Incus](https://linuxcontainers.org/incus/docs/main/explanation/security/), [systemd-nspawn](https://github.com/systemd/systemd/blob/main/man/systemd-nspawn.xml) | Shared-kernel system/container environments | Better candidates for whole service or development environments than the default launcher for each desktop app. Rootless/privileged modes and configuration materially affect the boundary. |
| [Distrobox](https://distrobox.it/#security-implications) | Convenient host-integrated development environments | Appropriate for trusted development use. Its stated purpose is not security isolation; broad host integration conflicts with ordinary untrusted-app defaults. |
| [gVisor](https://gvisor.dev/docs/) | A userspace application kernel mediating system calls | Interesting for selected server workloads without a conventional VM. Compatibility and overhead tradeoffs make it a poor first default for general desktop/GPU apps. |

These judgments reflect architecture and maintenance fit, not a performance benchmark or comparative security certification. Tool branding alone does not determine the strength of a configured sandbox.

## What is wrong with the current implementation

The [sandbox audit](sandbox-review-2026-09-27.md) distinguishes reproduced behavior from source-only findings. Real bubblewrap probes with disposable fixtures confirmed writable exposure of the app root, runtime directory and shared sandbox package-verification directory, inherited environment values, and access to a fixture host-loopback service. Prior probes confirmed whole-home exposure and successful registration after a failed bootstrap. The graphical launcher also bypasses `coda-sandbox` in source.

The package-verification probe modified a dummy marker, not real keys. It did not demonstrate signature forgery or host privilege escalation. Nonetheless, app access to installation trust material is an unacceptable boundary for the proposed product.

Changing launchers while preserving these mounts and permissions would preserve the central problems. Bubblewrap's own documentation assigns the sandbox's policy to its caller.

## Proposed app contract

The following is a proposal, not a claim about current behavior:

1. **One named sandbox per trust domain (subsequently selected by the user).** A sandbox may contain multiple apps, helper processes and dependencies. Member apps share the environment's trust boundary; separate sandboxes provide separate environments. The earlier recommendation to default to one ordinary app per sandbox was superseded.
2. **Read-only software; private writable state.** Keep user documents and app data outside disposable software generations. Updating or uninstalling software must not implicitly delete data. Software rollback also needs a policy for data formats changed by newer app versions.
3. **Explicit host access.** Default to no whole-home, package cache/keyring, host runtime-directory or unrestricted session-bus mount. Grant individual files/folders and specific communication endpoints. Clear inherited environment values and close unintended file descriptors. Distinguish Internet access from access to host-local services and LAN devices.
4. **Kernel-facing restrictions.** Combine namespace separation and capability restrictions with a versioned [seccomp policy](https://docs.kernel.org/userspace-api/seccomp_filter.html). Seccomp reduces accessible system calls; it does not enforce pathname permissions. Verify browser self-sandbox compatibility instead of disabling it to make the outer sandbox work.
5. **Resource control.** Use [cgroup v2](https://docs.kernel.org/admin-guide/cgroup-v2.html) through the system's service manager for process counts and memory/CPU controls. Validate delegation and make background-process lifetime explicit. This reduces resource exhaustion; it does not guarantee immunity to denial of service. Storage growth needs its own limits/cleanup policy.
6. **Separate installation authority.** Download, verify and assemble a coherent Arch package set in an isolated build context. Package scripts must not inherit access to host credentials/home or host services. Running apps cannot alter trusted metadata or other generations. Publish only complete validated generations, with locking and recoverable failure handling.
7. **Enforced launch paths.** Terminal commands, desktop entries and background launches must use the same app identity and permission record. The host administration terminal is a trusted system interface with authorization, not an ordinary app granted blanket host privileges. The scope is confinement of managed app processes, not protection against the machine owner intentionally running host code.

If a mandatory protection is unavailable, restricted launch should fail with a useful explanation rather than silently offer a weaker sandbox under the same label. Supplementary features must be identified as such.

## Desktop integration is the largest compatibility obligation

Prefer Wayland integration. Shared X11 access weakens isolation between graphical clients. GPU access, audio playback/recording, camera, printing and screen capture need deliberate policies; one broad device or audio-socket grant can convey more authority than its friendly name suggests. [Flatpak's permission guidance](https://docs.flatpak.org/en/latest/sandbox-permissions.html) documents several of these tradeoffs.

Reuse [xdg-dbus-proxy](https://github.com/flatpak/xdg-dbus-proxy) for filtered D-Bus communication and evaluate [xdg-desktop-portal](https://github.com/flatpak/xdg-desktop-portal) for user-mediated file/device operations. A custom bubblewrap command does not automatically receive Flatpak's portal integration. Coda needs trustworthy app identity, instance metadata and compatible backend behavior; an app-supplied environment variable is not sufficient. Upstream's [Flatpak identity implementation](https://github.com/flatpak/xdg-desktop-portal/blob/main/shared/xdp-app-info-flatpak.c) illustrates this integration work.

Commander/worldR implementation remains on hold. Initial experiments can use CLI permissions and the existing graphical prototype without selecting the final desktop architecture.

## Resource use and limits

Shared-kernel isolation avoids a guest kernel and VM RAM allocation per app. Processes, libraries, networking helpers and brokers still consume resources. No numerical overhead estimate is justified by this review.

Disk duplication may be the more immediate cost of one complete Arch root per app. Begin with correct isolation and measure it. Shared immutable dependency generations or safe deduplication may reduce duplication later; never solve it by sharing mutable app roots or writable installation trust state. Each retained runtime generation also needs security-update and retirement rules.

A shared kernel remains a common failure boundary. Namespaces, syscall filtering and mandatory policy reduce exposure but do not provide the separate-kernel boundary of a VM. Avoiding per-app VMs is reasonable for the stated desktop target, with that explicit tradeoff.

## Evidence and next evaluation

The [local host capability capture](../out/audit-isolation-tech-20260927/host-capabilities.json) shows namespace/seccomp/cgroup support and active Landlock. AppArmor and SELinux were not active. This describes the development host, not the installed Coda image, and does not demonstrate a correctly applied app policy. No security policy was installed or enabled for this review.

Before committing to the redesigned launcher, use a bounded comparison: a CLI app, a GUI app opening a user-selected file, a browser retaining its own sandbox, and a background service. Test bubblewrap against a rootless Podman baseline; consider Firejail where its profiles could reduce work. Verify permitted operations and denial of unrelated files, other-app state, host control sockets, credentials, trust material and processes. Cover interrupted installs/updates, concurrency, persistent data, resource limits, graphics/audio and explicit network policy.

Start with a small supported app set. Do not promise that every Arch package is a safe ordinary desktop app: drivers, host configuration tools and privileged services have different requirements. No new QEMU test, full Arch app installation or performance comparison was performed during this technology research; earlier QEMU findings remain in the [distro audit](robustness-audit-2026-09-27.md).
