# Tasks — Umbral hardening 0.1 (packaging and identity)

> Source specs: `specs/prd/umbral-mvp.md` §6.14 · `specs/plans/umbral-mvp-plan.md` (hardening phase)
> Folded from `changes/_archive/2026-09-visual-identity/`. REQ-PKG-004, REQ-PKG-005, REQ-PKG-007
> and REQ-PKG-008 live in `specs/prd/umbral-f2.md` §6.8 (finding A-12; the F2 PRD absorbed the
> holding file `umbral-f2-desktop.md` on 2026-10-22), with their tasks T-PKG-04 and T-PKG-05 in
> `umbral-f2-tasks.md`.

## Conventions for this file

Same as `umbral-f0-tasks.md`. Packaging is verified with commands rather than Go tests, which is why
its matrix lists commands.

## Tasks

### [x] 2026-09-11 T-PKG-01 · Incorporate the kit and pin checksums
- **What:**
  - the kit lives in `assets/branding/umbral-icons/`;
  - `CHECKSUMS.sha256` covers every binary of the kit;
  - CI job `icons` that rebuilds with `tools/build.py` and compares.
- **REQ:** REQ-PKG-001, REQ-PKG-006
- **Files:** `assets/branding/umbral-icons/**`, `scripts/icons_check.sh`, `.github/workflows/ci.yml`, `Taskfile.yml`
- **Depends on:** —
- **Done:** the `icons` job is green; changing one pixel of a PNG turns it red.
- **Result:** `scripts/icons_check.sh` does three things rather than one: verify the
  checksums, regenerate with `build.py` and compare, then validate the `.desktop` file. The
  regeneration step is what REQ-PKG-006 actually asks for, because checking the checksums
  alone would pass a source edit committed together with its new checksum. Verified by
  flipping one byte of the 48 px PNG: exit 1. The kit reproduces byte for byte from source,
  so 55 of the 56 artifacts were already correct; only the `.desktop` file changed, in
  T-PKG-02. The regeneration step degrades to a warning when `cairosvg` and `Pillow` are
  missing, so a contributor without them still gets the checksum and `.desktop` checks; CI
  installs both, so the full check always runs there.

### [x] 2026-09-11 T-PKG-02 · `.desktop` file for release 0.1
- **What:** set `Exec=umbral-tui` and `Terminal=true`, validate it in CI, and regenerate
  `CHECKSUMS.sha256` in the same commit because the `.desktop` file is covered by it (finding A-15).
- **REQ:** REQ-PKG-002, REQ-PKG-003
- **Files:** `assets/branding/umbral-icons/linux/share/applications/**`, `assets/branding/umbral-icons/CHECKSUMS.sha256`
- **Depends on:** T-PKG-01
- **Done:** `desktop-file-validate` without errors and the `icons` job still green after the change.
- **Result:** the change went into the `DESKTOP` template in `build.py`, not into the
  generated file, so the next regeneration keeps it. `desktop-file-validate` exits 0; it
  emits one *hint* about `Categories` listing more than one main category, which is
  pre-existing, is not an error, and is left for whoever revisits the kit's categories.
  `scripts/icons_check.sh` additionally asserts the four lines REQ-PKG-002 and REQ-PKG-003
  name, because the validator does not know which binary release 0.1 ships. Checksums
  regenerated, closing A-15.

### [x] 2026-10-24 T-PKG-03 · Installation in the `.deb`
- **What:** ship the hicolor tree and the `.desktop` file in the package; postinst triggers refresh
  `gtk-update-icon-cache` and `update-desktop-database`.
- **REQ:** REQ-PKG-001, REQ-PKG-002
- **Files:** `packaging/deb/**`. Written as `packaging/deb/build.sh`, `postinst`, `postrm`,
  `check.sh`, `check_selftest.sh` and `smoke.sh`; `task deb` and `task deb:smoke` in
  `Taskfile.yml`; the `deb` job in `.github/workflows/ci.yml`
- **Depends on:** T-PKG-02
- **Done:** `dpkg -c umbral_*.deb` lists the 11 icon files and the `.desktop` file; smoke test in an
  Ubuntu 26.04 container.

### [x] 2026-10-31 T-PKG-06 · `umbrald` as a `systemd --user` service
- **What:** a `systemd --user` unit for `umbrald`, shipped in the `.deb` under
  `/usr/lib/systemd/user/` and not enabled by default; `umb` keeps autostarting the daemon
  when the unit is not in use (Tech §9, delta `2026-10-deb-package`).
- **REQ:** Art. 9 — a 0.1 distribution item the Plan and Tech §9 set; REQ-HND-002 for the handoff a unit refuses
- **Files:** `packaging/deb/**`, `packaging/systemd/`
- **Depends on:** T-PKG-03
- **Done:** in the Ubuntu 26.04 smoke container with a user manager, `systemctl --user start
  umbrald` serves `umb status`, a stop leaves no process, and `dpkg -c` lists the unit. Written as
  `packaging/systemd/umbrald.service`, check 5/5 of `packaging/deb/check.sh` with three selftest
  mutants, and `packaging/deb/smoke_systemd.sh`, run by `task deb:smoke` and CI's `deb` job.

### [x] 2026-10-31 T-PKG-07 · tar.gz archives and the `launchd` plist
- **What:** the Linux and macOS tar.gz archives of the three binaries, the Linux one with the
  kit's `share/` tree, and a `launchd` agent plist for `umbrald` in the macOS one (Tech §9,
  Plan's Hardening phase, delta `2026-10-deb-package`).
- **REQ:** Tech §9 (0.1 distribution); REQ-PKG-001, REQ-PKG-002 for the Linux archive's `share/`
- **Files:** `packaging/tar/**`, `packaging/launchd/`
- **Depends on:** T-PKG-03
- **Done:** each archive is built in CI on its OS and unpacks to binaries that print their
  version; the plist passes `plutil -lint`. Written as `packaging/tar/build.sh`, `check.sh`,
  `check_selftest.sh` and `packaging/launchd/io.github.ecrespo.umbral.umbrald.plist`, run by
  `task tar` and CI's `archives` job on `ubuntu-latest` and `macos-latest`.

### [x] 2026-11-18 T-PKG-08 · the package names libffi, which the daemon opens at start
- **What:** `umbrald` panics at start without `libffi.so.8`, which yzma's purego bindings open
  and no binary links, so `Depends` derived from the binaries never named it (delta
  `2026-11-deb-libffi`).
- **REQ:** Tech §9.3 (0.1 distribution); Art. 1 (the gate's smoke installs what a user installs)
- **Files:** `packaging/deb/**`, `packaging/tar/build.sh`
- **Depends on:** T-PKG-03, T-PKG-06, T-PKG-07
- **Done:** the `.deb` declares `libffi8` and `check.sh` refuses one that does not; installed
  alone in a clean Ubuntu 26.04 container, `umb` autostarts the daemon, and the unit starts it
  in a container booted with systemd; the Linux archive's `README` names the library.

### [x] 2026-12-03 T-PKG-09 · Debian & Ubuntu multi-distro `.deb` split (`umbral` + `umbral-desktop`) and smoke verification
- **What:** Build the release `.deb` packages against a Debian-stable glibc baseline (`glibc 2.36` / Debian 12), split into headless `umbral` (`umbrald`, `umb`, `umbral-tui`, `systemd --user` unit, icons, TUI `.desktop`) and `umbral-desktop` (desktop GUI client depending on `umbral` + desktop runtime); extend `packaging/deb/smoke.sh` and CI's `deb` job to run clean-container install + `umb status` + icon-cache + uninstall smoke tests on both Debian stable and Ubuntu LTS images (ratified delta `2026-12-distribution-packages`).
- **REQ:** REQ-PKG-010, REQ-PKG-001, REQ-PKG-002, REQ-PKG-006, REQ-PKG-009
- **Files:** `packaging/deb/**`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `Taskfile.yml`
- **Depends on:** T-PKG-03, T-PKG-06, T-PKG-08
- **Done:** `packaging/deb/check.sh` and `check_selftest.sh` verify both `umbral` and `umbral-desktop` `.deb` packages; clean-container smoke tests pass on both Debian stable and Ubuntu LTS with `apt install ./umbral_*.deb` resolving `libc6` and `libffi8` cleanly without pulling GTK/WebKit into the headless package.

### [x] 2026-12-03 T-PKG-10 · Fedora `.rpm` packages (`umbral` + `umbral-desktop`) and container smoke verification
- **What:** Add `packaging/rpm/` (`build.sh`, `check.sh`, `check_selftest.sh`, `smoke.sh`) producing reproducible `x86_64` RPMs split into headless `umbral` (`umbrald`, `umb`, `umbral-tui`, `hicolor` icons, `.desktop`, disabled `/usr/lib/systemd/user/umbrald.service`, `glibc` and `libffi` deps, `Recommends: git`) and `umbral-desktop`; wire `task rpm`, `task rpm:smoke`, CI `rpm` job, and `.github/workflows/release.yml`.
- **REQ:** REQ-PKG-011, REQ-PKG-001, REQ-PKG-002, REQ-PKG-006, REQ-PKG-009
- **Files:** `packaging/rpm/**`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `Taskfile.yml`
- **Depends on:** T-PKG-09
- **Done:** `packaging/rpm/check.sh` and `check_selftest.sh` pass (including broken-package mutants); `dnf install -y ./umbral-*.rpm` in a clean `fedora:latest` container installs `libffi`, serves `umb status`, registers the icon, and removes cleanly; release workflow attests the `.rpm` assets.

### [x] 2026-12-03 T-PKG-11 · Flatpak manifest, AppStream metainfo, and `.flatpak` desktop bundle
- **What:** Add `packaging/flatpak/io.github.ecrespo.Umbral.yml`, `packaging/flatpak/io.github.ecrespo.Umbral.metainfo.xml`, `build.sh`, and `check.sh` producing a `x86_64` `.flatpak` desktop bundle; validate AppStream metainfo with `appstreamcli validate --pedantic`; document and verify the Flatpak host-execution and sandbox boundary; wire `task flatpak`, CI job, and `.github/workflows/release.yml`.
- **REQ:** REQ-PKG-012, REQ-PKG-001, REQ-PKG-002, REQ-PKG-004, REQ-PKG-006, REQ-PKG-009
- **Files:** `packaging/flatpak/**`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `Taskfile.yml`
- **Depends on:** T-PKG-04, T-PKG-09
- **Done:** `appstreamcli validate` and `packaging/flatpak/check.sh` pass; the `.flatpak` bundle builds in CI, carries verified icons and `.desktop`, launches cleanly, and accurately reports sandbox status in `system.status`; release workflow attests the `.flatpak`.

### [x] 2026-12-03 T-PKG-12 · Snap package (`snap/snapcraft.yaml`) and CI verification
- **What:** Add `snap/snapcraft.yaml` (`confinement: classic`, `amd64`) and `packaging/snap/check.sh` bundling `umbrald`, `umb`, `umbral-tui`, and `umbral-desktop`, desktop integration, and kit icons (`REQ-PKG-001`, `REQ-PKG-006`), exposing `umbral`, `umbral.umb`, and `umbral.umbrald`; wire CI build/verification job and `.github/workflows/release.yml`.
- **REQ:** REQ-PKG-013, REQ-PKG-001, REQ-PKG-002, REQ-PKG-006, REQ-PKG-009
- **Files:** `snap/snapcraft.yaml`, `packaging/snap/**`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`
- **Depends on:** T-PKG-09
- **Done:** `snapcraft pack` builds `umbral_<version>_amd64.snap` in CI; `packaging/snap/check.sh` verifies squashfs contents, icon checksums, `.desktop` validity, and `confinement: classic`; release workflow attests the `.snap`.

### [x] 2026-12-03 T-PKG-13 · Linux `x86_64` AppImage and clean-container smoke test
- **What:** Add `packaging/appimage/` (`AppRun`, `build.sh`, `check.sh`, `check_selftest.sh`, `smoke.sh`) producing a reproducible `Umbral-<version>-x86_64.AppImage` bundling `umbrald`, `umb`, `umbral-tui`, `umbral-desktop`, `libffi.so.8`, `.desktop`, and `REQ-PKG-001`/`006` icons with `ARGV0`/subcommand dispatch; wire `task appimage`, `task appimage:smoke`, CI job, and `.github/workflows/release.yml`.
- **REQ:** REQ-PKG-014, REQ-PKG-001, REQ-PKG-002, REQ-PKG-006, REQ-PKG-009
- **Files:** `packaging/appimage/**`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `Taskfile.yml`
- **Depends on:** T-PKG-09
- **Done:** `packaging/appimage/check.sh` and `check_selftest.sh` verify extracted AppDir contents and icon checksums; clean-container smoke test runs `./Umbral-*.AppImage --appimage-extract-and-run umb status` without `libffi8` installed on the host container; release workflow attests the `.AppImage`.

### [x] 2026-12-03 T-PKG-14 · Windows `x86_64` `.exe` installer
- **What:** Add `packaging/windows/` (NSIS or Inno Setup script, `build.ps1`, `check.ps1`) producing `Umbral-<version>-windows-amd64-setup.exe` containing `umbrald.exe`, `umb.exe`, `umbral-tui.exe`, and `umbral-desktop.exe` (with `REQ-PKG-005` embedded icons), installing per-user to `%LOCALAPPDATA%\Programs\Umbral`, adding user `PATH`, creating Start Menu shortcuts, checking WebView2 Runtime, and registering clean uninstall; wire CI `windows-installer` job and `.github/workflows/release.yml`.
- **REQ:** REQ-PKG-015, REQ-PKG-005, REQ-PKG-006, REQ-PKG-009
- **Files:** `packaging/windows/**`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`
- **Depends on:** T-PKG-04, T-F2-50
- **Done:** On `windows-latest` CI runner, silent install installs all binaries, `umb.exe status` succeeds against the installed `umbrald.exe`, `umbral-desktop.exe` embeds the kit's `.ico` byte for byte (`REQ-PKG-005`), silent uninstall removes files and shortcuts cleanly, and release workflow attests the `.exe`.

### [x] 2026-12-03 T-PKG-15 · macOS `arm64` `.dmg` desktop disk image (`Umbral.app`, split from CLI/TUI `.tar.gz`)
- **What:** Add `packaging/macos/` (`Info.plist.tmpl`, `build_dmg.sh`, `check_dmg.sh`, `check_selftest.sh`) assembling the desktop `Umbral.app` bundle (bundle ID `io.github.ecrespo.Umbral`, desktop binary + embedded `umbrald`/`umb`/`umbral-tui` under `Contents/MacOS/`, `icons.icns` and optional `Assets.car` per `REQ-PKG-006`/`007`, and `launchd` plist template) and packaging `Umbral-<version>-darwin-arm64.dmg` with an `/Applications` symlink via `hdiutil`, keeping `umbral-<version>-darwin-arm64.tar.gz` as the headless CLI/TUI package; wire `task dmg`, CI `macos-dmg` job, and `.github/workflows/release.yml`.
- **REQ:** REQ-PKG-016, REQ-PKG-006, REQ-PKG-007, REQ-PKG-009
- **Files:** `packaging/macos/**`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `Taskfile.yml`
- **Depends on:** T-PKG-07 (and T-PKG-05 for `Assets.car`)
- **Done:** On `macos-latest` CI runner, `hdiutil verify` passes, mounting the `.dmg` reveals `Umbral.app` and `/Applications` symlink, `plutil -lint` passes on `Info.plist` and the `launchd` plist, bundled `icons.icns` matches `CHECKSUMS.sha256`, `Umbral.app/Contents/MacOS/umb version` matches the tag, and release workflow attests the `.dmg`.

### [x] 2026-12-07 T-PKG-16 · Linux `arm64` (`aarch64`) multi-format packages (`.deb`, `.rpm`, `.flatpak`, `.snap`, `.AppImage`, `.tar.gz`)
- **What:** Parameterize `packaging/rpm/build.sh`, `packaging/flatpak/{build.sh,check.sh,check_selftest.sh}`, `packaging/snap/build.sh`, `snap/snapcraft.yaml`, and `packaging/appimage/{Dockerfile,build.sh,check_selftest.sh}` for native `aarch64`/`arm64` builds (with SHA-256-pinned `appimagetool-aarch64.AppImage` and `runtime-aarch64`) and wire native `ubuntu-24.04-arm` verification in CI (DD-033).
- **REQ:** REQ-PKG-017, REQ-PKG-010, REQ-PKG-011, REQ-PKG-012, REQ-PKG-013, REQ-PKG-014
- **Files:** `packaging/rpm/build.sh`, `packaging/flatpak/**`, `packaging/snap/build.sh`, `snap/snapcraft.yaml`, `packaging/appimage/**`, `.github/workflows/ci.yml`
- **Depends on:** T-PKG-09 … T-PKG-13
- **Done:** On `ubuntu-24.04-arm`, all 8 Linux `arm64` packages build from Debian 12 baseline binaries, pass every `check.sh`, `check_selftest.sh`, and container smoke test (`deb`, `rpm`, `appimage`).

### [x] 2026-12-07 T-PKG-17 · macOS Intel (`amd64`) `.tar.gz` and `.dmg` packages
- **What:** Expand CI `archives` and `macos-dmg` matrices to include `macos-15-intel` so `umbral-<version>-darwin-amd64.tar.gz` and `Umbral-<version>-darwin-amd64.dmg` build and pass `check.sh`, `check_dmg.sh`, `check_selftest.sh`, and `plutil -lint` natively on Intel macOS (DD-033).
- **REQ:** REQ-PKG-017, REQ-PKG-016, REQ-PKG-006, REQ-PKG-007
- **Files:** `.github/workflows/ci.yml`
- **Depends on:** T-PKG-07, T-PKG-15
- **Done:** On `macos-15-intel`, both `umbral-<version>-darwin-amd64.tar.gz` and `Umbral-<version>-darwin-amd64.dmg` pass all layout, plist, icon checksum, binary version, and mutant checks.

### [x] 2026-12-07 T-PKG-18 · Windows `arm64` `.exe` installer and `IMAGE_FILE_MACHINE_ARM64` verification
- **What:** Parameterize `packaging/desktop/syso_test.go`, `packaging/windows/umbral.iss`, and `packaging/windows/build.ps1` for `-Arch arm64` (`ArchitecturesAllowed=arm64`, `ArchitecturesInstallIn64BitMode=arm64`, `Umbral-<version>-windows-arm64-setup.exe`), and add native `windows-11-arm` CI verification compiling CGo via Zig `aarch64-windows-gnu` (DD-033).
- **REQ:** REQ-PKG-017, REQ-PKG-015, REQ-PKG-005, REQ-PKG-006
- **Files:** `packaging/desktop/syso_test.go`, `packaging/windows/**`, `.github/workflows/ci.yml`
- **Depends on:** T-PKG-14, T-F2-50
- **Done:** On `windows-11-arm`, all four Windows ARM64 binaries + `ghostty-vt.dll` build natively, `TestTheWindowsExecutableEmbedsTheKitIcon_REQ_PKG_005` verifies `IMAGE_FILE_MACHINE_ARM64` + embedded kit icon, and `packaging/windows/check.ps1` passes silent install, `umb.exe status`, and silent uninstall on `Umbral-*-windows-arm64-setup.exe`.

### [x] 2026-12-07 T-PKG-19 · Multi-architecture release workflow (22 attested packages across 6 OS×Arch targets)
- **What:** Expand `.github/workflows/release.yml` `packages` matrix to `[ubuntu-latest, ubuntu-24.04-arm, macos-latest, macos-15-intel, windows-latest, windows-11-arm]`, keep CycloneDX SBOM generation once on `ubuntu-latest`, widen checksum/attestation/release globs to cover `aarch64`/`arm64`/`amd64` assets, and enforce 22 attested packages in `SHA256SUMS` (DD-033).
- **REQ:** REQ-PKG-017, REQ-PKG-009
- **Files:** `.github/workflows/release.yml`
- **Depends on:** T-PKG-16, T-PKG-17, T-PKG-18
- **Done:** `scripts/tool_versions_check.sh` and `scripts/tool_versions_selftest.sh` pass, and every target's exact package steps are verified green in CI across all 6 OS×Arch runners.

### [x] 2026-12-29 T-REL-01 · A week of the TUI as the main terminal, before release 0.1
- **What:** the TUI used for one week as the main terminal without blocking regressions —
  F0's third exit criterion, moved here by delta `2026-09-defer-tui-week` so the week is spent
  on the TUI that ships, agent panel included. A human's to perform; no code.
- **REQ:** Art. 9 — a release gate set by the plan (delta `2026-09-defer-tui-week`); no REQ.
- **Files:** `docs/qa/` (the record of the week, beside `docs/qa/f0-tui.md`)
- **Depends on:** the F1 TUI work (T-F1-20)
- **Done:** seven days of the TUI as the daily driver with no blocking regression, recorded
  where `docs/qa/f0-tui.md` was. Release 0.1 does not ship without it.

### [x] 2026-12-05 T-REL-02 · Walk `docs/qa/f1-tui.md`, before release 0.1
- **What:** the human walk of the agent panel that closes `T-F1-20`'s Done line, moved here by
  delta `2026-10-f1-close` when F1 closed. It includes the extensions view T-F1-37 added: the
  `mcp:` and `skills:` rows, a server going `unavailable`, and a turn's row of MCP tools and
  loaded skills. A human's to perform; no code unless a step fails.
- **REQ:** REQ-TUI-001, REQ-TUI-002, REQ-TUI-003, REQ-TUI-004
- **Files:** `docs/qa/f1-tui.md`
- **Depends on:** T-F1-20, T-F1-37. **Goes before T-REL-01.**
- **Done:** every step of `docs/qa/f1-tui.md` walked on a real daemon with no step failing, and
  the walk recorded in the file. Release 0.1 does not ship without it.

### [x] 2026-12-02 T-REL-03 · The release workflow's first run
- **What:** `.github/workflows/release.yml` has never run (delta `2026-11-signed-releases`,
  decision 4). Push a pre-release tag, `v0.1.0-rc.1`, from `develop`; read the draft release
  it leaves; check one download. What the run breaks is fixed here. The workflow publishes
  and never checks what it made, so this task also adds a step, before the release is
  created, that runs `sha256sum -c SHA256SUMS` and verifies each package's two attestations;
  without it nothing reddens if an attestation step is removed later.
  Whether this task gates release 0.1, as T-REL-01 and T-REL-02 do, is the Tech Lead's to
  decide; delta `2026-11-open-questions` proposes that it does.
- **REQ:** REQ-PKG-009
- **Files:** `.github/workflows/release.yml`
- **Depends on:** T-PKG-03, T-PKG-07, T-PKG-08. The repository is public, which the
  attestations need (R2).
- **Done:** the draft release of `v0.1.0-rc.1` holds the `.deb`, both tar.gz archives,
  `SHA256SUMS` and the SBOM; `sha256sum -c SHA256SUMS` passes on a download;
  `gh attestation verify <file> --repo ecrespo/umbral` accepts its build provenance, bound to
  the workflow and the tag, and its SBOM attestation; the workflow's own verification step
  fails a run whose attestation step was removed; a tag on a commit that is on neither
  `develop` nor `main` is refused. The tag is pushed by the Tech Lead.

### [x] 2026-12-05 T-HRD-01 · The project's rule-signing key
- **What:** the Tech Lead creates the project's signing key under
  `docs/runbooks/rule-signing.md` §4.1, and its fingerprint becomes the trust seed T-F1-30
  ships empty (delta `2026-10-f1-close`).
- **REQ:** REQ-SEC-011, REQ-SEC-013, Art. 5 (signed rule material)
- **Files:** `internal/security/adapters/rules/trustseed/`, `docs/runbooks/rule-signing.md`
- **Depends on:** T-F1-30
- **Done:** a bundle signed with the key and served locally is accepted by a daemon built with the
  seed, and one signed with any other key is refused and recorded in `egress_log`.

### [x] 2026-10-24 T-HRD-02 · The questions F1's ratified deltas left open
- **What:** answer each of the seven by a delta, or accept it in writing in the delta that raised
  it (delta `2026-10-f1-close`):
  - `2026-10-skill-catalog`: forms of a command the normaliser does not see (`env -S`, a word
    built by substitution, a raw JSON-RPC client); `umb rules key add|rotate`, `rollback` and
    `reset` not being destructive; `skill_load` serving the stored copy without checking its
    digest;
  - `2026-10-umb-mcp-panel`: the catalog's descriptions reaching the system prompt without
    tainting the turn; `umb skill`/`umb mcp` from the agent's own PTY guarded only by patterns,
    not refused by the daemon; `umb mcp remove` not being destructive; which `env_refs` a `cli`
    client may set;
  - `2026-10-acp-mediation` (added 2026-10-24): the command normaliser reads no quotes, so a
    `run_command` line the model writes — `env 'A=x y' rm -rf /` — hides its program from the
    destructive floor (an ACP terminal is decided on its words as well); `run_command` in a zsh
    PTY loses a last line printed without a newline (`PROMPT_SP`).
  - `2026-10-usf2-live` (added 2026-10-24): a hosted OpenCode is not offline — its empty isolated
    cache makes it install its provider package from npm and fetch a model catalogue at start —
    and whether the manifest should switch that off; a hosted agent learns the main copy and its
    sibling threads' worktrees from git and may read them, unmediated by design. (Its third
    question, what "US-F2-001 passes" means, belongs to the F2a close rather than here.)
- **REQ:** REQ-SEC-005, REQ-SKL-005, REQ-CLI-008
- **Files:** `changes/<YYYY-MM>-<slug>/` per decision; code only where a decision asks for it
- **Depends on:** —
- **Done:** each question names its answer and where it was decided; `task ci` green on any code
  that answer required.
- **Answered** by delta `2026-10-hrd02-open-questions`, ratified by the Tech Lead on 2026-10-24
  ("Ratifico el delta y el PR #50"); the code each answer needs is its own task below:
  - Q1 (`env -S`, substitution, raw JSON-RPC) and Q8 (`env 'A=x y' rm -rf /`, through
    `run_command` and ACP `execute`): a real shell parser, dynamic words ask, `setsid` and
    launchers read as wrappers — **T-HRD-06**;
  - Q2 (`umb rules key add|rotate`, `rollback`, `reset`) and Q6 (`umb mcp remove`): new
    `umb_rules_change` and `umb_mcp_remove` patterns, defence in depth for the Tech §5.3
    residual only — **T-HRD-07**;
  - Q3 (`skill_load` and the digest): hash on every load and serve from that read — **T-HRD-08**;
  - Q4 (catalog descriptions untainted): a delimited third-party block in `# Skills` —
    **T-HRD-09**;
  - Q5 (`umb skill`/`umb mcp` from the agent's PTY): closed by `2026-10-full-auto` decision 8,
    the Tech §5.3 residual accepted, once T-HRD-05 is done;
  - Q7 (which `env_refs` a `cli` client may set): accepted as is, the Tech §5.3 residual
    accepted, once T-HRD-05 is done;
  - Q9 (zsh `PROMPT_SP`): `unsetopt PROMPT_SP` after the user's rc in sessions the daemon flags
    as an agent's — **T-HRD-10**;
  - Q10 (a hosted OpenCode is not offline): the manifest's fixed `OPENCODE_DISABLE_*` variables,
    amending REQ-ACP-009 — **T-HRD-11**; a shared package cache is left to an F2 slice;
  - Q11 (sibling worktrees readable): disclosed now in PRD F2 0.9 REQ-ACP-007, shown by
    **T-HRD-12**; an OS sandbox is left to an F2 slice;
  - Q12 (new: a hosted agent's own processes are not "inside an agent's terminal"): its pids join
    `agentPeer` and it is started with `Setsid` — **T-HRD-05**, first.

### [x] 2026-10-24 T-HRD-05 · A hosted agent is refused what an agent's terminal is refused
- **What:** Q12: `cmd/umbrald`'s `agentPeer` also counts the processes of hosted ACP agents, which the ACP host lists (`Host.AgentPIDs`, wired by `cmd/umbrald`) when it launches them with `Setsid` (process-group signalling on cancel is unchanged). A hosted agent, or a command it runs itself, calling a `userOnly` method gets `PERMISSION_DENIED` like an agent's terminal (REQ-ORC-004). (delta `2026-10-hrd02-open-questions`).
- **REQ:** REQ-ORC-004, REQ-ACP-009
- **Files:** `internal/acp/**`, `cmd/umbrald/agentpeer.go`, `cmd/umbrald/acp.go`. Written as `internal/acp/adapters/sdk/host.go` (`AgentPIDs`, `Setsid`), `process.go` (the pid recorded from the start, the group killed at exit before reaping, stderr `/dev/null`), `reap_linux.go`/`reap_other.go`, `acptest/acptest.go` (the `dial` prompt), `cmd/umbrald/main.go` and `agentpeer.go`; tests `TestAHostedAgentIsRefusedTheUsersMethods_REQ_ORC_004`, `TestAHostedAgentIsKnownByItsSession_REQ_ORC_004`, `TestAHostedAgentsExitEndsWhatItLeft_REQ_ORC_004` and `TestAReusedPidStaysListedForItsNewerAgent_REQ_ORC_004`; delta `2026-10-hosted-agent-peer`
- **Depends on:** T-F2-08
- **Done:** a test with a fake hosted agent that calls `skill.install` over the socket is refused, seen red first; `task ci` green. Goes first.

### [x] 2026-10-24 T-HRD-06 · A shell parser in front of the destructive patterns
- **What:** Q1 and Q8: the command normaliser behind `MatchDestructive` parses the line with a real shell parser (a new dependency, checked under Art. 9); a word built at run time (`$(…)`, a variable, `env -S`) makes the line ask; `setsid`, `systemd-run`, `at` and `ssh localhost` are read as wrappers. Both paths into it are covered: `run_command` and the ACP `execute` permission's `raw_input.command`. (delta `2026-10-hrd02-open-questions`).
- **REQ:** REQ-SEC-005, REQ-ACP-003
- **Files:** `internal/security/domain/policy_destructive.go` and its tests, `go.mod`. Written as `policy_destructive.go` (the normaliser on `mvdan.cc/sh/v3/syntax`, `UnknownDynamicWord`/`UnknownStdinScript`/`UnknownUnparseable`), `.go-arch-lint.yml` (the `shell-syntax` vendor for `security-domain` only), `go.mod`; tests `TestDestructiveEvasionsAsk_REQ_SEC_005`, `TestARunCommandEvasionAsks_REQ_SEC_005` and `TestAnACPExecuteEvasionAsks_REQ_ACP_003`; delta `2026-10-shell-parser`
- **Depends on:** T-HRD-05
- **Done:** a table of evasions — `env -S`, `env 'A=x y' rm -rf /`, `$(…)`, `setsid -f umb skill install x` — asks on both paths, each red first; the existing pattern tests stay green.

### [x] 2026-10-24 T-HRD-07 · Destructive patterns for `umb rules` and `umb mcp remove`
- **What:** Q2 and Q6: built-in patterns `umb_rules_change` (`umb rules key add|rotate|remove`, `rollback`, `reset`) and `umb_mcp_remove`, defence in depth for the Tech §5.3 residual; the daemon's refusal stays the control, and an approved command still ends `PERMISSION_DENIED` when the peer check sees the caller. Tech §5.3's list gains both. (delta `2026-10-hrd02-open-questions`).
- **REQ:** REQ-SEC-005, REQ-CLI-008
- **Files:** `internal/security/domain/policy_destructive.go`, `policy_test.go`, Tech §5.3. Written as two entries of `DefaultDestructivePatterns` and their lines in `TestDestructiveAlwaysAsk_REQ_SEC_005`; delta `2026-10-rules-mcp-patterns`
- **Depends on:** T-HRD-06
- **Done:** each command matches its pattern and `umb rules status`/`umb mcp list` do not; `policy_test.go`'s `umb mcp remove x` moves to the destructive list.

### [x] 2026-10-24 T-HRD-08 · `skill_load` checks the stored copy's digest
- **What:** Q3: `ReadSkill` reads the stored bundle once, hashes it against the installed digest and serves the entry from that same read; a mismatch refuses the load, names the skill and tells the user to reinstall it. (delta `2026-10-hrd02-open-questions`).
- **REQ:** REQ-SKL-005
- **Files:** `internal/context/adapters/skills/**`
- **Depends on:** —
- **Done:** a test that edits the stored copy after install is refused, red first.

### [x] 2026-10-24 T-HRD-09 · Catalog descriptions as third-party text
- **What:** Q4: the `# Skills` section of the system prompt wraps the catalog in a delimited block whose preamble says the descriptions are third-party text, not instructions. Taint stays for content the user never saw. (delta `2026-10-hrd02-open-questions`).
- **REQ:** REQ-SKL-005
- **Files:** `internal/context/**` (the prompt builder)
- **Depends on:** —
- **Done:** a prompt test shows the block and preamble, and a description that tries to close it cannot.

### [x] 2026-10-24 T-HRD-10 · No lost last line in an agent's zsh
- **What:** Q9: the daemon marks the sessions it owns for an agent, and the zsh bootstrap runs `unsetopt PROMPT_SP` after the user's rc in those sessions only; a `precmd` hook re-applies it only if a framework turns it back on at every prompt. (delta `2026-10-hrd02-open-questions`).
- **REQ:** REQ-AGT-007
- **Files:** `internal/sessions/adapters/shellinteg/**`, `shell/zsh/`
- **Depends on:** —
- **Done:** `run_command` of `printf x` in a zsh thread PTY returns `x`, red first; skipped where zsh is absent; a user's own pane keeps `PROMPT_SP`. Written as `internal/sessions/lifecycle.go` (`umbralEnv`, `umbralOwned`) and `shell/zsh/.zshrc` (precmd and preexec); tests in `internal/sessions/integration/agent_test.go` and `env_test.go`; delta `2026-10-zsh-prompt-sp`.

### [x] 2026-10-31 T-HRD-11 · A hosted OpenCode starts without its own update traffic
- **What:** Q10: a manifest field of fixed variables the user's `env` refs cannot override; the OpenCode manifest sets its `OPENCODE_DISABLE_*` switches. Its delta amends PRD F2 REQ-ACP-009's environment allowlist with "the manifest's fixed variables". (delta `2026-10-hrd02-open-questions`).
- **REQ:** REQ-ACP-009
- **Files:** `internal/acp/**` (the manifest), `specs/prd/umbral-f2.md`
- **Depends on:** —
- **Done:** a test that the fixed variables reach the agent and a ref cannot override them; the disclosure stays true. Written as `Manifest.FixedEnv` in `internal/acp/domain/manifest.go`, set last by `Environment` and reserved by `ReservesEnv`; `TestTheManifestsFixedVariablesReachTheAgent_REQ_ACP_009`; delta `2026-10-opencode-fixed-env`.

### [x] 2026-10-31 T-HRD-12 · The disclosure names the readable worktrees
- **What:** Q11: what `umb thread create --agent` and the agent panel show for a hosted thread adds that the agent can read the repository's main copy and every other thread's worktree, as PRD F2 0.9 REQ-ACP-007 now says. (delta `2026-10-hrd02-open-questions`).
- **REQ:** REQ-ACP-007
- **Files:** `cmd/umb/thread.go`, `internal/tui/**` (the hosted-thread notice)
- **Depends on:** —
- **Done:** both texts carry the sentence, checked by their existing disclosure tests. Written in `cmd/umb/thread.go` and `internal/tui/agent.go` (`threadLines`); `TestAnACPThreadDisclosesItsTrafficAtCreation_REQ_ACP_007`, `TestAgentPanelSaysAHostedThreadIsUnobserved_REQ_ACP_007`.

### [x] 2026-10-24 T-HRD-03 · Three defects known when F1 closed
- **What** (delta `2026-10-f1-close`):
  - `fetch_url` follows four redirects where Tech §5.3 allows five: `CheckRedirect` refuses at
    `len(via) >= fetchMaxHops`, and `via` already holds the first request;
  - `TestAResponseOverTheLimitIsResultTooLarge_REQ_API_005` timed out on the macOS runner after
    five seconds reading the reply (PR #26, run 39779926649's first attempt, 2026-10-22), and
    passed on a rerun. The `REQ_AGT_007` cancel flake first listed here was fixed under this
    task by delta `2026-10-agent-pty-settle` (PR #27) before F1 closed;
  - API §5.37 numbers two sections (`api.schema` and `skill.*`);
  - added by the Tech Lead on 2026-10-23 and fixed under this task:
    `TestUmbAiStreamsALongAnswer_REQ_CLI_001` failed about once in 100 runs with two CPUs,
    `umb ai` ending with `ErrStreamOverflow` because the stream's reader ran 1024 notifications
    ahead of its relay. `umb ai` now reads through `client.NewUnboundedStream`, which queues
    without bound rather than overflow, so its reader never stops reading the socket
    (`TestAnUnboundedStreamKeepsEveryNotification_REQ_CLI_001`).
- **REQ:** REQ-AGT-018, REQ-API-005, REQ-API-004, REQ-CLI-001
- **Files:** `internal/tools/adapters/builtin/fetch.go`, its test, the macOS flake's test file,
  `specs/api/umbral-daemon-api-v1.md`; for the `umb ai` item `internal/client/stream.go`, its test
  and `cmd/umb/ai.go`. Written as `internal/tools/adapters/builtin/fetch.go` and `fetch_test.go`,
  `internal/api/blocks.go` and `blocks_fit_test.go`, the API and Tech specs, and comments citing
  §5.42 in `cmd/umb/skill.go`, `skill_test.go`, `internal/api/skills.go`, `skills_wire_test.go`
  and `internal/tui/adapters/daemon/daemon.go`
- **Depends on:** —
- **Done:** a test that follows exactly five redirects and refuses the sixth, seen red first; the
  flake's cause found and fixed, with the test green over repeated runs on macOS; one §5.37, with
  every reference to the renumbered section updated and `task schema` green;
  `TestUmbAiStreamsALongAnswer_REQ_CLI_001` green over repeated runs at `-cpu 1,2,4`.
- **Result** (2026-10-24):
  - **`fetch_url`:** `CheckRedirect` now refuses at `len(via) > 5`.
    `TestFetchUrlFollowsFiveRedirects_REQ_AGT_018` was red first, refusing the fifth redirect, and
    it reddens again when a sixth is allowed. The rules fetcher already counted right.
  - **The macOS timeout:** the failing subtest was `block.get plain … (shift 1)`. The test client
    gives a reply 5 s, and the reply was not ready in time. The likely cause, measured on Linux and
    not on macOS, was `plainPrefix`, which cut
    a transcript by bisection over `json.Marshal`. That is about twenty encodings of a megabyte
    per response, 1.2 s per subtest under `-race` on an idle Linux machine.
    - **The fix:** one pass adds up each rune's escaped width, and the encoder confirms the cut
      twice, falling back to the bisection if they ever disagree. This brings the subtest to
      0.5 s.
    - **Tests:** `TestAPlainCutMatchesTheEncoder_REQ_API_005` checks every character JSON escapes
      at every room. `TestAPlainCutEncodesAFewTimes_REQ_API_005` was red at 20 encodings.
    - **Mutations:** a wrong width for `<`, and dropping the encoder's check, each redden a test.
    - **macOS:** the `macos-latest` race job was green on four attempts of PR #49's CI run
      40115764015 (jobs 120936592057, 120939053485, 120940287137, 120942499138).
  - **API §5.37:** `skill.*` is now §5.42, after `worktree.*`, in API 1.51. §4 `Skill`, §6
    `skill.changed`, Tech §9.4 and the code comments point there, and `task schema` is green. No
    other section moved.

### [x] 2026-10-23 T-HRD-04 · A client that stops reading holds up no other
- **What** (delta `2026-10-slow-client-queue`, approved by the Tech Lead on 2026-10-23):
  - `Server.broadcast` queues each control notification in the connection's own outbox, written
    by that connection's goroutine, instead of writing every socket on the dispatcher;
  - past 8 MiB unwritten the connection is closed, never trimmed, and the client reconnects with
    a snapshot;
  - a connection is sent broadcasts once its handshake has succeeded, read through an atomic.
- **REQ:** REQ-API-006
- **Files:** `internal/api/outbox.go`, `internal/api/slowclient_test.go`, `internal/api/conn.go`,
  `internal/api/notify.go`, `internal/api/system.go`, `specs/prd/umbral-mvp.md`,
  `specs/api/umbral-daemon-api-v1.md`
- **Depends on:** —
- **Done:** `TestASlowClientHoldsUpNoOtherClient_REQ_API_006` red before the change and green
  after, over 20 runs at `-cpu 1,2,4`; removing the close on overflow reddens it; `task ci` green.

### [x] 2026-11-19 T-HRD-13 · Tests that fail on a CI runner and pass on a rerun
- **What:** eight tests failed on the runners on 2026-11-18, on code that did not touch them,
  and a cause is suspected for two of them only (`REQ_AUT_004`, `REQ_RMT_001`). Each is reproduced before it is changed, and a fix
  that only raises a timeout or adds a retry is not one.
  - `TestAnACPAgentCrashEndsTheTurn_REQ_ACP_006` (`ubuntu-latest`, run 44210237570): after the
    agent's crash the next prompt answers `acp: the agent failed: its process exited` instead
    of finding the agent relaunched (`host_test.go:218`). Second sighting; the first was on
    T-F2-60's pull request.
  - `TestTheUsersGlobalAgentConfigIsNotRead_REQ_ACP_009` (`macos-latest`, the same run): the
    fake agent's process exits with status 2 (`host_test.go:579`). Also a second sighting.
  - `TestAProgramsUnenteredInputNeverJoinsTheNextLine_REQ_FTU_003` (`macos-latest`, the same
    run): `send_keys` is refused with "the terminal changed since the call was decided"
    (`interact_test.go:409`). Second sighting; the first was on T-F2-42's pull request.
  - `TestATimeoutCarriesTheLastState_REQ_AUT_004` (Windows, run 44213787204): a one-second wait
    was measured at 999.724 ms and the test asks for at least a second
    (`waits_test.go:264`). The first sighting. Whether the wait may end early or only the
    test's two clocks disagree is the question to answer first.
  - `TestAnAddedHostIsLinkedThroughItsForwardedSocket_REQ_RMT_001` (`ubuntu-latest`, on
    T-PKG-08's pull request, which changes packaging only): `Add` returned the host already
    `connected` and the test asks for `connecting` (`manager_test.go:166`). The first sighting.
    The fake tunnel answers at once, so the link can finish before `Add` reads the state;
    whether `Add` may answer `connected` is the question.
  - `TestADroppedRemoteLinkComesBackAndItsPanesResume_REQ_RMT_002` (`ubuntu-latest`, the rerun
    of the same job): "no nas disconnected" after 121 s (`remote_test.go:381`). Seen before on
    T-F2-60's pull request.
  - `TestACancelKillsTheACPTerminalsFirst_REQ_ACP_008` and
    `TestATerminalStartedDuringACancelIsKilled_REQ_ACP_008` (`macos-latest`, run 44408940798, on
    this task's own pull request, which changes this file only): the fake agent's process
    exits with status 2 (`host_test.go:896`, `:957`), as in `REQ_ACP_009` above. One cause
    for the three is the first thing to look for.
- **REQ:** REQ-ACP-006, REQ-ACP-008, REQ-ACP-009, REQ-FTU-003, REQ-AUT-004, REQ-RMT-001,
  REQ-RMT-002; Art. 2 (a test that fails without
  a defect hides the run that fails with one)
- **Files:** `internal/acp/adapters/sdk/**`, `internal/sessions/integration/interact_test.go`
  and what it drives, `internal/waits/**`, `internal/remote/**`, `cmd/umbrald/remote_test.go`
- **Depends on:** —
- **Done:** each failure reproduced, on the runner's OS or by narrowing the schedule locally;
  its cause named in the execution log; the test green over 50 runs at `-cpu 1,2,4` on Linux
  and in a green run of the pull request on each runner, macOS and Windows included (delta
  `2026-11-run-command-prompt`, decision 6; the line asked for the 50 runs on the OS that
  failed); and for each, whether the defect was in the product or in the test.

### [x] 2026-11-19 T-HRD-14 · Spike: OpenCode and a `full-auto` shell under Landlock
- **What:** measure what the profile of delta `2026-11-agent-sandbox` decision 5 breaks, on
  Ubuntu 26.04: the agent's start, `go build`, `npm install`, a `git commit` in the worktree,
  and the user's shell with bash, zsh and fish under oh-my-zsh and starship. No product code.
- **REQ:** Art. 5 (`full-auto` "SHALL only run inside a sandbox or a disposable worktree")
- **Files:** `docs/spikes/2026-11-landlock.md`
- **Depends on:** —
- **Done:** the spike's report says what each profile entry broke and what it took to run,
  and gives the measurements that fix the profile's write list (delta
  `2026-11-open-questions`, S3) and size the model relay of T-HRD-20 (S1).

### [x] 2026-11-19 T-HRD-15 · The `sandbox` port and the Linux adapter; hosted agents confined
- **What:** the delta's decisions 1, 2, 5 and 7: a `sandbox` port wired in `cmd/umbrald`, a
  Landlock adapter applied by a re-exec helper, every hosted ACP agent confined, and a
  degraded mode reported in `system.status` where Landlock is unavailable. It starts with a
  delta of its own, approved before any code: the `SBX` requirements, the amendments to
  REQ-ACP-007 and REQ-ACP-009, `system.status`'s degraded mode and `[sandbox] write`.
- **REQ:** REQ-SBX-001, REQ-SBX-002, REQ-SBX-003, REQ-SBX-004, REQ-SBX-005 (written by this task's delta `2026-11-sandbox-linux`); Art. 5, Art. 3 (the module's `.go-arch-lint.yml` rules before its code)
- **Files:** a new `internal/sandbox/**`, `.go-arch-lint.yml`, `internal/acp/**`,
  `internal/api/**`, `internal/config/**`, `cmd/umbrald/**`, `specs/prd/umbral-f2.md`,
  `specs/api/umbral-daemon-api-v1.md`, `specs/technical/umbral-architecture.md`
- **Depends on:** T-HRD-14. Delta `2026-11-open-questions` answers the questions: files
  only, the network left open and disclosed (S1); the write list fixed from the spike (S3);
  `[sandbox] mode = "off"` as a disclosed opt-out (S4). The profile leaves the libffi cache
  directory of T-HRD-18 out of every write list.
- **Done:** a hosted agent that writes outside its profile, or reads another thread's
  worktree or Umbral's data directory, is refused by the kernel, with a test per rule that
  reddens when the rule is removed; without Landlock the daemon says so and the thread's
  disclosure says the agent is unconfined.

### [x] 2026-11-19 T-HRD-16 · The macOS sandbox adapter
- **What:** the delta's decision 3: `sandbox-exec` with a generated profile behind the same
  port.
- **REQ:** Art. 5; the `SBX` requirements T-HRD-15 writes
- **Files:** `internal/sandbox/**`
- **Depends on:** T-HRD-15
- **Done:** T-HRD-15's tests pass on `macos-latest` through this adapter.

### [x] 2026-11-19 T-HRD-17 · `full-auto` shells confined; the disclosures
- **What:** decision 6 of delta `2026-11-agent-sandbox`: an Umbral thread's own shell is
  confined while the thread is in `full-auto`, and the disclosures say which threads are
  confined. REQ-ORC-004 stands as written; the task's own delta, `2026-11-full-auto-sandbox`,
  adds REQ-SBX-006 beside it. The `egress_visibility = confined` value of that delta's
  decision 8 and its migration are T-HRD-20's (this task's delta, decision 9): no thread has
  a network profile before the relay.
- **REQ:** REQ-SBX-006 (written by this task's delta `2026-11-full-auto-sandbox`); Art. 5, Art. 4; REQ-ORC-004
- **Files:** `internal/sessions/**`, `internal/agents/**`, `internal/tools/**`,
  `internal/sandbox/**`, `internal/api/**`, `internal/tui/**`, `cmd/umbrald/**`,
  `cmd/umbral-desktop/frontend/app.js`, `docs/user/full-auto.md`, `specs/prd/umbral-f2.md`,
  `specs/api/umbral-daemon-api-v1.md`, `specs/technical/umbral-architecture.md`
- **Depends on:** T-HRD-15. Delta `2026-11-open-questions`: `full-auto` without a sandbox is
  allowed, degraded and disclosed (S2), and the opt-out covers `full-auto` shells too (S4).
- **Done:** a `full-auto` command that writes outside its worktree is refused by the kernel
  and not by the policy's reading of the line; a thread in `ask`, `normal` or `auto-edit` is
  not confined.

### [x] 2026-11-19 T-HRD-18 · The daemon loads libffi from a path its user can write (macOS, Windows)
- **What:** on macOS and Windows x86_64, `github.com/jupiterrider/ffi`'s `init` writes its
  embedded libffi to the user's cache directory and loads it from there; a file already at
  that path is loaded as it is. A process of the same user that writes it runs code inside
  `umbrald` at its next start, and a `full-auto` command or a hosted agent is such a process
  (delta `2026-11-open-questions`, L2 and L3). Linux loads the system's `libffi.so.8`.
- **REQ:** Art. 5 (`full-auto` "SHALL only run inside a sandbox or a disposable worktree":
  this is a way out of the worktree that lasts past the thread)
- **Files:** `cmd/umbrald/**`, `internal/llmgw/adapters/yzma/**`, `Taskfile.yml`,
  `packaging/tar/build.sh`, `.github/workflows/*.yml`
- **Depends on:** —
- **Done:** on both systems the daemon loads a libffi whose bytes it has checked, or one from
  a path only an administrator can write; a test plants another file, a symbolic link and a
  truncated file at the cache path and the daemon loads none of them; and it never loads the
  library by its bare name, with the cache directory unwritable or `FFI_NO_EMBED=1` set.
  Whether this task gates release 0.1 is the Tech Lead's to decide.

### [x] 2026-11-19 T-HRD-19 · go-arch-lint v1.19.2's notice on `cmd/umbrald/activeai.go`
- **What:** v1.19.2 reports `cmd` handing its own `localSuggester` and `blockOutput` to
  `activeai.New`, which v1.19.1, the pinned version, does not (delta `2026-11-signed-releases`
  Q5). Read the release's notes; either move the two types into an adapters package or record
  why the notice is wrong; then move the pin.
- **REQ:** Art. 3
- **Files:** `cmd/umbrald/activeai.go`, `internal/activeai/**`, `.go-arch-lint.yml`,
  `.github/workflows/ci.yml`, `Taskfile.yml`
- **Depends on:** —
- **Done:** `task arch` and `task arch:selftest` pass on the newest go-arch-lint, pinned.

### [x] 2026-11-21 T-HRD-20 · A hosted agent's model traffic through a daemon-side relay
- **What:** option (b) of delta `2026-11-agent-sandbox` Q1: a confined agent has no network,
  and reaches its model endpoint through a relay the daemon serves, so the agent's model
  calls are recorded in `egress_log`. Its delta, `2026-11-model-relay`, was approved by the
  Tech Lead on 2026-11-20 with its five questions answered as recommended: the relay is an
  HTTP listener on a loopback port, since the sandbox refuses Unix sockets and the agent
  takes a base URL; the port rule's reach on Linux, every host, is accepted and disclosed;
  the relay records and does not redact; the provider's key stays with the daemon; a hosted
  thread whose network profile the kernel enforces reads `egress_visibility = confined`,
  computed from a new `network_profile` column rather than a rebuilt `threads` (Art. 6); and
  the task does not gate release 0.1. Three pieces, each mergeable on its own:
  - **a · the network profile (done 2026-11-20):** `Profile.Net` (ports), Landlock's port
    rules, the socket filter, the macOS rules, kernel tests for each, no caller yet;
  - **a2 · no connection from outside (done 2026-11-20):** the Tech Lead's decision of 2026-11-20 on the limit
    piece a found — a process with a network profile listens only on a loopback address
    and a port it may bind, by a supervisor that performs `listen` for it (seccomp's user
    notification), with kernel tests; before b and c;
  - **b · the relay (done 2026-11-20):** a port in `internal/acp` and an adapter in `cmd/umbrald` over
    `llmgw`'s provider configuration — the listener, the thread's token, the streaming
    forwarder, the `egress_log` row; no caller until c;
  - **c · wiring and disclosure (done 2026-11-21):** the manifest's base URL and port flag, two ports per
    thread, the profile's use, the migration, `egress_visibility`, the clients' text, Art.
    4's amendment, and the Done line against a real OpenCode.
- **REQ:** Art. 4; REQ-SBX-008 (pieces a and a2), REQ-SBX-009 (piece b); REQ-ACP-007 and REQ-ACP-009, amended
- **Files:** `internal/sandbox/**`, `internal/acp/**`, `internal/llmgw/**`, `cmd/umbrald/**`,
  `internal/store/migrations/**`, `internal/api/**`, `specs/data-model/umbral-schema.md`,
  `specs/api/umbral-daemon-api-v1.md`
- **Depends on:** T-HRD-15
- **Done:** a hosted agent whose profile allows no network completes a turn through the
  relay; its requests to a non-loopback endpoint are `egress_log` rows and those to a loopback
  model are none, as Tech Design §4 has it for Umbral's own calls.

### [x] 2026-11-20 T-HRD-21 · A hosted thread in `full-auto`: its terminals are confined
- **What:** the open question of delta `2026-11-full-auto-sandbox`. A hosted thread can be in
  `full-auto` (REQ-ORC-004 covers an ACP thread's permission requests), and a
  `terminal/create` inside its worktree then runs unasked in a session the daemon starts
  outside the agent's sandbox. The Tech Lead chose, on 2026-11-20, to confine the terminal's
  shell with the thread's profile rather than make it ask or refuse `full-auto` to a hosted
  thread (delta `2026-11-hosted-terminal-sandbox`).
- **REQ:** REQ-SBX-007 (written by this task's delta); Art. 5; REQ-ORC-004, REQ-ACP-003
- **Files:** `internal/sessions/terminal.go`, `internal/sessions/lifecycle.go`,
  `internal/sessions/ports/ports.go`, `internal/agents/external.go`,
  `internal/agents/ports/ports.go`, `cmd/umbrald/acp.go`, `cmd/umbrald/shellsandbox.go`,
  `docs/user/full-auto.md`, `specs/prd/umbral-f2.md`, `specs/technical/umbral-architecture.md`
- **Depends on:** T-HRD-17
- **Done:** what a hosted thread in `full-auto` can write through a terminal is what its
  notice says it can, proved against the kernel.

### [x] 2026-11-20 T-HRD-22 · The daemon's file writes follow a link swapped after the decision
- **What:** read by spec-guardian while reviewing T-HRD-21, not reproduced. `write_file` and
  a hosted agent's `fs/write_text_file` are performed by the daemon, which no sandbox
  confines. The policy resolves the target's links and decides; the write then opens the
  deepest existing directory of the target and checks only that its last component is a
  directory. A process confined to the worktree — a `full-auto` shell, a hosted agent or one
  of its terminals — that replaces a directory of the worktree by a link between the two
  gets a write outside the worktree, with content it chose, unasked under `full-auto` or
  `auto-edit`. `fs/read_text_file` and `read_file` have the same shape for reads. First
  reproduce it with a test that widens the window; then open the root at the write root and
  write relative to it, so a link met on the way is refused by the kernel.
- **REQ:** Art. 5; REQ-SBX-001, REQ-SBX-006, REQ-SBX-007 (what they bound, this goes around);
  REQ-ACP-004
- **Files:** `internal/tools/adapters/builtin/files.go`, `internal/agents/external.go`,
  `internal/agents/ports/ports.go`, `internal/acp/ports/ports.go`,
  `internal/acp/adapters/sdk/client.go`, `cmd/umbrald/acp.go`
- **Depends on:** —
- **Done:** a test that swaps a worktree directory for a link between the decision and the
  write goes red before the fix and green after; a write or a read whose path leaves the
  write root through a link is refused whenever the link appeared. Whether this task gates
  release 0.1 is the Tech Lead's to decide.

### [x] 2026-11-20 T-HRD-23 · The pipe listener's close can wait for ever
- **What:** found on 2026-11-20 while a Windows test hung for the suite's ten minutes.
  go-winio v0.6.2's listener hands its accept loop one close signal and waits for the loop to
  end. If the signal is taken while the loop waits for a client, and a client that connected
  and hung up at once ends that wait with `ERROR_NO_DATA`, the loop reads the error as "try
  again" and waits for the next client with the signal spent: `Close` never returns. The
  daemon closes its pipe this way when it stops (`internal/api/bind_windows.go`), and so do
  the fake daemons of `internal/client` and `cmd/umb`'s tests. First a test on the Windows
  runner that races a close against clients hanging up, red with go-winio's own listener;
  then one constructor for every pipe listener whose `Close` signals again until the loop
  has ended.
- **REQ:** Art. 2; REQ-WIN-001; REQ-TERM-003 (a daemon that is told to stop, stops)
- **Files:** `internal/config/pipelisten_windows.go`, `internal/api/bind_windows.go`,
  `internal/client/listen_windows_test.go`, `cmd/umb/listen_windows_test.go`
- **Depends on:** —
- **Done:** the test fails on the Windows runner before the fix and passes after it, and no
  pipe listener in the tree is closed through go-winio's `Close` alone where a client can
  hang up during it.

### [x] 2026-12-01 T-HRD-24 · The destructive floor knows one spelling of a flag
- **What:** lead L01 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. The built-in destructive patterns match a flag in its canonical spelling only, and the
  normaliser joins the words as written. `rm --recursiv`, `git reset --har`, `git clean --forc` and
  `terraform apply --destroy` are static words the programs accept, so nothing asks, and under
  `full-auto` the command runs unasked. First the test over those spellings; if it is red,
  canonicalise unambiguous long-option prefixes and the single or double dash before matching.
- **REQ:** Art. 5; REQ-SEC-005
- **Files:** `internal/security/domain/policy_destructive.go`,
  `internal/security/domain/destructive_spelling_test.go`
- **Depends on:** —
- **Done:** `TestDestructiveFlagSpellingsAsk_REQ_SEC_005` is written first and asserts the secure
  invariant. Red: the lead is confirmed, the fix lands in this task and the test goes green. Green:
  the lead is refuted and the task closes on the test, recorded in the execution log. The trace and
  the test plan are L01 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`. Whether this task
  gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-25 · The destructive floor parses bash, and the thread's shell may be zsh or fish
- **What:** lead L02 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. The floor always parses a line with the bash dialect, while the line is typed into the
  shell `$SHELL` names. An interactive zsh without `interactive_comments` reads `true # ; rm -rf x`
  as two commands where bash sees a comment, and fish reads `\'` inside single quotes as an escaped
  quote. First the test over both lines, and the two lines observed in a real zsh and fish with the
  destructive word replaced by a marker; if confirmed, treat what the thread's dialect may read
  differently as a word built at run time, which asks.
- **REQ:** Art. 5; REQ-SEC-005
- **Files:** `internal/security/domain/policy_destructive.go`,
  `internal/security/domain/destructive_dialect_test.go`, `shell/zsh/.zshrc`,
  `internal/sessions/integration/agent_test.go`
- **Depends on:** —
- **Done:** `TestDestructiveShellDialectAsks_REQ_SEC_005` is written first and asserts the secure
  invariant. Red: the lead is confirmed, the fix lands in this task and the test goes green. Green:
  the lead is refuted and the task closes on the test, recorded in the execution log. The trace and
  the test plan are L02 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`. Whether this task
  gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-26 · A hosted agent's approved permission covers paths the approval never showed
- **What:** lead L03 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. A `session/request_permission` of kind `edit` with several locations is decided per
  location but kept as one action; the approval shows that one path, and allowing it marks every
  location covered for the turn. A later `fs/write_text_file` to another covered path is then
  performed by the daemon with no decision, no approval and no diff. First the test on the `acpRig`
  harness with two locations, one outside the write root; if it is red, cover only what the approval
  showed, or show every location it covers.
- **REQ:** Art. 5; REQ-ACP-004
- **Files:** `internal/agents/external.go`, `internal/agents/approvals.go`,
  `internal/agents/acp_test.go`
- **Depends on:** —
- **Done:** `TestAnACPPermissionCoversOnlyWhatItShowed_REQ_ACP_004` is written first and asserts the
  secure invariant. Red: the lead is confirmed, the fix lands in this task and the test goes green.
  Green: the lead is refuted and the task closes on the test, recorded in the execution log. The
  trace and the test plan are L03 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`. Whether
  this task gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-27 · An unsigned local override can drop a built-in rule, and the agent may write it
- **What:** lead L04 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. A file in `$XDG_CONFIG_HOME/umbral/rules/` that reuses a built-in name with a pattern
  that never matches removes that destructive pattern or redaction rule, with no signature. The
  directory is ordinary content for the file tools: where a thread's write root contains it,
  `auto-edit` writes it unasked. First the test that layers such a file over the built-ins; if it is
  red, decide in a delta whether an override may only add or tighten, and make a write into Umbral's
  configuration directory ask in every mode.
- **REQ:** Art. 5; REQ-SEC-010, REQ-SEC-005
- **Files:** `internal/security/domain/ruleset.go`, `internal/security/domain/policy.go`,
  `internal/security/adapters/rules/active.go`, `cmd/umbrald/rules.go`, their tests, and delta
  `changes/_archive/2026-12-local-rules-add-only/`
- **Depends on:** —
- **Done:** `TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010` is written first and asserts the
  secure invariant. Red: the lead is confirmed, the fix lands in this task and the test goes green.
  Green: the lead is refuted and the task closes on the test, recorded in the execution log. The
  trace and the test plan are L04 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`. Whether
  this task gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-28 · The turn's git context can run a command a promisor remote names
- **What:** lead L05 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. The context adapter turns off fsmonitor, filter drivers, external diff and textconv,
  and leaves lazy fetching from a promisor remote on. Under `auto-edit` the agent may write
  `.git/config`, which the file tools do not exclude, and the next turn's `git status` or `git diff
  --stat` would then run that remote's `uploadpack` with no policy decision. First the test with a
  temporary repository, a promisor remote and an `uploadpack` that touches a marker; if it is red,
  disable lazy fetch for these calls and share one environment builder with `gitcli`.
- **REQ:** Art. 5; REQ-CTX-003; REQ-WT-003 (the worktree engine's sanitized reads, exercised through `Dirty`)
- **Files:** `internal/context/adapters/local/local.go`,
  `internal/worktrees/adapters/gitcli/gitcli.go`
- **Depends on:** —
- **Done:** `TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003` is written first and
  asserts the secure invariant. Red: the lead is confirmed, the fix lands in this task and the test
  goes green. Green: the lead is refuted and the task closes on the test, recorded in the execution
  log. The trace and the test plan are L05 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`.
  Whether this task gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-29 · A worktree snapshot can run a hook the agent wrote
- **What:** lead L06 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. `worktree.diff`, `worktree.files` and the landing snapshot run `git add -A` with the
  agent's worktree as cwd and work tree, and disable no hook. Where `core.hooksPath` is relative
  (husky, `.githooks`), git would run a `post-index-change` file the agent created in its worktree,
  before the user reviews anything. First the test beside the engine's integration tests with a
  relative hooks path and a marker; if it is red, point hooks at an empty daemon-owned directory for
  every snapshot.
- **REQ:** Art. 5; REQ-WT-003
- **Files:** `internal/worktrees/adapters/gitcli/gitcli.go`,
  `internal/worktrees/integration/hooks_unix_test.go`, `internal/worktrees/integration/hooks_test.go`
- **Depends on:** —
- **Done:** `TestASnapshotRunsNoHookFromTheWorktree_REQ_WT_003` is written first and asserts the
  secure invariant. Red: the lead is confirmed, the fix lands in this task and the test goes green.
  Green: the lead is refuted and the task closes on the test, recorded in the execution log. The
  trace and the test plan are L06 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`. Whether
  this task gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-30 · A hosted agent without a worktree may write the repository's `.git`
- **What:** lead L07 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. The agent profile grants the thread's directory whole. With a linked worktree the git
  record lies outside it; a hosted thread created without a worktree in a repository root gets
  `.git/hooks` and `.git/config` writable from inside the sandbox, against REQ-SBX-001. First the
  pure profile test, then the kernel test where the sandbox enforces; if red, exclude a git
  directory inside the work directory from the profile's writes (refused instead: Landlock has no
  exception beneath a rule, addendum C1).
- **REQ:** Art. 5; REQ-SBX-001
- **Files:** `internal/sandbox/domain/profile.go`, `internal/sandbox/domain/profile_test.go`,
  `cmd/umbrald/sandbox.go`, `cmd/umbrald/shellsandbox.go`, `cmd/umbrald/sandbox_test.go`,
  `docs/user/full-auto.md`
- **Depends on:** —
- **Done:** `TestAHostedAgentWithoutAWorktreeWritesNothingInGit_REQ_SBX_001` is written first and
  asserts the secure invariant. Red: the lead is confirmed, the fix lands in this task and the test
  goes green. Green: the lead is refuted and the task closes on the test, recorded in the execution
  log. The trace and the test plan are L07 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`.
  Whether this task gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-31 · An untrusted MCP server's tool metadata reaches the model untainted
- **What:** lead L08 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. An untrusted server's results taint the thread; its tool descriptions and input
  schemas are put in every turn's tool list and never do. The test measures that; decision 4
  of the delta, answered by the Tech Lead on 2026-12-01: only trusted servers reach the model. An
  untrusted one is validated once by the user, alerted and shown its tools' descriptions, and that
  trust is pinned to their digest.
- **REQ:** Art. 5; REQ-SEC-006
- **Files:** `internal/mcp/manager.go`, `internal/mcp/domain/server.go`, `internal/mcp/ports/ports.go`,
  `internal/mcp/adapters/serverstore/serverstore.go`, `internal/store/migrations/0012_mcp_trust_digest.sql`,
  `internal/api/mcp.go`, `cmd/umb/mcp.go`, `cmd/umb/main.go`, `cmd/umbrald/notify.go`, `cmd/umbrald/main.go`,
  `internal/plugins/adapters/pluginstore/pluginstore.go` (a comment),
  `internal/security/domain/policy_destructive.go` (delta `2026-12-mcp-trust-pin`: the fix is in the
  `mcp` module, which decides what reaches the registry, rather than in the files first named)
- **Depends on:** —
- **Done:** `TestUntrustedMcpToolMetadataTaintsTheTurn_REQ_SEC_006` is written first and asserts the
  secure invariant. Under decision 4 the tools are not offered at all, so the test is
  `TestAnUntrustedServersToolsAreHeldUntilTrusted_REQ_SEC_006` (delta `2026-12-mcp-trust-pin`). Red: the lead is confirmed, the fix lands in this task and the test goes green.
  Green: the lead is refuted and the task closes on the test, recorded in the execution log. The
  trace and the test plan are L08 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`. Whether
  this task gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-32 · A failed `fetch_url` hands the model server-chosen text untainted
- **What:** lead L09 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. Only a successful fetch is tainted. A failure is recorded as an untainted tool error
  whose text the model reads, and a client error may quote the URL of a redirect hop the remote
  server chose; the MCP sibling taints the same case. First the test with a local server that
  redirects and then drops the connection; if the error carries the server's text, taint every
  `fetch_url` result that follows a contact with the remote side.
- **REQ:** Art. 5; REQ-SEC-006
- **Files:** `internal/agents/turn.go`, `internal/tools/adapters/builtin/fetch.go`,
  `internal/tools/domain/tool.go`, `internal/tools/adapters/builtin/fetch_error_test.go`,
  `internal/agents/fetch_taint_test.go`
- **Depends on:** —
- **Done:** `TestAFailedFetchStillTaintsTheTurn_REQ_SEC_006` is written first and asserts the secure
  invariant. Red: the lead is confirmed, the fix lands in this task and the test goes green. Green:
  the lead is refuted and the task closes on the test, recorded in the execution log. The trace and
  the test plan are L09 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`. Whether this task
  gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-33 · A layout's pending command can run without Enter
- **What:** lead L10 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. A stored command is single-quoted and written raw to the PTY. A control character
  inside an argument reaches the shell's line editor: a kill-line and a carriage return would erase
  what was typed and submit a command of the layout's choosing, while the answer says nothing was
  launched. The agent's command path already refuses control characters. First the test against a
  real bash with shell integration and a marker; if it is red, apply the same refusal to a layout's
  and a restored pane's command.
- **REQ:** Art. 5; REQ-TERM-011
- **Files:** `internal/workspaces/restore.go`, `.go-arch-lint.yml`,
  `internal/workspaces/shellline_test.go`,
  `internal/workspaces/integration/pending_control_test.go`
- **Depends on:** —
- **Done:** `TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011` is written first and asserts
  the secure invariant. Red: the lead is confirmed, the fix lands in this task and the test goes
  green. Green: the lead is refuted and the task closes on the test, recorded in the execution log.
  The trace and the test plan are L10 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`.
  Whether this task gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-34 · A layout's environment reaches the shell that starts by itself
- **What:** lead L11 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. `layout.apply` starts every pane's shell at once with the environment the layout
  declares, dropping only `UMBRAL_*`. `PROMPT_COMMAND`, `ENV` or `LD_PRELOAD` would run at start,
  before any Enter. The test measures that; decision 5 of the delta, answered by the Tech
  Lead on 2026-12-01: a layout's `env` is applied only on an explicit opt-in (`--with-env`,
  `apply_env: true`), and otherwise dropped with a warning.
- **REQ:** Art. 5; REQ-TERM-011, REQ-WS-005
- **Files:** `internal/workspaces/domain/layout.go`, `internal/workspaces/service.go`,
  `internal/api/layout.go`, `cmd/umb/workspace.go`
- **Depends on:** —
- **Done:** `TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011` is written first and asserts the
  secure invariant. Red: the lead is confirmed, the fix lands in this task and the test goes green.
  Green: the lead is refuted and the task closes on the test, recorded in the execution log. The
  trace and the test plan are L11 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`. Whether
  this task gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-35 · A remote daemon's socket path reaches `ssh -L` unfiltered
- **What:** lead L12 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. The path the remote side prints is checked for a leading slash, a colon and line
  breaks, then joined into the forward. The OpenSSH client expands `%` tokens in that position, and
  probably `${VAR}` from the daemon's environment, which the ssh child inherits whole. The test
  holds that the endpoint check refuses `%`, `$`, `{` and `}`; the run against a loopback `sshd`
  with a canary variable is the Tech Lead's. If confirmed, refuse those characters and start ssh
  with a minimal environment.
- **REQ:** Art. 5; REQ-RMT-001
- **Files:** `internal/remote/domain/host.go`, `internal/remote/domain/socket_expand_test.go`,
  `internal/remote/adapters/sshtunnel/expand_test.go`
- **Depends on:** —
- **Done:** `TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001` is written first and asserts the
  secure invariant. Red: the lead is confirmed, the fix lands in this task and the test goes green.
  Green: the lead is refuted and the task closes on the test, recorded in the execution log. The
  trace and the test plan are L12 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`. Whether
  this task gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-36 · A process that outlives its thread's shell is no longer an agent peer
- **What:** lead L13 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. On Unix an exited thread shell leaves the list the agent-peer test reads, and nothing
  ends the members of its session. A background child that waits for the shell to exit and connects
  afterwards is answered as the user and may call the `userOnly` methods, with no `setsid`; the
  verifier notes the effect equals the residual the specification already records. First the unit
  test of the verdict for such an orphan; if it is red, keep an exited shell's session listed until
  its members are gone, or end them as a hosted agent's are.
- **REQ:** Art. 5; REQ-ORC-004
- **Files:** `cmd/umbrald/agentpeer.go`, `internal/sessions/service.go`,
  `internal/sessions/members_linux.go`, `internal/sessions/members_other.go`
- **Depends on:** —
- **Done:** `TestASurvivorOfAnExitedShellIsStillAnAgentPeer_REQ_ORC_004` is written first and
  asserts the secure invariant. Red: the lead is confirmed, the fix lands in this task and the test
  goes green. Green: the lead is refuted and the task closes on the test, recorded in the execution
  log. The trace and the test plan are L13 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`.
  Whether this task gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-37 · The `/tmp` runtime directory is checked again once it is made
- **What:** lead L14 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. Without `XDG_RUNTIME_DIR` on Linux the runtime directory is `/tmp/umbral-<uid>`. Its
  owner and mode are checked when the path is resolved, a missing directory passes, and the later
  `MkdirAll` accepts one another user created in between; nothing checks again. That user would own
  the parent of the socket, the token and the shell bootstrap files. The test holds the unit half;
  the two-account race is the Tech Lead's. If confirmed, create the directory exclusively or verify
  its owner and mode after creating it.
- **REQ:** Art. 5; REQ-SEC-007
- **Files:** `internal/config/paths.go`, `internal/config/private_unix.go`,
  `internal/config/private_windows.go`, `internal/config/instancelock.go`,
  `internal/api/paths.go`, `internal/api/bind_unix.go`, `internal/api/bind_windows.go`,
  `internal/client/autostart.go`, `cmd/umbrald/handoff.go`,
  `internal/api/runtime_dir_race_linux_test.go`,
  `internal/client/autostart_private_unix_test.go`
- **Depends on:** —
- **Done:** `TestARuntimeDirectorySomeoneElseMadeIsRefused_REQ_SEC_007` is written first and asserts
  the secure invariant. Red: the lead is confirmed, the fix lands in this task and the test goes
  green. Green: the lead is refuted and the task closes on the test, recorded in the execution log.
  The trace and the test plan are L14 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`.
  Whether this task gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-38 · The TUI's block list draws a command's text unsanitised
- **What:** lead L15 of the 2026-11-30 security audit (delta `2026-11-security-audit`), read, not
  reproduced. A block's command is whatever followed OSC 633;E in the PTY stream, which any
  program's output can forge, control bytes and newlines included. The block list writes it into the
  view cut by bytes, while every other untrusted string in the TUI goes through `sanitize`. A
  newline shifts the frame for certain; the rest depends on the renderer. First the test with a
  command carrying an erase sequence and a newline; if it is red, sanitise it as the other strings
  are and cut by runes.
- **REQ:** Art. 5; REQ-TUI-001
- **Files:** `internal/tui/model.go`, `internal/tui/blocklist_sanitize_test.go`, `cmd/umb/main.go`,
  `cmd/umb/block_printable_test.go`
- **Depends on:** —
- **Done:** `TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001` is written first and asserts the
  secure invariant. Red: the lead is confirmed, the fix lands in this task and the test goes green.
  Green: the lead is refuted and the task closes on the test, recorded in the execution log. The
  trace and the test plan are L15 of `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md`. Whether
  this task gates release 0.1 is the Tech Lead's to decide once it is confirmed.

### [x] 2026-12-01 T-HRD-39 · The TUI trusts an MCP server after showing its tools
- **What:** the Tech Lead's decision of 2026-12-01 on the first residual of delta
  `2026-12-mcp-trust-pin`: an MCP server may be trusted from the TUI and the desktop as well as
  from `umb mcp trust`. In the agent panel's extensions view, a server with held tools is marked
  as such (`McpServer.held`), never drawn as if its tools were offered. The user selects it and
  the panel shows what `mcp.server.tools` returns: each tool's name, description and input schema,
  every string drawn through `sanitize`/`oneLine`, and the digest. A control chord, never a
  letter (the panel's approval rule), sends `mcp.server.trust {name, digest}` with that digest;
  `CONFLICT` says the tools changed and shows them again; anything else trusts nothing.
- **REQ:** REQ-SEC-006, REQ-TUI-004, REQ-MCP-002
- **Files:** `internal/tui/mcptrust.go`, `internal/tui/agent.go`, `internal/tui/model.go`,
  `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/daemon.go` and their tests
- **Depends on:** T-HRD-31
- **Done:** `TestTheTuiTrustsTheDigestItShowed_REQ_SEC_006` and
  `TestTheExtensionsViewMarksHeldTools_REQ_TUI_004` are written first and red; a letter trusts
  nothing, a changed digest trusts nothing, and a tool's description carrying control
  characters draws none.

### [x] 2026-12-01 T-HRD-40 · The desktop lists MCP servers and trusts one after showing its tools
- **What:** the same decision for the desktop client, which had no MCP view. The trust step is
  the bridge's: `McpTools` reads `mcp.server.tools`, hands the page each tool with its control
  and format characters taken out, and records the digest. `TrustMcp` takes back the digest the
  page drew and sends `mcp.server.trust` only when it is that one, once per reading.
  `cmd/umbral-desktop` binds both. `desktop.Methods` gains `mcp.server.list` only, so the page's
  `Call` reaches neither `mcp.server.tools` nor `mcp.server.trust`. The page lists every server
  with its state and held tools, and draws a held server's tools as wrapped text with the
  "Trust these tools" button after the last one. A `CONFLICT` trusts nothing and clears the
  tools until "Show tools" reads them again.
- **REQ:** REQ-SEC-006, REQ-DSK-001
- **Files:** `internal/desktop/mcp.go`, `internal/desktop/mcp_test.go`, `internal/desktop/bridge.go`,
  `cmd/umbral-desktop/main.go`, `cmd/umbral-desktop/frontend/**`
- **Depends on:** T-HRD-31
- **Done:** `TestTheDesktopTrustsTheDigestItShowed_REQ_SEC_006` (bridge) is written first and
  red. `task desktop` builds the window, and the desktop smoke under xvfb has the window trust a
  held server against a real daemon (`scripts/fake_mcp_server.py`).

### [x] 2026-12-02 T-HRD-41 · The review warns of a hook or fsmonitor the approved diff brings
- **What:** the Tech Lead's answer to the open question T-HRD-29's review raised (delta
  `2026-11-security-audit`, "Avisarlo en la revisión, aceptarlo como está"). Landing keeps
  running, in the main copy, what the user's configuration names, as the user's `git commit`
  would (REQ-WT-004). But when the approved diff adds or changes a file under a relative
  `core.hooksPath`, or the file a relative `core.fsmonitor` names, `worktree.diff` (and
  `worktree.reject_hunks`) marks it, and the desktop's review and `umb worktree diff`/`merge`
  say that landing will run it (the TUI has no worktree diff or merge view).
- **REQ:** Art. 5; REQ-WT-003, REQ-WT-004
- **Files:** `internal/worktrees/`, `internal/api/` (the diff's wire type),
  `cmd/umbral-desktop/frontend/`, `cmd/umb/`
- **Depends on:** T-HRD-29
- **Done:** a test with a relative `core.hooksPath` and a diff adding `pre-commit` under it reads
  the warning from `worktree.diff`, and one with no relative hooks path reads none; the clients
  show it. API §5.41 and Tech §5.2/§5.3h/§9.4 say what is marked.

### [x] 2026-12-05 T-PQC-01 · Outbound TLS hybrid post-quantum key exchange (`X25519MLKEM768`)
- **What:** Add `domain.PQCTLSConfig()` (`MinVersion: tls.VersionTLS12`, `CurvePreferences` starting with `tls.X25519MLKEM768` before classical curves) and `domain.IsPostQuantumCurve(tls.CurveID) bool` in `internal/security/domain/pqc_tls.go`, and wire `PQCTLSConfig()` into outbound HTTP transports (`internal/llmgw/adapters/fantasyconv`, `internal/security/adapters/rules`, `internal/tools/adapters/builtin`, `internal/obs`) per delta `2026-12-post-quantum-crypto` (DD-023).
- **REQ:** REQ-SEC-021
- **Files:** `internal/security/domain/pqc_tls.go`, `internal/security/domain/pqc_test.go`, `internal/llmgw/adapters/fantasyconv/client.go`, `internal/security/adapters/rules/fetch.go`, `internal/tools/adapters/builtin/fetch.go`, `internal/obs/telemetry.go`
- **Depends on:** —
- **Done:** `TestPQCTLSConfigPrefersX25519MLKEM768_REQ_SEC_021` (real local TLS 1.3 handshake verifying `CurveID == tls.X25519MLKEM768` and `IsPostQuantumCurve`) written first, red then green.

### [x] 2026-12-05 T-PQC-02 · Hybrid `Ed25519 + ML-DSA-65` (FIPS 204) offline rule-bundle signatures
- **What:** Extend `internal/security/domain` and `tools/rulesign` to generate, sign, and verify hybrid `ed25519+mldsa65` keys alongside existing classical `Ed25519` keys with a strict AND-combiner (`SignBundleHybrid`, `VerifyBundle` hybrid branch, `ParseAnyPublicKey`, `rulesign keygen --pqc`, auto-detected `rulesign sign`/`verify`) per delta `2026-12-post-quantum-crypto` (DD-023).
- **REQ:** REQ-SEC-022
- **Files:** `internal/security/domain/bundle.go`, `internal/security/domain/pqc_bundle.go`, `internal/security/domain/pqc_test.go`, `tools/rulesign/main.go`, `tools/rulesign/main_test.go`, `.go-arch-lint.yml`
- **Depends on:** T-HRD-01
- **Done:** `TestHybridEd25519MLDSA65BundleSignAndVerify_REQ_SEC_022` proves round-trip sign/verify, rejects tampered classical sig, rejects tampered ML-DSA-65 sig, rejects missing `pqc_sig`, and keeps existing classical `Ed25519` bundles 100% green; `tools/rulesign` tests cover `keygen --pqc`, `sign`, and `verify`.

### [x] 2026-12-05 T-PQC-03 · Algorithm-agile post-quantum digests (`sha256:`, `sha3-256:`, `sha3-512:`)
- **What:** Add constant-time `domain.Digest(alg, data)`, `domain.VerifyDigest(expected, data)`, and `domain.BundlePQCDigest(bundle)` supporting `sha256:`, `sha3-256:`, and `sha3-512:` (NIST FIPS 202) while refusing unprefixed, malformed, or unsupported algorithms per delta `2026-12-post-quantum-crypto` (DD-023).
- **REQ:** REQ-SEC-023
- **Files:** `internal/security/domain/pqc_digest.go`, `internal/security/domain/pqc_test.go`
- **Depends on:** —
- **Done:** `TestAlgorithmAgileDigestsConstantTimeVerify_REQ_SEC_023` verifies `sha256:`, `sha3-256:`, `sha3-512:` and rejects unknown algorithms, unprefixed hashes, and mutated payloads.

### [x] 2026-12-05 T-PQC-04 · Hybrid `X25519 + ML-KEM-768` (FIPS 203) + AES-256-GCM sealed envelope
- **What:** Implement pure-Go stdlib hybrid post-quantum KEM envelope (`GenerateHybridKEMKey`, `SealHybrid`, `OpenHybrid`) combining `crypto/ecdh` X25519 and `crypto/mlkem` ML-KEM-768 via domain-separated `SHA3-256` KDF into `AES-256-GCM` with authenticated AAD binding per delta `2026-12-post-quantum-crypto` (DD-023).
- **REQ:** REQ-SEC-024
- **Files:** `internal/security/domain/pqc_envelope.go`, `internal/security/domain/pqc_test.go`
- **Depends on:** —
- **Done:** `TestHybridMLKEM768X25519EnvelopeRoundTripAndTamperRejection_REQ_SEC_024` proves round-trip seal/open and fails closed on ciphertext, ML-KEM ciphertext, X25519 ephemeral key, nonce, AAD, or wrong-key tampering.

### [x] 2026-12-05 T-HRD-42 · Protected write floor for Umbral data/runtime & `$HOME/.ssh`/`.gnupg`, live PTY CWD, and Desktop CWD/mode controls
- **What:** Widen `cmd/umbrald` `Policy.ProtectedWrites` (`REQ-SEC-025`, DD-024) to protect `$XDG_CONFIG_HOME/umbral`, `$XDG_DATA_HOME/umbral` (`umbral.db`), `$XDG_RUNTIME_DIR/umbral` (sockets/token), `$HOME/.ssh`, and `$HOME/.gnupg` in every mode; add Linux `/proc/<pid>/cwd` live PTY CWD fallback in `sessions`/`workspaces`; disambiguate built-in vs MCP tools in `system.tmpl`; add editable CWD + thread mode controls in `umbral-desktop`.
- **REQ:** REQ-SEC-025
- **Files:** `cmd/umbrald/rules.go`, `cmd/umbrald/main.go`, `cmd/umbrald/protected_writes_test.go`, `internal/security/domain/policy_config_test.go`, `internal/sessions/cwd_linux.go`, `internal/sessions/cwd_darwin.go`, `internal/sessions/cwd_other.go`, `internal/sessions/service.go`, `internal/workspaces/service.go`, `internal/context/domain/templates/system.tmpl`, `internal/desktop/extensions.go`, `cmd/umbral-desktop/fyneapp/{bridge_iface.go,threads.go,workspace.go,parity_test.go}`
- **Depends on:** T-HRD-27
- **Done:** `TestProtectedWritesCoverStateRuntimeAndHomeSecrets_REQ_SEC_025`, `TestAgentWriteCannotTargetUmbraldStateOrHomeSecrets_REQ_SEC_025`, live PTY CWD tests, and Fyne desktop CWD/mode parity tests pass with `-race`.

### [x] 2026-12-06 T-HRD-43 · Isolate confined agent processes from daemon sockets & auth token
- **What:** Exclude Umbral's runtime directory (`$XDG_RUNTIME_DIR/umbral`, sockets, and token) from sandbox readable/writable paths in `internal/sandbox/domain/profile.go` and scrub `UMBRAL_SOCKET`/`UMBRAL_TOKEN` from confined child environments (DD-025, Phase 1).
- **REQ:** REQ-SEC-026
- **Files:** `internal/sandbox/domain/profile.go`, `internal/sandbox/domain/profile_test.go`, `internal/acp/domain/env.go`, `internal/acp/domain/env_test.go`
- **Depends on:** T-HRD-30
- **Done:** `TestConfinedProcessCannotAccessDaemonSocketsOrToken_REQ_SEC_026` verifies sandbox profiles exclude runtime sockets/token and confined envs scrub `UMBRAL_SOCKET`/`UMBRAL_TOKEN`.

### [x] 2026-12-06 T-HRD-44 · Block unasked `WriteFS` targeting Git control files
- **What:** Add a Git control-file destructive floor in `internal/security/domain/policy.go` covering `.git/` internals, worktree `.git` pointer targets, and `.gitmodules` so `WriteFS` always asks with `AllowAlways = false` in every mode (DD-025, Phase 1).
- **REQ:** REQ-SEC-027
- **Files:** `internal/security/domain/policy.go`, `internal/security/domain/policy_config_test.go`
- **Depends on:** T-HRD-42
- **Done:** `TestUnaskedWriteFSBlocksGitControlFiles_REQ_SEC_027` proves `.git/config`, `.git/hooks/pre-commit`, `.git/HEAD`, and `.gitmodules` ask with `AllowAlways=false` in `auto-edit` and `full-auto`.

### [x] 2026-12-06 T-HRD-45 · Harden `git` invocations in `thread.create` and `worktree.create`
- **What:** Pass `-c core.hooksPath=/dev/null`, `-c core.fsmonitor=false`, `-c protocol.file.allow=never`, `-c credential.helper=`, and disabled clean/smudge filters on `git` calls in `internal/worktrees/adapters/gitcli` (DD-025, Phase 1).
- **REQ:** REQ-SEC-028
- **Files:** `internal/worktrees/adapters/gitcli/gitcli.go`, `internal/worktrees/adapters/gitcli/gitcli_test.go`
- **Depends on:** T-HRD-28, T-HRD-29
- **Done:** `TestWorktreeAndThreadCreateGitIgnoresRepoHooksAndFilters_REQ_SEC_028` verifies a malicious repo `.git/config` with `core.hooksPath`, `core.fsmonitor`, or smudge filter never executes commands during worktree/thread creation.

### [x] 2026-12-06 T-HRD-46 · Enforce isolation policy for hosted ACP threads without worktree
- **What:** Refuse `full-auto` on hosted ACP threads created without an isolated worktree and verify confinement disclosure (`REQ-SBX-006`) is surfaced (DD-025, Phase 1).
- **REQ:** REQ-SEC-029
- **Files:** `internal/api/threads.go`, `internal/agents/service.go`, `internal/agents/acp_isolation_test.go`
- **Depends on:** T-HRD-30
- **Done:** `TestHostedACPThreadWithoutWorktreeCannotAutoWriteUnconfined_REQ_SEC_029` proves hosted ACP threads without a worktree reject `full-auto` and stay mediated.

### [x] 2026-12-06 T-HRD-47 · Tighten peer-kind allowlist and pane binding on state/notification RPCs
- **What:** Bind `agent-terminal` peers calling `pane.report_state`, `pane.release_state`, `pane.report_metadata`, `notification.show`, and `agent.explain` strictly to their own owning pane/session and sanitize reported strings (DD-025, Phase 2).
- **REQ:** REQ-SEC-030
- **Files:** `internal/api/integrations.go`, `internal/api/peer_scope_test.go`
- **Depends on:** T-HRD-05
- **Done:** `TestPeerCannotSpoofForeignPaneStateOrNotification_REQ_SEC_030` rejects foreign pane spoofing from `agent-terminal` peers with `PERMISSION_DENIED`.

### [x] 2026-12-06 T-HRD-48 · Validate & taint `thread.send` attachments from `agent-terminal` peers
- **What:** Enforce count/size bounds, refuse daemon state/config or out-of-workspace file refs, and mark turns tainted for `thread.send` attachments sent by `agent-terminal` peers (DD-025, Phase 2).
- **REQ:** REQ-SEC-031
- **Files:** `internal/api/threads.go`, `internal/api/peer_scope_test.go`
- **Depends on:** T-HRD-47
- **Done:** `TestAgentTerminalThreadSendAttachmentsBoundedAndTainted_REQ_SEC_031` verifies rejection of forbidden attachment refs and bounds enforcement.

### [x] 2026-12-06 T-HRD-49 · Validate `env` and `cwd` across session, workspace, and plugin RPCs
- **What:** Reject NUL bytes, malformed env keys, and dangerous loader/shell-injection env vars (`LD_PRELOAD`, `LD_LIBRARY_PATH`, `DYLD_*`, `BASH_ENV`, `ENV`, `ZDOTDIR`, `NODE_OPTIONS`, `PYTHONPATH`, `IFS`) in `pane.split`, `tab.create`, `workspace.create`, `session.create`, and `plugin.run` (DD-025, Phase 2).
- **REQ:** REQ-SEC-032
- **Files:** `internal/security/domain/envcheck.go`, `internal/api/workspaces.go`, `internal/api/sessions.go`, `internal/api/plugins.go`, `internal/security/domain/envcheck_test.go`
- **Depends on:** T-HRD-34
- **Done:** `TestSessionAndPluginEnvCWDRejectInjectionVars_REQ_SEC_032` proves all dangerous env vars and NUL-byte `cwd` inputs are rejected with `VALIDATION_ERROR`.

### [x] 2026-12-06 T-HRD-50 · Canonicalize & sanitize MCP tool arguments for policy & approval UI
- **What:** Produce deterministic, ANSI/control/bidi-stripped, length-bounded canonical summaries for MCP tool call arguments used in `security.Decide()` and approvals (DD-025, Phase 2).
- **REQ:** REQ-SEC-033
- **Files:** `internal/mcp/sanitize.go`, `internal/mcp/sanitize_test.go`
- **Depends on:** T-HRD-31
- **Done:** `TestMCPToolArgsCanonicalizedAndSanitizedForApproval_REQ_SEC_033` verifies ANSI/bidi stripping, key-sorted deterministic output, and length bounds.

### [x] 2026-12-06 T-HRD-51 · Delimit & sanitize block metadata and `run_command` outputs in agent context
- **What:** Strip control/bidi spoof sequences and wrap block metadata (`command`, `cwd`, `exit_code`) and `run_command` outputs in explicit non-instruction delimiters when rendering agent context (DD-025, Phase 2).
- **REQ:** REQ-SEC-034
- **Files:** `internal/context/domain/context.go`, `internal/context/domain/context_test.go`
- **Depends on:** —
- **Done:** `TestBlockMetadataAndRunCommandOutputTaintedInContext_REQ_SEC_034` verifies control/bidi stripping and delimiter wrapping for block and command outputs.

### [x] 2026-12-06 T-HRD-52 · Sanitize ANSI & bidi sequences in `umb` CLI terminal output
- **What:** Sanitize non-`--json` human-readable output of `umb` across blocks, threads, workspaces, waits, and policy commands by stripping ANSI/CSI/OSC escapes, C0/C1 controls, and bidi override runes (DD-025, Phase 2).
- **REQ:** REQ-SEC-035
- **Files:** `internal/cli/sanitize.go`, `internal/cli/sanitize_test.go`
- **Depends on:** T-HRD-38
- **Done:** `TestUmbCLISanitizesTerminalOutputEscapesAndBidi_REQ_SEC_035` verifies forged ANSI/OSC/bidi payloads are neutralized in CLI output.

### [x] 2026-12-06 T-HRD-53 · Harden Windows named-pipe IPC, peer-SID check, handoff & ConPTY
- **What:** Audit and enforce owner-only SDDL (`FILE_FLAG_FIRST_PIPE_INSTANCE`), peer-SID verification helper, and non-inheritable ConPTY handles on Windows IPC paths (DD-025, Phase 3).
- **REQ:** REQ-SEC-036
- **Files:** `internal/ipc/pipe_sddl.go`, `internal/ipc/pipe_sddl_test.go`, `internal/ipc/listen_windows.go`
- **Depends on:** T-F2-50
- **Done:** `TestWindowsPipeSDDLAndOwnerSIDEnforcement_REQ_SEC_036` verifies SDDL generation/validation and cross-compiles cleanly with `GOOS=windows`.

### [x] 2026-12-06 T-HRD-54 · Strict permission, size & symlink checks and atomic rollback on `config.reload`
- **What:** Enforce bounded file sizes, reject symlinks escaping the config root, reject group/world-writable config files on Unix (`mode & 0o022 != 0`), and keep last known-good config on reload error (DD-025, Phase 3).
- **REQ:** REQ-SEC-037
- **Files:** `internal/config/guard.go`, `internal/config/settings.go`, `internal/config/models.go`, `internal/config/guard_test.go`
- **Depends on:** T-PRV-01
- **Done:** `TestConfigReloadEnforcesSizePermissionsAndAtomicRollback_REQ_SEC_037` verifies symlink escape rejection, `0o666` permission rejection on Unix, oversized file rejection, and rollback.

### [x] 2026-12-06 T-HRD-55 · Harden OpenRouter provider adapter & model catalog persistence
- **What:** Enforce HTTPS + `PQCTLSConfig()`, strip `Authorization` on cross-origin HTTP redirects, bound catalog payload size, sanitize model metadata, and persist catalog caches atomically with `0o600` permissions (DD-025, Phase 3).
- **REQ:** REQ-SEC-038
- **Files:** `internal/llmgw/adapters/openrouter/openrouter.go`, `internal/llmgw/adapters/openrouter/openrouter_test.go`
- **Depends on:** T-PQC-01
- **Done:** `TestOpenRouterAdapterRedirectSafetyAndAtomicCatalogCache_REQ_SEC_038` verifies redirect auth stripping, HTTPS enforcement, size bounds, and `0o600` atomic cache writes; updates `docs/security/audit-2026-11-30/coverage-ledger.json` and `PENDING.md`.

### [x] 2026-12-06 T-UX-01 · Daemon `usage.summary` RPC and `umb usage` CLI
- **What:** Aggregate SQLite `usage` rows by `provider` and `(provider, model_id)` over `today`/`7d`/`30d`/`all` (`internal/store/usage.go`), expose `usage.summary` in `internal/api/usage.go` + `cmd/umbrald`, and add `umb usage [--period ...] [--json]` in `cmd/umb/usage.go` (DD-026).
- **REQ:** REQ-OBS-006
- **Files:** `internal/store/usage.go`, `internal/store/usage_test.go`, `internal/api/usage.go`, `internal/api/usage_wire_test.go`, `cmd/umb/usage.go`, `cmd/umb/usage_test.go`, `cmd/umbrald/main.go`
- **Depends on:** —
- **Done:** `TestUsageSummaryAggregatesByProviderAndModel_REQ_OBS_006` passes with `-race`, `task schema` validates `usage.summary` against API Spec §5.53, and `umb usage` renders clean tabular and `--json` output.

### [x] 2026-12-06 T-UX-02 · Token Usage & Cost UI in `umbral-tui` (`alt+u`) and `umbral-desktop` (`Usage` tab)
- **What:** Wire `UsageSummary` into `internal/desktop/extensions.go` and `internal/tui/adapters/daemon/daemon.go`; add the `alt+u` usage overlay in `internal/tui/` and the `Usage` tab with period selector (`today`/`7d`/`30d`/`all`) in `cmd/umbral-desktop/fyneapp/usage.go` (DD-026).
- **REQ:** REQ-OBS-006
- **Files:** `internal/desktop/extensions.go`, `internal/tui/usage.go`, `internal/tui/usage_test.go`, `cmd/umbral-desktop/fyneapp/usage.go`, `cmd/umbral-desktop/fyneapp/ux_test.go`
- **Depends on:** T-UX-01
- **Done:** `TestTUIAndDesktopUsageViewsRenderProviderBreakdown_REQ_OBS_006` verifies period switching and per-provider/per-model token and cost display in both TUI and headless Fyne Desktop tests.

### [x] 2026-12-06 T-UX-03 · Themes & Custom Accent Colors in `umbral-desktop`
- **What:** Extend `UmbralTheme` (`cmd/umbral-desktop/fyneapp/theme.go`) with 6 presets (`Umbral Dark`, `Umbral Light`, `High Contrast`, `Nord`, `Solarized Dark`, `Dracula`) plus optional custom hex accent color, persisted under `[desktop]` in `config.toml` via `internal/config/desktop.go` with instant live apply (DD-026).
- **REQ:** REQ-DSK-006
- **Files:** `internal/config/desktop.go`, `internal/config/desktop_test.go`, `cmd/umbral-desktop/fyneapp/theme.go`, `cmd/umbral-desktop/fyneapp/ux_test.go`
- **Depends on:** —
- **Done:** `TestDesktopThemePresetsAndCustomAccentPersist_REQ_DSK_006` proves all 6 presets + custom accent hex apply live and round-trip cleanly in `config.toml`.

### [x] 2026-12-06 T-UX-04 · Multi-language UI (i18n `en`/`es`) & `Settings` tab in `umbral-desktop`
- **What:** Add embedded `en`/`es` translation catalog (`cmd/umbral-desktop/fyneapp/i18n.go`) and a `Settings` tab (`settings.go`) exposing Theme preset, Custom Accent hex, and Language selector with instant live UI refresh and persistence in `config.toml` (`[desktop]`) (DD-026).
- **REQ:** REQ-DSK-007
- **Files:** `cmd/umbral-desktop/fyneapp/i18n.go`, `cmd/umbral-desktop/fyneapp/settings.go`, `cmd/umbral-desktop/fyneapp/app.go`, `cmd/umbral-desktop/fyneapp/ux_test.go`
- **Depends on:** T-UX-03
- **Done:** `TestDesktopLanguageSwitchingUpdatesUIAndPersists_REQ_DSK_007` verifies switching `en` ↔ `es` updates visible UI labels live and persists to `config.toml`.

### [x] 2026-12-06 T-UX-05 · Collapsible Left Workspace Sidebar in `umbral-desktop`
- **What:** Add a top-bar collapse/expand toggle button (`«` / `»`) and `Ctrl+B` shortcut in `cmd/umbral-desktop/fyneapp/app.go` that hides or expands the left workspace/tab sidebar so the terminal and agent panes take the full window width, persisting `sidebar_collapsed` in `config.toml` (DD-026).
- **REQ:** REQ-DSK-008
- **Files:** `cmd/umbral-desktop/fyneapp/app.go`, `cmd/umbral-desktop/fyneapp/ux_test.go`
- **Depends on:** T-UX-03
- **Done:** `TestDesktopLeftSidebarCollapseToggleAndPersistence_REQ_DSK_008` verifies collapsing hides the left rail, expanding restores it with the same button, and the state persists across reload.

### [x] 2026-12-06 T-CFG-01 · Local-only pure-Go Git config versioning (`go-git/v5`) & zero-secret gate
- **What:** Add `github.com/go-git/go-git/v5` (`>= v5.19.2`) behind hexagonal module `internal/configver/{domain,ports,adapters/gogit}` with `.go-arch-lint.yml` rules. Strictly local repository inside `$XDG_CONFIG_HOME/umbral` (zero remotes, zero network/push), allowlisting only `config.toml`, `models.toml`, `rules/*.toml`, `agents/*.toml`, `.gitignore`, and rejecting any file where Umbral's active redactor detects secrets. Wire auto-snapshots on startup, `config.reload`, and `limits.set` (DD-027).
- **REQ:** REQ-CFG-001
- **Files:** `internal/configver/domain/`, `internal/configver/ports/`, `internal/configver/adapters/gogit/`, `internal/configver/service.go`, `cmd/umbrald/main.go`, `.go-arch-lint.yml`
- **Depends on:** —
- **Done:** `TestConfigVersioningLocalOnlyAllowlistAndZeroSecrets_REQ_CFG_001` proves local commits, history, diff, rollback, zero remotes, non-allowlisted file exclusion, and secret refusal.

### [x] 2026-12-06 T-CFG-02 · `config.history|diff|snapshot|rollback` RPC, `umb config` CLI, and Desktop history UI
- **What:** Expose `config.history`, `config.diff`, `config.snapshot`, and `userOnly` `config.rollback` in `internal/api/config.go` (`task schema` green, `agentRefused` updated), add `umb config log|diff|snapshot|rollback` in `cmd/umb/config.go`, and add local config history/snapshot/rollback controls to Desktop `Settings` via `internal/desktop/` (DD-027).
- **REQ:** REQ-CFG-002
- **Files:** `internal/api/config.go`, `internal/api/config_wire_test.go`, `internal/api/agentpeer_wire_test.go`, `cmd/umb/config.go`, `cmd/umb/config_test.go`, `internal/desktop/extensions.go`, `cmd/umbral-desktop/fyneapp/settings.go`
- **Depends on:** T-CFG-01
- **Done:** `TestConfigVersioningRPCAndUserOnlyRollback_REQ_CFG_002` verifies all 4 RPCs, `PERMISSION_DENIED` on `config.rollback` from agent terminals, `umb config`, and `task schema`.

### [x] 2026-12-06 T-CFG-03 · Agent built-in `config_history`, `config_diff`, and `config_propose_change` tools
- **What:** Register read-only `config_history` and `config_diff` (`RiskReadFS`) and mediated `config_propose_change` (`RiskWriteFS`, routed through `security.Decide()` with `AllowAlways=false` under `UmbralConfig`, validating TOML and recording pre/post local Git snapshots) in `internal/tools/adapters/builtin/` (DD-027).
- **REQ:** REQ-CFG-003
- **Files:** `internal/tools/ports/ports.go`, `internal/tools/adapters/builtin/configver.go`, `internal/tools/adapters/builtin/configver_test.go`, `cmd/umbrald/main.go`
- **Depends on:** T-CFG-01
- **Done:** `TestAgentConfigToolsInspectAndProposeWithSnapshots_REQ_CFG_003` proves read-only history/diff, mandatory approval (`AllowAlways=false`), TOML validation refusal, and pre/post local snapshots.

### [x] 2026-12-06 T-SBX-01 · On-demand sandbox mode (`auto|on|off`), taint escalation, and `sandbox_run` tool
- **What:** Support `[sandbox] mode = "auto"|"enforce"|"off"` and per-call `sandbox: "auto"|"on"|"off"` on `run_command`; automatically escalate tainted turns (`REQ-SEC-006`) to kernel confinement when policy allows; register ephemeral `sandbox_run` built-in tool (`isolation: "kernel"|"vm"`) with fail-closed enforcement (DD-027).
- **REQ:** REQ-SBX-010, REQ-SBX-011
- **Files:** `internal/config/acp.go`, `internal/sessions/domain/`, `internal/tools/domain/`, `internal/tools/adapters/builtin/runcommand.go`, `internal/tools/adapters/builtin/sandboxrun.go`, `internal/tools/adapters/builtin/sandboxrun_test.go`
- **Depends on:** —
- **Done:** `TestOnDemandSandboxAndTaintEscalation_REQ_SBX_010` and `TestTaintedTurnEscalatesRunCommandToSandbox_REQ_SBX_011` verify fail-closed on-demand execution, ephemeral isolation, and taint escalation.

### [x] 2026-12-06 T-SBX-02 · Windows process-isolation sandbox adapter (`winjob`)
- **What:** Implement `internal/sandbox/adapters/winjob` providing Job Object process/memory limits and non-inheritable/restricted child execution on Windows with honest `system.status` disclosure and cross-OS build verification (DD-027).
- **REQ:** REQ-SBX-012
- **Files:** `internal/sandbox/adapters/winjob/`, `cmd/umbrald/sandbox_windows.go`
- **Depends on:** —
- **Done:** `TestWindowsSandboxAdapterStatusAndLimits_REQ_SBX_012` passes and `GOOS=windows go build ./internal/sandbox/...` succeeds cleanly.

### [x] 2026-12-06 T-SBX-03 · Cross-OS QEMU MicroVM sandbox adapter (Linux KVM, macOS HVF, Windows WHPX)
- **What:** Implement pure-Go `internal/sandbox/adapters/qemu` configurable via `[sandbox.qemu]` (`binary`, `kernel`, `initrd`, `memory_mb`, `cpus`, `accel = "auto"|"kvm"|"hvf"|"whpx"|"tcg"`), enforcing `-net none`, `-nodefaults`, scoped `virtio-9p` workdir only (refusing protected daemon directories and host `$HOME`), and wiring `isolation = "vm"` in `sandbox_run` with fail-closed behavior when unavailable (DD-027).
- **REQ:** REQ-SBX-013
- **Files:** `internal/config/acp.go`, `internal/sandbox/adapters/qemu/`, `internal/tools/adapters/builtin/sandboxrun.go`, `cmd/umbrald/main.go`
- **Depends on:** T-SBX-01
- **Done:** `TestQEMUMicroVMSandboxArgsIsolationAndFailClosed_REQ_SBX_013` verifies Linux/macOS/Windows accel selection, `-net none`, protected-path rejection, fail-closed missing binary/image handling, and live KVM probe when available.

### [x] 2026-12-06 T-MW-01 · Multi-root workspace context migration `0017` and SQLite store CRUD
- **What:** Add forward-only SQLite migration `0017_workspace_context.sql` (`workspace_context` with `folder|file|image` and 1-by-1 `write_approved` defaulting to `0`) and store methods in `internal/store/workspace_context.go` (DD-028).
- **REQ:** REQ-WS-009
- **Files:** `internal/store/migrations/0017_workspace_context.sql`, `internal/store/workspace_context.go`, `internal/store/workspace_context_test.go`
- **Depends on:** —
- **Done:** `TestWorkspaceContextCRUDAndCascade_REQ_WS_009` passes with `-race`, verifying CRUD, default `write_approved=false`, explicit 1-by-1 approval toggle, uniqueness, and `ON DELETE CASCADE`; `task specs` validates migration 0017 DDL.

### [x] 2026-12-06 T-MW-02 · `workspace.context.*` JSON-RPC (§5.55), protected-path refusal, and `umb workspace context` CLI
- **What:** Expose `workspace.context.list|add|remove|clear|set_write_approved` (`userOnly` writes) and `workspace.context_changed` notification in `internal/api/workspace_context.go`, enforcing `REQ-SEC-025` protected-path refusal and non-existent path rejection, plus `umb workspace context ls|add|rm|clear|approve` CLI (DD-028).
- **REQ:** REQ-WS-009, REQ-WS-010
- **Files:** `internal/api/workspace_context.go`, `internal/api/workspace_context_wire_test.go`, `internal/api/agentpeer_wire_test.go`, `cmd/umbrald/workspace_context.go`, `cmd/umb/workspace_context.go`
- **Depends on:** T-MW-01
- **Done:** `TestWorkspaceContextRejectsProtectedAndAgentPeers_REQ_WS_010` passes with `-race` and `task schema` validates all 5 methods + notification.

### [x] 2026-12-06 T-MW-03 · Multi-root `WriteRoots` policy enforcement with 1-by-1 approval & `run_command(cwd)`
- **What:** Extend `security/domain.Action` and `tools/domain.Env` with `WriteRoots []string` populated ONLY from `write_approved = true` workspace folders (plus thread CWD/worktree); keep `ProtectedWrites` and `GitControlFile` floors inviolable; allow `run_command` to accept optional `cwd` targeting any attached root (DD-028).
- **REQ:** REQ-WS-011
- **Files:** `internal/security/domain/policy.go`, `internal/tools/domain/tool.go`, `internal/tools/adapters/builtin/runcommand.go`, `internal/agents/turn.go`
- **Depends on:** T-MW-02
- **Done:** `TestMultiRootPolicyAndRunCommandAcrossRepos_REQ_WS_011` proves approved folders allow writes in `auto-edit`, unapproved folders still ask, protected/`.git` paths always ask, and `run_command(cwd=...)` operates across multiple repos in one thread.

### [x] 2026-12-06 T-MW-04 · `<workspace_roots>` context manifest gathering (git branch + ecosystems)
- **What:** Gather bounded `<workspace_roots>` metadata (path, write-approval badge, git branch/dirty status, detected `go.mod`/`package.json`/`pyproject.toml`/`Cargo.toml`) and workspace-attached files into turn context (DD-028).
- **REQ:** REQ-CTX-006
- **Files:** `internal/context/domain/`, `internal/context/adapters/local/`, `internal/agents/turn.go`
- **Depends on:** T-MW-03
- **Done:** `TestWorkspaceRootsContextManifestGathering_REQ_CTX_006` verifies multi-repo manifest generation, git branch detection, ecosystem detection, and redaction/bounds.

### [x] 2026-12-06 T-MW-05 · Multimodal `KindImage` attachment validation & magic-byte bounds
- **What:** Add `KindImage` to `context/domain` and `api/threads.go` (`thread.send` `attachments[]`), validating magic bytes (`image/png`, `image/jpeg`, `image/webp`, `image/gif`; rejecting SVG/unsupported binaries), enforcing <= 10 MiB/image and <= 4 images/turn bounds (DD-028).
- **REQ:** REQ-CTX-007
- **Files:** `internal/context/domain/attachment.go`, `internal/context/adapters/local/local.go`, `internal/api/threads.go`
- **Depends on:** T-MW-02
- **Done:** `TestImageAttachmentValidationAndBounds_REQ_CTX_007` verifies PNG/JPEG/WebP/GIF acceptance, SVG/oversized/count-overflow rejection, and symlink safety.

### [x] 2026-12-06 T-MW-06 · Multimodal `llmgw` Vision encoding (`fantasy.FilePart` & Ollama `images[]`) + `umb ai` flags
- **What:** Add `Images []ImagePart` on `llmgw/domain.Message`, encode as `fantasy.FilePart` in `fantasyconv.go` (Anthropic, OpenAI, Google, xAI, OpenRouter) and `images[]` in `ollama`, set `Request.Vision = true`, enforce `router.offline` and `no_vision` refusal, and add `--folder`/`--file`/`--image` flags to `umb ai` (DD-028).
- **REQ:** REQ-LLM-011
- **Files:** `internal/llmgw/domain/stream.go`, `internal/llmgw/adapters/fantasyconv/fantasyconv.go`, `internal/llmgw/adapters/ollama/ollama.go`, `internal/agents/turn.go`, `cmd/umb/ai.go`
- **Depends on:** T-MW-05
- **Done:** `TestMultimodalImageEncodingAndVisionRouting_REQ_LLM_010` proves image part encoding across Fantasy + Ollama, automatic `Request.Vision = true` routing, and clear refusal on non-vision models.

### [x] 2026-12-07 T-MW-07 · `umbral-desktop` Antigravity-style `+ Add Context` composer, native pickers, 1-by-1 folder approval & chips
- **What:** Add typed `*desktop.Bridge` methods (`WorkspaceContextList|Add|Remove|Clear|SetWriteApproved` + image/file/folder attachments on `thread.send`), add `+ Add Context` menu (`Files`, `Folder`, `Images`, `@ Mentions`, `/ Actions`) with native Fyne file/folder dialogs, explicit 1-by-1 write-approval confirmation per folder, removable chips (`×`), live `workspace.context_changed` updates, and `en`/`es` i18n (DD-028).
- **REQ:** REQ-DSK-009
- **Files:** `internal/desktop/extensions.go`, `cmd/umbral-desktop/fyneapp/threads.go`, `cmd/umbral-desktop/fyneapp/app.go`, `cmd/umbral-desktop/fyneapp/i18n.go`, `cmd/umbral-desktop/fyneapp/ux_test.go`
- **Depends on:** T-MW-06
- **Done:** `TestDesktopAddContextMenuFoldersFilesImages_REQ_DSK_009` verifies attaching multiple folders (with 1-by-1 write approval), files, and images, rendering/removing chips, and sending multimodal messages.

### [x] 2026-12-07 T-MW-08 · `umbral-tui` interactive `ctrl+a` Add Context overlay & multi-root chip strip
- **What:** Wire `workspace.context.*` and multimodal attachments into `internal/tui/ports` and `internal/tui/adapters/daemon`, add interactive `ctrl+a` Add Context modal (Folders with 1-by-1 write approval toggle, Files, Images, Blocks) and visible chip strip above the composer input (DD-028).
- **REQ:** REQ-TUI-006
- **Files:** `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/daemon.go`, `internal/tui/context_picker.go`, `internal/tui/agent.go`, `internal/tui/update.go`, `internal/tui/context_picker_test.go`
- **Depends on:** T-MW-06
- **Done:** `TestTUIAddContextOverlayFoldersFilesImages_REQ_TUI_005` verifies `ctrl+a` attaching/approving multiple folders, files, and images, rendering the chip strip, and sending multimodal prompts.

### [x] 2026-12-07 T-MW-09 · Cross-OS verification & multi-repo end-to-end integration test
- **What:** Add end-to-end daemon test exercising a single thread across 3 separate repositories (with selective 1-by-1 write approval) + image attachment + cross-OS build verification (`linux`, `darwin`, `windows`) and local binary rebuild (DD-028).
- **REQ:** REQ-WS-011, REQ-LLM-011, REQ-TUI-006, REQ-DSK-009
- **Files:** `cmd/umbrald/multiroot_e2e_test.go`
- **Depends on:** T-MW-07, T-MW-08
- **Done:** `TestMultiRepoWorkspaceEndToEnd_REQ_WS_011` passes with `-race`, all 17 CI checks pass, and local binaries are rebuilt cleanly.

### [x] 2026-12-07 T-ABT-01 · Canonical `internal/appinfo` metadata, `internal/desktop/about.go` façade, and `umb about` CLI
- **What:** Create stdlib-only leaf `internal/appinfo` (version/commit resolution, copyright, `Apache-2.0` license, developer, contact, repo/issues URLs, text & JSON formatting), register it in `.go-arch-lint.yml`, expose façade `internal/desktop/about.go`, add `umb about [--json]` without breaking `umb version`, and align Flatpak metainfo `<project_license>` to `Apache-2.0` (DD-029).
- **REQ:** REQ-CLI-011
- **Files:** `internal/appinfo/appinfo.go`, `internal/appinfo/appinfo_test.go`, `internal/desktop/about.go`, `.go-arch-lint.yml`, `cmd/umb/about.go`, `cmd/umb/main.go`, `cmd/umb/about_test.go`, `packaging/flatpak/io.github.ecrespo.Umbral.metainfo.xml`
- **Done:** `TestUmbAboutCommand_REQ_CLI_011`, `task specs`, and `task arch` pass.

### [x] 2026-12-07 T-ABT-02 · Desktop clickable logo About dialog and TUI `alt+i` / `/about` overlay
- **What:** Make the Umbral brand logo and title in `cmd/umbral-desktop/fyneapp/status.go` clickable to open a localized (`en`/`es`) About dialog (`about.go`, `i18n.go`, `app.go`) with copy-diagnostics action, and add the `alt+i` / `/about` About overlay in `internal/tui/about.go` (DD-029).
- **REQ:** REQ-DSK-010, REQ-TUI-007
- **Files:** `cmd/umbral-desktop/fyneapp/status.go`, `cmd/umbral-desktop/fyneapp/about.go`, `cmd/umbral-desktop/fyneapp/about_test.go`, `cmd/umbral-desktop/fyneapp/app.go`, `cmd/umbral-desktop/fyneapp/i18n.go`, `cmd/umbral-desktop/main.go`, `internal/tui/about.go`, `internal/tui/about_test.go`, `internal/tui/agent.go`, `internal/tui/update.go`, `internal/tui/model.go`
- **Depends on:** T-ABT-01
- **Done:** `TestDesktopAboutDialogOnLogoClick_REQ_DSK_010` and `TestTUIAboutOverlay_REQ_TUI_007` pass with `-race`.

### [x] 2026-12-07 T-BSK-01 · Embedded `assets/skills` catalog of 5 first-party Umbral base skills
- **What:** Create leaf embed package `assets/skills` (`builtinskills` in `.go-arch-lint.yml`) containing 5 curated Agent Skills (`umbral-core-guide` + `references/`, `umbral-multiroot-workflows`, `umbral-safety-sandbox-worktrees`, `umbral-platform-extensibility`, `umbral-remote-ssh-and-recording`) and automated bundle validation tests (DD-030).
- **REQ:** REQ-SKL-010
- **Files:** `assets/skills/skills.go`, `assets/skills/umbral-core-guide/**`, `assets/skills/umbral-multiroot-workflows/SKILL.md`, `assets/skills/umbral-safety-sandbox-worktrees/SKILL.md`, `assets/skills/umbral-platform-extensibility/SKILL.md`, `assets/skills/umbral-remote-ssh-and-recording/SKILL.md`, `internal/context/adapters/skills/builtins_test.go`, `.go-arch-lint.yml`
- **Done:** `TestEmbeddedUmbralBaseSkillsValidateCleanly_REQ_SKL_010` passes with `-race`.

### [x] 2026-12-07 T-BSK-02 · Built-in skills overlay engine, SQLite toggle persistence, and `skill_load` origin tainting
- **What:** Add `Origin` (`builtin`|`user`) to `context/domain.Skill` and `api.Skill`, add `ReadBundleFS` and immutable embedded overlay in `internal/context/adapters/skills`, wire `builtinskills.FS` in `cmd/umbrald`, and add `tools/ports.SkillOriginReader` so `skill_load` sets `Tainted: false` strictly for embedded built-ins and `Tainted: true` for user skills (DD-030).
- **REQ:** REQ-SKL-008
- **Files:** `internal/context/domain/skill.go`, `internal/context/adapters/skills/bundle.go`, `internal/context/adapters/skills/skills.go`, `internal/context/adapters/skills/builtins_test.go`, `internal/tools/ports/tool.go`, `internal/tools/adapters/builtin/skill.go`, `internal/tools/adapters/builtin/skill_test.go`, `internal/api/skills.go`, `cmd/umbrald/skills.go`
- **Depends on:** T-BSK-01
- **Done:** `TestBuiltinSkillsOverlayToggleAndTaint_REQ_SKL_008` passes with `-race`.

### [x] 2026-12-07 T-BSK-03 · Offline `umb skill export-builtins` CLI and Desktop/TUI `/skill` + `[builtin]` UX
- **What:** Add `umb skill export-builtins <dir> [--force] [--json]` exporting standard `SKILL.md` bundles offline, display `[builtin]` badge in `umb skill list`, Desktop `Skills` tab (hiding `Remove` on unshadowed built-ins), and TUI `alt+e`, and support `/skill <name>` quick actions in Desktop `/ Actions` and TUI composer (DD-030).
- **REQ:** REQ-SKL-009
- **Files:** `cmd/umb/skill.go`, `cmd/umb/skill_export_test.go`, `internal/desktop/extensions.go`, `cmd/umbral-desktop/fyneapp/skills.go`, `cmd/umbral-desktop/fyneapp/context_composer.go`, `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/daemon.go`, `internal/tui/extensions.go`, `internal/tui/agent.go`, `internal/tui/skill_slash_test.go`
- **Depends on:** T-BSK-02
- **Done:** `TestUmbSkillExportBuiltinsAndSlashSkill_REQ_SKL_009` passes with `-race`.

### [x] 2026-12-07 T-BSK-04 · API spec update and full Stage 4b verification
- **What:** Document optional `origin` field on `Skill` in `specs/api/umbral-daemon-api-v1.md` §4, verify `task specs`, `task schema`, `task arch`, `go test -race`, and `golangci-lint` across root and `cmd/umbral-desktop` (DD-030).
- **REQ:** REQ-SKL-008, REQ-SKL-009, REQ-SKL-010
- **Files:** `specs/api/umbral-daemon-api-v1.md`, `specs/tasks/umbral-hardening-tasks.md`
- **Depends on:** T-BSK-03
- **Done:** All local gates and 17/17 CI checks pass green.

### [x] 2026-12-07 T-REC-01 · Recordings migration `0018`, SQLite store, and crash recovery
- **What:** Add forward-only SQLite migration `0018_recordings.sql` (`recordings` table), `PrefixRecording = "rec"` in `internal/store/ids.go`, `internal/recordings/{domain,ports,adapters/recstore}` with CRUD and startup orphan finalization (`FinalizeOrphans`), and register the module in `.go-arch-lint.yml` (DD-031).
- **REQ:** REQ-REC-001, REQ-REC-005
- **Files:** `internal/store/migrations/0018_recordings.sql`, `internal/store/ids.go`, `internal/recordings/domain/recording.go`, `internal/recordings/ports/ports.go`, `internal/recordings/adapters/recstore/recstore.go`, `internal/recordings/adapters/recstore/recstore_test.go`, `.go-arch-lint.yml`
- **Done:** `TestRecordingsStoreCRUDAndOrphanFinalization_REQ_REC_005` passes with `-race`.

### [x] 2026-12-07 T-REC-02 · Non-blocking bus recorder, asciicast v2 + agent JSONL writers, and streaming redaction
- **What:** Implement `internal/recordings/service.go` subscribing to `bus.Bus` (PTY output/resize/exit + agent delta/tool/approval/block/turn events), writing `0600` asciicast v2 `.cast` with agent markers (`"m"`) and `.agent.jsonl`, scrubbing chunks via a 512-byte sliding-window ANSI-aware redactor, defaulting `capture_input=false`, and enforcing `max_bytes_per_recording` auto-stop (DD-031).
- **REQ:** REQ-REC-001, REQ-REC-002, REQ-REC-005
- **Files:** `internal/recordings/domain/redactor.go`, `internal/recordings/domain/format.go`, `internal/recordings/service.go`, `internal/recordings/service_test.go`
- **Depends on:** T-REC-01
- **Done:** `TestRecordingCapturesTerminalAndAgentRedacted_REQ_REC_001` and `TestRecordingStreamingRedactionAndSizeCap_REQ_REC_002` pass with `-race`.

### [x] 2026-12-07 T-REC-03 · Open-format exporters (`cast`, `markdown`, `jsonl`, `.tar.gz` `bundle`)
- **What:** Implement redacted exporters for asciicast v2, chronological Markdown transcript, agent JSONL, and `.tar.gz` bundle with SHA-256 `manifest.json` (DD-031).
- **REQ:** REQ-REC-003
- **Files:** `internal/recordings/domain/export.go`, `internal/recordings/export.go`, `internal/recordings/export_test.go`
- **Depends on:** T-REC-02
- **Done:** `TestRecordingExportCastMarkdownJSONLBundle_REQ_REC_003` passes with `-race`.

### [x] 2026-12-07 T-REC-04 · `recording.*` JSON-RPC API, daemon wiring, and `umb record` CLI
- **What:** Expose `recording.start|stop|pause|resume|list|get|export|delete` (`userOnly` on mutating/export methods) and `recording.state_changed` notification in `internal/api/recordings.go`, wire into `cmd/umbrald`, and add `umb record` CLI (DD-031).
- **REQ:** REQ-REC-001, REQ-REC-002, REQ-REC-003
- **Files:** `internal/api/recordings.go`, `internal/api/server.go`, `internal/api/recordings_test.go`, `cmd/umbrald/recordings.go`, `cmd/umbrald/main.go`, `cmd/umb/record.go`, `cmd/umb/main.go`, `cmd/umb/record_test.go`
- **Depends on:** T-REC-03
- **Done:** `TestRecordingRPCUserOnlyAndCLI_REQ_REC_003`, `task specs`, `task schema`, and `task arch` pass.

### [x] 2026-12-07 T-REC-05 · Desktop live `● REC` button and Recordings manager dialog
- **What:** Add typed `*desktop.Bridge` recording methods (`RecordingStart|Stop|Pause|Resume|List|Get|Export|Delete`), top-bar live `● REC` / `■ Stop` button with elapsed timer, and localized (`en`/`es`) Recordings manager dialog in `cmd/umbral-desktop/fyneapp` (DD-031).
- **REQ:** REQ-REC-004
- **Files:** `internal/desktop/recordings.go`, `cmd/umbral-desktop/fyneapp/bridge_iface.go`, `cmd/umbral-desktop/fyneapp/recordings.go`, `cmd/umbral-desktop/fyneapp/recordings_test.go`, `cmd/umbral-desktop/fyneapp/status.go`, `cmd/umbral-desktop/fyneapp/app.go`, `cmd/umbral-desktop/fyneapp/i18n.go`
- **Depends on:** T-REC-04
- **Done:** `TestDesktopRecordingToggleAndManager_REQ_REC_004` passes with `-race`.

### [x] 2026-12-07 T-REC-06 · TUI `alt+r` / `/record` controls and live `[● REC]` indicator
- **What:** Wire `recording.*` into `internal/tui/ports` and `internal/tui/adapters/daemon`, add `alt+r` / `/record start|stop|pause|resume|status` and live `[● REC MM:SS]` header badge in `internal/tui/recording.go` (DD-031).
- **REQ:** REQ-REC-004
- **Files:** `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/daemon.go`, `internal/tui/recording.go`, `internal/tui/recording_test.go`, `internal/tui/agent.go`, `internal/tui/update.go`, `internal/tui/model.go`
- **Depends on:** T-REC-04
- **Done:** `TestTUIRecordingShortcutAndBadge_REQ_REC_004` passes with `-race`.

### [x] 2026-12-07 T-SSH-01 · SQLite migration `0019_ssh_targets.sql`, `ExecutionTarget` domain & `ssh_hosts` store
- **What:** Add `0019_ssh_targets.sql` (`ssh_hosts`, `threads.execution_target`, `sessions.execution_target`), `PrefixSSHHost = "ssh"`, `internal/ssh/domain` (`ExecutionTarget`, host/user/port/cwd validation, SHA-256 fingerprint helpers), `internal/ssh/ports`, `internal/ssh/adapters/sshstore`, and `internal/ssh/adapters/sshconfig` (read-only `~/.ssh/config` discovery) (DD-032).
- **REQ:** REQ-RMT-004, REQ-RMT-009
- **Files:** `internal/store/migrations/0019_ssh_targets.sql`, `internal/store/ids.go`, `internal/ssh/domain/*`, `internal/ssh/ports/*`, `internal/ssh/adapters/sshstore/*`, `internal/ssh/adapters/sshconfig/*`, `.go-arch-lint.yml`
- **Depends on:** T-REC-06
- **Done:** `TestSSHHostValidationStoreAndConfigDiscovery_REQ_RMT_004` and `TestExecutionTargetValueObject_REQ_RMT_009` pass with `-race`.

### [x] 2026-12-07 T-SSH-02 · Strict `known_hosts` TOFU SSH client pool & `SSHPTY` adapter
- **What:** Build `internal/ssh/adapters/sshclient` (`ssh-agent` + keyring private-key auth, strict `known_hosts` SHA-256 TOFU confirmation and MITM mismatch rejection, never `InsecureIgnoreHostKey`) and `internal/ssh/adapters/sshpty` implementing `sessions/ports.PTY` for `libghostty-vt` rendering, resize, signals, and recording (DD-032).
- **REQ:** REQ-RMT-004, REQ-RMT-005
- **Files:** `internal/ssh/adapters/sshclient/*`, `internal/ssh/adapters/sshpty/*`, `internal/ssh/service.go`, `internal/sessions/*`
- **Depends on:** T-SSH-01
- **Done:** `TestSSHStrictKnownHostsTOFUAndMITMRejection_REQ_RMT_004` and `TestSSHPTYInteractiveResizeAndSignal_REQ_RMT_005` pass against an in-memory Go SSH test server with `-race`.

### [x] 2026-12-07 T-SSH-03 · `tools/ports.TargetExecutor` (`SSHExecutor` over SSH Exec + SFTP) & remote security enforcement
- **What:** Add `tools/ports.TargetExecutor` and implement `SSHExecutor` over SSH `exec` (bounded output + timeout + POSIX-safe `cd`) and pure-Go `github.com/pkg/sftp` (`read_file`, `write_file`, `edit_file`, `list_dir`, bounded `grep`/`glob`). Wire into `internal/tools/adapters/builtin` and `internal/agents`: gate every remote call through `security.Decide()` + destructive floor + `[SSH: <host>]` approval badge, mark results `Tainted: true`, record `egress_log`, and refuse `full-auto` on `ssh_direct` threads with `VALIDATION_ERROR` (DD-032).
- **REQ:** REQ-RMT-006, REQ-RMT-007
- **Files:** `internal/tools/domain/tool.go`, `internal/tools/ports/tool.go`, `internal/tools/adapters/builtin/*`, `internal/ssh/executor.go`, `internal/agents/*`
- **Depends on:** T-SSH-02
- **Done:** `TestSSHAgentToolsSecurityTaintAndEgress_REQ_RMT_006` and `TestSSHDirectThreadRefusesFullAuto_REQ_RMT_007` pass with `-race`.

### [x] 2026-12-07 T-SSH-04 · JSON-RPC `ssh.host.*` API & daemon wiring (`execution_target` on `thread.create` / `session.create`)
- **What:** Implement `ssh.host.list|discover|add|remove|test|trust_fingerprint` (`userOnly` on writes/test/trust), `ssh.host_state_changed` notification, and optional `execution_target` on `thread.create` and `session.create`, wired in `cmd/umbrald` (DD-032).
- **REQ:** REQ-RMT-004, REQ-RMT-005, REQ-RMT-006, REQ-RMT-007
- **Files:** `internal/api/ssh.go`, `internal/api/ssh_test.go`, `internal/api/threads.go`, `internal/api/sessions.go`, `internal/api/agentpeer_wire_test.go`, `cmd/umbrald/ssh.go`, `cmd/umbrald/main.go`
- **Depends on:** T-SSH-03
- **Done:** `TestSSHRPCUserOnlyAndExecutionTarget_REQ_RMT_004` and `task schema` pass with `-race`.

### [x] 2026-12-07 T-SSH-05 · `umb ssh` CLI (`list`, `discover`, `add`, `remove`, `test`, `trust`)
- **What:** Add `umb ssh` subcommands supporting human and `--json` output (DD-032).
- **REQ:** REQ-RMT-004
- **Files:** `cmd/umb/ssh.go`, `cmd/umb/ssh_test.go`, `cmd/umb/main.go`
- **Depends on:** T-SSH-04
- **Done:** `TestUmbSSHCommands_REQ_RMT_004` passes with `-race`.

### [x] 2026-12-07 T-SSH-06 · Desktop Antigravity-style `This Computer` / `SSH Host` target selector & TOFU dialog
- **What:** Add `internal/desktop/ssh.go` and composer target selector (`This Computer` / `SSH Host >`, saved + `~/.ssh/config` hosts, `+ Add SSH Host…`, SHA-256 TOFU fingerprint confirmation, `[SSH: host]` badge in composer & approvals, localized `en`/`es`) in `cmd/umbral-desktop/fyneapp` (DD-032).
- **REQ:** REQ-RMT-008, REQ-DSK-011
- **Files:** `internal/desktop/ssh.go`, `cmd/umbral-desktop/fyneapp/ssh_target.go`, `cmd/umbral-desktop/fyneapp/ssh_target_test.go`, `cmd/umbral-desktop/fyneapp/threads.go`, `cmd/umbral-desktop/fyneapp/approvals.go`, `cmd/umbral-desktop/fyneapp/i18n.go`
- **Depends on:** T-SSH-04
- **Done:** `TestDesktopExecutionTargetSelectorAndSSHBadge_REQ_DSK_011` passes with `-race`.

### [x] 2026-12-07 T-SSH-07 · TUI `alt+h` execution target selector & `[SSH: host]` badges
- **What:** Add `SSHHostManager` in `internal/tui/ports` and `internal/tui/adapters/daemon`, interactive `alt+h` target selector overlay (`This Computer` vs SSH hosts, add/test/trust), and `[SSH: host]` badge in composer & approvals in `internal/tui/ssh_target.go` (DD-032).
- **REQ:** REQ-RMT-008, REQ-TUI-008
- **Files:** `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/ssh.go`, `internal/tui/ssh_target.go`, `internal/tui/ssh_target_test.go`, `internal/tui/agent.go`, `internal/tui/update.go`, `internal/tui/model.go`
- **Depends on:** T-SSH-04
- **Done:** `TestTUIExecutionTargetSelectorAndSSHBadge_REQ_TUI_008` passes with `-race`.

### [x] 2026-12-07 T-SSH-08 · Update `umbral-remote-ssh-and-recording` built-in skill & E2E SSH + Recording verification
- **What:** Update `assets/skills/umbral-remote-ssh-and-recording/SKILL.md` with live `umb ssh` / `alt+h` / `SSH Host` workflows and run an end-to-end test combining an SSH target session with session recording and remote agent tool execution (DD-032).
- **REQ:** REQ-RMT-005, REQ-RMT-006, REQ-RMT-008
- **Files:** `assets/skills/umbral-remote-ssh-and-recording/SKILL.md`, `internal/ssh/service_test.go`
- **Depends on:** T-SSH-05, T-SSH-06, T-SSH-07
- **Done:** `TestSSHRecordingAndAgentEndToEnd_REQ_RMT_008` passes with `-race` and all gates green.

### [x] 2026-12-11 T-RBD-01 · Rebrand `umbral-tui` to Umbral Code (`umbral-code`)
- **What:** Move `cmd/umbral-tui` to `cmd/umbral-code`, brand the Bubble Tea v2 terminal client window title, welcome banner, and `/about` overlay as **Umbral Code**, and update `Taskfile.yml`, CI/release workflows, all 8 OS packagers + selftests, docs, and specs while preserving `client_kind: "tui"` on the JSON-RPC v1 wire (DD-034, delta `2026-12-rebrand-umbral-code`).
- **REQ:** REQ-TUI-009
- **Files:** `cmd/umbral-code/main.go`, `internal/tui/style.go`, `internal/tui/about.go`, `internal/tui/ux_test.go`, `Taskfile.yml`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `packaging/**`, `README.md`
- **Depends on:** T-ABT-02, T-PKG-16
- **Done:** `TestUmbralCodeBranding_REQ_TUI_009` passes with `-race`, `task specs` / `task schema` / `task arch` / `task lint` are green, and every OS package builds and verifies `umbral-code`.

### [x] 2026-12-11 T-TUX-01 · Pure OSC 7501 (Program Status) & OSC 9;4 (Progress Bar) parser
- **What:** Add `internal/sessions/domain/osc_status.go` with strict, sanitized parsers for OSC 7501 (`state`, `message`, `agent`, `clear`) and OSC 9;4 (`none`/`normal`/`error`/`indeterminate`/`paused`, `0..100`) and integrate them into `internal/sessions/adapters/shellinteg/scanner.go` without falsely counting them as OSC 133 shell integration markers (DD-035, delta `2026-12-terminal-palette-and-osc-protocols`).
- **REQ:** REQ-INT-007, REQ-INT-008
- **Files:** `internal/sessions/domain/osc_status.go`, `internal/sessions/domain/osc_status_test.go`, `internal/sessions/domain/marker.go`, `internal/sessions/adapters/shellinteg/scanner.go`, `internal/sessions/adapters/shellinteg/scanner_test.go`
- **Depends on:** T-RBD-01
- **Done:** `TestParseOSC7501_REQ_INT_007`, `TestParseOSC94_REQ_INT_008`, and `TestScannerExtractsOSC7501And94_REQ_INT_007` pass under `-race`.

### [x] 2026-12-11 T-TUX-02 · Wire OSC 7501 to `integrations` (`osc:7501`) and OSC 9;4 to `Pane` + coalesced `pane.updated`
- **What:** Emit `SessionProgramStatus` and ≤10 Hz coalesced `SessionProgress` from `internal/sessions`, route OSC 7501 reports into `internal/integrations` under `osc:7501` (respecting `REQ-INT-006`), expose `Pane.progress_state` and `Pane.progress_percent` on `internal/workspaces` and `internal/api` (API v1.77), and emit `pane.updated` on progress updates (DD-035).
- **REQ:** REQ-INT-007, REQ-INT-008
- **Files:** `internal/sessions/ports/events.go`, `internal/sessions/blocks.go`, `internal/sessions/service.go`, `internal/workspaces/domain/tree.go`, `internal/workspaces/service.go`, `internal/api/workspaces.go`, `cmd/umbrald/integrations.go`, `cmd/umbrald/main.go`
- **Depends on:** T-TUX-01
- **Done:** `TestOSC7501UpdatesPaneAuthorityWithoutOverridingOwnAgent_REQ_INT_007`, `TestOSC94CoalescesAndPopulatesPaneProgress_REQ_INT_008`, and `task schema` pass under `-race`.

### [x] 2026-12-11 T-TUX-03 · Umbral Desktop Command Palette (`Ctrl+K` / `Ctrl+Shift+P`)
- **What:** Add a keyboard-navigable fuzzy Command Palette overlay in `cmd/umbral-desktop/fyneapp/palette.go` bound to `Ctrl+K` and `Ctrl+Shift+P` (`Cmd+K` / `Cmd+Shift+P` on macOS) indexing workspaces, tabs, panes, threads, and built-in actions with keybinding hints (DD-035).
- **REQ:** REQ-DSK-012
- **Files:** `cmd/umbral-desktop/fyneapp/palette.go`, `cmd/umbral-desktop/fyneapp/palette_test.go`, `cmd/umbral-desktop/fyneapp/app.go`, `cmd/umbral-desktop/fyneapp/i18n.go`
- **Depends on:** T-TUX-02
- **Done:** `TestDesktopCommandPaletteFuzzySearchAndExecute_REQ_DSK_012` passes under `-race`.

### [x] 2026-12-11 T-TUX-04 · Umbral Desktop Scrollback Search (`Ctrl+Shift+F`), OSC 133 Jump-to-Prompt, Block-to-Agent & OSC 9;4 Progress Bar
- **What:** Add a non-intrusive scrollback search bar (`Ctrl+Shift+F`) with next/prev navigation, `Ctrl+Shift+Up/Down` OSC 133 block navigation with 1-click "Send to Agent" (`@block:<id>`), and a compact `OSC 9;4` progress bar in pane headers (DD-035).
- **REQ:** REQ-DSK-013
- **Files:** `cmd/umbral-desktop/fyneapp/terminal_search.go`, `cmd/umbral-desktop/fyneapp/terminal_search_test.go`, `cmd/umbral-desktop/fyneapp/workspace.go`, `cmd/umbral-desktop/fyneapp/blocks.go`, `cmd/umbral-desktop/fyneapp/threads.go`, `cmd/umbral-desktop/fyneapp/app.go`
- **Depends on:** T-TUX-02
- **Done:** `TestDesktopScrollbackSearchBlockJumpAndProgressBar_REQ_DSK_013` passes under `-race`.

### [x] 2026-12-11 T-TUX-05 · Umbral Desktop Safe Close Confirmation for Running Panes/Tabs
- **What:** Before closing a pane or tab whose latest OSC 133 block is `running` or whose associated thread is actively running, prompt for explicit user confirmation before invoking `pane.close` / `tab.close` (DD-035).
- **REQ:** REQ-DSK-014
- **Files:** `cmd/umbral-desktop/fyneapp/workspace.go`, `cmd/umbral-desktop/fyneapp/workspace_test.go`
- **Depends on:** T-TUX-04
- **Done:** `TestDesktopSafeClosePromptsWhenRunning_REQ_DSK_014` passes under `-race`.

### [x] 2026-12-11 T-TUX-06 · Umbral Code Command Palette (`Alt+K` / `F1`), 1-Key Failed-Block Attach (`Alt+F`) & OSC 7501/9;4 Tab Badges
- **What:** Add a fuzzy Command Palette overlay (`Alt+K`, `F1`, `/palette`) to `internal/tui`, add `Ctrl+Shift+Up/Down` block navigation and 1-key `Alt+F` attach of the latest failed/selected block (`@block:<id>`), and render live `OSC 7501` status icons and `OSC 9;4` progress percentages in the top tab strip (DD-035).
- **REQ:** REQ-TUI-010, REQ-TUI-011
- **Files:** `internal/tui/palette.go`, `internal/tui/palette_test.go`, `internal/tui/model.go`, `internal/tui/update.go`, `internal/tui/style.go`, `internal/tui/agent.go`, `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/daemon.go`
- **Depends on:** T-TUX-02
- **Done:** `TestUmbralCodeCommandPalette_REQ_TUI_010` and `TestUmbralCodeBlockAttachAndOSCBadges_REQ_TUI_011` pass under `-race`.

### [x] 2026-12-11 T-TUX-07 · Umbral Desktop Activity Mode (`Workspaces | Activity` Rail Toggle)
- **What:** Add a `Workspaces | Activity` toggle to `umbral-desktop`'s left rail that groups and sorts live threads and panes by urgency (`blocked → working → done`), displays agent/tool status, and performs 1-click focus while preserving unsent chat drafts (DD-036, delta `2026-12-activity-mode-and-port-forwarding`).
- **REQ:** REQ-DSK-015
- **Files:** `cmd/umbral-desktop/fyneapp/activity.go`, `cmd/umbral-desktop/fyneapp/activity_test.go`, `cmd/umbral-desktop/fyneapp/app.go`
- **Depends on:** T-TUX-03
- **Done:** `TestDesktopActivityModeUrgencyOrderingAndFocus_REQ_DSK_015` passes under `-race`.

### [x] 2026-12-11 T-TUX-08 · Umbral Code Activity Switcher Overlay (`Alt+W` / `/activity` / `Alt+A`)
- **What:** Add an Activity Switcher overlay to `internal/tui` listing all active or waiting threads and panes sorted by urgency (`blocked → working → done`) and jumping directly to the selected thread or pane on `Enter` (DD-036).
- **REQ:** REQ-TUI-012
- **Files:** `internal/tui/activity.go`, `internal/tui/activity_test.go`, `internal/tui/agent.go`, `internal/tui/update.go`, `internal/tui/model.go`, `internal/tui/palette.go`
- **Depends on:** T-TUX-06
- **Done:** `TestUmbralCodeActivitySwitcher_REQ_TUI_012` passes under `-race`.

### [x] 2026-12-11 T-TUX-09 · OS-Native Read-Only Listening TCP Port Discovery (`Pane.listening_ports`)
- **What:** Add pure-stdlib read-only listening TCP port discovery for local managed PTY process trees (`/proc/<pid>/fd` + `/proc/net/tcp{,6}` on Linux, safe fallback elsewhere), capped at 16 sorted unique ports per pane, exposed on `Pane.listening_ports` (API v1.78) and announced via `pane.updated` when changed (DD-036).
- **REQ:** REQ-RMT-010
- **Files:** `internal/sessions/ports_linux.go`, `internal/sessions/ports_other.go`, `internal/sessions/ports_linux_test.go`, `internal/sessions/service.go`, `internal/workspaces/domain/tree.go`, `internal/workspaces/service.go`, `internal/api/workspaces.go`
- **Depends on:** T-TUX-02
- **Done:** `TestListeningTCPPortsDiscoveryAndCap_REQ_RMT_010` passes under `-race`.

### [x] 2026-12-11 T-TUX-10 · Localhost-Only SSH TCP Port Forwarder (`ssh.forward.*` + `umb forward`)
- **What:** Add `DialTCP` to `internal/ssh/ports` + `sshclient`, implement localhost-only (`127.0.0.1`) loopback-restricted TCP port forwarding in `internal/ssh/forward.go` with clean teardown on disconnect/shutdown, expose `ssh.forward.list`, `ssh.forward.add` (`userOnly`), `ssh.forward.remove` (`userOnly`), and `ssh.forward_changed` in `internal/api/ssh.go` (API v1.78 §5.59), add typed `internal/desktop/ssh.go` methods, and add `umb forward list|add|remove` in `cmd/umb/forward.go` (DD-036).
- **REQ:** REQ-RMT-011
- **Files:** `internal/ssh/domain/forward.go`, `internal/ssh/ports/ports.go`, `internal/ssh/adapters/sshclient/client.go`, `internal/ssh/forward.go`, `internal/ssh/forward_test.go`, `internal/api/ssh.go`, `internal/api/notify.go`, `internal/api/schema.go`, `internal/desktop/ssh.go`, `cmd/umb/forward.go`, `cmd/umb/forward_test.go`
- **Depends on:** T-TUX-09
- **Done:** `TestSSHPortForwardLoopbackOnlyAndTeardown_REQ_RMT_011`, `TestSSHForwardRPCUserOnlyAndCLI_REQ_RMT_011`, and `task schema` pass under `-race`.

### [x] 2026-12-11 T-TUX-11 · Umbral Desktop Port Badges (`:3000`) & 1-Click Open / SSH Forward
- **What:** Surface `Pane.listening_ports` as clickable `:PORT` badges in `umbral-desktop` pane headers (opening `http://127.0.0.1:<port>` for local panes or invoking `ssh.forward.add` for SSH panes) and show active SSH forwards in the Inspector/Actions (DD-036).
- **REQ:** REQ-RMT-010, REQ-RMT-011
- **Files:** `cmd/umbral-desktop/fyneapp/workspace.go`, `cmd/umbral-desktop/fyneapp/bridge_iface.go`, `cmd/umbral-desktop/fyneapp/workspace_test.go`
- **Depends on:** T-TUX-09, T-TUX-10
- **Done:** `TestDesktopPortBadgesAndForwardTrigger_REQ_RMT_011` passes under `-race`.

### [x] 2026-12-11 T-TUX-12 · Umbral Desktop Drag & Drop (`dnd.go`) & Read-Only Terminal/Protocol Inspector (`inspector.go`)
- **What:** Wire window-level Drag & Drop of local files, folders (with 1-by-1 write approval), and images onto the chat composer or shell-escaped paths onto a local terminal pane, and add a read-only Terminal & Protocol Inspector modal (`Ctrl+Shift+I` / Command Palette) showing `vtframe` metrics, OSC states, active ports, SSH forwards, and daemon health (DD-036).
- **REQ:** REQ-DSK-016
- **Files:** `cmd/umbral-desktop/fyneapp/dnd.go`, `cmd/umbral-desktop/fyneapp/inspector.go`, `cmd/umbral-desktop/fyneapp/dnd_inspector_test.go`, `cmd/umbral-desktop/fyneapp/app.go`
- **Depends on:** T-TUX-07, T-TUX-11
- **Done:** `TestDesktopDragAndDropAndInspectorModal_REQ_DSK_016` passes under `-race`.

### [x] 2026-12-11 T-TUX-13 · Context Usage Visual Inspector (`thread.context`, `umb thread context`, Umbral Code `/context`, Umbral Desktop `/context`)
- **What:** Implement read-only `InspectContext` in `internal/agents/context_inspect.go`, expose `thread.context` (API v1.79 §5.60) and `umb thread context <id>`, and build the visual Context Usage view (color-coded proportional dot/square grid, model & auto-compact summary, category token breakdown, and loaded skill/rules/workspace file lists) in both `umbral-code` (`/context`, `Alt+C`, Command Palette) and `umbral-desktop` (`/context`, header `Context` button, Command Palette) (DD-037).
- **REQ:** REQ-CTX-008
- **Files:** `internal/agents/context_inspect.go`, `internal/agents/context_inspect_test.go`, `internal/agents/ports/ports.go`, `internal/api/threads.go`, `internal/api/threads_wire_test.go`, `cmd/umb/thread.go`, `cmd/umb/thread_test.go`, `internal/tui/context_view.go`, `internal/tui/context_view_test.go`, `internal/desktop/extensions.go`, `cmd/umbral-desktop/fyneapp/context_usage.go`, `cmd/umbral-desktop/fyneapp/context_usage_test.go`
- **Depends on:** T-TUX-12
- **Done:** `TestInspectContextBreakdownCategoriesAndFiles_REQ_CTX_008`, `TestThreadContextRPCWire_REQ_CTX_008`, `TestUmbralCodeContextUsageOverlay_REQ_CTX_008`, and `TestDesktopContextUsageModal_REQ_CTX_008` pass under `-race`.

### [x] 2026-12-04 T-PRV-01 · Keyring R/W (`Set`/`Delete`), `xai-` redaction, and pure OAuth/PKCE domain model
- **What:** Folded from `changes/_archive/2026-12-providers-oauth/tasks.md`: extend `internal/security/domain` with `OAuthTokenBundle`, pure stdlib RFC 7636 PKCE verifier/S256 challenge generation, and `xai_key` (`xai-...`) redaction; extend `Keyring` with `Set` and `Delete`.
- **REQ:** REQ-SEC-019, REQ-SEC-020
- **Files:** `internal/security/domain/oauth.go`, `internal/security/domain/redact.go`, `internal/security/ports/keyring.go`, `internal/security/adapters/keyring/keyring.go`
- **Depends on:** Delta `2026-12-providers-oauth` approval
- **Done:** `TestOAuthTokenBundleRedactsAndChecksExpiry_REQ_SEC_020`, `TestPKCEChallengeMatchesRFC7636_REQ_SEC_020`, `TestRedactCatchesXAIKey_REQ_SEC_019`, and `TestKeyringSetAndDelete_REQ_SEC_019` pass under `-race`.

### [x] 2026-12-04 T-PRV-02 · Provider configuration schema for `anthropic`, `openai`, `google`, `xai`, and `[providers.oauth]`
- **What:** Folded from `changes/_archive/2026-12-providers-oauth/tasks.md`: extend `internal/config/models.go` and `models.schema.json` for native `anthropic`, `openai`, `google`, `xai`, and `[providers.oauth]` while refusing plaintext secrets.
- **REQ:** REQ-LLM-001, REQ-LLM-010, REQ-SEC-020
- **Files:** `internal/config/models.go`, `internal/config/models.schema.json`, `examples/models.toml`
- **Depends on:** T-PRV-01
- **Done:** `TestModelsConfigAcceptsNativeProvidersAndOAuth_REQ_LLM_010` and `TestModelsConfigRefusesPlaintextOAuthSecret_REQ_SEC_020` pass under `-race`.

### [x] 2026-12-04 T-PRV-03 · Daemon `AuthService`, OAuth 2.0 adapter (PKCE + Device Code), and single-flight `TokenSource`
- **What:** Folded from `changes/_archive/2026-12-providers-oauth/tasks.md`: add `internal/security/ports/oauth.go`, `internal/security/adapters/oauth/`, and `internal/security/auth.go` (`AuthService` + single-flight `TokenSource`).
- **REQ:** REQ-SEC-019, REQ-SEC-020
- **Files:** `internal/security/ports/oauth.go`, `internal/security/adapters/oauth/**`, `internal/security/auth.go`, `.go-arch-lint.yml`
- **Depends on:** T-PRV-01, T-PRV-02
- **Done:** `TestOAuthPKCELoginStoresBundleInKeyringAndLogsEgress_REQ_SEC_020`, `TestOAuthDeviceCodeFlowAndSingleFlightRefresh_REQ_SEC_020`, `TestOAuthBlockedWhenOffline_REQ_SEC_020`, and `TestAuthServiceNeverLeaksSecrets_REQ_SEC_019` pass under `-race`.

### [x] 2026-12-04 T-PRV-04 · Native `anthropic`, `openai`, `google`, and `xai` LLM adapters + dynamic `AuthTransport`
- **What:** Folded from `changes/_archive/2026-12-providers-oauth/tasks.md`: add `fantasyconv.AuthTransport` and native `anthropic`, `openai`, `google`, and `xai` adapters wired in `cmd/umbrald/{gateway.go,providers.go}`.
- **REQ:** REQ-LLM-001, REQ-LLM-010
- **Files:** `internal/llmgw/adapters/fantasyconv/**`, `internal/llmgw/adapters/{anthropic,openai,google,xai}/**`, `cmd/umbrald/{gateway.go,providers.go}`
- **Depends on:** T-PRV-02, T-PRV-03
- **Done:** `TestAnthropicAdapterStreamsWithAPIKeyAndOAuth_REQ_LLM_010`, `TestOpenAIAdapterStreamsAndDiscovers_REQ_LLM_010`, `TestGoogleGeminiAdapterSupportsAPIKeyAndOAuth_REQ_LLM_010`, `TestXAIAdapterStreamsGrokAndLogsEgress_REQ_LLM_010`, and `TestNativeProvidersWiredInGateway_REQ_LLM_001` pass under `-race`.

### [x] 2026-12-04 T-PRV-05 · JSON-RPC `auth.*`, `provider.test`, and `cli` access to `config.reload`
- **What:** Folded from `changes/_archive/2026-12-providers-oauth/tasks.md`: add `userOnly` `auth.*` and `provider.test` RPCs and widen `config.reload` to `cli`.
- **REQ:** REQ-SEC-019, REQ-SEC-020, REQ-CLI-010
- **Files:** `internal/api/auth.go`, `internal/api/config.go`, `cmd/umbrald/auth.go`, `specs/api/umbral-daemon-api-v1.md`
- **Depends on:** T-PRV-03, T-PRV-04
- **Done:** `TestAuthRPCsStoreInKeyringAndRefuseHostedAgents_REQ_SEC_019`, `TestAuthOAuthRPCsDriveLoginLifecycle_REQ_SEC_020`, `TestProviderTestAndConfigReloadAllowedForCLI_REQ_CLI_010`, and `task schema` pass.

### [x] 2026-12-04 T-PRV-06 · CLI commands: `umb auth`, `umb provider`, `umb model`, and `umb config reload`
- **What:** Folded from `changes/_archive/2026-12-providers-oauth/tasks.md`: add `umb auth`, `umb provider`, `umb model`, and `umb config reload` subcommands in `cmd/umb/`.
- **REQ:** REQ-CLI-010, REQ-SEC-019, REQ-SEC-020
- **Files:** `cmd/umb/main.go`, `cmd/umb/auth.go`, `cmd/umb/provider.go`
- **Depends on:** T-PRV-05
- **Done:** `TestUmbAuthSetKeyReadsStdinAndNeverEchoes_REQ_CLI_010`, `TestUmbAuthLoginPollsAndPrintsStatus_REQ_CLI_010`, `TestUmbProviderModelAndConfigReload_REQ_CLI_010` pass under `-race`.

### [x] 2026-12-04 T-PRV-07 · End-to-end integration tests, spec fold, and user docs (`2026-12-providers-oauth`)
- **What:** Folded from `changes/_archive/2026-12-providers-oauth/tasks.md`: real-daemon integration tests across native providers + OAuth PKCE/Device Code + spec/doc fold.
- **REQ:** REQ-LLM-001, REQ-LLM-010, REQ-SEC-019, REQ-SEC-020, REQ-CLI-010
- **Files:** `cmd/umbrald/providers_oauth_e2e_test.go`, `specs/prd/umbral-mvp.md`, `specs/technical/umbral-architecture.md`, `docs/user/providers.md`, `docs/reference/cli.md`
- **Depends on:** T-PRV-06
- **Done:** `TestEndToEndNativeProvidersAndOAuthFlow_REQ_LLM_010` and CI pass green (PR #118).

### [x] 2026-12-04 T-AUI-01 · Built-in ACP hosting manifests (`claude-code`, `codex`, `gemini-cli`, `grok`), `RelayEnv`, and `grok` detection
- **What:** Folded from `changes/_archive/2026-12-acp-agents-auth-ui/tasks.md`: add `RelayEnv` support, built-in ACP manifests for `claude-code`, `codex`, `gemini-cli`, and `grok`, and `grok` detection manifest.
- **REQ:** REQ-ACP-010, REQ-XAG-001
- **Files:** `internal/acp/domain/{manifest.go,env.go}`, `internal/acp/adapters/sdk/host.go`, `internal/integrations/domain/agents.go`
- **Depends on:** Delta `2026-12-acp-agents-auth-ui` approval
- **Done:** `TestBuiltinACPManifestsEnforceGuardrailsAndRelayEnv_REQ_ACP_010`, `TestHostLaunchesEnvRelayManifestWithSinglePort_REQ_ACP_010`, and `TestBuiltinDetectionIncludesGrok_REQ_XAG_001` pass under `-race`.

### [x] 2026-12-04 T-AUI-02 · Multi-provider + OAuth Model Relay (`x-api-key`, `x-goog-api-key`, Bearer, dynamic `AuthService.Token`)
- **What:** Folded from `changes/_archive/2026-12-acp-agents-auth-ui/tasks.md`: extend Model Relay for multi-provider auth schemes and OAuth token refresh.
- **REQ:** REQ-SBX-009
- **Files:** `internal/acp/domain/relay.go`, `internal/acp/adapters/relay/relay.go`, `cmd/umbrald/{relay.go,acp.go,main.go}`
- **Depends on:** T-AUI-01
- **Done:** `TestRelayMultiProviderAuthSchemesAndHeaders_REQ_SBX_009` and `TestRelayKeysResolvesOAuthTokenAndScheme_REQ_SBX_009` pass under `-race`.

### [x] 2026-12-04 T-AUI-03 · Typed Desktop Bridge auth and provider methods
- **What:** Folded from `changes/_archive/2026-12-acp-agents-auth-ui/tasks.md`: add typed auth/provider methods on `*desktop.Bridge` in `internal/desktop/auth.go`.
- **REQ:** REQ-DSK-005
- **Files:** `internal/desktop/auth.go`, `internal/desktop/auth_test.go`
- **Depends on:** Delta `2026-12-acp-agents-auth-ui` approval
- **Done:** `TestDesktopBridgeAuthAndProviderMethods_REQ_DSK_005` passes under `-race`.

### [x] 2026-12-04 T-AUI-04 · Fyne Desktop `Providers` tab (API key password entry, OAuth login/poll/cancel, test, reload)
- **What:** Folded from `changes/_archive/2026-12-acp-agents-auth-ui/tasks.md`: implement `ProvidersView` in `cmd/umbral-desktop/fyneapp/providers.go` with headless tests.
- **REQ:** REQ-DSK-005
- **Files:** `cmd/umbral-desktop/fyneapp/{bridge_iface.go,providers.go,providers_test.go,app.go}`
- **Depends on:** T-AUI-03
- **Done:** `TestFyneProvidersViewAPIKeyOAuthAndTest_REQ_DSK_005` passes under `-race`.

### [x] 2026-12-04 T-AUI-05 · Bubble Tea v2 TUI Providers & Auth view (`alt+p`)
- **What:** Folded from `changes/_archive/2026-12-acp-agents-auth-ui/tasks.md`: implement `alt+p` Providers & Auth view in `internal/tui/providers.go`.
- **REQ:** REQ-TUI-005
- **Files:** `internal/tui/{providers.go,providers_test.go,agent.go,update.go}`, `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/daemon.go`
- **Depends on:** Delta `2026-12-acp-agents-auth-ui` approval
- **Done:** `TestTUIProvidersViewMaskedKeyOAuthAndTest_REQ_TUI_005` passes under `-race`.

### [x] 2026-12-04 T-AUI-06 · Spec fold, documentation, full CI verification, and PR (`2026-12-acp-agents-auth-ui`)
- **What:** Folded from `changes/_archive/2026-12-acp-agents-auth-ui/tasks.md`: fold Delta 2 into specs/docs and verify full CI.
- **REQ:** REQ-ACP-010, REQ-SBX-009, REQ-XAG-001, REQ-DSK-005, REQ-TUI-005
- **Files:** `specs/prd/umbral-f2.md`, `specs/prd/umbral-mvp.md`, `specs/technical/umbral-architecture.md`, `docs/user/providers.md`
- **Depends on:** T-AUI-01, T-AUI-02, T-AUI-03, T-AUI-04, T-AUI-05
- **Done:** Full CI green (PR #119).

### [x] 2026-12-11 T-AGH-01 · `AGENTS.md` standard alignment (`GEMINI.md`, `GEMINI.local.md`, user-global `AGENTS.md`)
- **What:** Folded from `changes/_archive/2026-12-multi-agent-hooks-worktrees/tasks.md`: extend `internal/context/domain/rules.go` precedence with `GEMINI.local.md`/`GEMINI.md` and optional user-global `$XDG_CONFIG_HOME/umbral/AGENTS.md` bounded by `REQ-CTX-005` and exposed in `thread.context`.
- **REQ:** REQ-CTX-009
- **Files:** `internal/context/domain/rules.go`, `internal/context/domain/rules_test.go`, `internal/agents/context_inspect.go`
- **Depends on:** Delta `2026-12-multi-agent-hooks-worktrees` approval
- **Done:** `TestRulesPrecedenceIncludesGeminiAndGlobalAgentsMD_REQ_CTX_009` passes under `-race`.

### [x] 2026-12-11 T-AGH-02 · Migration `0020_agents_and_hooks.sql` & schema documentation
- **What:** Folded from `changes/_archive/2026-12-multi-agent-hooks-worktrees/tasks.md`: add forward-only migration `0020_agents_and_hooks.sql` (`agent_profiles`, `hooks`, `hook_trust`, `threads.agent_profile`, `threads.isolation`), ID prefixes `agp_`/`hok_`, and `specs/data-model/umbral-schema.md`.
- **REQ:** Art. 3, Art. 6
- **Files:** `internal/store/migrations/0020_agents_and_hooks.sql`, `internal/store/id.go`, `specs/data-model/umbral-schema.md`
- **Depends on:** T-AGH-01
- **Done:** `go test -race ./internal/store/...` and `python3 tools/sdd_check.py` green.

### [x] 2026-12-11 T-AGH-03 · Hexagonal `internal/agentdefs` module + embedded built-in agents + foreign importer
- **What:** Folded from `changes/_archive/2026-12-multi-agent-hooks-worktrees/tasks.md`: register `agentdefs-*` and `builtinagents` in `.go-arch-lint.yml`, ship 5 embedded built-in profiles in `assets/agents`, and implement hexagonal `internal/agentdefs` (YAML frontmatter parser, SQLite index, CRUD, read-only `.claude`/`.gemini`/`.opencode` importer).
- **REQ:** REQ-AGP-001, REQ-AGP-003, REQ-AGP-005
- **Files:** `.go-arch-lint.yml`, `assets/agents/*`, `internal/agentdefs/**`
- **Depends on:** T-AGH-02
- **Done:** `TestAgentProfileFrontmatterPrecedenceAndImport_REQ_AGP_001`, `TestAgentProfileCRUDAndValidation_REQ_AGP_003`, `TestBuiltinAgentProfilesEmbeddedAndOverridable_REQ_AGP_005` pass under `-race`.

### [x] 2026-12-11 T-AGH-04 · Heterogeneous provider & model routing across orchestrators, primary agents & subagents
- **What:** Folded from `changes/_archive/2026-12-multi-agent-hooks-worktrees/tasks.md`: wire `agents/ports.AgentProfiles` so primary threads and subagents independently resolve `provider/model`, `model_class`, cross-provider `fallback_models[]`, `local_only`, `reasoning_effort`, or `runtime: acp`, with per-provider trace/usage attribution and `/context` subagent reporting.
- **REQ:** REQ-AGP-002, REQ-AGP-006
- **Files:** `internal/agents/{profiles.go,runtime.go,turn.go,context_inspect.go,subagent_profiles_test.go}`, `cmd/umbrald/agentdefs.go`
- **Depends on:** T-AGH-03
- **Done:** `TestHeterogeneousProviderAndModelRoutingAcrossOrchestratorAndSubagents_REQ_AGP_002` and `TestContextInspectAndTracesExposeSubagentProfilesAndModels_REQ_AGP_006` pass under `-race`.

### [x] 2026-12-11 T-AGH-05 · Named `delegate_subagent` profiles, tool scoping, narrow ceiling & parallel fan-out
- **What:** Folded from `changes/_archive/2026-12-multi-agent-hooks-worktrees/tasks.md`: extend `delegate_subagent` with `agent`, `model`, `isolation`, `max_steps`, narrow-only permission ceilings, profile tool allow/deny scoping, bounded parallel fan-out, and upward taint propagation.
- **REQ:** REQ-AGP-004
- **Files:** `internal/tools/ports/tool.go`, `internal/tools/adapters/builtin/subagent.go`, `internal/agents/{subagent.go,turn.go,subagent_test.go}`
- **Depends on:** T-AGH-04
- **Done:** `TestNamedSubagentDelegationToolScopingAndNarrowCeiling_REQ_AGP_004` passes under `-race`.

### [x] 2026-12-11 T-AGH-06 · Subagent `isolation: worktree` + safe `.worktreeinclude` materialization
- **What:** Folded from `changes/_archive/2026-12-multi-agent-hooks-worktrees/tasks.md`: add root-jailed `.worktreeinclude` copying in `internal/worktrees/include.go` and wire `isolation: worktree` into `delegate_subagent` returning `worktree_id`, `branch`, `changed_files`, and `diff_stat` without auto-merging.
- **REQ:** REQ-WT-009, REQ-WT-010
- **Files:** `internal/worktrees/{include.go,include_test.go}`, `cmd/umbrald/worktrees.go`, `internal/agents/subagent_worktree_test.go`
- **Depends on:** T-AGH-05
- **Done:** `TestSubagentWorktreeIsolationAndNoAutoMerge_REQ_WT_009` and `TestWorktreeIncludeSafetyAndRejection_REQ_WT_010` pass under `-race`.

### [x] 2026-12-11 T-AGH-07 · Hexagonal `internal/hooks` module (discovery, TOML/JSON import & SHA-256 trust pinning)
- **What:** Folded from `changes/_archive/2026-12-multi-agent-hooks-worktrees/tasks.md`: register `hooks-*` in `.go-arch-lint.yml` and implement hexagonal `internal/hooks` with TOML discovery, `.claude`/`.gemini` settings import, CRUD, and canonical SHA-256 trust pinning holding project hooks until explicitly trusted.
- **REQ:** REQ-HOK-001, REQ-HOK-004, REQ-HOK-005
- **Files:** `.go-arch-lint.yml`, `internal/hooks/{domain,ports,adapters/tomlconfig,adapters/sqlstore,service.go,integration/trust_test.go}`
- **Depends on:** T-AGH-02
- **Done:** `TestHookDiscoveryMatchersAndImport_REQ_HOK_001`, `TestProjectHooksHeldUntilSHA256TrustedAndSubordinateToPolicy_REQ_HOK_004`, `TestHookCRUDDryRunAndEvents_REQ_HOK_005` pass under `-race`.

### [x] 2026-12-11 T-AGH-08 · Hook execution engine (`command`, `prompt`, `wasm`, JSON contract, redaction & fail modes)
- **What:** Folded from `changes/_archive/2026-12-multi-agent-hooks-worktrees/tasks.md`: implement `internal/hooks/adapters/runner` supporting `command` (Unix + Windows `SysProcAttr.CmdLine`), `prompt` (multi-provider/`local_only`), and `wasm` handlers with JSON `stdin`/`stdout`, exit `0`/`2`, 64 KiB cap, redaction, timeouts, and `fail_mode`.
- **REQ:** REQ-HOK-002, REQ-HOK-003, REQ-HOK-006
- **Files:** `internal/hooks/adapters/runner/{runner.go,cmd_unix.go,cmd_windows.go,runner_test.go}`
- **Depends on:** T-AGH-07
- **Done:** `TestHookJSONContractAndExitCodeSemantics_REQ_HOK_002`, `TestHookHandlersCommandPromptAndWasm_REQ_HOK_003`, `TestHookRedactionTimeoutsAndFailModes_REQ_HOK_006` pass under `-race`.

### [x] 2026-12-11 T-AGH-09 · Harness `HookMiddleware` + Worktree & Subagent lifecycle wiring
- **What:** Folded from `changes/_archive/2026-12-multi-agent-hooks-worktrees/tasks.md`: add `internal/harness/hooks.go` strictly subordinate to immutable `PolicyDecision` and wire all 13 lifecycle events across `internal/agents`, `internal/worktrees`, and `cmd/umbrald`.
- **REQ:** REQ-HOK-004, REQ-WT-009
- **Files:** `internal/harness/{hooks.go,hooks_test.go}`, `cmd/umbrald/{hooks.go,harness.go,worktrees.go,agents.go,main.go}`
- **Depends on:** T-AGH-06, T-AGH-08
- **Done:** `TestHarnessHookMiddlewareCannotWidenPolicyDecision_REQ_HOK_004` passes under `-race`.

### [x] 2026-12-11 T-AGH-10 · Daemon JSON-RPC API v1.80 (`agent.profile.*`, `hook.*`, `userOnly` guards & schema)
- **What:** Folded from `changes/_archive/2026-12-multi-agent-hooks-worktrees/tasks.md`: bump `specs/api/umbral-daemon-api-v1.md` to v1.80, implement `agent.profile.*` (7 RPCs), `hook.*` (9 RPCs), `thread.create`/`update` `agent_profile`, `userOnly` peer guards, and schema registration.
- **REQ:** REQ-AGP-003, REQ-AGP-006, REQ-HOK-005
- **Files:** `specs/api/umbral-daemon-api-v1.md`, `internal/api/{agent_profiles.go,hooks.go,threads.go,notify.go,schema.go,agentpeer_wire_test.go,agents_hooks_wire_test.go}`, `cmd/umbrald/main.go`
- **Depends on:** T-AGH-03, T-AGH-07
- **Done:** `TestAgentProfileAndHookRPCUserOnlyWire_REQ_AGP_003`, `TestHookTrustAndTestRPCWire_REQ_HOK_005`, and `task schema` pass.

### [x] 2026-12-11 T-AGH-11 · `umb agent` and `umb hook` CLI commands
- **What:** Folded from `changes/_archive/2026-12-multi-agent-hooks-worktrees/tasks.md`: implement `cmd/umb/agent.go` (`list|show|create|update|enable|disable|rm|import|explain`) and `cmd/umb/hook.go` (`list|show|create|update|enable|disable|trust|test|rm|import`) with `--json`, sanitization, and SHA-256 trust confirmation.
- **REQ:** REQ-CLI-012
- **Files:** `cmd/umb/{agent.go,hook.go,agent_hook_test.go}`
- **Depends on:** T-AGH-10
- **Done:** `TestUmbAgentAndHookCLICommands_REQ_CLI_012` passes under `-race`.

### [x] 2026-12-11 T-AGH-12 · Umbral Code (`/agents`, `Alt+G`, `/hooks`, `/agent <name>`, `@agent:<name>`)
- **What:** Folded from `changes/_archive/2026-12-multi-agent-hooks-worktrees/tasks.md`: add `AgentProfileClient` & `HookClient` TUI daemon ports, `/agents` (`Alt+G`) and `/hooks` interactive overlays, `/agent <name>` + `Tab` primary switching, `@agent:<name>` delegation, Command Palette items, and subagent visibility in `/context`.
- **REQ:** REQ-TUI-013, REQ-AGP-006
- **Files:** `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/{daemon.go,agents_hooks.go}`, `internal/tui/{agents_manager.go,hooks_manager.go,agent.go,model.go,update.go,palette.go,context_view.go,agents_hooks_test.go}`
- **Depends on:** T-AGH-10
- **Done:** `TestUmbralCodeAgentsAndHooksManagers_REQ_TUI_013` passes under `-race`.

### [x] 2026-12-11 T-AGH-13 · Umbral Desktop `Agents` & `Hooks` management views + Bridge methods
- **What:** Folded from `changes/_archive/2026-12-multi-agent-hooks-worktrees/tasks.md`: add typed `AgentProfile*`/`Hook*` bridge methods, Fyne `AgentsView` & `HooksView` tabs (with SHA-256 trust approval cards, held-count badge, dry-run tester), `/agents`/`/hooks`/`/agent`/`@agent:` chat commands, Command Palette entries, and `/context` subagent worktree jump links.
- **REQ:** REQ-DSK-017, REQ-AGP-006
- **Files:** `internal/desktop/{extensions.go,agents_hooks.go}`, `cmd/umbral-desktop/fyneapp/{bridge_iface.go,agents_manager.go,hooks_manager.go,context_usage.go,threads.go,i18n.go,app.go,agents_hooks_test.go}`
- **Depends on:** T-AGH-10
- **Done:** `TestDesktopAgentsAndHooksViewsCRUDAndTrust_REQ_DSK_017` passes under `-race`.

### [x] 2026-12-11 T-AGH-14 · Repo starter `.umbral/` examples, docs, spec fold & full CI verification
- **What:** Folded from `changes/_archive/2026-12-multi-agent-hooks-worktrees/tasks.md`: add starter examples in `docs/examples/umbral-multi-agent/`, update `assets/skills/umbral-core-guide/`, fold delta into ratified `specs/`, archive delta, and verify full CI.
- **REQ:** Art. 1, Art. 2, Art. 9
- **Files:** `docs/examples/umbral-multi-agent/*`, `assets/skills/umbral-core-guide/*`, `specs/**`
- **Depends on:** T-AGH-01 … T-AGH-13
- **Done:** Full CI green across all gates.

### [x] 2026-12-12 T-IDX-01 · Migration `0021_semantic_index.sql`, `idx_` ID prefix & `[index]` config
- **What:** Folded from `changes/_archive/2026-12-semantic-index/tasks.md`: forward-only migration `0021_semantic_index.sql` (`index_roots`, `index_chunks`, `index_chunks_fts` + FTS5 triggers), `PrefixIndexRoot = "idx"` in `internal/store/ids.go`, `[index]` config schema/validation (`allow_remote_embeddings = false` default per Art. 4), and `specs/data-model/umbral-schema.md` v1.35.
- **REQ:** Art. 3, Art. 6, REQ-IDX-001
- **Files:** `internal/store/migrations/0021_semantic_index.sql`, `internal/store/ids.go`, `internal/config/settings.go`, `internal/config/settings_test.go`, `specs/data-model/umbral-schema.md`
- **Depends on:** Delta `2026-12-semantic-index` approval
- **Done:** `TestSemanticIndexSettingsValidation_REQ_IDX_001`, `go test -race ./internal/store/... ./internal/config/...`, and `python3 tools/sdd_check.py` pass.

### [x] 2026-12-12 T-IDX-02 · `internal/llmgw` `EmbeddingProvider` & `Router.Embed` (`LocalOnly` default)
- **What:** Folded from `changes/_archive/2026-12-semantic-index/tasks.md`: `EmbedRequest`/`EmbedResponse`, optional `ports.EmbeddingProvider`, `Router.Embed` (`LocalOnly` default, `offline`, redaction, circuit breakers, `usage_log`, `egress_log`), and adapters for `ollama` (`/api/embed`), `openaicompat` (`/v1/embeddings`), and `openai` (`/v1/embeddings`).
- **REQ:** REQ-IDX-002
- **Files:** `internal/llmgw/domain/embed.go`, `internal/llmgw/ports/provider.go`, `internal/llmgw/embed.go`, `internal/llmgw/embed_test.go`, `internal/llmgw/adapters/{fantasyconv,ollama,openaicompat,openai}/*`
- **Depends on:** T-IDX-01
- **Done:** `TestRouterEmbedLocalOnlyDefaultOfflineAndEgress_REQ_IDX_002` passes under `-race`.

### [x] 2026-12-12 T-IDX-03 · Hexagonal `internal/semindex` (pure-Go AST/structural chunker, safe walker, SQLite store & hybrid RRF search)
- **What:** Folded from `changes/_archive/2026-12-semantic-index/tasks.md`: register `semindex-*` rules in `.go-arch-lint.yml` and implement `internal/semindex/{domain,ports,adapters/{walker,chunker,sqlstore},service.go,integration/service_test.go}` with `.gitignore` + safety filtering, Go `go/ast` + structural chunking, mandatory `security.Redactor`, incremental SHA-256 sync, unit `float32` cosine + FTS5 BM25 RRF (`k=60`), and graceful `lexical_only` fallback.
- **REQ:** REQ-IDX-001, REQ-IDX-003
- **Files:** `.go-arch-lint.yml`, `internal/semindex/**`
- **Depends on:** T-IDX-01, T-IDX-02
- **Done:** `TestSemanticIndexChunkingRedactionAndIncrementalSync_REQ_IDX_001` and `TestSemanticIndexHybridRRFAndLexicalFallback_REQ_IDX_003` pass under `-race`; `go-arch-lint check` green.

### [x] 2026-12-12 T-IDX-04 · Built-in `semantic_search` (`ReadOnly`) tool & `cmd/umbrald` wiring
- **What:** Folded from `changes/_archive/2026-12-semantic-index/tasks.md`: `SemanticSearcher` port in `internal/tools/ports`, `semantic_search` (`ReadOnly`) built-in tool confined strictly to thread workspace/worktree/attached roots with defensive redaction, and `cmd/umbrald/semindex.go` wiring.
- **REQ:** REQ-IDX-004
- **Files:** `internal/tools/ports/tool.go`, `internal/tools/adapters/builtin/{builtin.go,semantic.go,semantic_test.go}`, `cmd/umbrald/{semindex.go,agents.go,main.go}`
- **Depends on:** T-IDX-03
- **Done:** `TestSemanticSearchToolConfinementAndRedaction_REQ_IDX_004` passes under `-race`.

### [x] 2026-12-12 T-IDX-05 · JSON-RPC API v1.81 §5.63 (`index.*`, `userOnly` guards, `index.updated` & schema)
- **What:** Folded from `changes/_archive/2026-12-semantic-index/tasks.md`: bump `specs/api/umbral-daemon-api-v1.md` to v1.81 (§5.63 `index.status`, `index.build` `userOnly`, `index.search`, `index.clear` `userOnly`, §6 `index.updated`), implement `internal/api/semindex.go`, wire notifications & JSON Schema, and verify `agent-terminal` peer refusal.
- **REQ:** REQ-IDX-005
- **Files:** `specs/api/umbral-daemon-api-v1.md`, `internal/api/{semindex.go,semindex_wire_test.go,server.go,system.go,notify.go,schema.go,agentpeer_wire_test.go}`, `cmd/umbrald/main.go`
- **Depends on:** T-IDX-04
- **Done:** `TestIndexRPCUserOnlyAndEvents_REQ_IDX_005` passes under `-race`; `task schema` green.

### [x] 2026-12-12 T-IDX-06 · `umb index` CLI commands
- **What:** Folded from `changes/_archive/2026-12-semantic-index/tasks.md`: `umb index status|build|search|clear` with `--repo`, `--force`, `--top-k`, `--path-prefix`, `--kind`, `--json`, and `REQ-SEC-035` sanitized terminal output.
- **REQ:** REQ-IDX-006
- **Files:** `cmd/umb/{index.go,index_test.go,main.go}`
- **Depends on:** T-IDX-05
- **Done:** `TestUmbIndexCLICommands_REQ_IDX_006` passes under `-race`.

### [x] 2026-12-12 T-IDX-07 · Umbral Code (`/index` overlay, Command Palette & `/context` index readout)
- **What:** Folded from `changes/_archive/2026-12-semantic-index/tasks.md`: `IndexClient` port & daemon adapter, `/index` interactive overlay (status, `b`/`B` build/rebuild, `/` search, `c` clear, `r` refresh), Command Palette entry, and optional semantic index readout in `/context`.
- **REQ:** REQ-IDX-006
- **Files:** `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/semindex.go`, `internal/tui/{index_view.go,index_view_test.go,agents_manager.go,context_view.go,palette.go,agent.go,model.go}`
- **Depends on:** T-IDX-05
- **Done:** `TestUmbralCodeIndexOverlayAndSearch_REQ_IDX_006` passes under `-race`.

### [x] 2026-12-12 T-IDX-08 · Umbral Desktop (`Index` modal/view, Bridge methods & `/context` readout)
- **What:** Folded from `changes/_archive/2026-12-semantic-index/tasks.md`: `IndexStatus`/`IndexBuild`/`IndexSearch`/`IndexClear` in `internal/desktop/semindex.go`, Fyne `IndexView` modal wired to Command Palette & `/index` chat command, and semantic index status readout in Desktop `/context` modal.
- **REQ:** REQ-IDX-006
- **Files:** `internal/desktop/semindex.go`, `cmd/umbral-desktop/fyneapp/{bridge_iface.go,index_view.go,index_view_test.go,app.go,threads.go,context_usage.go,workspace_test.go}`
- **Depends on:** T-IDX-05
- **Done:** `TestDesktopIndexViewBuildSearchAndClear_REQ_IDX_006` passes under `-race`; `scripts/desktop_imports.sh` green.

### [x] 2026-12-12 T-IDX-09 · User guide, spec fold (`Q-F2-07` closed), delta archive & full CI verification
- **What:** Folded from `changes/_archive/2026-12-semantic-index/tasks.md`: write `docs/user/semantic-index.md`, update `docs/index.md`, `docs/reference/{cli,configuration}.md`, and `assets/skills/umbral-core-guide/`, fold `DD-040`, `REQ-IDX-001`…`006`, `Q-F2-07` closure, and `T-IDX-01`…`09` into ratified `specs/`, archive delta under `changes/_archive/2026-12-semantic-index/`, and verify full CI green.
- **REQ:** Art. 1, Art. 2, Art. 9
- **Files:** `docs/user/semantic-index.md`, `docs/index.md`, `docs/reference/{cli,configuration}.md`, `assets/skills/umbral-core-guide/*`, `specs/**`
- **Depends on:** T-IDX-01 … T-IDX-08
- **Done:** Full CI green across all gates.

### [x] 2026-12-12 T-CFG-04 · `[onboarding]` schema + lossless `SaveSettingsPatch` & `SaveModelsPatch`
- **What:** Folded from `changes/_archive/2026-12-settings-and-onboarding/tasks.md`: add `OnboardingPrefs` (`[onboarding]`) to `internal/config/settings.go`, implement comment- & ACP-preserving atomic `SaveSettingsPatch` in `internal/config/settings_write.go`, and schema-validated atomic `SaveModelsPatch` in `internal/config/models_write.go` (refusing plaintext credentials per Art. 4).
- **REQ:** REQ-CFG-004
- **Files:** `internal/config/{settings.go,settings_write.go,models_write.go,settings_write_test.go}`
- **Depends on:** Delta `2026-12-settings-and-onboarding` approval
- **Done:** `TestSaveSettingsAndModelsPatchPreservesCommentsAndRejectsSecrets_REQ_CFG_004` passes under `-race`.

### [x] 2026-12-12 T-CFG-05 · JSON-RPC API v1.82 §5.64 (`config.settings.*`, `config.onboarding.complete`, `config.updated`) & `umbrald` wiring
- **What:** Folded from `changes/_archive/2026-12-settings-and-onboarding/tasks.md`: bump `specs/api/umbral-daemon-api-v1.md` to v1.82 (§5.64, §2 `userOnly`, §6 `config.updated`), implement `internal/api/settings.go` + schema/notify wiring, wire `SettingsService` in `cmd/umbrald/settings.go` (loopback Ollama probe, Keyring `SetKey`, `configver` auto-snapshot, live reload, `restart_required`), and test `agent-terminal` refusal.
- **REQ:** REQ-CFG-005
- **Files:** `specs/api/umbral-daemon-api-v1.md`, `internal/api/{settings.go,settings_wire_test.go,server.go,system.go,notify.go,schema.go,agentpeer_wire_test.go}`, `cmd/umbrald/{settings.go,main.go}`
- **Depends on:** T-CFG-04
- **Done:** `TestConfigSettingsAndOnboardingRPCUserOnlyAndSnapshots_REQ_CFG_005` passes under `-race`; `task schema` green.

### [x] 2026-12-12 T-CFG-06 · CLI `umb config show|set` & `umb onboarding status|skip`
- **What:** Folded from `changes/_archive/2026-12-settings-and-onboarding/tasks.md`: add `umb config show [--json]`, `umb config set KEY VALUE`, and `umb onboarding status [--json] | skip` with `REQ-SEC-035` sanitized output and tests.
- **REQ:** REQ-CFG-007
- **Files:** `cmd/umb/{config_settings.go,config_settings_test.go,provider.go,main.go}`
- **Depends on:** T-CFG-05
- **Done:** `TestUmbConfigShowSetAndOnboardingStatus_REQ_CFG_007` passes under `-race`.

### [x] 2026-12-12 T-CFG-07 · Desktop Bridge typed Settings & Onboarding methods
- **What:** Folded from `changes/_archive/2026-12-settings-and-onboarding/tasks.md`: add `FullSettingsView`, `ModelsConfigView`, `OnboardingStatusView`, and `SettingsGet`/`SettingsUpdate`/`OnboardingComplete` to `internal/desktop/settings.go`, `cmd/umbral-desktop/fyneapp/bridge_iface.go`, and `workspace_test.go`.
- **REQ:** REQ-CFG-005, REQ-CFG-006
- **Files:** `internal/desktop/settings.go`, `cmd/umbral-desktop/fyneapp/{bridge_iface.go,workspace_test.go}`
- **Depends on:** T-CFG-05
- **Done:** `go test -race ./internal/desktop/...` and `scripts/desktop_imports.sh` pass.

### [x] 2026-12-12 T-CFG-08 · Umbral Desktop categorized full-schema Settings UI (`/settings`)
- **What:** Folded from `changes/_archive/2026-12-settings-and-onboarding/tasks.md`: upgrade Desktop Settings with categorized accordion covering Models & Routing (live), Agents & Harness (restart), Semantic Index & Active AI (restart + Art. 4 warning), and Security/Storage/Advanced, plus EN/ES localization, `/settings`, Command Palette entry, and Run Setup Wizard action.
- **REQ:** REQ-CFG-006
- **Files:** `cmd/umbral-desktop/fyneapp/{settings.go,settings_categories.go,settings_full_test.go,i18n.go,app.go,threads.go}`
- **Depends on:** T-CFG-07
- **Done:** `TestDesktopFullSettingsCategoriesSaveAndRestartBadges_REQ_CFG_006` passes under `-race`.

### [x] 2026-12-12 T-CFG-09 · Umbral Desktop 5-step Onboarding Wizard modal (`/onboarding`)
- **What:** Folded from `changes/_archive/2026-12-settings-and-onboarding/tasks.md`: implement 5-step Fyne Onboarding modal with Ollama discovery, OS Keyring-only API keys, secret-free review, Skip/Esc dismissal, `--no-onboarding` / `UMBRAL_NO_ONBOARDING` / `UMBRAL_DESKTOP_SMOKE` suppression, `/onboarding`, and Command Palette entry.
- **REQ:** REQ-ONB-001, REQ-ONB-002, REQ-ONB-003
- **Files:** `cmd/umbral-desktop/fyneapp/{onboarding.go,onboarding_test.go,app.go,threads.go,i18n.go}`, `cmd/umbral-desktop/main.go`
- **Depends on:** T-CFG-07, T-CFG-08
- **Done:** `TestDesktopOnboardingWizardCompletionAndSkip_REQ_ONB_001`, `TestOnboardingCompletionPersistsAndNeverWritesSecrets_REQ_ONB_002`, and `TestOnboardingSkipAndHeadlessDismissal_REQ_ONB_003` pass under `-race`.

### [x] 2026-12-12 T-CFG-10 · Umbral Code 5-step Onboarding Wizard overlay (`/onboarding`)
- **What:** Folded from `changes/_archive/2026-12-settings-and-onboarding/tasks.md`: add `SettingsClient` port & daemon adapter and keyboard-first 5-step Onboarding overlay in Umbral Code with masked Keyring-only API key input, Ollama quick-select, auto-open on first run, `--no-onboarding` / `UMBRAL_NO_ONBOARDING` suppression, `/onboarding`, and Command Palette entry.
- **REQ:** REQ-ONB-001, REQ-ONB-002, REQ-ONB-003
- **Files:** `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/settings.go`, `internal/tui/{onboarding.go,onboarding_test.go,agent.go,agents_manager.go,model.go,palette.go,context_view.go}`, `cmd/umbral-code/main.go`
- **Depends on:** T-CFG-05
- **Done:** `TestUmbralCodeOnboardingWizardCompleteAndSkip_REQ_ONB_001` passes under `-race`.

### [x] 2026-12-12 T-CFG-11 · Umbral Code interactive `/settings` overlay
- **What:** Folded from `changes/_archive/2026-12-settings-and-onboarding/tasks.md`: implement categorized `/settings` interactive overlay in Umbral Code (Appearance, Models & Routing, Agents & Harness, Index & Active AI, Security & Advanced) with inline validation, live vs. restart notices, Art. 4/5 warnings, jump to `/onboarding`, and Command Palette entry.
- **REQ:** REQ-CFG-007
- **Files:** `internal/tui/{settings_view.go,settings_view_test.go,agents_manager.go,agent.go,model.go,palette.go,context_view.go}`
- **Depends on:** T-CFG-10
- **Done:** `TestUmbralCodeSettingsOverlayEditAndValidation_REQ_CFG_007` passes under `-race`.

### [x] 2026-12-12 T-CFG-12 · User docs, spec fold (`DD-041`), delta archive & full CI verification
- **What:** Folded from `changes/_archive/2026-12-settings-and-onboarding/tasks.md`: update `docs/user/{quickstart,tui-and-desktop}.md`, `docs/reference/{cli,configuration}.md`, and `assets/skills/umbral-core-guide/`, fold `DD-041`, `REQ-CFG-004`…`007`, `REQ-ONB-001`…`003`, and `T-CFG-04`…`12` into ratified `specs/`, archive delta under `changes/_archive/2026-12-settings-and-onboarding/`, rebuild local binaries, and verify full CI green.
- **REQ:** Art. 1, Art. 2, Art. 9
- **Files:** `docs/**`, `assets/skills/umbral-core-guide/*`, `specs/**`
- **Depends on:** T-CFG-04 … T-CFG-11
- **Done:** Full CI green across all gates.

### [x] 2026-12-13 T-MTB-01 · `pane.resize` layout ratio persistence & JSON-RPC v1.83 §5.6
- **What:** Folded from `changes/_archive/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/tasks.md`: `ResizePane` (`0.1..0.9`), `tabs.layout_json` update, `layout.updated` event, and `pane.resize` JSON-RPC v1.83 §5.6.
- **REQ:** REQ-WS-012
- **Files:** `internal/workspaces/{domain/layout.go,ports/ports.go,adapters/treestore/panes.go,service.go,integration/layout_test.go}`, `internal/api/{workspaces.go,system.go,workspaces_wire_test.go}`, `specs/api/umbral-daemon-api-v1.md`
- **Done:** `TestPaneResizePersistsRatioAndRejectsOutOfRange_REQ_WS_012` passes under `-race`.

### [x] 2026-12-13 T-MTB-02 · Migration `0022_thread_panes.sql`, 1:N `thread_panes`, `pinned`, dynamic auto-title & `thread.delete` (API v1.83 §5.65)
- **What:** Folded from `changes/_archive/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/tasks.md`: `0022_thread_panes.sql`, 1:N `thread_panes`, `thread.panes.list|attach|detach` (`userOnly`), `thread.delete` (`userOnly`), `pinned`, dynamic auto-title, `Thread.AgentSessionID`, `pane.move`/`pane.close` hooks, and `thread.updated`/`thread.deleted`/`thread.panes_changed`.
- **REQ:** REQ-ORC-006, REQ-ORC-007
- **Files:** `internal/store/migrations/0022_thread_panes.sql`, `specs/data-model/umbral-schema.md`, `internal/sessions/interact.go`, `internal/agents/{domain/thread.go,ports/,adapters/threadstore/,panes.go,runtime.go}`, `internal/api/{threads.go,notify.go,schema.go,agentpeer_wire_test.go}`, `cmd/umbrald/main.go`
- **Done:** `TestThreadPaneBindingsMultiTerminalUserOnlyMoveAndCascade_REQ_ORC_006` and `TestThreadDynamicAutoTitlePinRenameAndDelete_REQ_ORC_007` pass under `-race`.

### [x] 2026-12-13 T-MTB-03 · Confined `read_pane` built-in agent tool & bound-pane context manifest
- **What:** Folded from `changes/_archive/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/tasks.md`: `PaneReader` port, confined redacted always-tainted `read_pane` tool, and `<bound_terminals>` system prompt manifest.
- **REQ:** REQ-AGT-019
- **Files:** `internal/tools/ports/tool.go`, `internal/tools/adapters/builtin/{builtin.go,readpane.go,readpane_test.go}`, `internal/context/domain/{prompt.go,templates/system.tmpl}`, `internal/agents/workspace_context.go`, `cmd/umbrald/{agents.go,main.go}`
- **Done:** `TestReadPaneToolConfinedToBoundPanesRedactedAndTainted_REQ_AGT_019` passes under `-race`.

### [x] 2026-12-13 T-MTB-04 · CLI parity: `umb pane resize`, `umb thread panes` & `umb thread delete`
- **What:** Folded from `changes/_archive/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/tasks.md`: `umb pane resize`, `umb thread create --pane`, `umb thread panes list|attach|detach`, and `umb thread delete` with `--json` and `REQ-SEC-035` sanitized output.
- **REQ:** REQ-CLI-013
- **Files:** `cmd/umb/{workspace.go,thread.go,thread_panes_test.go}`
- **Done:** `TestUmbPaneResizeAndThreadPanesCLI_REQ_CLI_013` passes under `-race`.

### [x] 2026-12-13 T-MTB-05 · Typed Desktop Bridge methods for tabs, `pane.resize`, `thread.panes.*`, pin/rename & `thread.delete`
- **What:** Folded from `changes/_archive/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/tasks.md`: typed `internal/desktop/panes.go` bridge methods and `BridgeClient` / `fakeBridge` parity.
- **REQ:** REQ-WS-012, REQ-ORC-006, REQ-ORC-007
- **Files:** `internal/desktop/{panes.go,panes_test.go,threads.go}`, `cmd/umbral-desktop/fyneapp/{bridge_iface.go,workspace_test.go}`
- **Done:** `go test -race ./internal/desktop/...` and `scripts/desktop_imports.sh` pass.

### [x] 2026-12-13 T-MTB-06 · Umbral Desktop Horizontal Terminal Tab Bar, Left Workspaces Rail UX & Tab Shortcuts
- **What:** Folded from `changes/_archive/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/tasks.md`: persistent `TerminalTabBar` above `panesHost`, compact `Workspaces` rail with `⋮` menu & `+ New Workspace` dialog, and tab shortcuts.
- **REQ:** REQ-DSK-018
- **Files:** `cmd/umbral-desktop/fyneapp/{tabbar.go,tabbar_test.go,workspace.go,app.go,i18n.go}`
- **Done:** `TestDesktopTerminalTabBarCreateSwitchRenameCloseAndShortcuts_REQ_DSK_018` passes under `-race`.

### [x] 2026-12-13 T-MTB-07 · Umbral Desktop Enhanced Horizontal/Vertical Splits, Focus Border & Divider Persistence
- **What:** Folded from `changes/_archive/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/tasks.md`: labeled `Split H` / `Split V` buttons, accent focus strip, spatial focus shortcuts (`Ctrl+Alt+Arrows`), Command Palette actions, and debounced `pane.resize` persistence.
- **REQ:** REQ-DSK-019
- **Files:** `cmd/umbral-desktop/main.go`, `cmd/umbral-desktop/fyneapp/{workspace.go,splits_test.go,app.go,tabbar.go}`
- **Done:** `TestDesktopHorizontalVerticalSplitsFocusAndRatioPersistence_REQ_DSK_019` passes under `-race`.

### [x] 2026-12-13 T-MTB-08 · Umbral Desktop 1:N Thread ↔ Terminal(s) Binding UI, Live Agent Terminal Split, Chronological Thread Grouping, `⋮` Actions & Dynamic Titles
- **What:** Folded from `changes/_archive/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/tasks.md`: Pinned + chronological execution-date groups (EN/ES), dynamic title + compact ID, `⋮` Pin/Rename/Delete menu, `Workspace | Tab | Pane` filter, auto-bind on `New thread`, Bound Terminals chip bar + multi-select picker + pane-header `🔗` toggle + `/terminals`, and Live Agent Terminal split viewer (`Take Over` / `Hand Back`).
- **REQ:** REQ-DSK-020, REQ-DSK-021
- **Files:** `cmd/umbral-desktop/fyneapp/{thread_panes.go,thread_panes_test.go,threads.go,workspace.go,app.go,i18n.go,usage.go}`
- **Done:** `TestDesktopThreadMultiTerminalBindingFilterAndJump_REQ_DSK_020` and `TestDesktopThreadDateGroupingPinRenameDeleteAndDynamicTitle_REQ_DSK_021` pass under `-race`.

### [x] 2026-12-13 T-MTB-09 · Real-daemon integration test for multi-tab, H/V splits, 1:N bindings & `read_pane`
- **What:** Folded from `changes/_archive/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/tasks.md`: real-daemon E2E test covering multi-tab creation/rename, H/V splits, `pane.resize` persistence, 1:N cross-tab thread bindings, scope filters, pin/rename/delete, and `pane.close` cascade cleanup.
- **REQ:** REQ-WS-012, REQ-ORC-006, REQ-AGT-019
- **Files:** `cmd/umbrald/thread_panes_e2e_test.go`
- **Done:** `TestMultiTabSplitsAndThreadPaneBindingsEndToEnd_REQ_ORC_006` passes under `-race`.

### [x] 2026-12-13 T-MTB-10 · User docs, `umbral-core-guide` skill, spec fold (`DD-042`), delta archive & CI verification
- **What:** Folded from `changes/_archive/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/tasks.md`: updated `docs/user/tui-and-desktop.md`, `docs/reference/cli.md`, and `assets/skills/umbral-core-guide/`, folded `DD-042`, PRD §6.26 (`REQ-WS-012`, `REQ-ORC-006`, `REQ-ORC-007`, `REQ-AGT-019`, `REQ-DSK-018`…`021`, `REQ-CLI-013`), Schema v1.36, API v1.83, and `T-MTB-01`…`10` into ratified `specs/`, archived delta under `changes/_archive/2026-12-desktop-terminal-tabs-splits-and-thread-bindings/`, rebuilt local binaries, and verified full CI green.
- **REQ:** Art. 1, Art. 2, Art. 9
- **Files:** `docs/**`, `assets/skills/umbral-core-guide/*`, `specs/**`
- **Depends on:** T-MTB-01 … T-MTB-09
- **Done:** Full CI green across all gates.

### [x] 2026-12-13 T-RCM-01 · Chat history inline image thumbnails, modal lightbox & Save As
- **What:** Folded from `changes/_archive/2026-12-rich-chat-media-and-artifacts/tasks.md`: mapped `attachments` from `thread.get` and optimistic/queued sends onto `ThreadMessage`, stripped redundant `<attachment kind="image">` XML tags, rendered clickable `96×72` `canvas.Image` thumbnails beneath user messages (with missing-file chip fallback), and added modal preview lightbox with **Save as…**.
- **REQ:** REQ-DSK-022
- **Files:** `cmd/umbral-desktop/fyneapp/{threads.go,media_lightbox.go,chat_rich_media_test.go}`
- **Depends on:** Delta `2026-12-rich-chat-media-and-artifacts` approval
- **Done:** `TestDesktopChatHistoryImageThumbnailsAndLightbox_REQ_DSK_022` passes under `-race`.

### [x] 2026-12-13 T-RCM-02 · Markdown rendering for assistant & system chat messages (raw Markdown Copy preserved)
- **What:** Rendered `assistant` and `system_note` rows in `ThreadsView` via `widget.NewRichTextFromMarkdown` (`TextWrapWord`), keeping **Copy** bound to the exact unmodified raw Markdown source.
- **REQ:** REQ-DSK-022
- **Files:** `cmd/umbral-desktop/fyneapp/{threads.go,chat_rich_media_test.go}`
- **Depends on:** T-RCM-01
- **Done:** `TestDesktopChatMarkdownRenderPreservesRawCopy_REQ_DSK_022` passes under `-race`.

### [x] 2026-12-13 T-RCM-03 · Validated `audio` & `video` attachments in context domain, local reader & JSON-RPC v1.84
- **What:** Added `KindAudio`/`KindVideo` magic-byte sniffers (`SniffAudioMIME`, `SniffVideoMIME`) and bounds (`20 MiB`/2 audio, `32 MiB`/1 video, `40 MiB` combined) in `internal/context`, local regular-file readers, and `thread.send` wire validation with `REQ-SEC-031` confinement.
- **REQ:** REQ-CTX-010
- **Files:** `internal/context/{domain/attachment.go,domain/media_attachment_test.go,adapters/local/local.go}`, `internal/api/{threads.go,threads_wire_test.go}`
- **Depends on:** Delta approval
- **Done:** `TestAudioAndVideoAttachmentSniffingBoundsAndWire_REQ_CTX_010` and `TestThreadSendAudioAndVideoWireValidation_REQ_CTX_010` pass under `-race`.

### [x] 2026-12-13 T-RCM-04 · Multimodal `MediaPart` gateway forwarding (`fantasy.FilePart`) & provider capability disclosure
- **What:** Added `MediaPart` & `Message.Media` to `internal/llmgw/domain`, forwarded via `fantasy.FilePart` in `fantasyconv`, wired `turnMedia` in `internal/agents`, and added fail-fast `ProviderSupportsMedia` capability disclosure for unsupported providers/models.
- **REQ:** REQ-LLM-012
- **Files:** `internal/llmgw/{domain/stream.go,adapters/fantasyconv/fantasyconv.go,adapters/fantasyconv/fantasyconv_media_test.go}`, `internal/agents/{runtime.go,turn.go,subagent.go,workspace_context.go,media_turn_test.go}`
- **Depends on:** T-RCM-03
- **Done:** `TestMultimodalMediaForwardingToFantasyFileParts_REQ_LLM_012` and `TestMultimodalMediaForwardingAndUnsupportedModelDisclosure_REQ_LLM_012` pass under `-race`.

### [x] 2026-12-13 T-RCM-05 · Cross-platform no-CGo `VoiceRecorder`, inline `AudioPlayer` & `VideoPoster` helpers for Desktop
- **What:** Added runtime-detected zero-CGo `VoiceRecorder` (16 kHz mono WAV), single-active `AudioPlayer` with pure-Go WAV duration parser, cached `ffmpeg` poster extractor (`-protocol_whitelist file,pipe`), and `ffplay`/OS player launcher.
- **REQ:** REQ-DSK-023
- **Files:** `cmd/umbral-desktop/fyneapp/{media_audio.go,media_video.go,media_av_test.go}`
- **Depends on:** T-RCM-02
- **Done:** `TestDesktopVoiceRecorderAudioPlayerAndVideoPoster_REQ_DSK_023` passes under `-race`.

### [x] 2026-12-13 T-RCM-06 · Desktop composer `🎙` voice recording, audio/video attach & inline chat media cards
- **What:** Wired Audio/Video pickers (`+ Add Context`, Drag & Drop, clipboard URI), composer `🎙` voice recorder (live timer, Stop, Cancel), inline audio playback cards, video poster cards with **Play** & **Save as…**, and shutdown cleanup (`StopMedia`).
- **REQ:** REQ-DSK-023
- **Files:** `cmd/umbral-desktop/{main.go,fyneapp/{context_composer.go,dnd.go,clipboard_paste.go,i18n.go,media_lightbox.go,threads.go,media_av_test.go,ux_test.go}}`
- **Depends on:** T-RCM-04, T-RCM-05
- **Done:** `TestDesktopChatVoiceNoteAudioPlaybackAndVideoPosterCard_REQ_DSK_023` passes under `-race`.

### [x] 2026-12-13 T-RCM-07 · Migration `0023_thread_artifacts.sql`, `publish_artifact` built-in tool, API v1.84 §5.66 & prompt guidance
- **What:** Added migration `0023_thread_artifacts.sql` (Schema v1.37), `domain.Artifact`, `threadstore` CRUD, confined `publish_artifact` tool (`internal/tools/adapters/builtin/artifact.go`), immutable `0600` storage + SHA-256 + cascade delete, `thread.artifacts.list`/`thread.get` `artifacts`/`thread.artifact_created` (API v1.84 §5.66), and `system.tmpl` deliverable guidance.
- **REQ:** REQ-AGT-020
- **Files:** `internal/store/migrations/0023_thread_artifacts.sql`, `specs/{data-model/umbral-schema.md,api/umbral-daemon-api-v1.md}`, `internal/agents/`, `internal/tools/`, `internal/context/domain/templates/system.tmpl`, `internal/api/`, `cmd/umbrald/agents.go`
- **Depends on:** T-RCM-03
- **Done:** `TestPublishArtifactConfinementPersistenceAndCascade_REQ_AGT_020` and `TestPublishArtifactBuiltInTool_REQ_AGT_020` pass under `-race`.

### [x] 2026-12-13 T-RCM-08 · Desktop Artifact cards & collapsible `Artifacts (N)` tray + CLI `umb thread artifacts` parity
- **What:** Added `Bridge.ThreadArtifactsList`, Desktop inline artifact cards + collapsible `Artifacts (N)` tray with confined **Open** & **Download / Save as…** and live `thread.artifact_created` updates, plus `umb thread artifacts list|export` and `--audio`/`--video` CLI flags.
- **REQ:** REQ-DSK-024, REQ-CLI-014
- **Files:** `internal/desktop/artifacts.go`, `cmd/umbral-desktop/fyneapp/{artifacts.go,artifacts_test.go,threads.go,app.go,bridge_iface.go,workspace_test.go}`, `cmd/umb/{ai.go,thread.go,artifacts_test.go}`
- **Depends on:** T-RCM-06, T-RCM-07
- **Done:** `TestDesktopArtifactCardsOpenAndSaveAs_REQ_DSK_024` and `TestUmbThreadArtifactsAndMediaCLI_REQ_CLI_014` pass under `-race`.

### [x] 2026-12-13 T-RCM-09 · Real-daemon E2E test for multimodal audio/video & downloadable thread artifacts
- **What:** Real-daemon JSON-RPC E2E test covering multimodal audio/video forwarding on Gemini, fail-fast refusal on Anthropic, `publish_artifact` traversal rejection + immutable copy survival, `thread.artifacts.list`/`thread.get`/`thread.artifact_created`, and cascade cleanup on `thread.delete`.
- **REQ:** REQ-CTX-010, REQ-LLM-012, REQ-AGT-020
- **Files:** `cmd/umbrald/rich_media_artifacts_e2e_test.go`
- **Depends on:** T-RCM-07, T-RCM-08
- **Done:** `TestRichMediaAndThreadArtifactsEndToEnd_REQ_AGT_020` passes under `-race`.

### [x] 2026-12-13 T-RCM-10 · User docs, `umbral-core-guide` skill, spec fold (`DD-043`), delta archive & CI verification
- **What:** Folded `DD-043`, PRD §6.27 (`REQ-DSK-022`…`024`, `REQ-CTX-010`, `REQ-LLM-012`, `REQ-AGT-020`, `REQ-CLI-014`), Schema v1.37, API v1.84, and `T-RCM-01`…`10` into ratified `specs/`, updated `docs/user/tui-and-desktop.md`, `docs/reference/cli.md`, and `assets/skills/umbral-core-guide/`, archived delta under `changes/_archive/2026-12-rich-chat-media-and-artifacts/`, rebuilt local binaries, and verified full CI green.
- **REQ:** Art. 1, Art. 2, Art. 9
- **Files:** `docs/**`, `assets/skills/umbral-core-guide/*`, `specs/**`
- **Depends on:** T-RCM-01 … T-RCM-09
- **Done:** Full CI green across all gates.

### [x] 2026-12-27 T-UMD-01 · Umbral Code launch CWD inheritance, full-screen `SHELL`/`AGENT`/`SETUP` modes, persistent fixed header & shell scrollback/mouse copy-paste
- **What:** Folded from `changes/_archive/2026-12-tui-unified-modes/delta.md` (`DD-044`): pass caller CWD (`os.Getwd()` / `-cwd`) from `cmd/umbral-code` through `tui/ports` and `daemon` adapter into `session.create`, replace the side-by-side agent column with full-screen `SHELL` / `AGENT` / tabbed `SETUP` modes in the same terminal, anchor a permanent viewport-clamped compact top header across all modes, wire `libghostty` viewport scrollback in `internal/tui/adapters/ghosttyvt/screen.go`, and add in-app mouse wheel scrolling, left-drag selection/clipboard copy, right/middle-click paste, and clickable header mode/tab navigation.
- **REQ:** REQ-TUI-014
- **Files:** `cmd/umbral-code/main.go`, `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/daemon.go`, `internal/tui/adapters/ghosttyvt/screen.go`, `internal/tui/{model.go,commands.go,update.go,agent.go,style.go,setup_mode.go,mouse.go,unified_modes_test.go}`
- **Depends on:** Delta `2026-12-tui-unified-modes` approval
- **Done:** `TestUmbralCodeUnifiedModesCWDHeaderScrollAndMouseCopyPaste_REQ_TUI_014` passes under `-race` along with full `internal/tui` suite, `task specs`, `task lint`, and `task arch`.

### [x] 2026-12-27 T-UMD-02 · Per-provider role routing (`plan`/`code`/`fast`) & declarative agent `.md` defaults/materialization
- **What:** Folded from `changes/_archive/2026-12-provider-role-routing-and-agent-files/delta.md` (`DD-045`): add `[providers.roles]` (`plan`, `code`, `fast`) to `models.toml` + `llmgw.Router.ResolveProviderRole` with provider-family catalog heuristics (`google`, `anthropic`, `openai`, `xai`, `openrouter`, `ollama`), add `[agents] default_profile` & `default_subagent_profile` to `config.toml` + `internal/agents` provider-scoped role resolution across primary threads and `delegate_subagent`, and expose file paths, default-profile selection, and built-in `.md` materialization in `umbral-code` and `umbral-desktop`.
- **REQ:** REQ-LLM-013, REQ-AGP-007
- **Files:** `internal/config/{models.schema.json,models.go,models_write.go,settings.go,settings_write.go}`, `internal/llmgw/{roles.go,router.go}`, `internal/agents/{profiles.go,runtime.go,subagent.go,ports/ports.go}`, `cmd/umbrald/{gateway.go,agents.go,settings.go,main.go}`, `internal/api/settings.go`, `internal/tui/{agents_manager.go,settings_view.go,agent.go,ports/ports.go,adapters/daemon/settings.go}`, `internal/desktop/{agents_view.go,settings_view.go}`
- **Depends on:** Delta `2026-12-provider-role-routing-and-agent-files` approval
- **Done:** `TestProviderRoleRoutingAndHeuristics_REQ_LLM_013`, `TestSubagentUsesProviderCodeModelWhileOrchestratorUsesPlan_REQ_LLM_013`, and `TestDefaultAgentProfilesAndMarkdownMaterialization_REQ_AGP_007` pass under `-race`, plus `task specs`, `task lint`, and `task arch`.

### [x] 2026-12-28 T-UMD-03 · Autonomous context continuation (Auto-Fork), live agent budget settings & `/fork` attachment dedup
- **What:** Folded from `changes/_archive/2026-12-auto-continue-fork/delta.md` (`DD-046`): add live `[agents] auto_continue`, `auto_continue_max_hops` (`1..10`, default `3`), and live `default_budget_tokens` / `compact_threshold_tokens` across `internal/config`, `internal/api`, and `cmd/umbrald`; implement `Runtime.maybeAutoContinue` with structured memory-handoff checkpoints, hop cap, cumulative ancestor-chain USD cost-cap guardrail, taint propagation, and `thread.auto_continued` notification; wire auto-follow, `/autocontinue`, Settings UI, and `/fork` attachment echo deduplication in `umbral-code` and `umbral-desktop`.
- **REQ:** REQ-HRN-009
- **Files:** `internal/config/{settings.go,settings_write.go}`, `internal/agents/{autocontinue.go,autocontinue_test.go,runtime.go,turn.go,ports/events.go}`, `internal/api/{notify.go,schema.go,settings.go,threads.go}`, `cmd/umbrald/{agents.go,main.go,settings.go}`, `internal/tui/{agent.go,mode_budget.go,resume.go,settings_view.go,update.go,ports/ports.go,adapters/daemon/daemon.go}`, `internal/desktop/{settings.go,events.go}`, `cmd/umbral-desktop/fyneapp/{settings_categories.go,threads.go}`
- **Depends on:** Delta `2026-12-auto-continue-fork` approval
- **Done:** `TestAutoContinueForksWithMemoryHandoffAndGuardrails_REQ_HRN_009` and TUI/Desktop auto-continue tests pass under `-race`, plus `task specs`, `task schema`, `task lint`, and `task arch`.

### [x] 2026-12-29 T-UMD-04 · Per-project provider & model routing overrides (`.umbral/models.local.toml` / `.umbral/models.toml`)
- **What:** Folded from `changes/_archive/2026-12-project-models-config/delta.md` (`DD-047`): add pure-domain `llmgw/domain.ProjectRouting` + `WithProjectRouting(ctx, pr)`, symlink-jailed secret-refusing `config.LoadProjectModels` / `SaveProjectModels` / `ResetProjectModels`, per-call project routing in `llmgw.Router` (`Stream`, `Available`, `Window`, `Local`, `ResolveProviderRole`) respecting global `offline = true`, `agents.Runtime` wiring per `thread.Cwd`, JSON-RPC `config.project.get` / `config.project.update` (`userOnly`, API v1.85 §5.67), `umb config project show|init|reset`, and `/project` + startup model detection in `umbral-code`.
- **REQ:** REQ-CFG-008
- **Files:** `internal/llmgw/domain/project.go`, `internal/config/{project_models.go,project_models_test.go}`, `internal/llmgw/{router.go,policy.go,roles.go,project_routing_test.go}`, `internal/agents/{runtime.go,turn.go,subagent.go,compact.go,context_inspect.go,autocontinue.go}`, `internal/api/{settings.go,project_models.go,project_models_test.go,agentpeer_wire_test.go}`, `cmd/umbrald/agents.go`, `cmd/umb/{provider.go,config_project.go}`, `internal/tui/{agent.go,model.go,models.go,project_models.go,style.go,unified_modes_test.go,ports/ports.go,adapters/daemon/daemon.go}`
- **Depends on:** Delta `2026-12-project-models-config` approval
- **Done:** `TestProjectModelsLoadSaveAndSecurityGuardrails_REQ_CFG_008`, `TestRouterAndAgentsUseIsolatedProjectModels_REQ_CFG_008`, `TestConfigProjectModelsWire_REQ_CFG_008`, and `TestProjectModelsSlashAndStartupOverride_REQ_CFG_008` pass under `-race`, plus `task specs`, `task schema`, `task lint`, and `task arch`.

## Traceability matrix (hardening)

| REQ | Tasks | Verification |
|---|---|---|
| REQ-PKG-001 | T-PKG-01, T-PKG-03, T-PKG-07 | `icons` job; the `deb` job's `packaging/deb/check.sh` (`dpkg -c`, each file compared with the kit), `check_selftest.sh` and `smoke.sh`; the `archives` job's `packaging/tar/check.sh` (step 2) and `check_selftest.sh` |
| REQ-PKG-002 | T-PKG-02, T-PKG-03, T-PKG-07 | `desktop-file-validate`, on the kit's file and on the packaged one; the Linux archive's `.desktop` compared byte for byte with the kit's by `packaging/tar/check.sh` |
| REQ-PKG-003 | T-PKG-02, T-PKG-03 | `.desktop` review in CI; `packaging/deb/check.sh` step 3 on the packaged file |
| REQ-PKG-006 | T-PKG-01 | the `icons` job regenerates the kit with `build.py` and compares byte for byte, rendered images pixel for pixel within two levels (delta `2026-10-icons-render-tolerance`); checksums alone would pass a source edit committed with its new checksum |
| REQ-PKG-009 | T-REL-03 | the release workflow's own verification step (`sha256sum -c SHA256SUMS`, both attestations of each package), added by T-REL-03; and its first tagged run, checked by hand on a download |
| REQ-TUI-001, 002, 003, 004 | T-REL-02 (walk) | `docs/qa/f1-tui.md`; the harness tests are F1's |
| REQ-SEC-011, REQ-SEC-013 | T-HRD-01 (the key) | TestTheEmbeddedSeedCarriesTheProjectKey_REQ_SEC_011 (the seed, its `.pub` file and the README agree); TestTheSeededDaemonRefusesABundleSignedByAnotherKey_REQ_SEC_013 and `scripts/verify_rule_signing.sh --negative-only` (negative half); at the close, `scripts/verify_rule_signing.sh <rules.json> <rules.json.sig>` with a bundle signed offline by the project key |
| REQ-SEC-021 | T-PQC-01 | TestPQCTLSConfigPrefersX25519MLKEM768_REQ_SEC_021 |
| REQ-SEC-022 | T-PQC-02 | TestHybridEd25519MLDSA65BundleSignAndVerify_REQ_SEC_022, TestRulesignPQCHybridKeygenSignVerify_REQ_SEC_022 |
| REQ-SEC-023 | T-PQC-03 | TestAlgorithmAgileDigestsConstantTimeVerify_REQ_SEC_023 |
| REQ-SEC-024 | T-PQC-04 | TestHybridMLKEM768X25519EnvelopeRoundTripAndTamperRejection_REQ_SEC_024 |
| REQ-SEC-025 | T-HRD-42 | TestProtectedWritesCoverStateRuntimeAndHomeSecrets_REQ_SEC_025, TestAgentWriteCannotTargetUmbraldStateOrHomeSecrets_REQ_SEC_025 |
| REQ-SEC-026 | T-HRD-43 | TestConfinedProcessCannotAccessDaemonSocketsOrToken_REQ_SEC_026 |
| REQ-SEC-027 | T-HRD-44 | TestUnaskedWriteFSBlocksGitControlFiles_REQ_SEC_027 |
| REQ-SEC-028 | T-HRD-45 | TestWorktreeAndThreadCreateGitIgnoresRepoHooksAndFilters_REQ_SEC_028 |
| REQ-SEC-029 | T-HRD-46 | TestHostedACPThreadWithoutWorktreeCannotAutoWriteUnconfined_REQ_SEC_029 |
| REQ-SEC-030 | T-HRD-47 | TestPeerCannotSpoofForeignPaneStateOrNotification_REQ_SEC_030 |
| REQ-SEC-031 | T-HRD-48 | TestAgentTerminalThreadSendAttachmentsBoundedAndTainted_REQ_SEC_031 |
| REQ-SEC-032 | T-HRD-49 | TestSessionAndPluginEnvCWDRejectInjectionVars_REQ_SEC_032 |
| REQ-SEC-033 | T-HRD-50 | TestMCPToolArgsCanonicalizedAndSanitizedForApproval_REQ_SEC_033 |
| REQ-SEC-034 | T-HRD-51 | TestBlockMetadataAndRunCommandOutputTaintedInContext_REQ_SEC_034 |
| REQ-SEC-035 | T-HRD-52 | TestUmbCLISanitizesTerminalOutputEscapesAndBidi_REQ_SEC_035 |
| REQ-SEC-036 | T-HRD-53 | TestWindowsPipeSDDLAndOwnerSIDEnforcement_REQ_SEC_036 |
| REQ-SEC-037 | T-HRD-54 | TestConfigReloadEnforcesSizePermissionsAndAtomicRollback_REQ_SEC_037 |
| REQ-SEC-038 | T-HRD-55 | TestOpenRouterAdapterRedirectSafetyAndAtomicCatalogCache_REQ_SEC_038 |
| REQ-OBS-006 | T-UX-01, T-UX-02 | TestUsageSummaryAggregatesByProviderAndModel_REQ_OBS_006, TestTUIAndDesktopUsageViewsRenderProviderBreakdown_REQ_OBS_006 |
| REQ-DSK-006 | T-UX-03 | TestDesktopThemePresetsAndCustomAccentPersist_REQ_DSK_006 |
| REQ-DSK-007 | T-UX-04 | TestDesktopLanguageSwitchingUpdatesUIAndPersists_REQ_DSK_007 |
| REQ-DSK-008 | T-UX-05 | TestDesktopLeftSidebarCollapseToggleAndPersistence_REQ_DSK_008 |
| REQ-CFG-001 | T-CFG-01 | TestConfigVersioningLocalOnlyAllowlistAndZeroSecrets_REQ_CFG_001 |
| REQ-CFG-002 | T-CFG-02 | TestConfigVersioningRPCAndUserOnlyRollback_REQ_CFG_002 |
| REQ-CFG-003 | T-CFG-03 | TestAgentConfigToolsInspectAndProposeWithSnapshots_REQ_CFG_003 |
| REQ-SBX-010 | T-SBX-01 | TestOnDemandSandboxAndTaintEscalation_REQ_SBX_010 |
| REQ-SBX-011 | T-SBX-01 | TestTaintedTurnEscalatesRunCommandToSandbox_REQ_SBX_011 |
| REQ-SBX-012 | T-SBX-02 | TestWindowsSandboxAdapterStatusAndLimits_REQ_SBX_012 |
| REQ-SBX-013 | T-SBX-03 | TestQEMUMicroVMSandboxArgsIsolationAndFailClosed_REQ_SBX_013 |
| REQ-WS-009 | T-MW-01, T-MW-02 | TestWorkspaceContextCRUDAndCascade_REQ_WS_009 |
| REQ-WS-010 | T-MW-02 | TestWorkspaceContextRejectsProtectedAndAgentPeers_REQ_WS_010 |
| REQ-WS-011 | T-MW-03, T-MW-09 | TestMultiRootPolicyAndRunCommandAcrossRepos_REQ_WS_011, TestMultiRepoWorkspaceEndToEnd_REQ_WS_011 |
| REQ-CTX-006 | T-MW-04 | TestWorkspaceRootsContextManifestGathering_REQ_CTX_006 |
| REQ-CTX-007 | T-MW-05 | TestImageAttachmentValidationAndBounds_REQ_CTX_007 |
| REQ-LLM-011 | T-MW-06, T-MW-09 | TestMultimodalImageEncodingAndVisionRouting_REQ_LLM_011 |
| REQ-DSK-009 | T-MW-07, T-MW-09 | TestDesktopAddContextMenuFoldersFilesImages_REQ_DSK_009 |
| REQ-TUI-006 | T-MW-08, T-MW-09 | TestTUIAddContextOverlayFoldersFilesImages_REQ_TUI_006 |
| REQ-CLI-011 | T-ABT-01 | TestUmbAboutCommand_REQ_CLI_011 |
| REQ-DSK-010 | T-ABT-02 | TestDesktopAboutDialogOnLogoClick_REQ_DSK_010 |
| REQ-TUI-007 | T-ABT-02 | TestTUIAboutOverlay_REQ_TUI_007 |
| REQ-SKL-008 | T-BSK-02, T-BSK-04 | TestBuiltinSkillsOverlayToggleAndTaint_REQ_SKL_008 |
| REQ-SKL-009 | T-BSK-03, T-BSK-04 | TestUmbSkillExportBuiltinsAndSlashSkill_REQ_SKL_009 |
| REQ-SKL-010 | T-BSK-01, T-BSK-04 | TestEmbeddedUmbralBaseSkillsValidateCleanly_REQ_SKL_010 |
| REQ-REC-001 | T-REC-01, T-REC-02, T-REC-04 | TestRecordingCapturesTerminalAndAgentRedacted_REQ_REC_001 |
| REQ-REC-002 | T-REC-02, T-REC-04 | TestRecordingStreamingRedactionAndSizeCap_REQ_REC_002 |
| REQ-REC-003 | T-REC-03, T-REC-04 | TestRecordingExportCastMarkdownJSONLBundle_REQ_REC_003, TestRecordingRPCUserOnlyAndCLI_REQ_REC_003 |
| REQ-REC-004 | T-REC-05, T-REC-06 | TestDesktopRecordingToggleAndManager_REQ_REC_004, TestTUIRecordingShortcutAndBadge_REQ_REC_004 |
| REQ-REC-005 | T-REC-01, T-REC-02 | TestRecordingsStoreCRUDAndOrphanFinalization_REQ_REC_005 |
| REQ-RMT-004 | T-SSH-01, T-SSH-02, T-SSH-04, T-SSH-05 | TestSSHHostValidationStoreAndConfigDiscovery_REQ_RMT_004, TestSSHStrictKnownHostsTOFUAndMITMRejection_REQ_RMT_004, TestSSHRPCUserOnlyAndExecutionTarget_REQ_RMT_004, TestUmbSSHCommands_REQ_RMT_004 |
| REQ-RMT-005 | T-SSH-02, T-SSH-04, T-SSH-08 | TestSSHPTYInteractiveResizeAndSignal_REQ_RMT_005 |
| REQ-RMT-006 | T-SSH-03, T-SSH-04, T-SSH-08 | TestSSHAgentToolsSecurityTaintAndEgress_REQ_RMT_006 |
| REQ-RMT-007 | T-SSH-03, T-SSH-04 | TestSSHDirectThreadRefusesFullAuto_REQ_RMT_007 |
| REQ-RMT-008 | T-SSH-06, T-SSH-07, T-SSH-08 | TestSSHRecordingAndAgentEndToEnd_REQ_RMT_008 |
| REQ-RMT-009 | T-SSH-01 | TestExecutionTargetValueObject_REQ_RMT_009 |
| REQ-DSK-011 | T-SSH-06 | TestDesktopExecutionTargetSelectorAndSSHBadge_REQ_DSK_011 |
| REQ-TUI-008 | T-SSH-07 | TestTUIExecutionTargetSelectorAndSSHBadge_REQ_TUI_008 |
| REQ-TUI-009 | T-RBD-01 | TestUmbralCodeBranding_REQ_TUI_009 |
| REQ-INT-007 | T-TUX-01, T-TUX-02 | TestParseOSC7501_REQ_INT_007, TestScannerExtractsOSC7501And94_REQ_INT_007, TestOSC7501UpdatesPaneAuthorityWithoutOverridingOwnAgent_REQ_INT_007 |
| REQ-INT-008 | T-TUX-01, T-TUX-02 | TestParseOSC94_REQ_INT_008, TestOSC94CoalescesAndPopulatesPaneProgress_REQ_INT_008 |
| REQ-DSK-012 | T-TUX-03 | TestDesktopCommandPaletteFuzzySearchAndExecute_REQ_DSK_012 |
| REQ-DSK-013 | T-TUX-04 | TestDesktopScrollbackSearchBlockJumpAndProgressBar_REQ_DSK_013 |
| REQ-DSK-014 | T-TUX-05 | TestDesktopSafeClosePromptsWhenRunning_REQ_DSK_014 |
| REQ-TUI-010 | T-TUX-06 | TestUmbralCodeCommandPalette_REQ_TUI_010 |
| REQ-TUI-011 | T-TUX-06 | TestUmbralCodeBlockAttachAndOSCBadges_REQ_TUI_011 |
| REQ-DSK-015 | T-TUX-07 | TestDesktopActivityModeUrgencyOrderingAndFocus_REQ_DSK_015 |
| REQ-TUI-012 | T-TUX-08 | TestUmbralCodeActivitySwitcher_REQ_TUI_012 |
| REQ-RMT-010 | T-TUX-09, T-TUX-11 | TestListeningTCPPortsDiscoveryAndCap_REQ_RMT_010 |
| REQ-RMT-011 | T-TUX-10, T-TUX-11 | TestSSHPortForwardLoopbackOnlyAndTeardown_REQ_RMT_011, TestSSHForwardRPCUserOnlyAndCLI_REQ_RMT_011, TestDesktopPortBadgesAndForwardTrigger_REQ_RMT_011 |
| REQ-DSK-016 | T-TUX-12 | TestDesktopDragAndDropAndInspectorModal_REQ_DSK_016 |
| REQ-CTX-008 | T-TUX-13 | TestInspectContextBreakdownCategoriesAndFiles_REQ_CTX_008, TestThreadContextRPCWire_REQ_CTX_008, TestUmbralCodeContextUsageOverlay_REQ_CTX_008, TestDesktopContextUsageModal_REQ_CTX_008 |
| REQ-SEC-005, REQ-SKL-005, REQ-CLI-008 | T-HRD-02 (decisions) | per decision |
| REQ-ORC-004 (hosted agents) | T-HRD-05 | TestAHostedAgentIsRefusedTheUsersMethods_REQ_ORC_004, TestAHostedAgentIsKnownByItsSession_REQ_ORC_004, TestAHostedAgentsExitEndsWhatItLeft_REQ_ORC_004, TestAReusedPidStaysListedForItsNewerAgent_REQ_ORC_004 |
| REQ-SEC-005, REQ-ACP-003 | T-HRD-06, T-HRD-07 | TestDestructiveEvasionsAsk_REQ_SEC_005, TestARunCommandEvasionAsks_REQ_SEC_005, TestAnACPExecuteEvasionAsks_REQ_ACP_003; TestDestructiveAlwaysAsk_REQ_SEC_005 (the new patterns) |
| REQ-SKL-005 | T-HRD-08, T-HRD-09 | TestSkillLoadRefusesAnEditedStoredCopy_REQ_SKL_005, TestSkillLoadServesACopyInstalledFromATarball_REQ_SKL_005; TestTheCatalogIsADelimitedThirdPartyBlock_REQ_SKL_005 |
| REQ-AGT-007 (zsh), REQ-AGT-003 | T-HRD-10 | TestAZshThreadKeepsAnUnterminatedLastLine_REQ_AGT_007, TestAZshThreadKeepsPromptSPOffUnderAFramework_REQ_AGT_007 |
| REQ-ACP-009, REQ-ACP-007 | T-HRD-11, T-HRD-12 | `TestTheManifestsFixedVariablesReachTheAgent_REQ_ACP_009`, `TestTheACPEnvironmentHoldsNoSecrets_REQ_ACP_009`; `TestAnACPThreadDisclosesItsTrafficAtCreation_REQ_ACP_007`, `TestAgentPanelSaysAHostedThreadIsUnobserved_REQ_ACP_007` |
| REQ-AGT-018, REQ-API-005, REQ-API-004, REQ-CLI-001 | T-HRD-03 | TestFetchUrlFollowsFiveRedirects_REQ_AGT_018; TestAPlainCutMatchesTheEncoder_REQ_API_005, TestAPlainCutEncodesAFewTimes_REQ_API_005 and the macOS job over repeated runs; `task schema`; TestAnUnboundedStreamKeepsEveryNotification_REQ_CLI_001 |
| REQ-API-006 | T-HRD-04 | TestASlowClientHoldsUpNoOtherClient_REQ_API_006, TestASlowClientIsClosedNotTrimmed_REQ_API_006 |
| REQ-ACP-006, REQ-ACP-008, REQ-ACP-009, REQ-FTU-003, REQ-AUT-004, REQ-RMT-001, REQ-RMT-002 (the tests' own reliability) | T-HRD-13 | TestAnACPAgentCrashEndsTheTurn_REQ_ACP_006, TestTheUsersGlobalAgentConfigIsNotRead_REQ_ACP_009, TestAProgramsUnenteredInputNeverJoinsTheNextLine_REQ_FTU_003, TestATimeoutCarriesTheLastState_REQ_AUT_004, TestAnAddedHostIsLinkedThroughItsForwardedSocket_REQ_RMT_001, TestADroppedRemoteLinkComesBackAndItsPanesResume_REQ_RMT_002, TestACancelKillsTheACPTerminalsFirst_REQ_ACP_008, TestATerminalStartedDuringACancelIsKilled_REQ_ACP_008, each over 50 runs at `-cpu 1,2,4` on Linux and green on the runners; TestAddAnswersConnectingHoweverFastTheLinkIs_REQ_RMT_001 and TestRunCommandReturnsWithTheShellAtItsPrompt_REQ_FTU_003 for the two product fixes |
| REQ-SBX-001 | T-HRD-15 | TestAConfinedProcessMakesNoLocalSocket_REQ_SBX_001, TestAHostedAgentWritesNothingInTheRepositorysGitDirectory_REQ_SBX_001, TestAConfinedProcessWritesOnlyInsideItsProfile_REQ_SBX_001, TestAConfinedProcessWritesItsDeviceFiles_REQ_SBX_001, TestAConfinedProcessWritesNothingInTheRepositorysGitDirectory_REQ_SBX_001, TestAProfileThatCannotBeAppliedRunsNothing_REQ_SBX_001, TestAHostedAgentIsLaunchedThroughTheSandbox_REQ_SBX_001, TestAHostedAgentIsConfinedByTheKernel_REQ_SBX_001 |
| REQ-SBX-002 | T-HRD-15 | TestALinkBesideADeniedDirectoryOpensNothing_REQ_SBX_002, TestAThreadWhoseDirectoryReachesUmbralsCannotBeConfined_REQ_SBX_002, TestAThreadWhoseDirectoryHoldsUmbralsDataIsNotLaunched_REQ_SBX_002, TestAnAgentIsVouchedOnlyItsOwnDirectories_REQ_SBX_002, TestAConfinedProcessCannotReadUmbralsDirectories_REQ_SBX_002, TestAnAgentsProfileWritesItsOwnAndDeniesUmbrals_REQ_SBX_002, TestAHostedAgentCannotReadUmbralsData_REQ_SBX_002 |
| REQ-SBX-003 | T-HRD-15 | TestTheAdapterSaysWhatItEnforces_REQ_SBX_003, TestTheSandboxOptOutIsSaid_REQ_SBX_003, TestAHostedThreadSaysWhetherItIsConfined_REQ_SBX_003, TestAgentPanelSaysWhetherAHostedThreadIsConfined_REQ_SBX_003, TestStatusSaysWhetherTheSandboxEnforces_REQ_SBX_003 |
| REQ-SBX-004 | T-HRD-15 | TestSandboxWriteRefusesWhatReachesAProtectedDirectory_REQ_SBX_004, TestTheSandboxSectionIsRead_REQ_SBX_004, TestASandboxWriteEntryThatReachesUmbralStopsTheDaemon_REQ_SBX_004 |
| REQ-SBX-005 | T-HRD-15 | the confined wording of TestAHostedThreadSaysWhetherItIsConfined_REQ_SBX_003 and TestAgentPanelSaysWhetherAHostedThreadIsConfined_REQ_SBX_003, which carry REQ_SBX_005's sentence |
| REQ-SBX-006 | T-HRD-17 | TestAFullAutoCommandIsBoundedByTheKernel_REQ_SBX_006, TestAThreadsShellIsReplacedWhenItsConfinementChanges_REQ_SBX_006, TestAShellThatCannotBeConfinedDoesNotRun_REQ_SBX_006, TestAReadEntryOpensOnlyWhatLiesInsideADeniedDirectory_REQ_SBX_006, TestAReadEntryIsReadAndNotWritten_REQ_SBX_006, TestAReadEntryIsReopenedForReadingOnly_REQ_SBX_006, TestAgentPanelSaysWhetherAFullAutoThreadIsConfined_REQ_SBX_006, TestAFullAutoCommandCannotSwitchItsConfinementOff_REQ_SBX_006, TestACommandCarriesItsTurnsFullAuto_REQ_SBX_006 |
| REQ-SBX-007 | T-HRD-21 | TestAHostedTerminalIsBoundedByTheKernelUnderFullAuto_REQ_SBX_007, TestAHostedTerminalIsConfinedUnderFullAuto_REQ_SBX_007, TestAHostedTerminalCarriesItsTurnsFullAuto_REQ_SBX_007, TestATerminalIsStartedOnItsTurnsReading_REQ_SBX_007, TestATerminalIsStartedOnTheContextItsTurnGave_REQ_SBX_007, TestAHostedThreadsTerminalsEachGetADirectoryOfTheirOwn_REQ_SBX_007 |
| REQ-SBX-008 | T-HRD-20 (piece a) | TestAConfinedProcessReachesOnlyItsPorts_REQ_SBX_008 (Landlock, and `sandbox-exec` on the macOS runner), TestANetworkProfileIsRefusedWhereItCannotBeEnforced_REQ_SBX_008, TestANetworkProfileIsRefusedWhereNothingIsEnforced_REQ_SBX_008, TestANetworkProfileCannotNameEveryPort_REQ_SBX_008, TestANetworkProfileOpensOnlyItsLoopbackPorts_REQ_SBX_008, TestAProfilesNetworkIsCarriedToTheHelper_REQ_SBX_008 |
| REQ-SBX-008 | T-HRD-20 (piece a2) | TestAConfinedProcessListensOnItsLoopbackPortsOnly_REQ_SBX_008, TestASupervisedCommandIsStillTheHelpersCommand_REQ_SBX_008, TestOnlyALoopbackAddressOnAnAllowedPortIsListenedOn_REQ_SBX_008, TestAProcessThatOutlivesItsSupervisorCannotListen_REQ_SBX_008, TestAProcessOutsideTheSupervisorsTreeCannotListen_REQ_SBX_008, TestTheHelpersSecondStageIsNotTheCallersToAsk_REQ_SBX_008, TestOnlyADescendantIsAnswered_REQ_SBX_008; on macOS, TestMacOSLeavesAConfinedListenerOpenToTheOutside_REQ_SBX_008 measures the accepted limit (not coverage) |
| REQ-SBX-009 | T-HRD-20 (piece b) | TestTheRelayListensOnTheLoopbackOnly_REQ_SBX_009, TestTheRelayListensOnThePortItIsGiven_REQ_SBX_009, TestTheRelayAnswersOnlyItsThreadsToken_REQ_SBX_009, TestTheRelayForwardsWithTheProvidersKeyAndNotTheToken_REQ_SBX_009, TestTheRelayTakesTheKeyAtEachRequest_REQ_SBX_009, TestAProviderWithoutAKeyGetsNoAuthorization_REQ_SBX_009, TestTheRelayRefusesWhenTheKeyCannotBeRead_REQ_SBX_009, TestTheRelayRecordsARemoteRequestBeforeForwardingIt_REQ_SBX_009, TestTheRelayRecordsNoLoopbackRequest_REQ_SBX_009, TestTheRelayRefusesARequestItCannotRecord_REQ_SBX_009, TestTheRelayStreamsTheAnswer_REQ_SBX_009, TestTheRelayForwardsOnlyBelowItsEndpoint_REQ_SBX_009, TestTheRelayRefusesABodyOverItsLimit_REQ_SBX_009, TestARelayIsRefusedAnEndpointItCannotForwardTo_REQ_SBX_009, TestAClosedRelayAnswersNothing_REQ_SBX_009, TestTheRelayRefusesAnUpgrade_REQ_SBX_009, TestTheRelayForwardsGetAndPostOnly_REQ_SBX_009, TestTheRelayForwardsNoTrailer_REQ_SBX_009, TestTheRelayForwardsOnlyAPlainPath_REQ_SBX_009, TestARefusedConnectionIsClosed_REQ_SBX_009, TestTheRelayBoundsItsConnections_REQ_SBX_009, TestTheRelayBoundsTheRequestsInFlight_REQ_SBX_009, TestTheRelayForwardsOnlyTheHeadersAModelRequestNeeds_REQ_SBX_009, TestWhatCrossesBesidesTheBodyIsRecorded_REQ_SBX_009, TestARelaysKeyIsTheProvidersResolvedOne_REQ_SBX_009, TestARelayIsRefusedAProviderWithoutAnEndpoint_REQ_SBX_009, TestARelayRecordsInTheGatewaysEgressLog_REQ_SBX_009, TestARelaysRecordErrorStopsTheRequest_REQ_SBX_009 |
| REQ-ACP-007, REQ-ACP-009, REQ-SBX-009 | T-HRD-20 (piece c) | TestAHostedAgentReachesItsModelThroughTheRelayOnly_REQ_ACP_007, TestARelayWithoutTheSandboxStillServesItsAgent_REQ_ACP_007, TestAHostedAgentIsPointedAtItsRelay_REQ_ACP_009, TestARelayWithoutANetworkSandboxLeavesTheThreadOpen_REQ_ACP_007, TestTheRelayEndsWithItsAgent_REQ_SBX_009, TestARelayEntryIsRefusedBeforeLaunch_REQ_ACP_009, TestOpenCodeIsPointedAtTheRelay_REQ_ACP_009, TestARelayEntryMustNameItsProvidersEndpoint_REQ_ACP_009, TestARelayEntryTakesNoEnvRefs_REQ_ACP_009, TestAThreadsNetworkProfileIsRecorded_REQ_ACP_007, TestAHostedThreadBehindItsRelaySaysWhatItReaches_REQ_ACP_007, TestAgentPanelSaysWhatAThreadBehindItsRelayReaches_REQ_ACP_007, TestAFailedLaunchClosesItsRelay_REQ_SBX_009, TestAConfinedThreadsFullAutoTerminalHasNoNetwork_REQ_SBX_007, TestRecoveryOpensEveryNetworkProfile_REQ_ACP_007; the Done line is TestLiveHostedAgentBehindItsRelay_REQ_ACP_007 (tag `live`) |
| REQ-AGT-013 | T-HRD-22 | TestAWriteStaysUnderItsWriteRoot_REQ_AGT_013 |
| REQ-ACP-004 | T-HRD-22 | TestAHostedWriteAndReadStayUnderTheWriteRoot_REQ_ACP_004, TestAHostedFileRequestIsReachedFromItsWriteRoot_REQ_ACP_004, TestACPWriteOutsideTheWorktreeAsks_REQ_ACP_004, TestACPFileRequestsArePerformedOnTheDecidedTarget_REQ_ACP_004 |
| REQ-WIN-001 | T-HRD-23 | TestAPipeListenersCloseReturns_REQ_WIN_001 (Windows runner) |
| REQ-SEC-005 | T-HRD-24 (L01) | TestDestructiveFlagSpellingsAsk_REQ_SEC_005, TestCanonicalSpellingsLeaveOtherOptionsAlone_REQ_SEC_005 |
| REQ-SEC-005 | T-HRD-25 (L02) | TestDestructiveShellDialectAsks_REQ_SEC_005, TestDialectReadingsLeaveOrdinaryLinesAlone_REQ_SEC_005, TestADialectReadingAsksAsADynamicWord_REQ_SEC_005, TestAZshThreadReadsCommentsAsBashDoes_REQ_SEC_005 |
| REQ-ACP-004 | T-HRD-26 (L03) | TestAnACPPermissionCoversOnlyWhatItShowed_REQ_ACP_004, TestAnACPPermissionCoversWhatItsOwnDecisionAllowed_REQ_ACP_004 |
| REQ-SEC-010 | T-HRD-27 (L04) | TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010, TestAWriteIntoUmbralsConfigurationAsks_REQ_SEC_010, TestTheRulesInForceProtectTheirConfiguration_REQ_SEC_010 |
| REQ-SEC-005 | T-HRD-27 (L04) | TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_005, TestTheConfigurationFloorReadsOnlyAPlacedTarget_REQ_SEC_005 |
| REQ-CTX-003 | T-HRD-28 (L05) | TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003, TestGitContextReadsTheRepositoryItIsGiven_REQ_CTX_003, TestEnvironDropsInheritedGitVariables_REQ_CTX_003, TestNoRemoteHoldsWithoutLazyFetchOff_REQ_CTX_003 |
| REQ-WT-003 | T-HRD-28 (L05) | TestAWorktreeReadRunsNoCommandFromAPromisorRemote_REQ_WT_003 |
| REQ-WT-003 | T-HRD-29 (L06) | TestASnapshotRunsNoHookFromTheWorktree_REQ_WT_003, TestTheSnapshotHooksPathIsOutsideTheWorktree_REQ_WT_003 |
| REQ-SBX-001 | T-HRD-30 (L07) | TestAHostedAgentWithoutAWorktreeWritesNothingInGit_REQ_SBX_001, TestAHostedThreadInItsRepositorysRootIsNotLaunched_REQ_SBX_001, TestEveryWayToARepositorysGitIsRefused_REQ_SBX_001, TestARepositoryBelowAWriteEntryIsRefused_REQ_SBX_001 |
| REQ-SEC-006 | T-HRD-31 (L08) | TestAnUntrustedServersToolsAreHeldUntilTrusted_REQ_SEC_006, TestAChangedToolListGoesBackToUntrusted_REQ_SEC_006, TestATrustedServerWithItsPinnedToolsIsOffered_REQ_SEC_006, TestTheDigestCoversNamesDescriptionsAndSchemas_REQ_SEC_006, TestAServerIsAddedUntrustedWhateverItAsks_REQ_SEC_006, TestATrustIsStoredWithItsDigest_REQ_SEC_006, TestMcpTrustMethodsReachTheWire_REQ_SEC_006, TestAHeldMcpServerAlertsTheUser_REQ_SEC_006, TestMcpTrustShowsTheToolsAndTrustsTheirDigest_REQ_SEC_006 |
| REQ-SEC-006, REQ-TUI-004 | T-HRD-39 | TestTheTuiTrustsTheDigestItShowed_REQ_SEC_006, TestTheExtensionsViewMarksHeldTools_REQ_TUI_004, TestTheMcpListingReadsTheWiresNames_REQ_SEC_006 |
| REQ-SEC-006, REQ-DSK-001 | T-HRD-40 | TestTheDesktopTrustsTheDigestItShowed_REQ_SEC_006; `scripts/desktop_smoke.sh` (the window trusts a held fake MCP server from its tab); `docs/qa/f2-desktop.md` step 2 |
| REQ-SEC-006 | T-HRD-32 (L09) | TestAFailedFetchStillTaintsTheTurn_REQ_SEC_006, TestAFailedFetchsErrorIsTainted_REQ_SEC_006 |
| REQ-TERM-011 | T-HRD-33 (L10) | TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011 |
| REQ-TERM-011 | T-HRD-34 (L11) | TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011, TestLayoutApplySendsApplyEnvOnlyWithWithEnv_REQ_TERM_011, TestLayoutApplyForwardsApplyEnv_REQ_TERM_011 |
| REQ-WS-005 | T-HRD-34 (L11) | TestALayoutAppliedWithoutConsentDropsItsEnv_REQ_WS_005, TestLayoutExportApplyRoundTrip_REQ_WS_004 |
| REQ-RMT-001 | T-HRD-35 (L12) | TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001, TestAnAcceptedSocketPathReachesSshAsIs_REQ_RMT_001 |
| REQ-ORC-004 | T-HRD-36 (L13) | TestASurvivorOfAnExitedShellIsStillAnAgentPeer_REQ_ORC_004, TestAnExitedShellsReusedPidIsNotAnAgent_REQ_ORC_004, TestOnePassDoesNotEndAnExitedShellsSession_REQ_ORC_004 |
| REQ-SEC-007 | T-HRD-37 (L14) | TestARuntimeDirectorySomeoneElseMadeIsRefused_REQ_SEC_007, TestARuntimeDirectoryThatIsALinkIsRefused_REQ_SEC_007, TestARuntimeDirectoryAnotherUserOwnsIsRefused_REQ_SEC_007, TestAutostartRefusesARuntimeDirectorySomeoneElseMade_REQ_SEC_007 |
| REQ-TUI-001 | T-HRD-38 (L15) | TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001, TestTheStatusLineDrawsNoControlCharacter_REQ_TUI_001, TestBlockLastPrintsNoControlCharacter_REQ_CLI_002 |
| REQ-WT-003, REQ-WT-004 | T-HRD-41 | TestLandingWarningsMatchHooksAndFSMonitor_REQ_WT_003, TestWorktreeDiffWarnsOfLandingHooksAndFSMonitor_REQ_WT_003, TestWorktreeDiffWarnsThroughSymlinkAndModeChange_REQ_WT_003, TestWorktreeDiffCarriesLandingWarnings_REQ_WT_003, TestUmbWorktreeDiffWarnsOfLandingExecution_REQ_WT_003, TestTheDesktopReceivesLandingWarnings_REQ_WT_003 |
| REQ-PKG-010 | T-PKG-09 | `packaging/deb/check.sh`, `packaging/deb/check_selftest.sh`, and `packaging/deb/smoke.sh` on both Debian stable and Ubuntu LTS containers for `umbral` and `umbral-desktop` (CI `deb` job) |
| REQ-PKG-011 | T-PKG-10 | `packaging/rpm/check.sh`, `packaging/rpm/check_selftest.sh`, and `packaging/rpm/smoke.sh` on a clean `fedora:latest` container for `umbral` and `umbral-desktop` (CI `rpm` job) |
| REQ-PKG-012 | T-PKG-11 | `appstreamcli validate --pedantic` and `packaging/flatpak/check.sh` on the built `.flatpak` bundle (CI `flatpak` job) |
| REQ-PKG-013 | T-PKG-12 | `packaging/snap/check.sh` verifying squashfs layout, `confinement: classic`, `.desktop`, and icon checksums on the built `.snap` (CI `snap` job) |
| REQ-PKG-014 | T-PKG-13 | `packaging/appimage/check.sh`, `packaging/appimage/check_selftest.sh`, and `packaging/appimage/smoke.sh` on a clean Linux container without `libffi8` (CI `appimage` job) |
| REQ-PKG-015 | T-PKG-14 | `packaging/windows/check.ps1` silent install, `umb.exe status`, `REQ-PKG-005` icon verification, and silent uninstall on `windows-latest` (CI `windows-installer` job) |
| REQ-PKG-016 | T-PKG-15 | `packaging/macos/check_dmg.sh` (`hdiutil verify`, `plutil -lint`, icon checksum match, binary version check) and `check_selftest.sh` on `macos-latest` (CI `macos-dmg` job) |
| REQ-PKG-017 | T-PKG-16, T-PKG-17, T-PKG-18, T-PKG-19 | Native CI package builds, checkers, selftests, and smoke tests on `ubuntu-24.04-arm`, `macos-15-intel`, and `windows-11-arm`, plus `TestTheWindowsExecutableEmbedsTheKitIcon_REQ_PKG_005` (`IMAGE_FILE_MACHINE_ARM64`) and 22-package release verification |
| REQ-LLM-001 | T-PRV-02, T-PRV-04, T-PRV-07 | `TestNativeProvidersWiredInGateway_REQ_LLM_001` + existing `REQ_LLM_001` tests |
| REQ-LLM-010 | T-PRV-02, T-PRV-04, T-PRV-07 | `TestModelsConfigAcceptsNativeProvidersAndOAuth_REQ_LLM_010`, `TestAnthropicAdapterStreamsWithAPIKeyAndOAuth_REQ_LLM_010`, `TestOpenAIAdapterStreamsAndDiscovers_REQ_LLM_010`, `TestGoogleGeminiAdapterSupportsAPIKeyAndOAuth_REQ_LLM_010`, `TestXAIAdapterStreamsGrokAndLogsEgress_REQ_LLM_010`, `TestEndToEndNativeProvidersAndOAuthFlow_REQ_LLM_010` |
| REQ-SEC-019 | T-PRV-01, T-PRV-03, T-PRV-05, T-PRV-06, T-PRV-07 | `TestKeyringSetAndDelete_REQ_SEC_019`, `TestRedactCatchesXAIKey_REQ_SEC_019`, `TestAuthServiceNeverLeaksSecrets_REQ_SEC_019`, `TestAuthRPCsStoreInKeyringAndRefuseHostedAgents_REQ_SEC_019` |
| REQ-SEC-020 | T-PRV-01, T-PRV-02, T-PRV-03, T-PRV-05, T-PRV-06, T-PRV-07 | `TestOAuthTokenBundleRedactsAndChecksExpiry_REQ_SEC_020`, `TestPKCEChallengeMatchesRFC7636_REQ_SEC_020`, `TestModelsConfigRefusesPlaintextOAuthSecret_REQ_SEC_020`, `TestOAuthPKCELoginStoresBundleInKeyringAndLogsEgress_REQ_SEC_020`, `TestOAuthDeviceCodeFlowAndSingleFlightRefresh_REQ_SEC_020`, `TestOAuthBlockedWhenOffline_REQ_SEC_020`, `TestAuthOAuthRPCsDriveLoginLifecycle_REQ_SEC_020` |
| REQ-CLI-010 | T-PRV-05, T-PRV-06, T-PRV-07 | `TestProviderTestAndConfigReloadAllowedForCLI_REQ_CLI_010`, `TestUmbAuthSetKeyReadsStdinAndNeverEchoes_REQ_CLI_010`, `TestUmbAuthLoginPollsAndPrintsStatus_REQ_CLI_010`, `TestUmbProviderModelAndConfigReload_REQ_CLI_010` |
| REQ-ACP-010 | T-AUI-01, T-AUI-06 | `TestBuiltinACPManifestsEnforceGuardrailsAndRelayEnv_REQ_ACP_010`, `TestHostLaunchesEnvRelayManifestWithSinglePort_REQ_ACP_010` |
| REQ-XAG-001 | T-AUI-01, T-AUI-06 | `TestBuiltinDetectionIncludesGrok_REQ_XAG_001` + existing `REQ_XAG_001` tests |
| REQ-SBX-009 | T-AUI-02, T-AUI-06 | `TestRelayMultiProviderAuthSchemesAndHeaders_REQ_SBX_009`, `TestRelayKeysResolvesOAuthTokenAndScheme_REQ_SBX_009` + existing `REQ_SBX_009` tests |
| REQ-DSK-005 | T-AUI-03, T-AUI-04, T-AUI-06 | `TestDesktopBridgeAuthAndProviderMethods_REQ_DSK_005`, `TestFyneProvidersViewAPIKeyOAuthAndTest_REQ_DSK_005` |
| REQ-TUI-005 | T-AUI-05, T-AUI-06 | `TestTUIProvidersViewMaskedKeyOAuthAndTest_REQ_TUI_005` |
| REQ-CTX-009 | T-AGH-01 | `TestRulesPrecedenceIncludesGeminiAndGlobalAgentsMD_REQ_CTX_009` |
| REQ-AGP-001 | T-AGH-03 | `TestAgentProfileFrontmatterPrecedenceAndImport_REQ_AGP_001` |
| REQ-AGP-002 | T-AGH-04 | `TestHeterogeneousProviderAndModelRoutingAcrossOrchestratorAndSubagents_REQ_AGP_002` |
| REQ-AGP-003 | T-AGH-03, T-AGH-10 | `TestAgentProfileCRUDAndValidation_REQ_AGP_003`, `TestAgentProfileAndHookRPCUserOnlyWire_REQ_AGP_003` |
| REQ-AGP-004 | T-AGH-05 | `TestNamedSubagentDelegationToolScopingAndNarrowCeiling_REQ_AGP_004` |
| REQ-AGP-005 | T-AGH-03 | `TestBuiltinAgentProfilesEmbeddedAndOverridable_REQ_AGP_005` |
| REQ-AGP-006 | T-AGH-04, T-AGH-12, T-AGH-13 | `TestContextInspectAndTracesExposeSubagentProfilesAndModels_REQ_AGP_006` |
| REQ-HOK-001 | T-AGH-07 | `TestHookDiscoveryMatchersAndImport_REQ_HOK_001` |
| REQ-HOK-002 | T-AGH-08 | `TestHookJSONContractAndExitCodeSemantics_REQ_HOK_002` |
| REQ-HOK-003 | T-AGH-08 | `TestHookHandlersCommandPromptAndWasm_REQ_HOK_003` |
| REQ-HOK-004 | T-AGH-07, T-AGH-09 | `TestProjectHooksHeldUntilSHA256TrustedAndSubordinateToPolicy_REQ_HOK_004`, `TestHarnessHookMiddlewareCannotWidenPolicyDecision_REQ_HOK_004` |
| REQ-HOK-005 | T-AGH-07, T-AGH-10 | `TestHookCRUDDryRunAndEvents_REQ_HOK_005`, `TestHookTrustAndTestRPCWire_REQ_HOK_005` |
| REQ-HOK-006 | T-AGH-08 | `TestHookRedactionTimeoutsAndFailModes_REQ_HOK_006` |
| REQ-WT-009 | T-AGH-06, T-AGH-09 | `TestSubagentWorktreeIsolationAndNoAutoMerge_REQ_WT_009` |
| REQ-WT-010 | T-AGH-06 | `TestWorktreeIncludeSafetyAndRejection_REQ_WT_010` |
| REQ-CLI-012 | T-AGH-11 | `TestUmbAgentAndHookCLICommands_REQ_CLI_012` |
| REQ-TUI-013 | T-AGH-12 | `TestUmbralCodeAgentsAndHooksManagers_REQ_TUI_013` |
| REQ-DSK-017 | T-AGH-13 | `TestDesktopAgentsAndHooksViewsCRUDAndTrust_REQ_DSK_017` |
| REQ-IDX-001 | T-IDX-01, T-IDX-03 | `TestSemanticIndexSettingsValidation_REQ_IDX_001`, `TestSemanticIndexChunkingRedactionAndIncrementalSync_REQ_IDX_001` |
| REQ-IDX-002 | T-IDX-02 | `TestRouterEmbedLocalOnlyDefaultOfflineAndEgress_REQ_IDX_002` |
| REQ-IDX-003 | T-IDX-03 | `TestSemanticIndexHybridRRFAndLexicalFallback_REQ_IDX_003` |
| REQ-IDX-004 | T-IDX-04 | `TestSemanticSearchToolConfinementAndRedaction_REQ_IDX_004` |
| REQ-IDX-005 | T-IDX-05 | `TestIndexRPCUserOnlyAndEvents_REQ_IDX_005` |
| REQ-IDX-006 | T-IDX-06, T-IDX-07, T-IDX-08 | `TestUmbIndexCLICommands_REQ_IDX_006`, `TestUmbralCodeIndexOverlayAndSearch_REQ_IDX_006`, `TestDesktopIndexViewBuildSearchAndClear_REQ_IDX_006` |
| REQ-CFG-004 | T-CFG-04 | `TestSaveSettingsAndModelsPatchPreservesCommentsAndRejectsSecrets_REQ_CFG_004` |
| REQ-CFG-005 | T-CFG-05, T-CFG-07 | `TestConfigSettingsAndOnboardingRPCUserOnlyAndSnapshots_REQ_CFG_005` |
| REQ-CFG-006 | T-CFG-07, T-CFG-08 | `TestDesktopFullSettingsCategoriesSaveAndRestartBadges_REQ_CFG_006` |
| REQ-CFG-007 | T-CFG-06, T-CFG-11 | `TestUmbConfigShowSetAndOnboardingStatus_REQ_CFG_007`, `TestUmbralCodeSettingsOverlayEditAndValidation_REQ_CFG_007` |
| REQ-ONB-001 | T-CFG-09, T-CFG-10 | `TestDesktopOnboardingWizardCompletionAndSkip_REQ_ONB_001`, `TestUmbralCodeOnboardingWizardCompleteAndSkip_REQ_ONB_001` |
| REQ-ONB-002 | T-CFG-09, T-CFG-10 | `TestOnboardingCompletionPersistsAndNeverWritesSecrets_REQ_ONB_002` |
| REQ-ONB-003 | T-CFG-09, T-CFG-10 | `TestOnboardingSkipAndHeadlessDismissal_REQ_ONB_003` |
| REQ-WS-012 | T-MTB-01, T-MTB-05, T-MTB-09 | `TestPaneResizePersistsRatioAndRejectsOutOfRange_REQ_WS_012` |
| REQ-ORC-006 | T-MTB-02, T-MTB-05, T-MTB-09 | `TestThreadPaneBindingsMultiTerminalUserOnlyMoveAndCascade_REQ_ORC_006`, `TestMultiTabSplitsAndThreadPaneBindingsEndToEnd_REQ_ORC_006` |
| REQ-ORC-007 | T-MTB-02, T-MTB-05 | `TestThreadDynamicAutoTitlePinRenameAndDelete_REQ_ORC_007` |
| REQ-AGT-019 | T-MTB-03, T-MTB-09 | `TestReadPaneToolConfinedToBoundPanesRedactedAndTainted_REQ_AGT_019` |
| REQ-DSK-018 | T-MTB-06 | `TestDesktopTerminalTabBarCreateSwitchRenameCloseAndShortcuts_REQ_DSK_018` |
| REQ-DSK-019 | T-MTB-07 | `TestDesktopHorizontalVerticalSplitsFocusAndRatioPersistence_REQ_DSK_019` |
| REQ-DSK-020 | T-MTB-08 | `TestDesktopThreadMultiTerminalBindingFilterAndJump_REQ_DSK_020` |
| REQ-DSK-021 | T-MTB-08 | `TestDesktopThreadDateGroupingPinRenameDeleteAndDynamicTitle_REQ_DSK_021` |
| REQ-CLI-013 | T-MTB-04 | `TestUmbPaneResizeAndThreadPanesCLI_REQ_CLI_013` |
| REQ-DSK-022 | T-RCM-01, T-RCM-02 | `TestDesktopChatHistoryImageThumbnailsAndLightbox_REQ_DSK_022`, `TestDesktopChatMarkdownRenderPreservesRawCopy_REQ_DSK_022` |
| REQ-CTX-010 | T-RCM-03, T-RCM-09 | `TestAudioAndVideoAttachmentSniffingBoundsAndWire_REQ_CTX_010`, `TestThreadSendAudioAndVideoWireValidation_REQ_CTX_010` |
| REQ-LLM-012 | T-RCM-04, T-RCM-09 | `TestMultimodalMediaForwardingToFantasyFileParts_REQ_LLM_012`, `TestMultimodalMediaForwardingAndUnsupportedModelDisclosure_REQ_LLM_012` |
| REQ-DSK-023 | T-RCM-05, T-RCM-06 | `TestDesktopVoiceRecorderAudioPlayerAndVideoPoster_REQ_DSK_023`, `TestDesktopChatVoiceNoteAudioPlaybackAndVideoPosterCard_REQ_DSK_023` |
| REQ-AGT-020 | T-RCM-07, T-RCM-09 | `TestPublishArtifactConfinementPersistenceAndCascade_REQ_AGT_020`, `TestPublishArtifactBuiltInTool_REQ_AGT_020`, `TestRichMediaAndThreadArtifactsEndToEnd_REQ_AGT_020` |
| REQ-DSK-024 | T-RCM-08 | `TestDesktopArtifactCardsOpenAndSaveAs_REQ_DSK_024` |
| REQ-CLI-014 | T-RCM-08 | `TestUmbThreadArtifactsAndMediaCLI_REQ_CLI_014` |
| REQ-TUI-014 | T-UMD-01 | `TestUmbralCodeUnifiedModesCWDHeaderScrollAndMouseCopyPaste_REQ_TUI_014` |
| REQ-LLM-013 | T-UMD-02 | `TestProviderRoleRoutingAndHeuristics_REQ_LLM_013`, `TestSubagentUsesProviderCodeModelWhileOrchestratorUsesPlan_REQ_LLM_013` |
| REQ-AGP-007 | T-UMD-02 | `TestDefaultAgentProfilesAndMarkdownMaterialization_REQ_AGP_007` |
| REQ-HRN-009 | T-UMD-03 | `TestAutoContinueForksWithMemoryHandoffAndGuardrails_REQ_HRN_009` |
| REQ-CFG-008 | T-UMD-04 | `TestProjectModelsLoadSaveAndSecurityGuardrails_REQ_CFG_008`, `TestRouterAndAgentsUseIsolatedProjectModels_REQ_CFG_008` |

## Execution log

| Date | Tasks | Result | Notes |
|---|---|---|---|
| 2026-09-11 | T-PKG-01, T-PKG-02 | done | Folded from `changes/_archive/2026-09-visual-identity/`. The `icons` CI job verifies the checksums, regenerates the kit from source with `tools/build.py` and compares byte for byte, then validates the `.desktop` file. The launcher targets `umbral-tui` with `Terminal=true`, since release 0.1 ships no desktop client. Recorded in the F0 tasks file until the hardening file existed; moved here on 2026-09-20 with the rest of the packaging work. |
| 2026-10-18 | T-REL-02, T-HRD-01, T-HRD-02, T-HRD-03 | added | Delta `2026-10-f1-close`: F1 closed, and what it left moved here — `T-F1-20`'s QA walk as a release gate, the rule-signing key, the seven questions the nine ratified deltas left open, and three known defects. |
| 2026-10-22 | T-HRD-03 | revised | Its `REQ_AGT_007` item — a late interrupt eating the first byte of the agent's next command — fixed by delta `2026-10-agent-pty-settle` (PR #27, `TestALateInterruptDoesNotEatTheNextCommand_REQ_AGT_007`) and replaced by the `REQ_API_005` macOS read timeout seen on PR #26 (delta `2026-10-f1-close`, revised). The task stays open for the other three items. |
| 2026-10-23 | T-HRD-03 | revised | The Tech Lead added the `umb ai` stream overflow found during T-F2-04 (`TestUmbAiStreamsALongAnswer_REQ_CLI_001`, 3 failures in 300 runs at `-cpu 2`, none at `-cpu 1`); fixed by `client.NewUnboundedStream`, 900 runs green at `-cpu 1,2,4` afterwards. The task stays open for its other three items. |
| 2026-10-23 | T-HRD-04 | done | Added and approved by the Tech Lead (delta `2026-10-slow-client-queue`) after the T-HRD-03 review found that `Server.broadcast` wrote every client's socket on the dispatch goroutine: one client that stopped reading stopped every other's notifications. Each connection now has an outbox and its own writer; past 8 MiB it is closed. The new test blocked the dispatcher for 20 s before the change. A write deadline, also proposed, was dropped: with the outbox it would only disconnect a suspended TUI. |
| 2026-10-24 | T-HRD-03 | done | Its last three items are closed. `fetch_url` follows five redirects and refuses the sixth. The `REQ_API_005` macOS timeout was `plainPrefix` encoding a megabyte about twenty times per cut; it is now one pass checked by the encoder, 1.2 s to 0.5 s per subtest under `-race`. macOS was green on four attempts of PR #49's CI. `skill.*` moved from the second §5.37 to §5.42 (API 1.51). Each fix was red first, and each was mutated to red again. |
| 2026-10-24 | T-PKG-03 | done | Delta `2026-10-deb-package` (Tech 1.67 §9.3). `task deb` builds `umbral_<version>_<arch>.deb` with `dpkg-deb` from the built binaries and the kit's files as they are; libghostty-vt is static, so it depends on `libc6 (>= 2.36)` alone. `check.sh` was red on an empty package first; `check_selftest.sh` shows it rejects a missing icon, an icon not the kit's, a `.desktop` naming another icon and a postinst that refreshes nothing. In an `ubuntu:26.04` container the package installed, `umb` autostarted the installed `umbrald` and read its status, the icon cache listed the icon, and after removal it no longer did. The `systemd --user` unit, the tar.gz archives and the `launchd` plist became T-PKG-06 and T-PKG-07. |
| 2026-10-24 | T-PKG-06, T-PKG-07 | added | Delta `2026-10-deb-package`, ratified by the Tech Lead: the `systemd --user` unit, the tar.gz archives and the `launchd` plist Tech §9 and the Plan name for 0.1, which no task owned. |
| 2026-10-24 | T-HRD-02 | done | Delta `2026-10-hrd02-open-questions`, ratified by the Tech Lead: every question names its answer above. Q5 and Q7 are accepted once T-HRD-05 is done; Q11 is disclosed in PRD F2 0.9 REQ-ACP-007. |
| 2026-10-24 | T-HRD-05 … T-HRD-12 | added | The code those answers need, Q12 (T-HRD-05) first. Spec-guardian's review found that the socket is reachable from a hosted agent's `HOME`, so a hosted agent can call `userOnly` methods today. |
| 2026-10-24 | T-HRD-05 | done | Delta `2026-10-hosted-agent-peer` (API 1.52 §2, Tech 1.68). The hole was measured first: a fake hosted agent found the socket from its `HOME`, read the token and reached `skill.install`, which answered `VALIDATION_ERROR` for its empty params. The ACP host now lists its agents' pids from launch, the agents lead their own sessions, and when an agent exits its whole session is killed — on Linux before the zombie is reaped, so a reused pid is never signalled or forgotten; on macOS the pid stays listed until close; members are signalled through pidfds, a session not seen empty in 2 s keeps the pid listed, and pids are counted — with the agent's stderr `/dev/null`, since a discarding pipe held by a child hid the exit. The agent's call answers `PERMISSION_DENIED`. Each piece was mutated back and its test went red. |
| 2026-10-24 | T-HRD-06 | done | Delta `2026-10-shell-parser` (Tech 1.69 §5.2, §5.3). The normaliser parses the line with `mvdan.cc/sh/v3/syntax`, the one vendor a domain may use; 130 evasions — quoted separators, `env -S`, substitutions, globs, braces, launchers, shell options, interpreters, carriers, redirections on any statement, history, prompt variables, arithmetic — ask on both paths, each red first; nine mutations each redden the table. The vendor is a proposed Art. 3 amendment and REQ-SEC-005/REQ-ORC-004 gain a sentence, both for the Tech Lead. A word built at run time now asks, which costs `always` for lines with variables or globs. |
| 2026-10-24 | T-HRD-07 | done | Delta `2026-10-rules-mcp-patterns` (Tech 1.70 §5.3), on top of T-HRD-06's branch. `umb_rules_change` and `umb_mcp_remove` join the built-in list; ten command lines ask, `umb rules status`, `umb rules key list` and `echo umb rules reset` do not; `umb mcp remove x` moved from the harmless list. Removing `rollback` or `remove` from a pattern reddens the test. |
| 2026-10-24 | T-HRD-08 | done | Delta `2026-10-skill-load-digest` (Tech 1.71 §5.3b), stacked on T-HRD-07's branch. `ReadSkill` reads the stored copy once with the install reader, compares its digest with the row's and serves the entry from that read; an edited, added or removed file refuses every load of the skill with `VALIDATION_ERROR` naming it and saying to reinstall. Red first on all four edits; skipping the comparison reddens them. |
| 2026-10-24 | T-HRD-09 | done | Delta `2026-10-catalog-third-party` (Tech 1.72 §5.3b), stacked on T-HRD-08's branch. The `# Skills` section wraps the catalog in a `<skills>` block after a preamble naming the descriptions third-party text, not instructions; `&`, `<` and `>` in each entry are escaped when the prompt is rendered, so a description writing `</skills>` or a `<rules>` tag stays inside. Red first (no block); not escaping reddens it. |
| 2026-10-24 | T-HRD-10 | done | Delta `2026-10-zsh-prompt-sp` (Tech 1.73 §5.2b), stacked on T-HRD-09's branch. A thread-owned session gets `UMBRAL_AGENT_SESSION=1`; the zsh bootstrap turns `PROMPT_SP` off after the user's rc and again in `__umbral_precmd` and `__umbral_preexec`. `printf x` in a zsh thread came back `" "`, red, and now returns `x`, under a framework that sets the option every prompt too; a user's zsh pane keeps it. Not setting the variable, or dropping the precmd re-apply, reddens the tests. |
| 2026-10-31 | T-HRD-11 | done | Delta `2026-10-opencode-fixed-env` (PRD F2 0.15 REQ-ACP-009, Tech 1.88 §5.3f). `Manifest.FixedEnv` holds OpenCode's `OPENCODE_DISABLE_AUTOUPDATE`, `_DEFAULT_PLUGINS`, `_LSP_DOWNLOAD`, `_MODELS_FETCH` and `_SHARE`, read from the installed binary; `Environment` sets them after the refs and `ReservesEnv` refuses a ref naming one. Red first (no field); dropping the loop or the reservation reddens the test. The provider package from npm has no switch and stays the agent's own traffic. |
| 2026-10-31 | T-HRD-12 | done | No delta: PRD F2 0.9 REQ-ACP-007 already carries the sentence (delta `2026-10-hrd02-open-questions`); Tech 1.89 §5.3e, §5.3f and §9.4 follow it. `umb thread create --agent`'s stderr and the agent panel's hosted-thread line add that the agent can read the repository's main copy and every other thread's worktree. Red first in both disclosure tests; the panel's check reads the wrapped notice across lines. Both name the agent rather than "it", which could be read as Umbral; the desktop's thread view, which creates no hosted thread, carries the sentence too. |
| 2026-10-31 | T-PKG-06 | done | Tech 1.90 §9.3 and DD-014, delta `2026-10-service-units`. Spec-guardian found that a live handoff under the unit would kill the adopted shells when the unit stopped: a daemon systemd runs as its unit (`SYSTEMD_EXEC_PID` equal to its pid, not `INVOCATION_ID`, which a terminal under any unit passes on and which failed every handoff test on the first `task ci`) now refuses at `hello` (`TestAHandoffUnderAServiceManagerIsRefused_REQ_HND_002`, red without the check), the unit stops with `KillMode=mixed` and does not retry exits 64, 65, 75 and 78, and the smoke opens a pane, is refused a takeover and finds the unit's cgroup empty after the stop. Before that: `check.sh` was red first (the unit missing from the package); its selftest rejects a package without the unit, one running another binary and one whose postinst enables it. `smoke_systemd.sh` boots `ubuntu:26.04` with systemd as init in a privileged container sharing the host's cgroups; as a lingering user the unit is `disabled`, `systemctl --user start` serves `umb status --no-autostart`, one `umbrald` runs, and a stop leaves none. A package whose unit runs `sleep` instead fails it (no token). The package is mounted under `/srv`, since systemd mounts a tmpfs over `/tmp`. |
| 2026-10-31 | T-PKG-07 | done | Tech 1.91 §9.3, delta `2026-10-service-units`. After spec-guardian's review: the plist is never restarted by launchd, so an exit 75 or 78 cannot respawn every 10 s; `check.sh` fails a binary that does not print the archive's version and an archive with `._*` entries, with four more mutants (a failing `umbrald`, a silent `umb`, an `umbral-tui` of another version, an AppleDouble file); bsdtar writes without xattrs or AppleDouble entries, and BSD `touch -t` is given UTC. The `archives` job ran green on `ubuntu-latest` and `macos-latest`, `plutil -lint` included, on the commit before these fixes; the PR's run checks them. Before that: `build.sh` packs `umbral-<version>-<os>-<arch>.tar.gz`; `check.sh` runs each binary's version on its own OS and compares the Linux `share/` with the kit and the macOS plist with `packaging/launchd/`. The selftest builds the other OS's layout from the same binaries and rejects eight broken archives: a binary missing or not executable, an icon missing, a `.desktop` edited, a plist on Linux, none on macOS, a plist running another path, no `LICENSE`. Built and checked locally on Linux. |
| 2026-11-17 | T-HRD-01 | `[~]` seeded, Done check pending | The Tech Lead created key `umbral-rules-2026a` offline under `docs/runbooks/rule-signing.md` §4.1 and restored it once from each drive (sign and `rulesign verify` of a scratch bundle). `trustseed/seed.json` carries it as `key_01M7NYMYDJTK4FGC17YAJ1G6XG`, fingerprint `SHA256:KDVQHGXp79RqucL/1XN2bweYM/CsTnGyLrzNYgDDH9c`, also in the README; the fingerprint was recomputed from the public key's 32 bytes. `TestTheEmbeddedSeedCarriesTheProjectKey_REQ_SEC_011` holds the seed, the `.pub` file beside it and the README together: an emptied seed, another key or another fingerprint reddens it. `TestRuleRecoveryEndToEnd_REQ_SEC_016` asks for a trust store that starts with no key, so `startRulesWithSeed` takes the seed and that test passes an empty one. Tech 1.93 DD-016 no longer says the seed ships empty. `task ci` green on the seeded tree on 2026-11-18. Not done yet: the task's Done line — a bundle signed with the key and served locally accepted by a daemon built with the seed, one signed with another key refused and recorded in `egress_log`. |
| 2026-11-18 | T-PKG-08 | done | Tech 1.92 §9.3, delta `2026-11-deb-libffi`. CI's `deb` job failed on pull requests #78, #79 and #80: `umbrald` panicked at start with `libffi.so.8: cannot open shared object file`, because yzma's purego bindings open the library and no binary links it, so `Depends` derived from the binaries never named it and `smoke.sh` installed the package beside others that brought it in. `Depends` now names `libffi8`; `check.sh` refuses a package without it, with a mutant in its selftest; `smoke.sh` installs the package alone first, which rejected the old `.deb`; the Linux archive's `README` names the library. `task deb:smoke` (both container smokes) and `task tar` pass on the rebuilt package. |
| 2026-11-18 | T-HRD-13 | added | Eight tests failed on the runners while pull requests #79 to #82 were checked, none on code those requests changed: `REQ_RMT_001` and, on its rerun, `REQ_RMT_002` on Linux on #81, two `REQ_ACP_008` tests on macOS on #82, `REQ_ACP_006` on Linux, `REQ_ACP_009` and `REQ_FTU_003` on macOS (run 44210237570) and `REQ_AUT_004` on Windows (run 44213787204). Three had been seen once before and passed on a rerun, which is how they stayed open. No cause is known yet; the task asks for one before any change. |
| 2026-11-18 | T-REL-03, T-HRD-14, T-HRD-15, T-HRD-16, T-HRD-17 | added | The Tech Lead ratified deltas `2026-11-signed-releases` and `2026-11-agent-sandbox` as written. The first adds REQ-PKG-009 (PRD 1.24, Tech 1.94 §9.3) and T-REL-03, the release workflow's first run, which has not happened. The second adds the sandbox's four tasks; its `SBX` requirements are not written yet, because the profile depends on what the spike (T-HRD-14) measures, and T-HRD-15 writes them before its code. Both deltas' open questions stay open with their recommendations, and one more is open for the Tech Lead: neither delta says whether T-REL-03 or the sandbox tasks gate release 0.1, and the plan's hardening section has not been updated for them. |
| 2026-11-18 | T-REL-03, T-HRD-14, T-HRD-15, T-HRD-17, T-HRD-18, T-HRD-19, T-HRD-20 | answered, added | Delta `2026-11-open-questions`, approved in advance by the Tech Lead: an answer for each of the twelve questions deltas `2026-11-signed-releases`, `2026-11-agent-sandbox` and `2026-11-deb-libffi` left open. What gates release 0.1 was not among them and stays the Tech Lead's: the delta proposes that T-REL-03 does and the sandbox does not, and leaves T-HRD-18 open. The sandbox's first slice confines files only; `full-auto` without a sandbox is allowed and disclosed; `[sandbox] mode = "off"` is an opt-out. Branch protection waits for T-HRD-13. Reading the libffi binding for the Windows and macOS questions found that both systems load the library from the user's cache directory without checking it: T-HRD-18. T-HRD-19 is the go-arch-lint notice, T-HRD-20 the model relay. |
| 2026-11-19 | T-HRD-13 | done | Every failure was reproduced by widening its window — with the runner's own message, except `REQ_FTU_003`, reproduced as the state its refusal comes from — then fixed, and no timeout was raised. **Two were product defects.** `REQ_RMT_001`: `Manager.Add` read the host's state back after starting the link, so a fast link answered `connected` where API §5.44 says `connecting`; it now answers the state it created (`TestAddAnswersConnectingHoweverFastTheLinkIs_REQ_RMT_001`). `REQ_FTU_003`: `run_command` returned when its block closed, before the shell's prompt was ready, and a `terminal_interact` call decided in between was refused as decided on another terminal; it now returns once the prompt is drawn, at most 500 ms later, and an ACP terminal's command is not waited for (delta `2026-11-run-command-prompt`, proposed, Tech 1.96 §5.3b; `TestRunCommandReturnsWithTheShellAtItsPrompt_REQ_FTU_003`, red on every run with a 300 ms prompt). **The rest were test defects.** `REQ_AUT_004`: the wait's clock starts at registration and the test's started after it. `REQ_ACP_006`, `REQ_ACP_008` (both tests) and `REQ_ACP_009`, one cause: the fake agent started its connection before storing it, and a request handled in between found none and the process panicked, exit status 2; its stdin is now held until the connection is stored (90 data races in 12 parallel copies before, none in 2304 launches after). `REQ_RMT_002`: the test awaited `session.unsubscribed` and then `remote.state_changed`, which two observers of the drop send in no order API §5.44 fixes; when the state change came first it was dropped and the test waited 120 s for another. Delaying the unsubscription by 300 ms failed it every time with "no nas disconnected"; it now awaits both together, and API 1.62 §5.44 says there is no order. Each test ran 50 times at `-cpu 1,2,4` under the race detector on Linux; macOS and Windows are the runners' run of the pull request, which the Done line now says (the delta's decision 6, for the Tech Lead). The reproductions were temporary edits and are not in the tree. Under 12 parallel copies three other ACP tests time out (`TestAnUnresponsiveACPAgentIsKilledAfter5s`, `TestAnAgentWaitingOnUmbralIsNotSilent`, `TestASilentACPAgentEndsTheTurn`): overload, never seen on a runner, and left alone. |
| 2026-11-19 | T-HRD-13 | ratified | The Tech Lead ratified delta `2026-11-run-command-prompt`, its changed Done line included, and merged pull request #88, whose run was green on `ubuntu-latest`, `macos-latest` and Windows at the first attempt. `develop` and `main` are protected since the same day: changes land through pull requests only, administrators included, with no force push or deletion (answer R4 of delta `2026-11-open-questions`; required checks and the `v*` tag restriction are not switched on). |
| 2026-11-19 | T-HRD-14 | done | `docs/spikes/2026-11-landlock.md`, measured on Ubuntu 26.04.1 with kernel 7.0 (Landlock ABI 8) through a throwaway helper; no product code. Decision 5's profile as written broke every redirect to `/dev/null` and `git commit` in a worktree, which writes into the main copy's `.git` (`worktrees/<name>`, `objects`, `refs`, `logs`; with those four a hook or the main copy's config still cannot be written). `go build` and a local `npm install` ran without their caches; bash, fish and OpenCode started with nothing refused; zsh under oh-my-zsh started with its completion dump and `/tmp` files refused. The read list has to be generated, 146 rules and about 4 ms per command, and a file created later in an ancestor of a denied directory is unreadable. For T-HRD-20: OpenCode binds and connects to `127.0.0.1:4096` and does not start with TCP denied; with that port and the model's it completed a turn; Landlock cannot deny UDP. Not measured: a first start with an empty home and no TCP, two agents at once, a kernel without Landlock. |
| 2026-11-19 | T-REL-03 | `[~]` the verification step written, the first run pending | `release.yml` gained a step before the draft release: `sha256sum -c --strict`, three packages each listed in `SHA256SUMS`, and for each package `gh attestation verify` twice — build provenance and the CycloneDX SBOM — bound to this workflow, the tag's ref and its commit. The step's script was run locally against a stub `gh`: it passes with everything present and fails when either attestation is missing, a package is not in the sums, a package was changed after the sums, or an archive is missing. Not done: the run itself. The tag `v0.1.0-rc.1` is the Tech Lead's to push, from `develop` once this is merged; the flags and the SBOM's predicate type (`https://cyclonedx.org/bom`) are first exercised by that run, and so are the Done line's download check and the refusal of a tag on a stray commit. |
| 2026-11-19 | T-HRD-15 | done; its delta awaits review | Delta `2026-11-sandbox-linux` (PRD F2 0.17 §6.13, API 1.63, Tech 1.98), written first and **not approved before the code**, as the task asks: the Tech Lead asked for the implementation in the same request, so both are his to review. `internal/sandbox` has its arch rules, a domain (the profile, the four git paths, `[sandbox] write`'s check), one port and the Landlock adapter, which `umbrald --sandbox-exec` reaches. `acp` asks through its own `Confiner` port; `cmd/umbrald` builds each agent's profile. Against the kernel, and against a real daemon with a hosted agent that reads and writes without asking: writes outside the worktree and the agent's root are refused, the main copy and a hook included; the database, the token and a sibling thread's worktree are unreadable; a commit in the worktree lands. `system.status` and the thread say `enforcing`/`confined`, or `off`/`unconfined` under the opt-out, and `umb status`, `umb thread create --agent`, the panel and the desktop say it. Spec-guardian's review of the first version found two CRITICAL and two HIGH defects, each fixed with a test that was red on that version: an agent that rewrote its worktree's `.git` was given every sibling worktree at its next launch (the file is now believed only when the directory it names points back, and never for a path that reaches a protected directory); a thread whose directory held the data directory was given the database (it is no longer launched); a symbolic link beside a denied directory opened it; and through the user's D-Bus a process confined by Landlock alone ran `systemd-run --user` outside the sandbox, measured, which a seccomp filter refusing `socket(AF_UNIX)` and `io_uring_setup` closes. Also from the review: `enforcing` needs Landlock 3, the pseudo-terminals left the write list, every path is resolved, and CI's Linux job fails where its kernel cannot confine. The product's helper ran a real OpenCode turn, a commit and a build. Twenty-two mutations each reddened a test; the three symlink defences redden only together. What the sandbox does not close is listed in the delta's decision 15. Two existing tests changed: the peer check of `REQ_ORC_004` runs with the sandbox off, since a confined agent cannot read the token at all, and `FailOnce`'s marker moved into the thread's directory. Not verified here: a kernel without Landlock (the `unavailable` path is covered by the adapter's unit test and the opt-out only); macOS and Windows report `unsupported_os`, by reading. Two reviews of the first commit — an automated security review and spec-guardian's second pass — found ways out through the repository's `.git`, which the first version let a worktree's agent write so that it could commit: a rewritten `commondir` made the daemon's own git run a repository of the agent's, and a replace ref or a rewritten loose object landed content the user had not reviewed. The profile now holds nothing of `.git` — a confined agent cannot commit, and what lands is its files (decision 2) — and the worktree engine names the common directory, reads only the worktree's own record and reads no replacement object, for an agent that is not confined. Metadata operations are not mediated (decision 15). Three tests failed on the Windows runner for their POSIX paths and one for a one-second margin; fixed. |
| 2026-11-19 | T-HRD-19 | done | v1.19.2 checks the types a `cmd` package hands to a module's constructor as arguments, and reported `localSuggester` and `blockOutput` passed to `activeai.New`; every other module takes its ports inside its `Config`, which the linter does not follow. The notice was right about the shape and wrong about a violation: `cmd/umbrald` is where adapters are wired (Art. 3). `activeai.Config` now carries `Model` and `Blocks` like the rest, with no change of behaviour; the pin moved to v1.19.2 in `Taskfile.yml` and `ci.yml`, and `task arch` and `task arch:selftest` pass on it. Stacked on T-HRD-15's branch, whose `.go-arch-lint.yml` it needs. |
| 2026-11-19 | T-HRD-18 | done; its delta awaits review | Delta `2026-11-libffi-load` (Tech 1.100 §9.3). The binding loads libffi in its own `init`, before any of Umbral's code, so the change is in a copy of it, `third_party/ffi`, used through a `replace`: the file at the cache path is loaded only when it is a regular file with exactly the embedded bytes, anything else is written over, an unusable cache falls back to a private directory, and no bare name is loaded on macOS or Windows, `FFI_NO_EMBED` or not. `scripts/ffi_copy_check.sh` compares the rest of the copy, the four libraries included, with upstream v0.8.0. Not closed: the instant between the check and the load. The tests of the check run on every system; the one that reads what the process itself loaded runs on macOS and Windows in CI only. |
| 2026-11-19 | T-HRD-17 | done; its delta awaits review | Delta `2026-11-full-auto-sandbox` (PRD F2 0.19 REQ-SBX-006, API 1.65, Tech 1.101). A process takes a sandbox for good, so the thread's shell is replaced by a confined one at the first command after it enters `full-auto`, and by a plain one after it leaves, through the mechanism that already replaces it on a change of directory. Measured against a real daemon and the kernel: a `full-auto` command that writes outside its worktree runs unasked and is refused, and the same line approved in `normal` writes. `egress_visibility = confined` and its migration are **not** added: no thread has a network profile until T-HRD-20, which is where the delta moves them (decision 9) — a departure from this task's title, for the Tech Lead. The Done line's two halves are met on Linux; macOS runs the same test on its runner. |
| 2026-11-19 | T-HRD-16 | done; its delta awaits review | Delta `2026-11-sandbox-macos`. The same profile rendered for `/usr/bin/sandbox-exec`, behind the port T-HRD-15 wrote. The Done line is met: T-HRD-15's tests, and the kernel tests of this adapter, pass on `macos-latest` (pull request #95, merged 2026-11-20). The mark was left for T-HRD-17's branch, so the three branches above it did not each need a rebase. |
| 2026-11-20 | T-HRD-17 | closed | spec-guardian's review of the first commit reproduced an escape by running it: confinement was decided from where the shell started, and a `full-auto` command could replace the thread's directory by a link out of the worktree and get a plain shell for its next command. Fixed in `68256aa`: confinement is read from the turn's own mode or the thread's record, never the cwd, and `TestAFullAutoCommandCannotSwitchItsConfinementOff_REQ_SBX_006` holds it against the kernel. The delta, Tech Design §5.3 and §5.3f, this task's title, What and Files, and T-HRD-20's text now say what was built: `egress_visibility = confined` and its migration are T-HRD-20's. The desktop says what the agent panel says, and `docs/user/full-auto.md` is new. **Found while closing, not fixed, for the Tech Lead:** the delta said a hosted thread cannot be in `full-auto`; it can (T-F2-08), and its terminals inside the worktree then run unasked in a shell the sandbox does not confine — the delta's open question, with three ways to close it, now **T-HRD-21**. The review's request for a test that `thread.update` refuses `full-auto` to a hosted thread was not met: there is no such refusal. Two Windows failures of the branch were tests' own (a helper in a unix-only file, a POSIX profile rendered without its skip). |
| 2026-11-20 | T-HRD-15, T-HRD-16, T-HRD-17, T-HRD-18 | ratified | The Tech Lead ratified deltas `2026-11-sandbox-linux`, `2026-11-sandbox-macos`, `2026-11-libffi-load` and `2026-11-full-auto-sandbox` as written, the recommendations of their open questions included, and they are archived. Two things the ratification does not settle: whether a hosted agent's process survives a live handoff with its sandbox, which `2026-11-sandbox-linux` lists as not checked, and a hosted thread in `full-auto`, which is T-HRD-21. Pull requests #89 to #97 were merged the same day. |
| 2026-11-20 | T-HRD-21 | done; its delta awaits review | The Tech Lead chose option A of the three the question offered. Delta `2026-11-hosted-terminal-sandbox` (PRD F2 0.20 REQ-SBX-007, Tech 1.102), written with the code. Tests first: a real daemon and the test agent against Landlock — in `full-auto` a terminal that writes outside the worktree runs unasked and is refused by the kernel, its write inside lands, and in `normal` the same line asks and, approved, writes. The launcher needed no change: a terminal is a shell the command is typed into, so the session is created confined as the thread's own shell is. A hosted agent holds several terminals, so each gets a directory of its own instead of the thread's being emptied. spec-guardian's review found no escape and two gaps, both closed before the commit: the mark's passage through the ACP host had no test, and a terminal's directory was never removed — the confiner's port now hands back a cleanup. Ten mutations, each killed by a test. Not done: the kernel's refusal between two live terminals is not measured, and a killed daemon leaves its live terminals' directories. The review also read a race in the daemon's own file writes, which is T-HRD-22. |
| 2026-11-20 | T-HRD-22 | added | Read, not reproduced, by spec-guardian's review of T-HRD-21: the daemon's own file writes, performed unconfined on a path decided a moment earlier, follow a link a confined process puts in the worktree between the decision and the write. Older than the sandbox and outside T-HRD-21's diff; it goes around what REQ-SBX-001, 006 and 007 bound. |
| 2026-11-20 | T-HRD-20 | its delta approved | The Tech Lead answered the five questions of delta `2026-11-model-relay` as recommended ("Como recomiendas"): the port rule's reach accepted and disclosed, no redaction in the relay, a new column instead of a rebuilt `threads`, the key kept by the daemon, and no gate on release 0.1. The task is three pieces, a, b and c, and nothing of it is implemented. The delta stays in `changes/` until its last piece folds it into the specs. |
| 2026-11-20 | T-HRD-20 | piece a done | `Profile.Net` on Linux and macOS, with no caller (PRD F2 0.21 REQ-SBX-008, Tech 1.103 §5.3f). Tests first, against Landlock: a probe that tries each kind of socket, a connect and a bind on an allowed and a refused port, a bind on port 0, each right on the other's port, a listen without a bind and a fast-open send. Stricter than the delta in three places — the socket filter is an allow list, since a stream need not be TCP; macOS opens a port to TCP only; macOS leaves out the Mach services that use the network for their caller. **One new limit, for the Tech Lead:** a process that may bind keeps `listen`, and a socket that listens without a bind gets a port of the kernel's choosing; Landlock has no right for it. Three of these were found by the commit's automated security review; spec-guardian's then found the IF branch untested and a profile with a network passed through unconfined where nothing is enforced, both fixed. The delta's new section amends an approved delta and awaits the Tech Lead. macOS is verified by its runner only. Pieces b and c are not started. |
| 2026-11-20 | T-HRD-21, T-HRD-20 | ratified; one limit refused | The Tech Lead ratified delta `2026-11-hosted-terminal-sandbox`, archived, and the section piece a added to delta `2026-11-model-relay` — but **not its `listen` limit**: "debería blindarse para no aceptar comunicaciones externas". A confined agent is to accept no connection from outside the machine; that is piece a2, before b and c. The same day the Tech Lead asked for T-HRD-22 now and for a task on the go-winio listener's hang. |
| 2026-11-20 | T-HRD-22 | done; its delta awaits review | Reproduced first: with the decision made on `worktree/a/b/f` and `a` then replaced by a link out of the worktree, `write_file` and `edit_file` rewrote the file outside, a new file was created outside, and a hosted agent's read returned the outside file — four red cases, no window to widen, since the write takes the decided target and resolves nothing again. The write opened the target's nearest directory, which holds nothing above it. Now a target inside the write root, by the policy's own test, is written and read through an `os.Root` on the write root; one outside it, which a person approved, as before. `read_file` reads the target its grant was checked against instead of resolving again. The write root travels with a hosted request to the code that opens the file. Delta `2026-11-write-root-anchor` (Tech 1.104). spec-guardian's review then found the write root compared as the thread spells it, which may go through a link while the target never does, so that such a root never contained its own files: reproduced with four more red cases, and fixed by resolving the root as the policy does. Fourteen mutations, twelve killed; the two that survive drop the root at `write_file`'s and `edit_file`'s own write, where the read of the current content refuses first through the same root. Not closed: `grep`, `glob`, `list_dir` and the rules files are read by path, which gains Umbral's own agent nothing; a hard link in the worktree to a file outside is read by a hosted agent; and Windows is not measured beyond the suite. |
| 2026-11-20 | T-HRD-23 | added | Opened at the Tech Lead's order ("Abre la tarea resolviendo el cuelgue"). The hang was read in go-winio v0.6.2's `pipe.go` while fixing a test of T-HRD-17's pull request, and worked around there by ordering the test; the daemon's own listener and two packages' fake daemons still close through it. |
| 2026-11-20 | T-HRD-23 | done | Test first, on the Windows runner, since nothing here runs Windows: `TestAPipeListenersCloseReturns_REQ_WIN_001` races a close against four clients connecting and hanging up, round after round. With go-winio's own listener it went red on the runner — round 287 of 300, `Close` not back in 10 s — which is the hang as read in `pipe.go`; one observation, so its rate under that load is known no better than "about once in three hundred closes". `config.ListenPipe` now makes every pipe listener: its `Close` calls go-winio's again every 50 ms until the first call returns, because the accept loop reads a new signal each time it waits for a client. The daemon's pipe and both packages' fake daemons use it. The rounds are 1500, so a listener that hangs at that rate would be missed about once in 150 runs. The fix runs nowhere but the Windows runner: its pull request is merged only on a green `windows` job, which is this task's Done line. Not done: `internal/config`'s own owner test and the squatter of `internal/api`'s test still make a go-winio listener directly, each closed only where no client can be hanging up; and go-winio is not patched or reported upstream. |
| 2026-11-20 | T-HRD-20 | piece a2 done | The Tech Lead's decision on the `listen` limit, built (PRD F2 0.22 REQ-SBX-008, Tech 1.105 §5.3f). Tests first, against the kernel: confined with a port to bind, the probe listened with no bind, on every interface of both families and on the machine's outward address — four red lines. Now the helper stays as the command's supervisor: seccomp hands it each `listen`, it takes its own duplicate of the socket, and performs the listen itself only for a loopback address on a port of the profile. The helper is two stages of the same binary; its output, exit code and death are still the command's. spec-guardian's review then escaped it: a process that outlived the helper installed a notification filter of its own, answered its own `listen` and listened on every interface. Reproduced red; the profile's filter now refuses `seccomp` asked for that descriptor, and the supervisor answers its descendants only. Seventeen mutations; two survive the kernel tests — the check against a reused pid, which only a race shows, and the descendants check, which Yama's default already enforces here and a test of its own holds. Not measured: the descriptor swap the design closes, threads that share no descriptors, a kernel between 6.7 and 7.0. The macOS probes for the same two listens are written blind. Pieces b and c are not started. |
| 2026-11-21 | T-HRD-20 | piece a2, macOS measured | The runner showed that `sandbox-exec` cannot enforce REQ-SBX-008's rule on listening: a listen on every interface on an allowed port passed, and a connection to the outward address reached it, whatever the inbound rule (a loopback-peer requirement refused the listen itself). A commit refused a binding profile on macOS; the Tech Lead then accepted the limit ("Aceptemos el límite de macOS"), so the profile is rendered and REQ-SBX-008 names macOS as its exception (PRD F2 0.23, Tech 1.106 §5.3f); `TestMacOSLeavesAConfinedListenerOpenToTheOutside_REQ_SBX_008` measures it. On Linux the runner also handed the command stray descriptors, now closed before it runs. |
| 2026-11-21 | T-HRD-20 | piece b done | The relay, with no caller yet (PRD F2 0.24 REQ-SBX-009, Tech 1.107 §5.3f), under the Tech Lead's instruction of 2026-11-20 to self-approve and implement. Tests first: `internal/acp/adapters/relay` is a loopback listener per thread with a 32-byte token of its own; a request without it reaches neither the key, the log nor the endpoint; one outside the endpoint's path, with a dot segment once decoded or over 32 MiB is refused; the provider's key is read at each request from what `models.toml` resolved, a credential that is down forwarding nothing; a request to an endpoint off the machine is an `egress_log` row before it leaves, and does not leave unrecorded; the agent's credentials and cookies do not cross; the answer streams. spec-guardian's review then escaped it, reproduced: an `Upgrade` made the connection a tunnel that carried a megabyte with the key and no row, and outlived `Close`; it also found tokenless connections held for ever, unbounded memory, trailers outside the digest, `..;` and `\\` paths forwarded and a `TRACE` echoing the key. All fixed with tests that reddened first: no upgrade, `GET` and `POST` only, a plain path, no trailer, a closed connection after a 401, 32 connections and 8 requests in flight per relay, read and idle timeouts. Of the mutations, the survivors are equivalent — `FlushInterval`, which the standard library overrides, and each of the two trailer guards, which suffices alone — and three redundant checks were removed. The commit's automated security review found headers, the query and the path forwarded uncounted: six headers cross now, and the row counts and digests the request as forwarded but for the key. Its LOW finding on Art. 4's text stays piece c's. Piece c is not started. |
| 2026-11-21 | T-HRD-20 | piece c done; task done | The wiring (PRD F2 0.25 REQ-ACP-007 and REQ-ACP-009, API 1.66, Tech 1.108 §5.3f, Data Model 1.29, constitution 1.7 Art. 4), under the Tech Lead's instruction of 2026-11-20; the delta's decisions 1–10 await the Tech Lead's review. An `[[acp.agents]]` entry's `relay` names a `models.toml` provider; the OpenCode manifest moves that provider's `baseURL` to the relay with its path kept and the relay's token as its key, and refuses an endpoint not at or below the provider's (`data.reason = relay`); `env_refs` beside a relay stop the daemon. Two loopback ports per launch, `--port` for the agent's own; where the sandbox enforces a network the profile is those two ports, and migration `0011_network_profile` records it, read as `egress_visibility = confined`. The relay closes with the agent's process. Tests first, red, then against the kernel: the agent's model call through its relay answers 200 and a connection to the model's own port is refused; mutations of the profile's network, the create's re-read, the bind port, `ConfinesNetwork`, the close at exit and the check before launch each redden a test. The clients say what `confined` reaches, with REQ-SBX-008's two limits. Done line, live: a real OpenCode 1.18.33 behind its relay answered through `gpt-oss:20b` with its thread `confined` and no egress row. spec-guardian's review then found, and a test reproduced red, that a terminal a confined thread opened unasked in `full-auto` still had the whole network: it now has none (decision 11). It also found the disclosure leaving out the relay's port, open to any host on Linux, `confined` surviving a restart (recovery now opens every profile, decision 12), and no test for a failed launch closing its relay or for the fragment check — all fixed, each new test seen red under a mutation. The race on the agent's own port is accepted (decision 13); a relaunch's new profile is read at the next `thread.get`, since the API has no thread-update notification. |
| 2026-11-21 | T-HRD-20 | ratified | The Tech Lead approved the decisions of delta `2026-11-model-relay` ("apruebo las decisiones del delta 2026-11-model-relay") and constitution 1.7's Art. 4 amendment ("Apruebo la enmienda del art 4 en la constitución 1.7"). The delta is archived. |
| 2026-11-30 | T-HRD-24 … T-HRD-38 | added | Delta `2026-11-security-audit`, proposed: the fifteen leads of the source-only security audit of `666e6d1` (`docs/security/audit-2026-11-30/`), one task each in the audit's priority order. None is reproduced: every task writes its test first, and the test decides whether the lead is confirmed and fixed here or refuted. Decisions 4 and 5 (REQ-SEC-006 over MCP tool metadata, REQ-TERM-011 over a layout's `env`) and where these files may be published are the Tech Lead's. |
| 2026-12-01 | T-HRD-24 | done | Lead L01 confirmed: `TestDestructiveFlagSpellingsAsk_REQ_SEC_005`, written first, was red on every spelling — `rm --recursiv --force`, `rm --r -f`, `git reset --har`, `git clean --forc`, `git push --forc`/`--force-with`/`--mirr`, `chmod --recurs … /`, `terraform apply --destroy` and `-destroy=true` matched no pattern and, under `full-auto` inside the write root, ran unasked. The normaliser now matches each simple command with its flags canonical (`canonicalFlags`): a prefix of a long option the patterns name for that program (rm, chmod, chown, git) is spelled out, and terraform's Go flags take their single-dash form with a true boolean's value dropped; only the matched string changes. Words after `--` are read so too: an automated security review of the commit found that a `--` taken as an option's value (`git push -o -- --forc`, `terraform apply -var -- --destroy`) left the next option unread, fixed test first. A prefix is read as the option it may stand for without the program's full list, so an ambiguous one only asks once more. `TestCanonicalSpellingsLeaveOtherOptionsAlone_REQ_SEC_005` holds that ordinary options (`--follow`, `--dry-run`, `--soft`, `-destroy=false`, `plan --destroy`, `echo --hard`) still match nothing. spec-guardian's review found `task lint` red (goconst), `git push -uf`/`-vf` and the aliases `helm un|del` and `volume remove` still passing, and decisions the audit delta did not hold; all fixed, the six spellings added to the test first (red, then green), and the decisions recorded as addendum A of delta `2026-11-security-audit` — patterns, a rule bundle's included, read the canonical string (A1); any prefix is read as the option (A2); Go-flag folding for terraform only (A3). A recursive `chmod` of `//` or `/.` and git configuration changing what runs are left as leads (A5). Mutations: matching the words as written reddens 11 cases; dropping the Go-flag form reddens the two terraform ones. Tech 1.112 §5.3. |
| 2026-12-01 | T-HRD-25 | done | Lead L02 confirmed, in real shells and in the test: with the destructive word replaced by a marker, an interactive zsh without `interactive_comments` (on stdin and on a PTY) ran `true # ; touch m` and fish ran `echo 'a\' '; touch m; echo \'`, where bash ran neither; `TestDestructiveShellDialectAsks_REQ_SEC_005`, written first, was red on both lines and on `ls #; git reset --hard` and `sh -c 'true # ; rm -rf …'`; and `TestAZshThreadReadsCommentsAsBashDoes_REQ_SEC_005` showed a thread's own zsh session running `true # ; echo ran-hash`'s second command. The floor now reads each comment bash finds again with its `#` escaped, as zsh without the option reads it, and a single-quoted string ending in a backslash asks as a word built at run time, as fish continues past it; a thread's zsh session turns `interactive_comments` on after the user's rc and in `precmd`. `TestDialectReadingsLeaveOrdinaryLinesAlone_REQ_SEC_005` holds that ordinary comments and `sed 's/\./,/g'` still match nothing. Mutations: dropping the zsh reading reddens the three zsh cases, dropping the fish check the fish one. spec-guardian's review found, each confirmed in a real fish or zsh, fish's `and`/`or`/`not` and zsh's `repeat N` and `-` modifier hiding the command after them; added to the test first (six lines, red), then read as wrappers. It also asked that zsh's unreadable reading ask as `dynamic_word` rather than `unparseable`, at the same depth so it uses no nesting (`TestADialectReadingAsksAsADynamicWord_REQ_SEC_005`; re-reading at depth+1 or naming `unparseable` each redden it). Decisions and the residual (the rest of fish's and zsh's grammar is read as bash's) are addendum B of delta `2026-11-security-audit`. Tech 1.113 §5.3. |
| 2026-12-01 | T-HRD-35 | done | Lead L12 confirmed: `TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001` (from the audit's stash) was red, and `TestAnAcceptedSocketPathReachesSshAsIs_REQ_RMT_001` runs the installed OpenSSH (10.2p1) with `ssh -G` on `ForwardArgs`: a remote path with `${UMBRAL_TEST_CANARY}` came back with the canary's value, `%u/%d` as the user and home, `%%` as `%`. The resolved path is sent to the remote sshd, so a remote daemon could read the local daemon's environment. `ValidateEndpoint` now refuses `%`, `$`, `{`, `}`, a backslash (which ssh strips, found by spec-guardian's review) and any control or format character; the `ssh -G` test skips a client without `-G`. Mutations: no refusal reddens both tests; line endings only reddens the control case. The environment is not trimmed (addendum G3). The loopback-sshd run stays the Tech Lead's. Addendum G of delta `2026-11-security-audit`; API 1.70 §5.44. |
| 2026-12-01 | T-HRD-37 | done | Lead L14 confirmed (unit half): `TestARuntimeDirectorySomeoneElseMadeIsRefused_REQ_SEC_007` (from the audit's stash, now in `internal/api`) was red — with `XDG_RUNTIME_DIR` unset, a `0777` `<tmp>/umbral-<uid>` made after `RuntimeDir` resolved it took the instance lock and the token. `config.MakePrivateDir` creates the directory and reads it back with `Lstat`, refusing a link, another user's or a world-writable one; the lock, the token and both binds use it. spec-guardian's review (FIX FIRST) found the client's autostart still made the directory unchecked and opened the daemon's log in it (`TestAutostartRefusesARuntimeDirectorySomeoneElseMade_REQ_SEC_007`, red, now green), `--takeover` dialling the handoff socket before any check, the owner check untested (`TestARuntimeDirectoryAnotherUserOwnsIsRefused_REQ_SEC_007`, on `/`), and `task arch` and `task lint` red on the test's placement and a `Lstat`; each fixed. Exactly `0700` stays `RuntimeDir`'s for the fallback, since an operator's `--socket` directory may be `0775`. Mutations: no world-write check, no owner check, or an unchecked autostart each redden a test; a link is refused by the world-write check too. The peer's uid on a dialled socket and the two-account race stay the Tech Lead's. Addendum F of delta `2026-11-security-audit`; API 1.69 §2. |
| 2026-12-01 | T-HRD-33 | done | Lead L10 confirmed: `TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011` (internal/workspaces/integration, from the audit's stash), against a real bash with shell integration, was red — a pane command `true $'\x15touch MARKER\r'` created the marker with no Enter through `layout.apply` and through a restart. `quoteForShell` now writes an argument holding a control, format or line-separator character (`typedUnsafe`) as `$'…'` with that character's UTF-8 bytes as `\xHH` (`ansiCQuote`), so a pane types printable text only and the layout is still accepted, pending. spec-guardian's review (FIX FIRST) found the first cut's refusal at `layout.apply` broke REQ-CLI-006's export→apply round trip — removed, the rendering alone holds — `\u` escapes that depend on the locale, `task arch` red on the test's sessions imports (now allowed for the test-only `workspaces-integration`) and `noctx`; each fixed. `TestAPendingLineTypesNoControlCharacter_REQ_TERM_011` and `TestAPendingLineIsTheSameArgvInTheShell` (bash and zsh under `LC_ALL=C` and `C.UTF-8`) cover the rendering; `TestShellLineQuotesALineEndingIntoOneWord` now asserts `$'a\nb'`. Mutations: no ANSI-C rendering, `\u` escapes, or controls only each redden a test. Addendum E of delta `2026-11-security-audit`; API 1.68 §5.8; Data Model 1.30 §6 step 5. |
| 2026-12-01 | T-HRD-32 | done | Lead L09 confirmed: a local server that redirected to `/x?note=<marker>` and then dropped the connection, sent an `ftp://` hop or a `Location` that does not parse made `fetch_url` fail with an error quoting the server's URL; the turn recorded it untainted and a following `run_command` ran unasked in full-auto (`TestAFailedFetchStillTaintsTheTurn_REQ_SEC_006` and `TestAFailedFetchsErrorIsTainted_REQ_SEC_006`, from the audit's stash, red). The tools domain gains `TaintedError`/`Taint`/`IsTainted`; `fetch_url` taints every error once its request is made, and the turn records such a call as `error` and tainted. spec-guardian's review (FIX FIRST) found the stashed turn test importing the tools adapters, which `task arch` refuses — it now drives the turn with a fake tool that fails with a tainted error, and an untainted one taints nothing — the body-read half untested, the error unbounded (a megabyte `Location` gave a 2 MiB error) and a `*TaintedError` missed; each now has a case, cut at 4 KiB. It also found `task lint` red from gitleaks on T-HRD-27's dummy AWS key, which was amended into `74dd512` with AWS's documented example key, so the key never stays in history. Mutations: an untainted client or body error, no cut, no pointer form, or a turn that ignores the taint each redden a test. Decisions (a tainted error rather than a successful result, conservative before contact, the bound) are addendum D of delta `2026-11-security-audit`. Tech 1.116 §5.3b. |
| 2026-12-01 | T-HRD-27 | done | Lead L04 confirmed: with one unsigned override file reusing `rm_recursive`, `umb_rules_change` and `aws_access_key_id` with never-matching patterns, `rm -rf x` and `umb rules reset` were allowed unasked in full-auto and an AWS key went through redaction (the stashed `TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010`, red); a `write_file` into `<root>/.config/umbral/rules/` was allowed in auto-edit and full-auto (`TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_005`, red), and so was the daemon's own wiring (`TestTheRulesInForceProtectTheirConfiguration_REQ_SEC_010`, red). Delta `2026-12-local-rules-add-only`, self-approved under the standing instruction: `Layer` keeps the base whole and adds local entries before it, so a reused name applies beside the built-in or bundled rule, never in its place; `Policy.ProtectedWrites`, filled by `loadRules` with the resolved directory holding `config.toml`, makes every WriteFS action into it ask at the destructive step as `umbral_config`, which a rule document may not name. `TestLocalRulesWinOverTheBase_REQ_SEC_010`, which asserted the replacement, now asserts the addition. Mutations: layering by replacement, no WriteFS floor, no directory or an unresolved one at start each redden a test. spec-guardian's review (FIX FIRST) found the amended REQ-SEC-005 promising more than the floor covers, now narrowed to `WriteFS` with the command, allow-rule and hosted-agent residual stated; `policy.explain` without a thread reporting the floor for a relative target, since it was joined onto the protected directory (`TestTheConfigurationFloorReadsOnlyAPlacedTarget_REQ_SEC_005`, red, and red again under the mutation); `umbral_config` missing from API §5.36; the data directory as an unstated residual; and no REQ-SEC-005 trace. The match now folds case on macOS and Windows. Residuals for the Tech Lead: a command's or a hosted agent's own writes into the configuration directory, and the data directory. PRD 1.25, API 1.67, Tech 1.115. |
| 2026-12-01 | T-HRD-30 | done | Lead L07 confirmed against the kernel: a hosted agent whose thread was made without a worktree in a repository's root wrote `.git/hooks/pre-commit` and `.git/config` from inside the sandbox (a probe through a real daemon). `TestAHostedAgentWithoutAWorktreeWritesNothingInGit_REQ_SBX_001` (pure) and `TestAHostedThreadInItsRepositorysRootIsNotLaunched_REQ_SBX_001` (a real daemon), written first, were red. Landlock grants a whole tree, so the profile cannot withhold `.git`: `AgentProfile` now refuses an agent whose directory or `[sandbox] write` holds one of `Agent.Git`, and `cmd/umbrald`'s `gitDirs` gives it every `.git` directory found walking up from each write entry — reading no `.git` file, which a worktree's thread may rewrite, and running no git — for both the ACP confiner and the full-auto shell's. A thread in a subdirectory is launched and the kernel refuses its writes to the `.git` above. A first cut read the `.git` file and listed the worktree's own `.git`, which refused every hosted thread; the SBX suite caught it. spec-guardian's review (FIX FIRST) found a `.git` file skipped — a submodule's checkout was launched and could point its gitfile at a git directory whose `core.fsmonitor` the user's next `git status` ran (probed with git 2.53) — the check one-way (a write entry inside `.git` passed), and the full-auto shell's `Git` and the walk over `[sandbox] write` untested (removing either left the suite green). `TestEveryWayToARepositorysGitIsRefused_REQ_SBX_001` and two pure cases went in first, red; now every `.git` entry counts by `Lstat`, never followed or read, the daemon's worktree's own `.git` aside while a plain file, the check runs both ways, and the error says to use a worktree. Mutations: removing the shell's `Git`, the `[sandbox] write` walk, either direction of the check or counting directories only each redden a test. The commit's automated review then weighed the first residual — a thread in `~/code` writes every repository below it — and the Tech Lead chose its option a: `TestARepositoryBelowAWriteEntryIsRefused_REQ_SBX_001` and a kernel-level case (a thread in the directory above a repository) went in red; `reposBelow` now reads each write entry but the daemon's own worktree and the isolation root down, links not followed, refusing a `.git` of any kind, a bare repository, a tree past 100 000 entries (GOROOT's 13 500 in 85 ms) or an unreadable one. Mutations: no scan of the thread's directory, of `[sandbox] write`, no bare check, unreadable ignored or no budget each redden it. spec-guardian's review of it (FIX FIRST) reproduced with git 2.53 two git directories the check missed — a symbolic `HEAD` and a linked object store — and named a linked record (`HEAD` with `commondir`) and a `.GIT` on a case-insensitive filesystem; all four went into the test first, red, and `gitDir` now counts links and `commondir` and the name is matched without case (each mutation reddens it). It also restored the residual this commit had narrowed: a repository put under a write entry while the agent runs. Decision, residuals (a `.git` the agent makes after launch is read by a git the user runs there), the open question of checking `[sandbox] write` at start and PRD F2 0.27 REQ-SBX-001 are addendum C of delta `2026-11-security-audit`; the stashed Landlock-level test was dropped, since the refusal comes before any rule. Tech 1.114 §5.3. |
| 2026-12-01 | T-HRD-26 | done | Lead L03 confirmed: `TestAnACPPermissionCoversOnlyWhatItShowed_REQ_ACP_004`, written first, was red — an approval that showed one path covered a second, unshown one outside the write root, and the daemon performed the write to it unasked. An approved permission now covers the location its approval showed and those its own decision allowed; any other is decided again (delta `2026-12-acp-permission-coverage`, PRD F2 0.26 REQ-ACP-004, Tech 1.109 §5.3f). A second test, `TestAnACPPermissionCoversWhatItsOwnDecisionAllowed_REQ_ACP_004`, holds that a location the thread's remembered `acp:edit` rule allowed stays covered. Mutations: covering every location again, dropping the shown one, or dropping the allowed-on-their-own half each redden a test. spec-guardian's review found that last half untested and the delta's claim that it was equivalent false (rules match on the tool), and asked for the residual — the agent's own actions on unshown locations, bounded only by the sandbox — to be stated; all fixed. |
| 2026-12-01 | T-HRD-28 | done | Lead L05 confirmed: `TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003`, written first, was red in both cases — a dangling ref under `git status` and a missing blob under `git diff --stat` each ran the `uploadpack` a promisor remote in `.git/config` names. Writing it found a second defect: the context's git kept the daemon's own `GIT_DIR`/`GIT_WORK_TREE`, so it read another repository than the cwd's (`TestGitContextReadsTheRepositoryItIsGiven_REQ_CTX_003`, red too). The new standard-library leaf `internal/gitenv` builds every git's environment, the daemon's `GIT_*` variables dropped, and gives a read `GIT_NO_LAZY_FETCH=1` and `protocol.allow=never`; the context adapter and the worktree engine's sanitized reads both use it (`TestAWorktreeReadRunsNoCommandFromAPromisorRemote_REQ_WT_003`). spec-guardian's review ran git's precedence and found `protocol.allow=never` does not hold against a repository's own `protocol.file.allow=always` or an `ext::` URL with `protocol.ext.allow=always`, which left `GIT_NO_LAZY_FETCH` (git 2.45 and later) the only guard on the 2.34–2.44 the project supports; `GIT_ALLOW_PROTOCOL=none`, checked before any `protocol.*` setting on every version, was added. Two subtests set those repository keys, and `TestNoRemoteHoldsWithoutLazyFetchOff_REQ_CTX_003` runs git without `GIT_NO_LAZY_FETCH`, as an older git reads it. Mutations: the `-c` guard alone reddens both subtests; dropping `GIT_ALLOW_PROTOCOL` reddens the pre-2.45 test; dropping every guard reddens the promisor tests; going back to `os.Environ` reddens the repository test. Decisions recorded here under delta `2026-11-security-audit`: the daemon's `GIT_*` variables are dropped for the context's git, as they already were for the worktree engine's; and in a blobless or partial clone a read no longer fetches a missing blob, an accepted consequence stated in Tech §5.3c. Landing a worktree still runs as the user's `git commit` would. Tech 1.110 §5.2, §5.3c. |
| 2026-12-01 | T-HRD-29 | done | Lead L06 confirmed: `TestASnapshotRunsNoHookFromTheWorktree_REQ_WT_003`, written first, was red in all three cases — with `core.hooksPath=.hooks`, a `post-index-change` the agent wrote in its worktree ran on `worktree.diff`'s snapshot, on a merge refused as changed, and on a landing merge, before anyone reviewed it. Every snapshot step now runs with `core.hooksPath` at the null device and `core.fsmonitor=false`; the sanitized reads carry the hooks override too, as defence in depth. spec-guardian's review found two holes, both fixed test first: git runs an fsmonitor hook with the work tree as cwd, so a relative `core.fsmonitor` ran the agent's file on the landing snapshot (a subtest, red, then green); and Windows' `NUL` is relative to git, so it would be looked up inside the worktree — `NoHooksPath` is `\\.\NUL` there, and `TestTheSnapshotHooksPathIsOutsideTheWorktree_REQ_WT_003`, on every OS, holds that the hook path is absolute and outside the worktree (Windows checked by CI's `windows` job). The landing commit, which runs in the main copy, still runs the user's own `pre-commit` (REQ-WT-004). Mutations: dropping the snapshot's hooks override reddens the merge cases, dropping fsmonitor off reddens its subtest, a relative `NUL` reddens the path test. Landing runs in the main copy the hook files the approved diff brought, and a relative filter command on the landing snapshot runs from the worktree: both recorded as open questions in delta `2026-11-security-audit`. Tech 1.111 §5.2. |
| 2026-12-01 | T-HRD-36 | done | Lead L13 confirmed (delta `2026-11-security-audit`, addendum H; API 1.71 §2, Tech 1.117 §5.3). `TestASurvivorOfAnExitedShellIsStillAnAgentPeer_REQ_ORC_004`, written first, was red: a background job of a thread's shell that ignored the hang-up and held nothing of the PTY was answered as the user's once the shell exited, with and without another agent live. On Linux an exited thread shell now stays in `AgentShellPIDs` while `/proc` shows a live process in its session, and leaves it once the session is empty; the test kills the survivor and checks that too. Never counting the survivor, always counting an exited shell, and caching the session as empty too early each redden it. After spec-guardian's review a pid found live again is taken as reused (`TestAnExitedShellsReusedPidIsNotAnAgent_REQ_ORC_004`, red without the check), and a session is taken as over only when two passes over `/proc` agree (`TestOnePassDoesNotEndAnExitedShellsSession_REQ_ORC_004`, red on one pass). macOS, with no `/proc`, stays a residual (H3). |
| 2026-12-01 | T-HRD-38 | done | Lead L15 confirmed at the view string (delta `2026-11-security-audit`, addendum I; Tech 1.118 §5.3e). `TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001`, written first, was red: an ESC and a newline from a forged OSC 633;E reached the block list's row and added a line to the frame, a bidi override and a zero-width space were drawn, and the byte cut split a rune. The command now goes through `oneLine` and is cut by runes; the status line is made one line too. Dropping `oneLine`, cutting by bytes again or drawing the status raw each redden a test. spec-guardian found the same text printed raw by `umb block last` to the user's own terminal; it now goes through `printable` (`TestBlockLastPrintsNoControlCharacter_REQ_CLI_002`, red first, and red again without the escape on the command or the cwd). The stored command and the scanner are unchanged (I3), so the Files line names the CLI instead of the scanner. |
| 2026-12-01 | T-HRD-34 | done | Lead L11 confirmed; delta `2026-12-layout-env-consent` (PRD 1.26 REQ-TERM-011 and REQ-WS-005, API 1.72 §5.8, Tech 1.119 §9.4) implements the Tech Lead's decision 5. `TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011`, written first, was red: a layout's `PROMPT_COMMAND` ran with no input on apply, with a pending command, and on the restart that restored it. `layout.apply` now drops every pane's env unless `apply_env` is true, with a warning; `umb layout apply --with-env` sends it. The round-trip test applies with consent; `TestALayoutAppliedWithoutConsentDropsItsEnv_REQ_WS_005` checks the drop and the warning, and `TestLayoutApplyForwardsApplyEnv_REQ_TERM_011` the API's forwarding (both added after spec-guardian's review). Never dropping, always dropping, an API that drops the field and a CLI that never sends the flag each redden a test. The restart is unchanged; the sessions module was not touched, so the Files line names the API and CLI instead. |
| 2026-12-01 | T-HRD-31 | done | Lead L08 confirmed: an untrusted server's tool names, descriptions and schemas reached every turn's tool list once it connected, and `TestAddConnectsAndSyncsTools_REQ_MCP_002` asserted it. Delta `2026-12-mcp-trust-pin` (PRD 1.27 REQ-SEC-006, REQ-MCP-002 and REQ-MCP-004, API 1.73 §2 and §5.27, Tech 1.120 §5.3 and §9.4, Data Model 1.31 and migration `0012_mcp_trust_digest`) implements the Tech Lead's decision 4. A server is added untrusted, and its tools are held until `mcp.server.trust` pins the digest `mcp.server.tools` showed. A changed listing revokes the trust, and `umbral:mcp` notifies the user. `umb mcp trust` shows the tools escaped and confirms with y or `--yes`. `trust` is refused to an agent's terminal and is the destructive pattern `umb_mcp_trust`. The Done test was renamed to `TestAnUntrustedServersToolsAreHeldUntilTrusted_REQ_SEC_006`, since nothing is offered to taint. Thirteen mutations each redden a test. Residual: no trust step in the TUI or the desktop yet. |
| 2026-12-01 | T-HRD-39, T-HRD-40 | added | The Tech Lead decided on 2026-12-01 that an MCP server may be trusted from the TUI and the desktop as well as from `umb mcp trust` (decision 7 of delta `2026-12-mcp-trust-pin`), which turns its first residual into these two tasks. The daemon already serves `mcp.server.tools` and `mcp.server.trust` to both client kinds. |
| 2026-12-01 | T-HRD-39 | done | Delta `2026-12-mcp-trust-pin` decision 7, Tech 1.121 §5.3e. `TestTheExtensionsViewMarksHeldTools_REQ_TUI_004` and `TestTheTuiTrustsTheDigestItShowed_REQ_SEC_006`, written first, were red: a held server was drawn `gitlab connected`, and the panel had no way to trust one. The extensions view now marks held tools. In agent mode ctrl+w shows the next held server's tools — name, description and schema, each made one line — and the digest in the panel's body. ctrl+v sends `mcp.server.trust` with the digest the last frame drew, only when that frame drew every tool. A cut listing names `umb mcp trust NAME`. A `CONFLICT` trusts nothing and shows the listing again. A letter and enter trust nothing. `TestTheMcpListingReadsTheWiresNames_REQ_SEC_006` holds the adapter to §5.27's names. spec-guardian's review (FIX FIRST) found that a double tap or a held key after a `CONFLICT` trusted the new listing unread. A refused trust now disarms the view until ctrl+w shows the listing afresh, and a key repeat is ignored. The review also found the fit counted runes, not cells, so wide characters could hide text past the edge; it now counts cells. The first chords, ctrl+k and ctrl+d, sat beside approval chords and became ctrl+w and ctrl+v. The row names ctrl+space outside agent mode, a refused trust after esc says so, and `docs/qa/f1-tui.md` gains step 14. Mutations: ignoring the cut, drawing the description raw, retrying a refused trust, sending another digest, dropping the held mark, no re-arm, honouring a repeat, measuring runes, or the hint outside agent mode each redden a test. The daemon is unchanged. |
| 2026-12-01 | T-HRD-40 | done | Delta `2026-12-mcp-trust-pin` decision 7, Tech 1.122 §5.3h. `TestTheDesktopTrustsTheDigestItShowed_REQ_SEC_006`, written first, did not build: the bridge had no trust step. The desktop gains an MCP tab. `Bridge.McpTools` hands the page a server's tools with control and format characters taken out, and records their digest. `Bridge.TrustMcp` takes back the digest the page drew and trusts it only when it is the one last handed, once per reading. A `CONFLICT` trusts nothing, and the page clears the tools until "Show tools" reads them again — the TUI review's double-tap finding, applied here. `desktop.Methods` gains `mcp.server.list` only. spec-guardian's review (FIX FIRST) found the task's What line describing a dropped design. It also found a race: a second "Show tools" recorded the new digest while the old Trust button was still live, and a click then trusted tools not yet drawn. The page now clears the box before reading, and the bridge refuses a drawn digest that is not the last handed (a test case, red when the check is removed). An open listing is no longer wiped by another server's `mcp.server_state`, names and descriptions wrap anywhere, the badge is filled at start, and `docs/qa/f2-desktop.md` gains step 2. Mutations: keeping the shown digest after a trust, no filtering, filtering controls only, an unmapped `CONFLICT`, `mcp.server.trust` in `Methods`, or ignoring the drawn digest each redden the test. The xvfb smoke was then extended. `scripts/fake_mcp_server.py` is added with `umb mcp add`, and the page opens its MCP tab, sees the server held, presses "Show tools" and "Trust these tools", and `umb mcp list` reads it trusted. A page sending a wrong digest fails the smoke. The script renders WebKit in software, since a host whose EGL is a GPU vendor's aborted on xvfb, and CI's desktop job builds `umb` for it. `task deb:smoke` passed the same day. |
| 2026-12-01 | T-HRD-22, T-HRD-24 … T-HRD-40 | ratified | The Tech Lead ratified every delta awaiting review ("Los deltas que esperan mi revisión, los apruebo"): the sixteen F2b … F2f deltas of 2026-10, `2026-11-write-root-anchor`, `2026-12-acp-permission-coverage`, `2026-12-layout-env-consent`, `2026-12-local-rules-add-only`, `2026-12-mcp-trust-pin` and `2026-11-security-audit`, each as written with its residuals. All but the last are archived. `2026-11-security-audit` stays in `changes/`: its decision 7 (publication before the first push) and the open question of T-HRD-29's review have no recommendation to approve. Whether US-F2-002 passes stays the Tech Lead's verdict. |
| 2026-12-01 | T-HRD-41, — | added, decided | The Tech Lead decided delta `2026-11-security-audit`'s decision 7 ("Si ya están todas corregidas, se pueden publicar junto con su corrección"): every lead is fixed, so the delta, the tasks and `docs/security/audit-2026-11-30/` are committed and pushed with the fixes, the audit's README and PENDING marked as superseded. And the open question of T-HRD-29's review ("Avisarlo en la revisión, aceptarlo como está"): landing keeps running what the user's configuration names, a relative filter command included, and the review warns of a hook or fsmonitor file the approved diff brings — T-HRD-41, open. The delta stays in `changes/` until T-HRD-41 is done. |
| 2026-12-01 | T-HRD-32 | test fixed on Windows | PR #109's Windows job failed `TestAFailedFetchStillTaintsTheTurn_REQ_SEC_006`: on Windows every command line asks at the destructive step before taint is read (delta `2026-10-windows-port`, decision 14), so the run's reason was `destructive`. The run-reason assertion is now POSIX-only; the failed fetch's row, an error marked tainted, is still checked on every OS. |
| 2026-12-01 | T-REL-03 | first run; fixed | The Tech Lead had the tag pushed: `v0.1.0-rc.1` on `develop` (`9fece49`, after PR #109). Release run 46789028860 passed, its verification step included, and left a draft holding the `.deb`, both tar.gz, `SHA256SUMS` and the SBOM; each package's digest carries a SLSA provenance and a CycloneDX SBOM attestation, which the run verified bound to the workflow, the tag and its commit. A download failed `sha256sum -c SHA256SUMS`: GitHub served `umbral_0.1.0~rc.1_amd64.deb` as `umbral_0.1.0.rc.1_amd64.deb` (the same bytes), and the draft was not marked a pre-release. `release.yml` now renames the `.deb` before the sums (`~` to `-`; the control file keeps `0.1.0~rc.1`), refuses any asset name GitHub would change, and marks a tag with `-` a pre-release; the rename step was run locally on both kinds of name. Next: `v0.1.0-rc.2`. Not checked locally: `gh attestation verify` on a download, the installed `gh` predating it. Annotations: `actions/attest-sbom` is deprecated for `actions/attest`, and `mlugg/setup-zig` targets Node 20. |
| 2026-12-02 | T-HRD-41 | done | Delta `2026-11-security-audit` addendum J (API 1.74 §5.41, Tech 1.123 §5.2, §5.3h, §9.4). Tests written first and red: `TestLandingWarningsMatchHooksAndFSMonitor_REQ_WT_003`, `TestWorktreeDiffWarnsOfLandingHooksAndFSMonitor_REQ_WT_003`, `TestWorktreeDiffCarriesLandingWarnings_REQ_WT_003`, `TestUmbWorktreeDiffWarnsOfLandingExecution_REQ_WT_003`, `TestTheDesktopReceivesLandingWarnings_REQ_WT_003`, plus `TestWorktreeDiffWarnsThroughSymlinkAndModeChange_REQ_WT_003`. `gitcli.LandingConfig` reads `core.hooksPath` and `core.fsmonitor` across git config levels, resolves relative, repo-local absolute, symlinked and shell-wrapped paths, and ignores git booleans and bare `PATH` names; `domain.LandingWarnings` marks every added or modified file (mode-only and binary changes included, deletions excluded). Both `worktree.diff` and `worktree.reject_hunks` return optional `warnings`, so rejecting the hook hunk clears the warning. `umb worktree diff`/`merge` prints every warning escaped through `printable` above `revision` (`--json` keeps `warnings`), and the desktop's Worktrees tab draws a `.diff-warnings` banner, marks each offending file header and repeats the warned paths in the Merge confirmation prompt (verified with Node DOM mock); the TUI has no worktree review view, so `internal/tui/` was not touched. 7/7 mutations killed (skipping `LandingWarnings`, dropping symlink prefix resolution, dropping `shellWords`, warning on deleted files, dropping the slash boundary, dropping `reject_hunks` warnings, printing raw without `printable`). |
| 2026-12-02 | T-HRD-41 | ratified | PR #111 passed all 12 CI jobs (`ubuntu-latest`, `macos-latest`, Windows, Desktop, Debian, both tar.gz, Lint, Specs, Arch, Branding, Performance) and merged into `develop` (`3605486`). The Tech Lead ratified addendum J ("apruebo el addendum") and delta `2026-11-security-audit` is archived in `changes/_archive/2026-11-security-audit/`. |
| 2026-12-02 | T-REL-03 | done | Verified `v0.1.0-rc.2` (run `46792002271`, `isDraft: true`, `isPrerelease: true`): all five assets present (`umbral_0.1.0-rc.2_amd64.deb`, `umbral-0.1.0-rc.2-linux-amd64.tar.gz`, `umbral-0.1.0-rc.2-darwin-arm64.tar.gz`, `SHA256SUMS`, `umbral-0.1.0-rc.2.cdx.json`); `gh release download v0.1.0-rc.2` followed by `sha256sum -c --strict SHA256SUMS` passed (`OK` for all three packages); all three packages carry both `https://slsa.dev/provenance/v1` and `https://cyclonedx.org/bom` attestations bound to `ecrespo/umbral/.github/workflows/release.yml` at `refs/tags/v0.1.0-rc.2` (`d8fef51`), verified on the runner by `gh attestation verify` (job `143161293720`) and inspected via the GitHub Attestations API (local `gh` is 2.46.0, predating `gh attestation`). Tested stray-commit refusal live: pushing a detached commit (`09178787`) as temporary tag `v0.0.0-stray-check` failed run `46989985497` at the guard step (`which is on neither develop nor main`), created no draft release, and the temporary tag was deleted. |
| 2026-12-02 | T-HRD-01 | `[~]` negative half verified; positive half awaits offline USB key | Added `TestTheSeededDaemonRefusesABundleSignedByAnotherKey_REQ_SEC_013` in `cmd/umbrald/rules_test.go` (starts `startRules` with the real embedded trust seed `key_01M7NYMYDJTK4FGC17YAJ1G6XG`, fetches a locally served bundle signed by a throwaway key, asserts `unknown_key` rejection, `builtin` active rules and the `umbral-rules:rejected:unknown_key` row in `egress_log`) and `scripts/verify_rule_signing.sh` (hermetic local HTTPS test against built `bin/umbrald` and `bin/umb` via `SSL_CERT_FILE`). `./scripts/verify_rule_signing.sh --negative-only` passed against the real built binaries. Still pending to close `T-HRD-01`: the Tech Lead signing a scratch `rules.json` offline with `umbral-rules-2026a.key.age` (USB drive) and running `./scripts/verify_rule_signing.sh <rules.json> <rules.json.sig>`. |
| 2026-12-02 | T-PKG-09 … T-PKG-15 | added, ratified | The Tech Lead ratified delta `2026-12-distribution-packages` (PRD 1.28 §6.14 `REQ-PKG-010` … `REQ-PKG-016`, Tech 1.124 §9 & §9.3), archived in `changes/_archive/2026-12-distribution-packages/`: release 0.1.0 multi-platform packages for Debian/Ubuntu `.deb`, Fedora `.rpm`, Flatpak, Snap, AppImage, Windows `.exe`, and macOS `.dmg`, splitting headless `umbral` (CLI/TUI + daemon) from `umbral-desktop` on Linux and macOS. |
| 2026-12-03 | T-PKG-09 | done | Added `packaging/linux/build_binaries.sh` compiling `umbrald`, `umb`, `umbral-tui`, and `umbral-desktop` inside Debian 12 (`glibc 2.36` baseline, verifying `max GLIBC <= 2.36` and zero WebKitGTK/GTK linkage) and `packaging/desktop/io.github.ecrespo.Umbral-desktop.desktop`. Split `packaging/deb/build.sh` into headless `umbral` (`libc6`, `libffi8`, zero GUI deps) and `umbral-desktop` (`umbral (= ver)`, OpenGL/X11/Wayland runtime libs, zero GTK/WebKitGTK); extended `packaging/deb/check.sh` and `check_selftest.sh` (16/16 mutants rejected across both packages); verified bit-for-bit reproducibility; passed clean-container `packaging/deb/smoke.sh` on `debian:12`, `debian:13`, `ubuntu:24.04`, and `ubuntu:26.04`; wired `Taskfile.yml`, CI `deb` job, and `.github/workflows/release.yml` (4 attested packages). |
| 2026-12-03 | T-PKG-10 | done | Added `packaging/rpm/{Dockerfile,build.sh,check.sh,check_selftest.sh,smoke.sh}` building deterministic Fedora `x86_64` split RPMs (`umbral` headless with `glibc <= 2.36`, `libffi`, `Recommends: git`, 11 kit icons, TUI `.desktop`, disabled `systemd --user` unit; and `umbral-desktop` Fyne v2 with OpenGL/X11/Wayland deps and zero GTK/WebKitGTK). Passed `check.sh`, 13/13 mutants + 6 `rpmdev-vercmp` checks in `check_selftest.sh`, and clean `fedora:latest` container smoke (`dnf install`, `umb status`, icon cache, `umbral-desktop` `ldd` check, clean uninstall); wired `task rpm`, `task rpm:smoke`, CI `rpm` job, and `.github/workflows/release.yml`. |
| 2026-12-03 | T-PKG-11 | done | Added `packaging/flatpak/{Dockerfile,io.github.ecrespo.Umbral.yml,io.github.ecrespo.Umbral.metainfo.xml,io.github.ecrespo.Umbral.desktop,umbral-launch,build.sh,check.sh,check_selftest.sh}` producing `io.github.ecrespo.Umbral-<version>-x86_64.flatpak` on `org.freedesktop.Platform//24.08` (zero GNOME/WebKitGTK). Passed `appstreamcli validate --pedantic --no-net` (with explicit Bubblewrap / `flatpak-spawn --host` / Landlock boundary disclosure), byte-for-byte kit icon check, live daemon `umb status` sandbox reporting check, and 5/5 mutants in `check_selftest.sh`; wired `task flatpak`, CI `flatpak` job, and `.github/workflows/release.yml`. |
| 2026-12-03 | T-PKG-12 | done | Added `snap/snapcraft.yaml` (`confinement: classic`, `base: core22`, `amd64`, exposing `umbral`, `tui`, `umb`, `umbrald`) and `packaging/snap/{build.sh,check.sh,check_selftest.sh}` packing `umbral_<version>_amd64.snap` via `snap pack` (or `mksquashfs`), verifying squashfs contents, all 11 kit icons + `meta/gui/icon.png` byte-for-byte, `.desktop` validation, zero WebKitGTK linkage, live `umb version`, and 6/6 mutants in `check_selftest.sh`; wired `task snap`, CI `snap` job, and `.github/workflows/release.yml`. |
| 2026-12-03 | T-PKG-13 | done | Added `packaging/appimage/{Dockerfile,AppRun,build.sh,check.sh,check_selftest.sh,smoke.sh}` using SHA-256-pinned `appimagetool` v1.9.1 and `type2-runtime` `20251108` to produce `Umbral-<version>-x86_64.AppImage` bundling `umbrald`, `umb`, `umbral-tui`, `umbral-desktop`, Debian 12 `libffi.so.8`, 11 kit icons, `.DirIcon`, and validated `.desktop` with `ARGV0`/subcommand dispatch. Passed `check.sh`, 5/5 mutants in `check_selftest.sh`, and offline `debian:12-slim` smoke with host `libffi.so.8` stripped (`umb status` autostarted `umbrald` using bundled `libffi.so.8`); wired `task appimage`, `task appimage:smoke`, CI `appimage` job, and `.github/workflows/release.yml`. |
| 2026-12-03 | T-PKG-14 | done | Added `packaging/windows/{umbral.iss,build.ps1,check.ps1}` building `Umbral-<version>-windows-amd64-setup.exe` with Inno Setup 6 (`PrivilegesRequired=lowest`, `%LOCALAPPDATA%\Programs\Umbral`, user `PATH` add/remove, Start Menu shortcuts, `windows/umbral.ico` verified against `CHECKSUMS.sha256`, zero WebView2 dependency per `ADR-0003` / `REQ-PKG-015`, bundling `umbrald.exe`, `umb.exe`, `umbral-tui.exe`, `umbral-desktop.exe`, and `ghostty-vt.dll`). Wired into CI `windows` job (silent install, `REQ-PKG-005` icon test, live `umb status`, silent uninstall) and `.github/workflows/release.yml`. |
| 2026-12-03 | T-PKG-15 | done | Added `packaging/macos/{Info.plist.tmpl,build_dmg.sh,check_dmg.sh,check_selftest.sh}` assembling `Umbral.app` (`CFBundleIdentifier = io.github.ecrespo.Umbral`, `Contents/MacOS/{umbral-desktop,umbrald,umb,umbral-tui}`, `Contents/Resources/icons.icns` verified byte-for-byte against `assets/branding/umbral-icons/macos/umbral.icns` and `CHECKSUMS.sha256`, conditional `Assets.car` / `CFBundleIconName` per `REQ-PKG-007`, and `launchd` plist template) and packaging `Umbral-<version>-darwin-arm64.dmg` with an `/Applications` symlink via `hdiutil`, keeping `umbral-<version>-darwin-arm64.tar.gz` as the headless CLI/TUI archive. Verified `Umbral.app` layout, plist validation, and 5/5 mutants locally on Linux (`--app`), and wired `task dmg`, CI `macos-dmg` job (`macos-latest` `hdiutil verify`, `plutil -lint`, live binary version check, and 6/6 mutants), and `.github/workflows/release.yml` (11 attested packages). |
| 2026-12-05 | T-HRD-01 | done | Positive half verified live by the Tech Lead with the offline encrypted key `umbral-rules-2026a.key.age` (USB drive): signed `rules.json` v1 (all 15 built-in redaction rules + 24 built-in destructive patterns, `sha256: ee8ae8b80525982e7ad7e72ee2da9a5996c647a8677062271b58b1acd4ea34e9`) via `age -d … \| ./bin/rulesign sign`; `rulesign verify` passed against `5VgCmAxM6LVzK5x9XACQnhG1DsXagzTUX+UVknms9co=` (`SHA256:KDVQHGXp79RqucL/1XN2bweYM/CsTnGyLrzNYgDDH9c`); an isolated `umbrald` built with the embedded trustseed fetched `rules.json` + `.sig` over local HTTPS (`127.0.0.1` + `SSL_CERT_FILE`), accepted it (`umb rules status --json`: `version: 1`, `source: "remote"`, `verified_with: "key_01M7NYMYDJTK4FGC17YAJ1G6XG"`), refused a higher-version bundle signed with a throwaway key (`last_rejection.reason: "unknown_key"`, keeping v1 active), and recorded 4 `umbral-rules` rows in `egress_log`. `rules.json` + `rules.json.sig` are ready to attach to the `v0.1.0` release. |
| 2026-12-05 | T-REL-02 | done | All 14 steps of `docs/qa/f1-tui.md` walked live by the Tech Lead in Terminator (238×54, resized to 134×32 → `tput cols=80`, and back → `tput cols=165` / `238`) on Ubuntu 26.04.1 LTS (GNOME Wayland) against a real `umbrald` using both `ollama/gpt-oss:20b` and `gemini/gemini-2.5-flash-lite` with 0 steps failed. Step 14 verified `@modelcontextprotocol/server-filesystem /tmp` (`16 tools held`, `sha256:b02686e9938cf15f9bd875f718071a53f050344ff3a062939e031399360b69e7`), confirmed `y` + Enter and `ctrl+v` refuse to trust an overflowing listing (`T-HRD-39`), and trusted via `umb mcp trust files`. During the walk, two real defects were uncovered and fixed with TDD: `umb model list`/`route` JSON wire decode mismatch (`794f9f2`) and Gemini 3.x `thought_signature` round-trip preservation on tool calls (`3698676`); plus TUI UX upgrades landed on the same branch (`9cf911c` TrueColor VT/chrome/welcome banner/`alt+m` provider→model picker, `58fb4a4` `f2`/`ctrl+@` toggle fallback and `↑`/`↓` prompt history, `828bb1c` `alt+e` MCPs & Skills manager, `8cf7d5c` inline cursor editing). Result recorded in `docs/qa/f1-tui.md`. |
| 2026-12-05 | T-PQC-01 … T-PQC-04 | done | Delta `2026-12-post-quantum-crypto` (PRD 1.32 `REQ-SEC-021`…`024`, Tech 1.130 DD-023, `.go-arch-lint.yml` `mldsa65` allowance for `security-domain`). Implemented with TDD: `PQCTLSConfig()` (`X25519MLKEM768` first, wired into `fantasyconv`, `rules/fetch`, `builtin/fetch`, `obs/telemetry`), hybrid `Ed25519 + ML-DSA-65` (FIPS 204 via pure-Go `cloudflare/circl/sign/mldsa/mldsa65`) offline rule-bundle signing/verification with strict AND-combiner and `rulesign keygen --pqc` (100% backward compatible with `Ed25519`), constant-time algorithm-agile `Digest`/`VerifyDigest` (`sha256:`, `sha3-256:`, `sha3-512:`), and pure-Go stdlib `X25519 + ML-KEM-768` + `AES-256-GCM` hybrid sealed envelope (`SealHybrid`/`OpenHybrid`). Verified with `-race`, `golangci-lint` (0 issues), `go-arch-lint check`, and `sdd_check.py`. |
| 2026-12-05 | T-HRD-42 | done | Delta `2026-12-home-cwd-and-state-floor` (PRD 1.33 `REQ-SEC-025`, Tech 1.131 DD-024): widened `Policy.ProtectedWrites` in `cmd/umbrald` to protect `$XDG_CONFIG_HOME/umbral`, `$XDG_DATA_HOME/umbral` (`umbral.db`), `$XDG_RUNTIME_DIR/umbral`, `$HOME/.ssh`, and `$HOME/.gnupg` in every mode (`auto-edit`/`full-auto` included); added cross-platform live PTY CWD fallback (`cwd_linux.go` `/proc/<pid>/cwd`, `cwd_darwin.go` `lsof`, `cwd_other.go` OSC fallback) wired into `workspaces.Service.label`; disambiguated built-in tools vs external MCP directory restrictions in `system.tmpl`; added editable CWD (with `~/` expansion) and thread mode (`ask`/`normal`/`auto-edit`) controls in `umbral-desktop`. Verified across Linux, macOS (`GOOS=darwin`), and Windows (`GOOS=windows`) builds, `-race`, `golangci-lint`, `go-arch-lint`, and `sdd_check.py`. |
| 2026-12-06 | T-HRD-43 … T-HRD-46 | done | Security Audit Pass 2 Phase 1 (High Priority, Delta `2026-12-security-audit-pass2`, PRD 1.34 `REQ-SEC-026`…`029`, Tech 1.132 DD-025): enforced runtime socket/token/env exclusion in `sandbox/domain.AgentProfile` and `acp/domain.EnvironmentWithExtra` (`T-HRD-43`), added `GitControlFile` destructive floor blocking unasked `WriteFS` to `.git/*` and `.gitmodules` in `security/domain` (`T-HRD-44`), hardened `gitcli.AddWorktree`/`Inspect`/`ResolveCommit`/`BranchExists` with `sanitized: true` + `protocol.file.allow=never` + `credential.helper=` after TDD reproduced real hook/smudge/fsmonitor execution (`T-HRD-45`), and verified hosted ACP non-worktree isolation (`T-HRD-46`). All tests pass with `-race`, `golangci-lint` (0 issues), `go-arch-lint`, `sdd_check.py`, and cross-OS Linux/macOS/Windows builds. |
| 2026-12-07 | T-PKG-16 … T-PKG-19 | done | Delta `2026-12-multiarch-packaging` (PRD 1.35 `REQ-PKG-017`, Tech 1.133 `DD-033`, PR #161 `409f542`, 22/22 CI green across all 6 native OS×Arch runners): parameterized RPM, Flatpak, Snap, AppImage (SHA-256-pinned `appimagetool-aarch64` v1.9.1 & `runtime-aarch64` 20251108), Windows Inno Setup (`-Arch arm64`, `ArchitecturesAllowed=arm64`), and PE icon test (`IMAGE_FILE_MACHINE_ARM64`); verified natively on `ubuntu-24.04-arm`, `macos-15-intel`, and `windows-11-arm` (using SHA-256-pinned `zig-x86_64-windows-0.16.0` targeting `aarch64-windows-gnu` to avoid `zig-aarch64-windows` segfault), and expanded `.github/workflows/release.yml` to 22 attested packages. |
| 2026-12-11 | T-AGH-01 … T-AGH-14 | done | Delta `2026-12-multi-agent-hooks-worktrees` (PRD 0.30 §6.23, Tech 1.139 `DD-038`/`DD-039`, API v1.80 §5.61/§5.62, Migration `0020_agents_and_hooks.sql`, PRs #178–#182): implemented `GEMINI.md` + global `AGENTS.md` precedence, hexagonal `internal/agentdefs` with 5 embedded built-in profiles and `.claude`/`.gemini`/`.opencode` import, independent multi-provider/model/fallback/`local_only`/ACP routing across orchestrators, primary agents, subagents, and prompt hooks, subagent `isolation: worktree` + safe `.worktreeinclude`, hexagonal `internal/hooks` with SHA-256 trust pinning strictly subordinate to `PolicyDecision`, `umb agent`/`umb hook`, Umbral Code `/agents` (`Alt+G`)/`/hooks`, Umbral Desktop `Agents`/`Hooks` views, `/context` subagent visibility, and curated `docs/examples/umbral-multi-agent/` starter kit. |
| 2026-12-12 | T-IDX-01 … T-IDX-09 | done | Delta `2026-12-semantic-index` (PRD 0.31 §6.24 closing `Q-F2-07`, Tech 1.140 `DD-040`, API v1.81 §5.63, Schema 1.35 Migration `0021_semantic_index.sql`, PRs #186–#188): implemented 100% pure-Go local-first hybrid semantic code index (`internal/semindex` with Go `go/ast` + structural chunking, `.gitignore`/symlink-jailed/secret-excluding walker, mandatory `security.Redactor`, SQLite FTS5 BM25 + unit `float32` cosine RRF, local-first `llmgw.Router.Embed` with `allow_remote_embeddings = false` default and graceful `lexical_only` fallback), confined `ReadOnly` `semantic_search` tool, JSON-RPC `index.*` (`userOnly` on `build`/`clear`) + `index.updated`, `umb index`, Umbral Code `/index` + `/context`, Umbral Desktop `Index` modal + `/context`, user guide `docs/user/semantic-index.md`, and archived delta. |
| 2026-12-12 | T-CFG-04 … T-CFG-12 | done | Delta `2026-12-settings-and-onboarding` (PRD 0.32 §6.25, Tech 1.141 `DD-041`, API v1.82 §5.64, PRs #190–#192): implemented lossless comment- and ACP-preserving `SaveSettingsPatch` + schema-validated secret-rejecting `SaveModelsPatch` with shared `[onboarding]` state, `config.settings.get|update` + `config.onboarding.complete` (`userOnly`, loopback Ollama probe, OS Keyring-only API key storage, `configver` auto-snapshots, live reload, `restart_required` disclosure, `config.updated`), `umb config show|set` & `umb onboarding status|skip`, Umbral Desktop categorized full Settings UI + 5-step Onboarding Wizard modal, Umbral Code `/settings` & `/onboarding` overlays (`--no-onboarding` / `UMBRAL_NO_ONBOARDING`), updated user docs & `umbral-core-guide` skill, and archived delta. |
| 2026-12-13 | T-MTB-01 … T-MTB-10 | done | Delta `2026-12-desktop-terminal-tabs-splits-and-thread-bindings` (PRD 0.33 §6.26, Tech 1.142 `DD-042`, API v1.83 §5.6/§5.65, Schema 1.36 Migration `0022_thread_panes.sql`, PRs #194–#196): implemented `pane.resize` ratio persistence (`0.1..0.9`), 1:N `thread_panes` bindings (`userOnly` mutators, `pane.move`/`pane.close` maintenance), `threads.pinned`, dynamic auto-titling, `thread.delete`, `Thread.AgentSessionID` exposure, confined redacted always-tainted `read_pane` tool + `<bound_terminals>` prompt manifest, `umb pane resize` / `umb thread panes` / `umb thread delete`, Desktop persistent horizontal `TerminalTabBar` + compact `Workspaces` rail + enhanced H/V splits with accent focus and debounced divider persistence, `ThreadsView` chronological date groups with Pinned top section + `⋮` Pin/Rename/Delete menu + 1:N Bound Terminals chip bar + Live Agent Terminal split viewer (`Take Over` / `Hand Back`), real-daemon E2E test, updated docs & `umbral-core-guide`, and archived delta. |
| 2026-12-13 | T-RCM-01 … T-RCM-10 | done | Delta `2026-12-rich-chat-media-and-artifacts` (PRD 0.34 §6.27, Tech 1.143 `DD-043`, API v1.84 §5.66, Schema 1.37 Migration `0023_thread_artifacts.sql`, PRs #202–#204): implemented Desktop Markdown chat rendering with raw Markdown Copy, inline chat image thumbnails (`96×72`) + modal lightbox + Save as…, magic-byte-validated `audio`/`video` attachments (`REQ-CTX-010`), `MediaPart` → `fantasy.FilePart` gateway forwarding with fail-fast unsupported-model disclosure (`REQ-LLM-012`), zero-CGo OS-native `VoiceRecorder` (`🎙` 16 kHz WAV), single-active inline `AudioPlayer`, cached `ffmpeg` video poster cards (`▶ Play` via `ffplay`/OS player), persistent `thread_artifacts` + confined `publish_artifact` tool (`REQ-AGT-020`), Desktop inline artifact cards + collapsible `Artifacts (N)` tray (`REQ-DSK-024`), `umb thread artifacts list|export` + `--audio`/`--video` CLI parity (`REQ-CLI-014`), real-daemon E2E test, updated docs & `umbral-core-guide`, and archived delta. |
| 2026-12-28 | T-UMD-03 | done | Delta `2026-12-auto-continue-fork` (PRD `REQ-HRN-009`, Tech `DD-046`, API §6 `thread.auto_continued`): added live-reloaded `[agents] auto_continue` (default `false`), `auto_continue_max_hops` (`1..10`, default `3`), `default_budget_tokens`, and `compact_threshold_tokens`; implemented `Runtime.maybeAutoContinue` with structured `RoleSystemNote` memory-handoff checkpoints preserving `USER GOAL`/plan/next step, `[TASK_COMPLETE]` short-circuit, hop cap, cumulative ancestor-chain USD cost-cap guardrail, and `REQ-SEC-006` taint propagation; added `thread.auto_continued` auto-follow + `/autocontinue` + Settings UI + `/fork` attachment dedup in `umbral-code` and `umbral-desktop`. Verified with `-race` (`TestAutoContinueForksWithMemoryHandoffAndGuardrails_REQ_HRN_009`, `TestAutoContinueEventAndSlashAndForkDedup_REQ_HRN_009`, `TestToEventDecodesThreadAutoContinued_REQ_HRN_009`), `golangci-lint` (0 issues incl. `-tags wayland`), `go-arch-lint check`, `task schema`, and `sdd_check.py`. |
| 2026-12-29 | T-UMD-04 | done | Delta `2026-12-project-models-config` (PRD `REQ-CFG-008`, Tech `DD-047`, API v1.85 §5.67 `config.project.get`/`config.project.update`): implemented per-project provider/model routing overrides in `<repo>/.umbral/models.local.toml` (`0600`) > `<repo>/.umbral/models.toml` (`0644`) > global `~/.config/umbral/models.toml` with symlink-jailed loader, 64 KiB cap, strict credential/endpoint key refusal (Art. 4), and global `offline = true` invariance; wired concurrent per-`thread.Cwd` routing via `llmgw/domain.WithProjectRouting(ctx, pr)` across `llmgw.Router`, `ResolveProviderRole`, and `agents.Runtime` (`Create`, turns, subagents, compaction, auto-continue cost cap); added `userOnly` JSON-RPC `config.project.*`, `umb config project show|init|reset`, and `umbral-code` startup project override + `[project]` banner badge + `/project` slash command. Verified with `-race`, `golangci-lint` (0 issues), `go-arch-lint check`, `task schema`, and `sdd_check.py`. |
| 2026-12-29 | T-REL-01 | done | Completed all 7/7 daily-driver soak days in `docs/qa/rel-01-tui-week.md` across Linux (Ubuntu 26.04.1 LTS, Wayland) and macOS (Apple Silicon, Wave Terminal), spanning 5 real production repositories (`vigia-eew`, `framedown`, `reflex-google-analytics-reactjs`, `reflex-chatbot`, `reflex-ant-design`) and all 3 provider tiers (Google Gemini, OpenRouter, and 100% local Ollama `qwen4:35b-a3b`/`qwen3.5:9b` with zero remote calls). All 5 Exit checks verified (`umbrald` steady at 56–58 MiB RSS under active multi-agent load, zero orphan daemons, clean SQLite DB, reliable `--resume`/`/fork`, zero unresolved blocking regressions). Day 7 findings fixed with TDD: strict trailing `[TASK_COMPLETE]` detection, `90s` + `Reasoning: "off"` local compaction, `180s` local reasoning TTFT, read-only interpreter `--version`/`--help` flags excluded from destructive stdin floor, live subagent `working`/`blocked` status in TUI, MCP `ImageContent` multimodal vision propagation, built-in `@web-qa` profile (with `tools` + `mcp_servers` allowlist fix), and zero-dependency ANSI Markdown TUI renderer. **337 / 337 tracked tasks closed (100%) — Release 0.1.0 gate PASS.** |
