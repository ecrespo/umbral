# Daily-driver log — `umbral-tui` 7-day soak (`T-REL-01`)

> Release 0.1 gate (`specs/tasks/umbral-hardening-tasks.md` — `T-REL-01`, deferred from F0 exit
> criterion 3 by delta `2026-09-defer-tui-week`).
>
> **Done criterion:** seven consecutive days using `umbral-tui` as the primary terminal with no
> blocking regression, recorded here beside `docs/qa/f0-tui.md` and `docs/qa/f1-tui.md`.

## Environment

| Field | Value |
|---|---|
| Maintainer | Ernesto Crespo (Tech Lead) |
| OS & Desktop | Ubuntu 26.04.1 LTS (`linux/amd64`, GNOME Wayland) & macOS 27.3 (`darwin/arm64`, MacBook Pro) |
| Host terminal | Terminator (Linux) · Wave Terminal (macOS) |
| Binary commit | `9d39f1c` (Day 1) · `d98ecc7` + `feat/macos-tui-keymap` (Day 2) · `9d16492` / PR #226 (Day 3) · `887af83` / PR #228 + PR #230 (Day 4) · `2d9ca64` / PR #232 (Day 5) · `feat/T-UMD-04-project-models-config` (Day 6) |
| Providers / models used | `ollama/gpt-oss:20b`, `gemini/gemini-2.5-flash-lite`, `google/gemini-4-hydrogen`, `google/gemini-3.8-flash`, `gemini/gemini-4-neon`, `openrouter/moonshotai/kimi-k3.1-pro`, `openrouter/xiaomi/mimo-v2.6-pro`, `openrouter/deepseek/deepseek-v4.1-flash-1214` |
| Start date | 2026-12-05 |

## Daily log

