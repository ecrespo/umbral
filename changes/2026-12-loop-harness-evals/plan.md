# Implementation Plan — Loop Engineering, Agent Harness & Agent Evals (`2026-12-loop-harness-evals`)

> Approved PRD: `specs/prd/umbral-harness-evals.md`
> Full Task List & Traceability Matrix: `specs/tasks/umbral-harness-evals-tasks.md`
> Diagrams: `docs/diagrams/umbral-architecture.excalidraw` (v2.0) and `docs/diagrams/umbral-agent-harness-loops.excalidraw` (v1.0)

## Phased Rollout Strategy (1 PR per Phase or Slice, 17/17 CI Green)

### Phase H3 (First) — Local Traces & `agentevals` Engine (`T-EVL-01` … `T-EVL-08`)
- **Why first:** Establishes durable trajectory telemetry (`turns`, `trace_spans`, `cache_read_tokens`) and a repeatable offline regression harness (`US-003`, `US-F2-001`, `US-F2-002`) *before* modifying the agent loop, so every Phase H1/H2 change is measured objectively.
- **Branch:** `feat/T-EVL-01-traces-agentevals`
- **Deliverables:**
  1. Migration `0013_turns_traces.sql` + `internal/traces` store + step/compact/approval/policy spans + `trace.*` RPCs + `umb trace`.
  2. Migration `0014_evals.sql` + pure-Go `internal/evals/domain` (`strict|unordered|subset|superset`, `tool_args_match_mode`, `pass@k`, `pass^k`) + state graders + opt-in `llmgw.Router` LLM-as-judge + `eval.*` RPCs + `umb eval`.
  3. Declarative baseline datasets (`evals/datasets/us003.yaml`, `usf2.yaml`, `usf2002.yaml`).
  4. Fyne Desktop **Traces & Evals** tab + Bubble Tea TUI `alt+t` inspector.

### Phase H1 (Second) — Loop 1 & Loop 2 Composable Harness (`T-HRN-01` … `T-HRN-07`)
- **Why second:** Directly fixes the empirical failure modes recorded in Umbral's benchmarks and verifies measurable gains via Phase H3's `umb eval compare`.
- **Branch:** `feat/T-HRN-01-agent-harness-loops`
- **Deliverables:**
  1. `internal/harness` middleware pipeline + `[harness]` config profiles.
  2. `DoomLoopMiddleware`, sliding-window `ToolRepairMiddleware`, parallel `ReadOnly` tool fan-out.
  3. `OffloadMiddleware`, micro-pruning, immutable cache-safe `req.System` prefix, and multi-turn compaction checkpoint reuse.
  4. Loop 2 `BeforeStop` `VerificationMiddleware` + opt-in `RubricMiddleware`.

### Phase H2 (Third) — Structured Planning, Scoped Subagents & Thread Fork (`T-SUB-01` … `T-SUB-05`)
- **Why third:** Builds cleanly atop H1's harness pipeline and H3's parent-child span linkage.
- **Branch:** `feat/T-SUB-01-planning-subagents-fork`
- **Deliverables:**
  1. `plan_update` tool + `threads.plan_json` + `thread.plan.get`.
  2. `delegate_subagent` scoped child threads (depth cap, narrowed policy, sub-budget, taint propagation).
  3. `thread.fork` at step `N` + `umb thread fork`.
  4. Fyne Desktop & TUI live plan strip and child-thread navigation.

### Phase H4 (Fourth) — Loop 3 Opt-In Event-Driven Automation (`T-TRG-01` … `T-TRG-04`)
- **Why fourth:** Extends Umbral's Active AI into bounded local automation once H1–H3 safety, verification, and tracing guarantees are in place.
- **Branch:** `feat/T-TRG-01-event-triggers`
- **Deliverables:**
  1. Migration `0015_triggers.sql` + `internal/triggers` rate/budget/offline/policy guardrails.
  2. Failed-block, git/fs hook, and local cron adapters.
  3. `trigger.*` RPCs (`userOnly`) + `umb trigger` CLI + E2E safety verification.
