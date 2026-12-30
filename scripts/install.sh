#!/usr/bin/env bash
# Umbral cross-platform installer for Linux, macOS, and Windows (Git Bash / MSYS2 / Cygwin).
#
# Quick install (Umbral Code TUI + umb CLI + umbrald daemon):
#   curl -fsSL https://raw.githubusercontent.com/ecrespo/umbral/main/scripts/install.sh | bash
#
# Install with Umbral Desktop GUI:
#   curl -fsSL https://raw.githubusercontent.com/ecrespo/umbral/main/scripts/install.sh | bash -s -- --desktop
#
# Options:
#   --version <tag>   Install a specific release tag (e.g. v0.1.0). Default: latest release.
#   --desktop         Also install Umbral Desktop (AppImage on Linux, .dmg on macOS;
#                     Windows installer always includes both Umbral Code and Umbral Desktop).
#   --prefix <dir>    Install prefix on Linux/macOS (default: $HOME/.local).
#   --yes             Non-interactive mode (silent install on Windows).
#   --no-verify       Skip SHA256SUMS verification (NOT recommended).
#   -h, --help        Show this help message.
set -euo pipefail

REPO="${UMBRAL_REPO:-ecrespo/umbral}"
VERSION="${UMBRAL_VERSION:-}"
PREFIX="${UMBRAL_PREFIX:-$HOME/.local}"
INSTALL_DESKTOP=0
ASSUME_YES=0
VERIFY_CHECKSUM=1

usage() {
  cat <<'EOF'
Umbral Installer (Linux, macOS, Windows Git Bash/MSYS2)

Usage:
  install.sh [options]

Options:
  --version <tag>   Release tag to install (e.g. v0.1.0). Default: latest release.
  --desktop         Also install Umbral Desktop (AppImage on Linux, Umbral.app on macOS).
                    On Windows, the setup.exe installer always includes both clients.
  --prefix <dir>    Installation prefix on Linux/macOS (default: ~/.local).
  --yes             Non-interactive install (passes /VERYSILENT on Windows).
  --no-verify       Skip SHA256SUMS check (not recommended).
  -h, --help        Show this help text.

Environment variables:
  UMBRAL_VERSION    Same as --version
  UMBRAL_PREFIX     Same as --prefix
  UMBRAL_REPO       GitHub repository (default: ecrespo/umbral)
EOF
}

log()  { printf '\033[1;36m[umbral]\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[umbral]\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31m[umbral] error:\033[0m %s\n' "$*" >&2; exit 1; }

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version)
      [[ $# -ge 2 ]] || die "--version requires an argument"
      VERSION="$2"
      shift 2
      ;;
    --desktop)
      INSTALL_DESKTOP=1
      shift
      ;;
    --prefix)
      [[ $# -ge 2 ]] || die "--prefix requires an argument"
      PREFIX="$2"
      shift 2
      ;;
    --yes|-y)
      ASSUME_YES=1
      shift
      ;;
    --no-verify)
      VERIFY_CHECKSUM=0
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      die "unknown option: $1 (try --help)"
      ;;
  esac
done

need_cmd() {
  command -v "$1" >/dev/null 2>&1 || die "required command not found: $1"
}

download() {
  local url="$1" dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --retry 3 --retry-delay 2 -o "$dest" "$url"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$dest" "$url"
  else
    die "either curl or wget is required to download release artifacts"
  fi
}

sha256_file() {
  local file="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$file" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$file" | awk '{print $1}'
  else
    die "sha256sum or shasum is required to verify release downloads"
  fi
}

detect_os() {
  local u
  u="$(uname -s)"
  case "$u" in
    Linux*)               echo "linux" ;;
    Darwin*)              echo "darwin" ;;
    MINGW*|MSYS*|CYGWIN*) echo "windows" ;;
    *)                    die "unsupported operating system: $u" ;;
  esac
}

detect_arch() {
  local m
  m="$(uname -m)"
  case "$m" in
    x86_64|amd64)  echo "amd64" ;;
    arm64|aarch64) echo "arm64" ;;
    *)             die "unsupported CPU architecture: $m" ;;
  esac
}

