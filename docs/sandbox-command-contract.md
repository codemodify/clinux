# Sandbox command contract

User-selected requirements from the planning discussion. The replacement is implemented under `core/sandbox/`; [sandbox.md](sandbox.md) describes its actual commands, tested behavior and limitations. This contract records required behavior, not blanket proof that every application or failure mode works.

## Accepted model

A named sandbox can hold multiple applications and their official Arch dependencies. Users decide which applications to group together; one sandbox per app is not required. One named sandbox is the isolation boundary: its member apps are not promised isolation from one another and share the environment's software and granted access. Separate sandboxes provide separate environments.

Sandbox management must work from the terminal without the desktop. Apps and sandbox state reside on the persistent data partition. The user's no-per-app-VM constraint remains in force.

## Selected default permissions: A — explicit access

The user selected A after briefly selecting B. The current choice is **programs start offline**, with Internet or local-network access granted explicitly per sandbox. Do not implement Internet access by default based on the superseded B answer.

- Each sandbox has private writable home/configuration/data and protected installed software. Normal execution uses read-only installed software; the managed installer changes it.
- Host folders and devices require explicit grants. Do not expose the whole host home, runtime directory, package cache/keyring or unrestricted desktop communication by default.
- Network grants apply to every app and shell in that named sandbox and are saved with its permissions. Internet access and access to host services/local-network resources are distinct grants.
- The managed installation process can download official Arch packages even when the sandbox's ordinary programs have no network access. This does not grant network access to those programs or require exposing the host network to package scripts.
- Do not automatically publish sandbox service ports to the host. Desktop communication must be filtered according to granted access.

Restricting host/local-network access when Internet is granted requires enforcement beyond simply creating a network namespace, including IPv4 and IPv6 coverage. The implementation uses namespace-local rules and explicit grants; consult the implementation reference for enforcement limits and validation evidence.

## Accepted commands

| Command | Selected purpose |
| --- | --- |
| `coda-sandbox new SANDBOX-NAME` | Create a minimal usable Arch environment with Bash and essential commands, ready for additional packages through `install`, using default permission combination A above. |
| `coda-sandbox list` | List sandboxes. |
| `coda-sandbox del SANDBOX-NAME` | Show what will be lost and require confirmation, then delete the sandbox's installed software and internal data. Shared external host folders are not deleted. Apply the selected idle-operation policy below. |
| `coda-sandbox clone SANDBOX-NAME SANDBOX-NAME-COPY` | Make an independent copy of software, configuration and internal data, including stored credentials. Prompt whether to copy external-access grants; shared host folders are not duplicated. |
| `coda-sandbox install SANDBOX-NAME PACKAGE1 PACKAGE2 ...` | Install official Arch packages, including a full sandbox update when needed for consistency. Show the combined additions, upgrades and removals and require confirmation before applying them. |
| `coda-sandbox update SANDBOX-NAME` | Perform a coherent full update of the selected sandbox's software, showing its change plan and requiring confirmation. |
| `coda-sandbox update --all` | Explicitly update all the user's sandboxes, with complete reviewed plans and separate per-sandbox results. Does not update the core or desktop. |
| `coda-sandbox remove SANDBOX-NAME PACKAGE1 PACKAGE2 ...` | Remove requested packages and automatically installed dependencies made unneeded according to package metadata. Show the complete plan and require confirmation; preserve user-created data/settings and refuse changes that break remaining packages. |
| `coda-sandbox run SANDBOX-NAME COMMAND [ARG ...]` | Run a command and its arguments inside the selected sandbox. |
| `coda-sandbox shell SANDBOX-NAME` | Open a shell inside the selected sandbox. |

The user also selected explicit background-program support with status/logs/stop controls. Exact flag and subcommand formatting is an implementation detail; normal `run` remains attached to the terminal.

`shell` remains inside the sandbox's permissions. It is distinct from the trusted host administration terminal. Package installation belongs to the managed `install` operation; selecting this interface does not grant ordinary running apps access to installation trust material or other sandboxes.

## Selected install behavior: combined install/update

The user selected combined install/update. With current official Arch repositories, `install NAME PACKAGES` resolves a coherent package set for the selected sandbox. If installed packages are behind that repository state, include the full sandbox upgrade rather than updating only the dependencies of the requested additions. This follows Arch's [unsupported partial-upgrade guidance](https://wiki.archlinux.org/title/System_maintenance#Partial_upgrades_are_unsupported). Reliably preserving an older complete repository snapshot would be a separate feature, not something the current implementation provides.

The selected user flow is one combined plan showing additions, upgrades and removals, followed by confirmation before applying the changes. Include replacements and required space in that review. This affects the selected sandbox's software; it does not update the host core, desktop or other sandboxes. Requiring a separate update first was offered and not selected.

Required transaction behavior: prepare the software changes in a candidate generation and activate only after the package transaction and selected checks succeed. Keep the previous software generation on failure; a successful transaction does not establish that every application works. Live-process activation and compatibility of application data with software rollback remain separate design work.

## Selected standalone update interface

