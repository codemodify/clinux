#!/usr/bin/env bash
# Build the terminal sandbox controller; never change host packages.
set -euo pipefail
repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dest="${1:?usage: install-sandbox.sh DEST_ROOT}"
dest="$(realpath -m "$dest")"
pkg-config --exists libalpm libseccomp || { echo 'install-sandbox: libalpm/libseccomp build dependencies missing' >&2; exit 1; }
install -d "$dest/usr/local/lib/codalinux" "$dest/usr/local/bin"
(cd "$repo/core/sandbox" && CGO_ENABLED=1 go build -trimpath -o "$dest/usr/local/lib/codalinux/coda-sandbox" ./cmd/coda-sandbox)
(cd "$repo/core/sandbox" && CGO_ENABLED=0 go build -trimpath -o "$dest/usr/local/lib/codalinux/coda-sandbox-init" ./cmd/coda-sandbox-init)
install -m 0755 "$repo/scripts/coda-sandbox" "$dest/usr/local/bin/coda-sandbox"
chmod 0755 "$dest/usr/local/lib/codalinux/coda-sandbox"
chmod 0755 "$dest/usr/local/lib/codalinux/coda-sandbox-init"
