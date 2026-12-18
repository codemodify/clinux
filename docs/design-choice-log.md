# clinux design choice discussion

Started 2026-09-27 following the [robustness audit](robustness-audit-2026-09-27.md).

This records intended design choices from the user discussion. It records requirements separately from implementation and validation evidence. Recommendations and unanswered questions are not accepted decisions. Reconcile the completed decisions with `DESIGN.md` and `architecture.md` before implementing the new design.

## Selected by the user

The later storage/update discussion supersedes choices 2, 3, 18, 19 and 20
where they describe a separately stored or independently released desktop:

- The installed layout is ESP, complete system A, complete system B and data.
- Each system slot contains Arch, terminal components and the current desktop.
- Plain `clinux-update` is the system update command. It rebuilds the inactive
  complete slot directly from current official Arch packages, verifies it and
  activates it only at a user-initiated reboot.
- `clinux-update core` and `clinux-update desktop` are retired because splitting one
  boot environment recreated the compatibility matrix the complete slot removes.
- Periodic ISOs are entry media for new installations; installed machines follow
  rolling Arch directly.

These superseding choices are implemented first so they can be adjusted from
measured QEMU and hardware results.

1. **Initial support: a small supported hardware set plus local QEMU.** Focus testing on dependable updates, recovery, graphics and networking. The exact physical machines/devices remain to be identified.
   The user subsequently specified **x86-64 Intel and AMD processors**. This sets the CPU architecture; it does not settle GPU/Wi-Fi model coverage.
2. **Core and desktop release independently, with enforced compatibility rules.** Desktop stays physically on the data partition. Independent release timing must not permit activation of an incompatible combination. Preserve compatible rollback combinations.
3. **Two simple update commands.** `clinux-update core` handles the boot-critical core, local QEMU verification and selection for the next boot. `clinux-update desktop` must verify compatibility with the core scheduled to boot next, which may be the current core or a staged new one. Retire redundant public tooling after its needed installer/recovery functions are migrated. See the [architecture proposal](update-architecture-proposal.md); its unresolved policies remain proposals.
4. **Update source and assembly: direct Arch packages on the installed machine.** The user clarified that users run `clinux-update` instead of `pacman -Syu`; Coda fetches from Arch and verifies the resulting system before activation. Use pacman as the package mechanism inside controlled candidate roots, not as an in-place update of the running host. Hosted Coda system images are not the selected delivery model. Record exact package versions and enforce a coherent complete dependency plan.
5. **Layer responsibilities and terminal independence.** Core owns installation/boot/update acquisition, Internet configuration, services/devices and system configuration. Terminal access includes Bash and tmux and must permit full system use/administration without graphics. Persistent state follows the explicit preservation model. See [layer responsibilities](layer-responsibilities.md).
6. **Future interfaces, explicitly deferred.** Commander is the intended terminal-UI basis; worldR is the intended graphical-interface basis. Hold off on implementing/integrating both. Current graphical prototypes need not be deleted during planning.
7. **Apps come from Arch repositories into named, potentially multi-app sandboxes.** Users may group multiple applications in one sandbox; one app per sandbox is not required. The named environment is the isolation boundary. The selected interface is `clinux-sandbox new`, `list`, `del`, `clone`, `install`, `update`, `remove`, `run` and `shell`, as specified in the [command contract](sandbox-command-contract.md). `new` starts with a minimal usable Arch environment containing Bash and essential commands; applications are added through `install`. Runtime technology and other detailed command behavior remain open. Flatpak is not the selected app distribution model.
8. **No per-app virtual machines.** App isolation should have low resource cost. The [technology review](app-isolation-technology-review.md) compares shared-kernel mechanisms and complementary access controls. This does not cancel the separately selected temporary QEMU verification of core updates; no new app isolation technology has been selected yet.
9. **Sandbox defaults: combination A, explicit access.** The user changed the earlier B answer to A. Ordinary programs start offline; Internet or host/local-network access requires explicit sandbox-wide grants. Use private sandbox data, protected installed software and explicit host-folder/device access. Managed installation can download packages independently of runtime network permission. The complete target is recorded in the [command contract](sandbox-command-contract.md); see the implementation reference for current behavior and limitations.
10. **Sandbox deletion removes software and internal data after confirmation.** `clinux-sandbox del NAME` must show what will be lost and require confirmation. Shared external host folders are never deleted by this operation. Retaining internal data by default was offered and not selected. Use the selected idle-operation policy when apps are running.
11. **Sandbox cloning copies software, configuration and internal data.** `clinux-sandbox clone SOURCE COPY` reproduces the environment as an independent copy, including credentials stored inside it. Shared external host folders are not duplicated. Use the selected idle-operation policy for consistency and prompt whether to copy external-access grants.
12. **Combined sandbox installation and update, with confirmation.** When adding packages requires updating the selected sandbox, `install` shows one complete plan of additions, upgrades and removals and asks for confirmation before applying it. Use a coherent full sandbox upgrade when advancing its Arch package set. Requiring a separate update first was offered and not selected. Candidate preparation, checks and activation details remain implementation design work.
13. **Individual package removal includes dependency cleanup.** The user selected `Cleanup` for `clinux-sandbox remove NAME PACKAGES`: include automatically installed dependencies that package metadata considers unused after removing the requested packages. Show the complete removal plan for confirmation, preserve user-created data/settings, and refuse changes that break remaining packages. This differs from whole-sandbox `del`, which also removes internal data after confirmation. Keeping all dependencies by default was offered and not selected.
14. **Standalone sandbox updates support named and bulk operation.** Provide `clinux-sandbox update NAME` and `clinux-sandbox update --all`. Both show complete change plans and require confirmation. Report each sandbox separately in a bulk update; core and desktop software are outside this operation.
15. **Offer confirmed shutdown when a sandbox operation needs idle state.** Show running apps and ask before stopping them for deletion, consistent cloning or software activation when required. Abort if they do not exit within the shutdown timeout. No automatic force-kill. A declined shutdown leaves the operation unapplied.
16. **Explicit background programs are supported.** Provide an explicit background-launch mode and status/logs/stop controls; normal `run` stays attached to the terminal. Package installation must not automatically start programs or enable startup at boot. Track background descendants as part of the sandbox for permissions, resources and idle-operation checks.
17. **Prompt whether to copy a clone's external permissions.** Each clone asks whether to copy network, host-folder and device grants after showing them. Copy only on an affirmative choice; otherwise apply default restrictions. Internal configuration/data/credentials are copied in either case. Shared host-folder grants remain references to the original external folders.
18. **Review required core/desktop changes together.** If a core update requires a compatible desktop update, show the combined plan and wait for confirmation. Declining preserves the existing boot selection. This applies only to an installed desktop and does not force synchronized release schedules or install a desktop on a terminal-only system.
19. **Plain `clinux-update` updates the system.** With no subcommand, review, prepare and verify core plus the installed desktop in one coordinated operation. Update only core on a terminal-only installation. Retain targeted `core`/`desktop` commands and read-only `status`. Sandbox application updates remain under `clinux-sandbox update`.
20. **Core and desktop updates activate at a user-initiated reboot.** Prepare and verify beforehand. Desktop-only changes follow the same reboot boundary in the first version. Do not replace the running session's software, force logout or reboot automatically.
21. **Fresh-install implementation first.** Implement and validate the new design on fresh installations and disposable QEMU disks. Leave existing prototype installations and their data untouched; an automatic in-place migration is not part of this first implementation. Detect unsupported legacy layouts instead of treating them as the new state model.
22. **No gatekeeping of the screen (the owner, 2026-12-15).** The window manager and the display are not in the security business: any program may see the screens and the windows, through the Wayland capture protocols or through the portal, which answers at once without a question (the screen with the pointer, or the window in use where only a window is wanted). The lock screen, the on-screen keyboard and the layer that draws over everything stay for the desktop's own programs: they control the screen, they do not see it. A window the person marks private is still hidden from pictures and films.

