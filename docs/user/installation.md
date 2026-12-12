# Installation

Umbral ships three core binaries — `umbrald` (daemon), `umb` (CLI), and `umbral-code` (terminal UI) — plus the optional `umbral-desktop` (pure-Go Fyne v2) desktop client.

## System and runtime requirements

### Operating systems and kernels

| OS | Minimum version | Architectures | Kernel sandbox (`full-auto` & ACP) | Notes |
|---|---|---|---|---|
| **Debian** | Debian 12 (Bookworm) / 13 (Trixie) | `amd64` (`x86_64`), `arm64` (`aarch64`) | Landlock (kernel ≥ 6.2) + seccomp | Requires `glibc ≥ 2.36` and `libffi8`. |
| **Ubuntu** | Ubuntu 24.04 LTS / 26.04 LTS | `amd64` (`x86_64`), `arm64` (`aarch64`) | Landlock (kernel ≥ 6.2) + seccomp | Requires `glibc ≥ 2.36` and `libffi8`. |
| **Fedora** | Fedora 40+ | `x86_64`, `aarch64` | Landlock (kernel ≥ 6.2) + seccomp | Requires `glibc` and `libffi`. |
| **Other Linux** | Kernel ≥ 5.15 (≥ 6.2 for Landlock) | `x86_64`, `aarch64` | Landlock (≥ 6.2) + seccomp | Universal formats: `.tar.gz`, Flatpak, Snap, AppImage. |
| **macOS** | macOS 13+ (Ventura or newer) | `arm64` (Apple Silicon), `amd64` (Intel) | `sandbox-exec` (Seatbelt) | `libffi` embedded and verified by `umbrald`. |
| **Windows** | Windows 11 | `amd64` (`x86_64`), `arm64` | Unconfined (disclosed; worktree-bounded) | Uses ConPTY, Job Objects, named pipes, and PowerShell 7 (`pwsh`). |

### Runtime dependencies

- **Core daemon & TUI (`umbrald`, `umb`, `umbral-code`):**
  - `libghostty-vt` is **statically linked** into `umbrald` — no external terminal-emulator library is required at runtime.
  - **Linux:** `libffi8` (`libffi.so.8`) is opened dynamically by `umbrald` at startup (installed automatically by `.deb`/`.rpm` and bundled in AppImage/Flatpak/Snap; on macOS and Windows `umbrald` verifies and loads its embedded copy).
  - **Shell integration (command blocks):** `bash`, `zsh`, `fish` (Linux/macOS), or **PowerShell 7** (`pwsh` on Windows).
  - **Git ≥ 2.34** (recommended): required for git context awareness and per-thread git worktrees (`umb worktree`).
  - **OS Keyring** (recommended for remote model API keys): Secret Service (`gnome-keyring` / `kwallet` / `libsecret`) on Linux, Keychain on macOS, or Windows Credential Manager. Headless servers without a keyring can opt in to `[secrets] allow_env = true` in `config.toml`.
- **Desktop client (`umbral-desktop` — pure-Go Fyne v2, zero WebView):**
  - **Linux:** Standard OpenGL (`libGL`) and X11/Wayland system libraries (no GTK 4 or WebKitGTK 6.0 required).
  - **macOS:** Native Cocoa/Metal/OpenGL system frameworks (no WKWebView).
  - **Windows:** Native Win32/OpenGL (no Microsoft Edge WebView2 Runtime required).
- **Local AI models (optional):**
  - Ollama, `llama.cpp` (`llama-server --jinja`), LM Studio, or embedded GGUF via `task deps:llama`. Recommended ≥ 16 GB RAM (or VRAM) for local 7B–20B coding models; Umbral itself holds ~38 MiB RSS at idle with 5 live panes.

## Package matrix (22 attested multi-arch release packages)

On **Linux** and **macOS**, Umbral separates **headless CLI/TUI + daemon (`umbral`)** packages from **Desktop GUI (`umbral-desktop`)** packages so servers and terminal-only installs never pull GUI/OpenGL runtime libraries or desktop app bundles. Every format is built and verified natively across `amd64`/`x86_64` and `arm64`/`aarch64` (`REQ-PKG-017`).

