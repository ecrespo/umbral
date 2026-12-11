#!/usr/bin/env bash
# Verifies a built umbral_*.deb or umbral-desktop_*.deb (T-PKG-03, T-PKG-09, REQ-PKG-001/002/003/010).
#
#   packaging/deb/check.sh PATH_TO_DEB
#
# Dispatches on the package's `Package:` control field:
# - `umbral` (headless):
#     1. 11 hicolor files (REQ-PKG-001) + TUI .desktop (REQ-PKG-002/003) identical to kit;
#     2. umbrald, umb, umbral-code in /usr/bin, Depends names libc6 (<= UMBRAL_DEB_MAX_GLIBC) + libffi8,
#        and NEVER pulls GUI libraries (GTK, WebKit, OpenGL, X11);
#     3. .desktop passes desktop-file-validate;
#     4. postinst and postrm exist and refresh icon cache + desktop database;
#     5. systemd --user unit matches packaging/systemd, passes systemd-analyze verify, not enabled.
# - `umbral-desktop` (pure-Go Fyne v2 GUI):
#     1. /usr/bin/umbral-desktop present, executable, and links ZERO WebKitGTK or GTK libraries;
#     2. Depends names umbral (= <version>), libc6 (<= UMBRAL_DEB_MAX_GLIBC), libgl1, libx11-6,
#        libwayland-client0, and NEVER names libgtk or libwebkitgtk;
#     3. /usr/share/applications/io.github.ecrespo.Umbral-desktop.desktop valid (Exec=umbral-desktop,
#        Terminal=false, Icon=io.github.ecrespo.Umbral, StartupWMClass=io.github.ecrespo.Umbral)
#        and ships no path conflicting with `umbral` (no hicolor icons or TUI .desktop);
#     4. postinst and postrm refresh caches and never call systemctl;
#     5. copyright file present.
set -euo pipefail

deb="${1:?usage: check.sh PATH_TO_DEB}"
[[ -f "$deb" ]] || { echo "deb: $deb does not exist" >&2; exit 1; }
deb="$(realpath "$deb")"

cd "$(dirname "$0")/../.."
KIT="assets/branding/umbral-icons/linux/share"
ID="io.github.ecrespo.Umbral"
MAX_GLIBC="${UMBRAL_DEB_MAX_GLIBC:-2.36}"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
dpkg-deb -c "$deb" | awk '{print $NF}' | sed 's|^\./||' > "$work/listing"
dpkg-deb -R "$deb" "$work/root"

pkg_name="$(dpkg-deb -f "$deb" Package)"
pkg_ver="$(dpkg-deb -f "$deb" Version)"
depends="$(dpkg-deb -f "$deb" Depends)"

failed=0
fail() { echo "deb: $*" >&2; failed=1; }

check_glibc_floor() {
  local libc_ver
  libc_ver="$(printf '%s\n' "$depends" | sed -nE 's/.*libc6 \(>= ([0-9.]+)\).*/\1/p')"
  if [[ -z "$libc_ver" ]]; then
    fail "Depends ($depends) does not pin libc6 (>= version)"
  elif ! dpkg --compare-versions "$libc_ver" le "$MAX_GLIBC"; then
    fail "Depends libc6 (>= $libc_ver) exceeds Debian stable baseline $MAX_GLIBC (REQ-PKG-010)"
  fi
}

check_maintainer_scripts() {
  for script in postinst postrm; do
    local file="$work/root/DEBIAN/$script"
    if [[ ! -x "$file" ]]; then
      fail "DEBIAN/$script is missing or not executable"
      continue
    fi
    for tool in gtk-update-icon-cache update-desktop-database; do
      grep -q "$tool" "$file" || fail "DEBIAN/$script does not run $tool"
    done
  done
  for script in "$work/root/DEBIAN/"*; do
    if grep -qE 'systemctl|deb-systemd' "$script"; then
      fail "DEBIAN/$(basename "$script") calls systemctl; the unit is the user's to enable"
    fi
  done
}

