# CodaLinux robustness audit — 2026-09-27

**Assessment: the partitioned prototype works, but the core update lifecycle is not reliable enough for daily use.** The requested QEMU verification stage is absent. The unmodified online updater failed in a local VM. The existing offline A/B test exercises substantially less than the intended product.

Scope: source at `35ddf59d3e2c77cbe6f15b7fec13a2c77f153050`, existing host checks, local QEMU/KVM/OVMF integration tests, and targeted failure probes. This audit adds documentation and ignored test artifacts; it does not change the implementation.

**Your vision compared with the implementation**

| Requirement | Assessment |
| --- | --- |
| Arch-based core in its own partition | Implemented. There are two ext4 core partitions and a separate EFI partition. Core packages are selected from official Arch repositories. |
| Active core plus inactive update target | Implemented for the normal A/B path, with useful running-root write guards. Pending trial boots and duplicate disk labels are not handled safely. |
| Wipe inactive core and rebuild from current Arch packages | Formatting exists, but the online code attempts to clone the running core first. The unmodified update fails. The clean-bootstrap helper path also has serious defects. |
| Boot candidate in QEMU before selecting it for the next real boot | Missing. Product `boot-test` only sets a firmware one-shot boot. QEMU scripts are developer tests; the updater does not invoke them. |
| Select a successfully verified update automatically | Missing. Current workflow requires a real reboot followed by manual `--promote`, without a substantive health gate. |
| Desktop and applications on data | Largely implemented physically. Desktop files are merged over the core at boot. Update compatibility and rollback isolation are incomplete. |
| Applications sandboxed | Partial tool support only. Named Arch environments exist, but ordinary desktop apps are launched directly. The optional sandbox grants broad access to user files and session sockets. |

**What was tested**

The fresh-install test used a new 32 GiB qcow2 disk, 8 GiB RAM, four vCPUs, KVM and OVMF with the local `codalinux-2026.09.17-x86_64.iso`. A separate online-update test used a disposable qcow2 overlay over the previous installed test image and copied firmware variables. Existing images were not modified. The installed updater and shared library hashes matched the audited source.

ISO SHA-256: `d863244dc90de89f4774d387ff469b60f4016919195f99f27a8ea6c4f3eb8f30`.

| Test | Result and significance |
| --- | --- |
| Fresh install; ESP + A + B + data; boot A | Passed. Hyprland runs from the data payload. |
| ISO-based update to B, one-shot B, wrong-slot promotion refusal, promote B and reboot B | Passed all eight stages (`RESULT: GREEN`). This uses the same ISO payload, not a new Arch package generation. |
| Unmodified `coda-update core` from installed B, with working Arch mirror access | Failed after formatting A. Clone mount failed, then package database download failed with permission denied. |
| Reboot after that failed online update | Passed: B remained the default and booted with Hyprland. Update mounts were cleaned up. |
| Remove desktop payload and reboot; restore it and reboot | Core and QEMU guest agent remained reachable; the home canary survived. SSH was failed and tty1 getty inactive during the missing-desktop boot. Restoring the payload restored Hyprland. |
| Intentionally unbootable A selected for one-shot, then external reset | A reached initramfs rescue because the requested init executable did not exist; no QEMU guest agent responded during the observation window. After external reset, B booted, remained the default, and the home canary was intact. |
| Deeper health inspection after the green e2e run | Failed: system state was degraded, SSH key generation failed, writes to `/etc` returned EROFS, and no AGS/GJS process was running. |
| Diagnostic fresh bootstrap after bypassing the broken clone and restoring root directory mode | Package installation succeeded, but candidate A was not a working updated Coda system. Details below. This was a diagnostic workaround, not a successful product update. |
| Existing host checks | Passed: layout (7 tests), split (9 tests), update, slot, installer library, installer post-processing, desktop mount, desktop sync and package policy. |
| Targeted safe probes | Reproduced ignored clone mount failure, unsafe pending-trial selection, password resets, package-file/database mismatch, read-only configuration, permissive sandbox access, and false sandbox creation success. |

The e2e script says “no NIC” but omits `-nic none`; do not treat its output as proof that networking was disabled. The install/update payload in this test came from the ISO. The separate online test explicitly used a user-mode network interface and confirmed HTTPS access to an official Arch mirror.

