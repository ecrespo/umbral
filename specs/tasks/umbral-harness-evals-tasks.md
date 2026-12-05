# Tasks — Loop Engineering, Agent Harness & Agent Evals (Phases H3 → H1 → H2 → H4)

> PRD: `specs/prd/umbral-harness-evals.md` (`APPROVED 2026-12-04`).
> Master SDD Package: `changes/2026-12-loop-harness-evals/{delta-spec.md,plan.md}`.
> Execution order: **Phase H3 (Traces & `agentevals` Baseline) → Phase H1 (Harness Core: Loop 1 & Loop 2) → Phase H2 (Planning, Subagents & Thread Fork) → Phase H4 (Loop 3 Opt-In Event Triggers)**.
> Every task follows TDD-first: write failing tests citing the REQ ID before implementation, verify `go test -race ./...`, and kill mutations.

---

## Phase H3 · Local Trace Store, `agentevals` Engine & Loop 4 Flywheel (Baseline First)

### [x] 2026-12-04 T-EVL-01 · Migration `0013_turns_traces.sql` and `internal/traces` durable local store
- **What:** Add forward-only SQLite migration `0013_turns_traces.sql` (`turns`, `trace_spans`, `trace_annotations`, plus column extensions on `threads`, `messages`, `usage`) and implement `internal/traces/{domain,ports,adapters/tracestore}` persisting turn outcomes, step/llm/tool/compact/approval/policy/verify/subagent spans, `cache_read_tokens`, `reasoning_tokens`, and human/automated annotations. Update `.go-arch-lint.yml`.
- **REQ:** REQ-TRC-001
- **Files:** `internal/store/migrations/0013_turns_traces.sql`, `internal/traces/domain/**`, `internal/traces/ports/**`, `internal/traces/adapters/tracestore/**`, `.go-arch-lint.yml`
- **Depends on:** SDD approval (`2026-12-loop-harness-evals`)
- **Done:** `TestTraceStorePersistsTurnsSpansAndAnnotationsAcrossRestart_REQ_TRC_001` and `task arch` pass under `-race`.

### [x] 2026-12-04 T-EVL-02 · Wire trace capture into runtime/gateway, `trace.*` RPCs, and `umb trace` CLI
- **What:** Emit step, compaction, approval-wait, and policy spans from `internal/agents` and `cache_read_tokens`/`reasoning_tokens`/`trace_id` from `internal/llmgw` into `internal/traces` (keeping `internal/obs` as a leaf sink). Expose `userOnly` JSON-RPC methods `trace.list`, `trace.get`, `trace.annotate`, `trace.export` (with mandatory secret redaction and `agentevals` JSON / JSONL formats) and CLI `umb trace list|show|annotate|export`. Update `specs/api/umbral-daemon-api-v1.md`.
- **REQ:** REQ-TRC-001, REQ-TRC-002
- **Files:** `internal/agents/turn.go`, `internal/llmgw/router.go`, `internal/api/traces.go`, `cmd/umbrald/traces.go`, `cmd/umb/trace.go`, `specs/api/umbral-daemon-api-v1.md`
- **Depends on:** T-EVL-01
- **Done:** `TestTraceRPCsAndCLIExportRedactedAgentevalsTrajectory_REQ_TRC_002` and `task schema` pass under `-race`.

### [x] 2026-12-04 T-EVL-03 · Migration `0014_evals.sql` and pure-Go `agentevals` trajectory matchers (`internal/evals/domain`)
- **What:** Add migration `0014_evals.sql` (`eval_datasets`, `eval_cases`, `eval_runs`, `eval_results`) and implement pure-stdlib `internal/evals/domain`: trajectory matchers (`strict`, `unordered`, `subset`, `superset`), `tool_args_match_mode` (`exact`, `ignore`, `subset`, `superset`), per-tool argument match overrides (regex, path normalization, custom predicates), and `pass@k` / `pass^k` unbiased estimators.
- **REQ:** REQ-EVL-001, REQ-EVL-002
- **Files:** `internal/store/migrations/0014_evals.sql`, `internal/evals/domain/**`, `.go-arch-lint.yml`
- **Depends on:** T-EVL-01
- **Done:** `TestTrajectoryMatchersStrictUnorderedSubsetSuperset_REQ_EVL_002` and `TestPassAtKAndPassPowKMath_REQ_EVL_002` pass under `-race`.