## Unanswered broader choices

- **Sandbox behavior:** the material lifecycle, background-program and permission-inheritance choices are selected. Use engineering judgment for permission-management commands, exact flags, process supervision and recovery mechanisms, then validate the implementation against the selected contract.
- **Networking implementation:** NetworkManager or networkd/iwd/resolved remains an implementation choice; the user has selected that core owns it and terminal administration must work independently.

The material planning choices needed to start are settled, and implementation is authorized. For the first pass, retain networkd/iwd/resolved and fix placement, persistence, credential handling and terminal administration; do not migrate networking brands without a demonstrated need. Preserve ordinary Unix multi-user correctness without adding a new multi-seat graphical feature. Commander/worldR integration remains on hold. Runtime/controller choices and exact internal interfaces are engineering decisions to validate against the selected contracts.

The user requested further planning and discussion one question at a time. Keep choice prompts open and wait for the user to pick before ending the turn; include plain-text choices when the card may disappear. Continue to the next material decision without waiting for the user to ask what is next. Once the necessary planning choices are settled, the user authorizes beginning implementation without another general go-ahead. Use engineering judgment for routine implementation details rather than turning every detail into a question. Commander/worldR integration remains deferred.

Required desktop changes during a core update now use the selected combined review-and-confirm policy, the bare updater performs a coordinated system update, and core/desktop activation waits for a user-initiated reboot. The sandbox boundary and material lifecycle behavior are selected; exact implementation details will be validated in development. Earlier Flatpak, AGS-as-final-desktop and one-app-per-sandbox recommendations have been superseded by the selected responsibilities above.

## Remaining discussion

- Non-graphical configuration capability coverage and initial user/session support. Future frontend implementation remains on hold.
- Native compositor plugin/title-bar requirement, if Hyprland remains selected.
- Update download/staging/reboot interaction and real-boot health confirmation.
- Installer sizing and first-boot configuration; hardware-specific scope where not settled by the initial target.
- Optional functionality such as XLibre, NVIDIA, gaming/multilib and printing only where relevant to the selected users/hardware.

## Engineering requirements across the viable choices

The following address defects or establish the requested safety contract; they are not alternatives in which leaving the defect is an equally valid option:

- Preserve the last known-good bootable generation during staging and unresolved trial boots.
- Resolve selected disk and partitions unambiguously; serialize destructive update operations.
- Keep kernel, modules, initramfs, package metadata and selected payloads consistent.
- Persist machine identity, accounts, credentials and user data deliberately.
- Keep writable configuration and version-sensitive service state compatible with rollback.
- Verify candidate content with isolated data in local QEMU before scheduling activation; assess the subsequent physical boot and preserve fallback.
- Enforce privileged action authorization; same account identity alone is insufficient.
- Remove development credentials and VM-specific workarounds from general installed defaults.
- Own and version Coda's custom binaries and build inputs, with a managed update path.
- Enforce the selected app confinement policy in actual launches and permissions.

Existing foundation choices remain the working baseline unless revisited: Arch, x86_64/UEFI, ext4 A/B, stock kernel tooling and systemd/systemd-boot. Placement of supporting services must satisfy the accepted non-graphical administration requirement; future graphical stack details are deferred.