**Issues to address, in priority order**

1. **Release blocker: the actual Arch update command fails.**

   [`coda-update`](../scripts/coda-update), lines 273–281, formats the target and calls `coda_clone_running_slot`. That helper attempts a second, read-only mount of the active read-write ext4 filesystem. The VM rejected it. Bash conditional execution suppresses the expected `set -e` behavior, so rsync proceeds from the empty temporary directory and copies its mode `0700` onto the target root. Pacman's `alpm` download user cannot traverse it; database synchronization fails.

   The observed error was `could not open file .../core.db.part: Permission denied`. The helper incorrectly returns success. See [`coda-install-lib.sh`](../scripts/coda-install-lib.sh), lines 1695–1725, and `out/audit-online-20260927/failure-diagnostics.txt`.

   **Required change:** implement a genuinely clean bootstrap into the inactive filesystem, explicitly check every critical command, and preserve only deliberately selected machine state. Fixing just the mount is insufficient: cloning package files while excluding `/var/lib/pacman` produces unowned-file conflicts. A safe real-pacman fixture reproduced that second, currently latent failure.

2. **Release blocker: boot artifact creation can discard the new kernel.**

   In the diagnostic fresh bootstrap, Arch installed `linux 7.2.7.arch1-1` and `systemd 262-1`. `coda_install_boot_files` then invoked an offline-copy helper that deleted the candidate module tree and replaced it with the running system's `7.2.6-arch2-1` tree. Candidate A actually booted kernel 7.2.6. Its own package database said 7.2.7.

   Sources: [`coda-install-lib.sh`](../scripts/coda-install-lib.sh), lines 510–543, 576–583 and 1005–1025. Evidence: `out/audit-online-20260927/diagnostic-candidate-build.txt` and `diagnostic-candidate-boot.txt`.

   There is a separate latent ESP hazard if cloning is retained: the copied mkinitcpio preset still references the old slot while package hooks have access to the shared writable ESP. The new preset is written only after the package transaction. This was established by source review, not triggered in a VM.

   **Required change:** online boot artifacts must come exclusively from the candidate package generation. Build them in isolated staging; validate kernel, modules and initramfs agreement; publish only candidate-slot paths. Never allow build hooks to modify the active slot's boot files.