| Format | Target platforms & architectures | Scope | Status | Requirement / Task |
|---|---|---|---|---|
| **Debian & Ubuntu `.deb`** | Debian 12/13, Ubuntu 24.04/26.04 (`amd64`, `arm64`) | Split: `umbral` (headless) + `umbral-desktop` (GUI) | **Built & verified** | `REQ-PKG-001`, `002`, `009`, `010`, `017` (`T-PKG-09`, `T-PKG-16`) |
| **Fedora `.rpm`** | Fedora 40+ (`x86_64`, `aarch64`) | Split: `umbral` (headless) + `umbral-desktop` (GUI) | **Built & verified** | `REQ-PKG-011`, `017` (`T-PKG-10`, `T-PKG-16`) |
| **Flatpak `.flatpak`** | Any Linux distro with Flatpak (`x86_64`, `aarch64`) | Desktop bundle (`umbral-desktop` + daemon/CLI/TUI) | **Built & verified** | `REQ-PKG-012`, `017` (`T-PKG-11`, `T-PKG-16`) |
| **Snap `.snap`** | Ubuntu & Snap-enabled Linux (`amd64`, `arm64`, classic) | Desktop + daemon/CLI/TUI | **Built & verified** | `REQ-PKG-013`, `017` (`T-PKG-12`, `T-PKG-16`) |
| **AppImage `.AppImage`** | Portable Linux (`x86_64`, `aarch64`, bundles `libffi`) | Desktop + daemon/CLI/TUI | **Built & verified** | `REQ-PKG-014`, `017` (`T-PKG-13`, `T-PKG-16`) |
| **Linux `.tar.gz`** | Generic Linux (`amd64`, `arm64`) | Headless CLI/TUI + daemon | **Built & verified** | `T-PKG-07`, `T-PKG-16`, `REQ-PKG-009` |
| **Windows `.exe` installer** | Windows 11 (`amd64`, `arm64`, per-user setup) | Daemon + CLI/TUI + `umbral-desktop.exe` | **Built & verified** | `REQ-PKG-005`, `015`, `017` (`T-PKG-14`, `T-PKG-18`) |
| **macOS `.tar.gz`** | macOS 13+ (`arm64`, `amd64`) | Headless CLI/TUI + daemon + `launchd` | **Built & verified** | `T-PKG-07`, `T-PKG-17`, `REQ-PKG-009` |
| **macOS `.dmg` disk image** | macOS 13+ (`arm64`, `amd64`) | Desktop `Umbral.app` (with embedded CLI/daemon) | **Built & verified** | `REQ-PKG-007`, `016`, `017` (`T-PKG-15`, `T-PKG-17`) |

See the ratified packaging specification in [`changes/_archive/2026-12-distribution-packages/delta-spec.md`](../../changes/_archive/2026-12-distribution-packages/delta-spec.md) and [`specs/tasks/umbral-hardening-tasks.md`](../../specs/tasks/umbral-hardening-tasks.md).

## Verifying a release download

Every official GitHub release includes `SHA256SUMS`, a CycloneDX SBOM (`umbral-<version>.cdx.json`), and two Sigstore attestations per package (SLSA build provenance and CycloneDX SBOM) bound to `.github/workflows/release.yml` at the release tag (`REQ-PKG-009`).

Before installing any downloaded package (`.deb`, `.rpm`, `.flatpak`, `.snap`, `.AppImage`, `.tar.gz`, `.exe`, or `.dmg`), verify both its checksum and its attestations:

```bash
sha256sum -c --strict SHA256SUMS
gh attestation verify <package-file> --repo ecrespo/umbral
gh attestation verify <package-file> --repo ecrespo/umbral \
  --predicate-type https://cyclonedx.org/bom
```

> `gh attestation verify` requires GitHub CLI (`gh`) v2.49.0 or later.

---

## Linux

### Debian & Ubuntu (`.deb`)

Umbral splits headless CLI/TUI (`umbral`) and Desktop (`umbral-desktop`) so servers and terminal-only machines do not install GUI libraries:

```bash
# Headless CLI + TUI + daemon (required)
sudo apt install ./umbral_<version>_amd64.deb

# Optional desktop GUI client (pure-Go Fyne v2, zero WebKitGTK)
sudo apt install ./umbral-desktop_<version>_amd64.deb
```

