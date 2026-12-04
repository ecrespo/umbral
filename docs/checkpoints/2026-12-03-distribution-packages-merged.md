# Checkpoint — Fyne v2 Migration & Multi-Platform Distribution Packages Merged (`T-FYN-01`..`08`, `T-PKG-09`..`15`)

- **Date:** 2026-12-03
- **Branch:** `develop` at `6be0059` (synced with `origin/develop`)
- **Uncommitted local changes (intentional — not committed/pushed yet):**
  - `.github/workflows/ci.yml`: updated `actions/setup-node` to `v7.2.0` (`8fccf151e3ba8038c300f83b40c8fd1e94f9c5ce`, `node24` runtime) with `node-version: '26'` (latest official Node.js LTS, `v26.14.0 Lithium`), and upgraded `gitleaks/gitleaks-action` from `v2.3.9` (`node20`, deprecated) to `v3.0.0` (`e0c47f4f8be36e29cdc102c57e68cb5cbf0e8d1e`, `node24` runtime, zero input/behavior changes).
  - *Note on `mlugg/setup-zig`:* `v2.2.1` (`d1434d08867e3ee9daa34448df10607b98908d29`) is already the latest commit on upstream `main` (2026-01-19); upstream has not yet published a `node24` release (GitHub runners currently force it onto Node 24 with a deprecation warning).
  - Pre-existing untracked `skills/` directory remains untouched.

## Completed and merged into `develop` today

### 1. PR #115 (`ff78181`) — Pure-Go Fyne v2 Desktop Migration (`T-FYN-01` … `T-FYN-08`)
- Completed `T-FYN-05` (worktrees per-hunk review + landing hook/`fsmonitor` warnings + file tree editor), `T-FYN-06` (MCP tab with digest-pinned trust), `T-FYN-07` (cutover of `cmd/umbral-desktop` to Fyne v2, removal of Wails v3 / GTK 4 / WebKitGTK 6.0 / WebView2, `xvfb` smoke), and `T-FYN-08` (documentation/ADR/spec closure).
- All 12 CI checks green across Linux (`xvfb` desktop smoke), Windows (`umbral-desktop.exe` + `REQ-PKG-005` embedded icon test), and macOS.

### 2. PR #116 (`6be0059`) — Release 0.1.0 Multi-Platform Packages (`T-PKG-09` … `T-PKG-15`)
All **17/17** CI checks passed green across `ubuntu-latest`, `windows-latest`, and `macos-latest`:

| Task | REQ | Deliverable | Verification |
|---|---|---|---|
| `T-PKG-09` | `REQ-PKG-010` | Split Debian/Ubuntu `.deb` (`umbral` headless + `umbral-desktop` Fyne v2) + `packaging/linux/build_binaries.sh` (Debian 12 `glibc <= 2.36`, zero GTK/WebKitGTK) | `check.sh`, 16/16 mutants, bit-for-bit reproducibility, clean-container smoke on `debian:12`, `debian:13`, `ubuntu:24.04`, `ubuntu:26.04` + systemd smoke |
| `T-PKG-10` | `REQ-PKG-011` | Split Fedora `x86_64` `.rpm` (`umbral` headless + `umbral-desktop` Fyne v2) | `check.sh`, 13/13 mutants + 6 `rpmdev-vercmp` checks, clean `fedora:latest` container smoke |
| `T-PKG-11` | `REQ-PKG-012` | Flatpak bundle (`io.github.ecrespo.Umbral-*.flatpak` on `org.freedesktop.Platform//24.08`) | `appstreamcli validate --pedantic --no-net`, 11/11 kit icons, Landlock/Bubblewrap disclosure + live `umb status`, 5/5 mutants |
| `T-PKG-12` | `REQ-PKG-013` | Classic Snap (`snap/snapcraft.yaml`, `umbral_*_amd64.snap`) | `check.sh` squashfs + `confinement: classic` + icons + `.desktop` + live `umb version`, 6/6 mutants |
| `T-PKG-13` | `REQ-PKG-014` | Portable Linux `x86_64` AppImage (`Umbral-*-x86_64.AppImage`, SHA-256-pinned `appimagetool 1.9.1` & `type2-runtime 20251108`, bundled `libffi.so.8`) | `check.sh`, 5/5 mutants, offline `debian:12-slim` smoke with host `libffi.so.8` stripped |
| `T-PKG-14` | `REQ-PKG-015` | Windows `x86_64` per-user Inno Setup `.exe` (`packaging/windows/{umbral.iss,build.ps1,check.ps1}`, zero WebView2, bundles `ghostty-vt.dll`) | `windows-latest` CI: silent per-user install, HKCU `PATH`, Start Menu shortcuts, `REQ-PKG-005` icon test, live `umb.exe status`, silent uninstall |
| `T-PKG-15` | `REQ-PKG-016` | macOS `arm64` `.dmg` (`packaging/macos/{Info.plist.tmpl,build_dmg.sh,check_dmg.sh,check_selftest.sh}`, `Umbral.app` + `/Applications` symlink, split from headless `.tar.gz`) | `macos-latest` CI: `hdiutil verify`, `plutil -lint`, `icons.icns` checksum match, live `umb`/`umbrald`/`umbral-tui` version check, 6/6 mutants |
| Release pipeline | `REQ-PKG-009` | `.github/workflows/release.yml` updated for all **11** packages with `SHA256SUMS`, SLSA build provenance, and CycloneDX SBOM attestations | Ready for `v0.1.0-rc.3` dry run |

## Remaining open items before release `0.1.0`

1. **Open PR for the local `.github/workflows/ci.yml` Node 26 LTS & `gitleaks-action v3.0.0` update** (currently modified in working tree on `develop`; branch from `develop`, commit, open PR, and verify CI green).
2. **`[~] T-HRD-01` (rule-signing positive half):** Tech Lead signs a scratch `rules.json` offline with USB key `umbral-rules-2026a.key.age` and runs `./scripts/verify_rule_signing.sh <rules.json> <rules.json.sig>`.
3. **`[ ] T-REL-02`:** Human QA walk of `docs/qa/f1-tui.md`.
4. **`[ ] T-REL-01`:** Seven days of using `umbral-tui` as the daily driver with no blocking regression.
5. **`[ ] T-PKG-05` (macOS Liquid Glass asset catalog, optional):** Compile `Assets.car` with Apple Icon Composer / `actool`; `packaging/macos/build_dmg.sh` and `check_dmg.sh` already auto-wire `Assets.car` and `CFBundleIconName` when present (`REQ-PKG-007`).
6. **Release candidate smoke (`v0.1.0-rc.3`):** Tag `develop` to verify `.github/workflows/release.yml` builds, checks, and attests all 11 release packages end-to-end.
