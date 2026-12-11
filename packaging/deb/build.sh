#!/usr/bin/env bash
# Builds Debian packages from binaries already built (T-PKG-03, T-PKG-09, REQ-PKG-010):
#   - umbral_<version>_<arch>.deb          (headless: umbrald, umb, umbral-code, icons, TUI .desktop, systemd --user unit)
#   - umbral-desktop_<version>_<arch>.deb  (pure-Go Fyne v2 desktop GUI depending on umbral + OpenGL/X11/Wayland)
#
#   packaging/deb/build.sh [--require-desktop] BIN_DIR VERSION OUT_DIR
#   packaging/deb/build.sh --version-of GIT_DESCRIBE    (prints the Debian version only)
#
# BIN_DIR holds umbrald, umb, umbral-code, and optionally umbral-desktop (required when
# --require-desktop is passed). Icons and the TUI .desktop file are copied from the branding
# kit as they are — REQ-PKG-006 forbids regenerating them.
#
# libghostty-vt is linked statically (its -static pkg-config file), so the only shared library
# the headless binaries link is libc; Depends names the newest glibc symbol version they
# reference plus libffi8 (opened dynamically by yzma at startup, delta `2026-11-deb-libffi`).
set -euo pipefail

# deb_version maps what `git describe --tags --always --dirty` printed to a Debian version that
# sorts the way releases do. Only a tag shaped vMAJOR.MINOR.PATCH counts as a release:
#   v0.1.0                -> 0.1.0
#   v0.1.0-rc.1           -> 0.1.0~rc.1          (a prerelease sorts below its release)
#   v0.1.0-3-gabc1234     -> 0.1.0+3.gabc1234    (commits after a tag sort above it)
#   e0a93d1 / 7f3e2a1     -> 0.0.0+git.e0a93d1   (no tag: below every release, even a hash
#                                                 that happens to start with a digit)
# and a -dirty suffix becomes .dirty on the last part.
deb_version() {
  local v="${1#v}" re='^([0-9]+\.[0-9]+\.[0-9]+)(-([0-9A-Za-z.]+))?(-([0-9]+)-g([0-9a-f]+))?(-dirty)?$'
  if [[ "$v" =~ $re ]]; then
    local out="${BASH_REMATCH[1]}"
    [[ -n "${BASH_REMATCH[3]}" ]] && out+="~${BASH_REMATCH[3]}"
    [[ -n "${BASH_REMATCH[4]}" ]] && out+="+${BASH_REMATCH[5]}.g${BASH_REMATCH[6]}"
    if [[ -n "${BASH_REMATCH[7]}" ]]; then
      [[ "$out" == *+* ]] && out+=".dirty" || out+="+dirty"
    fi
    printf '%s\n' "$out"
  else
    printf '0.0.0+git.%s\n' "${v//-/.}"
  fi
}

if [[ "${1:-}" == "--version-of" ]]; then
  deb_version "${2:?usage: build.sh --version-of GIT_DESCRIBE}"
  exit 0
fi

require_desktop=0
if [[ "${1:-}" == "--require-desktop" ]]; then
  require_desktop=1
  shift
fi

bin_dir="${1:?usage: build.sh [--require-desktop] BIN_DIR VERSION OUT_DIR}"
version="${2:?usage: build.sh [--require-desktop] BIN_DIR VERSION OUT_DIR}"
out_dir="${3:?usage: build.sh [--require-desktop] BIN_DIR VERSION OUT_DIR}"

here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"
KIT="$root/assets/branding/umbral-icons/linux/share"
DESKTOP_ENTRY="$root/packaging/desktop/io.github.ecrespo.Umbral-desktop.desktop"

deb_version="$(deb_version "$version")"

# The binaries are built for the host unless ARCH says otherwise; a cross build sets it.
arch="${ARCH:-$(dpkg --print-architecture)}"

# Modes and mtimes come from here, not from the builder's umask and clock, so two builds of
# one commit produce the same package.
umask 022
export SOURCE_DATE_EPOCH="${SOURCE_DATE_EPOCH:-$(git -C "$root" log -1 --format=%ct)}"
stage_base="$(mktemp -d)"
trap 'rm -rf "$stage_base"' EXIT

max_glibc_of() {
  for b in "$@"; do
    objdump -T "$b" | grep -o 'GLIBC_[0-9.]*' || true
  done | sed 's/GLIBC_//' | sort -uV | tail -1
}

# --- 1. Headless package: umbral --------------------------------------------------------
stage="$stage_base/umbral"
install -d -m 0755 "$stage" "$stage/DEBIAN" "$stage/usr/bin" "$stage/usr/share/doc/umbral"
for bin in umbrald umb umbral-code; do
  install -m 0755 "$bin_dir/$bin" "$stage/usr/bin/$bin"