The package installs:
- `/usr/bin/umbrald`, `/usr/bin/umb`, `/usr/bin/umbral-code`
- `/usr/lib/systemd/user/umbrald.service` (installed disabled by default; `umb` and `umbral-code` autostart `umbrald` on demand)
- Desktop entry `/usr/share/applications/io.github.ecrespo.Umbral.desktop` and icons under `/usr/share/icons/hicolor/`

To run `umbrald` automatically at login under `systemd --user` instead of relying on autostart:

```bash
systemctl --user enable --now umbrald.service
```

> Note: When `umbrald` runs under `systemd --user`, live handoff (`umbrald --takeover`) is refused because stopping the old daemon would end the unit's cgroup and its adopted shells. Restart the unit with `systemctl --user restart umbrald.service` instead.

### Fedora (`.rpm`)

Install the headless CLI/TUI + daemon package, and optionally add `umbral-desktop` for the GUI client:

```bash
sudo dnf install ./umbral-<version>-1.x86_64.rpm
sudo dnf install ./umbral-desktop-<version>-1.x86_64.rpm   # optional desktop GUI
```

Like the `.deb` package, the RPM installs binaries into `/usr/bin/`, icons into `/usr/share/icons/hicolor/`, the `.desktop` entry into `/usr/share/applications/`, and `/usr/lib/systemd/user/umbrald.service` disabled by default.

### Flatpak (`.flatpak`)

Install the verified `.flatpak` bundle (`io.github.ecrespo.Umbral`):

```bash
flatpak install --user ./io.github.ecrespo.Umbral-<version>-x86_64.flatpak
flatpak run io.github.ecrespo.Umbral
```

> Sandbox note: Flatpak runs inside Bubblewrap. Because Umbral is a developer terminal and agent daemon, the Flatpak manifest documents host-command execution (`flatpak-spawn --host`) and `umb status` reports accurately whether nested Landlock/seccomp confinement is active.

### Snap (`.snap`)

Install the classic-confinement Snap (classic confinement is required so terminal sessions can invoke arbitrary host compilers, shells, `git`, and toolchains):

```bash
sudo snap install --classic ./umbral_<version>_amd64.snap
```

The Snap exposes `umbral`, `umbral.umb`, and `umbral.umbrald`.

### AppImage (`.AppImage`)

Download the self-contained AppImage (which bundles `libffi.so.8` so no system libraries need to be installed):

```bash
chmod +x Umbral-<version>-x86_64.AppImage
./Umbral-<version>-x86_64.AppImage          # launches Umbral
./Umbral-<version>-x86_64.AppImage umb status
```

If FUSE is unavailable (for example inside a container), run with `--appimage-extract-and-run`.

### Generic Linux (`.tar.gz`)

Available today for any `x86_64` Linux distribution:

```bash
tar -xzf umbral-<version>-linux-amd64.tar.gz
cd umbral-<version>-linux-amd64
mkdir -p ~/.local/bin ~/.local/share
cp bin/* ~/.local/bin/
cp -r share/* ~/.local/share/
gtk-update-icon-cache -f -t ~/.local/share/icons/hicolor 2>/dev/null || true
```

Ensure `~/.local/bin` is on your `PATH` and that `libffi.so.8` (`libffi8` on Debian/Ubuntu, `libffi` on Fedora) is installed.

---

## macOS (Apple Silicon)

### macOS Desktop disk image (`.dmg`)

1. Download and verify `Umbral-<version>-darwin-arm64.dmg`.
2. Open the `.dmg` and drag **Umbral.app** (`io.github.ecrespo.Umbral`) into **Applications**.
3. If the release is not yet Apple-notarized, clear quarantine on first install:

```bash
xattr -dr com.apple.quarantine /Applications/Umbral.app
```

4. Optionally symlink the CLI into `/usr/local/bin` (or add `/Applications/Umbral.app/Contents/MacOS` to your `PATH`).

### macOS Headless CLI/TUI archive (`.tar.gz`)

Available today in release 0.1:

```bash
tar -xzf umbral-<version>-darwin-arm64.tar.gz
cd umbral-<version>-darwin-arm64
sudo mkdir -p /usr/local/bin
sudo cp bin/* /usr/local/bin/
```

Release 0.1 binaries for macOS are not Apple-notarized yet. Clear the quarantine attribute on downloaded binaries:

```bash
xattr -d com.apple.quarantine /usr/local/bin/umbrald /usr/local/bin/umb /usr/local/bin/umbral-code
```

To start `umbrald` at login with `launchd` (optional; `umb` autostarts it otherwise):

```bash
mkdir -p ~/Library/LaunchAgents
cp share/launchd/io.github.ecrespo.umbral.umbrald.plist ~/Library/LaunchAgents/
launchctl bootstrap "gui/$(id -u)" ~/Library/LaunchAgents/io.github.ecrespo.umbral.umbrald.plist
```

> On macOS, `umbrald` stores its socket and token in `~/Library/Application Support/Umbral/` (derived from `HOME`). If a shell exports `XDG_RUNTIME_DIR`, `umb` will look there instead; unset `XDG_RUNTIME_DIR` if you want both to agree.

---

## Windows 11

### Windows installer (`.exe`)

1. Download and verify `Umbral-<version>-windows-amd64-setup.exe`.
2. Run the installer. By default it installs per-user into `%LOCALAPPDATA%\Programs\Umbral` (no administrator elevation required), adds the directory to your user `PATH`, creates Start Menu shortcuts with the embedded multi-resolution Umbral icon (`REQ-PKG-005`), requires no WebView2 Runtime, and registers clean uninstallation in *Apps & Features*.
3. For automated/unattended installs, the installer supports silent installation and uninstallation.

### Building on Windows 11 today

Windows support uses ConPTY, Job Objects, PowerShell 7 (`pwsh`), and a user-private named pipe (`\\.\pipe\umbral-<16 hex>`):

1. Install **Go ≥ 1.25**, **Git ≥ 2.34**, **Zig ≥ 0.16**, and **PowerShell 7**.
2. Build `libghostty-vt` and the Go binaries (see *Building from source* below).
3. `umbrald`, `umb`, and `umbral-code` read configuration from `%APPDATA%\Umbral\` and store runtime/data files under `%LOCALAPPDATA%\Umbral\`.

---

## Building from source

### Prerequisites

- **Go ≥ 1.25** (CI builds with Go 1.27)
- **Zig ≥ 0.16** (to build the static `libghostty-vt` C dependency once)
- **Git ≥ 2.34** (required by the worktree engine)
- **[Task](https://taskfile.dev)** (optional, recommended — all workflows are in `Taskfile.yml`)
- **Docker** (only if building `umbral-desktop` in the Debian 12 OpenGL container or running container smoke tests)

### Core binaries (`umbrald`, `umb`, `umbral-code`)

```bash
git clone https://github.com/ecrespo/umbral.git
cd umbral

# 1. Build libghostty-vt once (writes to ~/.local/ghostty-vt)
task deps:ghostty

# 2. Build bin/umbrald, bin/umb, bin/umbral-code
task build

# 3. Verify
./bin/umb status
```

Without `task`, run `./scripts/build_libghostty.sh`, export `PKG_CONFIG_PATH="$HOME/.local/ghostty-vt/share/pkgconfig"`, and run `go build ./cmd/umbrald`, `go build ./cmd/umb`, and `go build ./cmd/umbral-code`.

### Desktop client (`umbral-desktop`)

`cmd/umbral-desktop` is a separate Go module using pure-Go Fyne v2 (`OpenGL`/X11/Wayland, zero WebKitGTK) so its GUI cgo dependencies stay isolated from the core binaries. Build it into `bin/umbral-desktop`:

```bash
# Containerized Debian 12 OpenGL build (portable glibc >= 2.36)
task desktop

# Or native Wayland build on Linux without Docker:
cd cmd/umbral-desktop
PKG_CONFIG_PATH="$HOME/.local/ghostty-vt/share/pkgconfig" go build -tags wayland -o ../../bin/umbral-desktop .
```

### Optional: Embedded llama.cpp libraries

If you want to run GGUF models directly inside `umbrald` with the `yzma` provider (no Ollama or external server required):

```bash
task deps:llama
```

Then configure a `type = "yzma"` provider in `~/.config/umbral/models.toml` (see [Model Providers](providers.md)).

### Verify your installation

```bash
umb version
umb status
```

`umb status` automatically starts `umbrald` if it is not running and prints the daemon version, active sessions, sandbox status, configured providers, MCP servers, and frame-limit counters.
