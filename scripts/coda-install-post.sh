#!/usr/bin/env bash
# Fresh provisioning is an explicit phase of the generation installer.
set -euo pipefail
if [[ "${1:-}" == --help ]]; then
  printf '%s\n' 'Legacy post-install copying is retired. Use coda-install for a fresh generation installation.'
  exit 0
fi
printf '%s\n' 'coda-install-post: legacy live-root splitting/account resetting is retired; use coda-install.' >&2
exit 2
