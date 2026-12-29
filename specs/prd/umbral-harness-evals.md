# PRD — Umbral Loop Engineering, Agent Harness & Agent Evals (Phases H1–H4)

## Metadata

| Field | Value |
|---|---|
| **Document** | PRD — Loop Engineering, Agent Harness & Local-First Agent Evals |
| **Version** | `0.1` |
| **Status** | `APPROVED 2026-12-04` (SDD package `changes/2026-12-loop-harness-evals/`) |
| **Author** | E. Crespo (assisted draft) |
| **Constitution** | `specs/constitution.md` (Articles 1–9) |
| **Prerequisites** | F0–F2 built, Hardening sandbox + Model Relay, Multi-Provider & OAuth 2.0 (PRs #118 & #119) |
| **Tasks** | `specs/tasks/umbral-harness-evals-tasks.md` (`T-EVL-01`…`08`, `T-HRN-01`…`07`, `T-SUB-01`…`05`, `T-TRG-01`…`04`) |

---

## 1. Motivation & Empirical Grounding

Umbral's own live benchmark reports demonstrated four recurring agent failure modes that cannot be solved by swapping model weights alone:

1. **Thrashing / doom loops:** `US-003` run 9 spent 28 tool calls and 8m19s oscillating `read_file` ↔ `edit_file`; `US-F2-002` runs 3 & 7 repeated abort/retry cycles until hitting the 10-minute timeout.
2. **Premature completion without verification:** `US-003` runs 18 & 19 ended with `StopEndTurn` leaving uncompiled syntax errors because nothing ran deterministic tests/builds before exiting.
3. **Brittle tool repair & cache-hostile context:** `US-F2-001` run 2 aborted with `StopToolError` *after* the code fix had already passed `go test`, due to `repair.go`'s single-shot abort; multi-turn threads re-compact from raw history (`turn.go:297`) and mutate `req.System` mid-turn (`budget.go:206`), busting prompt caching.
4. **Ephemeral telemetry & ad-hoc evals:** turn stop reasons live only in an in-memory ring buffer (`Runtime.ends`), OTel spans vanish unless an external collector is running, and every live benchmark duplicates harness setup and grading logic.

Drawing on **Loop Engineering** (4-loop stack), **Agent Harness Anatomy** ($\text{Agent} = \text{Model} + \text{Harness}$), **Trace-Driven Improvement Loops**, and **`langchain-ai/agentevals`**, this PRD specifies four incremental, 100% local-first phases executed in measurement-first order: **H3 (Traces & Evals Baseline) → H1 (Loop 1/2 Harness Core) → H2 (Planning & Subagents) → H4 (Loop 3 Opt-In Triggers)**.

---

## 2. Requirements (EARS)

### 2.1 Phase H3 — Local Trace Store & `agentevals` Engine (Loop 4)

- **REQ-TRC-001** · MUST · ubiquitous — THE SYSTEM SHALL persist durable turn metadata (`turns`), step/llm/tool/compact/approval/policy/verify/subagent execution spans (`trace_spans`), and token/cache/reasoning accounting (`cache_read_tokens`, `reasoning_tokens`, `duration_ms`, `step_index`, `trace_id`) locally in SQLite WAL (`internal/traces`, migration `0013`) so full agent trajectories survive daemon restarts with zero external collector or cloud service required (Art. 4).
- **REQ-TRC-002** · MUST · event — WHEN the user queries, annotates, or exports traces via `trace.list`, `trace.get`, `trace.annotate`, or `trace.export` (all `userOnly`), `umb trace`, Fyne Desktop's Traces tab, or TUI `alt+t`, THE SYSTEM SHALL return reconstructed redacted trajectories (messages, tool calls, decisions, spans, usage, and annotations), SHALL support exporting in `agentevals`-compatible JSON and JSONL formats, and SHALL never expose raw secrets or OAuth tokens (Art. 5).
- **REQ-EVL-001** · MUST · event — WHEN the user creates or extends an evaluation dataset (`eval.dataset.create|list|add_case|from_trace` or `umb eval dataset from-trace`), THE SYSTEM SHALL store versioned eval cases (`eval_datasets`, `eval_cases`, migration `0014`) capturing inputs, redacted reference trajectories, workspace fixtures, and grader definitions, enabling any failed production or local trace to become a reproducible regression case in one command.
- **REQ-EVL-002** · MUST · ubiquitous — THE SYSTEM SHALL provide a pure-Go deterministic evaluation engine (`internal/evals/domain`) implementing `agentevals`-style trajectory matchers (`strict`, `unordered`, `subset`, `superset`) with configurable `tool_args_match_mode` (`exact`, `ignore`, `subset`, `superset`) and per-tool argument match overrides, alongside deterministic workspace/state graders (command exit codes, git diff assertions, file assertions, policy decision checks, and zero-egress checks), executing offline with zero LLM cost by default (Art. 4).
- **REQ-EVL-003** · MUST · optional — WHERE an evaluation run explicitly opts into an LLM-as-a-judge grader (`--judge <provider/model>` or case rubric), THE SYSTEM SHALL execute reference-free (`TRAJECTORY_ACCURACY_PROMPT`) or reference-based trajectory and final-response rubric evaluators strictly through Umbral's `llmgw.Router` (supporting local Ollama/yzma offline as well as configured remote providers under redaction, cost caps, and `egress_log`).
- **REQ-EVL-004** · MUST · event — WHEN `eval.run` or `umb eval run <dataset> [--k N] [--baseline RUN_ID] [--fail-under SCORE]` executes, THE SYSTEM SHALL persist per-attempt results and aggregate statistics (`pass_rate`, `pass@k`, `pass^k`, `total_cost_micro_usd`, latency, tool-error rate) in `eval_runs` and `eval_results`, SHALL compare against a baseline via `eval.compare` / `umb eval compare`, SHALL exit non-zero when regression thresholds fail, and SHALL surface trace inspection, annotation, and eval run comparisons in Fyne Desktop and TUI.

### 2.2 Phase H1 — Loop 1 & Loop 2 Composable Agent Harness

- **REQ-HRN-001** · MUST · ubiquitous — THE SYSTEM SHALL structure agent turn execution around a composable harness middleware pipeline (`internal/harness`: `BeforeTurn`, `BeforeModel`, `AfterModel`, `BeforeTool`, `AfterTool`, `BeforeStop`, `OnError`) configured via `[harness]` profiles in `config.toml`, keeping every middleware independently testable and strictly subordinate to `security.Decide()` and OS sandbox confinement (Art. 3, Art. 5).
- **REQ-HRN-002** · MUST · unwanted — IF an agent repeats identical or oscillating `(tool, normalized_args/target, error)` calls exceeding the configured `doom_loop` threshold within a sliding window, THEN `DoomLoopMiddleware` SHALL interrupt the cycle by injecting a structured corrective directive once and, if thrashing persists, SHALL terminate the turn with `stop_reason = doom_loop` rather than exhausting the step or timeout budget.
- **REQ-HRN-003** · MUST · ubiquitous — THE SYSTEM SHALL replace single-shot tool-error termination with a bounded sliding-window `ToolRepairMiddleware` (providing targeted JSON Schema diff feedback up to configurable consecutive and per-turn limits) AND SHALL execute independent `ReadOnly` tool calls within a single assistant step concurrently while preserving deterministic result ordering, taint propagation, and `security.Decide()` checks.
- **REQ-HRN-004** · MUST · ubiquitous — THE SYSTEM SHALL prevent context rot and preserve KV prompt caching by: (a) offloading tool outputs above a configurable byte threshold into durable artifacts referenced by compact pointers (`messages.offload_ref`), (b) micro-pruning stale large tool outputs before invoking LLM summarization, (c) keeping the `req.System` prefix stable across steps instead of mutating it mid-turn, and (d) persisting and reusing compaction checkpoints across subsequent turns of the same thread.
- **REQ-HRN-005** · MUST · optional — WHERE a harness profile configures Loop 2 pre-stop verification (`BeforeStop`), THE SYSTEM SHALL execute configured deterministic verifiers (such as project build, test, or lint commands bounded by timeout and policy) and optional opt-in `RubricMiddleware` before accepting `end_turn`, feeding concrete failure diagnostics back into Loop 1 for up to `max_verify_retries` attempts before stopping or escalating to the user.

### 2.3 Phase H2 — Structured Planning, Scoped Subagents & Thread Fork

- **REQ-HRN-006** · MUST · event — WHEN an agent invokes the built-in `plan_update` tool (`ReadOnly` state mutation on its own thread), THE SYSTEM SHALL persist the structured step checklist in `threads.plan_json`, expose it via `thread.plan.get` and `thread.plan_updated` notifications, and display live step progress in Fyne Desktop and the Bubble Tea TUI.
- **REQ-HRN-007** · MUST · event — WHEN an agent invokes `delegate_subagent`, THE SYSTEM SHALL spawn a scoped child thread (`threads.parent_thread_id`) with an isolated context window, a strict recursion depth cap, an inherited-or-narrowed permission mode (never wider than the parent's), a bounded sub-budget deducted from the parent's token/cost cap, parent-child `trace_spans` linkage, upward taint propagation (`REQ-SEC-006`), and distilled summary return to the parent turn.
- **REQ-HRN-008** · MUST · event — WHEN a client invokes `thread.fork` naming a thread and step index (or checkpoint), THE SYSTEM SHALL create a new thread copying history, plan state, and taint up to that exact step without mutating the source thread, enabling safe trajectory branching and deterministic debugging.
- **REQ-HRN-009** · MUST · optional — WHERE `[agents] auto_continue = true` is enabled in `config.toml` (default `true`, with bounded `[agents] auto_continue_max_hops`, range `1..10`, default `6`, editable live via `config.settings.update` alongside live `default_budget_tokens`, `compact_threshold_tokens`, and default `orchestrator`/`coder` agent profiles), WHEN a top-level native thread finishes with `stop_reason = budget` or `max_steps` while work remains (not cancelled, not `doom_loop`, not over cumulative ancestor-chain `max_cost_usd_per_thread`, and `hop < auto_continue_max_hops`), THE SYSTEM SHALL persist a structured memory-handoff `system_note` checkpoint (preserving `USER GOAL`, completed work, trailing subagent/tool results, plan state, and next action), fork a fresh child thread inheriting mode, model, profile, plan, bound panes, and taint (`REQ-SEC-006`), emit `thread.auto_continued` (`{parent_thread_id, child_thread_id, root_thread_id, hop, max_hops, reason}`), and automatically launch the continuation turn so `umbral-code` and `umbral-desktop` follow the active child seamlessly without user intervention.

### 2.4 Phase H4 — Loop 3 Opt-In Event-Driven Automation

- **REQ-TRG-001** · MUST · optional — WHERE the user explicitly creates and enables a local trigger (`trigger.add|enable`, `umb trigger`, migration `0015`) for failed command blocks, git hooks, file watches, or local cron schedules, THE SYSTEM SHALL evaluate incoming events against the trigger's filter and launch a scoped thread with the rendered prompt template.
- **REQ-TRG-002** · MUST · ubiquitous — THE SYSTEM SHALL enforce mandatory guardrails on every Loop 3 trigger: disabled by default on creation, per-trigger hourly rate limits, deduplication windows, per-run cost/step caps, `router.offline = true` respect, audit logging in `trigger_runs`, and strict policy enforcement (never granting `full-auto` or bypassing destructive-command approvals).

---

## 3. Constitution Check

- **Art. 1 (Code quality):** Pure-Go implementations, zero mandatory external services, `gofumpt`, `golangci-lint`, `gosec`, `gitleaks`.
- **Art. 2 (Traceable tests):** All 16 MUST requirements map 1:1 to TDD-first `-race` tests in `specs/tasks/umbral-harness-evals-tasks.md`.
- **Art. 3 (Hexagonal boundaries):** `internal/harness`, `internal/traces`, `internal/evals`, and `internal/triggers` follow strict `domain` / `ports` / `adapters` separation verified by `.go-arch-lint.yml` and `scripts/desktop_imports.sh`.
- **Art. 4 (Local-first & privacy):** Local SQLite trace store + zero-cost offline deterministic `agentevals` by default; LLM-as-judge is strictly opt-in via `llmgw.Router`; `offline = true` always enforced.
- **Art. 5 (Safety & secrets):** Subagents, verifiers, and triggers can never widen permissions or bypass `security.Decide()` or OS sandbox confinement; trace exports are redacted; all `trace.*`, `eval.*`, and `trigger.*` RPCs are `userOnly`.
- **Art. 6 (Data integrity):** Forward-only migrations `0013`–`0015`, prefixed ULIDs (`trn_`, `ann_`, `eds_`, `ecs_`, `ern_`, `ers_`, `trg_`, `trr_`), epoch ms timestamps, micro-USD costs.
