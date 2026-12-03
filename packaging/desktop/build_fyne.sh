#!/usr/bin/env bash
# Builds bin/umbral-desktop-fyne inside the Debian 12 OpenGL container (Dockerfile.fyne),
# proving zero GTK 4 / WebKitGTK 6.0 dependency and glibc >= 2.36 portability (T-FYN-01).
set -euo pipefail
cd "$(dirname "$0")/../.."

ghostty="${GHOSTTY_PREFIX:-$HOME/.local/ghostty-vt}"
[ -f "$ghostty/share/pkgconfig/libghostty-vt.pc" ] || { echo "desktop-fyne: run \`task deps:ghostty\` first" >&2; exit 1; }
goroot="$(go env GOROOT)"
modcache="$(go env GOMODCACHE)"
version="${VERSION:-$(git describe --tags --always 2>/dev/null || echo 0.0.0-dev)}"

docker build -q -f packaging/desktop/Dockerfile.fyne -t umbral-desktop-fyne-build packaging/desktop >/dev/null
mkdir -p bin
docker run --rm \
  -v "$goroot:/goroot:ro" -v "$modcache:/gomod" -v "$ghostty:$ghostty:ro" -v "$PWD:/src" \
  -w /src/cmd/umbral-desktop \
  -e GOMODCACHE=/gomod -e GOCACHE=/tmp/gocache -e GOTOOLCHAIN=local -e HOME=/tmp \
  -e PKG_CONFIG_PATH="$ghostty/share/pkgconfig" \
  -u "$(id -u):$(id -g)" umbral-desktop-fyne-build \
  sh -c "/goroot/bin/go vet ./fyneapp/... ./fyne/... && /goroot/bin/go build -ldflags '-s -w -X main.version=$version' -o /src/bin/umbral-desktop-fyne ./fyne"
echo "desktop-fyne: bin/umbral-desktop-fyne"