3. **Release blocker: the requested verification and activation lifecycle is missing.**

   [`coda-update`](../scripts/coda-update), line 298, calls `coda_boot_test_slot`; [`coda-install-lib.sh`](../scripts/coda-install-lib.sh), lines 1809–1833, calls `bootctl set-oneshot`. It does not start QEMU or wait for health checks. ESP readiness checks only require files to exist. Manual promotion does not require a recorded successful verification.

   **Required change:** model explicit states such as building, built, verifying, verified, selected-for-next-boot, and healthy-on-hardware. Boot an isolated snapshot of the candidate with staged boot artifacts and an isolated view of data. Verify mounts, services, package/kernel consistency, identities, network and the paired desktop. Failed or timed-out verification must leave the previous default untouched. Bind the verification result to a manifest/hash so subsequent writes invalidate it.

   A QEMU pass cannot establish that every physical GPU, storage controller or firmware combination will work. Keep a health-checked first hardware boot and fallback as well. systemd supplies [boot counting and boot assessment](https://systemd.io/AUTOMATIC_BOOT_ASSESSMENT/) that can support that second stage.

4. **Release blocker: a pending trial can erase the fallback, and disk identity is ambiguous.**

   With running slot B and default A, the next update chooses A. `coda_refuse_live_default_slot` skips protection whenever a running slot is detected. Safe probes of the real guard functions accepted this state. See [`coda-install-lib.sh`](../scripts/coda-install-lib.sh), lines 1355–1365 and 1392–1412.

   Partition resolution also uses global `/dev/disk/by-partlabel/coda-*` links rather than partitions scoped to the selected `--disk`. With two Coda disks attached, destructive operations can select a matching partition on the wrong disk. This is a source-confirmed selection defect; a destructive multi-disk test was not performed. See the same library, lines 197–218, and [`coda-install-ab.sh`](../scripts/coda-install-ab.sh), lines 129–138.

   **Required change:** reject another update while a trial is unresolved; always preserve the last verified bootable generation. Resolve and verify parent disk plus PARTUUID for every partition. Add an update lock and recheck identity immediately before destructive writes.

5. **Release blocker: machine identity and configuration are not preserved correctly.**

   Updates call installer account creation. The helper unconditionally sets the configured installation user (default `user`) and root passwords to `1` unless installation environment variables override them. With a custom original username, it may create a new default account instead of preserving that login. It also resets locale/timezone/keymap and clears machine-id. The diagnostic fresh root assigned `user` UID 1000 while persistent `/home/user` belonged to UID 1001 with mode 0700; the new user could not read the old home. No networkd configuration was present, and the VM NIC had no address.

   Sources: [`coda-install-lib.sh`](../scripts/coda-install-lib.sh), lines 852–859, 913–924, 1072–1089 and 1728–1745; [`coda-update`](../scripts/coda-update), lines 281–285. Password resets were reproduced with a command spy; UID/home/network failures were observed in the diagnostic VM.

   **Required change:** separate first-install provisioning from updates. Preserve stable UID/GID mappings, password hashes, machine-id, SSH identity, hostname, networking, regional settings and user configuration through an explicit persistent-state model. Installed defaults also enable root/password SSH; development credentials must not become normal installed-system credentials.

6. **Release blocker: `/etc` becomes read-only while services and settings need to write there.**

   [`coda-desktop-mount`](../scripts/coda-desktop-mount), lines 95–118, merges `/etc` using default confext behavior or a lower-only overlay. Both are read-only. The installed VM failed SSH host-key generation with `Read-only file system`, leaving `sshd` failed even though the desktop boot check accepted the machine.

   System-config writes locale, keyboard, network and other settings directly under `/etc`. An isolated mount test reproduced EROFS with the exact fallback options. The read-only default is documented in [systemd's manual source](https://raw.githubusercontent.com/systemd/systemd/main/man/systemd-sysext.xml).

   Removing the desktop allowed the core and QEMU guest agent to boot, but SSH still failed for a second reason: `Missing privilege separation directory: /usr/share/empty.sshd`. The core split deliberately omits directory entries, but some empty package directories are required at runtime. Preserve their paths, owners and modes without recursively copying desktop content. Evidence: `out/audit-20260927/recovery-services-details.txt`.

   **Required change:** define writable persistent configuration and slot-specific defaults deliberately. Preserve recovery services independently of desktop merging. Add real settings-write and required-service checks to verification.

7. **High priority: rollback does not cover desktop, shared libraries or all system state.**

   Both cores use one desktop tree. Desktop updates copy into it in place; offline “core” updates also refresh it. A failed refresh can therefore damage the desktop used by the old core. A fixture showed package defaults replacing Coda's greetd configuration, while removed package files were retained by the online copy.

   Core and desktop packages are also updated independently while sharing core libraries. There is no matching release/ABI manifest, and extension metadata uses `ID=_any`. A concrete ABI break was not tested, but the compatibility control is absent. Old vendored AGS/hyprbars binaries are retained during Arch desktop updates, adding another compatibility obligation.

   Shared `/var` includes the initial package database and hides the new slot's database at boot. The diagnostic candidate demonstrated this: raw A metadata reported systemd 262/linux 7.2.7; runtime `pacman -Q` reported the old shared versions. Other version-sensitive service state is also not restored by an A/B switch.

   Sources: [`coda-install-lib.sh`](../scripts/coda-install-lib.sh), lines 612–635, 781–818, 888–899 and 1748–1790; [`coda-install-split.py`](../scripts/coda-install-split.py), lines 367–409.

   **Required change:** store versioned desktop generations on data and pair them with compatible core generations. Publish complete generations atomically, retain the old pair, and separate per-slot package metadata from shared logs/cache/home/application data. A separate partition alone does not establish runtime independence.

8. **High priority: app sandboxing does not yet match the requested design.**

   Default applications are packaged into the desktop. [`Launcher.tsx`](../desktop/ags/Launcher.tsx), line 25, launches desktop entries directly; Hyprland bindings also launch apps directly. These launches do not pass through `coda-sandbox`.

   The optional sandbox binds the entire home and runtime directory writable and shares network/IPC. Actual bubblewrap fixtures wrote to the host fixture home, and `--no-home` still permitted writes into the host fixture runtime directory. This proves broad exposure, not a tested session-bus escape. Upstream explicitly describes [bubblewrap as a mechanism whose caller defines the security policy](https://github.com/containers/bubblewrap/blob/main/README.md#sandbox-security).

   Sandbox creation also reports success after a failed package bootstrap: a pacman stub returning 42 led to `create` returning 0 and registering an unusable environment. See [`coda-sandbox`](../scripts/coda-sandbox), lines 300–325 and 406–451.

   **Required change:** define whether a sandbox is a trusted development environment or confinement for untrusted applications. For the latter, require sandboxed launches, per-app data, explicit file/network/device permissions and filtered IPC/portals. Propagate bootstrap failures and validate an environment before registering it.

9. **High priority: tests currently accept unhealthy systems.**

   The boot verifier checks slot/mounts/greetd/Hyprland, but does not require a working Coda shell, zero unexpected failed services, network, settings writes, or package/kernel coherence. The fresh test ended GREEN with failed SSH services and no running AGS/GJS shell. A screenshot showed the upstream Hyprland wallpaper without the Coda panel; the live ISO had shown the Coda panel. A Hyprland process is insufficient proof of a functioning desktop or update.

   The diagnostic candidate also copied a zero-byte desktop-mount unit from the existing installed payload, leaving that service masked. The fresh ISO install/update test independently confirmed a zero-byte helper unit at `/usr/local/lib/codalinux/coda-desktop-mount.service`, alongside a valid active unit under `/etc/systemd/system`. Its Hyprland, wallpaper, lock and idle configuration files were also zero bytes. These are confirmed artifact defects needing a trace through install/update copying; the source checkout's files are not empty. See `out/audit-20260927/desktop-artifact-inspect.txt`.

   Sources: [`coda-install-verify.sh`](../scripts/coda-install-verify.sh), lines 118–238; [`coda-install-lib.sh`](../scripts/coda-install-lib.sh), lines 641–660. Do not generalize same-ISO A/B success into evidence that rolling Arch upgrades work.

**Recommended implementation order**

1. Specify invariants: known-good generation never changes during staging; selected disk is unambiguous; candidate files/package DB/kernel agree; machine identity and user data survive; no promotion without verification.
2. Implement a clean inactive-core builder with a private package database and staged boot artifacts. Preserve explicit state; remove the clone/offline-kernel reuse path from online updating. Audit package hooks and failure propagation. Arch's [pacman manual](https://man.archlinux.org/man/pacman.8.en) distinguishes alternative roots from mounted-system operations; choose and test the bootstrap/chroot arrangement deliberately.
3. Add the transaction lock, durable update state, QEMU verification and promotion gate. Couple verification to immutable candidate content. Publish boot artifacts durably and retain a real-boot fallback/health check.
4. Fix persistent configuration, identity and `/var` ownership. Make the core usable for recovery with the desktop unavailable. Enforce read-only core operation only after writable state locations work correctly.
5. Version and pair the desktop with the core, then enforce the selected application sandbox policy.
6. Gate releases on fresh install plus genuine A→B→A updates across different Arch package versions, with fault injection.

Required additional regression cases: interrupted download/package hooks, disk full, power loss during each publication step, corrupt/missing kernel or initramfs, hung QEMU verification, duplicate-label disks, unresolved trials, concurrent updates, account/config persistence, desktop failure/rollback, and sandbox denial tests. Physical hardware coverage remains necessary after VM checks.

**Local evidence**

- [`out/audit-20260927`](../out/audit-20260927): fresh-install/A-B log, source/ISO metadata, host layout/package checks, fault-test driver and results.
- [`out/audit-online-20260927`](../out/audit-online-20260927): original online failure, recovery reboot, diagnostic workaround and candidate inspection.
- [`out/audit-core-20260927`](../out/audit-core-20260927): source findings and five safe core reproductions.
- [`out/audit-layers-20260927`](../out/audit-layers-20260927): source findings, host checks and sandbox/configuration/desktop fixtures.

These artifact directories are ignored by git. This report does not claim exhaustive power-loss testing, successful online desktop updating, full sandbox escape testing, physical hardware validation, or a production-ready release.

**Review of technology and product choices**

These judgments assume Coda is intended as a dependable daily-use desktop. They distinguish unsuitable implementation choices from reasonable technologies that still require integration work. This follow-up is source review informed by the QEMU results above; it adds no new runtime test claims.

| Level / current choice | Judgment and recommended direction |
| --- | --- |
| Arch official packages as the base | Keep if rolling software is an intentional goal. Coda must still own integration testing and promotion. Build each candidate from a consistent package snapshot with an exact version manifest; do not independently advance pieces of one host runtime. Upstream package signatures do not certify Coda's assembled system. |
| Stock kernel, mkinitcpio, systemd and systemd-boot | Keep. The audit provides no reason to replace them. Complete boot assessment, recovery and kernel/module consistency around them. A tested LTS kernel option can be evaluated separately; it is not a substitute for update correctness. |
| x86_64 and UEFI only | Keep as a useful initial support boundary. Additional architectures and legacy boot would multiply testing work. |
| ext4 A/B plus separate data | Keep. This design does not require a filesystem migration. Revisit the fixed 4 GiB slots: size against measured candidate and build peak usage plus growth margin, and define what happens when a future release no longer fits. A/B still needs explicit persistent-state and desktop-generation compatibility rules. |
| Core package boundary | Define by boot, update and recovery requirements. Preserve package metadata, required directories and dependencies. Review development headers/tools and large documentation separately; their presence in the base manifest should be justified rather than implied by the word "core." |
| No default AUR helper / no Coda pacman repository | Both are defensible. Neither justifies leaving Coda's own executable payload without a versioned update path. Local packages included in release images or authenticated versioned artifacts can provide ownership without operating a repository. |
| Hyprland plus AGS/Astal | Keep if a distinctive Coda desktop is a central goal. Budget integration, portals, locking, accessibility and hardware testing. Build and validate the compositor, shell and libraries together. A custom shell necessarily creates maintenance work beyond installing a window manager. |
| Native hyprbars compositor plugin | Reconsider the cost for title bars alone. If retained, rebuild and test it against each released compositor. The current updater retains the old plugin while updating Hyprland. |
| networkd + iwd + resolved, with NetworkManager prohibited | Valid components, but reconsider the prohibition for a general laptop desktop. Coda currently supplies its own limited connection integration. NetworkManager can remain behind a custom Coda UI while providing an existing connection-management API. If keeping the current stack, explicitly own enterprise Wi-Fi, VPN, roaming, secrets and captive-portal workflows. |
| PipeWire/WirePlumber, BlueZ and Mesa | Keep. No audit finding justifies replacing these foundations. Test the supported hardware and user workflows. |
| Bubblewrap-based Arch environments for apps | Useful for trusted development environments. The current permissions do not provide the intended app confinement. For ordinary desktop applications, consider Flatpak with reviewed permissions and portals. That would introduce an app/runtime distribution model beyond the repository's official-Arch-only policy; it is an explicit policy tradeoff. |
| Go settings backend and typed privileged operations | Keep the language and typed API. Change authorization: same UID is not proof that a privileged action was requested through the settings daemon or approved by the user. Use caller/session identity and per-action policy; leave user-session operations unprivileged where possible. |
| Custom settings GUI toolkit | A reasonable experiment if building that toolkit is itself a goal. Otherwise it adds another UI platform to maintain alongside AGS. Keep the backend independent and defer toolkit expansion until the update/recovery foundation works; a pinned dependency is good but does not remove ownership costs. |
| Large Bash updater and shared installer library | Replace implicit control flow with one durable update state machine. Go is already available and is a reasonable implementation language. The essential changes are explicit errors, locking, stable disk identity, resumable stages and protected known-good state, not merely translating shell syntax. |
| XLibre alternate session | Defer until a concrete full-X11 requirement exists. XWayland is already the implemented compatibility path, while the alternate session is a placeholder with unresolved packaging. |
| VM display/rendering workarounds and development login defaults | Scope to a development/VM profile. Global 1080p at scale 1, automatic software rendering in VMs, fixed locale/timezone, password `1` and permissive SSH are not appropriate general installed-system defaults. |

Specific evidence behind the recommendations:

- **Unmanaged desktop compatibility:** [`coda-install-lib.sh`](../scripts/coda-install-lib.sh), lines 1767–1788, updates Arch desktop packages and explicitly retains `/usr/local` AGS/Astal/hyprbars. [`vendor-hyprbars.sh`](../scripts/vendor-hyprbars.sh), lines 13–21, pins the plugin to a particular Hyprland series. Upstream's [plugin instructions](https://wiki.hypr.land/Plugins/Using-Plugins/) also require headers matching the compositor version. A future ABI failure was not demonstrated in this audit; the absent matching-update mechanism is source-confirmed.
- **Incomplete reproducibility:** [`vendor-ags.sh`](../scripts/vendor-ags.sh), lines 65–76, accepts any nonempty source-cache directory without checking the requested commit. Lines 185–187 use `npm install` and a version-range fallback. Pinning commit variables is insufficient if cache reuse bypasses them. Use commit-keyed verified caches, locked dependency installation and a controlled build root/toolchain. [`install-system-config.sh`](../scripts/install-system-config.sh) also installs dependencies into the invoking host and permits automatic Go toolchain downloads, broadening effective build inputs.
- **Settings authorization:** [`applyd/server.go`](../core/system-config/internal/applyd/server.go), lines 23–48, accepts the selected UID and dispatches plans without per-action caller authorization. [`extra.go`](../core/system-config/internal/applyexec/extra.go), lines 37–49, can invoke root `usermod` for a client-supplied username. [`system-config-apply-launch`](../scripts/system-config-apply-launch), lines 7–15, selects the first user runtime directory, not an explicitly authorized active session. These are source findings, not a demonstrated arbitrary-code-execution exploit. [Polkit](https://polkit.pages.freedesktop.org/polkit/polkit.8.html) provides action and subject authorization primitives; sensible policy need not prompt for every benign setting.
- **Settings durability:** [`store.go`](../core/system-config/internal/model/store.go) initializes in-memory desired/observed maps; [`exec.go`](../core/system-config/internal/applyexec/exec.go) applies plans sequentially without rollback; [`daemon/server.go`](../core/system-config/internal/daemon/server.go), lines 255–260, returns success even if the subsequent observation fails. Treat this as a control API, not yet a durable transactional configuration engine. Define machine/user scope and keep the appropriate existing services authoritative.
- **Display defaults:** [`hyprland.lua`](../desktop/hypr/hyprland.lua), lines 22–31, applies a QEMU-driven fixed mode to all displays. [`coda-hyprland`](../scripts/coda-hyprland), line 42 onward, selects software rendering in detected VMs. Separate compatibility fallbacks from normal hardware defaults and test accelerated rendering as well.
- **Network integration:** [`network.go`](../core/system-config/internal/applyexec/network.go), line 267 onward, implements the current open/PSK Wi-Fi path with `iwctl`. This does not establish that iwd or networkd lack broader capabilities; it identifies what Coda has integrated. NetworkManager's [configuration manual](https://networkmanager.dev/docs/api/latest/NetworkManager.conf.html) documents captive-portal connectivity state and Wi-Fi backends; its iwd backend is currently labeled experimental, so that combination should not be recommended as automatically safer.
- **Sandbox alternative:** [Flatpak's permission model](https://docs.flatpak.org/en/latest/sandbox-permissions.html) provides restricted application storage, filtered IPC and portals. Application-granted permissions still matter; installing Flatpak alone does not establish confinement. Retaining official Arch packages for all apps instead means Coda must implement and maintain the missing application permission and integration policy itself.
- **Support scope:** [`hooks/nvidia.sh`](../scripts/hooks/nvidia.sh) remains a TODO, and [`sessions/xlibre/README.md`](../sessions/xlibre/README.md) describes a future session. Printing and multilib omissions can be intentional initial scope limits; they should not be confused with delivered general hardware or gaming support.

The recommended concentration of custom work is Coda's desktop experience and its reliable generation/update contract. Reuse mature service and authorization interfaces where they satisfy that experience, and postpone extra display stacks and toolkit expansion until install, genuine Arch update, recovery and sandbox behavior meet the stated vision.