resolve_latest_version() {
  local api_url="https://api.github.com/repos/${REPO}/releases/latest"
  local tmp_json="$1"
  download "$api_url" "$tmp_json" || die "failed to query latest release from ${api_url}; pass --version vX.Y.Z explicitly"
  local tag
  tag="$(sed -nE 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/p' "$tmp_json" | head -n 1)"
  [[ -n "$tag" ]] || die "could not parse tag_name from GitHub API response; pass --version vX.Y.Z explicitly"
  echo "$tag"
}

verify_asset() {
  local sums_file="$1" asset_name="$2" asset_path="$3"
  if [[ "$VERIFY_CHECKSUM" -eq 0 ]]; then
    warn "skipping SHA256SUMS verification (--no-verify)"
    return 0
  fi
  local expected actual
  expected="$(awk -v f="$asset_name" '$2 == f || $2 == ("*" f) { print $1; exit }' "$sums_file")"
  [[ -n "$expected" ]] || die "asset $asset_name not found in SHA256SUMS"
  actual="$(sha256_file "$asset_path")"
  if [[ "$actual" != "$expected" ]]; then
    die "SHA-256 mismatch for $asset_name (expected $expected, got $actual)"
  fi
  log "verified SHA-256 for $asset_name"
}

OS="$(detect_os)"
ARCH="$(detect_arch)"
TMPDIR_WORK="$(mktemp -d)"
trap 'rm -rf "$TMPDIR_WORK"' EXIT

if [[ -z "$VERSION" ]]; then
  log "resolving latest release of ${REPO}..."
  VERSION="$(resolve_latest_version "$TMPDIR_WORK/release.json")"
fi
CLEAN_VER="${VERSION#v}"
BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"

log "installing Umbral ${VERSION} (${OS}/${ARCH})"

SUMS_FILE="$TMPDIR_WORK/SHA256SUMS"
if [[ "$VERIFY_CHECKSUM" -eq 1 ]]; then
  log "downloading SHA256SUMS..."
  download "${BASE_URL}/SHA256SUMS" "$SUMS_FILE" || die "could not download SHA256SUMS for ${VERSION}"
fi

install_unix_tarball() {
  need_cmd tar
  local asset="umbral-${CLEAN_VER}-${OS}-${ARCH}.tar.gz"
  local archive="$TMPDIR_WORK/$asset"
  log "downloading ${asset}..."
  download "${BASE_URL}/${asset}" "$archive"
  verify_asset "$SUMS_FILE" "$asset" "$archive"

  mkdir -p "$TMPDIR_WORK/extract"
  tar -xzf "$archive" -C "$TMPDIR_WORK/extract"

  local root_dir="$TMPDIR_WORK/extract/umbral-${CLEAN_VER}-${OS}-${ARCH}"
  [[ -d "$root_dir/bin" ]] || die "unexpected archive layout in $asset"

  mkdir -p "${PREFIX}/bin"
  for bin in umbrald umb umbral-code; do
    install -m 0755 "${root_dir}/bin/${bin}" "${PREFIX}/bin/${bin}"
  done

  if [[ "$OS" == "linux" && -d "${root_dir}/share" ]]; then
    mkdir -p "${PREFIX}/share"
    cp -R "${root_dir}/share/." "${PREFIX}/share/"
    if command -v update-desktop-database >/dev/null 2>&1; then
      update-desktop-database "${PREFIX}/share/applications" >/dev/null 2>&1 || true
    fi
  fi

  if [[ "$OS" == "darwin" ]]; then
    if command -v xattr >/dev/null 2>&1; then
      xattr -d com.apple.quarantine "${PREFIX}/bin/umbrald" "${PREFIX}/bin/umb" "${PREFIX}/bin/umbral-code" 2>/dev/null || true
    fi
    if [[ -d "${root_dir}/share/launchd" ]]; then
      mkdir -p "${PREFIX}/share/umbral/launchd"
      cp -R "${root_dir}/share/launchd/." "${PREFIX}/share/umbral/launchd/"
    fi
  fi

  log "installed umbrald, umb, and umbral-code into ${PREFIX}/bin"
}