### [x] 2026-12-04 T-EVL-04 · State graders and opt-in LLM-as-a-judge evaluator (`internal/evals`)
- **What:** Implement deterministic workspace/state graders (command exit code, git diff / file match, policy decision assertions, zero-egress check) and opt-in LLM-as-a-judge trajectory & rubric evaluators (`TRAJECTORY_ACCURACY_PROMPT` and reference-based rubric) routed through `llmgw.Router` (offline-compatible with Ollama/yzma or any configured remote provider under redaction and `egress_log`).
- **REQ:** REQ-EVL-002, REQ-EVL-003
- **Files:** `internal/evals/ports/**`, `internal/evals/graders.go`, `internal/evals/judge.go`, `internal/evals/evals_test.go`
- **Depends on:** T-EVL-03
- **Done:** `TestDeterministicStateAndZeroEgressGraders_REQ_EVL_002` and `TestOptInLLMJudgeRoutesThroughGatewayAndRespectsOffline_REQ_EVL_003` pass under `-race`.

### [x] 2026-12-04 T-EVL-05 · Eval runner service, `eval.*` JSON-RPC methods, and `umb eval` CLI
- **What:** Implement `internal/evals` dataset store, `trace -> case` curator, multi-attempt (`k`) runner, baseline comparator, `userOnly` RPCs (`eval.dataset.create|list|add_case|from_trace`, `eval.run`, `eval.results`, `eval.compare`), and CLI (`umb eval dataset from-trace`, `umb eval run [--k] [--judge] [--baseline] [--fail-under]`, `umb eval compare`). Update `specs/api/umbral-daemon-api-v1.md`.
- **REQ:** REQ-EVL-001, REQ-EVL-004
- **Files:** `internal/evals/service.go`, `internal/evals/adapters/evalstore/**`, `internal/api/evals.go`, `cmd/umbrald/evals.go`, `cmd/umb/eval.go`, `specs/api/umbral-daemon-api-v1.md`
- **Depends on:** T-EVL-02, T-EVL-04
- **Done:** `TestEvalDatasetFromTrace_REQ_EVL_001` and `TestEvalRunBaselineCompareAndGateExitCode_REQ_EVL_004` pass under `-race`.

### [x] 2026-12-04 T-EVL-06 · Declarative eval datasets for `US-003`, `US-F2-001`, and `US-F2-002` baseline
- **What:** Express Umbral's existing live scenarios (`e2e/us003`, `e2e/usf2`, `usf2002`) as versioned declarative eval datasets under `evals/datasets/` with trajectory + state graders so H1/H2 harness improvements can be benchmarked apples-to-apples against the pre-H1 baseline.
- **REQ:** REQ-EVL-001, REQ-EVL-002, REQ-EVL-004
- **Files:** `evals/datasets/us003.yaml`, `evals/datasets/usf2.yaml`, `evals/datasets/usf2002.yaml`, `internal/evals/datasets_test.go`
- **Depends on:** T-EVL-05
- **Done:** `TestBuiltinEvalDatasetsValidateAndGradeDeterministically_REQ_EVL_001` passes under `-race`.

