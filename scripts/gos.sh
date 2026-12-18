#!/usr/bin/env bash
# Runs Go Script (gos) for clinux's scripts: scripts/gos.sh scripts/try-vm.gos start
#
# gos is built into build/tools from the commit blinux ships (its scripts/layer.sh), and
# built again when that commit moves. GOS is the gos folder, BLINUX the blinux one; both
# are next to this repository by default. Bash, because it makes gos.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
blinux="$(realpath "${BLINUX:-$root/../blinux}")"
commit="$(sed -n 's/^gos_commit=//p' "$blinux/scripts/layer.sh")"
[[ -n "$commit" ]] || { echo "gos.sh: blinux's scripts/layer.sh names no gos commit" >&2; exit 1; }
tools="$root/build/tools"
if [[ ! -x "$tools/gos" || "$(cat "$tools/gos.commit" 2>/dev/null)" != "$commit" ]]; then
  work="$(mktemp -d)"
  trap 'rm -rf "$work"' EXIT
  git -C "$(realpath "${GOS:-$root/../gos}")" archive "$commit" | tar -x -C "$work"
  mkdir -p "$tools"
  (cd "$work" && GOWORK=off CGO_ENABLED=0 GOPROXY=off go build -o "$tools/gos.new" .)
  mv "$tools/gos.new" "$tools/gos"
  echo "$commit" >"$tools/gos.commit"
fi
exec "$tools/gos" "$@"
