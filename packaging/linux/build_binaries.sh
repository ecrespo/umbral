#!/usr/bin/env bash
# Builds the Linux release binaries (umbrald, umb, umbral-code, and umbral-desktop) inside the
# Debian 12 (glibc 2.36) OpenGL container so one binary set runs cleanly across Debian stable
# (12/13), Ubuntu LTS (24.04/26.04), and Fedora (REQ-PKG-010, REQ-PKG-011, REQ-PKG-014).
#
#   packaging/linux/build_binaries.sh [OUT_DIR] [VERSION]
#
# Defaults: OUT_DIR=bin, VERSION=$(git describe --tags --always)
set -euo pipefail
cd "$(dirname "$0")/../.."

out_dir="${1:-bin}"
version="${2:-$(git describe --tags --always 2>/dev/null || echo 0.0.0-dev)}"
max_glibc="${UMBRAL_MAX_GLIBC:-2.36}"

ghostty="${GHOSTTY_PREFIX:-$HOME/.local/ghostty-vt}"
[ -f "$ghostty/share/pkgconfig/libghostty-vt.pc" ] || { echo "linux-build: run \`task deps:ghostty\` first" >&2; exit 1; }
goroot="$(go env GOROOT)"
modcache="$(go env GOMODCACHE)"

mkdir -p "$out_dir" "$modcache"
out_abs="$(cd "$out_dir" && pwd)"
case "$out_abs" in
  "$PWD" | "$PWD"/*) rel_out="${out_abs#"$PWD"/}" ;;
  *) echo "linux-build: OUT_DIR ($out_abs) must lie inside the repository" >&2; exit 1 ;;
esac

docker build -q -t umbral-desktop-build packaging/desktop >/dev/null
docker run --rm \
  -v "$goroot:/goroot:ro" -v "$modcache:/gomod" -v "$ghostty:$ghostty:ro" -v "$PWD:/src" \
  -w /src \
  -e GOMODCACHE=/gomod -e GOCACHE=/tmp/gocache -e GOTOOLCHAIN=local -e HOME=/tmp \
  -e PKG_CONFIG_PATH="$ghostty/share/pkgconfig" \
  -e VERSION="$version" -e REL_OUT="$rel_out" -e MAX_GLIBC="$max_glibc" \
  -u "$(id -u):$(id -g)" umbral-desktop-build \
  bash -euo pipefail -c '
    for bin in umbrald umb umbral-code; do
      /goroot/bin/go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "/src/$REL_OUT/$bin" "./cmd/$bin"
    done
    ( cd /src/cmd/umbral-desktop && \
      /goroot/bin/go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "/src/$REL_OUT/umbral-desktop" . )

    for bin in umbrald umb umbral-code umbral-desktop; do
      path="/src/$REL_OUT/$bin"
      max="$(objdump -T "$path" | grep -o "GLIBC_[0-9.]*" | sed "s/GLIBC_//" | sort -uV | tail -1 || true)"
      if [ -n "$max" ] && ! dpkg --compare-versions "$max" le "$MAX_GLIBC"; then
        echo "linux-build: FAIL — $bin requires GLIBC_$max > GLIBC_$MAX_GLIBC" >&2
        exit 1
      fi
      echo "linux-build: $bin (max GLIBC: ${max:-none})"
    done

    if readelf -d "/src/$REL_OUT/umbral-desktop" | grep -qiE "webkit|gtk"; then
      echo "linux-build: FAIL — umbral-desktop links WebKitGTK or GTK (violates REQ-DSK-004)" >&2
      exit 1
    fi
  '