### [x] 2026-12-04 T-EVL-07 · Fyne Desktop `Traces & Evals` tab and TUI `alt+t` trace inspector
- **What:** Add typed trace/eval bridge methods in `internal/desktop/traces.go`, mount `TracesView` in `cmd/umbral-desktop/fyneapp/traces.go` (trajectory timeline, spans, pass/fail annotations, 1-click "Save as Eval Case", eval run comparison, headless `fyne/v2/test`), and add `alt+t` trace summary/annotator in `internal/tui/traces.go`.
- **REQ:** REQ-TRC-002, REQ-EVL-004
- **Files:** `internal/desktop/traces.go`, `cmd/umbral-desktop/fyneapp/traces.go`, `cmd/umbral-desktop/fyneapp/traces_test.go`, `internal/tui/traces.go`, `internal/tui/traces_test.go`
- **Depends on:** T-EVL-05
- **Done:** `TestFyneTracesAndEvalComparisonView_REQ_EVL_004` and `TestTUITraceInspectorAndAnnotate_REQ_TRC_002` pass under `-race`.

### [x] 2026-12-04 T-EVL-08 · Phase H3 E2E flywheel verification & spec closure
- **What:** Add full-daemon E2E test exercising turn execution → local SQLite trace capture → annotation → `dataset from-trace` → deterministic + mock LLM-judge eval run → baseline diff & regression gate; verify `task ci` and `lat check`.
- **REQ:** REQ-TRC-001, REQ-TRC-002, REQ-EVL-001, REQ-EVL-002, REQ-EVL-003, REQ-EVL-004
- **Files:** `cmd/umbrald/traces_evals_e2e_test.go`, `docs/user/evals.md`, `docs/reference/cli.md`
- **Depends on:** T-EVL-06, T-EVL-07
- **Done:** `TestEndToEndTraceToEvalRegressionFlywheel_REQ_EVL_004`, `task specs`, `task schema`, `task arch`, and `golangci-lint` pass green.

---

## Phase H1 · Loop 1 & Loop 2 Composable Agent Harness & Context Engineering

### [x] 2026-12-04 T-HRN-01 · `internal/harness` middleware contracts, pipeline engine, and `.go-arch-lint.yml`
- **What:** Define pure-Go `internal/harness/{domain,ports}` contracts (`Middleware`, `TurnContext`, `StepContext`, `ToolEvent`, `StopVerdict`, `Profile`), implement ordered pipeline execution (`BeforeTurn`, `BeforeModel`, `AfterModel`, `BeforeTool`, `AfterTool`, `BeforeStop`, `OnError`), and add `[harness]` strict schema validation in `internal/config/`. Update `.go-arch-lint.yml`.
- **REQ:** REQ-HRN-001
- **Files:** `internal/harness/domain/**`, `internal/harness/ports/**`, `internal/harness/pipeline.go`, `internal/harness/pipeline_test.go`, `internal/config/settings.go`, `.go-arch-lint.yml`
- **Depends on:** T-EVL-08 (or independent after SDD approval)
- **Done:** `TestHarnessPipelineHookOrderAndPolicySubordination_REQ_HRN_001` and `task arch` pass under `-race`.

### [x] 2026-12-04 T-HRN-02 · `DoomLoopMiddleware` and sliding-window `ToolRepairMiddleware`
- **What:** Implement `DoomLoopMiddleware` (normalizes tool/target/error fingerprints over a sliding window, injects one structured corrective directive on cycle detection, and stops with `stop_reason = doom_loop` if oscillation persists) and sliding-window `ToolRepairMiddleware` (targeted schema-diff repair feedback with configurable consecutive and per-turn budgets, replacing single-shot `t.repairing` abort in `internal/agents/repair.go`).
- **REQ:** REQ-HRN-002, REQ-HRN-003
- **Files:** `internal/harness/doomloop.go`, `internal/harness/doomloop_test.go`, `internal/harness/repair.go`, `internal/harness/repair_test.go`, `internal/agents/repair.go`
- **Depends on:** T-HRN-01
- **Done:** `TestDoomLoopMiddlewareNudgesThenBreaksOscillation_REQ_HRN_002` and `TestToolRepairSlidingWindowRecoversWithoutPrematureAbort_REQ_HRN_003` pass under `-race`.

