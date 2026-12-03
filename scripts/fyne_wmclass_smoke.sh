#!/usr/bin/env bash
# Verifies that the real Fyne window opens under xvfb + Mesa software OpenGL and exposes
# X11 WM_CLASS matching io.github.ecrespo.Umbral (REQ-PKG-004, T-FYN-01).
set -euo pipefail
cd "$(dirname "$0")/.."

DESKTOP="${DESKTOP:-bin/umbral-desktop-fyne}"
command -v xvfb-run >/dev/null || { echo "fyne_wmclass_smoke: xvfb-run is not installed" >&2; exit 1; }
command -v xwininfo >/dev/null || { echo "fyne_wmclass_smoke: xwininfo (x11-utils) is not installed" >&2; exit 1; }
[ -x "$DESKTOP" ] || { echo "fyne_wmclass_smoke: $DESKTOP is not built" >&2; exit 1; }
DESKTOP="$(cd "$(dirname "$DESKTOP")" && pwd)/$(basename "$DESKTOP")"

WORK="$(mktemp -d /tmp/umbral-fyne-wmclass.XXXXXX)"
trap 'rm -rf "$WORK"' EXIT

mkdir -p "$WORK/run" "$WORK/home/.cache" "$WORK/config" "$WORK/cache"
chmod 700 "$WORK/run"
export XDG_RUNTIME_DIR="$WORK/run" HOME="$WORK/home" XDG_CONFIG_HOME="$WORK/config" XDG_CACHE_HOME="$WORK/cache"
export WAYLAND_DISPLAY="" XDG_SESSION_TYPE=""
unset DBUS_SESSION_BUS_ADDRESS
export LIBGL_ALWAYS_SOFTWARE=1 GALLIUM_DRIVER=llvmpipe UMBRAL_FYNE_NO_DAEMON=1
export DESKTOP WORK

want='"io.github.ecrespo.Umbral" "io.github.ecrespo.Umbral"'
export WANT_CLASS="$want"

timeout -k 5 30 xvfb-run -a -s "-screen 0 1280x800x24" bash -c '
  "$DESKTOP" >"$WORK/fyne.log" 2>&1 &
  pid=$!
  for _ in $(seq 100); do
    kill -0 "$pid" 2>/dev/null || break
    xwininfo -root -tree 2>/dev/null | sed -n "s/^ *0x[0-9a-f]* \"Umbral\": (\(.*\)) .*/\1/p" >"$WORK/class"
    got="$(head -1 "$WORK/class" 2>/dev/null || true)"
    [ "$got" = "$WANT_CLASS" ] && break
    sleep 0.1
  done
  kill -9 "$pid" 2>/dev/null || true
  wait "$pid" 2>/dev/null || true
' >"$WORK/xvfb.log" 2>&1 || true

class="$(head -1 "$WORK/class" 2>/dev/null || true)"
if [ -z "$class" ]; then
  echo "fyne_wmclass_smoke: FAIL — window titled Umbral never appeared" >&2
  [ -f "$WORK/fyne.log" ] && cat "$WORK/fyne.log" >&2
  exit 1
fi
if [ "$class" != "$want" ]; then
  echo "fyne_wmclass_smoke: FAIL — WM_CLASS is ($class), want ($want)" >&2
  [ -f "$WORK/fyne.log" ] && cat "$WORK/fyne.log" >&2
  exit 1
fi
echo "fyne_wmclass_smoke: ok — WM_CLASS is ($class)"
