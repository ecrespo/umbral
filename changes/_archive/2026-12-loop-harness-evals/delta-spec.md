# Delta — Loop Engineering, Agent Harness & Trace-Driven Agent Evals (`2026-12-loop-harness-evals`)

| Field | Value |
|---|---|
| **Status** | `APPROVED 2026-12-04` — Master SDD package across 4 phases (**H3 → H1 → H2 → H4**) |
| **Date** | 2026-12-04 |
| **PRD** | `specs/prd/umbral-harness-evals.md` |
| **Tasks** | `specs/tasks/umbral-harness-evals-tasks.md` (`T-EVL-01`…`08`, `T-HRN-01`…`07`, `T-SUB-01`…`05`, `T-TRG-01`…`04`) |
| **REQs** | `REQ-TRC-001`…`002`, `REQ-EVL-001`…`004`, `REQ-HRN-001`…`008`, `REQ-TRG-001`…`002` (16 MUST requirements) |
| **References** | LangChain *The Art of Loop Engineering*, *The Anatomy of an Agent Harness*, *Traces Start the Agent Improvement Loop*, `langchain-ai/agentevals`; Umbral reports `US-003`, `US-F2-001`, `US-F2-002` |

## Overview

This approved SDD package evolves Umbral's agent runtime into a composable, observable, self-verifying **Agent Harness** anchored by a 100% local-first **SQLite Trace Store & Go `agentevals` Engine**:

1. **Phase H3 (Baseline First — `T-EVL-01`…`08`):** Durable SQLite `turns`, `trace_spans`, and `trace_annotations` (`internal/traces`, migration `0013`); pure-Go `agentevals` trajectory matchers (`strict`, `unordered`, `subset`, `superset` + `tool_args_match_mode`) and deterministic workspace/state graders + opt-in LLM-as-a-judge via `llmgw.Router` (`internal/evals`, migration `0014`); `umb trace`, `umb eval`, Fyne Desktop **Traces & Evals** tab, TUI `alt+t` inspector; declarative baseline datasets for `US-003`, `US-F2-001`, `US-F2-002`.
2. **Phase H1 (Loop 1 & Loop 2 Harness Core — `T-HRN-01`…`07`):** Composable `internal/harness` middleware pipeline (`BeforeTurn`, `BeforeModel`, `AfterModel`, `BeforeTool`, `AfterTool`, `BeforeStop`, `OnError`), `DoomLoopMiddleware`, sliding-window `ToolRepairMiddleware`, parallel `ReadOnly` tool fan-out, `OffloadMiddleware` + cache-stable compaction checkpoint reuse, and Loop 2 `BeforeStop` deterministic verification + optional `RubricMiddleware`.
3. **Phase H2 (Planning, Scoped Subagents & Thread Fork — `T-SUB-01`…`05`):** `plan_update` checklist persisted in `threads.plan_json`, `delegate_subagent` scoped child threads with narrowed policy/budget/taint isolation, `thread.fork` at step `N`, and Fyne/TUI plan & child-thread views.
4. **Phase H4 (Loop 3 Opt-In Event Triggers — `T-TRG-01`…`04`):** `internal/triggers` (migration `0015`) for failed command blocks, git/fs hooks, and local cron schedules under strict rate limits, cost caps, offline checks, and policy floors.

## Trace → Eval → Harness Improvement Flywheel

```mermaid
sequenceDiagram
    participant User as User / CLI / Desktop / TUI
    participant Harness as Agent Harness (Loop 1 & 2)
    participant Trace as internal/traces (SQLite WAL)
    participant Eval as internal/evals (agentevals Go)
    participant GW as llmgw.Router (Local / Remote)

    User->>Harness: thread.send (or Loop 3 trigger)
    Harness->>GW: model step (stable cached prefix)
    Harness->>Harness: parallel ReadOnly / DoomLoop / ToolRepair
    Harness->>Harness: Loop 2 BeforeStop verifier (go test / rubric)
    Harness->>Trace: persist turn + step/tool/verify/compact spans
    User->>Trace: umb trace annotate / Desktop 1-click Save as Eval
    Trace->>Eval: eval.dataset.from_trace (redacted trajectory)
    User->>Eval: umb eval run --k 3 --baseline <run> [--judge model]
    Eval->>Eval: trajectory match (strict|unordered|subset|superset) + state graders
    opt Opt-in LLM-as-Judge
        Eval->>GW: rubric prompt (local Ollama/yzma or remote, redacted)
        GW-->>Eval: score + rationale
    end
    Eval-->>User: pass@k, pass^k, cost/latency diff, regression gate verdict
```

## Architecture & Constitution Alignment

- **Local-first (Art. 4):** SQLite WAL stores all traces, annotations, datasets, and eval runs; deterministic trajectory & state graders run 100% offline at zero cost; LLM-as-a-judge is strictly opt-in via `llmgw.Router`.
- **Hexagonal boundaries (Art. 3):** `internal/harness`, `internal/traces`, `internal/evals`, and `internal/triggers` are isolated behind `domain` / `ports` / `adapters` rules documented in `specs/technical/umbral-architecture.md` §5.2 (DD-018, DD-019).
- **Safety & secrets (Art. 5):** No middleware, verifier, subagent, or trigger may bypass `security.Decide()` or OS sandbox confinement; all `trace.*`, `eval.*`, and `trigger.*` RPCs are `userOnly`; trace exports are redacted before leaving the daemon.
