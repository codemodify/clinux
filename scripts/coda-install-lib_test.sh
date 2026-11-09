#!/usr/bin/env bash
# Read-only layer inventory and retirement regression checks.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export CODA_PACKAGES_DIR="$root/packages"
source "$root/scripts/coda-install-lib.sh"
core="$(coda_core_package_names)"
for package in linux tmux iwd bubblewrap; do grep -qx "$package" <<<"$core"; done
if grep -Eq '^(hyprland|firefox|greetd)$' <<<"$core"; then
  printf '%s\n' 'Desktop/app seeds leaked into the terminal core' >&2; exit 1
fi
for fn in coda_clone_running_slot coda_promote_slot coda_boot_test_slot coda_create_user; do
  if declare -F "$fn" >/dev/null; then printf 'Retired mutation helper remains: %s\n' "$fn" >&2; exit 1; fi
done
printf '%s\n' 'Read-only layer inventory tests passed'
