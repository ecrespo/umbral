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
| OS & Desktop | Ubuntu 26.04.1 LTS (linux/amd64, GNOME Wayland) |
| Host terminal | Terminator |
| Binary commit | `9d39f1c` (`main`) + `feat/tui-resume-thread-history` (`--resume`) |
| Providers / models used | `ollama/gpt-oss:20b`, `gemini/gemini-2.5-flash-lite` / `gemini-3.5-flash-lite` |
| Start date | 2026-12-05 |

## Daily log

| Day | Date | Primary workload | Session resume / daemon stability | Agent / MCP / Skills notes | Blocking regressions? | Verdict |
|---|---|---|---|---|---|---|
| 1 | 2026-12-05 | F1 TUI 14-step QA walk + `--resume` validation | `umbrald --takeover` + 8 resumed sessions clean | Ollama & Gemini 2.5/3.x, `alt+m`, `alt+e`, `T-HRD-39` MCP trust | None (2 bugs found in QA fixed with TDD) | ✓ |
| 2 | | | | | | |
| 3 | | | | | | |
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
| Total days logged | 1 / 7 |
| Blocking regressions remaining | |
| Release 0.1 gate verdict | Pending (Day 1 logged) |
