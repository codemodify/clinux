#!/usr/bin/env bash
# Host-safe public-interface and transaction tests; no disks/network required.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
(cd "$root/core/update" && go test ./... && go build -o "$work/coda-update" ./cmd/coda-update)
"$work/coda-update" --help | grep -q 'local QEMU'
for option in --promote --slot --no-boot-test --from-iso; do
  if "$work/coda-update" core "$option" >"$work/out" 2>&1; then
    printf 'Retired unsafe interface accepted: %s\n' "$option" >&2; exit 1
  fi
done
CODA_UPDATE_ENGINE="$work/coda-update" "$root/scripts/coda-update" --help >/dev/null
printf '%s\n' 'coda-update interface and transaction tests passed'
