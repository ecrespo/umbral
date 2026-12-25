# Umbral — specification package (SDD v2, spec-anchored)

This folder holds the Spec-Driven Development artifacts the code is written from.

**Status on 2026-12-24:** constitution 1.7, PRD MVP 1.35, F2 PRD 0.34, API v1.84, Technical Design
1.143, Data Model 1.37 (23 migrations, 59 DDL objects), Plan 1.15. `python3 tools/sdd_check.py`
passes with no CRITICAL and no HIGH finding: **345 of 345 MUST requirements** have a task across
**333 tasks** (332/333 closed, 99.7%).

- **Phases:** F0 closed on 2026-09-26, F1 on 2026-10-22, F2a on 2026-10-24, F2b–F2f on 2026-12-08
  (with `T-PKG-05` macOS Liquid Glass `Assets.car` closed on 2026-12-20, 35/35 F2 tasks), H1–H4
  (24/24), F3 Platform (11/11), and Hardening + `DD-023`–`DD-043` (197/198).
- **Deltas:** **149** are archived under `../changes/_archive/` and **0** are open in `../changes/`.
- **Open tasks:** only **`T-REL-01`** in `tasks/umbral-hardening-tasks.md` (the 7-day daily-driver
  soak of `umbral-code` in `../docs/qa/rel-01-tui-week.md`, currently 1/7 days logged).

`../AGENTS.md`, under "Known status", is the running record; when this summary and that file
disagree, that file is the newer one.

## Map

| Path | What it is |
|---|---|
| `../AGENTS.md`, `../CLAUDE.md` | instructions for agents; they point to the constitution |
| `../docs/ARCHITECTURE.md` | research (Warp, Wave, Crush, Zed/ACP) and conceptual architecture |
| `../docs/adr/ADR-0001-architectural-style.md` | architectural style decision |
| `../docs/adr/ADR-0002-orchestration-surface.md` | workspaces, waits, integrations and restore guarantees |
| `../docs/adr/ADR-0003-desktop-toolkit-fyne.md` | pure-Go Fyne v2 desktop client decision |
| `constitution.md` | 9 non-negotiable articles, the stack constraints and their amendments |
| `prd/umbral-mvp.md` | PRD with EARS criteria (REQ-*) for F0, F1 and the release |
| `prd/umbral-f2.md` | PRD for F2: orchestration, the agent in the terminal, desktop, durability and remote hosts, Windows, extensibility, multi-agents/hooks, semantic index, settings/onboarding, multi-tabs/splits, rich media & artifacts |
| `prd/umbral-harness-evals.md` | PRD for H1–H4: Loop Engineering, composable Agent Harness, local Trace store, native `agentevals`, and opt-in Event Triggers |
| `prd/umbral-f3.md` | PRD for Phase F3 Platform: Background Agents, MCP Server & ACP Server, and pure-Go `wazero` WASM Plugins |
| `api/umbral-daemon-api-v1.md` | JSON-RPC contract client ↔ `umbrald` (v1.84) |
| `technical/umbral-architecture.md` | Technical Design (DD-001 … DD-043) |
| `data-model/umbral-schema.md` | SQLite schema (migrations `0001`–`0023`), indexes ↔ queries, retention, recovery |
| `plans/umbral-mvp-plan.md` | phased plan |
| `tasks/umbral-f0-tasks.md`, `tasks/umbral-f1-tasks.md`, `tasks/umbral-f2-tasks.md`, `tasks/umbral-hardening-tasks.md`, `tasks/umbral-harness-evals-tasks.md`, `tasks/umbral-f3-tasks.md` | executable tasks with traceability matrices and execution logs |
| `analyze/analyze-2026-09-20b.md` | current validation: verdict READY TO IMPLEMENT; C-03 and C-04, both LOW, are open |
| `analyze/analyze-2026-09-20.md`, `analyze/analyze-2026-09-11b.md`, `analyze/analyze-2026-09-11.md` | earlier reports, kept as history |
| `../changes/` | the open Delta Specs |
| `../changes/_archive/` | the folded Delta Specs, kept as the record of what changed and why |
| `../docs/checkpoints/` | inventories verified against the filesystem, and each phase's closing checkpoint |
| `../docs/reports/` | the live runs of US-003, US-F2-001 and US-F2-002 |
| `../docs/qa/` | the walkthroughs a person performs: F0/F1 TUI, F2 Desktop (Linux & macOS), and `T-REL-01` 7-day soak |
| `../docs/runbooks/rule-signing.md` | custody of the rule-signing key |
| `../docs/user/` | user documentation: providers, data retention |
| `../assets/branding/umbral-icons/` | icon kit (Linux/Windows/macOS), SVG sources and generators |
| `../tools/sdd_check.py` | REQ → task coverage and DDL check, run by `task specs` and CI |

## Flow

1. Read in order: constitution → the task → only the spec sections the task touches
   (`../AGENTS.md`, "Mandatory reading order").
2. One task per branch and per pull request, tests first.
3. Any change to specified behaviour enters as a Delta in `changes/<YYYY-MM>-<slug>/` and is
   ratified before it is folded and archived. Code and `specs/` never diverge silently.

```bash
task specs                                                             # coverage, DDL, Mermaid, pinned tools
python3 tools/sdd_check.py                                             # coverage and DDL alone
python3 assets/branding/umbral-icons/tools/build.py --out /tmp/icons   # regenerate icons
```
