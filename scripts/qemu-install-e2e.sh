#!/usr/bin/env bash
# Fresh Arch generations, real local verification and automatic boot confirmation.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
exec python3 "${root}/scripts/qemu-generation-e2e.py" "$@"
