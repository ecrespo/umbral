# macOS Tasks & Handoff Prompt (`T-PKG-05` + MacBook Pro Hardware QA)

> **Status (2026-12-24): COMPLETED (Workstream A & core Workstream B).**
> `T-PKG-05` (`appicon.icon`, `Assets.car`, `CHECKSUMS.sha256`, `check_dmg.sh`, 8/8 mutants in
> `check_selftest.sh`, and `TestMacOSBundleIncludesAssetsCarAndIconName_REQ_PKG_007`) and real Apple
> Silicon hardware QA (Dock/Spotlight Liquid Glass icon, Keychain, Seatbelt, `launchd`, Markdown,
> OAuth PKCE onboarding, and cross-OS vector mic voice notes + playable waveform audio bubble) were
> merged to `develop` and `main` via **PR #210**, **PR #211**, **PR #212**, and **PR #213**, and
> recorded in [`docs/qa/f2-desktop-macos.md`](qa/f2-desktop-macos.md).
>
> Only the three remaining `DD-043` follow-up QA checks (`Cmd+V` clipboard screenshot paste, `.mp4`
> video poster/playback, and `publish_artifact` downloadable card/tray + CLI parity) and `T-REL-01`
> (Days 2–7 in [`docs/qa/rel-01-tui-week.md`](qa/rel-01-tui-week.md)) remain open. Kept below as
> historical handoff record.

> **Purpose:** Self-contained handoff guide and copy-paste prompt to execute Umbral's pending
> macOS-only implementation (`T-PKG-05`, `REQ-PKG-007`) and real MacBook Pro hardware QA from a
> fresh Antigravity (or Claude Code / Codex) session on macOS — no cross-machine session syncing
> required.
>
> **Base commit:** `develop` @ `726c5d3` (F0, F1, F2, Hardening, and `DD-043` Phases 1–3 all green
> on CI; `develop` awaits live QA before promoting to `main`).
> **Branch:** `feat/T-PKG-05-macos-icon-assets`

---

## 1. Cross-Machine Workflow (Linux → GitHub → MacBook Pro)

You do **not** need to share or migrate your Antigravity session between Linux and macOS. Git carries
all code, specs, and this prompt:

1. **On Linux (upload the branch):**
   ```bash
   git push -u origin feat/T-PKG-05-macos-icon-assets
   ```
2. **On the MacBook Pro (clone or fetch the branch):**
   ```bash
   # If you have not cloned the repo yet:
   git clone git@github.com:ecrespo/umbral.git
   cd umbral
   git checkout -b feat/T-PKG-05-macos-icon-assets origin/feat/T-PKG-05-macos-icon-assets

   # If you already have the repo cloned:
   git fetch origin
   git checkout -b feat/T-PKG-05-macos-icon-assets origin/feat/T-PKG-05-macos-icon-assets
   ```
3. **Prerequisites on macOS (Apple Silicon / Intel):**
   - **Xcode** (with Command Line Tools: `xcode-select --install`; **Xcode 26** includes **Icon
     Composer** and `actool` required for Liquid Glass `appicon.icon` → `Assets.car`).
   - **Go** matching `go.mod` (`1.27.4` or newer toolchain auto-downloaded by Go).
   - **Zig `0.16.0`** (for `task deps:ghostty` → builds static `libghostty-vt`).
   - **`pkg-config`**, **`python3`** (`pip3 install cairosvg Pillow` for `scripts/icons_check.sh`),
     **`node`** (for `tools/mermaid_check.mjs`), **`task`** (`brew install go-task`), and
     **`golangci-lint`** (`task tools:install`).
   - Optional for `DD-043` media QA: **`ffmpeg`** (`brew install ffmpeg` — enables voice-note
     recording via `avfoundation` and video poster thumbnails).
4. **Open a fresh Antigravity session** in the `umbral` directory on your MacBook Pro and paste the
   prompt from Section 2 below.

---

## 2. Copy-Paste Prompt for Antigravity on MacBook Pro

Copy everything inside the fenced block below and paste it as your first message in Antigravity on
the MacBook Pro:

````markdown
We are working on the `umbral` repository on branch `feat/T-PKG-05-macos-icon-assets` on a real
MacBook Pro (macOS). Please respond to me in **Spanish**, while keeping all code, specs, docs,
comments, and commits in **English** per `AGENTS.md`.

