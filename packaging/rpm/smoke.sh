#!/usr/bin/env bash
# Installs built umbral-*.rpm (and optional umbral-desktop-*.rpm) in a clean Fedora container
# and verifies them end to end (T-PKG-10, REQ-PKG-011).
#
#   packaging/rpm/smoke.sh umbral-*.rpm [umbral-desktop-*.rpm]
set -euo pipefail

rpm_file="${1:?usage: smoke.sh PATH_TO_UMBRAL_RPM [PATH_TO_DESKTOP_RPM]}"
desk_rpm="${2:-}"
image="${UMBRAL_RPM_SMOKE_IMAGE:-fedora:latest}"

rpm_dir="$(cd "$(dirname "$rpm_file")" && pwd)"
rpm_name="$(basename "$rpm_file")"

desk_mount=()
desk_env=()
if [[ -n "$desk_rpm" ]]; then
  desk_dir="$(cd "$(dirname "$desk_rpm")" && pwd)"
  desk_name="$(basename "$desk_rpm")"
  desk_mount=(-v "$desk_dir/$desk_name:/tmp/$desk_name:ro")
  desk_env=(-e "DESK_RPM=/tmp/$desk_name")
fi

echo "rpm smoke: testing on $image"
docker run --rm --network=bridge \
  -v "$rpm_dir/$rpm_name:/tmp/$rpm_name:ro" "${desk_mount[@]}" \
  -e "RPM=/tmp/$rpm_name" "${desk_env[@]}" -e "SMOKE_IMAGE=$image" \
  "$image" bash -euo pipefail -c '
    # 1. Headless RPM alone without weak deps: resolves libffi and pulls ZERO GUI libraries.
    dnf install -y -q --setopt=install_weak_deps=False "$RPM" >/dev/null
    for bin in umbrald umb umbral-code; do command -v "$bin" >/dev/null; done
    if rpm -qa --qf "%{NAME}\n" | grep -qiE "^(gtk4|webkitgtk|libglvnd-glx)$"; then
      echo "rpm smoke($SMOKE_IMAGE): headless umbral pulled GUI packages!" >&2
      exit 1
    fi
    umb version --no-autostart

    export XDG_RUNTIME_DIR=/tmp/rt && mkdir -m 0700 -p "$XDG_RUNTIME_DIR"
    umb status
    for p in /proc/[0-9]*/comm; do
      if [ "$(cat "$p" 2>/dev/null || true)" = "umbrald" ]; then
        pid="${p#/proc/}"
        kill "${pid%/comm}" 2>/dev/null || true
      fi
    done
    dnf remove -y -q umbral >/dev/null

    # 2. Reinstall with icon-cache and desktop-file tools so %post updates the cache.
    dnf install -y -q --setopt=install_weak_deps=False hicolor-icon-theme desktop-file-utils gtk-update-icon-cache >/dev/null
    dnf install -y -q --setopt=install_weak_deps=False "$RPM" >/dev/null

    id=io.github.ecrespo.Umbral
    test -f /usr/share/applications/$id.desktop
    test "$(find /usr/share/icons/hicolor -name "$id*" | wc -l)" -eq 11
    grep -q "$id" /usr/share/icons/hicolor/icon-theme.cache

    # 3. Optional split desktop GUI package: installs cleanly alongside umbral with zero
    #    file conflicts, resolves all dynamic OpenGL/X11/Wayland libs, zero WebKitGTK/GTK4.
    if [ -n "${DESK_RPM:-}" ]; then
      dnf install -y -q --setopt=install_weak_deps=False "$DESK_RPM" >/dev/null
      command -v umbral-desktop >/dev/null
      test -f /usr/share/applications/$id-desktop.desktop
      if ldd /usr/bin/umbral-desktop | grep -q "not found"; then
        ldd /usr/bin/umbral-desktop >&2
        echo "rpm smoke($SMOKE_IMAGE): umbral-desktop has unresolved shared libraries" >&2
        exit 1
      fi
      if ldd /usr/bin/umbral-desktop | grep -qiE "webkit|gtk"; then
        ldd /usr/bin/umbral-desktop >&2
        echo "rpm smoke($SMOKE_IMAGE): umbral-desktop links WebKitGTK or GTK" >&2
        exit 1
      fi
      dnf remove -y -q umbral-desktop >/dev/null
      test ! -e /usr/bin/umbral-desktop
    fi

    # 4. Clean removal clears binaries and icon cache.
    dnf remove -y -q umbral >/dev/null
    test ! -e /usr/bin/umbrald
    if grep -qs "$id" /usr/share/icons/hicolor/icon-theme.cache; then
      echo "rpm smoke($SMOKE_IMAGE): icon cache still lists $id after remove" >&2
      exit 1
    fi
    echo "rpm smoke($SMOKE_IMAGE): OK"
  '
