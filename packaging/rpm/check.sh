#!/usr/bin/env bash
# Verifies a built umbral-*.rpm or umbral-desktop-*.rpm (T-PKG-10, REQ-PKG-011).
#
#   packaging/rpm/check.sh PATH_TO_RPM
#
# Runs natively when `rpm` and `rpm2cpio` are installed; otherwise executes inside
# packaging/rpm/Dockerfile.
set -euo pipefail

rpm_file="${1:?usage: check.sh PATH_TO_RPM}"
[[ -f "$rpm_file" ]] || { echo "rpm: $rpm_file does not exist" >&2; exit 1; }
rpm_abs="$(realpath "$rpm_file")"

here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"

if ! command -v rpm >/dev/null 2>&1 || ! command -v rpm2cpio >/dev/null 2>&1 || ! command -v desktop-file-validate >/dev/null 2>&1; then
  docker build -q -t umbral-rpm-build "$here" >/dev/null
  docker run --rm \
    -v "$root:/src:ro" \
    -v "$(dirname "$rpm_abs"):/in-rpm:ro" \
    -e "UMBRAL_RPM_MAX_GLIBC=${UMBRAL_RPM_MAX_GLIBC:-2.36}" \
    -u "$(id -u):$(id -g)" \
    umbral-rpm-build \
    /src/packaging/rpm/check.sh "/in-rpm/$(basename "$rpm_abs")"
  exit 0
fi

cd "$root"
KIT="assets/branding/umbral-icons/linux/share"
ID="io.github.ecrespo.Umbral"
MAX_GLIBC="${UMBRAL_RPM_MAX_GLIBC:-2.36}"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/root"

rpm -qp --list "$rpm_abs" | sed 's|^/||' > "$work/listing"
( cd "$work/root" && rpm2cpio "$rpm_abs" | cpio -idm --quiet )

pkg_name="$(rpm -qp --qf '%{NAME}' "$rpm_abs")"
pkg_vr="$(rpm -qp --qf '%{VERSION}-%{RELEASE}' "$rpm_abs")"
requires="$(rpm -qp --requires "$rpm_abs")"
recommends="$(rpm -qp --recommends "$rpm_abs" 2>/dev/null || true)"
scripts="$(rpm -qp --scripts "$rpm_abs")"

failed=0
fail() { echo "rpm: $*" >&2; failed=1; }

check_glibc_floor() {
  local libc_ver
  libc_ver="$(printf '%s\n' "$requires" | sed -nE 's/^glibc >= ([0-9.]+)$/\1/p' | head -1)"
  if [[ -z "$libc_ver" ]]; then
    fail "Requires does not pin glibc >= version"
  else
    # Compare versions using sort -V: libc_ver must be <= MAX_GLIBC.
    local top
    top="$(printf '%s\n%s\n' "$libc_ver" "$MAX_GLIBC" | sort -V | tail -1)"
    if [[ "$top" != "$MAX_GLIBC" ]]; then
      fail "Requires glibc >= $libc_ver exceeds baseline $MAX_GLIBC (REQ-PKG-011)"
    fi
  fi
}

