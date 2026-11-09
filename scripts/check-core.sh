#!/usr/bin/env bash
# Host-safe unit and fixture tests. No disk formatting or host package changes.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
for module in update sandbox system-config; do
  printf 'Testing core/%s\n' "${module}"
  (cd "${root}/core/${module}" && go test ./...)
done
for test in coda-install-layout_test.py coda-install-split_test.py; do
  python3 "${root}/scripts/${test}"
done
for test in coda-install-lib_test.sh coda-slot_test.sh coda-update_test.sh \
            coda-desktop-mount_test.sh coda-install-post_test.sh \
            coda-sync-desktop-from-host_test.sh; do
  bash "${root}/scripts/${test}"
done
