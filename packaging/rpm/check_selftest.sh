#!/usr/bin/env bash
# Proves packaging/rpm/check.sh rejects broken umbral and umbral-desktop RPMs (T-PKG-10, REQ-PKG-011).
#
#   packaging/rpm/check_selftest.sh umbral-*.rpm [umbral-desktop-*.rpm]
#
# Runs natively when `rpmbuild` and `rpmdev-vercmp` are installed; otherwise delegates to
# packaging/rpm/Dockerfile.
set -euo pipefail

rpm_file="${1:?usage: check_selftest.sh PATH_TO_UMBRAL_RPM [PATH_TO_DESKTOP_RPM]}"
desk_rpm="${2:-}"
here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"

rpm_file="$(realpath "$rpm_file")"
if [[ -n "$desk_rpm" ]]; then
  desk_rpm="$(realpath "$desk_rpm")"
fi

if ! command -v rpmbuild >/dev/null 2>&1 || ! command -v rpmdev-vercmp >/dev/null 2>&1 || ! command -v desktop-file-validate >/dev/null 2>&1; then
  mounts=(-v "$root:/src:ro" -v "$(dirname "$rpm_file"):/in-rpm:ro")
  args=("/in-rpm/$(basename "$rpm_file")")
  if [[ -n "$desk_rpm" ]]; then
    if [[ "$(dirname "$desk_rpm")" != "$(dirname "$rpm_file")" ]]; then
      mounts+=(-v "$(dirname "$desk_rpm"):/in-drpm:ro")
      args+=("/in-drpm/$(basename "$desk_rpm")")
    else
      args+=("/in-rpm/$(basename "$desk_rpm")")
    fi
  fi
  docker build -q -t umbral-rpm-build "$here" >/dev/null
  docker run --rm "${mounts[@]}" -u "$(id -u):$(id -g)" umbral-rpm-build \
    /src/packaging/rpm/check_selftest.sh "${args[@]}"
  exit 0
fi

