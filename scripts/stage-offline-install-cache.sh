#!/usr/bin/env bash
# Freeze one signed Arch transaction into the ISO for offline fresh installs.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dest="${1:?usage: stage-offline-install-cache.sh DEST}"
package_list="${root}/install/system-packages.txt"
[[ -s "${package_list}" ]] || { echo "Missing generated package list: ${package_list}" >&2; exit 1; }

if [[ "${EUID}" -ne 0 && -z "${CODA_OFFLINE_IN_USERNS:-}" ]]; then
  if unshare --user --map-root-user true >/dev/null 2>&1; then
    exec unshare --user --map-root-user -- env CODA_OFFLINE_IN_USERNS=1 "$0" "$dest"
  fi
  echo "Offline package staging needs root or an available user namespace." >&2
  exit 1
fi

tmp="$(mktemp -d)"
trap 'rm -rf "${tmp}"' EXIT
mkdir -p "${tmp}/root" "${tmp}/db/local" "${tmp}/cache"
cat >"${tmp}/pacman.conf" <<'EOF'
[options]
Architecture = x86_64
ParallelDownloads = 5
DisableDownloadTimeout
DisableSandbox
SigLevel = Required DatabaseOptional
LocalFileSigLevel = Required
[core]
Include = /etc/pacman.d/mirrorlist
[extra]
Include = /etc/pacman.d/mirrorlist
EOF

mapfile -t packages < <(sed 's/#.*//' "${package_list}" | awk 'NF { print $1 }')
((${#packages[@]} >= 5)) || { echo "Offline package seed is unexpectedly small" >&2; exit 1; }
args=(--config "${tmp}/pacman.conf" --root "${tmp}/root" --dbpath "${tmp}/db"
      --cachedir "${tmp}/cache" --gpgdir /etc/pacman.d/gnupg
      --logfile "${tmp}/pacman.log" --noconfirm)
pacman "${args[@]}" -Sy
pacman "${args[@]}" -Sp --print-format '%l' "${packages[@]}" >"${tmp}/package-urls.txt"

# Reuse exact host-cache files when available; pacman fetches anything absent
# and retains the detached signatures required by the offline installer.
host_cache="$(pacman-conf CacheDir 2>/dev/null | head -n1 || true)"
python3 - "${tmp}/package-urls.txt" "${host_cache}" "${dest}/packages" "${tmp}/cache" <<'PY'
from pathlib import Path
from urllib.parse import urlparse
import shutil, sys

urls, host_text, previous_text, dest_text = sys.argv[1:]
dest = Path(dest_text)
for host in (Path(previous_text), Path(host_text)):
  if host.is_dir():
    for raw in Path(urls).read_text().splitlines():
        name = Path(urlparse(raw.strip()).path).name
        if not name:
            continue
        for suffix in ("", ".sig"):
            source = host / (name + suffix)
            target = dest / source.name
            if source.is_file() and not target.exists():
                shutil.copy2(source, target)
PY
pacman "${args[@]}" -Sw "${packages[@]}"

python3 - "${tmp}" "${dest}" <<'PY'
from hashlib import sha256
from pathlib import Path
from urllib.parse import urlparse
import json, shutil, sys

work, dest = map(Path, sys.argv[1:])
urls = work / "package-urls.txt"
names = []
for raw in urls.read_text().splitlines():
    name = Path(urlparse(raw.strip()).path).name
    if ".pkg.tar." not in name or name.endswith(".sig") or Path(name).name != name:
        raise SystemExit(f"invalid package URL in offline plan: {raw}")
    if name not in names:
        names.append(name)
if len(names) < 5:
    raise SystemExit("resolved offline package set is unexpectedly small")

staged = dest.parent / (dest.name + ".new")
if staged.exists():
    shutil.rmtree(staged)
(staged / "packages").mkdir(parents=True)
hashes = {}
for name in sorted(names):
    package = work / "cache" / name
    signature = Path(str(package) + ".sig")
    if not package.is_file() or not signature.is_file():
        raise SystemExit(f"signed offline artifact missing: {name}")
    hashes[name] = sha256(package.read_bytes()).hexdigest()
    shutil.copy2(package, staged / "packages" / name)
    shutil.copy2(signature, staged / "packages" / signature.name)

shutil.copy2(urls, staged / "package-urls.txt")
(staged / "archives.json").write_text(json.dumps(hashes, indent=2, sort_keys=True) + "\n")
repo_hashes = {}
for path in sorted((work / "db" / "sync").glob("*")):
    if path.is_file():
        repo_hashes[path.name] = sha256(path.read_bytes()).hexdigest()
(staged / "repositories.json").write_text(json.dumps(repo_hashes, indent=2, sort_keys=True) + "\n")
if dest.exists():
    shutil.rmtree(dest)
staged.rename(dest)
print(f"Staged {len(names)} signed packages for offline installation in {dest}")
PY
