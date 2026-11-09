# coda-sandbox

`coda-sandbox` manages named environments containing official Arch packages. Each
name is a trust boundary: programs in the same environment share its software,
private files and explicit permissions. Create separate names when programs
should not trust one another. Management works from the terminal without Coda
Desktop, Commander, or worldR.

The current implementation replaces the old shell wrapper with a Go controller
using libalpm, bubblewrap, libseccomp, systemd user services, xdg-dbus-proxy and
rootless slirp4netns. See the selected [command contract](sandbox-command-contract.md).
This is a new implementation with bounded QEMU coverage, not a completed security
certification or a guarantee that every Arch package works in confinement.

## Start and manage software

Run as your regular user in a login session with a systemd user manager:

```bash
coda-sandbox new tools
coda-sandbox install tools curl jq
coda-sandbox run tools jq --version
coda-sandbox shell tools
coda-sandbox update tools
coda-sandbox update --all
coda-sandbox remove tools jq
coda-sandbox clone tools experiment
coda-sandbox del experiment
coda-sandbox list
```

`new` creates Bash and essential command-line tools, not the complete Arch `base`
package set. `install` includes a coherent full upgrade against the official
`core`/`extra` repositories. The displayed plan includes added/upgraded/removed
packages, versions, download size and installed-size change. Existing software
must also fit in a separate candidate generation. Review and confirm before the
transaction proceeds. `update --all` reports each environment separately.

The controller resolves dependencies through libalpm, freezes the reviewed plan,
downloads and checks required package signatures with a private copy of the
host's public Arch keyring, then installs into an isolated, offline candidate.
Package scripts do not see the live private home/data, host home or host service
sockets. Transaction or hook errors reject the candidate. A Bash/essential-command
smoke check runs before activation; that does not prove every installed app works.

Software and generation directories are flushed before atomic metadata
publication. The current and previous software generations are retained; older
software generations are cleaned after successful activation. Application data is
separate. There is no user-facing software rollback command yet, and a previous
software generation is not a rollback of application data.

`remove` cleans dependency packages made unneeded by the requested removal,
retains explicitly installed packages and declared optional dependencies still
referenced by remaining packages, and protects the minimal runtime. Custom
scripts may depend on packages without declaring that dependency, so review the
complete removal plan. Private user data/settings remain after package removal.
`del` instead confirms deletion of all internal software, data, configuration and
credentials. External granted folders are never deleted.

Global `--yes` explicitly approves displayed transaction and shutdown plans for
automation. Place global options before the command. A noninteractive clone also
requires an explicit grant-copy choice:

```bash
coda-sandbox --yes --no-copy-grants clone tools experiment
coda-sandbox --yes --copy-grants clone tools trusted-copy
```

Clones copy internal software, configuration, data and credentials independently.
Copied external grants still refer to the same host folders; those folders are
not copied. Declining copied grants restores the offline/default restrictions.

## Permissions

Programs start **offline**, with a private writable home and XDG state/cache,
read-only installed software, isolated process/IPC/network namespaces, a syscall
filter and no host-session bus. They run as UID/GID 1000 inside their namespace,
with no capabilities and `no_new_privs`. Shells have exactly the same permissions
as other programs in that environment.

```bash
coda-sandbox permissions tools
coda-sandbox network tools internet
coda-sandbox network tools local
coda-sandbox network tools host
coda-sandbox network tools internet,local,host
coda-sandbox network tools offline
coda-sandbox grant tools folder /home/alice/Documents /mnt/documents
coda-sandbox grant tools folder /home/alice/Exports /mnt/exports --write
coda-sandbox revoke tools folder /mnt/documents
coda-sandbox grant tools wayland
coda-sandbox grant tools audio
coda-sandbox grant tools gpu
coda-sandbox grant tools notifications
coda-sandbox revoke tools audio
```

Network permissions are independent and can be combined:

| Permission | Reachable destinations |
| --- | --- |
| `offline` | No external network transport. |
| `internet` | Public destinations, excluding connected local prefixes, private/link-local/reserved ranges, transport gateways and host interface addresses. |
| `local` | Local/private network destinations and connected interface prefixes, excluding host addresses unless `host` is also granted. |
| `host` | Host interface addresses and the slirp host gateway, including host loopback services through that gateway. |

DNS is available for networked modes through the confined transport's DNS
forwarder. IPv4 and IPv6 filtering is installed **inside the application's
network namespace** before its command is released. The host firewall is not
modified. No sandbox service ports are automatically published. If host interface
addresses change or monitoring fails, the transport is disconnected while the
app remains alive; restart it to get a fresh policy. This is address-based
network control, not remote identity verification: external proxies and router
hairpin forwarding cannot be comprehensively classified by destination address.

Each `run` has its own network namespace. Separate runs within one named sandbox
share private files and permissions, but not a localhost TCP stack. Launch a
server and its TCP clients under one `run`, or use a Unix socket in private home.

Folder grants require clean absolute directory paths, reject symlink sources,
and are read-only unless `--write` is explicit. Store, trust and privileged
runtime/system trees cannot be granted. Sources are opened without following
symlinks and passed by descriptor to bubblewrap. Permissions apply to all
programs in that named environment.

Wayland grants only the selected session socket; X11 is not exposed. Audio grants
the PulseAudio/PipeWire compatibility socket and includes recording/microphone
access. GPU grants only render nodes, not primary/KMS device nodes. Notifications
grants a filtered D-Bus proxy for `org.freedesktop.Notifications`, not an
unrestricted session or system bus. Missing granted devices/sockets or required
protection tools cause launch failure.

Desktop portals, trusted portal application identity, file-picker grants,
per-app sound permissions and worldR integration are not implemented. A Wayland
socket grant does not automatically provide those features.

