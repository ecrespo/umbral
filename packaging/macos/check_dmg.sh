#!/usr/bin/env bash
# Verifies a built Umbral-<version>-darwin-<arch>.dmg (or an Umbral.app bundle with --app)
# against T-PKG-15 / REQ-PKG-016 / REQ-PKG-006 / REQ-PKG-007:
#   1. On a .dmg: hdiutil verify passes; mounting exposes Umbral.app and /Applications symlink.
#   2. Info.plist and launchd plist are valid property lists (plutil -lint on macOS, plistlib
#      on Linux) with CFBundleIdentifier = io.github.ecrespo.Umbral and expected version.
#   3. Contents/Resources/icons.icns matches the branding kit and CHECKSUMS.sha256 byte for byte,
#      and CFBundleIconName matches Assets.car presence (REQ-PKG-007).
#   4. Contents/MacOS/{umbral-desktop,umbrald,umb,umbral-code} are executable, LICENSE and the
#      launchd plist match the repository, and on macOS umb/umbrald/umbral-code print the version.
#
#   packaging/macos/check_dmg.sh path/to/Umbral-<version>-darwin-arm64.dmg
#   packaging/macos/check_dmg.sh --app path/to/Umbral.app [EXPECTED_VERSION]
set -euo pipefail

app_mode=0
if [[ "${1:-}" == "--app" ]]; then
  app_mode=1
  shift
fi

target="${1:?usage: check_dmg.sh [--app] PATH [EXPECTED_VERSION]}"
expected_ver="${2:-}"

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/../.." && pwd)"
cd "$repo_root"

ID="io.github.ecrespo.Umbral"
LABEL="io.github.ecrespo.umbral.umbrald"
ICNS_KIT="assets/branding/umbral-icons/macos/umbral.icns"
ASSETS_CAR_KIT="assets/branding/umbral-icons/macos/Assets.car"
SUMS_FILE="assets/branding/umbral-icons/CHECKSUMS.sha256"
LAUNCHD_SRC="packaging/launchd/$LABEL.plist"

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

failed=0
fail() { echo "macos-dmg-check: $*" >&2; failed=1; }

mnt=""
cleanup() {
  if [[ -n "$mnt" ]]; then
    hdiutil detach "$mnt" >/dev/null 2>&1 || hdiutil detach -force "$mnt" >/dev/null 2>&1 || true
    rmdir "$mnt" 2>/dev/null || true
  fi
}
trap cleanup EXIT

if [[ "$app_mode" -eq 0 ]]; then
  [[ -f "$target" ]] || { echo "macos-dmg-check: $target does not exist" >&2; exit 1; }
  dmg_abs="$(cd "$(dirname "$target")" && pwd)/$(basename "$target")"
  base="$(basename "$dmg_abs" .dmg)"
  re='^Umbral-(.+)-darwin-(arm64|amd64)$'
  [[ "$base" =~ $re ]] || { echo "macos-dmg-check: $base does not match Umbral-<version>-darwin-<arm64|amd64>" >&2; exit 1; }
  expected_ver="${BASH_REMATCH[1]}"

  echo "macos-dmg-check: 1/4 hdiutil verify and mount layout"
  if ! hdiutil verify "$dmg_abs" >/dev/null; then
    fail "hdiutil verify rejected $dmg_abs"
  fi
  mnt="$(mktemp -d)"
  if ! hdiutil attach -nobrowse -readonly -mountpoint "$mnt" "$dmg_abs" >/dev/null; then
    fail "hdiutil attach failed on $dmg_abs"
    exit 1
  fi
  app="$mnt/Umbral.app"
  [[ -d "$app" ]] || fail "Umbral.app directory missing at root of .dmg"
  if [[ ! -L "$mnt/Applications" ]]; then
    fail "Applications symlink missing at root of .dmg"
  else
    link_target="$(readlink "$mnt/Applications")"
    [[ "$link_target" == "/Applications" ]] || fail "Applications symlink points to '$link_target', want '/Applications'"
  fi
else
  [[ -d "$target" ]] || { echo "macos-dmg-check: $target does not exist" >&2; exit 1; }
  app="$(cd "$target" && pwd)"
  echo "macos-dmg-check: 1/4 inspecting Umbral.app layout (--app mode)"
fi

echo "macos-dmg-check: 2/4 Info.plist and launchd plist validation"
info_plist="$app/Contents/Info.plist"
launchd_bundled="$app/Contents/Resources/launchd/$LABEL.plist"

if [[ ! -f "$info_plist" ]]; then
  fail "Contents/Info.plist is missing"
else
  if command -v plutil >/dev/null 2>&1; then
    plutil -lint "$info_plist" >/dev/null || fail "plutil -lint rejected Contents/Info.plist"
  fi
  if ! python3 - "$info_plist" "$ID" "$expected_ver" "$app/Contents/Resources/Assets.car" "$ASSETS_CAR_KIT" <<'PY'
import os, plistlib, sys
plist_path, want_id, want_ver, assets_car, kit_car = sys.argv[1:6]
with open(plist_path, "rb") as f:
    data = plistlib.load(f)
errs = []
if data.get("CFBundleIdentifier") != want_id:
    errs.append(f"CFBundleIdentifier={data.get('CFBundleIdentifier')!r}, want {want_id!r}")
if data.get("CFBundleExecutable") != "umbral-desktop":
    errs.append(f"CFBundleExecutable={data.get('CFBundleExecutable')!r}, want 'umbral-desktop'")
