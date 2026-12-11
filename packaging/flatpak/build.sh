#!/usr/bin/env bash
# Builds a self-contained x86_64/aarch64 Flatpak bundle (io.github.ecrespo.Umbral-<version>-<arch>.flatpak)
# from pre-built Debian-12-baseline binaries and the verified branding kit (T-PKG-11, T-PKG-16, REQ-PKG-012, REQ-PKG-017).
#
#   packaging/flatpak/build.sh BIN_DIR VERSION OUT_DIR
#
# Runs natively when `flatpak` and `ostree` are installed; otherwise executes inside
# packaging/flatpak/Dockerfile.
set -euo pipefail

bin_dir="${1:?usage: build.sh BIN_DIR VERSION OUT_DIR}"
version="${2:?usage: build.sh BIN_DIR VERSION OUT_DIR}"
out_dir="${3:?usage: build.sh BIN_DIR VERSION OUT_DIR}"

here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"
ID="io.github.ecrespo.Umbral"

if ! command -v flatpak >/dev/null 2>&1 || ! command -v ostree >/dev/null 2>&1; then
  mkdir -p "$out_dir"
  bin_abs="$(cd "$bin_dir" && pwd)"
  out_abs="$(cd "$out_dir" && pwd)"
  sde="${SOURCE_DATE_EPOCH:-$(git -C "$root" log -1 --format=%ct)}"
  docker build -q -t umbral-flatpak-build "$here" >/dev/null
  docker run --rm \
    -v "$root:/src:ro" \
    -v "$bin_abs:/in-bin:ro" \
    -v "$out_abs:/out-flatpak" \
    -e "SOURCE_DATE_EPOCH=$sde" \
    -e "FLATPAK_ARCH=${FLATPAK_ARCH:-$(uname -m)}" \
    -u "$(id -u):$(id -g)" \
    umbral-flatpak-build \
    /src/packaging/flatpak/build.sh /in-bin "$version" /out-flatpak
  exit 0
fi

KIT="$root/assets/branding/umbral-icons/linux/share"
clean_ver="${version#v}"
arch="${FLATPAK_ARCH:-$(uname -m)}"
umask 022
export SOURCE_DATE_EPOCH="${SOURCE_DATE_EPOCH:-$(git -C "$root" log -1 --format=%ct 2>/dev/null || date +%s)}"

for bin in umbrald umb umbral-code umbral-desktop; do
  [[ -x "$bin_dir/$bin" ]] || { echo "flatpak build: $bin_dir/$bin is missing or not executable" >&2; exit 1; }
done

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
appdir="$work/appdir"
repo="$work/repo"
mkdir -p "$appdir/files/bin" "$appdir/files/share/applications" "$appdir/files/share/metainfo" \
  "$appdir/files/share/licenses/$ID"

cat > "$appdir/metadata" <<EOF
[Application]
name=$ID
runtime=org.freedesktop.Platform/$arch/24.08
sdk=org.freedesktop.Sdk/$arch/24.08
command=umbral-launch
EOF

for bin in umbrald umb umbral-code umbral-desktop; do
  install -m 0755 "$bin_dir/$bin" "$appdir/files/bin/$bin"
done
install -m 0755 "$here/umbral-launch" "$appdir/files/bin/umbral-launch"
install -m 0644 "$here/$ID.desktop" "$appdir/files/share/applications/$ID.desktop"
install -m 0644 "$here/$ID.metainfo.xml" "$appdir/files/share/metainfo/$ID.metainfo.xml"
install -m 0644 "$root/LICENSE" "$appdir/files/share/licenses/$ID/LICENSE"
( cd "$KIT" && find icons/hicolor -type f ) | while IFS= read -r file; do
  install -D -m 0644 "$KIT/$file" "$appdir/files/share/$file"
done

flatpak build-finish --no-exports \
  --share=ipc \
  --socket=fallback-x11 \
  --socket=wayland \
  --device=dri \
  --share=network \
  --filesystem=home \
  --talk-name=org.freedesktop.Flatpak \
  --talk-name=org.freedesktop.secrets \
  "$appdir" >/dev/null

# Populate export/ explicitly so unprivileged containers without nested bwrap namespaces
# still export the exact verified icons, .desktop, and AppStream metainfo.
mkdir -p "$appdir/export/share"
cp -a "$appdir/files/share/applications" "$appdir/files/share/icons" "$appdir/files/share/metainfo" "$appdir/export/share/"

find "$appdir" -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +

ostree init --repo="$repo" --mode=archive >/dev/null
flatpak build-export --disable-sandbox --arch="$arch" --timestamp="@$SOURCE_DATE_EPOCH" "$repo" "$appdir" stable >/dev/null

mkdir -p "$out_dir"
bundle="$out_dir/${ID}-${clean_ver}-${arch}.flatpak"
flatpak build-bundle --arch="$arch" "$repo" "$bundle" "$ID" stable >/dev/null
echo "$bundle"
