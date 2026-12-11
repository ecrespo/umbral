#!/usr/bin/env bash
# Proves packaging/deb/check.sh rejects broken umbral and umbral-desktop packages (T-PKG-03, T-PKG-09).
#
#   packaging/deb/check_selftest.sh umbral_<version>_<arch>.deb [umbral-desktop_<version>_<arch>.deb]
#
# A checker that passes everything passes silently, so each case below rebuilds the good
# package with one defect and asserts check.sh fails on it.
set -euo pipefail

deb="${1:?usage: check_selftest.sh PATH_TO_UMBRAL_DEB [PATH_TO_DESKTOP_DEB]}"
desk_deb="${2:-}"
here="$(cd "$(dirname "$0")" && pwd)"
ID="io.github.ecrespo.Umbral"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

"$here/check.sh" "$deb" >/dev/null || { echo "deb selftest: the good umbral package fails" >&2; exit 1; }

failed=0
mutant_on() {
  local base_deb="$1" name="$2" edit="$3"
  rm -rf "$work/root" && dpkg-deb -R "$base_deb" "$work/root"
  ( cd "$work/root" && eval "$edit" )
  dpkg-deb -Znone --root-owner-group --build "$work/root" "$work/mutant.deb" >/dev/null
  if "$here/check.sh" "$work/mutant.deb" >/dev/null 2>&1; then
    echo "deb selftest: check.sh accepted a package with $name" >&2
    failed=1
  else
    echo "deb selftest: rejected $name"
  fi
}

mutant_on "$deb" "the 64 px icon missing" "rm usr/share/icons/hicolor/64x64/apps/$ID.png"
mutant_on "$deb" "a symbolic icon not the kit's" "echo '<svg/>' > usr/share/icons/hicolor/symbolic/apps/$ID-symbolic.svg"
mutant_on "$deb" "a .desktop naming another icon" "sed -i 's/^Icon=.*/Icon=utilities-terminal/' usr/share/applications/$ID.desktop"
mutant_on "$deb" "a postinst that refreshes nothing" "sed -i '/gtk-update-icon-cache/d' DEBIAN/postinst"
mutant_on "$deb" "no systemd --user unit" "rm usr/lib/systemd/user/umbrald.service"
mutant_on "$deb" "a unit running another binary" "sed -i 's|^ExecStart=.*|ExecStart=/usr/bin/umb status|' usr/lib/systemd/user/umbrald.service"
mutant_on "$deb" "no dependency on libffi8" "sed -i -E 's/^(Depends:.*), libffi8.*/\\1/' DEBIAN/control"
mutant_on "$deb" "a postinst that enables the unit" "echo 'systemctl --global enable umbrald.service' >> DEBIAN/postinst"
mutant_on "$deb" "headless umbral depending on libgtk-4-1" "sed -i -E 's/^(Depends:.*)/\\1, libgtk-4-1/' DEBIAN/control"
mutant_on "$deb" "headless umbral requiring glibc 2.39" "sed -i -E 's/libc6 \\(>= [0-9.]+\\)/libc6 (>= 2.39)/' DEBIAN/control"

if [[ -n "$desk_deb" ]]; then
  "$here/check.sh" "$desk_deb" >/dev/null || { echo "deb selftest: the good umbral-desktop package fails" >&2; exit 1; }
  mutant_on "$desk_deb" "desktop missing usr/bin/umbral-desktop" "rm usr/bin/umbral-desktop"
  mutant_on "$desk_deb" "desktop missing libgl1 dependency" "sed -i -E 's/, libgl1//' DEBIAN/control"
  mutant_on "$desk_deb" "desktop depending on libwebkitgtk-6.0-4" "sed -i -E 's/^(Depends:.*)/\\1, libwebkitgtk-6.0-4/' DEBIAN/control"
  mutant_on "$desk_deb" "desktop shipping conflicting TUI .desktop" "cp usr/share/applications/$ID-desktop.desktop usr/share/applications/$ID.desktop"
  mutant_on "$desk_deb" "desktop .desktop running umbral-code" "sed -i 's/^Exec=.*/Exec=umbral-code/' usr/share/applications/$ID-desktop.desktop"
  mutant_on "$desk_deb" "desktop requiring glibc 2.39" "sed -i -E 's/libc6 \\(>= [0-9.]+\\)/libc6 (>= 2.39)/' DEBIAN/control"
fi

# The version scheme: each pair must sort as a release would, the untagged hash that starts
# with a digit included, or apt would never upgrade from a development build to 0.1.0.
version_of() { "$here/build.sh" --version-of "$1"; }
sorts_below() {
  local low high
  low="$(version_of "$1")" high="$(version_of "$2")"
  if dpkg --compare-versions "$low" lt "$high"; then
    echo "deb selftest: $1 ($low) sorts below $2 ($high)"
  else
    echo "deb selftest: $1 ($low) does not sort below $2 ($high)" >&2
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
echo "deb selftest: OK"
