#!/usr/bin/env bash
# Proves packaging/appimage/check.sh rejects broken AppImages (T-PKG-13, REQ-PKG-014).
#
#   packaging/appimage/check_selftest.sh PATH_TO_APPIMAGE
set -euo pipefail
export APPIMAGELAUNCHER_DISABLE=1

appimage="${1:?usage: check_selftest.sh PATH_TO_APPIMAGE}"
here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"

if ! command -v appimagetool >/dev/null 2>&1; then
  appimage_abs="$(realpath "$appimage")"
  docker build -q -t umbral-appimage-build "$here" >/dev/null
  docker run --rm \
    -v "$root:/src:ro" \
    -v "$(dirname "$appimage_abs"):/in-appimage:ro" \
    -u "$(id -u):$(id -g)" \
    umbral-appimage-build \
    /src/packaging/appimage/check_selftest.sh "/in-appimage/$(basename "$appimage_abs")"
  exit 0
fi

ID="io.github.ecrespo.Umbral"
"$here/check.sh" "$appimage" >/dev/null || { echo "appimage selftest: good AppImage failed" >&2; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
( cd "$work" && "$appimage" --appimage-extract >/dev/null )
mv "$work/squashfs-root" "$work/base"

failed=0
mutant() {
  local name="$1" edit="$2"
  rm -rf "$work/m" "$work/m.AppImage"
  cp -a "$work/base" "$work/m"
  ( cd "$work/m" && eval "$edit" )
  arch="${APPIMAGE_ARCH:-$(uname -m)}"
  runtime_opt=()
  if [[ -f "/opt/appimagetool/runtime-${arch}" ]]; then
    runtime_opt=(--runtime-file "/opt/appimagetool/runtime-${arch}")
  fi
  ARCH="$arch" appimagetool --no-appstream --comp zstd "${runtime_opt[@]}" "$work/m" "$work/m.AppImage" >/dev/null 2>&1 || {
    echo "appimage selftest: rejected $name (appimagetool refused)"
    return
  }
  chmod 0755 "$work/m.AppImage"
  if "$here/check.sh" "$work/m.AppImage" >/dev/null 2>&1; then
    echo "appimage selftest: check.sh accepted mutant ($name)" >&2
    failed=1
  else
    echo "appimage selftest: rejected $name"
  fi
}

mutant "missing bundled libffi.so.8" "rm usr/lib/libffi.so.8"
mutant "missing 64 px icon" "rm usr/share/icons/hicolor/64x64/apps/$ID.png"
mutant "altered root icon" "printf 'bad' > $ID.png"
mutant "missing usr/bin/umbral-desktop" "rm usr/bin/umbral-desktop"
mutant "invalid desktop Exec" "sed -i 's/^Exec=.*/Exec=umbral-code/' $ID.desktop"

[[ $failed -eq 0 ]] || exit 1
echo "appimage selftest: OK"
