#!/usr/bin/env bash
# Builds reproducible Fedora x86_64/aarch64 RPM packages from pre-built Linux binaries (T-PKG-10, T-PKG-16, REQ-PKG-011, REQ-PKG-017):
#   - umbral-<rpm_version>-1.<arch>.rpm          (headless: umbrald, umb, umbral-code, icons, TUI .desktop, systemd --user unit)
#   - umbral-desktop-<rpm_version>-1.<arch>.rpm  (pure-Go Fyne v2 desktop GUI depending on umbral + OpenGL/X11/Wayland)
#
#   packaging/rpm/build.sh [--require-desktop] BIN_DIR VERSION OUT_DIR
#   packaging/rpm/build.sh --version-of GIT_DESCRIBE
#
# Runs natively when `rpmbuild` is installed; otherwise executes inside packaging/rpm/Dockerfile.
set -euo pipefail

rpm_version() {
  local v="${1#v}" re='^([0-9]+\.[0-9]+\.[0-9]+)(-([0-9A-Za-z.]+))?(-([0-9]+)-g([0-9a-f]+))?(-dirty)?$'
  if [[ "$v" =~ $re ]]; then
    local out="${BASH_REMATCH[1]}"
    [[ -n "${BASH_REMATCH[3]}" ]] && out+="~${BASH_REMATCH[3]}"
    [[ -n "${BASH_REMATCH[4]}" ]] && out+="^${BASH_REMATCH[5]}.g${BASH_REMATCH[6]}"
    if [[ -n "${BASH_REMATCH[7]}" ]]; then
      [[ "$out" == *^* ]] && out+=".dirty" || out+="^dirty"
    fi
    printf '%s\n' "$out"
  else
    printf '0.0.0^git.%s\n' "${v//-/.}"
  fi
}

if [[ "${1:-}" == "--version-of" ]]; then
  rpm_version "${2:?usage: build.sh --version-of GIT_DESCRIBE}"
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
mkdir -p "$out_dir"
bin_dir="$(cd "$bin_dir" && pwd)"
out_dir="$(cd "$out_dir" && pwd)"

if ! command -v rpmbuild >/dev/null 2>&1; then
  sde="${SOURCE_DATE_EPOCH:-$(git -C "$root" log -1 --format=%ct)}"
  docker build -q -t umbral-rpm-build "$here" >/dev/null
  flag=()
  [[ "$require_desktop" -eq 1 ]] && flag=(--require-desktop)
  docker run --rm \
    -v "$root:/src:ro" \
    -v "$bin_dir:/in-bin:ro" \
    -v "$out_dir:/out-rpm" \
    -e "SOURCE_DATE_EPOCH=$sde" \
    -e "ARCH=${ARCH:-$(uname -m)}" \
    -u "$(id -u):$(id -g)" \
    umbral-rpm-build \
    /src/packaging/rpm/build.sh "${flag[@]}" /in-bin "$version" /out-rpm
  exit 0
fi

KIT="$root/assets/branding/umbral-icons/linux/share"
DESKTOP_ENTRY="$root/packaging/desktop/io.github.ecrespo.Umbral-desktop.desktop"
rpm_ver="$(rpm_version "$version")"
arch="${ARCH:-$(uname -m)}"
umask 022
export SOURCE_DATE_EPOCH="${SOURCE_DATE_EPOCH:-$(git -C "$root" log -1 --format=%ct 2>/dev/null || date +%s)}"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
topdir="$work/rpmbuild"
mkdir -p "$topdir"/{BUILD,BUILDROOT,RPMS,SOURCES,SPECS,SRPMS}

max_glibc_of() {
  for b in "$@"; do
    objdump -T "$b" | grep -o 'GLIBC_[0-9.]*' || true
  done | sed 's/GLIBC_//' | sort -uV | tail -1
}

build_one_rpm() {
  local spec="$1"
  rpmbuild --quiet --target "$arch" \
    --define "_topdir $topdir" \
    --define "_buildhost umbral-build" \
    --define "use_source_date_epoch_as_buildtime 1" \
    --define "clamp_mtime_to_source_date_epoch 1" \
    --define "_binary_payload w2.xzdio" \
    --define "__strip /bin/true" \
    --define "_build_id_links none" \
    -bb "$spec"
}

# --- 1. Headless package: umbral --------------------------------------------------------
glibc="$(max_glibc_of "$bin_dir/umbrald" "$bin_dir/umb" "$bin_dir/umbral-code")"
[[ -n "$glibc" ]] || { echo "rpm build.sh: no GLIBC symbol version found in headless binaries" >&2; exit 1; }

cat > "$topdir/SPECS/umbral.spec" <<EOF
Name:           umbral
Version:        $rpm_ver
Release:        1
Summary:        Local-first agentic terminal
License:        MIT
URL:            https://github.com/ecrespo/umbral
AutoReqProv:    no
Requires:       glibc >= $glibc
Requires:       libffi
Recommends:     git

%description
Umbral is a terminal whose daemon, umbrald, owns PTY sessions, command blocks,
an agent with local or remote models, and MCP servers. umbral-code and umb are
thin clients of that daemon.

%install
install -d -m 0755 %{buildroot}/usr/bin
install -m 0755 "$bin_dir/umbrald" %{buildroot}/usr/bin/umbrald
install -m 0755 "$bin_dir/umb" %{buildroot}/usr/bin/umb
install -m 0755 "$bin_dir/umbral-code" %{buildroot}/usr/bin/umbral-code
( cd "$KIT" && find applications icons/hicolor -type f ) | while IFS= read -r file; do
  install -D -m 0644 "$KIT/\$file" "%{buildroot}/usr/share/\$file"
