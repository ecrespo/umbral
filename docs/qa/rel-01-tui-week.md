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
| Binary commit | `9d39f1c` (Day 1) · `d98ecc7` + `feat/macos-tui-keymap` (Day 2) · `9d16492` / PR #226 (Day 3) |
| Providers / models used | `ollama/gpt-oss:20b`, `gemini/gemini-2.5-flash-lite`, `google/gemini-4-hydrogen`, `google/gemini-3.8-flash`, `gemini/gemini-4-neon` |
| Start date | 2026-12-05 |

## Daily log

| Day | Date | Primary workload | Session resume / daemon stability | Agent / MCP / Skills notes | Blocking regressions? | Verdict |
|---|---|---|---|---|---|---|
| 1 | 2026-12-05 | F1 TUI 14-step QA walk + `--resume` validation | `umbrald --takeover` + 8 resumed sessions clean | Ollama & Gemini 2.5/3.x, `alt+m`, `alt+e`, `T-HRD-39` MCP trust | None (2 bugs found in QA fixed with TDD) | ✓ |
| 2 | 2026-12-26 | End-to-end real Python repo debugging & release workflow on `vigia-eew` (macOS `arm64`, Wave): diagnosed & fixed `pystray` AppKit `SIGTRAP` crash, ran `pytest` (1355 passed), `ruff`, `mypy`, rebuilt `Vigía-eew-1.1.1.dmg`, verified `--simulate` & `xattr`, committed (`ec60890`) & pushed `origin/develop` | `umbral-code --resume -mode auto` clean across multiple daemon restarts (`sandbox: enforcing (seatbelt)`) | `google/gemini-4-hydrogen` + `gemini-3.8-flash` (`fast` compaction), `auto-edit` mode, `/fork <prompt>`, `!cmd` direct shell exec, `/copy`, `Ctrl+U`/`Ctrl+D` scrolling, subagent orchestrator workflow | None remaining (all Day 2 dogfooding UX/compaction findings fixed with TDD on `feat/macos-tui-keymap`: macOS `Ctrl+F`/`Ctrl+K` keymap, multiline approval `wrap()`, inline error details, `USER GOAL:` compaction & budget wrap-up, native copy + scrolling) | ✓ |
| 3 | 2026-12-27 | End-to-end real Python repo CI debugging, TDD fix & PR merge on `framedown` (Linux `amd64`, GNOME Wayland): diagnosed Playwright/Chromium CDP `HeadlessExperimental.beginFrame` missing `screenshotData` on initial frame, added `@pytest.mark.req("REQ-RND-004")` regression tests in `tests/runtime/test_beginframe.py`, fixed `src/framedown/render/session.py` (`06e2a03`), ran full CI suite (`ruff`, `bandit`, `mypy`, `pytest --cov` 560 passed, `licenses.py`, `traceability.py` 142 MUST REQs), committed, pushed `chore/deps-update`, monitored GitHub Actions, merged PR #5 into `develop` (`7b4231e`), and fast-forwarded local `develop` | `umbral-code` unified full-screen `SHELL`/`AGENT`/`SETUP` modes clean across daemon restarts (`pkill umbrald` + autostart) with launch CWD inheritance, persistent header, live `thread.updated` token %, and `/fork` continuity | `gemini/gemini-4-neon` + `gemini/gemini-4-hydrogen` (per-provider `plan`/`code` role routing), `auto-edit` mode, `/fork`, `/context`, `/compact`, `/agents init`, clipboard screenshot attachment, live subagent visibility & approval reason/prefix UX | None remaining (all Day 3 dogfooding findings fixed with TDD in `DD-044`/`DD-045` PR #226: unified modes, launch CWD, scrollback/mouse copy-paste, per-repo model persistence, `/fork` attachment forwarding, micro-pruning amnesia fix, live `thread.updated` tokens, approval reason & honest scope, provider role routing + `.md` materialization, 120s remote reasoning TTFT) | ✓ |
| 4 | | | | | | |
| 5 | | | | | | |
| 6 | | | | | | |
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
| Total days logged | 3 / 7 |
| Blocking regressions remaining | 0 |
| Release 0.1 gate verdict | Pending (Days 1–3 logged) |