### [x] 2026-12-04 T-HRN-03 · Parallel `ReadOnly` tool fan-out with deterministic ordering
- **What:** Update `internal/agents/turn.go` to batch contiguous `ReadOnly` tool calls within an assistant step and run them concurrently (bounded by configurable concurrency), preserving deterministic message/result order, taint propagation, span attribution, and `security.Decide()` grants while keeping `WriteFS`/`Exec`/`Network` strictly sequential.
- **REQ:** REQ-HRN-003
- **Files:** `internal/agents/turn.go`, `internal/agents/parallel_tools_test.go`
- **Depends on:** T-HRN-01
- **Done:** `TestParallelReadOnlyToolsPreserveOrderTaintAndPolicy_REQ_HRN_003` passes under `-race`.

### [x] 2026-12-04 T-HRN-04 · Context engineering: `OffloadMiddleware`, micro-pruning, cache-stable prefix, and checkpoint reuse
- **What:** Implement `OffloadMiddleware` (persists tool outputs exceeding byte threshold under thread artifacts and stores compact pointer + head/tail preview with `messages.offload_ref`), micro-pruning of stale large tool outputs before LLM summarization, immutable `req.System` prefix (moving compaction summaries into a dedicated user/context checkpoint message instead of mutating `req.System` in `budget.go:206`), and multi-turn reuse of persisted `system_note` checkpoints in `turn.go:297`.
- **REQ:** REQ-HRN-004
- **Files:** `internal/harness/offload.go`, `internal/context/domain/budget.go`, `internal/context/domain/budget_test.go`, `internal/agents/turn.go`, `internal/agents/compaction_reuse_test.go`
- **Depends on:** T-HRN-01
- **Done:** `TestOffloadAndCacheSafeCompactionReuseCheckpoints_REQ_HRN_004` passes under `-race`.

### [x] 2026-12-04 T-HRN-05 · Loop 2 `BeforeStop` verification gate (`VerificationMiddleware` + opt-in `RubricMiddleware`)
- **What:** Implement `VerificationMiddleware` running configured deterministic project verifiers (e.g., build/test/lint commands bounded by timeout and policy) before accepting `end_turn`, feeding structured stderr/exit diagnostics back into Loop 1 for up to `max_verify_retries` attempts, plus optional opt-in `RubricMiddleware` using `llmgw.Router`.
- **REQ:** REQ-HRN-005
- **Files:** `internal/harness/verify.go`, `internal/harness/rubric.go`, `internal/harness/verify_test.go`
- **Depends on:** T-HRN-01
- **Done:** `TestBeforeStopVerificationFeedsFailuresBackAndCapsRetries_REQ_HRN_005` passes under `-race`.

### [x] 2026-12-04 T-HRN-06 · Wire harness profiles into `internal/agents` and `cmd/umbrald`
- **What:** Integrate `HarnessPipeline` into `internal/agents/runtime.go` and `turn.go`, emit `verify` / `compact` spans into `internal/traces`, and wire `[harness]` profiles in `cmd/umbrald/main.go`.
- **REQ:** REQ-HRN-001, REQ-HRN-002, REQ-HRN-004, REQ-HRN-005
- **Files:** `internal/agents/runtime.go`, `internal/agents/turn.go`, `cmd/umbrald/harness.go`, `cmd/umbrald/main.go`
- **Depends on:** T-HRN-02, T-HRN-03, T-HRN-04, T-HRN-05
- **Done:** `TestDaemonHarnessProfileConfiguresAllMiddlewares_REQ_HRN_001` passes under `-race`.