install_linux_desktop() {
  local app_arch="x86_64"
  [[ "$ARCH" == "arm64" ]] && app_arch="aarch64"
  local asset="Umbral-${CLEAN_VER}-${app_arch}.AppImage"
  local dest_tmp="$TMPDIR_WORK/$asset"
  log "downloading ${asset}..."
  download "${BASE_URL}/${asset}" "$dest_tmp"
  verify_asset "$SUMS_FILE" "$asset" "$dest_tmp"
  mkdir -p "${PREFIX}/bin"
  install -m 0755 "$dest_tmp" "${PREFIX}/bin/umbral-desktop"
  log "installed Umbral Desktop AppImage to ${PREFIX}/bin/umbral-desktop"
}

install_macos_desktop() {
  need_cmd hdiutil
  local asset="Umbral-${CLEAN_VER}-darwin-${ARCH}.dmg"
  local dmg="$TMPDIR_WORK/$asset"
  log "downloading ${asset}..."
  download "${BASE_URL}/${asset}" "$dmg"
  verify_asset "$SUMS_FILE" "$asset" "$dmg"

  local mount_point="$TMPDIR_WORK/mnt"
  mkdir -p "$mount_point"
  hdiutil attach "$dmg" -nobrowse -quiet -mountpoint "$mount_point"
  local app_dest="/Applications"
  if [[ ! -w "$app_dest" ]]; then
    app_dest="$HOME/Applications"
    mkdir -p "$app_dest"
  fi
  rm -rf "${app_dest}/Umbral.app"
  cp -R "${mount_point}/Umbral.app" "${app_dest}/Umbral.app"
  hdiutil detach "$mount_point" -quiet || true
  if command -v xattr >/dev/null 2>&1; then
    xattr -dr com.apple.quarantine "${app_dest}/Umbral.app" 2>/dev/null || true
  fi
  log "installed Umbral.app to ${app_dest}/Umbral.app"
}

install_windows() {
  local asset="Umbral-${CLEAN_VER}-windows-${ARCH}-setup.exe"
  local installer="$TMPDIR_WORK/$asset"
  log "downloading ${asset}..."
  download "${BASE_URL}/${asset}" "$installer"
  verify_asset "$SUMS_FILE" "$asset" "$installer"

  local win_path="$installer"
  if command -v cygpath >/dev/null 2>&1; then
    win_path="$(cygpath -w "$installer")"
  fi
  log "launching Windows per-user installer (${asset})..."
  if [[ "$ASSUME_YES" -eq 1 ]]; then
    "$installer" /VERYSILENT /SUPPRESSMSGBOXES /NORESTART
  else
    "$installer"
  fi
  log "Windows installer finished (binaries installed under %LOCALAPPDATA%\\Programs\\Umbral; source: ${win_path})"
}

case "$OS" in
  linux)
    install_unix_tarball
    if [[ "$INSTALL_DESKTOP" -eq 1 ]]; then
      install_linux_desktop
    fi
    if ! ldconfig -p 2>/dev/null | grep -q 'libffi\.so\.8'; then
      warn "libffi.so.8 was not detected via ldconfig; install libffi8 (Debian/Ubuntu) or libffi (Fedora) if umbrald reports missing libffi."
    fi
    ;;
  darwin)
    install_unix_tarball
    if [[ "$INSTALL_DESKTOP" -eq 1 ]]; then
      install_macos_desktop
    fi
    ;;
  windows)
    install_windows
    ;;
esac

if [[ "$OS" != "windows" ]]; then
  case ":${PATH}:" in
    *":${PREFIX}/bin:"*) ;;
    *)
      warn "${PREFIX}/bin is not in your PATH. Add this to your shell profile (~/.bashrc or ~/.zshrc):"
      printf '  export PATH="%s/bin:$PATH"\n' "$PREFIX"
      ;;
  esac
  log "done! Run 'umbral-code' to start Umbral Code, or 'umb status' to check the daemon."
fi
