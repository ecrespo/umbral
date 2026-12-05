# Delta — Multi-Platform Installation Packages (Debian/Ubuntu, Fedora, Flatpak, Snap, AppImage, Windows `.exe`, macOS `.dmg`)

| Field | Value |
|---|---|
| **Status** | `RATIFIED 2026-12-02 by the Tech Lead` ("1. Hito objetivo, los paquetes deben apuntar a release 0.1.0. 2. Si, se separa CLI/TUI y Desktop en linux, diría también mac. ... Ratifico el delta."); folded into PRD 1.28 §6.14, Tech 1.124 §9 & §9.3, and `specs/tasks/umbral-hardening-tasks.md` (`T-PKG-09` … `T-PKG-15`), and archived |
| **Date** | 2026-12-02 |
| **Tasks** | T-PKG-09 … T-PKG-15 (in `changes/2026-12-distribution-packages/tasks.md`) |
| **REQs** | REQ-PKG-010 … REQ-PKG-016 (new); extends Tech §9 & §9.3; preserves REQ-PKG-001 … REQ-PKG-009 |
| **Raised by** | Tech Lead request for full desktop & distribution packaging coverage |

## Context & Evidence

Release 0.1 (Tech §9, deltas `2026-10-deb-package`, `2026-10-service-units`, `2026-11-deb-libffi`, `2026-11-signed-releases`) currently builds and verifies:
- a `.deb` package smoke-tested only on `ubuntu:26.04`;
- Linux `x86_64` and macOS `arm64` `.tar.gz` archives.

With F2c (`umbral-desktop`), F2e (Windows 11), and release signing (`REQ-PKG-009`) in place, users need native installation packages across every supported Linux distribution and desktop OS:
1. **Debian & Ubuntu** (`.deb`, verified on both Debian stable and Ubuntu LTS);
2. **Fedora** (`.rpm`);
3. **Flatpak** (`.flatpak` bundle + Flathub-ready manifest and AppStream metainfo);
4. **Snap** (`.snap`);
5. **AppImage** (`.AppImage`);
6. **Windows** (`.exe` installer);
7. **macOS** (`.dmg` disk image with `Umbral.app`).

Every package must preserve Umbral's visual identity (`REQ-PKG-001` … `REQ-PKG-007`), never regenerate icons from a single PNG (`REQ-PKG-006`), never silently weaken or hide sandbox boundaries (Constitution Art. 4 & 5), and ship with `SHA256SUMS`, Sigstore build-provenance attestations, and CycloneDX SBOM attestations (`REQ-PKG-009`) under GitHub-safe filenames (`[A-Za-z0-9._-]`).

## New Requirements (EARS)

