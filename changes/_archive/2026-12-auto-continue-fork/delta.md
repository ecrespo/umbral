# Delta `2026-12-auto-continue-fork`

- **Date:** 2026-12-28
- **Status:** Ratified (folded into `specs/prd/umbral-harness-evals.md` §2.3 `REQ-HRN-009`, `specs/technical/umbral-architecture.md` `DD-046`, `specs/api/umbral-daemon-api-v1.md` §6 `thread.auto_continued`, and `specs/tasks/umbral-hardening-tasks.md` `T-UMD-03`)
- **Affected specs:**
  - `specs/prd/umbral-harness-evals.md` (`REQ-HRN-009`)
  - `specs/technical/umbral-architecture.md` (`DD-046`)
  - `specs/api/umbral-daemon-api-v1.md` (§6 notification `thread.auto_continued`)
  - `specs/tasks/umbral-hardening-tasks.md` (`T-UMD-03`)

## Motivation

During multi-step software engineering tasks (CI triage, refactors, release pipelines), a thread
often exhausts its per-thread token budget (`StopBudget`) or step limit (`StopMaxSteps`) cleanly
after producing a wrap-up summary, forcing the user to manually run `/fork <continue>` repeatedly.
Additionally, updating `[agents] default_budget_tokens` or `compact_threshold_tokens` via Settings
previously required restarting `umbrald`.

## Requirements

- **REQ-HRN-009** · MUST · optional — WHERE `[agents] auto_continue = true` is enabled in `config.toml` (with bounded `[agents] auto_continue_max_hops`, range `1..10`, default `3`, editable live via `config.settings.update` alongside live `default_budget_tokens` and `compact_threshold_tokens`), WHEN a top-level native thread finishes with `stop_reason = budget` or `max_steps` while work remains (not cancelled, not `doom_loop`, not over cumulative ancestor-chain `max_cost_usd_per_thread`, and `hop < auto_continue_max_hops`), THE SYSTEM SHALL persist a structured memory-handoff `system_note` checkpoint (preserving `USER GOAL`, completed work, plan state, and next action), fork a fresh child thread inheriting mode, model, profile, plan, bound panes, and taint (`REQ-SEC-006`), emit `thread.auto_continued` (`{parent_thread_id, child_thread_id, root_thread_id, hop, max_hops, reason}`), and automatically launch the continuation turn so `umbral-code` and `umbral-desktop` follow the active child seamlessly without user intervention.
