#!/usr/bin/env bash
# Proves packaging/snap/check.sh rejects broken .snap packages (T-PKG-12, REQ-PKG-013).
#
#   packaging/snap/check_selftest.sh PATH_TO_SNAP
set -euo pipefail

snap_file="${1:?usage: check_selftest.sh PATH_TO_SNAP}"
here="$(cd "$(dirname "$0")" && pwd)"
ID="io.github.ecrespo.Umbral"

"$here/check.sh" "$snap_file" >/dev/null || { echo "snap selftest: good snap failed" >&2; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
failed=0

mutant() {
  local name="$1" edit="$2"
  rm -rf "$work/root" "$work/mutant.snap"
  unsquashfs -q -d "$work/root" "$snap_file"
  ( cd "$work/root" && eval "$edit" )
  mksquashfs "$work/root" "$work/mutant.snap" -noappend -noI -noD -noF -noX -all-root >/dev/null
  if "$here/check.sh" "$work/mutant.snap" >/dev/null 2>&1; then
    echo "snap selftest: check.sh accepted mutant ($name)" >&2
    failed=1
  else
    echo "snap selftest: rejected $name"
  fi
}

mutant "confinement strict instead of classic" "sed -i 's/^confinement: classic/confinement: strict/' meta/snap.yaml"
mutant "missing 64 px icon" "rm usr/share/icons/hicolor/64x64/apps/$ID.png"
mutant "altered meta/gui/icon.png" "printf 'bad' > meta/gui/icon.png"
mutant "missing umbrald app" "sed -i '/^  umbrald:/,+1d' meta/snap.yaml"
mutant "missing bin/umbral-desktop" "rm bin/umbral-desktop"
mutant "invalid desktop Exec" "sed -i 's/^Exec=.*/Exec=umbral-code/' meta/gui/umbral.desktop"

[[ $failed -eq 0 ]] || exit 1
echo "snap selftest: OK"
