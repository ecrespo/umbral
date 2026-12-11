#!/usr/bin/env bash
# Verifies a built Umbral-*-x86_64.AppImage (T-PKG-13, REQ-PKG-014).
#
#   packaging/appimage/check.sh PATH_TO_APPIMAGE
set -euo pipefail
export APPIMAGELAUNCHER_DISABLE=1

appimage="${1:?usage: check.sh PATH_TO_APPIMAGE}"
[[ -f "$appimage" ]] || { echo "appimage: $appimage does not exist" >&2; exit 1; }
appimage_abs="$(realpath "$appimage")"

here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"

if ! command -v desktop-file-validate >/dev/null 2>&1 || ! command -v readelf >/dev/null 2>&1; then
  docker build -q -t umbral-appimage-build "$here" >/dev/null
  docker run --rm \
    -v "$root:/src:ro" \
    -v "$(dirname "$appimage_abs"):/in-appimage:ro" \
    -u "$(id -u):$(id -g)" \
    umbral-appimage-build \
    /src/packaging/appimage/check.sh "/in-appimage/$(basename "$appimage_abs")"
  exit 0
fi

cd "$root"
KIT="assets/branding/umbral-icons/linux/share"
ID="io.github.ecrespo.Umbral"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

failed=0
fail() { echo "appimage: $*" >&2; failed=1; }

echo "appimage: 1/5 executable Type-2 AppImage extraction"
[[ -x "$appimage_abs" ]] || fail "AppImage is not executable"
( cd "$work" && "$appimage_abs" --appimage-extract >/dev/null )
appdir="$work/squashfs-root"
[[ -d "$appdir" ]] || { echo "appimage: --appimage-extract did not create squashfs-root" >&2; exit 1; }

echo "appimage: 2/5 AppRun, binaries, bundled libffi.so.8, and zero WebKitGTK"
[[ -x "$appdir/AppRun" ]] || fail "AppRun is missing or not executable"
for bin in umbrald umb umbral-code umbral-desktop; do
  [[ -x "$appdir/usr/bin/$bin" ]] || fail "usr/bin/$bin is missing or not executable"
done
[[ -s "$appdir/usr/lib/libffi.so.8" ]] || fail "usr/lib/libffi.so.8 is missing or empty (REQ-PKG-014)"
if readelf -d "$appdir/usr/bin/umbral-desktop" 2>/dev/null | grep -qiE 'webkit|gtk'; then
  fail "usr/bin/umbral-desktop links WebKitGTK or GTK (violates REQ-DSK-004)"
fi

echo "appimage: 3/5 branding kit icons (11 hicolor + root PNG + .DirIcon)"
expected=(
  "icons/hicolor/scalable/apps/$ID.svg"
  "icons/hicolor/symbolic/apps/$ID-symbolic.svg"
)
for size in 16 22 24 32 48 64 128 256 512; do
  expected+=("icons/hicolor/${size}x${size}/apps/$ID.png")
done
icons=0
for rel in "${expected[@]}"; do
  f="$appdir/usr/share/$rel"
  if [[ ! -f "$f" ]]; then
    fail "AppDir missing usr/share/$rel"
    continue
  fi
  icons=$((icons + 1))
  cmp -s "$f" "$KIT/$rel" || fail "usr/share/$rel differs from branding kit"
done
[[ $icons -eq 11 ]] || fail "AppDir has $icons icons, want 11"
cmp -s "$appdir/$ID.png" "$KIT/icons/hicolor/256x256/apps/$ID.png" || fail "root $ID.png differs from kit 256px icon"
[[ -L "$appdir/.DirIcon" ]] || fail ".DirIcon symlink is missing"

echo "appimage: 4/5 .desktop validation"
for d in "$appdir/$ID.desktop" "$appdir/usr/share/applications/$ID.desktop"; do
  if [[ ! -f "$d" ]]; then
    fail "$d is missing"
    continue
  fi
  desktop-file-validate "$d" || fail "desktop-file-validate rejects $d"
  for line in "Icon=$ID" "StartupWMClass=$ID" "Exec=umbral-desktop" "Terminal=false"; do
    grep -qxF "$line" "$d" || fail "$d lacks $line"
  done
done

echo "appimage: 5/5 --appimage-extract-and-run umb version"
"$appimage_abs" --appimage-extract-and-run umb version --no-autostart

if [[ $failed -ne 0 ]]; then
  echo "appimage: FAILED" >&2
  exit 1
fi
echo "appimage: OK ($(basename "$appimage_abs"))"
