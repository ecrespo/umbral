# Checkpoint — Pre-Release `v0.1.0` Status Inventory (2026-12-24)

Verified directly against the filesystem, `python3 tools/sdd_check.py`, and GitHub Actions on
**2026-12-24** (`develop` @ `59d211c`, `main` @ `198e8da` — 0 commits of divergence, all CI,
Performance, and Dependency Graph workflows green on both branches).

---

## 1. Verified Repository Inventory

| Metric | Verified Value |
|---|---|
| Tracked tasks closed | **332 / 333 (99.7%)** (`F0: 27/27`, `F1: 38/38`, `F2: 35/35`, `H1–H4: 24/24`, `F3: 11/11`, `Hardening: 197/198`) |
| Open tasks in `specs/tasks/` | **1 (`T-REL-01`)** — 7-day `umbral-code` daily-driver soak (`docs/qa/rel-01-tui-week.md`, 1/7 days logged) |
| Requirements (`sdd_check.py`) | **355 defined / 345 MUST** — **345/345 MUST covered**, `0` uncited tasks |
| SQLite migrations | **23** (`0001_terminal.sql` … `0023_thread_artifacts.sql`, **59 DDL tables/objects**) |
| Archived / open deltas | **149** archived in `changes/_archive/` · **0** open in `changes/` |
| Normative spec versions | Constitution `1.7` · PRD MVP `1.35` · F2 PRD `0.34` · API `v1.84` · Tech `1.143` · Data Model `1.37` · Plan `1.15` |
| Packaging & release matrix | **22 Sigstore-attested packages** across **6 native OS×Arch targets** (`linux/amd64`, `linux/arm64`, `darwin/arm64`, `darwin/amd64`, `windows/amd64`, `windows/arm64`) |

---

## 2. Milestones Landed Since the 2026-12-08 Checkpoint

