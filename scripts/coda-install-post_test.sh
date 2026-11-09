#!/usr/bin/env bash
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$root/scripts/coda-install-post.sh" --help | grep -q retired
if "$root/scripts/coda-install-post.sh" --target / >/dev/null 2>&1; then
  printf '%s\n' 'Retired post-install mutation accepted' >&2; exit 1
fi
printf '%s\n' 'Legacy post-install entry refuses mutation'