- **REQ-PKG-010** · MUST · ubiquitous — THE SYSTEM's `.deb` package SHALL install cleanly and pass daemon startup and icon-cache smoke verification on both **Debian stable** (Debian 12/13) and **Ubuntu LTS** (24.04 / 26.04), declaring accurate `libc6` and `libffi8` dependencies built against a glibc baseline compatible with the oldest supported Debian/Ubuntu release.
- **REQ-PKG-011** · MUST · ubiquitous — THE SYSTEM SHALL provide a reproducible Fedora `.rpm` package (`x86_64`) containing `umbrald`, `umb`, `umbral-tui` (and `umbral-desktop` when desktop packaging is enabled), the `hicolor` icon set (`REQ-PKG-001`, `REQ-PKG-006`), `io.github.ecrespo.Umbral.desktop` (`REQ-PKG-002`), and `/usr/lib/systemd/user/umbrald.service` (installed disabled by default), declaring `glibc` and `libffi` dependencies (`Recommends: git`), and passing clean Fedora container install and daemon smoke verification.
- **REQ-PKG-012** · MUST · ubiquitous — THE SYSTEM SHALL provide a Flatpak manifest (`io.github.ecrespo.Umbral.yml`), AppStream metainfo (`io.github.ecrespo.Umbral.metainfo.xml`), and build pipeline producing a `.flatpak` bundle (`x86_64`) carrying `REQ-PKG-001`/`002`/`006` assets and documenting the exact host-execution and sandbox boundary (`flatpak-spawn --host` vs. in-sandbox execution and Landlock/seccomp availability) without hiding degraded confinement.
- **REQ-PKG-013** · MUST · ubiquitous — THE SYSTEM SHALL provide a `snap/snapcraft.yaml` definition and verification check producing a `.snap` package (`amd64`) bundling `umbrald`, `umb`, `umbral-tui` (and `umbral-desktop`), desktop integration, and `REQ-PKG-001`/`006` assets under `confinement: classic` (required for a terminal emulator and developer daemon that executes user shells and host toolchains).
- **REQ-PKG-014** · MUST · ubiquitous — THE SYSTEM SHALL provide a self-contained Linux `x86_64` AppImage (`Umbral-<version>-x86_64.AppImage`) bundling `umbrald`, `umb`, `umbral-tui` (and `umbral-desktop` when enabled), `libffi`, `io.github.ecrespo.Umbral.desktop`, and `REQ-PKG-001`/`006` icons, with an `AppRun` entrypoint supporting both interactive launch and CLI dispatch (`umb` / `umbrald` / `umbral-tui`), verified via extraction checks and a clean container smoke test without system package installation.
- **REQ-PKG-015** · MUST · ubiquitous — THE SYSTEM SHALL provide a Windows `x86_64` installer (`Umbral-<version>-windows-amd64-setup.exe`) bundling `umbrald.exe`, `umb.exe`, `umbral-tui.exe`, and `umbral-desktop.exe` (with the embedded multi-size `umbral.ico` of `REQ-PKG-005`), defaulting to per-user installation (`%LOCALAPPDATA%\Programs\Umbral`, no elevation required), updating user `PATH`, creating Start Menu shortcuts, registering clean uninstallation, and checking/bootstrapping the Microsoft Edge WebView2 Runtime required by `umbral-desktop.exe`.
- **REQ-PKG-016** · MUST · ubiquitous — THE SYSTEM SHALL provide a macOS `arm64` disk image (`Umbral-<version>-darwin-arm64.dmg`) containing `Umbral.app` (bundle identifier `io.github.ecrespo.Umbral`, bundling the binaries, `Info.plist`, `icons.icns` / `Assets.car` per `REQ-PKG-006`/`007`, and the `launchd` agent template) alongside an `/Applications` symlink for drag-and-drop installation, passing `hdiutil verify`, `plutil -lint`, icon checksum checks, and launch smoke verification.

## Architecture & Security Decisions

1. **Debian & Ubuntu glibc floor (`REQ-PKG-010`):** Building the release `.deb` on Ubuntu 24.04/26.04 can bind `GLIBC_2.38+` symbols that fail to install on Debian 12 (`glibc 2.36`). Release builds of Linux binaries for `.deb`, `.rpm`, and `.AppImage` SHALL compile inside a glibc-baseline container (Debian 12 / `glibc 2.36` or equivalent lowest supported target) so one binary set runs across Debian stable, Ubuntu LTS, and Fedora.
2. **Fedora `.rpm` (`REQ-PKG-011`):** Built deterministically (`SOURCE_DATE_EPOCH`, fixed permissions) via `rpmbuild` or `nfpm` from the pre-built binaries and branding kit, using `~` for prerelease version sorting (`0.1.0~rc.1 < 0.1.0`), shipping `/usr/lib/systemd/user/umbrald.service` disabled by default (`%systemd_user_post` must not enable it), and verified in a clean `fedora:latest` container with `dnf install`.
3. **Flatpak sandbox honesty (`REQ-PKG-012`):** Flatpak runs applications inside Bubblewrap, where nested Landlock/seccomp or host toolchain access differs from a native install. The Flatpak build MUST:
   - pass `appstreamcli validate` on `io.github.ecrespo.Umbral.metainfo.xml`;
   - never pretend `full-auto` is kernel-confined if Bubblewrap blocks nested Landlock/seccomp (`system.status` already reports the live kernel probe result);
   - clearly disclose in the AppStream metadata and installation docs how host shell access works.