1. **Umbral Code Rebrand (`DD-034`, PR #173):** Renamed TUI client binary to `umbral-code` across build, packaging, `.desktop`, and docs.
2. **Proactive Context Compaction & Composer UX (`PRs #170–#172, #198`):** Auto-compaction, on-demand `/compact` (`thread.compact`), extendable token budgets, pinned composer, persistent drafts, auto-fork continuation, and inline hunk approvals without a redundant Approvals tab.
3. **Terminal Protocols & Command Palettes (`DD-035`, PR #174):** Native `OSC 7501` agent status & `OSC 9;4` progress indicators, Command Palettes, scrollback search, OSC 133 prompt navigation, and safe close.
4. **Activity Mode & SSH Port Forwarding (`DD-036`, PR #175):** Live listening TCP port discovery, `umb forward` / `ssh.forward.*`, Drag & Drop, and Inspector.
5. **Context Usage Inspector (`DD-037`, PR #177):** Visual `/context` (`thread.context`) token breakdown by category and attached files/skills/rules.
6. **Declarative Multi-Agents & SHA-256 Lifecycle Hooks (`DD-038`, `DD-039`, PRs #178–#182, migration `0020`, API `v1.80`):** `.umbral/agents/*.md` heterogeneous multi-provider routing, subagent `isolation: worktree` (`.worktreeinclude`), and `.umbral/hooks.toml` across 13 lifecycle events with SHA-256 trust pinning and dry-run testing subordinate to `security.Decide()`.
7. **Local Hybrid Semantic Code Index (`DD-040`, PRs #186–#188, migration `0021`, API `v1.81`):** Pure-Go `internal/semindex`, AST chunking, `.gitignore` + secret redaction, local-first embeddings + FTS5 cosine RRF, confined `semantic_search`, `umb index`, and `/index` UIs.
8. **Full Settings UI & 5-Step Onboarding Wizard (`DD-041`, PRs #190–#192 & #210, API `v1.82`):** Lossless `SaveSettingsPatch` & `SaveModelsPatch`, OAuth 2.0 PKCE (OpenRouter & Google), OS Keyring-only keys, Ollama probe, auto-snapshots, live vs. restart badges, `/onboarding` and `/settings` across Desktop, Code, and CLI.
9. **Desktop Multi-Tabs, H/V Splits, 1:N Thread Bindings & Live Agent Terminal (`DD-042`, PRs #194–#196 & #200, migration `0022`, API `v1.83`):** Horizontal terminal tab bar, compact Workspaces rail, persisted H/V splits (`pane.resize`), 1:N `thread_panes` + `read_pane`, non-interactive Live Agent Terminal split, chronological + Pinned thread grouping with `⋮` menu, dynamic auto-titles, follow-up queue/steer, and collapsible Plan strip.
10. **Rich Chat Media, Cross-OS Voice Notes & Downloadable Artifacts (`DD-043`, PRs #202–#204 & #212, migration `0023`, API `v1.84`):** Markdown chat rendering (raw Markdown preserved on `Copy`), inline chat image thumbnails (`96×72`) + modal lightbox, audio/video `MediaPart` gateway forwarding, cross-OS vector microphone recording + playable waveform chat audio bubble, video poster cards, confined `publish_artifact`, Desktop `Artifacts (N)` tray/cards, and `umb thread artifacts` CLI parity.
11. **`T-PKG-05` Closed & Apple Silicon Hardware QA (`PR #210`, `docs/qa/f2-desktop-macos.md`):** Assembled `assets/branding/umbral-icons/macos/appicon.icon` in Apple Icon Composer, compiled `Assets.car` (`CFBundleIconName = appicon`, byte-identical `umbral.icns` fallback), hardened `check_dmg.sh` and 8/8 mutants in `check_selftest.sh`, added `TestMacOSBundleIncludesAssetsCarAndIconName_REQ_PKG_007`, and verified Dock Liquid Glass icon, Keychain, Seatbelt, `launchd`, Markdown, OAuth PKCE onboarding, and voice notes on macOS 27.3 (`arm64`).

---

## 3. Remaining Open Gate & Manual QA Cases Before Tagging `v0.1.0`

> **Update (2026-12-26):** All Linux Desktop (`DD-041`–`DD-043`, `UC-DSK-01`…`12`) and macOS Apple
> Silicon (`T-PKG-05`, `DD-043` voice/image/video/artifact + CLI parity) hardware QA items below
> are now **VERIFIED PASS** across PRs `#216`, `#218`, `#220`, `#222`, `#223` (recorded in
> [`docs/qa/f2-desktop.md`](../qa/f2-desktop.md) and
> [`docs/qa/f2-desktop-macos.md`](../qa/f2-desktop-macos.md)). Only **`T-REL-01`** (Days 3–7 of the
> 7-day `umbral-code` daily-driver soak; Days 1–2 logged in
> [`docs/qa/rel-01-tui-week.md`](../qa/rel-01-tui-week.md)) remains open before tagging `v0.1.0`.

1. **Release gate (`T-REL-01` — ONLY open blocker for `v0.1.0`):** Complete Days 3–7 and the 5 Day-7 exit checks in [`docs/qa/rel-01-tui-week.md`](../qa/rel-01-tui-week.md) (Days 1–2/7 logged: Ubuntu + macOS Apple Silicon `vigia-eew`).
2. **Completed hardware & interactive QA (closed 2026-12-25 / 2026-12-26):**
   - ~~`DD-043` hardware follow-up QA (Linux & macOS):~~ **PASS** — Linux verified 2026-12-25 (PRs #216/#218/#220, `docs/qa/f2-desktop.md` §3); macOS verified 2026-12-24 & 2026-12-26 (PRs #212/#222/#223, `docs/qa/f2-desktop-macos.md` §4).
   - ~~Remaining interactive Desktop dogfooding flows (`UC-DSK-03`…`12`):~~ **PASS** — all verified on Ubuntu GNOME Wayland 2026-12-25 (PRs #216/#218/#220, `docs/qa/f2-desktop.md` §3).
3. **Release cut:** Once `T-REL-01` closes at Day 7, tag `v0.1.0` on `main` (triggering `.github/workflows/release.yml` for all 22 Sigstore-attested packages) and attach the signed `rules.json` + `rules.json.sig` bundle (`T-HRD-01`).
