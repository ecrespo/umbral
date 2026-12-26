# QA checklist — the desktop client on macOS (`T-PKG-05`, F2c)

Automated macOS CI checks verify the `.dmg` archive, `Info.plist`, `Assets.car`, `icons.icns`,
and binary versions on headless runners, while real Apple Silicon hardware QA verifies what a
headless runner cannot: the Icon Composer Liquid Glass compilation (`REQ-PKG-007`), live macOS
Dock / `Cmd+Tab` / Spotlight icon rendering across appearances, macOS Keychain storage, Seatbelt
confinement during real workloads, and interactive Fyne desktop flows.

## Environment

| Field | Value |
|---|---|
| Maintainer | Ernesto Crespo (Tech Lead) |
| Hardware & OS | MacBook Pro (`arm64`), macOS 27.3 (`Build 26C62`) |
| Xcode / Icon Composer | Xcode 27.3 (`Build 27C47`), Apple Icon Composer + `xcrun actool` |
| Go / Zig | Go 1.27.5 (`darwin/arm64`), Zig 0.16.0 (`libghostty-vt` static `arm64`) |
| Branch / Package | `feat/T-PKG-05-macos-icon-assets`, `feat/macos-dd043-qa`, `dist/Umbral-*-darwin-arm64.dmg` |
| Walkthrough dates | 2026-12-20, 2026-12-24 & 2026-12-26 |

## Steps

### 1. `.dmg` Bundle, Dock & Liquid Glass Icon (`REQ-PKG-007`, `REQ-PKG-016`)

1. Assemble `assets/branding/umbral-icons/macos/appicon.icon` in Apple Icon Composer from
   `assets/branding/umbral-icons/macos/icon-composer-layers/{0-background,1-spill-and-sill,2-door-light,3-prompt}.svg`
   and compile `assets/branding/umbral-icons/macos/Assets.car` with `xcrun actool`
   (`Platform: macosx`, `LSMinimumSystemVersion = 13.0`, `CFBundleIconName = appicon`), keeping
   `assets/branding/umbral-icons/macos/umbral.icns` byte-identical as the macOS ≤ 15 fallback.
2. Build and verify the native `.dmg`:
   ```sh
   task dmg
   ```
   **Expect** `check_dmg.sh` 4/4 PASS (`hdiutil verify`, `plutil -lint`, byte-for-byte `icons.icns`
   + `Assets.car` against `CHECKSUMS.sha256`, `CFBundleIconName = appicon`, embedded binary
   versions) and `check_selftest.sh` 8/8 mutants rejected (including all three `REQ-PKG-007`
   mutants).
3. Mount `dist/Umbral-*-darwin-arm64.dmg`, verify `Umbral.app` and `/Applications` symlink, and
   launch `Umbral.app`.
4. Confirm crisp Liquid Glass icon in the macOS Dock (single entry), `Cmd+Tab`, and Spotlight
   across Light, Dark, and Tinted appearances.
5. Save a screenshot of the Dock as `docs/qa/f2-desktop-macos-dock.png`.

On **2026-12-20**, steps 1–5 were walked on macOS 27.3 (`arm64`):
- `xcrun actool` compiled `Assets.car` (2.0 MiB, `NSAppearanceNameAqua`, `NSAppearanceNameDarkAqua`,
  `NSAppearanceNameSystem`, `ISAppearanceTintable`) with zero warnings.
- `task dmg` passed `check_dmg.sh` and rejected **8/8 mutants** in `check_selftest.sh`.
- `Umbral.app` mounted with `/Applications` symlink, launched cleanly, rendered a crisp native
  Liquid Glass icon as a single Dock entry, and auto-started `umbrald` with `sandbox: enforcing (seatbelt)`.
- Dock screenshot saved at `docs/qa/f2-desktop-macos-dock.png` and native macOS window / onboarding
  screenshot saved at `docs/qa/f2-desktop-macos-umbral.png`. **Step 1: PASS.**

### 2. macOS Security & OS Integration (Keychain, Seatbelt, `launchd`)

1. **Keychain (`REQ-SEC-004`, Art. 4):** Add a remote cloud provider (`google`) via `Umbral.app`
   and store its API key through the masked input. Verify `models.toml` stores only
   `api_key = 'keyring:umbral/google'` (never plaintext) and `umb auth status` reports
   `google  google  keyring  authenticated`.