### Mandatory Reading Order (do this first before proposing or changing anything)
1. `AGENTS.md` (working rules, TDD & "check the teeth", commands, security rules, Known status).
2. `specs/constitution.md` (9 non-negotiable articles).
3. `specs/prd/umbral-f2.md` §REQ-PKG-007 (lines 210–225 and 505–515).
4. `specs/tasks/umbral-f2-tasks.md` (`T-PKG-05 · macOS .icon and Assets.car`).
5. `assets/branding/umbral-icons/README.md` (especially the `## macOS` section).
6. `packaging/macos/build_dmg.sh`, `packaging/macos/check_dmg.sh`, `packaging/macos/check_selftest.sh`,
   `packaging/macos/Info.plist.tmpl`, and `scripts/icons_check.sh`.

### Project Context
- Base branch `develop` (`726c5d3`) has F0, F1, F2, Hardening, and `DD-043` (Rich Chat Media &
  Downloadable Thread Artifacts, Phases 1–3) merged and 100% green on CI.
- **`T-PKG-05` (`REQ-PKG-007`)** is the **only** open implementation/asset task left in F0/F1/F2
  because it requires Apple **Icon Composer** / `actool` on real macOS hardware.
- The only other open release-gate task in the entire repo is **`T-REL-01`** (7-day daily-driver
  log in `docs/qa/rel-01-tui-week.md`, currently 1/7 days logged).

---

### Workstream A — Implement `T-PKG-05` (`REQ-PKG-007`): macOS `.icon` and `Assets.car`

1. **Inspect the macOS toolchain on this MacBook Pro:**
   - Check macOS version (`sw_vers`), architecture (`uname -m`), Xcode / `actool` / Icon Composer
     availability (`xcodebuild -version`, `xcrun --find actool`, `mdfind "kMDItemFSName == 'Icon Composer.app'"`),
     Go version, Zig version (`zig version`), `pkg-config`, `python3`, `ffmpeg`, `task`.
   - If any prerequisite is missing, tell me clearly what to install via Homebrew / Xcode before
     continuing.

2. **Assemble `assets/branding/umbral-icons/macos/appicon.icon` and compile `Assets.car`:**
   - Source layers are already committed in `assets/branding/umbral-icons/macos/icon-composer-layers/`:
     1. `0-background.svg` (background layer)
     2. `1-spill-and-sill.svg` (foreground layer 1)
     3. `2-door-light.svg` (foreground layer 2)
     4. `3-prompt.svg` (foreground layer 3)
   - Guide me step-by-step if an interactive Apple **Icon Composer** GUI step is needed (verify
     Light, Dark, Clear, and Tinted Liquid Glass modes; do NOT bake highlights/shadows — let macOS
     apply Liquid Glass; save as `assets/branding/umbral-icons/macos/appicon.icon`), and then
     compile `assets/branding/umbral-icons/macos/Assets.car` with `xcrun actool` so that
     `CFBundleIconName = appicon` resolves cleanly.
   - Keep `assets/branding/umbral-icons/macos/umbral.icns` intact and byte-identical as the fallback
     for macOS ≤ 15 (`REQ-PKG-006` / `REQ-PKG-007`).

