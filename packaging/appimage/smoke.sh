#!/usr/bin/env bash
# Runs the built AppImage in a clean minimal container WITHOUT libffi8 installed to prove
# the bundled libffi.so.8 and --appimage-extract-and-run work standalone (T-PKG-13, REQ-PKG-014).
#
#   packaging/appimage/smoke.sh PATH_TO_APPIMAGE
set -euo pipefail
export APPIMAGELAUNCHER_DISABLE=1

appimage="${1:?usage: smoke.sh PATH_TO_APPIMAGE}"
image="${UMBRAL_APPIMAGE_SMOKE_IMAGE:-debian:12-slim}"
app_dir="$(cd "$(dirname "$appimage")" && pwd)"
app_name="$(basename "$appimage")"

echo "appimage smoke: testing on $image (host libffi.so.8 stripped)"
docker run --rm --network=none \
  -v "$app_dir/$app_name:/tmp/$app_name:ro" \
  -e "APP=/tmp/$app_name" -e "SMOKE_IMAGE=$image" -e "APPIMAGELAUNCHER_DISABLE=1" \
  "$image" bash -euo pipefail -c '
    # Guarantee the host container has no libffi.so.8 so umbrald MUST load the bundled copy.
    rm -f /usr/lib/*/libffi.so.8* /lib/*/libffi.so.8*
    ldconfig 2>/dev/null || true
    if ldconfig -p 2>/dev/null | grep -q "libffi\.so\.8"; then
      echo "appimage smoke($SMOKE_IMAGE): host container still has libffi.so.8!" >&2
      exit 1
    fi

    export XDG_RUNTIME_DIR=/tmp/rt XDG_DATA_HOME=/tmp/data XDG_CONFIG_HOME=/tmp/cfg \
      XDG_STATE_HOME=/tmp/state XDG_CACHE_HOME=/tmp/cache HOME=/tmp/home
    mkdir -p "$XDG_RUNTIME_DIR" "$XDG_DATA_HOME" "$XDG_CONFIG_HOME" "$XDG_STATE_HOME" "$XDG_CACHE_HOME" "$HOME"
    chmod 700 "$XDG_RUNTIME_DIR"

    "$APP" --appimage-extract-and-run umb version --no-autostart
    "$APP" --appimage-extract-and-run umb status

    # Also prove AppRun ARGV0 dispatch directly (independent of host binfmt_misc wrappers).
    mkdir -p /tmp/ext
    ( cd /tmp/ext && "$APP" --appimage-extract >/dev/null )
    ARGV0=umb /tmp/ext/squashfs-root/AppRun version --no-autostart

    for p in /proc/[0-9]*/comm; do
      if [ "$(cat "$p" 2>/dev/null || true)" = "umbrald" ]; then
        pid="${p#/proc/}"
        kill "${pid%/comm}" 2>/dev/null || true
      fi
    done
    echo "appimage smoke($SMOKE_IMAGE): OK"
  '