ID="io.github.ecrespo.Umbral"
"$here/check.sh" "$rpm_file" >/dev/null || { echo "rpm selftest: good umbral RPM failed" >&2; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
failed=0

rebuild_mutant() {
  local base_rpm="$1" name="$2" spec_edit="$3" root_edit="${4:-:}"
  rm -rf "$work/m" && mkdir -p "$work/m"/{root,rpmbuild/{BUILD,BUILDROOT,RPMS,SOURCES,SPECS,SRPMS}}
  ( cd "$work/m/root" && rpm2cpio "$base_rpm" | cpio -idm --quiet )
  ( cd "$work/m/root" && eval "$root_edit" )

  local pkg ver rel arch reqs recs post postun
  pkg="$(rpm -qp --qf '%{NAME}' "$base_rpm")"
  ver="$(rpm -qp --qf '%{VERSION}' "$base_rpm")"
  rel="$(rpm -qp --qf '%{RELEASE}' "$base_rpm")"
  arch="$(rpm -qp --qf '%{ARCH}' "$base_rpm")"
  reqs="$(rpm -qp --requires "$base_rpm" | grep -v '^rpmlib(' || true)"
  recs="$(rpm -qp --recommends "$base_rpm" 2>/dev/null || true)"
  post="$(rpm -qp --qf '%{POSTIN}' "$base_rpm" | sed 's/^(none)$//')"
  postun="$(rpm -qp --qf '%{POSTUN}' "$base_rpm" | sed 's/^(none)$//')"

  {
    echo "Name: $pkg"
    echo "Version: $ver"
    echo "Release: $rel"
    echo "Summary: Mutant test package"
    echo "License: MIT"
    echo "AutoReqProv: no"
    while IFS= read -r r; do [[ -n "$r" ]] && echo "Requires: $r"; done <<< "$reqs"
    while IFS= read -r r; do [[ -n "$r" ]] && echo "Recommends: $r"; done <<< "$recs"
    echo "%description"
    echo "Mutant"
    echo "%install"
    echo "cp -a \"$work/m/root\"/. %{buildroot}/"
    echo "%post"
    printf '%s\n' "$post"
    echo "%postun"
    printf '%s\n' "$postun"
    echo "%files"
    ( cd "$work/m/root" && find . -type f -o -type l | sed 's|^\.||' )
  } > "$work/m/rpmbuild/SPECS/mutant.spec"

  eval "$spec_edit"

  rpmbuild --quiet --target "$arch" \
    --define "_topdir $work/m/rpmbuild" \
    --define "_binary_payload w0.gzdio" \
    --define "__strip /bin/true" \
    --define "_build_id_links none" \
    -bb "$work/m/rpmbuild/SPECS/mutant.spec"

  local out="$work/m/rpmbuild/RPMS/$arch/${pkg}-${ver}-${rel}.${arch}.rpm"
  if "$here/check.sh" "$out" >/dev/null 2>&1; then
    echo "rpm selftest: check.sh accepted mutant ($name)" >&2
    failed=1
  else
    echo "rpm selftest: rejected $name"
  fi
}

rebuild_mutant "$rpm_file" "missing 64 px icon" ":" "rm usr/share/icons/hicolor/64x64/apps/$ID.png"
rebuild_mutant "$rpm_file" "altered symbolic icon" ":" "echo '<svg/>' > usr/share/icons/hicolor/symbolic/apps/$ID-symbolic.svg"
rebuild_mutant "$rpm_file" "missing libffi dependency" "sed -i '/^Requires: libffi$/d' \"$work/m/rpmbuild/SPECS/mutant.spec\""
rebuild_mutant "$rpm_file" "missing git Recommends" "sed -i '/^Recommends: git$/d' \"$work/m/rpmbuild/SPECS/mutant.spec\""
rebuild_mutant "$rpm_file" "headless umbral requiring gtk4" "sed -i '/^AutoReqProv:/a Requires: gtk4' \"$work/m/rpmbuild/SPECS/mutant.spec\""
rebuild_mutant "$rpm_file" "headless umbral requiring glibc 2.39" "sed -i -E 's/^Requires: glibc >= [0-9.]+/Requires: glibc >= 2.39/' \"$work/m/rpmbuild/SPECS/mutant.spec\""
rebuild_mutant "$rpm_file" "missing systemd unit" ":" "rm usr/lib/systemd/user/umbrald.service"
rebuild_mutant "$rpm_file" "post script calling systemctl" "sed -i '/^%post$/a systemctl --global enable umbrald.service' \"$work/m/rpmbuild/SPECS/mutant.spec\""

if [[ -n "$desk_rpm" ]]; then
  "$here/check.sh" "$desk_rpm" >/dev/null || { echo "rpm selftest: good umbral-desktop RPM failed" >&2; exit 1; }
  rebuild_mutant "$desk_rpm" "desktop missing usr/bin/umbral-desktop" ":" "rm usr/bin/umbral-desktop"
  rebuild_mutant "$desk_rpm" "desktop missing libglvnd-glx" "sed -i '/^Requires: libglvnd-glx$/d' \"$work/m/rpmbuild/SPECS/mutant.spec\""
  rebuild_mutant "$desk_rpm" "desktop requiring webkitgtk6.0" "sed -i '/^AutoReqProv:/a Requires: webkitgtk6.0' \"$work/m/rpmbuild/SPECS/mutant.spec\""
  rebuild_mutant "$desk_rpm" "desktop shipping conflicting TUI .desktop" ":" "cp usr/share/applications/$ID-desktop.desktop usr/share/applications/$ID.desktop"
  rebuild_mutant "$desk_rpm" "desktop .desktop running umbral-code" ":" "sed -i 's/^Exec=.*/Exec=umbral-code/' usr/share/applications/$ID-desktop.desktop"
fi

version_of() { "$here/build.sh" --version-of "$1"; }
sorts_below() {
  local low high rc=0
  low="$(version_of "$1")" high="$(version_of "$2")"
  rpmdev-vercmp "$low" "$high" >/dev/null 2>&1 || rc=$?
  if [[ "$rc" -eq 12 ]]; then
    echo "rpm selftest: $1 ($low) sorts below $2 ($high)"
  else
    echo "rpm selftest: $1 ($low) does not sort below $2 ($high) (vercmp=$rc)" >&2
    failed=1
  fi
}
sorts_below 7f3e2a1 v0.1.0
sorts_below e0a93d1-dirty v0.0.1
sorts_below v0.1.0-rc.1 v0.1.0
sorts_below v0.1.0-rc.1-2-gabc1234 v0.1.0
sorts_below v0.1.0 v0.1.0-3-gabc1234
sorts_below v0.1.0-3-gabc1234 v0.1.1

[[ $failed -eq 0 ]] || exit 1
echo "rpm selftest: OK"
