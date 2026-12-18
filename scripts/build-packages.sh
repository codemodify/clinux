#!/usr/bin/env bash
# Build clinux's own packages, which alinux's build (through blinux's) signs and adds
# to the layers'.
#
#   scripts/build-packages.sh [VERSION]
#   ../blinux/scripts/build-iso.sh --distro distro.json --packages build/packages
#
# Runs as an ordinary user on an up-to-date Arch system. Output: build/packages, or
# CLINUX_PACKAGES.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
version="${1:-0.1.$(git -C "$root" rev-list --count HEAD)}"
[[ "$version" =~ ^[0-9][0-9.]*$ ]] || { echo "build-packages: invalid version $version" >&2; exit 2; }
build="$root/build"
packages="${CLINUX_PACKAGES:-$build/packages}"
mkdir -p "$build/sources" "$packages"

# The desktop builds against the local goframework and alinux until they are published.
framework="${GOFRAMEWORK:-$HOME/go/src/goframework.io}"
alinux="$(realpath "${ALINUX:-$root/../alinux}")"
rm -f "$root/settings/go.work" "$root/installer/go.work"  # they may name another copy of alinux
python3 "$framework/tools/app-workspace.py" "$root/settings" >/dev/null
python3 "$framework/tools/app-workspace.py" "$root/installer" >/dev/null
python3 "$framework/tools/app-workspace.py" "$root/window-manager" >/dev/null
(cd "$root/settings" && go work use "$alinux/system-config")
(cd "$root/installer" && go work use "$alinux/system-config" "$alinux/installer")

work="$(mktemp -d "$build/makepkg.XXXXXX")"
trap 'chmod -R u+rwX "$work"; rm -rf "$work"' EXIT
mkdir "$work/out"

# Go Script runs the packaging scripts. It is built here from the commit blinux ships.
blinux="$(realpath "${BLINUX:-$root/../blinux}")"
gos_commit="$(sed -n 's/^gos_commit=//p' "$blinux/scripts/layer.sh")"
[[ -n "$gos_commit" ]] || { echo "build-packages: blinux's scripts/layer.sh names no gos commit" >&2; exit 1; }
mkdir -p "$work/gos" "$work/bin"
git -C "$(realpath "${GOS:-$root/../gos}")" archive "$gos_commit" | tar -x -C "$work/gos"
(cd "$work/gos" && GOWORK=off CGO_ENABLED=0 GOPROXY=off go build -o "$work/bin/gos" .)
export PATH="$work/bin:$PATH"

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

# File Explorer is worked on elsewhere too: this commit was tested on this desktop.
file_explorer=5bb675b
export FILE_EXPLORER_SOURCE="$work/src/github.com/codemodify/file-explorer"
mkdir -p "$FILE_EXPLORER_SOURCE"
git -C "$apps/file-explorer" archive "$file_explorer" | tar -x -C "$FILE_EXPLORER_SOURCE"
python3 "$framework/tools/app-workspace.py" "$FILE_EXPLORER_SOURCE" >/dev/null
# R886 (a window comes forward with the caller's activation token) is on goframework's
# r886-activate branch until the release after v0.0.7: File Explorer builds against it.
declare -A r886=(
  [desktop-ui]=2b8d757 [desktop-ui-platform-wayland]=095d149 [desktop-ui-platform-x11]=358f6b8
)
for name in "${!r886[@]}"; do
  mkdir -p "$work/goframework/$name"
  git -C "$framework/$name" archive "${r886[$name]}" | tar -x -C "$work/goframework/$name"
  (cd "$FILE_EXPLORER_SOURCE" && go work edit -dropuse="$framework/$name" -use="$work/goframework/$name")
done
FILE_EXPLORER_VERSION="$(git -C "$apps/file-explorer" log -1 --format=%cd --date=format:%Y.%m.%d.%H%M "$file_explorer")"
export FILE_EXPLORER_VERSION

# The Terminal is worked on elsewhere too: this commit was tested on this desktop.
terminal=3fae249
export TERMINAL_SOURCE="$work/src/github.com/codemodify/terminal"
mkdir -p "$TERMINAL_SOURCE"
git -C "$apps/terminal" archive "$terminal" | tar -x -C "$TERMINAL_SOURCE"
python3 "$framework/tools/app-workspace.py" "$TERMINAL_SOURCE" >/dev/null
TERMINAL_VERSION="$(git -C "$apps/terminal" log -1 --format=%cd --date=format:%Y.%m.%d.%H%M "$terminal")"
export TERMINAL_VERSION

# The other apps of the goframework suite, the default apps, are worked on elsewhere too.
# Each is built from its commit by its own build-all.sh, and packed from its App Katalog
# manifest (packaging/suite). The office apps build with office-shared beside them.
# Move a commit, and test the app again on this desktop.
declare -A suite=(
  [comms-chat-lan]=3a231a4 [comms-chat-team]=e0a0a34 [comms-mail]=eaf109c
  [media-player-image]=f4c8a01 [media-player-music]=7a120c8 [media-player-podcast]=9994862
  [media-player-video]=fb1e1b4 [office-calculator]=7542f9c [office-documents]=b5b3494
  [office-present]=5bfb66e [office-sheets]=3aa927c [secretvault]=2ab0fbb
)
declare -A libraries=([office-shared]=2c69477)
export SUITE_SOURCE="$work/suite"
for name in "${!suite[@]}" "${!libraries[@]}"; do
  mkdir -p "$SUITE_SOURCE/$name"
  git -C "$apps/$name" archive "${suite[$name]:-${libraries[$name]}}" | tar -x -C "$SUITE_SOURCE/$name"
done

for name in clinux-desktop clinux-installer commander file-explorer terminal; do
  mkdir "$work/$name"
  cp "$root/packaging/$name/PKGBUILD" "$work/$name/"
  (cd "$work/$name" && CLINUX_SOURCE="$root" CLINUX_VERSION="$version" SRCDEST="$build/sources" PKGDEST="$work/out" \
    BUILDDIR="$work/tmp" PACKAGER='clinux development' PKGEXT=.pkg.tar.zst makepkg --nodeps --noconfirm)
done

for name in "${!suite[@]}"; do
  python3 "$framework/tools/app-workspace.py" "$SUITE_SOURCE/$name" >/dev/null
  # A module inside the app (a gui/ with a go.mod of its own) joins its workspace.
  (cd "$SUITE_SOURCE/$name" && find . -mindepth 2 -name go.mod -not -path './e2e/*' -printf '%h\n' | xargs -r go work use)
  mkdir "$work/$name"
  cp "$root/packaging/suite/PKGBUILD" "$work/$name/"
  app_version="$(git -C "$apps/$name" log -1 --format=%cd --date=format:%Y.%m.%d.%H%M "${suite[$name]}")"
  (cd "$work/$name" && CLINUX_SOURCE="$root" SUITE_APP="$name" SUITE_VERSION="$app_version" SRCDEST="$build/sources" PKGDEST="$work/out" \
    BUILDDIR="$work/tmp" PACKAGER='clinux development' PKGEXT=.pkg.tar.zst makepkg --nodeps --noconfirm)
done

rm -f "$packages"/*
mv "$work/out"/*.pkg.tar.zst "$packages/"
printf 'clinux packages %s: %s\n' "$version" "$packages"