### [x] 2026-12-04 T-HRN-07 · Phase H1 E2E verification, baseline comparison against H3, and docs
- **What:** Add real-daemon E2E test verifying doom-loop recovery, tool-repair recovery, offloading, cache-stable compaction, and Loop 2 pre-stop verification catching a broken build and self-correcting; document `[harness]` profiles in `docs/reference/configuration.md`.
- **REQ:** REQ-HRN-001, REQ-HRN-002, REQ-HRN-003, REQ-HRN-004, REQ-HRN-005
- **Files:** `cmd/umbrald/harness_e2e_test.go`, `docs/reference/configuration.md`
- **Depends on:** T-HRN-06
- **Done:** `TestEndToEndHarnessSelfCorrectsBrokenBuildAndBreaksDoomLoop_REQ_HRN_005` and full `task ci` pass green.

---

## Phase H2 · Structured Planning, Scoped Subagents & Thread Fork

### [x] 2026-12-05 T-SUB-01 · `plan_update` built-in tool, `threads.plan_json` persistence, and `thread.plan.get` RPC
- **What:** Implement `plan_update` built-in tool (`ReadOnly` thread-state update) persisting structured checklist items (`pending`/`in_progress`/`done`/`blocked`) into `threads.plan_json`, emitting `thread.plan_updated` bus events, and serving `thread.plan.get`.
- **REQ:** REQ-HRN-006
- **Files:** `internal/tools/adapters/builtin/plan.go`, `internal/agents/adapters/threadstore/threadstore.go`, `internal/api/threads.go`, `specs/api/umbral-daemon-api-v1.md`
- **Depends on:** T-EVL-01, T-HRN-06
- **Done:** `TestPlanUpdatePersistsChecklistAndPublishesEvent_REQ_HRN_006` passes under `-race`.

### [x] 2026-12-05 T-SUB-02 · `delegate_subagent` scoped child threads with narrowed policy, budget, and taint propagation
- **What:** Implement `delegate_subagent` tool & runtime orchestration creating child threads (`threads.parent_thread_id`) with isolated context, recursion depth cap (default 2), inherited-or-narrowed permission mode (never escalating above parent), deducted token/cost sub-budget, parent-child `trace_spans` (`subagent` kind), upward taint propagation (`REQ-SEC-006`), and distilled summary return.
- **REQ:** REQ-HRN-007
- **Files:** `internal/agents/subagent.go`, `internal/agents/subagent_test.go`, `internal/tools/adapters/builtin/subagent.go`, `internal/api/threads.go`
- **Depends on:** T-SUB-01
- **Done:** `TestSubagentEnforcesDepthNarrowedPolicyBudgetAndTaint_REQ_HRN_007` passes under `-race`.

### [x] 2026-12-05 T-SUB-03 · `thread.fork` checkpointing at step N
- **What:** Implement `thread.fork` RPC and `umb thread fork <thread> --step N` creating a branched thread with history, plan state, and taint copied cleanly through step `N` without mutating the parent thread.
- **REQ:** REQ-HRN-008
- **Files:** `internal/agents/fork.go`, `internal/agents/fork_test.go`, `internal/api/threads.go`, `cmd/umb/thread.go`, `specs/api/umbral-daemon-api-v1.md`
- **Depends on:** T-SUB-01
- **Done:** `TestThreadForkCopiesHistoryPlanAndTaintAtStepN_REQ_HRN_008` passes under `-race`.

### [x] 2026-12-05 T-SUB-04 · Fyne Desktop and Bubble Tea TUI plan strip + subagent indicators
- **What:** Surface live `thread.plan_updated` checklist progress and child-thread subagent links in `cmd/umbral-desktop/fyneapp/threads.go` (headless `fyne/v2/test`) and `internal/tui/agent.go`.
- **REQ:** REQ-HRN-006, REQ-HRN-007
- **Files:** `cmd/umbral-desktop/fyneapp/threads.go`, `cmd/umbral-desktop/fyneapp/threads_test.go`, `internal/tui/agent.go`, `internal/tui/agent_test.go`
- **Depends on:** T-SUB-02
- **Done:** `TestFyneAndTUIRenderLivePlanAndSubagentChildren_REQ_HRN_006` passes under `-race`.

