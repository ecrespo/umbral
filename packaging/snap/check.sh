#!/usr/bin/env bash
# Verifies snap/snapcraft.yaml and a built umbral_*.snap package (T-PKG-12, REQ-PKG-013).
#
#   packaging/snap/check.sh PATH_TO_SNAP
set -euo pipefail

snap_file="${1:?usage: check.sh PATH_TO_SNAP}"
[[ -f "$snap_file" ]] || { echo "snap: $snap_file does not exist" >&2; exit 1; }
snap_abs="$(realpath "$snap_file")"

cd "$(dirname "$0")/../.."
KIT="assets/branding/umbral-icons/linux/share"
ID="io.github.ecrespo.Umbral"

command -v unsquashfs >/dev/null || { echo "snap: unsquashfs (squashfs-tools) is not installed" >&2; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
unsquashfs -q -d "$work/root" "$snap_abs"

failed=0
fail() { echo "snap: $*" >&2; failed=1; }

echo "snap: 1/5 snap/snapcraft.yaml and meta/snap.yaml"
for f in snap/snapcraft.yaml "$work/root/meta/snap.yaml"; do
  [[ -f "$f" ]] || { fail "$f is missing"; continue; }
  grep -qxF "name: umbral" "$f" || fail "$f lacks name: umbral"
  grep -qxF "confinement: classic" "$f" || fail "$f lacks confinement: classic (REQ-PKG-013)"
  for app in "  umbral:" "  umb:" "  umbrald:"; do
    grep -qxF "$app" "$f" || fail "$f lacks app $app"
  done
done

echo "snap: 2/5 binaries (umbrald, umb, umbral-code, umbral-desktop) and zero WebKitGTK"
for bin in umbrald umb umbral-code umbral-desktop; do
  [[ -x "$work/root/bin/$bin" ]] || fail "bin/$bin is missing or not executable"
done
if readelf -d "$work/root/bin/umbral-desktop" 2>/dev/null | grep -qiE 'webkit|gtk'; then
  fail "bin/umbral-desktop links WebKitGTK or GTK (violates REQ-DSK-004)"
fi

echo "snap: 3/5 branding kit icons (11 hicolor files + meta/gui/icon.png)"
expected=(
  "icons/hicolor/scalable/apps/$ID.svg"
  "icons/hicolor/symbolic/apps/$ID-symbolic.svg"
)
for size in 16 22 24 32 48 64 128 256 512; do
  expected+=("icons/hicolor/${size}x${size}/apps/$ID.png")
done
icons=0
for rel in "${expected[@]}"; do
  f="$work/root/usr/share/$rel"
  if [[ ! -f "$f" ]]; then
    fail "snap missing usr/share/$rel"
    continue
  fi
  icons=$((icons + 1))
  cmp -s "$f" "$KIT/$rel" || fail "usr/share/$rel differs from branding kit"
done
[[ $icons -eq 11 ]] || fail "snap has $icons icons, want 11"
cmp -s "$work/root/meta/gui/icon.png" "$KIT/icons/hicolor/256x256/apps/$ID.png" || fail "meta/gui/icon.png differs from kit 256px icon"

echo "snap: 4/5 desktop integration (.desktop validation)"
for desktop in "$work/root/meta/gui/umbral.desktop" "$work/root/usr/share/applications/$ID-desktop.desktop"; do
  if [[ ! -f "$desktop" ]]; then
    fail "$desktop is missing"
    continue
  fi
  desktop-file-validate "$desktop" || fail "desktop-file-validate rejects $desktop"
  for line in "Icon=$ID" "StartupWMClass=$ID" "Exec=umbral-desktop" "Terminal=false"; do
    grep -qxF "$line" "$desktop" || fail "$desktop lacks $line"
  done
done

echo "snap: 5/5 live bundled umb version check"
"$work/root/bin/umb" version --no-autostart

if [[ $failed -ne 0 ]]; then
  echo "snap: FAILED" >&2
  exit 1
fi
echo "snap: OK ($(basename "$snap_abs"))"
