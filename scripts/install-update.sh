#!/usr/bin/env bash
# Build the update engine and install its boot integration into a staging root.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dest="${1:?usage: install-update.sh DEST}"
mod="${root}/core/update"
export GOTOOLCHAIN="${GOTOOLCHAIN:-local}"

command -v go >/dev/null || { echo 'install-update: Go is required' >&2; exit 1; }
install -d "${dest}/usr/local/bin" "${dest}/usr/lib/systemd/system" \
  "${dest}/usr/lib/initcpio/hooks" "${dest}/usr/lib/initcpio/install"
build_dir="$(mktemp -d)"
trap 'rm -rf "${build_dir}"' EXIT
(cd "${mod}" && CGO_ENABLED=0 go build -trimpath -o "${build_dir}/coda-update" ./cmd/coda-update)
install -m 0755 "${build_dir}/coda-update" "${dest}/usr/local/bin/coda-update"
for unit in coda-update-health.service coda-update-watchdog.service coda-update-watchdog.timer; do
  install -m 0644 "${mod}/systemd/${unit}" "${dest}/usr/lib/systemd/system/${unit}"
done
install -d "${dest}/usr/lib/systemd/system.conf.d"
install -m 0644 "${mod}/systemd/60-coda-watchdog.conf" \
  "${dest}/usr/lib/systemd/system.conf.d/60-coda-watchdog.conf"
for kind in hooks install; do
  install -m 0755 "${mod}/initcpio/${kind}/coda-state" \
    "${dest}/usr/lib/initcpio/${kind}/coda-state"
done
