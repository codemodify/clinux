#!/usr/bin/env bash
# Read-only source/package inventory compatibility helpers.
# Disk writes, package transactions, boot selection and health live in core/update.
# The former clone/copy/shared-var/manual-promotion implementation is retired.

coda_log() { printf '%s: %s\n' "${CODA_INSTALL_LOG_PREFIX:-coda-install}" "$*"; }
coda_die() { coda_log "$*" >&2; exit 1; }
coda_need_root() { [[ $EUID -eq 0 ]] || coda_die 'run as root'; }
coda_find_packages_dir() {
  local p
  for p in "${CODA_PACKAGES_DIR:-}" /usr/local/share/codalinux/packages /usr/share/codalinux/packages "$(cd "$(dirname "${BASH_SOURCE[0]}")/../packages" 2>/dev/null && pwd)"; do
    [[ -n "$p" && -f "$p/base.txt" && -f "$p/core-slot.txt" ]] && { printf '%s' "$p"; return 0; }
  done
  return 1
}
coda_read_package_names() {
  [[ -f "$1" ]] || return 0
  sed -e 's/#.*//' -e '/^[[:space:]]*$/d' "$1"
}
coda_core_package_names() {
  local dir file
  dir="$(coda_find_packages_dir)" || return 1
  for file in base core-slot network sandbox; do coda_read_package_names "$dir/$file.txt"; done | awk '!seen[$0]++'
}
coda_desktop_package_names() {
  local dir file
  dir="$(coda_find_packages_dir)" || return 1
  for file in desktop hardware; do coda_read_package_names "$dir/$file.txt"; done | awk '!seen[$0]++'
}
coda_core_wrapper_names() {
  printf '%s\n' coda-install coda-update coda-sandbox system-config system-configd system-config-apply system-config-report system-config-tui
}
coda_session_wrapper_names() {
  printf '%s\n' coda-hyprland coda-ags coda-hypr-ws coda-hyprlock coda-hyprpaper coda-wallpaper coda-settings ags astal system-config-gui
}