### [x] 2026-12-05 T-SUB-05 · Phase H2 E2E integration tests & docs
- **What:** Add real-daemon E2E test covering `plan_update`, `delegate_subagent` (confirming policy/budget/taint isolation and parent-child trace linkage), and `thread.fork`; update `docs/reference/cli.md`.
- **REQ:** REQ-HRN-006, REQ-HRN-007, REQ-HRN-008
- **Files:** `cmd/umbrald/planning_subagents_e2e_test.go`, `docs/reference/cli.md`
- **Depends on:** T-SUB-03, T-SUB-04
- **Done:** `TestEndToEndPlanSubagentAndForkTraceLinkage_REQ_HRN_007` and full `task ci` pass green.

---

## Phase H4 · Loop 3 Opt-In Event-Driven Automation

### [x] 2026-12-05 T-TRG-01 · Migration `0015_triggers.sql` and `internal/triggers` core service with guardrails
- **What:** Add migration `0015_triggers.sql` (`triggers`, `trigger_runs`) and implement `internal/triggers/{domain,ports,service}` with disabled-by-default creation, per-trigger hourly rate limiting, event deduplication, per-run cost/step caps, offline guards, and strict refusal of `full-auto`. Update `.go-arch-lint.yml`.
- **REQ:** REQ-TRG-001, REQ-TRG-002
- **Files:** `internal/store/migrations/0015_triggers.sql`, `internal/triggers/domain/**`, `internal/triggers/ports/**`, `internal/triggers/service.go`, `internal/triggers/service_test.go`, `.go-arch-lint.yml`
- **Depends on:** T-HRN-06
- **Done:** `TestTriggersEnforceRateLimitsOfflineCostCapAndPolicyFloor_REQ_TRG_002` and `task arch` pass under `-race`.

### [x] 2026-12-05 T-TRG-02 · Trigger adapters (failed block bus subscriber, local cron, git/fs hook)
- **What:** Implement `internal/triggers/adapters/` listening to `block.closed` (exit code / command regex filters), local cron schedules, and git/fs change triggers, launching bounded threads through `agents/ports` and recording every attempt in `trigger_runs`.
- **REQ:** REQ-TRG-001
- **Files:** `internal/triggers/adapters/triggerstore/**`, `internal/triggers/adapters/sources/**`, `internal/triggers/adapters/sources/sources_test.go`
- **Depends on:** T-TRG-01
- **Done:** `TestTriggerSourcesFireScopedThreadsAndRecordRuns_REQ_TRG_001` passes under `-race`.

### [x] 2026-12-05 T-TRG-03 · `trigger.*` RPCs (`userOnly`) and `umb trigger` CLI
- **What:** Expose `trigger.add`, `trigger.list`, `trigger.enable`, `trigger.disable`, `trigger.remove`, and `trigger.runs` (all `userOnly`), wire in `cmd/umbrald/`, and add `umb trigger add|list|enable|disable|remove|runs`. Update `specs/api/umbral-daemon-api-v1.md` and `docs/reference/cli.md`.
- **REQ:** REQ-TRG-001, REQ-TRG-002
- **Files:** `internal/api/triggers.go`, `cmd/umbrald/triggers.go`, `cmd/umb/trigger.go`, `specs/api/umbral-daemon-api-v1.md`, `docs/reference/cli.md`
- **Depends on:** T-TRG-02
- **Done:** `TestTriggerRPCsAreUserOnlyAndDriveCLILifecycle_REQ_TRG_001` and `task schema` pass under `-race`.

### [x] 2026-12-05 T-TRG-04 · Phase H4 E2E verification & spec closure
- **What:** Add real-daemon E2E test proving a triggered turn respects `ask` approvals on destructive commands, rate-limits bursts, and skips cleanly under `router.offline = true`; verify `task ci` and `lat check`.
- **REQ:** REQ-TRG-001, REQ-TRG-002
- **Files:** `cmd/umbrald/triggers_e2e_test.go`, `docs/user/triggers.md`
- **Depends on:** T-TRG-03
- **Done:** `TestEndToEndTriggerRespectsPolicyRateLimitAndOffline_REQ_TRG_002` and full `task ci` pass green.