The user selected both `update NAME` and `update --all`. Updates are explicit, show complete changes and require confirmation. A bulk operation reports each sandbox separately; do not present a partially successful batch as universal success or imply an atomic transaction across all sandboxes. The installed core and desktop have their own update commands and are outside this operation.

## Selected package removal: include dependency cleanup

The user selected `Cleanup` for the new `remove NAME PACKAGES` operation. Include the requested packages and automatically installed dependencies that package metadata considers unneeded as a result of the removal. This is distinct from `del NAME`, which removes the whole sandbox and its internal data.

- Show every package to be removed and require confirmation before applying the plan.
- Keep explicitly installed packages unless explicitly requested for removal. Keep the protected minimal runtime and its dependencies.
- Retain dependencies referenced by remaining packages, including declared optional dependencies. Refuse a transaction that would break retained packages; do not silently cascade into removing other applications.
- Preserve user-created data and settings, including shared state within the sandbox. Shared external host folders remain untouched. Removal hooks and package-owned configuration need deliberate handling to satisfy this contract; pacman metadata alone does not identify all application-generated data.

The cleanup decision uses installation reasons and dependency metadata, supported by [pacman's package model and removal operations](https://man.archlinux.org/man/pacman.8.en). It cannot infer all use by custom shell scripts or manually configured tools. The complete confirmation preview must therefore expose cleanup candidates clearly rather than claiming they are certainly unused. This is the selected removal policy; package metadata cannot replace review of the displayed plan.

## Selected behavior when an operation needs an idle sandbox

Show the running applications and offer to stop them, asking for confirmation before shutdown. Apply this to whole-sandbox deletion, consistent cloning of internal data, and software activation when an idle boundary is required. Abort the operation if processes do not exit within the shutdown timeout; do not automatically force-kill them. If shutdown is declined, leave the operation unapplied.

The timeout and process-tracking mechanism are engineering details. Graceful shutdown is a request to the applications, not a guarantee that every application saves unsaved work. Software preparation/downloads may happen while apps run if they do not mutate live software or data, but that optimization must not bypass the required idle boundary or permit a concurrent new launch during it.

## Selected explicit background-program support

Allow an explicitly requested background launch to continue after its launching terminal closes. Provide managed status, logs and stop controls. Ordinary `run` stays attached to the terminal; background operation must be explicit. Installing a package must not automatically start its services, and background launches do not automatically enable startup at boot.

Background processes belong to the sandbox's same permissions, resource accounting and operation locks. Include them when listing processes for shutdown, deletion, cloning and software activation. Supervision must track descendants rather than assuming the original command's exit means the sandbox is idle. Cross-logout persistence, if relevant to the supervisor, must be reported accurately; no boot startup is implied by this choice.

## Selected clone permission handling

On each clone, show the source's external-access grants and ask whether to copy them. An affirmative choice copies those grants; declining gives the clone default restrictions (offline, without host-folder/device grants). Do not copy external access implicitly. Both choices retain the already selected complete copy of internal software, configuration, credentials and data.

Copied host-folder grants still reference the original host folders; their contents are not duplicated, so both sandboxes may access the same external files. A non-interactive interface must require an explicit choice rather than silently inheriting permissions. Exact flags and prompt formatting are engineering details.

## Discussion order and open behavior

Discuss one command at a time. Keep planning choice prompts open and wait for the user's selection before ending the turn; the user explicitly requested this after a prompt disappeared. Include concise choices in ordinary text as well, so the user can reply in chat if the choice card disappears. Finish recording the previous answer before opening the next prompt, then wait without additional document/tool work while that choice is pending. Proactively continue through the remaining material choices, then begin implementation once they are settled; the user has authorized that transition. Routine engineering details do not require individual user decisions.

The user selected a minimal usable Arch environment with Bash and essential commands; add applications through `install`. The broader standard Arch `base` package set is not the selected default. The exact essential package list remains an implementation detail to validate.

The initial permission combination is A above. The user selected complete removal for `del`: display what will be lost and require confirmation before deleting software and sandbox-owned data. Automatic retention of that internal data is not the selected behavior. Shared external host folders must not be deleted. Confirmation is a requirement of the future command, not authorization to delete an existing sandbox during planning.

The user selected a complete independent `clone`: installed software, configuration and internal data, including credentials stored inside the sandbox. Changes to the copy's internal files must not change the source's internal files. This permits safe sharing of immutable backing content as an implementation choice, but not shared writable internal state. Shared host folders remain external and are not duplicated. Use the selected idle-operation policy and ask whether to inherit external-access grants as specified above.

The material sandbox lifecycle and permission-inheritance choices above are selected. Use engineering judgment for terminal permission inspection/grant/revocation commands, exact flags, process supervision, candidate preparation, checks, activation and recovery. Permission changes must report their actual enforcement state; where existing processes prevent enforcement, use the selected confirmed-stop policy rather than falsely reporting revocation while access remains. Validate these mechanisms before claiming the isolation and recovery guarantees are implemented.

The [technology review](app-isolation-technology-review.md) and [implementation audit](sandbox-review-2026-09-27.md) inform the implementation work. Their earlier recommendation to default to one ordinary app per sandbox has been superseded by the user's flexible named-environment choice. Those historical findings are regression requirements for the replacement runtime.
