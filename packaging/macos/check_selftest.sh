#!/usr/bin/env bash
# Proves packaging/macos/check_dmg.sh still bites by injecting targeted defects into a valid
# Umbral-<version>-darwin-<arch>.dmg (or Umbral.app with --app) and asserting every mutant fails
# (T-PKG-15, REQ-PKG-016).
#
#   packaging/macos/check_selftest.sh path/to/Umbral-<version>-darwin-arm64.dmg
#   packaging/macos/check_selftest.sh --app path/to/Umbral.app EXPECTED_VERSION
set -euo pipefail

app_mode=0
if [[ "${1:-}" == "--app" ]]; then
  app_mode=1
  shift
fi

target="${1:?usage: check_selftest.sh [--app] PATH [EXPECTED_VERSION]}"
expected_ver="${2:-}"

here="$(cd "$(dirname "$0")" && pwd)"
check="$here/check_dmg.sh"

work="$(mktemp -d)"
mnt=""
cleanup() {
  if [[ -n "$mnt" ]]; then
    hdiutil detach "$mnt" >/dev/null 2>&1 || hdiutil detach -force "$mnt" >/dev/null 2>&1 || true
    rmdir "$mnt" 2>/dev/null || true
  fi
  rm -rf "$work"
}
trap cleanup EXIT

base_stage="$work/base"
mkdir -p "$base_stage"

if [[ "$app_mode" -eq 0 ]]; then
  [[ -f "$target" ]] || { echo "macos-dmg-selftest: $target does not exist" >&2; exit 1; }
  dmg_name="$(basename "$target")"
  mnt="$(mktemp -d)"
  hdiutil attach -nobrowse -readonly -mountpoint "$mnt" "$target" >/dev/null
  cp -R "$mnt/Umbral.app" "$base_stage/Umbral.app"
  ln -s /Applications "$base_stage/Applications"
  hdiutil detach "$mnt" >/dev/null 2>&1 || hdiutil detach -force "$mnt" >/dev/null 2>&1 || true
  rmdir "$mnt" 2>/dev/null || true
  mnt=""
else
  [[ -d "$target" ]] || { echo "macos-dmg-selftest: $target does not exist" >&2; exit 1; }
  cp -R "$target" "$base_stage/Umbral.app"
fi

tested=0
reject() {
  local name="$1"
  local mut_fn="$2"
  local mdir="$work/mut-$tested"
  mkdir -p "$mdir"
  cp -R "$base_stage/Umbral.app" "$mdir/Umbral.app"
  if [[ "$app_mode" -eq 0 ]]; then
    ln -s /Applications "$mdir/Applications"
  fi

  "$mut_fn" "$mdir"

  local ok=0
  if [[ "$app_mode" -eq 0 ]]; then
    local mdmg="$work/$dmg_name"
    rm -f "$mdmg"
    local attempt=1
    while ! hdiutil create -volname "Umbral" -srcfolder "$mdir" -ov -format UDRO "$mdmg" >/dev/null; do
      if [[ "$attempt" -ge 5 ]]; then
        echo "macos-dmg-selftest: hdiutil create failed after $attempt attempts" >&2
        exit 1
      fi
      attempt=$((attempt + 1))
      rm -f "$mdmg"
      sleep 2
    done
    if "$check" "$mdmg" >/dev/null 2>&1; then
      ok=1
    fi
  else
    if "$check" --app "$mdir/Umbral.app" "$expected_ver" >/dev/null 2>&1; then
      ok=1
    fi
  fi

  if [[ "$ok" -eq 1 ]]; then
    echo "macos-dmg-selftest: FAIL — check_dmg.sh accepted mutant '$name'" >&2
    exit 1
  fi
  echo "macos-dmg-selftest: rejected '$name'"
  tested=$((tested + 1))
}

mut_wrong_bundle_id() {
  python3 - "$1/Umbral.app/Contents/Info.plist" <<'PY'
import pathlib, sys
p = pathlib.Path(sys.argv[1])
p.write_text(p.read_text().replace("io.github.ecrespo.Umbral", "com.example.Wrong"), encoding="utf-8")
PY
}

mut_altered_icns() {
  printf 'not-the-kit-icns' > "$1/Umbral.app/Contents/Resources/icons.icns"
}

mut_missing_desktop_bin() {
  rm -f "$1/Umbral.app/Contents/MacOS/umbral-desktop"
}

mut_missing_launchd_plist() {
  rm -f "$1/Umbral.app/Contents/Resources/launchd/io.github.ecrespo.umbral.umbrald.plist"
}

mut_dangling_icon_name() {
  rm -f "$1/Umbral.app/Contents/Resources/Assets.car"
  python3 - "$1/Umbral.app/Contents/Info.plist" <<'PY'
import pathlib, plistlib, sys
p = pathlib.Path(sys.argv[1])
with p.open("rb") as f:
    data = plistlib.load(f)
data["CFBundleIconName"] = "appicon"
with p.open("wb") as f:
    plistlib.dump(data, f)
PY
}

mut_missing_icon_name() {
  python3 - "$1/Umbral.app/Contents/Info.plist" <<'PY'
import pathlib, plistlib, sys
p = pathlib.Path(sys.argv[1])
with p.open("rb") as f:
    data = plistlib.load(f)
data.pop("CFBundleIconName", None)
with p.open("wb") as f:
    plistlib.dump(data, f)
PY
}

mut_altered_assets_car() {
  printf 'not-the-kit-assets-car' > "$1/Umbral.app/Contents/Resources/Assets.car"
}

mut_missing_applications_symlink() {
  rm -f "$1/Applications"
}

reject "wrong CFBundleIdentifier" mut_wrong_bundle_id
reject "altered icons.icns (REQ-PKG-006)" mut_altered_icns
reject "missing umbral-desktop binary" mut_missing_desktop_bin
reject "missing launchd plist" mut_missing_launchd_plist
reject "CFBundleIconName without Assets.car (REQ-PKG-007)" mut_dangling_icon_name
if [[ -f "$base_stage/Umbral.app/Contents/Resources/Assets.car" ]]; then
  reject "Assets.car without CFBundleIconName (REQ-PKG-007)" mut_missing_icon_name
  reject "altered Assets.car (REQ-PKG-006/007)" mut_altered_assets_car
fi
if [[ "$app_mode" -eq 0 ]]; then
  reject "missing /Applications symlink" mut_missing_applications_symlink
fi

echo "macos-dmg-selftest: $tested/$tested mutants rejected"