check_scripts() {
  for section in postinstall postuninstall; do
    printf '%s\n' "$scripts" | grep -q "$section" || fail "missing $section scriptlet"
  done
  for tool in gtk-update-icon-cache update-desktop-database; do
    printf '%s\n' "$scripts" | grep -q "$tool" || fail "scriptlets do not run $tool"
  done
  if printf '%s\n' "$scripts" | grep -qE 'systemctl|systemd_user_post'; then
    fail "scriptlets invoke systemctl/systemd_user_post; the unit must stay disabled by default"
  fi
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

    echo "rpm(umbral): 1/5 icons and .desktop listed and identical to the kit"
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

    echo "rpm(umbral): 2/5 headless binaries and dependencies"
    for bin in umbrald umb umbral-code; do
      [[ -x "$work/root/usr/bin/$bin" ]] || fail "usr/bin/$bin is missing or not executable"
    done
    if [[ -e "$work/root/usr/bin/umbral-desktop" ]]; then
      fail "headless umbral RPM must not ship usr/bin/umbral-desktop"
    fi
    check_glibc_floor
    printf '%s\n' "$requires" | grep -qxF "libffi" || fail "Requires does not name libffi"
    printf '%s\n' "$recommends" | grep -qxF "git" || fail "Recommends does not name git"
    if printf '%s\n' "$requires" | grep -qiE 'gtk|webkit|libglvnd|libX11|wayland'; then
      fail "headless umbral Requires must not pull GUI libraries (REQ-PKG-011)"
    fi

    echo "rpm(umbral): 3/5 the packaged .desktop file"
    desktop="$work/root/usr/share/applications/$ID.desktop"
    if ! command -v desktop-file-validate >/dev/null; then
      fail "desktop-file-validate is not installed"
    elif [[ -f "$desktop" ]]; then
      desktop-file-validate "$desktop" || fail "desktop-file-validate rejects $desktop"
      for line in "Icon=$ID" "StartupWMClass=$ID" "Exec=umbral-code" "Terminal=true"; do
        grep -qxF "$line" "$desktop" || fail "the packaged .desktop lacks $line"
      done
    fi

    echo "rpm(umbral): 4/5 scriptlets"
    check_scripts

    echo "rpm(umbral): 5/5 systemd --user unit, not enabled"
    unit="usr/lib/systemd/user/umbrald.service"
    if ! grep -qxF "$unit" "$work/listing"; then
      fail "$unit is not in the package"
    else
      cmp -s "$work/root/$unit" packaging/systemd/umbrald.service || fail "$unit differs from packaging/systemd"
      grep -qxF "ExecStart=/usr/bin/umbrald" "$work/root/$unit" || fail "$unit does not run /usr/bin/umbrald"
    fi
    if grep -q '\.wants/' "$work/listing"; then
      fail "the package ships a .wants link, which enables a unit"
    fi
    ;;

  umbral-desktop)
    echo "rpm(umbral-desktop): 1/5 pure-Go Fyne desktop binary (zero WebKitGTK/GTK)"
    bin="$work/root/usr/bin/umbral-desktop"
    if [[ ! -x "$bin" ]]; then
      fail "usr/bin/umbral-desktop is missing or not executable"
    elif command -v readelf >/dev/null && readelf -d "$bin" 2>/dev/null | grep -qiE 'webkit|gtk'; then
      fail "usr/bin/umbral-desktop links WebKitGTK or GTK (violates REQ-DSK-004)"
    fi

    echo "rpm(umbral-desktop): 2/5 dependencies (umbral + OpenGL/X11/Wayland, zero WebKitGTK)"
    printf '%s\n' "$requires" | grep -qxF "umbral = $pkg_vr" || fail "Requires must pin umbral = $pkg_vr"
    check_glibc_floor
    for pkg in libglvnd-glx libX11 libwayland-client; do
      printf '%s\n' "$requires" | grep -qxF "$pkg" || fail "Requires does not name $pkg"
    done
    if printf '%s\n' "$requires" | grep -qiE 'gtk|webkit'; then
      fail "umbral-desktop Requires must not pull GTK or WebKitGTK (REQ-DSK-004)"
    fi

    echo "rpm(umbral-desktop): 3/5 desktop entry and zero file conflicts with umbral"
    desktop="$work/root/usr/share/applications/$ID-desktop.desktop"
    if ! command -v desktop-file-validate >/dev/null; then
      fail "desktop-file-validate is not installed"
    elif [[ ! -f "$desktop" ]]; then
      fail "usr/share/applications/$ID-desktop.desktop is missing"
    else
      desktop-file-validate "$desktop" || fail "desktop-file-validate rejects $desktop"
      for line in "Icon=$ID" "StartupWMClass=$ID" "Exec=umbral-desktop" "Terminal=false"; do
        grep -qxF "$line" "$desktop" || fail "$ID-desktop.desktop lacks $line"
      done
    fi
    if grep -qxF "usr/share/applications/$ID.desktop" "$work/listing" || grep -q '^usr/share/icons/hicolor/' "$work/listing"; then
      fail "umbral-desktop ships paths owned by headless umbral (RPM file conflict)"
    fi

    echo "rpm(umbral-desktop): 4/5 scriptlets"
    check_scripts

    echo "rpm(umbral-desktop): 5/5 license file"
    [[ -f "$work/root/usr/share/licenses/umbral-desktop/LICENSE" ]] || fail "LICENSE file is missing"
    ;;

  *)
    fail "unexpected RPM Name: $pkg_name"
    ;;
esac

if [[ $failed -ne 0 ]]; then
  echo "rpm: FAILED" >&2
  exit 1
fi
echo "rpm: OK ($(basename "$rpm_abs"))"
