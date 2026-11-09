#!/usr/bin/env bash
# Boot-selection fixtures: optional desktop, no runtime merge or global pointer.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/bin" "$work/data/desktop-generations/good/root/usr"
cat >"$work/bin/cat" <<'EOF'
#!/usr/bin/env bash
if [[ "$1" == /proc/cmdline ]]; then printf '%s\n' "${CODA_TEST_CMDLINE:-}"; else exec /usr/bin/cat "$@"; fi
EOF
cat >"$work/bin/findmnt" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "${CODA_TEST_MOUNT:-}"
EOF
cat >"$work/bin/systemctl" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"$CODA_TEST_LOG"
EOF
cat >"$work/bin/mount" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' 'late mount forbidden' >&2
exit 98
EOF
chmod +x "$work/bin/"*
export PATH="$work/bin:$PATH" CODA_DATA_DIR="$work/data" CODA_TEST_LOG="$work/calls"
: >"$CODA_TEST_LOG"
CODA_TEST_CMDLINE='' "$root/scripts/coda-desktop-mount"
[[ ! -s "$CODA_TEST_LOG" ]]
if CODA_TEST_CMDLINE='coda.desktop=../../escape' "$root/scripts/coda-desktop-mount"; then exit 1; fi
CODA_TEST_CMDLINE='coda.desktop=missing' "$root/scripts/coda-desktop-mount"
[[ ! -s "$CODA_TEST_LOG" ]]
if CODA_TEST_CMDLINE='coda.desktop=good' CODA_TEST_MOUNT='lowerdir=/wrong' "$root/scripts/coda-desktop-mount"; then exit 1; fi
CODA_TEST_CMDLINE='coda.desktop=good' CODA_TEST_MOUNT="lowerdir=$work/data/desktop-generations/good/root/usr:/usr" "$root/scripts/coda-desktop-mount"
grep -qx 'start --no-block greetd.service' "$CODA_TEST_LOG"
printf '%s\n' 'Desktop generation selection tests passed'