## Attached and background programs

```bash
coda-sandbox run tools COMMAND ARGUMENTS...
coda-sandbox run --background tools COMMAND ARGUMENTS...
coda-sandbox status tools
coda-sandbox logs tools
coda-sandbox logs tools --follow
coda-sandbox stop tools
```

Normal `run` remains attached, preserves argument boundaries and propagates the
command's exit status. Background launch waits for namespace/protection setup
and reports immediate setup/command failures. It continues after the launching
terminal closes; persistence across logout follows the systemd user manager's
policy. It does not enable a boot service or change user lingering settings.

A systemd cgroup tracks descendants with a 2 GiB memory limit, 512-task limit and
200% CPU limit **per launch**. Background output is kept in private logs, bounded
to 4 MiB per launch and the most recent 32 logs. Logs do not require access to the
system journal. Multiple concurrent launches have separate resource limits;
these are not an aggregate quota for an entire environment or user.

Delete, clone, software activation and permission changes require the affected
environment to be idle. The controller shows active units/processes and asks
before requesting SIGTERM. If programs remain after 15 seconds, the operation
aborts without force-killing them. Saving a permission change therefore never
claims revocation while an old managed process is still allowed to run.

## Example: PostgreSQL with a separate client

Pathname Unix sockets under private HOME work across runs of the same name.
This example keeps PostgreSQL offline and disables its TCP listener. Peer
credentials authenticate clients sharing the named environment's UID.

```bash
coda-sandbox new database
coda-sandbox install database postgresql
coda-sandbox run database bash -c 'mkdir -p "$HOME/postgres-socket"; initdb -D "$HOME/postgres-data" --no-locale --encoding=UTF8 --auth-local=peer --auth-host=scram-sha-256'
coda-sandbox run --background database postgres -D /home/sandbox/postgres-data -k /home/sandbox/postgres-socket -h ''
coda-sandbox run database bash -c 'for attempt in $(seq 1 30); do pg_isready -h "$HOME/postgres-socket" && break; sleep 1; done; psql -h "$HOME/postgres-socket" -d postgres -c "SELECT 40+2"'
coda-sandbox logs database
coda-sandbox stop database
```

The database files remain for the next launch; run `initdb` only for a new data
directory. This server/client pattern was exercised in local QEMU. A later
`run database ... localhost` does **not** share the server's TCP namespace. Apps
requiring shared localhost or `/run` sockets need a shared runtime design in a
future iteration, or must run together under one managed `run` today.

## Storage, build and requirements

Fresh environments live under `~/.coda/sandboxes-v2/NAME`:

```text
metadata.json             current/previous generation and saved permissions
generations/ID/root/      package-managed software and package database
data/home/                private HOME and XDG configuration/user data
data/state/               XDG_STATE_HOME
data/cache/               XDG_CACHE_HOME
logs/                     bounded supervised background output
```

Use `--store /absolute/private/directory` before the command for a different
location. The store must be owned by the current user with mode 0700, and its
path cannot traverse symlinks. On installed Coda, home/data belong on persistent
storage. A live ISO's RAM overlay is a poor location for large package trees;
use a disposable disk for tests. There are no automatic migrations or reads of
legacy `~/.coda/sandbox` stores. Old `create`, `destroy`, `exec`, `--bind` and
`--no-home` interfaces are not aliases in this fresh-install implementation.

The host needs modern Linux with unprivileged user namespaces and cgroup v2,
working `newuidmap`/`newgidmap`, at least 65,536 nonoverlapping subordinate UIDs
and GIDs per user, a systemd user manager, bubblewrap, libalpm/pacman,
libseccomp, util-linux, xdg-dbus-proxy, nftables and slirp4netns. The core owns
these trusted management tools; app package installation never mutates the core.
The controller refuses sudo/root use. Public Arch trust and HTTPS mirrors must
be usable for package installation.

```bash
cd core/sandbox
go test ./...
cd ../..
scripts/install-sandbox.sh /path/to/image-root
scripts/qemu-sandbox-e2e.sh --iso /path/to/codalinux.iso
```

The installer builds `/usr/local/lib/codalinux/coda-sandbox` and the static
`coda-sandbox-init` policy gate, plus `/usr/local/bin/coda-sandbox`. Build headers
for libalpm/libseccomp and a C compiler are required. The controller links to the
core's libalpm ABI; a future core with a changed ABI must rebuild it and validate
startup before activation. The QEMU runner uses a newly created qcow2 disk,
provisions official packages inside the guest, and saves phase logs under `out/`.

Important remaining limits:

- Private writable data and package candidates currently have no enforced disk
  or inode quotas. A sandbox can fill shared persistent storage. Generation and
  log retention bounds reduce growth but do not solve this security/reliability
  issue. Check available space; do not treat this as a disk-exhaustion boundary.
- Package candidates need temporary space in addition to current/previous
  generations. Launch control records are retained under `.work`; SIGKILL or
  power loss can also leave unpublished candidates there. Automatic stale-work
  cleanup/recovery is not implemented.
- Persistent writable paths are private HOME and XDG state/cache. Software that
  requires a writable system `/etc`, `/usr` or arbitrary `/var/lib` service path
  needs explicit application configuration/support; installing its package does
  not make a conventional host daemon layout work automatically.
- Filesystem changes made by applications, including database migrations, are
  not transactionally rolled back with software. Package-defined services are
  not started automatically. GUI/browser compatibility and physical hardware
  device behavior need further coverage.
- The runtime shares the host kernel. Seccomp blocks selected dangerous calls
  and terminal injection, but is not a complete per-application syscall allowlist.
  Nested user namespaces remain available for application-internal sandboxing.
