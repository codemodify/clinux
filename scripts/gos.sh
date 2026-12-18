#!/usr/bin/env bash
# Runs Go Script (gos) for clinux's scripts: scripts/gos.sh scripts/try-vm.gos start
#
# alinux's scripts/gos.sh makes it; ALINUX is the alinux folder, by default next to this
# repository.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
exec "$(realpath "${ALINUX:-$root/../alinux}")/scripts/gos.sh" "$@"
