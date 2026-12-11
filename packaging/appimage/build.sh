#!/usr/bin/env bash
# Builds a reproducible x86_64/aarch64 AppImage (Umbral-<version>-<arch>.AppImage) bundling
# umbrald, umb, umbral-code, umbral-desktop, Debian 12 libffi.so.8, and the verified kit
# icons + .desktop entry (T-PKG-13, T-PKG-16, REQ-PKG-014, REQ-PKG-017).
#
#   packaging/appimage/build.sh BIN_DIR VERSION OUT_DIR
set -euo pipefail

bin_dir="${1:?usage: build.sh BIN_DIR VERSION OUT_DIR}"
version="${2:?usage: build.sh BIN_DIR VERSION OUT_DIR}"
out_dir="${3:?usage: build.sh BIN_DIR VERSION OUT_DIR}"

here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"

if ! command -v appimagetool >/dev/null 2>&1; then
  mkdir -p "$out_dir"
  bin_abs="$(cd "$bin_dir" && pwd)"
  out_abs="$(cd "$out_dir" && pwd)"
  sde="${SOURCE_DATE_EPOCH:-$(git -C "$root" log -1 --format=%ct)}"
  docker build -q -t umbral-appimage-build "$here" >/dev/null
  docker run --rm \
    -v "$root:/src:ro" \
    -v "$bin_abs:/in-bin:ro" \
    -v "$out_abs:/out-appimage" \
    -e "SOURCE_DATE_EPOCH=$sde" \
    -e "APPIMAGE_ARCH=${APPIMAGE_ARCH:-$(uname -m)}" \
    -u "$(id -u):$(id -g)" \
    umbral-appimage-build \
    /src/packaging/appimage/build.sh /in-bin "$version" /out-appimage
  exit 0
fi

KIT="$root/assets/branding/umbral-icons/linux/share"
DESKTOP_ENTRY="$root/packaging/desktop/io.github.ecrespo.Umbral-desktop.desktop"
ID="io.github.ecrespo.Umbral"
clean_ver="${version#v}"
arch="${APPIMAGE_ARCH:-$(uname -m)}"
umask 022
export SOURCE_DATE_EPOCH="${SOURCE_DATE_EPOCH:-$(git -C "$root" log -1 --format=%ct 2>/dev/null || date +%s)}"

for bin in umbrald umb umbral-code umbral-desktop; do
  [[ -x "$bin_dir/$bin" ]] || { echo "appimage build: $bin_dir/$bin is missing or not executable" >&2; exit 1; }
done

libffi="$(readlink -f "/usr/lib/${arch}-linux-gnu/libffi.so.8" 2>/dev/null || true)"
[[ -f "$libffi" ]] || { echo "appimage build: libffi.so.8 not found in container for ${arch}" >&2; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
appdir="$work/AppDir"
install -d -m 0755 "$appdir/usr/bin" "$appdir/usr/lib" "$appdir/usr/share/applications" "$appdir/usr/share/doc/umbral"

install -m 0755 "$here/AppRun" "$appdir/AppRun"
for bin in umbrald umb umbral-code umbral-desktop; do
  install -m 0755 "$bin_dir/$bin" "$appdir/usr/bin/$bin"
done
install -m 0644 "$libffi" "$appdir/usr/lib/libffi.so.8"
install -m 0644 "$DESKTOP_ENTRY" "$appdir/$ID.desktop"
install -m 0644 "$DESKTOP_ENTRY" "$appdir/usr/share/applications/$ID.desktop"
install -m 0644 "$KIT/icons/hicolor/256x256/apps/$ID.png" "$appdir/$ID.png"
ln -s "$ID.png" "$appdir/.DirIcon"
install -m 0644 "$root/LICENSE" "$appdir/usr/share/doc/umbral/LICENSE"
( cd "$KIT" && find icons/hicolor -type f ) | while IFS= read -r file; do
  install -D -m 0644 "$KIT/$file" "$appdir/usr/share/$file"
done

find "$appdir" -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +

mkdir -p "$out_dir"
out="$out_dir/Umbral-${clean_ver}-${arch}.AppImage"
runtime_opt=()
if [[ -f "/opt/appimagetool/runtime-${arch}" ]]; then
  runtime_opt=(--runtime-file "/opt/appimagetool/runtime-${arch}")
fi
ARCH="$arch" appimagetool --no-appstream --comp zstd "${runtime_opt[@]}" \
  --mksquashfs-opt -all-root --mksquashfs-opt -no-xattrs \
  "$appdir" "$out" >/dev/null
chmod 0755 "$out"
echo "$out"
