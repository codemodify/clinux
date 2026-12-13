#!/usr/bin/env bash
# Build CodaLinux's own packages, which baselinelinux signs and adds to its own.
#
#   scripts/build-packages.sh [VERSION]
#   ../baselinelinux/scripts/build-iso.sh --distro distro.json --packages build/packages
#
# Runs as an ordinary user on an up-to-date Arch system: the title bar plugin is built
# against the Hyprland installed here. Output: build/packages.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
version="${1:-0.1.$(git -C "$root" rev-list --count HEAD)}"
[[ "$version" =~ ^[0-9][0-9.]*$ ]] || { echo "build-packages: invalid version $version" >&2; exit 2; }
build="$root/build"
mkdir -p "$build/sources" "$build/packages"

work="$(mktemp -d "$build/makepkg.XXXXXX")"
trap 'chmod -R u+w "$work"; rm -rf "$work"' EXIT
cp "$root/packaging/codalinux-desktop/PKGBUILD" "$work/"
mkdir "$work/out"
(cd "$work" && CODA_SOURCE="$root" CODA_VERSION="$version" SRCDEST="$build/sources" PKGDEST="$work/out" \
  BUILDDIR="$work/tmp" PACKAGER='CodaLinux development' PKGEXT=.pkg.tar.zst makepkg --nodeps --noconfirm)

rm -f "$build/packages"/*
mv "$work/out"/*.pkg.tar.zst "$build/packages/"
printf 'CodaLinux packages %s: %s\n' "$version" "$build/packages"
