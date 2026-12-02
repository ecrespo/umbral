# Tasks — Multi-Platform Installation Packages (`2026-12-distribution-packages`)

> Delta: `changes/2026-12-distribution-packages/delta-spec.md` (`PROPOSED`).
> Numbering continues directly after `T-PKG-08` in `specs/tasks/umbral-hardening-tasks.md`.

### [ ] T-PKG-09 · Debian & Ubuntu multi-distro `.deb` build and smoke verification
- **What:** Build the release `.deb` against a Debian-stable glibc baseline (`glibc 2.36` / Debian 12) so one `.deb` installs cleanly on both Debian stable (12/13) and Ubuntu LTS (24.04/26.04); extend `packaging/deb/smoke.sh` and CI's `deb` job to run clean-container install + `umb status` + icon-cache + uninstall smoke tests on both Debian and Ubuntu images.
- **REQ:** REQ-PKG-010, REQ-PKG-001, REQ-PKG-002, REQ-PKG-006, REQ-PKG-009
- **Files:** `packaging/deb/**`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `Taskfile.yml`
- **Depends on:** T-PKG-03, T-PKG-06, T-PKG-08
- **Done:** `packaging/deb/check.sh` and `check_selftest.sh` pass; clean-container smoke tests pass on both `debian:12` (or `debian:stable`) and `ubuntu:24.04`/`ubuntu:26.04` with `apt install ./umbral_*.deb` resolving `libc6` and `libffi8` cleanly.

### [ ] T-PKG-10 · Fedora `.rpm` package and container smoke verification
- **What:** Add `packaging/rpm/` (`umbral.spec` or deterministic `build.sh`, `check.sh`, `check_selftest.sh`, `smoke.sh`) producing a reproducible `umbral-<version>-1.x86_64.rpm` with `umbrald`, `umb`, `umbral-tui`, `hicolor` icons (`REQ-PKG-001`, `REQ-PKG-006`), `.desktop` (`REQ-PKG-002`), and disabled `/usr/lib/systemd/user/umbrald.service`, declaring `glibc` and `libffi` dependencies (`Recommends: git`); wire `task rpm`, `task rpm:smoke`, CI `rpm` job, and `.github/workflows/release.yml`.
- **REQ:** REQ-PKG-011, REQ-PKG-001, REQ-PKG-002, REQ-PKG-006, REQ-PKG-009
- **Files:** `packaging/rpm/**`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `Taskfile.yml`
- **Depends on:** T-PKG-09
- **Done:** `packaging/rpm/check.sh` and `check_selftest.sh` pass (including broken-package mutants); `dnf install -y ./umbral-*.rpm` in a clean `fedora:latest` container installs `libffi`, serves `umb status`, registers the icon, and removes cleanly; release workflow attests the `.rpm`.

### [ ] T-PKG-11 · Flatpak manifest, AppStream metainfo, and `.flatpak` bundle
- **What:** Add `packaging/flatpak/io.github.ecrespo.Umbral.yml`, `packaging/flatpak/io.github.ecrespo.Umbral.metainfo.xml`, `build.sh`, and `check.sh` producing a `x86_64` `.flatpak` bundle; validate AppStream metainfo with `appstreamcli validate --pedantic`; document and verify the Flatpak host-execution and sandbox boundary; wire `task flatpak`, CI job, and `.github/workflows/release.yml`.
- **REQ:** REQ-PKG-012, REQ-PKG-001, REQ-PKG-002, REQ-PKG-004, REQ-PKG-006, REQ-PKG-009
- **Files:** `packaging/flatpak/**`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `Taskfile.yml`
- **Depends on:** T-PKG-04, T-PKG-09
- **Done:** `appstreamcli validate` and `packaging/flatpak/check.sh` pass; the `.flatpak` bundle builds in CI, carries verified icons and `.desktop`, launches cleanly, and accurately reports sandbox status in `system.status`.