4. **Snap classic confinement (`REQ-PKG-013`):** Strict confinement prevents a general-purpose terminal emulator from invoking arbitrary user compilers, `git`, `ssh`, `docker`, or host shells. `snapcraft.yaml` uses `confinement: classic`, exposes `umbral` (`umbral-tui` / desktop), `umbral.umb` (`umb` alias), and `umbral.umbrald`, and is verified in CI without requiring snapd on developer workstations.
5. **AppImage portability (`REQ-PKG-014`):** Bundles `libffi.so.8` inside `AppDir/usr/lib` so the AppImage starts on minimal distributions without `libffi8` installed. `AppRun` dispatches based on `ARGV0` (`umb`, `umbrald`, `umbral-tui`, `umbral-desktop`) or an explicit subcommand flag, defaulting to the interactive client. Built reproducibly with `SOURCE_DATE_EPOCH`.
6. **Windows `.exe` installer (`REQ-PKG-015`):** Built with NSIS or Inno Setup on GitHub's `windows-latest` runner directly from the compiled Windows binaries (`rsrc_windows_amd64.syso` already embeds `umbral.ico`). Installs per-user by default (`%LOCALAPPDATA%\Programs\Umbral`) so enterprise users without admin rights can install cleanly. Authenticode signing is optional until a Windows code-signing certificate is provisioned; release notes and docs disclose unsigned status explicitly while Sigstore attestations (`REQ-PKG-009`) always verify build provenance.
7. **macOS `.dmg` (`REQ-PKG-016`):** Assembled on `macos-latest` with `hdiutil create -format UDZO`. Bundles `Umbral.app` with `CFBundleIdentifier = io.github.ecrespo.Umbral`, `umbrald`, `umb`, and `umbral-tui` under `Contents/MacOS/` (plus a helper script or CLI symlink instructions for `/usr/local/bin`), `icons.icns` from the verified kit (`REQ-PKG-006`), and `Assets.car` once `T-PKG-05` completes (`REQ-PKG-007`). Apple Developer ID signing and notarization are optional until an Apple Developer account is provisioned; unsigned status and `xattr` instructions stay documented while Sigstore attestations (`REQ-PKG-009`) always verify build provenance.
8. **Release pipeline (`REQ-PKG-009`):** Each package task adds its own `packaging/<format>/build.sh`, `check.sh`, `check_selftest.sh` (or platform equivalent), `Taskfile.yml` target, and CI job. Once verified in CI, `.github/workflows/release.yml` attaches the artifact with a GitHub-safe filename, adds it to `SHA256SUMS`, and verifies both its SLSA provenance and CycloneDX SBOM attestations before creating the draft release.

## Spec changes on approval

- **PRD (`specs/prd/umbral-f2.md` §6.8):** fold `REQ-PKG-010` … `REQ-PKG-016`.
- **Tech (`specs/technical/umbral-architecture.md` §9 and §9.3):** document the multi-platform distribution formats, glibc baseline, verification scripts, and release asset list.
- **Tasks (`specs/tasks/umbral-hardening-tasks.md` or F2 packaging section):** fold `T-PKG-09` … `T-PKG-15` and their traceability matrix rows.

## Ratified Tech Lead Decisions (2026-12-02)

1. **Target release milestone:** **Release `0.1.0`.** `REQ-PKG-010` … `REQ-PKG-016` fold into `specs/prd/umbral-mvp.md` §6.14 and `T-PKG-09` … `T-PKG-15` fold into `specs/tasks/umbral-hardening-tasks.md`.
2. **CLI/TUI vs. Desktop separation on Linux and macOS:**
   - **Debian & Ubuntu (`.deb`):** split into `umbral` (headless: `umbrald`, `umb`, `umbral-tui`, `systemd --user` unit, icons, TUI `.desktop`, no GTK/WebKit dependency) and `umbral-desktop` (desktop GUI client depending on `umbral` + desktop runtime).
   - **Fedora (`.rpm`):** split into `umbral` (headless: `umbrald`, `umb`, `umbral-tui`, `systemd --user` unit, icons, TUI `.desktop`) and `umbral-desktop` (desktop GUI client depending on `umbral` + desktop runtime).
   - **macOS:** `umbral-<version>-darwin-arm64.tar.gz` remains the headless CLI/TUI + daemon + `launchd` distribution, while `Umbral-<version>-darwin-arm64.dmg` delivers the desktop `Umbral.app` bundle (with embedded daemon/CLI helpers).
   - **Universal Linux desktop formats (Flatpak, Snap, AppImage):** self-contained desktop distributions bundling `umbral-desktop` alongside `umbrald`, `umb`, and `umbral-tui`; headless server users install `umbral` via `.deb`, `.rpm`, or `.tar.gz`.
   - **Windows (`.exe`):** single installer bundling `umbrald.exe`, `umb.exe`, `umbral-tui.exe`, and `umbral-desktop.exe` (with optional component selection).
3. **Code signing certificates:** For `0.1.0`, every package ships with `SHA256SUMS`, CycloneDX SBOM, and Sigstore attestations (`REQ-PKG-009`); Windows Authenticode and Apple Developer ID notarization remain optional until certificates are provisioned and are disclosed explicitly.
4. **Desktop UI toolkit note:** The packaging contract is independent of the desktop UI toolkit (`umbral-desktop` is a thin JSON-RPC 2.0 client); evaluating a pure-Go or Flutter-based alternative to Wails v3 is tracked separately from packaging.