3. **Update branding checksums without breaking Linux CI (`Branding kit` job):**
   - Review `scripts/icons_check.sh` carefully!
     - `checksummed_files()` includes everything under `assets/branding/umbral-icons/` except
       `CHECKSUMS.sha256`, `README.md`, `tools/*`, and `preview/*`.
     - Verify `scripts/icons_check.sh --update` works on macOS (note: macOS ships `shasum -a 256`
       unless GNU `sha256sum` is installed; ensure `CHECKSUMS.sha256` format matches GNU `sha256sum`
       output so Linux CI's `sha256sum -c --quiet CHECKSUMS.sha256` passes!).
     - Confirm `scripts/icons_check.sh` step 2 (`tools/build.py` regeneration check) cleanly skips
       `macos/appicon.icon/*` and `macos/Assets.car` while still verifying every generated file.

4. **Harden `.dmg` verification scripts & tests (TDD — write/tighten checks & prove mutants fail):**
   - `packaging/macos/build_dmg.sh` already copies `assets/branding/umbral-icons/macos/Assets.car`
     into `Umbral.app/Contents/Resources/Assets.car` and emits `<key>CFBundleIconName</key><string>appicon</string>`
     into `Info.plist` when `Assets.car` exists. Verify it also checks `Assets.car` against
     `CHECKSUMS.sha256` (just like it checks `umbral.icns`).
   - Tighten `packaging/macos/check_dmg.sh`:
     - When `assets/branding/umbral-icons/macos/Assets.car` exists in the repo, assert that
       `Umbral.app/Contents/Resources/Assets.car` is present, matches the branding kit byte-for-byte,
       matches `CHECKSUMS.sha256`, and `Info.plist` has `CFBundleIconName == "appicon"`.
   - **Fix the existing mutant bug in `packaging/macos/check_selftest.sh`:**
     - Currently `mut_dangling_icon_name()` injects `CFBundleIconName` assuming `Assets.car` is
       absent. Once `Assets.car` ships in the bundle, update `check_selftest.sh` to inject and prove
       rejection of ALL THREE `REQ-PKG-007` mutants:
       1. `CFBundleIconName` present with `Assets.car` removed;
       2. `Assets.car` present with `CFBundleIconName` removed from `Info.plist`;
       3. `Assets.car` bytes altered (`REQ-PKG-006` / `REQ-PKG-007`).
   - Add a Go bundle-inspection test (`TestMacOSBundleIncludesAssetsCarAndIconName_REQ_PKG_007`,
     per `specs/prd/umbral-f2.md` lines 509–510) that builds `Umbral.app` with
     `packaging/macos/build_dmg.sh --app-only` (or verifies `Info.plist`, `CFBundleIconName=appicon`,
     `Assets.car`, and `icons.icns`) and works cross-platform in CI without requiring `hdiutil`.

5. **Build natively on macOS and verify the real `.dmg`:**
   - Build `libghostty-vt` (`task deps:ghostty` with `PKG_CONFIG_PATH="$HOME/.local/ghostty-vt/share/pkgconfig"`).
   - Build all 4 binaries (`bin/umbrald`, `bin/umb`, `bin/umbral-code`, `bin/umbral-desktop`).
   - Build the `.dmg` with `packaging/macos/build_dmg.sh bin <version> dist`.
   - Run `packaging/macos/check_dmg.sh dist/Umbral-*-darwin-*.dmg` and
     `packaging/macos/check_selftest.sh dist/Umbral-*-darwin-*.dmg` — verify every check and mutant
     passes.

6. **Update specs and tracking docs:**
   - Mark `T-PKG-05` done (`### [x] <YYYY-MM-DD> T-PKG-05 · macOS .icon and Assets.car`) in
     `specs/tasks/umbral-f2-tasks.md` with a concise `Done:` note.
   - Update `assets/branding/umbral-icons/README.md` (check off the Icon Composer item).
   - Update `AGENTS.md` Known status (`T-PKG-05` closed).

---

### Workstream B — Real MacBook Pro Hardware QA (`docs/qa/f2-desktop-macos.md`)

Guide me through live testing on this MacBook Pro and record the verified walkthrough in
`docs/qa/f2-desktop-macos.md` (mirroring `docs/qa/f2-desktop.md`):

1. **Bundle, Dock & Liquid Glass Icon (`REQ-PKG-007`, `REQ-PKG-016`):**
   - Mount the built `.dmg`, inspect `Umbral.app` and `/Applications` symlink, launch `Umbral.app`.
   - Confirm crisp Umbral icon (Liquid Glass on macOS 26 / crisp tile on macOS ≤ 15) in Dock,
     `Cmd+Tab`, and Spotlight — single Dock entry, tested in Light, Dark, and Tinted appearances.
   - Save screenshot as `docs/qa/f2-desktop-macos-dock.png`.
2. **macOS Security & OS Integration:**
   - **Keychain:** Store a provider API key via Settings/Onboarding or `umb auth` and verify
     `config.toml` / `models.toml` only stores `keyring:...` (never plaintext).
   - **Seatbelt (`sandbox-exec`):** Run `UMBRAL_REQUIRE_SANDBOX=1 go test -race ./internal/sandbox/...`
     and verify a `full-auto` thread stays confined.
   - **`launchd` plist:** Verify `plutil -lint packaging/launchd/io.github.ecrespo.umbral.umbrald.plist`.
3. **Rich Chat Media & Downloadable Artifacts (`DD-043`) Live QA on macOS:**
   - **Images & Markdown (`REQ-DSK-022`):** Paste screenshot with `Cmd+V` and attach a Finder file
     (verify `cmd/umbral-desktop/fyneapp/clipboard_paste.go` `readDarwinClipboardAttachment` + Drag &
     Drop); confirm inline `96×72` thumbnails in chat history, click-to-open lightbox + *Save as…*,
     Markdown rendering on assistant messages, and raw Markdown preserved on `Copy`.
   - **Audio, Voice Notes & Video (`REQ-DSK-023`):**
     - Attach `.wav`/`.mp3` and verify native playback via `afplay` (single-active player, `▶`/`⏹`).
     - Test voice-note recording (`🎙`, `ffmpeg -f avfoundation -i :0`) and verify clean error message
       if mic permission is denied or `ffmpeg` is absent.
     - Attach `.mp4` and verify poster thumbnail (`ffmpeg`) + `▶ Play` (`ffplay` / macOS `open`) +
       *Save as…*.
   - **Downloadable Thread Artifacts (`REQ-AGT-020`, `REQ-DSK-024`, `REQ-CLI-014`):**
     - Ask the agent to generate an HTML presentation/report and call `publish_artifact`.
     - Verify inline artifact card in chat + collapsible `Artifacts (N)` tray → **Open** (macOS
       `open`) and **Download / Save as…**.
     - Verify CLI parity: `umb thread artifacts list <id>` and `umb thread artifacts export`.
   - If ANY macOS-specific bug or friction surfaces (e.g., `Cmd+V` modifier handling, `avfoundation`
     audio device index, Fyne Retina scaling, or sandbox/path issue), fix it with a failing TDD test
     first!

---

### Workstream C — Optional `T-REL-01` Daily-Driver Entry (`docs/qa/rel-01-tui-week.md`)
- If we also test `umbral-code` on macOS today (splits, `vim`/`git`, `--resume`, `umbrald --takeover`,
  RSS ≤ 80 MiB), log the day in `docs/qa/rel-01-tui-week.md` (currently 1/7 days logged).

---

### Verification Gates & PR Rules (before opening PR to `develop`)
1. Run and confirm green:
   - `python3 tools/sdd_check.py`
   - `node tools/mermaid_check.mjs`
   - `./scripts/icons_check.sh`
   - `task schema`
   - `task arch`
   - `task lint`
   - `PKG_CONFIG_PATH="$HOME/.local/ghostty-vt/share/pkgconfig" go test -race ./...`
   - `packaging/macos/check_dmg.sh` and `packaging/macos/check_selftest.sh`
2. **Never** edit `## Rule-signing key` in `README.md`, **never** commit secrets, and **never** use
   `--delete-branch` if later promoting `develop` → `main`.
3. Use Conventional Commits with `Refs: T-PKG-05` and `REQ: REQ-PKG-007` footers.
4. Before pushing and opening the PR against `develop`, summarize all changes and ask for my go-ahead
   (or proceed if I ask you to open the PR and watch the 25/25 CI checks, especially `Branding kit`,
   `macOS .dmg (macos-latest)`, `macOS .dmg (macos-15-intel)`, and `Tests with the race detector`).
````

---

## 3. Summary of Pending Items Across the Repo (as of `726c5d3`)

| Task / Gate | Scope | Where Tracked | Requires macOS? |
|---|---|---|---|
| **`T-PKG-05`** (`REQ-PKG-007`) | macOS Liquid Glass `appicon.icon` + `Assets.car` + `.dmg` checks & selftest mutants | `specs/tasks/umbral-f2-tasks.md` | **Yes (Xcode / Icon Composer / `actool`)** |
| **macOS Hardware QA** | Live `.dmg`, Dock icon, Keychain, Seatbelt, `DD-043` media/artifacts, `Cmd+V` paste | `docs/qa/f2-desktop-macos.md` (new) | **Yes (real MacBook Pro)** |
| **`DD-043` Live QA → promote `develop` → `main`** | Validate rich chat media & artifacts before opening `develop → main` PR | `develop` @ `726c5d3` | Can validate on macOS and/or Linux |
| **`T-REL-01`** (Release `v0.1.0` gate) | 7 consecutive days of `umbral-code` daily-driver soak (1/7 logged) | `docs/qa/rel-01-tui-week.md` | No (Linux and/or macOS) |