| Day | Date | Primary workload | Session resume / daemon stability | Agent / MCP / Skills notes | Blocking regressions? | Verdict |
|---|---|---|---|---|---|---|
| 1 | 2026-12-05 | F1 TUI 14-step QA walk + `--resume` validation | `umbrald --takeover` + 8 resumed sessions clean | Ollama & Gemini 2.5/3.x, `alt+m`, `alt+e`, `T-HRD-39` MCP trust | None (2 bugs found in QA fixed with TDD) | ✓ |
| 2 | 2026-12-26 | End-to-end real Python repo debugging & release workflow on `vigia-eew` (macOS `arm64`, Wave): diagnosed & fixed `pystray` AppKit `SIGTRAP` crash, ran `pytest` (1355 passed), `ruff`, `mypy`, rebuilt `Vigía-eew-1.1.1.dmg`, verified `--simulate` & `xattr`, committed (`ec60890`) & pushed `origin/develop` | `umbral-code --resume -mode auto` clean across multiple daemon restarts (`sandbox: enforcing (seatbelt)`) | `google/gemini-4-hydrogen` + `gemini-3.8-flash` (`fast` compaction), `auto-edit` mode, `/fork <prompt>`, `!cmd` direct shell exec, `/copy`, `Ctrl+U`/`Ctrl+D` scrolling, subagent orchestrator workflow | None remaining (all Day 2 dogfooding UX/compaction findings fixed with TDD on `feat/macos-tui-keymap`: macOS `Ctrl+F`/`Ctrl+K` keymap, multiline approval `wrap()`, inline error details, `USER GOAL:` compaction & budget wrap-up, native copy + scrolling) | ✓ |
| 3 | 2026-12-27 | End-to-end real Python repo CI debugging, TDD fix & PR merge on `framedown` (Linux `amd64`, GNOME Wayland): diagnosed Playwright/Chromium CDP `HeadlessExperimental.beginFrame` missing `screenshotData` on initial frame, added `@pytest.mark.req("REQ-RND-004")` regression tests in `tests/runtime/test_beginframe.py`, fixed `src/framedown/render/session.py` (`06e2a03`), ran full CI suite (`ruff`, `bandit`, `mypy`, `pytest --cov` 560 passed, `licenses.py`, `traceability.py` 142 MUST REQs), committed, pushed `chore/deps-update`, monitored GitHub Actions, merged PR #5 into `develop` (`7b4231e`), and fast-forwarded local `develop` | `umbral-code` unified full-screen `SHELL`/`AGENT`/`SETUP` modes clean across daemon restarts (`pkill umbrald` + autostart) with launch CWD inheritance, persistent header, live `thread.updated` token %, and `/fork` continuity | `gemini/gemini-4-neon` + `gemini/gemini-4-hydrogen` (per-provider `plan`/`code` role routing), `auto-edit` mode, `/fork`, `/context`, `/compact`, `/agents init`, clipboard screenshot attachment, live subagent visibility & approval reason/prefix UX | None remaining (all Day 3 dogfooding findings fixed with TDD in `DD-044`/`DD-045` PR #226: unified modes, launch CWD, scrollback/mouse copy-paste, per-repo model persistence, `/fork` attachment forwarding, micro-pruning amnesia fix, live `thread.updated` tokens, approval reason & honest scope, provider role routing + `.md` materialization, 120s remote reasoning TTFT) | ✓ |
| 4 | 2026-12-28 | End-to-end GitHub Actions Node 24 LTS upgrade & full `v0.1.2` release workflow on `framedown` (Linux `amd64`, GNOME Wayland): upgraded workflows to Node 24 LTS actions, bumped `framedown` & `framedown-kokoro` to `0.1.2`, updated `CHANGELOG.md` & `uv.lock`, merged PR #6 into `develop`, merged PR #7 (`develop` → `main`), pushed annotated tag `v0.1.2`, published `framedown==0.1.2` & `framedown-kokoro==0.1.2` to PyPI, and created GitHub Release `v0.1.2` | `umbral-code` stable across multi-fork long CI runs; surfaced 6 real soak defects (PTY desync after 5m `run_command` timeout, live `TokensUsed` reset to `0%` on `thread.list`, single-model Gemini TTFT timeout without retry, non-rememberable approval banner showing `ctrl+r`/`ctrl+l`, deep fork hidden below 6-row thread window, and `/fork` divider ordering) — all fixed with TDD | `gemini/gemini-4-neon` + `gemini/gemini-4-hydrogen`, `auto-edit`, `/fork`, `DD-046` Autonomous Context Continuation (Auto-Fork) & live `[agents]` budget/compact reload landed in PR #228 (`1079824`), plus Day 4 runtime/TUI polish | None remaining (all 6 Day 4 soak findings fixed with TDD on `fix/soak-day4-runtime-and-tui-polish`: PTY auto-recycle on abandoned timeout, live in-flight `TokensUsed` in `withStall` + TUI, 180s reasoning TTFT + 1x single-candidate TTFT retry, honest approval banner + truncated confirmation notes, anchored thread window, and chronological `/fork` divider ordering) | ✓ |
| 5 | 2026-12-28 | End-to-end security hardening, dependency/CI audit, Node 26 Active LTS migration, PR #4 (`develop` → `main`) & PyPI `0.1.1` release workflow on `reflex-google-analytics-reactjs` (Linux `amd64`, GNOME Wayland): audited Python/JSX/CI with parallel subagents (`@explorer`, `@security-auditor`), patched `filelock` CVEs in `uv.lock`, hardened `config.py`/`actions.py`/`google_analytics.jsx`, added regression tests, upgraded CI to Node 26 LTS + `pip-audit` + pinned `twine==7.0.0`, merged PRs into `develop` and `main`, and published `v0.1.1` | `umbral-code` clean project-scoped thread isolation (zero threads leaked from `framedown`), live token progression (`1%→100%`), live `DD-046` Auto-Fork (`hop 1/3 → 2/3 → 3/3`) with chronological handoff dividers and zero freezes | `gemini/gemini-4-neon` + subagents, `/autocontinue on` (`DD-046` verified live across 3 autonomous hops), `/threads [project\|all]`, `SETUP` bare `1..8` / `[` `]` switching without terminal-emulator `Alt+1..8` conflict, `/help` during active turns | None remaining (all Day 5 soak findings fixed with TDD on `fix/tui-project-thread-scope-and-setup-keys`: project CWD thread scoping + `/threads`, `SETUP` bare `1..8` / `[` `]` keys + overlay cleanup, removed `depth >= 4` cliff hiding deep forks, reset consecutive auto-continue hop count after human prompts, compound-command approval explanation, and `/help` command) | ✓ |
| 6 | 2026-12-29 | End-to-end multi-agent security & code audit, dependency hardening, test expansion (`182` passing tests), PR #10 (`release/0.1.2` → `develop`), PR #11 (`develop` → `main`), and full `v0.1.2` release (`PyPI` `reflex-chatbot 0.1.2` + `Docker Hub` `amd64`/`arm64` + GitHub Release `v0.1.2`) on `reflex-chatbot` using OpenRouter via isolated project config `.umbral/models.local.toml` (`DD-047`, `REQ-CFG-008`) | `umbral-code` clean across 20+ `@coder`/`@reviewer`/`@explorer`/`@security-auditor` subagents and multiple `DD-046` auto-continue hops (`hop 1/6 → 2/6`) with zero silent stalls and zero depth-limit blocks | `openrouter/moonshotai/kimi-k3.1-pro` (`orchestrator`) + `openrouter/xiaomi/mimo-v2.6-pro` (`coder`) + `openrouter/deepseek/deepseek-v4.1-flash-1214` (`fast`) configured purely per-project in `.umbral/models.local.toml` without modifying global `~/.config/umbral/models.toml`; `/project show`, `/new`, `/autocontinue 6`, `auto-edit` | None remaining (all Day 6 OpenRouter soak findings fixed with TDD on `feat/T-UMD-04-project-models-config`: `DD-047` per-project model overrides, fork/auto-continue hops excluded from `subagentDepth`, trailing subagent/tool outputs preserved in auto-continue checkpoints + 1-step synthesis wrap-up, parallel subagent budget reservation + executed-actions ledger in `distillChildSummary`, unread-tool-batch protection in `MicroPruneToolOutputs`, empty-response post-tool retry guard, unknown `/slash` typo guard + `/new` command, and `auto_continue=true/6` + `orchestrator`/`coder` + `auto-edit` interactive defaults) | ✓ |
| 7 | | | | | | |

## Exit checks (verified at Day 7)

- [ ] No orphan `umbrald` processes or corrupted SQLite DB (`umb status` healthy after 7 days).
- [ ] Idle daemon memory remains within the PRD §7 budget (≤ 80 MiB RSS for 5 live panes).
- [ ] No unrecovered freezes, lost keystrokes, or broken VT rendering across daily tools (`git`, editors, SSH, builds).
- [ ] `--resume` and thread history recovery remain reliable across terminal restarts.
- [ ] Zero unresolved blocking regressions.

## Result

| Field | Value |
|---|---|
| Completed by | |
| Completion date | |
| Total days logged | 6 / 7 |
| Blocking regressions remaining | 0 |
| Release 0.1 gate verdict | Pending (Days 1–6 logged) |
