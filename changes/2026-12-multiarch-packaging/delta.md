# Delta: Multi-Architecture Release Packaging (Linux ARM64, macOS Intel, Windows ARM64)

- **ID:** `2026-12-multiarch-packaging`
- **Date:** 2026-12-07
- **Status:** Approved (per Tech Lead request on 2026-12-07)
- **Specs touched:**
  - `specs/prd/umbral-mvp.md` (§6.14 `REQ-PKG-017`, v1.35)
  - `specs/technical/umbral-architecture.md` (`DD-033`, §9, v1.133)
  - `specs/tasks/umbral-hardening-tasks.md` (`T-PKG-16` … `T-PKG-19`, traceability matrix)

## Motivation

Release 0.1.0 currently builds and attests 11 packages across 3 OS×Arch targets (`linux/amd64`, `darwin/arm64`, `windows/amd64`). Users running ARM64 Linux workstations/servers/SBCs, Intel Macs (`darwin/amd64`), and Windows 11 ARM64 laptops (`windows/arm64`) lack first-class native installers and archives, even though `third_party/ffi` already embeds `libffi` for all four macOS/Windows architectures and `cmd/umbral-desktop` already commits both `rsrc_windows_amd64.syso` and `rsrc_windows_arm64.syso`.

## Decisions

1. **Full 6-target OS×Arch matrix (22 attested packages):**
   - **Linux `amd64` (`ubuntu-latest`) — 8 packages:** `umbral_<v>_amd64.deb`, `umbral-desktop_<v>_amd64.deb`, `umbral-<v>-1.x86_64.rpm`, `umbral-desktop-<v>-1.x86_64.rpm`, `io.github.ecrespo.Umbral-<v>-x86_64.flatpak`, `umbral_<v>_amd64.snap`, `Umbral-<v>-x86_64.AppImage`, `umbral-<v>-linux-amd64.tar.gz`.
   - **Linux `arm64` (`ubuntu-24.04-arm`) — 8 packages:** `umbral_<v>_arm64.deb`, `umbral-desktop_<v>_arm64.deb`, `umbral-<v>-1.aarch64.rpm`, `umbral-desktop-<v>-1.aarch64.rpm`, `io.github.ecrespo.Umbral-<v>-aarch64.flatpak`, `umbral_<v>_arm64.snap`, `Umbral-<v>-aarch64.AppImage`, `umbral-<v>-linux-arm64.tar.gz`.
   - **macOS Apple Silicon `arm64` (`macos-latest`) — 2 packages:** `umbral-<v>-darwin-arm64.tar.gz`, `Umbral-<v>-darwin-arm64.dmg`.
   - **macOS Intel `amd64` (`macos-15-intel`) — 2 packages:** `umbral-<v>-darwin-amd64.tar.gz`, `Umbral-<v>-darwin-amd64.dmg`.
   - **Windows `amd64` (`windows-latest`) — 1 package:** `Umbral-<v>-windows-amd64-setup.exe`.
   - **Windows `arm64` (`windows-11-arm`) — 1 package:** `Umbral-<v>-windows-arm64-setup.exe`.
2. **Native GitHub-hosted runners only:** Every architecture builds and verifies natively (`ubuntu-24.04-arm`, `macos-15-intel`, `windows-11-arm`) with zero cross-compiled binaries left untested, preserving `--deny-self-hosted-runners` on every Sigstore attestation (`REQ-PKG-009`).
3. **SHA-256 pinned AppImage ARM64 tools:** `packaging/appimage/Dockerfile` selects `x86_64` or `aarch64` based on `uname -m` and verifies `appimagetool-aarch64.AppImage` (`v1.9.1`, `f0837e7448a0c1e4e650a93bb3e85802546e60654ef287576f46c71c126a9158`) and `runtime-aarch64` (`20251108`, `00cbdfcf917cc6c0ff6d3347d59e0ca1f7f45a6df1a428a0d6d8a78664d87444`) by SHA-256.
4. **Windows ARM64 CGo toolchain & Inno Setup:** On `windows-11-arm`, `zig-aarch64-windows-0.16.0` (Tier 2) segfaults inside `zig build`; workflows therefore download SHA-256-pinned `zig-x86_64-windows-0.16.0.zip` (`68659eb5f1e4eb1437a722f1dd889c5a322c9954607f5edcf337bc3684a75a7e`), run it under Windows 11 ARM64 Prism emulation, build native ARM64 `ghostty-vt.dll` via `GHOSTTY_ZIG_FLAGS="-Dsimd=false -Dtarget=aarch64-windows-gnu"`, and compile native ARM64 CGo objects via `CC="zig cc -target aarch64-windows-gnu"`. `umbral-desktop.exe` links `rsrc_windows_arm64.syso` (`IMAGE_FILE_MACHINE_ARM64 = 0xaa64`), and `umbral.iss` emits `Umbral-<version>-windows-arm64-setup.exe` with `ArchitecturesAllowed=arm64` and `ArchitecturesInstallIn64BitMode=arm64`. Because Go's `-race` detector is unsupported on `windows/arm64`, Windows ARM64 CI executes Go tests without `-race` while `windows-latest` continues running `-race`.
5. **Single SBOM across the release:** CycloneDX SBOM generation runs once on `ubuntu-latest` and is attested against all 22 packages alongside Sigstore SLSA v1 build provenance and `SHA256SUMS`.
