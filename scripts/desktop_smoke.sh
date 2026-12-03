#!/usr/bin/env bash
# The pure-Go Fyne v2 desktop client end to end (REQ-DSK-001, REQ-DSK-004): a real `umbrald`,
# the Fyne window under a virtual display (`xvfb` + Mesa software OpenGL), typing
# `echo smoke-$((<marker>+1))` into its first native VT pane and reporting once the sum, which
# only the shell can print, is drawn. `internal/desktop` and `cmd/umbral-desktop/fyneapp` are
# tested headlessly; this proves the real OpenGL window, bridge, and daemon work end to end.
#
# Hermetic like `cli_roundtrip.sh`: every XDG_* directory and HOME point into a directory this
# script owns, and the daemon it starts is the one it stops.
#
# The window also trusts a held MCP server from its MCP tab (REQ-SEC-006, T-HRD-40): `umb` adds
# scripts/fake_mcp_server.py, which lists one tool, before the window opens; the MCP tab shows it
# held, draws its tool and presses "Trust these tools"; `umb mcp list` must then read it trusted.
#
# Needs xvfb-run, xwininfo (x11-utils) and python3. UMBRALD, UMB and DESKTOP name the binaries.
set -euo pipefail

cd "$(dirname "$0")/.."

UMBRALD="${UMBRALD:-bin/umbrald}"
UMB="${UMB:-bin/umb}"
DESKTOP="${DESKTOP:-bin/umbral-desktop}"
command -v xwininfo >/dev/null || { echo "desktop_smoke: xwininfo (x11-utils) is not installed" >&2; exit 1; }
command -v python3 >/dev/null || { echo "desktop_smoke: python3 is not installed" >&2; exit 1; }
for bin in "$UMBRALD" "$UMB" "$DESKTOP"; do
  [ -x "$bin" ] || { echo "desktop_smoke: $bin is not built" >&2; exit 1; }
done
UMBRALD="$(cd "$(dirname "$UMBRALD")" && pwd)/$(basename "$UMBRALD")"
DESKTOP="$(cd "$(dirname "$DESKTOP")" && pwd)/$(basename "$DESKTOP")"
UMB="$(cd "$(dirname "$UMB")" && pwd)/$(basename "$UMB")"
FAKE_MCP="$(pwd)/scripts/fake_mcp_server.py"

WORK="$(mktemp -d /tmp/umbral-desk.XXXXXX)"
DAEMON_PID=""
cleanup() {
  if [ -n "$DAEMON_PID" ] && kill -0 "$DAEMON_PID" 2>/dev/null; then
    kill -INT "$DAEMON_PID" 2>/dev/null || true
    for _ in $(seq 50); do kill -0 "$DAEMON_PID" 2>/dev/null || break; sleep 0.1; done
    kill -KILL "$DAEMON_PID" 2>/dev/null || true
    wait "$DAEMON_PID" 2>/dev/null || true
  fi
  rm -rf "$WORK"
}
trap cleanup EXIT

mkdir -p "$WORK/run" "$WORK/data" "$WORK/config" "$WORK/state" "$WORK/cache" "$WORK/home"
chmod 700 "$WORK/run"
export XDG_RUNTIME_DIR="$WORK/run" XDG_DATA_HOME="$WORK/data" XDG_CONFIG_HOME="$WORK/config" \
  XDG_STATE_HOME="$WORK/state" XDG_CACHE_HOME="$WORK/cache" HOME="$WORK/home"
unset UMBRAL_SESSION_ID WAYLAND_DISPLAY XDG_SESSION_TYPE DBUS_SESSION_BUS_ADDRESS

fail() { echo "desktop_smoke: FAIL — $*" >&2; [ -f "$WORK/daemon.log" ] && tail -20 "$WORK/daemon.log" >&2; exit 1; }

# REQ-DSK-004: the desktop binary must not link WebKitGTK or GTK.
if command -v ldd >/dev/null && ldd "$DESKTOP" 2>/dev/null | grep -qiE 'webkit|gtk'; then
  fail "$DESKTOP links WebKitGTK or GTK (violates REQ-DSK-004)"