2. **Seatbelt (`REQ-SBX-001`, `REQ-SBX-002`, `REQ-SBX-006`, `REQ-SBX-008`):** Run
   `UMBRAL_REQUIRE_SANDBOX=1 go test -race ./internal/sandbox/...` and run real multi-step
   `auto-edit` agent tool executions (`run_command`) on macOS.
3. **`launchd` plist:** Run `plutil -lint packaging/launchd/io.github.ecrespo.umbral.umbrald.plist`.

Verified on **2026-12-20** and **2026-12-24**:
- **Keychain:** `~/Library/Application Support/umbral/models.toml` stored
  `api_key = 'keyring:umbral/google'` with zero plaintext secrets; `./bin/umb auth status`
  confirmed `google  google  keyring  authenticated` and live `google/gemini-3.5-flash` /
  `google/gemini-3.8-flash` turns succeeded.
- **Seatbelt:** `UMBRAL_REQUIRE_SANDBOX=1 go test -race ./internal/sandbox/...` passed 100% of
  kernel confinement tests on macOS 27.3 (`arm64`). Live `auto-edit` workspace session cataloguing
  931 PDFs, 18 category `README.md` files, and 283 Markdown links executed every `run_command`
  confined under `[sandbox:seatbelt]` (`exit 0`).
- **`launchd` plist:** `plutil -lint packaging/launchd/io.github.ecrespo.umbral.umbrald.plist`
  returned `OK`.
- **Step 2: PASS.**

### 3. Live Desktop UX & Hardware Findings Fixed with TDD

Real MacBook Pro usage surfaced four product defects (all hidden by fake-bridge unit tests) that
were reproduced and fixed with TDD regression tests before closing this branch:

1. **Onboarding `models.toml` schema mismatch (`REQ-ONB-002`):** Onboarding emitted forbidden
   `[classes] default` and `[router] policy = "local-only"` (rejected by `models.schema.json`),
   selected `nomic-embed-text:latest` as default chat model when listed first by Ollama, and
   retained Ollama's `base_url` when switching to cloud providers. Fixed in Desktop & TUI
   onboarding, added official default URLs and `+ Add Provider` in `ProvidersView`, plus delta
   `2026-12-provider-patch-oauth` for OpenRouter / Google OAuth 2.0 PKCE directly in Onboarding
   and Providers UI (`TestSaveModelsPatchSupportsOAuthOpenRouterAndGoogle_REQ_SEC_020`,
   `TestOnboardingModelsSchemaCompatibilityAndCloudPresets_REQ_ONB_002`,
   `TestFyneProvidersViewAddCloudProviderWithKeyring_REQ_DSK_005`).
2. **Stale expired approval cards stuck in chat (`REQ-AGT-004`):** Sending/steering a message or
   finishing a subagent turn left expired approvals pinned in chat returning `CONFLICT: approval …
   is already expired`. Fixed with stale-approval auto-reconciliation, lifecycle cleanup on
   `thread.turn_finished` / `thread.attention_changed` / `SteerNow` / `Cancel`, and a safe `×`
   dismiss button (`TestExpiredAndSteeredApprovalsNeverStickInChat_REQ_AGT_004`).
3. **Silent `max_steps` cutoff & stale status bar (`REQ-AGT-008`):** Hitting `MaxSteps` (50) after
   a tool call ended the turn without a final assistant summary and left the top status bar stale.
   Fixed with a tool-free final wrap-up step inside `MaxSteps`, an inline `Continue` banner, and
   status-bar settlement on `thread.turn_finished`
   (`TestMaxStepsFinalStepRequestsWrapUpSummaryWithoutTools_REQ_AGT_008`,
   `TestMaxStepsShowsContinueCardAndUpdatesStatusBar_REQ_AGT_008`).
4. **Live Markdown chat rendering (`REQ-DSK-022`):** Verified live in the 931-PDF cataloguing
   session (bold headings, bullet lists, inline code blocks rendered cleanly).

### 4. Rich Chat Media & Voice Notes (`DD-043`) Live macOS Verification