---

## Traceability matrix

| REQ | Tasks | Verification |
|---|---|---|
| REQ-TRC-001 | T-EVL-01, T-EVL-02, T-EVL-08 | `TestTraceStorePersistsTurnsSpansAndAnnotationsAcrossRestart_REQ_TRC_001` |
| REQ-TRC-002 | T-EVL-02, T-EVL-07, T-EVL-08 | `TestTraceRPCsAndCLIExportRedactedAgentevalsTrajectory_REQ_TRC_002`, `TestTUITraceInspectorAndAnnotate_REQ_TRC_002` |
| REQ-EVL-001 | T-EVL-03, T-EVL-05, T-EVL-06, T-EVL-08 | `TestEvalDatasetFromTrace_REQ_EVL_001`, `TestBuiltinEvalDatasetsValidateAndGradeDeterministically_REQ_EVL_001` |
| REQ-EVL-002 | T-EVL-03, T-EVL-04, T-EVL-06, T-EVL-08 | `TestTrajectoryMatchersStrictUnorderedSubsetSuperset_REQ_EVL_002`, `TestPassAtKAndPassPowKMath_REQ_EVL_002`, `TestDeterministicStateAndZeroEgressGraders_REQ_EVL_002` |
| REQ-EVL-003 | T-EVL-04, T-EVL-08 | `TestOptInLLMJudgeRoutesThroughGatewayAndRespectsOffline_REQ_EVL_003` |
| REQ-EVL-004 | T-EVL-05, T-EVL-06, T-EVL-07, T-EVL-08 | `TestEvalRunBaselineCompareAndGateExitCode_REQ_EVL_004`, `TestFyneTracesAndEvalComparisonView_REQ_EVL_004`, `TestEndToEndTraceToEvalRegressionFlywheel_REQ_EVL_004` |
| REQ-HRN-001 | T-HRN-01, T-HRN-06, T-HRN-07 | `TestHarnessPipelineHookOrderAndPolicySubordination_REQ_HRN_001`, `TestDaemonHarnessProfileConfiguresAllMiddlewares_REQ_HRN_001` |
| REQ-HRN-002 | T-HRN-02, T-HRN-06, T-HRN-07 | `TestDoomLoopMiddlewareNudgesThenBreaksOscillation_REQ_HRN_002` |
| REQ-HRN-003 | T-HRN-02, T-HRN-03, T-HRN-07 | `TestToolRepairSlidingWindowRecoversWithoutPrematureAbort_REQ_HRN_003`, `TestParallelReadOnlyToolsPreserveOrderTaintAndPolicy_REQ_HRN_003` |
| REQ-HRN-004 | T-HRN-04, T-HRN-06, T-HRN-07 | `TestOffloadAndCacheSafeCompactionReuseCheckpoints_REQ_HRN_004` |
| REQ-HRN-005 | T-HRN-05, T-HRN-06, T-HRN-07 | `TestBeforeStopVerificationFeedsFailuresBackAndCapsRetries_REQ_HRN_005`, `TestEndToEndHarnessSelfCorrectsBrokenBuildAndBreaksDoomLoop_REQ_HRN_005` |
| REQ-HRN-006 | T-SUB-01, T-SUB-04, T-SUB-05 | `TestPlanUpdatePersistsChecklistAndPublishesEvent_REQ_HRN_006`, `TestFyneAndTUIRenderLivePlanAndSubagentChildren_REQ_HRN_006` |
| REQ-HRN-007 | T-SUB-02, T-SUB-04, T-SUB-05 | `TestSubagentEnforcesDepthNarrowedPolicyBudgetAndTaint_REQ_HRN_007`, `TestEndToEndPlanSubagentAndForkTraceLinkage_REQ_HRN_007` |
| REQ-HRN-008 | T-SUB-03, T-SUB-05 | `TestThreadForkCopiesHistoryPlanAndTaintAtStepN_REQ_HRN_008` |
| REQ-TRG-001 | T-TRG-01, T-TRG-02, T-TRG-03, T-TRG-04 | `TestTriggerSourcesFireScopedThreadsAndRecordRuns_REQ_TRG_001`, `TestTriggerRPCsAreUserOnlyAndDriveCLILifecycle_REQ_TRG_001` |
| REQ-TRG-002 | T-TRG-01, T-TRG-03, T-TRG-04 | `TestTriggersEnforceRateLimitsOfflineCostCapAndPolicyFloor_REQ_TRG_002`, `TestEndToEndTriggerRespectsPolicyRateLimitAndOffline_REQ_TRG_002` |

