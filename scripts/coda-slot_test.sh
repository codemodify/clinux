#!/usr/bin/env bash
# Retired commands cannot mutate a disk or bypass health assessment.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
"$root/scripts/coda-slot" --help | grep -q retired
for command in install boot-test promote; do
  if "$root/scripts/coda-slot" "$command" >/dev/null 2>&1; then
    printf 'Retired slot command accepted: %s\n' "$command" >&2; exit 1
  fi
done
"$root/scripts/coda-install" --help | grep -q 'password-stdin'
if "$root/scripts/coda-install" --disk auto --yes >/dev/null 2>&1; then
  printf '%s\n' 'Installer accepted automatic disk selection' >&2; exit 1
fi
printf '%s\n' 'coda-slot retirement and installer boundary tests passed'
