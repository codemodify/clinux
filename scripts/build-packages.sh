#!/usr/bin/env bash
# Build CodaLinux's own packages, which baselinelinux signs and adds to its own.
#
#   scripts/build-packages.sh [VERSION]
#   ../baselinelinux/scripts/build-iso.sh --distro distro.json --packages build/packages
#
# Runs as an ordinary user on an up-to-date Arch system. Output: build/packages, or
# CODA_PACKAGES.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
version="${1:-0.1.$(git -C "$root" rev-list --count HEAD)}"
[[ "$version" =~ ^[0-9][0-9.]*$ ]] || { echo "build-packages: invalid version $version" >&2; exit 2; }
build="$root/build"
packages="${CODA_PACKAGES:-$build/packages}"
mkdir -p "$build/sources" "$packages"

# The desktop builds against the local goframework and Baseline until they are published.
framework="${GOFRAMEWORK:-$HOME/go/src/goframework.io}"
baseline="$(realpath "${BASELINE:-$root/../baselinelinux}")"
rm -f "$root/settings/go.work" "$root/installer/go.work"  # they may name another copy of Baseline
python3 "$framework/tools/app-workspace.py" "$root/settings" >/dev/null
python3 "$framework/tools/app-workspace.py" "$root/installer" >/dev/null
python3 "$framework/tools/app-workspace.py" "$root/window-manager" >/dev/null
(cd "$root/settings" && go work use "$baseline/system-config")
(cd "$root/installer" && go work use "$baseline/system-config" "$baseline/installer")

work="$(mktemp -d "$build/makepkg.XXXXXX")"
trap 'chmod -R u+rwX "$work"; rm -rf "$work"' EXIT
mkdir "$work/out"

# Commander is worked on elsewhere. These commits were tested together on this desktop;
# move them together, and test again.
declare -A commander=(
  [commander]=278fe65 [commander-gui]=7f7d33e [commander-tui]=d53e154
)
apps="${COMMANDER:-$root/..}"
export COMMANDER_SOURCE="$work/src/github.com/codemodify"
for name in "${!commander[@]}"; do
  mkdir -p "$COMMANDER_SOURCE/$name"
  git -C "$apps/$name" archive "${commander[$name]}" | tar -x -C "$COMMANDER_SOURCE/$name"
  python3 "$framework/tools/app-workspace.py" "$COMMANDER_SOURCE/$name" >/dev/null
done
COMMANDER_VERSION="$(for name in "${!commander[@]}"; do
  git -C "$apps/$name" log -1 --format=%cd --date=format:%Y.%m.%d.%H%M "${commander[$name]}"
done | sort | tail -1)"
export COMMANDER_VERSION

for name in codalinux-desktop codalinux-installer commander; do
  mkdir "$work/$name"
  cp "$root/packaging/$name/PKGBUILD" "$work/$name/"
  (cd "$work/$name" && CODA_SOURCE="$root" CODA_VERSION="$version" SRCDEST="$build/sources" PKGDEST="$work/out" \
    BUILDDIR="$work/tmp" PACKAGER='CodaLinux development' PKGEXT=.pkg.tar.zst makepkg --nodeps --noconfirm)
done

rm -f "$packages"/*
mv "$work/out"/*.pkg.tar.zst "$packages/"
printf 'CodaLinux packages %s: %s\n' "$version" "$packages"