- **Microphone Voice Notes & Playable Chat Audio Bubble (`REQ-DSK-023`) — VERIFIED PASS (2026-12-24):**
  - Clicked the vector microphone button beside `Send` / `Cancel`, granted macOS microphone
    permission (`NSMicrophoneUsageDescription` in `Info.plist`), recorded a 5-second Spanish voice
    note via Homebrew `ffmpeg -f avfoundation -i :default`, and sent directly with **1-click Send**
    (empty prompt text).
  - Verified the chat rendered a clean playable voice-message bubble (`00:00 / 00:05 · 153.1 KiB`)
    with real 16-bit PCM WAV waveform bars, live `▶ Play` / `⏹ Stop` playback via `afplay` with
    progressive accent-color waveform highlighting, and `Save as…` download control.
  - Confirmed `google/gemini-3.8-flash` understood the spoken Spanish request, executed `list_dir`
    on `/Users/ernestocrespo`, and replied in rendered Markdown.
- **`Cmd+V` Clipboard Screenshot Paste, Inline Thumbnail & Lightbox (`REQ-DSK-022`) — VERIFIED PASS (2026-12-26, `v0.1.0-rc.2-201-g78c859f`):**
  - Captured a macOS screenshot directly to the clipboard (`Cmd+Ctrl+Shift+4`) and pasted it into
    the Desktop chat composer with `Cmd+V` (`paste-140932-498.png`, `497.3 KiB`).
  - Verified the inline `96×72` chat thumbnail rendered in the user message bubble, clicked it to
    open the full lightbox modal, exported a local copy via **`Save as…`**, and confirmed accurate
    multimodal UI description from `google/gemini-4-hydrogen`.
- **`.mp4` Video Drag & Drop, Poster Frame & Playback (`REQ-DSK-023`) — VERIFIED PASS (2026-12-26, `v0.1.0-rc.2-201-g78c859f`):**
  - Dragged a 3-second H.264/AAC clip (`sample.mp4`, `640×360`, `testsrc2` + 440 Hz tone,
    `303 KiB`) from Finder onto the Desktop chat pane (`Attached 1 item to chat`).
  - Verified `ffmpeg` first-frame poster extraction rendered inline (`sample.mp4 · 00:03`),
    **`▶ Play`** launched playback with audio, **`Save as…`** exported the file cleanly
    (`Saved: sample.mp4`), and `google/gemini-4-hydrogen` analyzed the video frame-by-frame.
- **`publish_artifact` Downloadable HTML Deliverable, Tray & CLI Parity (`REQ-AGT-020`, `REQ-DSK-024`, `REQ-CLI-014`) — VERIFIED PASS (2026-12-26, `v0.1.0-rc.2-201-g78c859f`):**
  - In `auto-edit` mode, the agent wrote `qa-report.html` (`4070` bytes) and invoked
    `publish_artifact` (`kind: "document"`, `title: "Reporte QA macOS DD-043"`,
    `id: art__01MASS4F1C2TZ84G5T9T0N8DZE`).
  - Verified the inline deliverable card (`📄 Document · Reporte QA macOS DD-043 · qa-report.html ·
    text/html · 4.0 KiB`) and collapsible **`Artifacts (1)`** tray in the thread header.
  - Verified **`Open`** launched the immutable stored HTML in the default macOS browser (Firefox)
    from `~/.local/share/umbral/artifacts/thr_01MASS422EEXWBJXPERT1TYTWR/` and **`Download / Save
    as…`** exported a local copy (`Saved: qa-report.html`).
  - Verified CLI parity against the live daemon: `umb thread artifacts list
    thr_01MASS422EEXWBJXPERT1TYTWR` (table and `--json`) reported `art__01MASS4F1C2TZ84G5T9T0N8DZE`
    (`document`, `qa-report.html`, `4070B`), and `umb thread artifacts export ... --out
    /tmp/umbral-qa/exported.html` matched the immutable artifact byte-for-byte
    (`SHA-256: 0ab95874f77c3494ac0c32e3a8eb9fd6abd917e7962601a03401c1eb6f96716f`).
- **Step 4 (`DD-043` macOS Hardware QA): ALL PASS** — zero remaining macOS follow-up items.