case "$pkg_name" in
  umbral)
    expected=(
      "usr/share/applications/$ID.desktop"
      "usr/share/icons/hicolor/scalable/apps/$ID.svg"
      "usr/share/icons/hicolor/symbolic/apps/$ID-symbolic.svg"
    )
    for size in 16 22 24 32 48 64 128 256 512; do
      expected+=("usr/share/icons/hicolor/${size}x${size}/apps/$ID.png")
    done

    echo "deb(umbral): 1/5 icons and .desktop listed and identical to the kit"
    icons=0
    for path in "${expected[@]}"; do
      if ! grep -qxF "$path" "$work/listing"; then
        fail "$path is not in the package"
        continue
      fi
      [[ "$path" == usr/share/icons/* ]] && icons=$((icons + 1))
      if ! cmp -s "$work/root/$path" "$KIT/${path#usr/share/}"; then
        fail "$path differs from the branding kit"
      fi
    done
    [[ $icons -eq 11 ]] || fail "$icons icon files where REQ-PKG-001 names 11"

    echo "deb(umbral): 2/5 headless binaries and dependencies"
    for bin in umbrald umb umbral-code; do
      [[ -x "$work/root/usr/bin/$bin" ]] || fail "usr/bin/$bin is missing or not executable"
    done
    if [[ -e "$work/root/usr/bin/umbral-desktop" ]]; then
      fail "headless umbral package must not ship usr/bin/umbral-desktop"
    fi
    for pkg in libc6 libffi8; do
      [[ ", $depends," =~ ,\ $pkg(\ \([^\)]*\))?, ]] || fail "Depends ($depends) does not name $pkg"
    done
    check_glibc_floor
    if printf '%s\n' "$depends" | grep -qiE 'gtk|webkit|libgl1|libx11|wayland'; then
      fail "headless umbral Depends ($depends) must not pull GUI libraries (REQ-PKG-010)"
    fi

    echo "deb(umbral): 3/5 the packaged .desktop file"
    desktop="$work/root/usr/share/applications/$ID.desktop"
    if ! command -v desktop-file-validate >/dev/null; then
      fail "desktop-file-validate is not installed (desktop-file-utils)"
    elif [[ -f "$desktop" ]]; then
      desktop-file-validate "$desktop" || fail "desktop-file-validate rejects the packaged file"
      for line in "Icon=$ID" "StartupWMClass=$ID" "Exec=umbral-code" "Terminal=true"; do
        grep -qxF "$line" "$desktop" || fail "the packaged .desktop lacks $line"
      done
    fi

    echo "deb(umbral): 4/5 maintainer scripts"
    check_maintainer_scripts

    echo "deb(umbral): 5/5 the systemd --user unit, not enabled"
    unit="usr/lib/systemd/user/umbrald.service"
    if ! grep -qxF "$unit" "$work/listing"; then
      fail "$unit is not in the package"
    else
      cmp -s "$work/root/$unit" packaging/systemd/umbrald.service || fail "$unit differs from packaging/systemd"
      grep -qxF "ExecStart=/usr/bin/umbrald" "$work/root/$unit" || fail "$unit does not run /usr/bin/umbrald"
      if command -v systemd-analyze >/dev/null; then
        sed "s|^ExecStart=/usr/bin/umbrald|ExecStart=$work/root/usr/bin/umbrald|" "$work/root/$unit" > "$work/umbrald.service"
        systemd-analyze --user verify "$work/umbrald.service" || fail "systemd-analyze rejects $unit"
      fi
    fi
    if grep -q '\.wants/' "$work/listing"; then
      fail "the package ships a .wants link, which enables a unit"
    fi
    ;;

  umbral-desktop)
    echo "deb(umbral-desktop): 1/5 pure-Go Fyne desktop binary (zero WebKitGTK/GTK)"
    bin="$work/root/usr/bin/umbral-desktop"
    if [[ ! -x "$bin" ]]; then
      fail "usr/bin/umbral-desktop is missing or not executable"
    elif command -v readelf >/dev/null && readelf -d "$bin" 2>/dev/null | grep -qiE 'webkit|gtk'; then
      fail "usr/bin/umbral-desktop links WebKitGTK or GTK (violates REQ-DSK-004)"
    fi

    echo "deb(umbral-desktop): 2/5 dependencies (umbral + OpenGL/X11/Wayland, zero WebKitGTK)"
    if [[ ", $depends," != *", umbral (= $pkg_ver),"* ]]; then
      fail "Depends ($depends) must pin umbral (= $pkg_ver)"
    fi
    for pkg in libc6 libgl1 libx11-6 libwayland-client0; do
      [[ ", $depends," =~ ,\ $pkg(\ \([^\)]*\))?, ]] || fail "Depends ($depends) does not name $pkg"
    done
    check_glibc_floor
    if printf '%s\n' "$depends" | grep -qiE 'gtk|webkit'; then
      fail "umbral-desktop Depends ($depends) must not pull GTK or WebKitGTK (REQ-DSK-004)"
    fi

    echo "deb(umbral-desktop): 3/5 desktop entry and zero file conflicts with umbral"
    desktop="$work/root/usr/share/applications/$ID-desktop.desktop"
    if ! command -v desktop-file-validate >/dev/null; then
      fail "desktop-file-validate is not installed (desktop-file-utils)"
    elif [[ ! -f "$desktop" ]]; then
      fail "usr/share/applications/$ID-desktop.desktop is missing"
    else
      desktop-file-validate "$desktop" || fail "desktop-file-validate rejects $ID-desktop.desktop"
      for line in "Icon=$ID" "StartupWMClass=$ID" "Exec=umbral-desktop" "Terminal=false"; do
        grep -qxF "$line" "$desktop" || fail "$ID-desktop.desktop lacks $line"
      done
    fi
    if grep -qxF "usr/share/applications/$ID.desktop" "$work/listing" || grep -q '^usr/share/icons/hicolor/' "$work/listing"; then
      fail "umbral-desktop ships paths owned by headless umbral (dpkg file conflict)"
    fi

    echo "deb(umbral-desktop): 4/5 maintainer scripts"
    check_maintainer_scripts

    echo "deb(umbral-desktop): 5/5 copyright file"
    [[ -f "$work/root/usr/share/doc/umbral-desktop/copyright" ]] || fail "usr/share/doc/umbral-desktop/copyright is missing"
    ;;

  *)
    fail "unexpected Package name: $pkg_name"
    ;;
esac

if [[ $failed -ne 0 ]]; then
  echo "deb: FAILED" >&2
  exit 1
fi
echo "deb: OK ($(basename "$deb"))"
