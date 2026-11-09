# CodaLinux layer responsibilities

Accepted responsibilities from the user discussion, updated for the complete-system A/B implementation. It supersedes earlier assumptions that administration depends on the desktop, that AGS is the final desktop target, or that Flatpak is the selected app source.

## Ownership

| Layer | Owns | Availability requirement |
| --- | --- | --- |
| Core | Installation, boot, Arch update acquisition and verification, networking/Internet configuration, services, devices, system configuration and recovery | Operates without a graphical desktop and independently of Commander/worldR |
| Terminal | Bash, tmux, command-line administration; later a Commander-based terminal UI | A complete way to use and administer the installed system without graphics |
| Desktop | A future worldR-based graphical interface to the system | Optional frontend; implementation/integration on hold |
| Apps | Official Arch repository packages installed into isolated sandbox environments | Manageable from terminal; ordinary app installation must not mutate the host OS |
| Persistent state | User files, account identities, credentials, machine settings and deliberately classified application/system state | Survives core and desktop updates; rollback must not erase recent user documents |

The terminal is a responsibility layer, not a request for another partition. Recommended placement: Bash, tmux, console login and essential administration clients belong in the protected core baseline. The updater, network control, system configuration backend and app-management command cannot depend on a mounted desktop payload.

## Shared configuration model

Core owns the configuration services, validation, authorization, persistence and native service/device adapters. Command-line tools, the future Commander interface and the future worldR interface use the same underlying contracts. Frontends must not each implement their own privileged configuration rules.

Console use must not require `graphical.target`, `graphical-session.target`, a Wayland/X11 socket or a desktop authentication dialog. Authorization needs a supported terminal path. Settings specific to a running graphical session may depend on that session's services, but ordinary machine/network/service administration must not.

The user asked for convenient administration without a GUI. Merely exposing raw JSON or expecting manual edits everywhere does not satisfy that usability target. Before implementing a richer TUI, define the supported CLI operations and safe credential input, reusing native tools/services where appropriate.

## Frontends explicitly deferred

- [Commander](https://github.com/codemodify/commander): designated basis for the future terminal UI. Hold off on integration and implementation. Its public repository currently presents as empty; no interface contract is inferred from that.
- [worldR](https://github.com/codemodify/worldr): designated basis for the future graphical interface. Hold off on integration and implementation. Its repository describes desktop and toolkit directions; selecting it here does not commit Coda to an integration architecture or claim readiness.
- Existing Hyprland/AGS and system-config GUI code remain prototype implementation. The new target does not authorize indiscriminate deletion of existing code during planning.

## Apps: selected source and named-environment boundary

Official Arch packages and isolated sandbox installation are selected. Flatpak is not the selected delivery model. Retain upstream bubblewrap as a candidate isolation mechanism rather than assuming the current wrapper already supplies the required policy.

The user selected flexible named sandboxes that can contain multiple apps and their dependencies. Applications within one sandbox share its trust boundary and granted access; users create separate sandboxes when they need separate environments. The accepted command names and unresolved behavior are in the [sandbox command contract](sandbox-command-contract.md). One ordinary app per sandbox is no longer the proposed mandatory/default boundary.

Default permission combination A is selected: programs start offline, with explicit grants for Internet or host/local-network access. Each sandbox has private writable data and protected installed software, with explicit host-folder/device access. Managed package installation can download packages independently. The earlier selection of Internet-by-default combination B was superseded by the user.

This model requires restricted host access, deliberate file/network/device/IPC permissions, a separate installation/update context and durable app data. Whole-home access is a broad permission, not a safe default for arbitrary apps. Do not expose package verification keys or the shared installation cache writable to running apps. See the [sandbox follow-up audit](sandbox-review-2026-09-27.md) and the [isolation technology comparison](app-isolation-technology-review.md). The latter recommends a bounded evaluation; no new runtime or policy framework is selected yet.

## Current implementation status and gaps

- Every slot contains the complete terminal, networking, updater and desktop
  package set. Terminal administration does not rely on a data-hosted desktop
  tree or a runtime `/usr` overlay.
- Bash, tmux, iwd/networkd/resolved, the sandbox controller, system configuration
  services and local QEMU/OVMF verification dependencies are installed together.
- `system-config` has expanded device, user and storage operations, but a complete
  convenient service-management surface still needs a capability inventory.
- tty2 remains available for console recovery while greetd owns tty1. Physical
  recovery behavior still needs validation on the selected hardware set.
- Commander and worldR remain deferred. Hyprland/AGS supplies the current desktop
  and is tested as part of a complete candidate.

## Acceptance when graphics are unavailable

On a disposable installed VM with graphical services stopped or failed, require all of the following:

1. Boot and obtain an authenticated console login; run Bash and tmux.
2. Inspect hardware and services, view diagnostics and perform supported service/device configuration.
3. Configure available network interfaces, credentials and DNS using terminal commands. Test Wi-Fi on supported physical hardware as well as virtual Ethernet in QEMU.
4. Install and run a terminal app in an isolated Arch environment; update/remove its software without losing its persistent data.
5. Prepare and verify a complete-system update, view status and recover from failure without depending on the running desktop session.
6. Reboot/update/rollback while preserving identities, credentials, settings and user files.

Console recovery must remain usable when graphics fail. Candidate verification
still requires the installed desktop components to be internally coherent because
they are part of every complete system slot. Future frontends must not become a
prerequisite for terminal administration.

Implementation order: core and persistent state contracts, console administration and networking, safe Arch app environments, then the deferred interfaces when the user resumes them. No Commander or worldR work is included in the current implementation scope.
