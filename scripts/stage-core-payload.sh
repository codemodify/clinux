#!/usr/bin/env bash
# Stage Coda's own update, configuration and sandbox integration assets.
# Arch package files are installed by the transaction engine, not copied here.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dest="$(realpath -m "${1:?usage: stage-core-payload.sh DEST}")"
[[ "${dest}" != / ]] || { echo 'stage-core-payload: use a staging directory' >&2; exit 1; }
"${root}/scripts/install-system-config.sh" "${dest}" --core-only
"${root}/scripts/install-sandbox.sh" "${dest}"
"${root}/scripts/install-update.sh" "${dest}"
install -d "${dest}/usr/local/share/codalinux/packages" "${dest}/usr/local/lib/codalinux"
for name in base core-slot network sandbox desktop hardware; do
  install -m 0644 "${root}/packages/${name}.txt" "${dest}/usr/local/share/codalinux/packages/${name}.txt"
done
install -m 0755 "${root}/scripts/coda-install" "${dest}/usr/local/bin/coda-install"
install -m 0755 "${root}/scripts/coda-slot" "${dest}/usr/local/bin/coda-slot"
printf 'Staged Coda core tools at %s\n' "${dest}"