fi

# xvfb has no GPU: software Mesa (llvmpipe) renders OpenGL cleanly on a virtual display.
export LIBGL_ALWAYS_SOFTWARE=1 GALLIUM_DRIVER=llvmpipe
[ -f /usr/share/glvnd/egl_vendor.d/50_mesa.json ] && export __EGL_VENDOR_LIBRARY_FILENAMES=/usr/share/glvnd/egl_vendor.d/50_mesa.json

SOCKET="$XDG_RUNTIME_DIR/umbral/umbral.sock"
"$UMBRALD" --socket "$SOCKET" >"$WORK/daemon.log" 2>&1 &
DAEMON_PID=$!
for _ in $(seq 100); do [ -S "$SOCKET" ] && break; sleep 0.1; done
[ -S "$SOCKET" ] || fail "umbrald did not open $SOCKET"

# A held MCP server for the window to trust: added untrusted, its one tool held once it connects.
"$UMB" mcp add smokemcp --stdio -- "$(command -v python3)" "$FAKE_MCP" >/dev/null || fail "umb mcp add"
for _ in $(seq 100); do "$UMB" mcp list 2>/dev/null | grep -q "smoke_echo\|held" && break; sleep 0.1; done

# The page types `echo smoke-$((MARKER+1))`: a leading 1, so the shell never reads it as octal.
MARKER="1$RANDOM$RANDOM"
ANSWER=$((MARKER + 1))
# The window quits itself once the page has drawn the marker, and exits 1 after 90 s without it.
# While it is open, the X11 class of the window titled Umbral is read (REQ-PKG-004): the
# desktop shows the kit's icon only when it matches the `.desktop` file's name.
export DESKTOP WORK
want='"io.github.ecrespo.Umbral" "io.github.ecrespo.Umbral"'
export WANT_CLASS="$want"
UMBRAL_DESKTOP_SMOKE="$MARKER" UMBRAL_DESKTOP_SMOKE_MCP=smokemcp \
  xvfb-run -a -- timeout 120 bash -c '
    "$DESKTOP" & pid=$!
    # Polled for as long as the window lives: keep the last non-empty WM_CLASS and stop once
    # it matches WANT_CLASS (Fyne updates X11 WM_CLASS right after GLFW maps the window).
    while kill -0 "$pid" 2>/dev/null; do
      cls="$(xwininfo -root -tree 2>/dev/null | sed -n "s/^ *0x[0-9a-f]* \"Umbral\": (\(.*\)) .*/\1/p" | head -1)"
      if [ -n "$cls" ]; then
        printf "%s\n" "$cls" >"$WORK/class"
        [ "$cls" = "$WANT_CLASS" ] && break
      fi
      sleep 0.05
    done
    wait "$pid"' >"$WORK/desktop.log" 2>&1 || {
    cat "$WORK/desktop.log" >&2
    fail "the window did not draw smoke-$ANSWER or did not trust smokemcp (its log above)"
  }
grep -q "smoke: drawn" "$WORK/desktop.log" || { cat "$WORK/desktop.log" >&2; fail "the window quit without drawing"; }
echo "desktop_smoke: the window drew smoke-$ANSWER, the shell's answer, from a real daemon"
grep -q "smoke: mcp trusted" "$WORK/desktop.log" || { cat "$WORK/desktop.log" >&2; fail "the MCP tab did not trust smokemcp"; }
"$UMB" mcp list | grep "smokemcp" | grep -qw "trusted" || { "$UMB" mcp list >&2; fail "the daemon does not read smokemcp trusted"; }
echo "desktop_smoke: the MCP tab showed smokemcp held, drew its tool and trusted it; the daemon agrees"
class="$(head -1 "$WORK/class" 2>/dev/null || true)"
[ "$class" = "$want" ] || fail "the window's WM_CLASS is ($class), want ($want)"
echo "desktop_smoke: the window's WM_CLASS is ($class)"
