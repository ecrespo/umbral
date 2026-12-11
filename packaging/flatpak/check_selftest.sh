#!/usr/bin/env bash
# Proves packaging/flatpak/check.sh rejects broken Flatpak bundles (T-PKG-11, REQ-PKG-012).
#
#   packaging/flatpak/check_selftest.sh PATH_TO_FLATPAK_BUNDLE
set -euo pipefail

bundle="${1:?usage: check_selftest.sh PATH_TO_FLATPAK_BUNDLE}"
here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"

if ! command -v flatpak >/dev/null 2>&1 || ! command -v ostree >/dev/null 2>&1; then
  bundle_abs="$(realpath "$bundle")"
  docker build -q -t umbral-flatpak-build "$here" >/dev/null
  docker run --rm \
    -v "$root:/src:ro" \
    -v "$(dirname "$bundle_abs"):/in-flatpak:ro" \
    -u "$(id -u):$(id -g)" \
    umbral-flatpak-build \
    /src/packaging/flatpak/check_selftest.sh "/in-flatpak/$(basename "$bundle_abs")"
  exit 0
fi

ID="io.github.ecrespo.Umbral"
"$here/check.sh" "$bundle" >/dev/null || { echo "flatpak selftest: good bundle failed" >&2; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
src_repo="$work/src-repo"
ostree init --repo="$src_repo" --mode=bare-user >/dev/null
flatpak build-import-bundle "$src_repo" "$bundle" >/dev/null
ref="$(ostree refs --repo="$src_repo" | head -1)"
ref_arch="$(printf '%s' "$ref" | cut -d/ -f3)"

failed=0
mutant() {
  local name="$1" edit="$2"
  rm -rf "$work/m" "$work/m-repo" "$work/m.flatpak"
  ostree checkout --repo="$src_repo" --user-mode "$ref" "$work/m"
  ( cd "$work/m" && eval "$edit" )
  ostree init --repo="$work/m-repo" --mode=archive >/dev/null
  flatpak build-export --disable-sandbox --arch="$ref_arch" "$work/m-repo" "$work/m" stable >/dev/null
  flatpak build-bundle --arch="$ref_arch" "$work/m-repo" "$work/m.flatpak" "$ID" stable >/dev/null
  if "$here/check.sh" "$work/m.flatpak" >/dev/null 2>&1; then
    echo "flatpak selftest: check.sh accepted mutant ($name)" >&2
    failed=1
  else
    echo "flatpak selftest: rejected $name"
  fi
}

mutant "missing 64 px icon" "rm files/share/icons/hicolor/64x64/apps/$ID.png"
mutant "altered symbolic icon" "echo '<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"16\" height=\"16\"/>' > files/share/icons/hicolor/symbolic/apps/$ID-symbolic.svg"
mutant "missing metainfo" "rm files/share/metainfo/$ID.metainfo.xml"
mutant "desktop Entry with wrong Exec" "sed -i 's/^Exec=.*/Exec=umbral-code/' files/share/applications/$ID.desktop"
mutant "missing umbral-desktop binary" "rm files/bin/umbral-desktop"

[[ $failed -eq 0 ]] || exit 1
echo "flatpak selftest: OK"