---

## Execution log

| Date | Tasks | Status | Summary |
|---|---|---|---|
| 2026-12-04 | T-EVL-01…08, T-HRN-01…07, T-SUB-01…05, T-TRG-01…04 | specified | Approved SDD package `2026-12-loop-harness-evals` created with PRD (`specs/prd/umbral-harness-evals.md`), DD-018/DD-019 in `specs/technical/umbral-architecture.md`, migrations `0013`–`0015` in `specs/data-model/umbral-schema.md`, updated Excalidraw v2.0 + Loops diagrams, and `README.md`. Ready to begin Phase H3 (`T-EVL-01`). |
| 2026-12-04 | T-EVL-01…08 | done | Phase H3 closed: migrations `0013`–`0014`, `internal/traces` + `internal/evals`, `trace.*`/`eval.*` `userOnly` RPCs, `umb trace`/`umb eval` CLI, declarative `US-003`/`US-F2-001`/`US-F2-002` datasets, Fyne Desktop `Traces & Evals` tab, TUI `alt+t` Trace Inspector, full E2E flywheel test, `docs/user/evals.md`, `docs/reference/cli.md`, and `README.md` updated. |
| 2026-12-04 | T-HRN-01…07 | done | Phase H1 closed: `internal/harness` pipeline + `[harness]` config, `DoomLoopMiddleware`, sliding-window `ToolRepairMiddleware`, parallel `ReadOnly` tool fan-out, `OffloadMiddleware` + micro-pruning + cache-safe compaction + checkpoint reuse, Loop 2 `BeforeStop` `VerificationMiddleware` & `RubricMiddleware`, E2E test (`TestEndToEndHarnessSelfCorrectsBrokenBuildAndBreaksDoomLoop_REQ_HRN_005`), `docs/reference/configuration.md`, and `README.md` updated. |
| 2026-12-05 | T-SUB-01…05 | done | Phase H2 closed: `plan_update` built-in tool + `threads.plan_json` + `thread.plan.get`/`thread.plan_updated`, `delegate_subagent` with depth cap (2), inherited-or-narrowed mode, deducted sub-budget, `subagent` trace spans & upward taint propagation (`REQ-SEC-006`), `thread.fork` RPC + `umb thread fork --step N`, live plan strip & subagent indicators in Fyne Desktop and Bubble Tea TUI, E2E test (`TestEndToEndPlanSubagentAndForkTraceLinkage_REQ_HRN_007`), `docs/reference/cli.md`, and `README.md` updated. |
| 2026-12-05 | T-TRG-01…04 | done | Phase H4 closed (completing all Loop Engineering H1–H4 phases): migration `0015_triggers.sql`, `internal/triggers/{domain,ports,service}` with disabled-by-default/rate-limit/dedup/cost-cap/offline/policy-floor guardrails, SQLite `triggerstore` + `block.closed`/cron/git/fs source adapters, `userOnly` `trigger.*` RPCs, `umb trigger` CLI, E2E test (`TestEndToEndTriggerRespectsPolicyRateLimitAndOffline_REQ_TRG_002`), `docs/user/triggers.md`, `docs/reference/cli.md`, and `README.md` updated. |
