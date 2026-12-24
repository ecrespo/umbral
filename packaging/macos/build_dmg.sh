#!/usr/bin/env bash
# Builds Umbral-<version>-darwin-<arch>.dmg containing Umbral.app and an /Applications
# symlink (T-PKG-15, REQ-PKG-016, REQ-PKG-006, REQ-PKG-007).
#
#   packaging/macos/build_dmg.sh [--app-only] BIN_DIR VERSION OUT_DIR
#
# Expects BIN_DIR to hold umbral-desktop, umbrald, umb and umbral-code. Copies the branding
# kit's macos/umbral.icns (verified against CHECKSUMS.sha256) as Contents/Resources/icons.icns,
# includes Assets.car and CFBundleIconName only when Assets.car exists in the kit (REQ-PKG-007),
# and bundles the launchd agent plist template for users who opt into login startup.
#
# Pass --app-only to emit OUT_DIR/Umbral.app without invoking hdiutil (useful for cross-OS
# bundle layout verification on Linux).
set -euo pipefail

app_only=0
if [[ "${1:-}" == "--app-only" ]]; then
  app_only=1
  shift
fi

bin_dir="${1:?usage: build_dmg.sh [--app-only] BIN_DIR VERSION OUT_DIR}"
raw_ver="${2:?usage: build_dmg.sh [--app-only] BIN_DIR VERSION OUT_DIR}"
out_dir="${3:?usage: build_dmg.sh [--app-only] BIN_DIR VERSION OUT_DIR}"

bin_dir="$(cd "$bin_dir" && pwd)"
mkdir -p "$out_dir"
out_dir="$(cd "$out_dir" && pwd)"

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/../.." && pwd)"
cd "$repo_root"

clean_ver="${raw_ver#v}"
if [[ ! "$clean_ver" =~ ^[A-Za-z0-9._-]+$ ]]; then
  echo "macos-dmg: version '$clean_ver' contains non-GitHub-safe characters" >&2
  exit 1
fi

for bin in umbral-desktop umbrald umb umbral-code; do
  [[ -x "$bin_dir/$bin" ]] || { echo "macos-dmg: missing executable $bin_dir/$bin" >&2; exit 1; }
done

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

# REQ-PKG-006: verify macos/umbral.icns matches CHECKSUMS.sha256 byte for byte before bundling.
icns_src="assets/branding/umbral-icons/macos/umbral.icns"
sums_file="assets/branding/umbral-icons/CHECKSUMS.sha256"
[[ -f "$icns_src" ]] || { echo "macos-dmg: missing $icns_src" >&2; exit 1; }
expected_sha="$(awk '$2 == "./macos/umbral.icns" || $2 == "macos/umbral.icns" {print $1; exit}' "$sums_file")"
[[ -n "$expected_sha" ]] || { echo "macos-dmg: macos/umbral.icns not listed in $sums_file" >&2; exit 1; }
actual_sha="$(sha256_of "$icns_src")"
if [[ "$actual_sha" != "$expected_sha" ]]; then
  echo "macos-dmg: $icns_src hash $actual_sha != $expected_sha (REQ-PKG-006)" >&2
  exit 1
fi

launchd_plist="packaging/launchd/io.github.ecrespo.umbral.umbrald.plist"
[[ -f "$launchd_plist" ]] || { echo "macos-dmg: missing $launchd_plist" >&2; exit 1; }
[[ -f "LICENSE" ]] || { echo "macos-dmg: missing LICENSE" >&2; exit 1; }

stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT

app="$stage/Umbral.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources/launchd"

for bin in umbral-desktop umbrald umb umbral-code; do
  install -m 0755 "$bin_dir/$bin" "$app/Contents/MacOS/$bin"
done

install -m 0644 "$icns_src" "$app/Contents/Resources/icons.icns"
install -m 0644 "$launchd_plist" "$app/Contents/Resources/launchd/io.github.ecrespo.umbral.umbrald.plist"
install -m 0644 "LICENSE" "$app/Contents/Resources/LICENSE"

# REQ-PKG-007: include Assets.car and CFBundleIconName when the compiled asset catalog exists
# in the kit, verifying Assets.car against CHECKSUMS.sha256 byte for byte before bundling.
assets_car_src="assets/branding/umbral-icons/macos/Assets.car"
has_assets_car=0
if [[ -f "$assets_car_src" ]]; then
  expected_car_sha="$(awk '$2 == "./macos/Assets.car" || $2 == "macos/Assets.car" {print $1; exit}' "$sums_file")"
  [[ -n "$expected_car_sha" ]] || { echo "macos-dmg: macos/Assets.car not listed in $sums_file" >&2; exit 1; }
  actual_car_sha="$(sha256_of "$assets_car_src")"
  if [[ "$actual_car_sha" != "$expected_car_sha" ]]; then
    echo "macos-dmg: $assets_car_src hash $actual_car_sha != $expected_car_sha (REQ-PKG-006/007)" >&2
    exit 1
  fi
  install -m 0644 "$assets_car_src" "$app/Contents/Resources/Assets.car"
  has_assets_car=1
fi

python3 - "$here/Info.plist.tmpl" "$app/Contents/Info.plist" "$clean_ver" "$has_assets_car" <<'PY'
import pathlib, sys
tmpl_path, out_path, version, has_car = sys.argv[1:5]
text = pathlib.Path(tmpl_path).read_text(encoding="utf-8")
icon_entry = "  <key>CFBundleIconName</key>\n  <string>appicon</string>\n" if has_car == "1" else ""
rendered = text.replace("@VERSION@", version).replace("@ASSETS_CAR_ICON_ENTRY@", icon_entry)
pathlib.Path(out_path).write_text(rendered, encoding="utf-8")
PY
chmod 0644 "$app/Contents/Info.plist"

if [[ "$app_only" -eq 1 ]]; then
  rm -rf "$out_dir/Umbral.app"
  cp -R "$app" "$out_dir/Umbral.app"
  echo "$out_dir/Umbral.app"
  exit 0
fi

command -v hdiutil >/dev/null 2>&1 || { echo "macos-dmg: hdiutil is required to build a .dmg (run on macOS or pass --app-only)" >&2; exit 1; }

arch="$(uname -m)"
case "$arch" in
  arm64|aarch64) arch="arm64" ;;
  x86_64) arch="amd64" ;;
  *) echo "macos-dmg: unsupported architecture '$arch'" >&2; exit 1 ;;
esac

ln -s /Applications "$stage/Applications"

dmg="$out_dir/Umbral-${clean_ver}-darwin-${arch}.dmg"
rm -f "$dmg"
# GitHub macOS runners occasionally fail `hdiutil create` with "Resource busy" when Spotlight
# or diskimages-helper holds the newly populated staging directory; retry up to 5 times.
dmg_ok=0
for attempt in 1 2 3 4 5; do
  rm -f "$dmg"
  if hdiutil create -volname "Umbral" -srcfolder "$stage" -ov -format UDZO "$dmg" >/dev/null; then
    dmg_ok=1
    break
  fi
  echo "macos-dmg: hdiutil create attempt $attempt failed; retrying in ${attempt}s" >&2
  sleep "$attempt"
done
if [[ "$dmg_ok" -ne 1 ]]; then
  echo "macos-dmg: hdiutil create failed after 5 attempts" >&2
  exit 1
fi
echo "$dmg"
