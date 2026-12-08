# CHECKPOINT — F2b–F2f slices closed

> 2026-12-08 · scope: formal closure of Phase F2 slices F2b, F2c, F2d, F2e, and F2f · verified
> against `specs/tasks/umbral-f2-tasks.md`, `docs/qa/f2-desktop.md`, `git log origin/main`
> (`4a8aa80`), and green 22/22 CI runs across 6 native OS×Arch runners.

## Verdict

**Phase F2 slices F2b, F2c, F2d, F2e, and F2f are closed** (with `T-PKG-05`, optional macOS
Liquid Glass `Assets.car`, carried as an explicit non-blocking post-0.1 item).

| Slice | Tasks | Verified evidence | Carry-over / notes |
|---|---|---|---|
| **F2a** Orchestration | 13 / 13 `[x]` | Closed on 2026-10-24 (`docs/checkpoints/2026-10-24-f2a-closed.md`). | — |
| **F2b** Full Terminal Use | 4 / 4 `[x]` | `terminal_interact`, embedded llama.cpp (`yzma`), and Active AI implemented and verified in automated CI (`-race`) on Linux, macOS, and Windows. | `US-F2-002` (local 20B model driving `vim` through an interactive rebase) went 0/10 in `docs/reports/usf2-002-2026-10-30.md` due to local model capability rather than daemon defects; accepted as a known model-capability baseline, not a daemon blocker. |
| **F2c** Desktop (Fyne v2) | 11 / 12 `[x]` | Pure-Go Fyne v2 client (`ADR-0003`, zero GTK/WebKitGTK/WebView2), `scripts/desktop_smoke.sh` green in CI, and live GNOME Wayland QA walk (`docs/qa/f2-desktop.md` Steps 1 & 2, `docs/qa/f2-desktop-dock.png`) passed on 2026-12-05. | `T-PKG-05` (macOS Icon Composer `Assets.car`, `REQ-PKG-007`) remains open and non-blocking for `v0.1.0`; `icons.icns` already ships and passes checksum verification in both `arm64` and `amd64` `.dmg` images. |
| **F2d** Handoff & Remote | 3 / 3 `[x]` | Live PTY handoff (`umbrald --takeover`, service-manager refusal `REQ-HND-002`) and SSH remote daemons (`REQ-RMT-001`…`003`) verified by automated tests and systemd container smoke (`packaging/deb/smoke_systemd.sh`), extended in Stage 4d (`DD-032`) with direct SSH PTY & remote agent execution. | — |
| **F2e** Windows | 1 / 1 `[x]` | ConPTY, named pipes, Job Objects, PowerShell 7 OSC 133, Credential Manager, and per-user Inno Setup `.exe` installers verified natively on both `windows-latest` (`amd64`, `-race`) and `windows-11-arm` (`arm64`, `IMAGE_FILE_MACHINE_ARM64` PE icon check) in CI (`4a8aa80`). | — |
| **F2f** Plugins & Graphics | 2 / 2 `[x]` | Declarative digest-pinned plugins (`REQ-PLG-001`/`002`) and Kitty/pane graphics (`REQ-PLG-003`) verified in automated CI, extended in Phase F3c with pure-Go `wazero` WASM plugins. | — |

## December deltas archived

All 15 implemented and ratified December 2026 deltas (`2026-12-about-and-appinfo`,
`2026-12-acp-agents-auth-ui`, `2026-12-builtin-umbral-skills`,
`2026-12-config-git-and-ondemand-sandbox`, `2026-12-execution-target-and-ssh-agent`,
`2026-12-f3-platform`, `2026-12-home-cwd-and-state-floor`, `2026-12-loop-harness-evals`,
`2026-12-multi-root-workspaces-and-multimodal-context`, `2026-12-multiarch-packaging`,
`2026-12-post-quantum-crypto`, `2026-12-providers-oauth`, `2026-12-security-audit-pass2`,
`2026-12-session-recording`, `2026-12-ux-usage-themes-i18n`) have been archived in
`changes/_archive/`.

## What remains before `v0.1.0`

1. **`T-REL-01` (blocking manual gate):** complete Days 2–7 of the `umbral-tui` daily-driver soak
   in `docs/qa/rel-01-tui-week.md`.
2. **Tag & publish `v0.1.0`:** push annotated tag `v0.1.0` on `main`, let `.github/workflows/release.yml`
   build and attest all 22 packages across 6 native runners, attach `rules.json` + `rules.json.sig`
   (`T-HRD-01`), and publish the GitHub Release.
3. **`T-PKG-05` (optional / post-0.1):** compile macOS `Assets.car` with Apple Icon Composer on macOS.
