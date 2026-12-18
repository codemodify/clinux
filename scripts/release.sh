#!/usr/bin/env bash
# Make a release of clinux: signed packages, the update channel and the installer image.
#
#   scripts/release.sh VERSION CHANNEL_URL
#
# Output, in build/release/VERSION (RELEASES names another folder than build/release):
#   channel/                     the update channel: publish it at CHANNEL_URL as it is
#   clinux-VERSION-x86_64.iso the installer image; machines it installs follow CHANNEL_URL
#   SHA256SUMS, SHA256SUMS.sig   checksums of both, signed with the same key as the packages
#   release.json                 the version, the channel, and the commit of every part
#
# Everything is signed with alinux's signing key. ALINUX_SIGNING_HOME names the GnuPG
# folder of the release key; without it the development key signs, which is for tests
# only. A release is made from committed work: RELEASE_DIRTY=1 allows changes that are not
# committed, for tests, and release.json says so.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
blinux="$(realpath "${BLINUX:-$root/../blinux}")"
alinux="$(realpath "${ALINUX:-$root/../alinux}")"
version="${1:-}" channel="${2:-}"
[[ "$version" =~ ^[0-9]+(\.[0-9]+)+$ ]] || { sed -n '2,4s/^# \{0,1\}//p' "$0" >&2; exit 2; }
[[ "$channel" =~ ^https?://[A-Za-z0-9.:/_-]+$ ]] || { echo "release: CHANNEL_URL is an http or https address" >&2; exit 2; }
out="${RELEASES:-$root/build/release}/$version"
[[ ! -e "$out" ]] || { echo "release: $out exists already" >&2; exit 1; }

dirty=false
for tree in "$root" "$blinux" "$alinux"; do
  if [[ -n "$(git -C "$tree" status --porcelain)" ]]; then
    [[ "${RELEASE_DIRTY:-}" == 1 ]] || { echo "release: $tree has changes that are not committed" >&2; exit 1; }
    dirty=true
  fi
done

key="$("$blinux/scripts/build-packages.sh" --print-key)"
mkdir -p "$out/channel"
python3 -I - "$root/distro.json" "$out/distro.json" "$channel" "$key" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
d["source"] = {"url": sys.argv[3], "key": sys.argv[4]}
open(sys.argv[2], "w").write(json.dumps(d, indent=2) + "\n")
PY

"$root/scripts/build-packages.sh" "$version"
"$blinux/scripts/build-iso.sh" --version "$version" --distro "$out/distro.json" --packages "$root/build/packages"

cp -a "$blinux/build/repository/." "$out/channel/"
iso="clinux-$version-x86_64.iso"
cp "$(ls -t "$blinux"/build/out/*.iso | head -1)" "$out/$iso"
(cd "$out" && sha256sum "$iso" channel/system.db.tar.gz >SHA256SUMS)
GNUPGHOME="${ALINUX_SIGNING_HOME:-$alinux/.dev-key}" gpg --batch --yes --local-user "$key" --detach-sign "$out/SHA256SUMS"
python3 -I - "$out/release.json" "$version" "$channel" "$key" "$dirty" "$root" "$blinux" "$alinux" <<'PY'
import json, subprocess, sys
path, version, channel, key, dirty, *trees = sys.argv[1:]
commit = lambda tree: subprocess.run(["git", "-C", tree, "rev-parse", "HEAD"], capture_output=True, text=True, check=True).stdout.strip()
release = {"version": version, "channel": channel, "key": key, "uncommitted_changes": dirty == "true",
           "commits": {"clinux": commit(trees[0]), "blinux": commit(trees[1]), "alinux": commit(trees[2])}}
open(path, "w").write(json.dumps(release, indent=2) + "\n")
PY
echo "release: $out"
