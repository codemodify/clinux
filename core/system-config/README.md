# system-config

Greenfield Coda **core** settings stack (Go). Architecture: [architecture.md — system-config](../../architecture.md#system-config).

Clients read/stage settings through the per-user **`system-configd`**. Applying prepares a validated plan: the original client executes session actions as its own user and sends machine actions directly to the root executor. The executor authenticates socket peer PID/UID and checks polkit for each request; the model daemon cannot impersonate the client. Report never writes configuration. Coda retains systemd-networkd + iwd + resolved, PipeWire and BlueZ. Existing Hyprland/greetd/GUI integration is a prototype; Commander/worldR work is deferred.

Core installation: `scripts/install-system-config.sh DEST --core-only` builds the CLI, existing TUI and backends without graphical build dependencies. User D/report units start at the user manager's `default.target`; the root executor starts at `multi-user.target` and serves `/run/coda-system-config/apply.sock`. Its directory is root-owned. Per-user model/report sockets remain private under `$XDG_RUNTIME_DIR/coda`.

Machine changes require an administrator from `wheel`, using polkit with a graphical agent or the client's fallback `pkttyagent`. No account is selected from `/run/user`. Root writes retain root ownership; session settings execute unprivileged. Policy is in `policy/`. Core recovery must also expose ordinary `systemctl`, `journalctl`, `networkctl`, `resolvectl` and `iwctl`; these do not require Coda's future interfaces.

For Wi-Fi, use `system-config wifi connect wlan0 'SSID'` for a protected password prompt; add `--open` or `--hidden` as appropriate. `system-config set PATH -` reads JSON from stdin. Credentials in command arguments are rejected and ordinary model/watch replies omit secrets. iwd profiles are stored with mode 0600; credentials never appear in the spawned `iwctl` arguments.

## Build

Needs Go 1.22+ (Arch `go`). Tests and helper binaries stay `CGO_ENABLED=0`. **`system-config-gui` must be `CGO_ENABLED=1`** — uitoolkit Wayland/X11 backends are Linux+CGO; CGO off falls through to offscreen (process lives, no window). ISO/install builds use `scripts/install-system-config.sh`, which refuses a static/headless GUI. The `/usr/local/bin/system-config-gui` wrapper prefers Wayland and defaults `UITK_PAINT=cpu` (virtio-gpu EGL often fails; wl_shm is the v1 path).

```bash
cd core/system-config
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go build -o bin/ ./cmd/system-configd ./cmd/system-config-apply \
  ./cmd/system-config-report ./cmd/system-config ./cmd/system-config-tui
CGO_ENABLED=1 go build -o bin/ ./cmd/system-config-gui
ldd bin/system-config-gui | grep wayland
```

`system-config-gui` uses [`github.com/codemodify/uitoolkit@dev`](https://github.com/codemodify/uitoolkit) (v0.19.x is enough). Composed prefs shell: app-level Unix socket + JSON-lines client, two-pane `Splitter` + `ListView` rail, **per-section Apply** (dirty vs that page’s baseline), `TableView` for devices (capped), `Slider`/`NumberField` for display scale. No PrefsPage/NavRail in the toolkit. Gaps: [`docs/uitoolkit-gaps.md`](docs/uitoolkit-gaps.md). Headless (`-headless` / `-screenshot` only):

```bash
go run ./cmd/system-config-gui -headless
```

The full live/install build additionally ships the prototype GUI; a core-only build omits it. Guest smoke stays host-refused (`--guest` + `ID=codalinux`).

## Run order (user session)

The normal installed system starts the services automatically. For development, start the unprivileged model/report processes as the same user; the machine executor requires a correctly installed root service and policy.

```bash
export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/tmp/coda-run}"
mkdir -p "$XDG_RUNTIME_DIR/coda"

./bin/system-configd &
./bin/system-config-report &
# Machine apply runs through system-config-apply.service, never a user-owned socket.

# report RPC server also watches udev by default. --once pushes and exits.
./bin/system-config-report --once
./bin/system-config-report --watch      # watch only
./bin/system-config-report --no-watch   # scan socket only

./bin/system-config refresh display
./bin/system-config get display
./bin/system-config set display '{"outputs":[{"name":"Virtual-1","scale":2}]}'
./bin/system-config apply display
./bin/system-config get network
./bin/system-config get audio
./bin/system-config get bluetooth
./bin/system-config get input
./bin/system-config get datetime
./bin/system-config get locale
./bin/system-config get devices.usb
./bin/system-config get hardware.dmi
./bin/system-config get session
./bin/system-config get power
./bin/system-config get printers
./bin/system-config get users
./bin/system-config get storage
./bin/system-config watch display
./bin/system-config watch display --follow
./bin/system-config-tui -dump
./bin/system-config-tui            # TTY: every KnownPath, per-section Apply
```

`apply display` needs Hyprland (`hyprctl`). Session operations run in the original unprivileged client and discover only its own session. Report uses the same per-user discovery so `refresh display` fills `observed.outputs`. Eval form is `hl.monitor({ output = "NAME", ... })` — not `name=`, not `keyword`.

## QEMU guest smoke (never the host)

[`scripts/guest-smoke.sh`](scripts/guest-smoke.sh) is for a **live CodaLinux QEMU guest only**. It refuses unless `--guest` and `/etc/os-release` is `ID=codalinux`. Do not run it on the build host.

```bash
# inside the guest, binaries on PATH
./scripts/guest-smoke.sh --guest
```

That starts missing D/report processes as the graphical user, requires the installed root executor service, then `refresh display` (expect `Virtual-1`), `set` scale 2, `apply`, and checks `hyprctl -j monitors` scale.

Full guest e2e (every KnownPath refresh, safe applies only), in a disposable QEMU guest:

```bash
./scripts/guest-e2e-all.sh --guest
# Also acquire official packages and exercise a fresh named sandbox:
./scripts/guest-e2e-all.sh --guest --sandbox
```

Prints a PASS/FAIL table and exits non-zero on any fail. Never suspends/hibernates.
Machine applies require normal administrator authentication. The opt-in sandbox
check runs `coda-sandbox --yes new/run/del` as the session user with a unique
fixture name. It needs network, writable storage, subordinate IDs and a working
user manager. Once enabled, missing prerequisites, package failures and runtime
failures are FAIL, not skipped coverage. Use the dedicated
[`qemu-sandbox-e2e.sh`](../../scripts/qemu-sandbox-e2e.sh) for isolation and
permission tests.

`sudo python3 /usr/local/share/codalinux/system-config/guest-auth-check.py --guest` is a separate disposable-QEMU-only terminal/authentication check. It creates and removes two fixture accounts, drives the real CLI text agent and PAM password prompt, and checks denied writes, socket isolation and root ownership. It restores the locale file. These checks do not establish complete security or hardware coverage.

## Binaries

| Binary | Role |
| --- | --- |
| `system-configd` | Unprivileged control plane (desired + observed, plans) |
| `system-config-apply` | Privileged executor (original client identity + per-request polkit) |
| `system-config-report` | Inventory → observed (udev/sysfs/DMI + `hyprctl -j monitors`) |
| `system-config` | CLI → model; authenticated machine apply |
| `system-config-tui` | Terminal Settings → D (every KnownPath; per-section Apply) |
| `system-config-gui` | Settings GUI (composed ListView prefs shell) → D |

## Protocol

JSON lines on a Unix socket. Peer-cred (SO_PEERCRED) restricts connections to the same uid (and root). Model ops: `get`, `set`, `watch`, `refresh` (ask report), `apply` (prepare plan), `applied` (refresh after execution). The separate root socket accepts `exec` only; all machine requests require authorization.

**watch:** default is one snapshot (same fields as `get`) plus a note. The connection stays request/response so CLI `watch` then `set` still works. `data: {"follow":true}` holds the connection and writes further JSON-line responses when D’s store changes — typically `put-observed` from report (udev/netlink + the existing slow poll). Identical re-pushes are not emitted. `timeout_ms` ends the stream. Empty path / `submodels` watches every KnownPath. CLI: `system-config watch display --follow`. TUI uses follow to refresh a clean section live.

**TUI:** `system-config-tui` is a stdlib + `x/sys` terminal UI (no extra TUI module; CGO off). Every KnownPath is a page (refresh / get / edit; Apply only when that section is dirty vs its baseline). Observe-only paths have no Apply. Non-TTY or `-dump` prints the path list. Clients share the original-caller apply path described above.

**Paths:** `display` `network` `audio` `bluetooth` `input` `datetime` `locale` `session` `power` `printers` `users` `storage` `devices.summary` `devices.pci` `devices.usb` `hardware.dmi`

**Apply allowlist:** `display.scale` `display.mode` `display.position` `network.iface.enable` `network.iface.method` `network.wifi.connect` `network.wifi.disconnect` `network.airplane` `audio.default.sink` `audio.default.source` `audio.volume` `audio.mute` `bluetooth.power` `bluetooth.scan` `bluetooth.pair` `bluetooth.connect` `bluetooth.disconnect` `bluetooth.trust` `input.keymap` `input.kb_layout` `input.pointer.speed` `input.pointer.natural_scroll` `input.touchpad.tap` `datetime.timezone` `datetime.ntp` `datetime.time` `locale.lang` `locale.keymap` `session.lock` `power.suspend` `power.hibernate` `power.brightness` `power.lid` `printers.default` `printers.enable` `users.shell` `storage.mount` `storage.unmount`

`datetime.ntp` uses `timedatectl set-ntp`. Installed generations use persistent configuration over immutable core defaults. The adapter retains a runtime fallback for older read-only prototype layouts; that fallback does not persist across reboot.

Reboot/poweroff are **not** allowlisted. Desktop Settings is `system-config-gui` only (`coda-settings` is hidden). D/report refuse uid 0.

Display eval stays `hl.monitor({ output = "NAME", ... })`. Hyprland/PipeWire tools use session discovery (`internal/hyprsession`). Remaining work: [`docs/ROADMAP.md`](docs/ROADMAP.md).