### [ ] T-PKG-12 · Snap package (`snap/snapcraft.yaml`) and CI verification
- **What:** Add `snap/snapcraft.yaml` (classic confinement, `amd64`) and `packaging/snap/check.sh` bundling `umbrald`, `umb`, `umbral-tui` (and `umbral-desktop`), `.desktop`, and kit icons (`REQ-PKG-001`, `REQ-PKG-006`), exposing `umbral`, `umbral.umb`, and `umbral.umbrald`; wire CI build/verification job and `.github/workflows/release.yml`.
- **REQ:** REQ-PKG-013, REQ-PKG-001, REQ-PKG-002, REQ-PKG-006, REQ-PKG-009
- **Files:** `snap/snapcraft.yaml`, `packaging/snap/**`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`
- **Depends on:** T-PKG-09
- **Done:** `snapcraft pack` builds `umbral_<version>_amd64.snap` in CI; `packaging/snap/check.sh` verifies squashfs contents, icon checksums, `.desktop` validity, and `confinement: classic`; release workflow attests the `.snap`.

### [ ] T-PKG-13 · Linux `x86_64` AppImage and clean-container smoke test
- **What:** Add `packaging/appimage/` (`AppRun`, `build.sh`, `check.sh`, `check_selftest.sh`, `smoke.sh`) producing a reproducible `Umbral-<version>-x86_64.AppImage` bundling the binaries, `libffi.so.8`, `.desktop`, and `REQ-PKG-001`/`006` icons with `ARGV0`/subcommand dispatch; wire `task appimage`, `task appimage:smoke`, CI job, and `.github/workflows/release.yml`.
- **REQ:** REQ-PKG-014, REQ-PKG-001, REQ-PKG-002, REQ-PKG-006, REQ-PKG-009
- **Files:** `packaging/appimage/**`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `Taskfile.yml`
- **Depends on:** T-PKG-09
- **Done:** `packaging/appimage/check.sh` and `check_selftest.sh` verify extracted AppDir contents and icon checksums; clean-container smoke test runs `./Umbral-*.AppImage --appimage-extract-and-run umb status` without `libffi8` installed on the host container; release workflow attests the `.AppImage`.

### [ ] T-PKG-14 · Windows `x86_64` `.exe` installer
- **What:** Add `packaging/windows/` (NSIS or Inno Setup script, `build.ps1`, `check.ps1`) producing `Umbral-<version>-windows-amd64-setup.exe` containing `umbrald.exe`, `umb.exe`, `umbral-tui.exe`, and `umbral-desktop.exe` (with `REQ-PKG-005` embedded icons), installing per-user to `%LOCALAPPDATA%\Programs\Umbral`, adding user `PATH`, creating Start Menu shortcuts, checking WebView2 Runtime, and registering clean uninstall; wire CI `windows-installer` job and `.github/workflows/release.yml`.
- **REQ:** REQ-PKG-015, REQ-PKG-005, REQ-PKG-006, REQ-PKG-009
- **Files:** `packaging/windows/**`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`
- **Depends on:** T-PKG-04, T-F2-50
- **Done:** On `windows-latest` CI runner, silent install (`/S` or `/VERYSILENT`) installs all binaries, `umb.exe status` succeeds against the installed `umbrald.exe`, `umbral-desktop.exe` embeds the kit's `.ico` byte for byte (`REQ-PKG-005`), silent uninstall removes files and shortcuts cleanly, and release workflow attests the `.exe`.

### [ ] T-PKG-15 · macOS `arm64` `.dmg` disk image (`Umbral.app`)
- **What:** Add `packaging/macos/` (`Info.plist.tmpl`, `build_dmg.sh`, `check_dmg.sh`, `check_selftest.sh`) assembling `Umbral.app` (bundle ID `io.github.ecrespo.Umbral`, binaries under `Contents/MacOS/`, `icons.icns` and optional `Assets.car` per `REQ-PKG-006`/`007`, and `launchd` plist template) and packaging `Umbral-<version>-darwin-arm64.dmg` with an `/Applications` symlink via `hdiutil`; wire `task dmg`, CI `macos-dmg` job, and `.github/workflows/release.yml`.
- **REQ:** REQ-PKG-016, REQ-PKG-006, REQ-PKG-007, REQ-PKG-009
- **Files:** `packaging/macos/**`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `Taskfile.yml`
- **Depends on:** T-PKG-07 (and T-PKG-05 for `Assets.car`)
- **Done:** On `macos-latest` CI runner, `hdiutil verify` passes, mounting the `.dmg` reveals `Umbral.app` and `/Applications` symlink, `plutil -lint` passes on `Info.plist` and the `launchd` plist, bundled `icons.icns` matches `CHECKSUMS.sha256`, `Umbral.app/Contents/MacOS/umb version` matches the tag, and release workflow attests the `.dmg`.

## Traceability matrix

| REQ | Tasks | Verification |
|---|---|---|
| REQ-PKG-010 | T-PKG-09 | `packaging/deb/check.sh`, `packaging/deb/check_selftest.sh`, and `packaging/deb/smoke.sh` on both Debian stable and Ubuntu LTS containers (CI `deb` job) |
| REQ-PKG-011 | T-PKG-10 | `packaging/rpm/check.sh`, `packaging/rpm/check_selftest.sh`, and `packaging/rpm/smoke.sh` on a clean `fedora:latest` container (CI `rpm` job) |
| REQ-PKG-012 | T-PKG-11 | `appstreamcli validate --pedantic` and `packaging/flatpak/check.sh` on the built `.flatpak` bundle (CI `flatpak` job) |
| REQ-PKG-013 | T-PKG-12 | `packaging/snap/check.sh` verifying squashfs layout, `confinement: classic`, `.desktop`, and icon checksums on the built `.snap` (CI `snap` job) |
| REQ-PKG-014 | T-PKG-13 | `packaging/appimage/check.sh`, `packaging/appimage/check_selftest.sh`, and `packaging/appimage/smoke.sh` on a clean Linux container without `libffi8` (CI `appimage` job) |
| REQ-PKG-015 | T-PKG-14 | `packaging/windows/check.ps1` silent install, `umb.exe status`, `REQ-PKG-005` icon verification, and silent uninstall on `windows-latest` (CI `windows-installer` job) |
| REQ-PKG-016 | T-PKG-15 | `packaging/macos/check_dmg.sh` (`hdiutil verify`, `plutil -lint`, icon checksum match, binary version check) and `check_selftest.sh` on `macos-latest` (CI `macos-dmg` job) |
