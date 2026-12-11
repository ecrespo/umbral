#!/usr/bin/env bash
# Verifies Flatpak manifest, AppStream metainfo, and built .flatpak bundle (T-PKG-11, REQ-PKG-012).
#
#   packaging/flatpak/check.sh PATH_TO_FLATPAK_BUNDLE
#
# Runs natively when `flatpak`, `ostree`, `appstreamcli`, and `desktop-file-validate` are
# installed; otherwise executes inside packaging/flatpak/Dockerfile.
set -euo pipefail

bundle="${1:?usage: check.sh PATH_TO_FLATPAK_BUNDLE}"
[[ -f "$bundle" ]] || { echo "flatpak: $bundle does not exist" >&2; exit 1; }
bundle_abs="$(realpath "$bundle")"

here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"

if ! command -v flatpak >/dev/null 2>&1 || ! command -v appstreamcli >/dev/null 2>&1 || ! command -v ostree >/dev/null 2>&1; then
  docker build -q -t umbral-flatpak-build "$here" >/dev/null
  docker run --rm \
    -v "$root:/src:ro" \
    -v "$(dirname "$bundle_abs"):/in-flatpak:ro" \
    -u "$(id -u):$(id -g)" \
    umbral-flatpak-build \
    /src/packaging/flatpak/check.sh "/in-flatpak/$(basename "$bundle_abs")"
  exit 0
fi

cd "$root"
KIT="assets/branding/umbral-icons/linux/share"
ID="io.github.ecrespo.Umbral"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

failed=0
fail() { echo "flatpak: $*" >&2; failed=1; }

echo "flatpak: 1/5 AppStream metainfo (appstreamcli validate --pedantic --no-net)"
meta="packaging/flatpak/$ID.metainfo.xml"
appstreamcli validate --pedantic --no-net "$meta" || fail "appstreamcli rejects $meta"
grep -q 'flatpak-spawn --host' "$meta" || fail "metainfo must disclose flatpak-spawn --host boundary (REQ-PKG-012)"
grep -q 'Landlock/seccomp' "$meta" || fail "metainfo must disclose Landlock/seccomp sandbox boundary (REQ-PKG-012)"

echo "flatpak: 2/5 manifest checks"
manifest="packaging/flatpak/$ID.yml"
grep -q "^app-id: $ID$" "$manifest" || fail "manifest app-id mismatch"
grep -q "^runtime: org.freedesktop.Platform$" "$manifest" || fail "manifest must use org.freedesktop.Platform (zero GNOME/WebKitGTK)"
grep -q "^command: umbral-launch$" "$manifest" || fail "manifest command must be umbral-launch"
if grep -qiE 'webkit|org\.gnome\.Platform' "$manifest"; then
  fail "manifest must not depend on GNOME/WebKitGTK runtime (REQ-DSK-004)"
fi

echo "flatpak: 3/5 unpack bundle and inspect metadata + assets"
repo="$work/repo"
ostree init --repo="$repo" --mode=bare-user >/dev/null
flatpak build-import-bundle "$repo" "$bundle_abs" >/dev/null
ref="$(ostree refs --repo="$repo" | head -1)"
[[ -n "$ref" ]] || { echo "flatpak: empty bundle repo" >&2; exit 1; }
ref_arch="$(printf '%s' "$ref" | cut -d/ -f3)"
case "$ref_arch" in
  x86_64|aarch64) ;;
  *) fail "unexpected bundle architecture '$ref_arch' in ref '$ref'" ;;
esac
ostree checkout --repo="$repo" --user-mode "$ref" "$work/app"

meta_ini="$work/app/metadata"
for line in "name=$ID" "command=umbral-launch" "runtime=org.freedesktop.Platform/$ref_arch/24.08"; do
  grep -qxF "$line" "$meta_ini" || fail "bundle metadata lacks $line"
done
for perm in "org.freedesktop.Flatpak=talk" "dri" "wayland" "fallback-x11"; do
  grep -q "$perm" "$meta_ini" || fail "bundle metadata lacks permission $perm"
done

icons=0
expected=(
  "icons/hicolor/scalable/apps/$ID.svg"
  "icons/hicolor/symbolic/apps/$ID-symbolic.svg"
)
for size in 16 22 24 32 48 64 128 256 512; do
  expected+=("icons/hicolor/${size}x${size}/apps/$ID.png")
done
for rel in "${expected[@]}"; do
  f="$work/app/files/share/$rel"
  if [[ ! -f "$f" ]]; then
    fail "bundle missing share/$rel"
    continue
  fi
  icons=$((icons + 1))
  cmp -s "$f" "$KIT/$rel" || fail "bundle share/$rel differs from branding kit"
done
[[ $icons -eq 11 ]] || fail "bundle has $icons icons, want 11"

echo "flatpak: 4/5 .desktop and bundled metainfo"
desktop="$work/app/files/share/applications/$ID.desktop"
[[ -f "$desktop" ]] || fail "bundle missing .desktop"
if [[ -f "$desktop" ]]; then
  desktop-file-validate "$desktop" || fail "desktop-file-validate rejects bundled .desktop"
  for line in "Icon=$ID" "StartupWMClass=$ID" "Exec=umbral-launch" "Terminal=false"; do
    grep -qxF "$line" "$desktop" || fail "bundled .desktop lacks $line"
  done
fi
bmeta="$work/app/files/share/metainfo/$ID.metainfo.xml"
[[ -f "$bmeta" ]] || fail "bundle missing metainfo"
if [[ -f "$bmeta" ]]; then
  cmp -s "$bmeta" "$meta" || fail "bundled metainfo differs from source"
  appstreamcli validate --pedantic --no-net "$bmeta" || fail "appstreamcli rejects bundled metainfo"
fi

echo "flatpak: 5/5 bundled binaries, zero WebKitGTK, and live daemon status check"
for bin in umbrald umb umbral-code umbral-desktop umbral-launch; do
  [[ -x "$work/app/files/bin/$bin" ]] || fail "bundle missing executable bin/$bin"
done
if readelf -d "$work/app/files/bin/umbral-desktop" 2>/dev/null | grep -qiE 'webkit|gtk'; then
  fail "bundled umbral-desktop links WebKitGTK or GTK"
fi

export XDG_RUNTIME_DIR="$work/rt" XDG_DATA_HOME="$work/data" XDG_CONFIG_HOME="$work/cfg" \
  XDG_STATE_HOME="$work/state" XDG_CACHE_HOME="$work/cache" HOME="$work/home"
mkdir -p "$XDG_RUNTIME_DIR" "$XDG_DATA_HOME" "$XDG_CONFIG_HOME" "$XDG_STATE_HOME" "$XDG_CACHE_HOME" "$HOME"
chmod 700 "$XDG_RUNTIME_DIR"
"$work/app/files/bin/umbral-launch" umb version --no-autostart
status_out="$("$work/app/files/bin/umbral-launch" umb status)"
printf '%s\n' "$status_out"
printf '%s\n' "$status_out" | grep -q 'sandbox:' || fail "umb status did not report live sandbox status"
for p in /proc/[0-9]*/comm; do
  if [ "$(cat "$p" 2>/dev/null || true)" = "umbrald" ]; then
    pid="${p#/proc/}"
    kill "${pid%/comm}" 2>/dev/null || true
  fi
done

if [[ $failed -ne 0 ]]; then
  echo "flatpak: FAILED" >&2
  exit 1
fi
echo "flatpak: OK ($(basename "$bundle_abs"))"
