#!/usr/bin/env bash
# Check staged executable modes against the archiso permissions manifest.
# Behavioral checks live in check-core.sh; QEMU exercises the installed system.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
failed=0
log_fail() { printf 'check-wrapper-modes: %s\n' "$*" >&2; failed=1; }

bins=(coda-ags coda-hypr-ws coda-hyprland coda-hyprlock coda-hyprpaper
      coda-wallpaper coda-install coda-slot coda-update coda-settings coda-sandbox
      coda-sync-desktop-from-host system-config system-configd system-config-apply
      system-config-report system-config-tui system-config-gui)
helpers=(coda-install-config.py coda-pacman-init.sh coda-install-post.sh
         coda-install-lib.sh coda-install-layout.py coda-install-ab.sh
         coda-install-split.py
         coda-sandbox coda-sandbox-init system-config-gui system-config-apply-launch)
paths=()
for bin in "${bins[@]}"; do paths+=("/usr/local/bin/${bin}"); done
for helper in "${helpers[@]}"; do paths+=("/usr/local/lib/codalinux/${helper}"); done
paths+=(/usr/lib/initcpio/hooks/coda-state /usr/lib/initcpio/install/coda-state
        /usr/share/codalinux/install/coda-install-lib.sh
        /usr/share/codalinux/install/coda-install-post.sh
        /root/customize_airootfs.sh)

# profiledef is repository-owned shell, also evaluated by mkarchiso.
declare -A file_permissions
source "${root}/archiso/profiledef.sh"
for path in "${paths[@]}"; do
  staged="${root}/archiso/airootfs${path}"
  [[ "${file_permissions[$path]:-}" == "0:0:755" ]] || log_fail "profiledef lacks 0:0:755 for ${path}"
  if [[ ! -f "${staged}" || ! -x "${staged}" ]]; then
    log_fail "missing staged executable ${path}"
  elif [[ "$(stat -c '%a' "${staged}")" != 755 ]]; then
    log_fail "staged executable mode must be 755: ${path}"
  fi
done

sources=(coda-ags coda-hypr-ws coda-hyprland coda-hyprlock coda-hyprpaper
  coda-wallpaper coda-install coda-slot coda-update coda-settings coda-sandbox
  coda-sync-desktop-from-host.sh system-config-gui system-config-apply-launch
  install-system-config.sh install-sandbox.sh install-update.sh)
for source_file in "${sources[@]}"; do
  source_path="${root}/scripts/${source_file}"
  if [[ ! -x "${source_path}" ]]; then
    log_fail "missing executable source scripts/${source_file}"
  elif [[ "$(head -n 1 "${source_path}")" == *python* ]]; then
    python3 -c 'import ast,sys; ast.parse(open(sys.argv[1]).read(), filename=sys.argv[1])' "${source_path}" || log_fail "invalid Python syntax scripts/${source_file}"
  elif ! bash -n "${source_path}"; then
    log_fail "invalid shell syntax scripts/${source_file}"
  fi
done

if ((failed)); then exit 1; fi
printf 'Staged executable modes and shell syntax OK.\n'
