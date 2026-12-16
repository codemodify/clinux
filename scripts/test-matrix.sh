#!/usr/bin/env bash
# The tests every release must pass, each on a disposable machine of its own, one after
# the other:
#
#   3d       a 3D graphics card, an encrypted disk, a fresh installation
#   plain    a plain graphics card, a disk without encryption, a fresh installation
#   update   the release before, installed on an encrypted disk with Secure Boot,
#            updated from its update channel to the new release, then used
#
#   scripts/test-matrix.sh [NAME...]     all three, or the ones named
#
# It makes a test release of the current work (scripts/release.sh, with changes that are
# not committed), whose channel is the address the test serves it at. The release before
# is the one the last passing run tested; on the first run, one more release is made from
# the same work, with a lower version. Test releases are kept in build/matrix/releases,
# only the last two. Results: build/matrix/<run>/, with a log and the pictures of each
# test, and summary.txt.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
capped=/home/user/go/src/goframework.io/tools/capped.sh
runs=("$@")
((${#runs[@]})) || runs=(3d plain update)
channel="$(python3 -I -c 'import importlib.util as u, sys
s = u.spec_from_file_location("t", sys.argv[1]); m = u.module_from_spec(s); s.loader.exec_module(m); print(m.CHANNEL_URL)' "$root/scripts/qemu-desktop-test.py")"
stamp() { echo "0.1.$(git -C "$root" rev-list --count HEAD).$(date -u +%Y%m%d%H%M%S)"; }
export RELEASES="$root/build/matrix/releases"
release() { RELEASE_DIRTY=1 "$capped" -m 10G "$root/scripts/release.sh" "$1" "$channel" >"$2" 2>&1 || { tail -20 "$2" >&2; exit 1; }; }

out="$root/build/matrix/$(date -u +%Y%m%d-%H%M%S)"
mkdir -p "$out"
before="$RELEASES/before"
if [[ " ${runs[*]} " == *" update "* && ! -e "$before" ]]; then
  version="$(stamp)"
  echo "test-matrix: making the release before, $version"
  release "$version" "$out/release-before.log"
  ln -sfn "$version" "$before"
  sleep 1
fi
version="$(stamp)"
echo "test-matrix: making the release to test, $version"
release "$version" "$out/release.log"
new="$RELEASES/$version"

failed=0
for run in "${runs[@]}"; do
  case "$run" in
    3d) args=(--iso "$new/codalinux-$version-x86_64.iso" --card 3d) ;;
    plain) args=(--iso "$new/codalinux-$version-x86_64.iso" --disk plain) ;;
    update) args=(--iso "$(ls "$before"/codalinux-*.iso)" --channel "$new/channel" --secure-boot) ;;
    *) echo "test-matrix: no test named $run" >&2; exit 2 ;;
  esac
  echo "test-matrix: $run"
  if "$capped" -m 10G python3 "$root/scripts/qemu-desktop-test.py" --out "$out/$run" "${args[@]}" >"$out/$run.log" 2>&1; then
    result=passed
  else
    result=failed failed=1
  fi
  echo "$run: $result" | tee -a "$out/summary.txt"
done
# A release that passed all three is the release before for the next run.
if ((!failed)) && ((${#runs[@]} == 3)); then
  ln -sfn "$version" "$before"
fi
for old in "$RELEASES"/*; do
  [[ "$old" == "$before" || "$old" == "$new" || "$old" -ef "$before" ]] || rm -rf "$old"
done
echo "test-matrix: $out/summary.txt"
exit "$failed"