if data.get("CFBundleIconFile") != "icons.icns":
    errs.append(f"CFBundleIconFile={data.get('CFBundleIconFile')!r}, want 'icons.icns'")
if want_ver and data.get("CFBundleShortVersionString") != want_ver:
    errs.append(f"CFBundleShortVersionString={data.get('CFBundleShortVersionString')!r}, want {want_ver!r}")
has_car = os.path.isfile(assets_car)
kit_has_car = os.path.isfile(kit_car)
icon_name = data.get("CFBundleIconName")
if kit_has_car and not has_car:
    errs.append("Contents/Resources/Assets.car is missing while branding kit ships Assets.car (REQ-PKG-007)")
if has_car and icon_name != "appicon":
    errs.append(f"CFBundleIconName={icon_name!r}, want 'appicon' when Assets.car is present (REQ-PKG-007)")
if not has_car and icon_name is not None:
    errs.append("CFBundleIconName is set without Assets.car (REQ-PKG-007)")
if errs:
    for e in errs:
        print("macos-dmg-check: Info.plist:", e, file=sys.stderr)
    sys.exit(1)
PY
  then
    fail "Contents/Info.plist failed metadata checks"
  fi
fi

if [[ ! -f "$launchd_bundled" ]]; then
  fail "Contents/Resources/launchd/$LABEL.plist is missing"
else
  cmp -s "$launchd_bundled" "$LAUNCHD_SRC" || fail "bundled launchd plist differs from $LAUNCHD_SRC"
  if command -v plutil >/dev/null 2>&1; then
    plutil -lint "$launchd_bundled" >/dev/null || fail "plutil -lint rejected bundled launchd plist"
  else
    python3 -c 'import plistlib, sys; plistlib.load(open(sys.argv[1], "rb"))' "$launchd_bundled" || fail "bundled launchd plist is not valid XML plist"
  fi
fi

echo "macos-dmg-check: 3/4 icons.icns and Assets.car byte-for-byte match against branding kit and CHECKSUMS.sha256"
icns_bundled="$app/Contents/Resources/icons.icns"
if [[ ! -f "$icns_bundled" ]]; then
  fail "Contents/Resources/icons.icns is missing"
else
  cmp -s "$icns_bundled" "$ICNS_KIT" || fail "Contents/Resources/icons.icns differs from $ICNS_KIT (REQ-PKG-006)"
  expected_sha="$(awk '$2 == "./macos/umbral.icns" || $2 == "macos/umbral.icns" {print $1; exit}' "$SUMS_FILE")"
  actual_sha="$(sha256_of "$icns_bundled")"
  [[ "$actual_sha" == "$expected_sha" ]] || fail "icons.icns sha256 $actual_sha != $expected_sha (REQ-PKG-006)"
fi

assets_car_bundled="$app/Contents/Resources/Assets.car"
if [[ -f "$ASSETS_CAR_KIT" || -f "$assets_car_bundled" ]]; then
  if [[ ! -f "$assets_car_bundled" ]]; then
    fail "Contents/Resources/Assets.car is missing (REQ-PKG-007)"
  elif [[ ! -f "$ASSETS_CAR_KIT" ]]; then
    fail "Contents/Resources/Assets.car present in bundle but missing from $ASSETS_CAR_KIT (REQ-PKG-007)"
  else
    cmp -s "$assets_car_bundled" "$ASSETS_CAR_KIT" || fail "Contents/Resources/Assets.car differs from $ASSETS_CAR_KIT (REQ-PKG-006/007)"
    expected_car_sha="$(awk '$2 == "./macos/Assets.car" || $2 == "macos/Assets.car" {print $1; exit}' "$SUMS_FILE")"
    actual_car_sha="$(sha256_of "$assets_car_bundled")"
    [[ -n "$expected_car_sha" && "$actual_car_sha" == "$expected_car_sha" ]] || fail "Assets.car sha256 $actual_car_sha != ${expected_car_sha:-<missing>} (REQ-PKG-006/007)"
  fi
fi

[[ -f "$app/Contents/Resources/LICENSE" ]] || fail "Contents/Resources/LICENSE is missing"

echo "macos-dmg-check: 4/4 embedded binaries and version check"
for bin in umbral-desktop umbrald umb umbral-code; do
  if [[ ! -x "$app/Contents/MacOS/$bin" ]]; then
    fail "Contents/MacOS/$bin is missing or not executable"
  fi
done

if [[ "$app_mode" -eq 0 && "$(uname -s)" == "Darwin" ]]; then
  for bin in umb umbrald umbral-code; do
    p="$app/Contents/MacOS/$bin"
    [[ -x "$p" ]] || continue
    out=""
    case "$bin" in
      umb) out="$("$p" version 2>&1)" || fail "Contents/MacOS/umb version failed: $out" ;;
      *) out="$("$p" -version 2>&1)" || fail "Contents/MacOS/$bin -version failed: $out" ;;
    esac
    if [[ -n "$expected_ver" && "$out" != *"$expected_ver"* ]]; then
      fail "Contents/MacOS/$bin printed '${out:-nothing}', want version '$expected_ver'"
    else
      echo "macos-dmg-check:   $bin: ${out%%$'\n'*}"
    fi
  done
fi

[[ "$failed" -eq 0 ]] || exit 1
echo "macos-dmg-check: OK ($(basename "$target"))"