done
( cd "$KIT" && find applications icons/hicolor -type f ) | while IFS= read -r file; do
  install -D -m 0644 "$KIT/$file" "$stage/usr/share/$file"
done
install -m 0644 "$root/LICENSE" "$stage/usr/share/doc/umbral/copyright"
# The systemd --user unit, not enabled: nothing in DEBIAN/ calls systemctl (T-PKG-06).
install -D -m 0644 "$root/packaging/systemd/umbrald.service" "$stage/usr/lib/systemd/user/umbrald.service"

glibc="$(max_glibc_of "$stage/usr/bin/umbrald" "$stage/usr/bin/umb" "$stage/usr/bin/umbral-code")"
[[ -n "$glibc" ]] || { echo "build.sh: no GLIBC symbol version found in headless binaries" >&2; exit 1; }

installed_kib="$(du -sk --exclude=DEBIAN "$stage" | cut -f1)"

cat > "$stage/DEBIAN/control" <<EOF
Package: umbral
Version: $deb_version
Architecture: $arch
Maintainer: Ernesto Crespo <ecrespo@users.noreply.github.com>
Installed-Size: $installed_kib
Depends: libc6 (>= $glibc), libffi8
Recommends: git
Section: utils
Priority: optional
Homepage: https://github.com/ecrespo/umbral
Description: local-first agentic terminal
 Umbral is a terminal whose daemon, umbrald, owns PTY sessions, command blocks,
 an agent with local or remote models, and MCP servers. umbral-code and umb are
 thin clients of that daemon.
EOF
install -m 0755 "$here/postinst" "$here/postrm" "$stage/DEBIAN/"
find "$stage" -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +

mkdir -p "$out_dir"
deb="$out_dir/umbral_${deb_version}_${arch}.deb"
dpkg-deb --root-owner-group -Zxz --build "$stage" "$deb" >/dev/null
echo "$deb"

# --- 2. Desktop GUI package: umbral-desktop (REQ-PKG-010, REQ-DSK-004) ------------------
if [[ -x "$bin_dir/umbral-desktop" ]]; then
  dstage="$stage_base/umbral-desktop"
  install -d -m 0755 "$dstage" "$dstage/DEBIAN" "$dstage/usr/bin" \
    "$dstage/usr/share/applications" "$dstage/usr/share/doc/umbral-desktop"
  install -m 0755 "$bin_dir/umbral-desktop" "$dstage/usr/bin/umbral-desktop"
  install -m 0644 "$DESKTOP_ENTRY" "$dstage/usr/share/applications/io.github.ecrespo.Umbral-desktop.desktop"
  install -m 0644 "$root/LICENSE" "$dstage/usr/share/doc/umbral-desktop/copyright"

  desk_glibc="$(max_glibc_of "$dstage/usr/bin/umbral-desktop")"
  [[ -n "$desk_glibc" ]] || { echo "build.sh: no GLIBC symbol version found in umbral-desktop" >&2; exit 1; }
  desk_kib="$(du -sk --exclude=DEBIAN "$dstage" | cut -f1)"

  # Pure-Go Fyne v2 runtime libraries: standard OpenGL + X11/Wayland, zero GTK 4 / WebKitGTK 6.0.
  cat > "$dstage/DEBIAN/control" <<EOF
Package: umbral-desktop
Version: $deb_version
Architecture: $arch
Maintainer: Ernesto Crespo <ecrespo@users.noreply.github.com>
Installed-Size: $desk_kib
Depends: umbral (= $deb_version), libc6 (>= $desk_glibc), libgl1, libx11-6, libwayland-client0, libxcursor1, libxrandr2, libxinerama1, libxi6, libxkbcommon0
Section: utils
Priority: optional
Homepage: https://github.com/ecrespo/umbral
Description: local-first agentic terminal (desktop GUI client)
 Native pure-Go Fyne v2 desktop client for Umbral with split terminal panes,
 threads, per-hunk diff review, worktree file editor, and MCP digest-pinned trust.
EOF
  install -m 0755 "$here/postinst" "$here/postrm" "$dstage/DEBIAN/"
  find "$dstage" -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +

  ddeb="$out_dir/umbral-desktop_${deb_version}_${arch}.deb"
  dpkg-deb --root-owner-group -Zxz --build "$dstage" "$ddeb" >/dev/null
  echo "$ddeb"
elif [[ "$require_desktop" -eq 1 ]]; then
  echo "build.sh: --require-desktop set but $bin_dir/umbral-desktop is missing or not executable" >&2
  exit 1
fi
