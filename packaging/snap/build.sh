#!/usr/bin/env bash
# Builds umbral_<version>_<arch>.snap (confinement: classic) from pre-built Debian-12-baseline
# binaries and the verified branding kit (T-PKG-12, T-PKG-16, REQ-PKG-013, REQ-PKG-017).
#
#   packaging/snap/build.sh BIN_DIR VERSION OUT_DIR
#
# Uses `snap pack` (real snapd metadata validator + squashfs packer) when installed, or
# `mksquashfs` as a portable fallback.
set -euo pipefail

bin_dir="${1:?usage: build.sh BIN_DIR VERSION OUT_DIR}"
version="${2:?usage: build.sh BIN_DIR VERSION OUT_DIR}"
out_dir="${3:?usage: build.sh BIN_DIR VERSION OUT_DIR}"

here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"
KIT="$root/assets/branding/umbral-icons/linux/share"
DESKTOP_ENTRY="$root/packaging/desktop/io.github.ecrespo.Umbral-desktop.desktop"
ID="io.github.ecrespo.Umbral"

for bin in umbrald umb umbral-code umbral-desktop; do
  [[ -x "$bin_dir/$bin" ]] || { echo "snap build: $bin_dir/$bin is missing or not executable" >&2; exit 1; }
done

snap_ver="${version#v}"
snap_ver="${snap_ver:0:32}"
default_arch="$(uname -m)"
case "$default_arch" in
  x86_64|amd64) default_arch="amd64" ;;
  aarch64|arm64) default_arch="arm64" ;;
  *) echo "snap build: unsupported architecture '$default_arch'" >&2; exit 1 ;;
esac
arch="${SNAP_ARCH:-$default_arch}"

umask 022
export SOURCE_DATE_EPOCH="${SOURCE_DATE_EPOCH:-$(git -C "$root" log -1 --format=%ct 2>/dev/null || date +%s)}"

stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
chmod 0755 "$stage"

install -d -m 0755 "$stage/bin" "$stage/meta/gui" "$stage/usr/share/applications" "$stage/usr/share/doc/umbral"
for bin in umbrald umb umbral-code umbral-desktop; do
  install -m 0755 "$bin_dir/$bin" "$stage/bin/$bin"
done
( cd "$KIT" && find icons/hicolor -type f ) | while IFS= read -r file; do
  install -D -m 0644 "$KIT/$file" "$stage/usr/share/$file"
done
install -m 0644 "$DESKTOP_ENTRY" "$stage/usr/share/applications/$ID-desktop.desktop"
install -m 0644 "$DESKTOP_ENTRY" "$stage/meta/gui/umbral.desktop"
install -m 0644 "$KIT/icons/hicolor/256x256/apps/$ID.png" "$stage/meta/gui/icon.png"
install -m 0644 "$root/LICENSE" "$stage/usr/share/doc/umbral/LICENSE"

cat > "$stage/meta/snap.yaml" <<EOF
name: umbral
version: "$snap_ver"
summary: Local-first agentic terminal with durable sessions and worktrees
description: |
  Umbral is a local-first agentic terminal written in Go bundling umbral-desktop
  (pure-Go Fyne v2, zero WebKitGTK), umbral-code, umb, and umbrald.
base: core22
grade: stable
confinement: classic
architectures:
  - $arch
apps:
  umbral:
    command: bin/umbral-desktop
    desktop: usr/share/applications/$ID-desktop.desktop
  code:
    command: bin/umbral-code
  umb:
    command: bin/umb
  umbrald:
    command: bin/umbrald
EOF

find "$stage" -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +

mkdir -p "$out_dir"
snap_out="$out_dir/umbral_${snap_ver}_${arch}.snap"
rm -f "$snap_out"
if command -v snap >/dev/null 2>&1; then
  snap pack --filename="$(basename "$snap_out")" "$stage" "$out_dir" >/dev/null
else
  mksquashfs "$stage" "$snap_out" -noappend -comp xz -all-root -no-xattrs -no-fragments -mkfs-time "$SOURCE_DATE_EPOCH" >/dev/null
fi
echo "$snap_out"