done
install -D -m 0644 "$root/packaging/systemd/umbrald.service" %{buildroot}/usr/lib/systemd/user/umbrald.service
install -D -m 0644 "$root/LICENSE" %{buildroot}/usr/share/licenses/umbral/LICENSE
find %{buildroot} -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +

%post
if command -v gtk-update-icon-cache >/dev/null 2>&1 && [ -f /usr/share/icons/hicolor/index.theme ]; then
  gtk-update-icon-cache --quiet --force /usr/share/icons/hicolor || :
fi
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database --quiet /usr/share/applications || :
fi

%postun
if command -v gtk-update-icon-cache >/dev/null 2>&1 && [ -f /usr/share/icons/hicolor/index.theme ]; then
  gtk-update-icon-cache --quiet --force /usr/share/icons/hicolor || :
fi
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database --quiet /usr/share/applications || :
fi

%files
/usr/bin/umbrald
/usr/bin/umb
/usr/bin/umbral-code
/usr/share/applications/io.github.ecrespo.Umbral.desktop
/usr/share/icons/hicolor/scalable/apps/io.github.ecrespo.Umbral.svg
/usr/share/icons/hicolor/symbolic/apps/io.github.ecrespo.Umbral-symbolic.svg
/usr/share/icons/hicolor/16x16/apps/io.github.ecrespo.Umbral.png
/usr/share/icons/hicolor/22x22/apps/io.github.ecrespo.Umbral.png
/usr/share/icons/hicolor/24x24/apps/io.github.ecrespo.Umbral.png
/usr/share/icons/hicolor/32x32/apps/io.github.ecrespo.Umbral.png
/usr/share/icons/hicolor/48x48/apps/io.github.ecrespo.Umbral.png
/usr/share/icons/hicolor/64x64/apps/io.github.ecrespo.Umbral.png
/usr/share/icons/hicolor/128x128/apps/io.github.ecrespo.Umbral.png
/usr/share/icons/hicolor/256x256/apps/io.github.ecrespo.Umbral.png
/usr/share/icons/hicolor/512x512/apps/io.github.ecrespo.Umbral.png
/usr/lib/systemd/user/umbrald.service
%license /usr/share/licenses/umbral/LICENSE
EOF

build_one_rpm "$topdir/SPECS/umbral.spec"
mkdir -p "$out_dir"
rpm_out="$out_dir/umbral-${rpm_ver}-1.${arch}.rpm"
cp "$topdir/RPMS/$arch/umbral-${rpm_ver}-1.${arch}.rpm" "$rpm_out"
echo "$rpm_out"

# --- 2. Desktop GUI package: umbral-desktop (REQ-PKG-011, REQ-DSK-004) ------------------
if [[ -x "$bin_dir/umbral-desktop" ]]; then
  desk_glibc="$(max_glibc_of "$bin_dir/umbral-desktop")"
  [[ -n "$desk_glibc" ]] || { echo "rpm build.sh: no GLIBC symbol version found in umbral-desktop" >&2; exit 1; }

  cat > "$topdir/SPECS/umbral-desktop.spec" <<EOF
Name:           umbral-desktop
Version:        $rpm_ver
Release:        1
Summary:        Local-first agentic terminal (desktop GUI client)
License:        MIT
URL:            https://github.com/ecrespo/umbral
AutoReqProv:    no
Requires:       umbral = %{version}-%{release}
Requires:       glibc >= $desk_glibc
Requires:       libglvnd-glx
Requires:       libX11
Requires:       libwayland-client
Requires:       libXcursor
Requires:       libXrandr
Requires:       libXinerama
Requires:       libXi
Requires:       libxkbcommon

%description
Native pure-Go Fyne v2 desktop client for Umbral with split terminal panes,
threads, per-hunk diff review, worktree file editor, and MCP digest-pinned trust.

%install
install -D -m 0755 "$bin_dir/umbral-desktop" %{buildroot}/usr/bin/umbral-desktop
install -D -m 0644 "$DESKTOP_ENTRY" %{buildroot}/usr/share/applications/io.github.ecrespo.Umbral-desktop.desktop
install -D -m 0644 "$root/LICENSE" %{buildroot}/usr/share/licenses/umbral-desktop/LICENSE
find %{buildroot} -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +

%post
if command -v gtk-update-icon-cache >/dev/null 2>&1 && [ -f /usr/share/icons/hicolor/index.theme ]; then
  gtk-update-icon-cache --quiet --force /usr/share/icons/hicolor || :
fi
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database --quiet /usr/share/applications || :
fi

%postun
if command -v gtk-update-icon-cache >/dev/null 2>&1 && [ -f /usr/share/icons/hicolor/index.theme ]; then
  gtk-update-icon-cache --quiet --force /usr/share/icons/hicolor || :
fi
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database --quiet /usr/share/applications || :
fi

%files
/usr/bin/umbral-desktop
/usr/share/applications/io.github.ecrespo.Umbral-desktop.desktop
%license /usr/share/licenses/umbral-desktop/LICENSE
EOF

  build_one_rpm "$topdir/SPECS/umbral-desktop.spec"
  drpm_out="$out_dir/umbral-desktop-${rpm_ver}-1.${arch}.rpm"
  cp "$topdir/RPMS/$arch/umbral-desktop-${rpm_ver}-1.${arch}.rpm" "$drpm_out"
  echo "$drpm_out"
elif [[ "$require_desktop" -eq 1 ]]; then
  echo "rpm build.sh: --require-desktop set but $bin_dir/umbral-desktop is missing or not executable" >&2
  exit 1
fi
