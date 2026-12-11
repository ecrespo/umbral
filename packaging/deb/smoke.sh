#!/usr/bin/env bash
# Installs built umbral_*.deb (and optional umbral-desktop_*.deb) in clean Debian stable and
# Ubuntu LTS containers and verifies them end to end (T-PKG-03, T-PKG-09, REQ-PKG-010).
#
#   packaging/deb/smoke.sh umbral_<version>_<arch>.deb [umbral-desktop_<version>_<arch>.deb]
#
# UMBRAL_SMOKE_IMAGE overrides with one image; otherwise UMBRAL_SMOKE_IMAGES runs the full
# Debian stable + Ubuntu LTS matrix: debian:12, debian:13, ubuntu:24.04, ubuntu:26.04.
set -euo pipefail

deb="${1:?usage: smoke.sh PATH_TO_UMBRAL_DEB [PATH_TO_DESKTOP_DEB]}"
desk_deb="${2:-}"
deb_dir="$(cd "$(dirname "$deb")" && pwd)"
deb_name="$(basename "$deb")"

desk_mount=()
desk_env=()
if [[ -n "$desk_deb" ]]; then
  desk_dir="$(cd "$(dirname "$desk_deb")" && pwd)"
  desk_name="$(basename "$desk_deb")"
  desk_mount=(-v "$desk_dir/$desk_name:/tmp/$desk_name:ro")
  desk_env=(-e "DESK_DEB=/tmp/$desk_name")
fi

if [[ -n "${UMBRAL_SMOKE_IMAGE:-}" ]]; then
  images=("$UMBRAL_SMOKE_IMAGE")
elif [[ -n "${UMBRAL_SMOKE_IMAGES:-}" ]]; then
  read -r -a images <<< "$UMBRAL_SMOKE_IMAGES"
else
  images=(debian:12 debian:13 ubuntu:24.04 ubuntu:26.04)
fi

for image in "${images[@]}"; do
  echo "deb smoke: testing on $image"
  docker run --rm --network=bridge \
    -v "$deb_dir/$deb_name:/tmp/$deb_name:ro" "${desk_mount[@]}" \
    -e "DEB=/tmp/$deb_name" "${desk_env[@]}" -e "SMOKE_IMAGE=$image" \
    "$image" bash -euo pipefail -c '
      export DEBIAN_FRONTEND=noninteractive
      apt-get update -qq

      # 1. Headless package alone, without Recommends: must resolve libc6 + libffi8 cleanly
      #    and MUST NOT pull GTK, WebKitGTK, or OpenGL libraries (REQ-PKG-010).
      apt-get install -y -qq --no-install-recommends "$DEB" >/dev/null
      for bin in umbrald umb umbral-code; do command -v "$bin" >/dev/null; done
      if dpkg-query -W -f="\${Package}\n" | grep -qiE "^(libgtk-4|libwebkitgtk|libgl1)"; then
        echo "smoke($SMOKE_IMAGE): headless umbral pulled GUI packages!" >&2
        exit 1
      fi
      umb version --no-autostart

      # Daemon autostarts from PATH and answers status.
      export XDG_RUNTIME_DIR=/tmp/rt && mkdir -m 0700 -p "$XDG_RUNTIME_DIR"
      umb status
      if command -v pkill >/dev/null; then
        pkill -x umbrald || true
      else
        killall umbrald 2>/dev/null || kill "$(pidof umbrald)" 2>/dev/null || true
      fi
      apt-get remove -y -qq umbral >/dev/null

      # 2. Reinstall with icon-cache and desktop-file tools so postinst updates the cache.
      apt-get install -y -qq hicolor-icon-theme desktop-file-utils libgtk-3-bin >/dev/null
      apt-get install -y -qq "$DEB" >/dev/null

      id=io.github.ecrespo.Umbral
      test -f /usr/share/applications/$id.desktop
      test "$(find /usr/share/icons/hicolor -name "$id*" | wc -l)" -eq 11
      grep -q "$id" /usr/share/icons/hicolor/icon-theme.cache

      # 3. Optional split desktop GUI package: installs cleanly alongside umbral with zero
      #    file conflicts, resolves all dynamic OpenGL/X11/Wayland libs, zero WebKitGTK/GTK4.
      if [ -n "${DESK_DEB:-}" ]; then
        apt-get install -y -qq --no-install-recommends "$DESK_DEB" >/dev/null
        command -v umbral-desktop >/dev/null
        test -f /usr/share/applications/$id-desktop.desktop
        if ldd /usr/bin/umbral-desktop | grep -q "not found"; then
          ldd /usr/bin/umbral-desktop >&2
          echo "smoke($SMOKE_IMAGE): umbral-desktop has unresolved shared libraries" >&2
          exit 1
        fi
        if ldd /usr/bin/umbral-desktop | grep -qiE "webkit|gtk"; then
          ldd /usr/bin/umbral-desktop >&2
          echo "smoke($SMOKE_IMAGE): umbral-desktop links WebKitGTK or GTK" >&2
          exit 1
        fi
        apt-get remove -y -qq umbral-desktop >/dev/null
        test ! -e /usr/bin/umbral-desktop
      fi

      # 4. Clean removal clears binaries and icon cache.
      apt-get remove -y -qq umbral >/dev/null
      test ! -e /usr/bin/umbrald
      if grep -qs "$id" /usr/share/icons/hicolor/icon-theme.cache; then
        echo "smoke($SMOKE_IMAGE): the icon cache still lists $id after remove" >&2
        exit 1
      fi
      echo "smoke($SMOKE_IMAGE): OK"
    '
done
