# Tasks — Multi-Agent Profiles, Heterogeneous Providers/Models, Hooks & Subagent Worktrees

> **Delta:** `changes/2026-12-multi-agent-hooks-worktrees/delta-spec.md` (`PROPOSED`)
> **Plan:** `changes/2026-12-multi-agent-hooks-worktrees/plan.md`
> **Conventions:** Tests first (TDD), every test cites its `REQ_XXX_NNN`, `go test -race ./...` green, one task/phase per branch/PR.

---

## Phase 1 — Foundation (`AGENTS.md`, Migration `0020`, `internal/agentdefs`)

### [x] 2026-12-11 T-AGH-01 · `AGENTS.md` AAIF alignment (`GEMINI.md` + global `$XDG_CONFIG_HOME/umbral/AGENTS.md`)
- **What:** Extend `internal/context/domain/rules.go` and the rules gatherer adapter to include `GEMINI.local.md`/`GEMINI.md` in nearest-first precedence (`AGENTS` → `CLAUDE` → `GEMINI` → `WARP` → `CRUSH`) and append user-global `$XDG_CONFIG_HOME/umbral/AGENTS.md` at lowest precedence, surfaced in `thread.context`.
- **REQ:** REQ-CTX-009
- **Files:** `internal/context/domain/rules.go`, `internal/context/domain/rules_test.go`, `internal/context/adapters/fs/gatherer.go`, `internal/agents/context_inspect.go`
- **Depends on:** Delta `2026-12-multi-agent-hooks-worktrees` approval
- **Done:** `TestRulesPrecedenceIncludesGeminiAndGlobalAgentsMD_REQ_CTX_009` passes under `-race`.

### [x] 2026-12-11 T-AGH-02 · SQLite migration `0020_agents_and_hooks.sql` and `.go-arch-lint.yml` boundaries
- **What:** Add forward-only migration `0020_agents_and_hooks.sql` (`agent_profiles`, `hooks`, `hook_trust`, `threads.agent_profile`, `threads.isolation`), update `specs/data-model/umbral-schema.md`, and register `internal/agentdefs`, `internal/hooks`, and `assets/agents` components in `.go-arch-lint.yml` (Art. 3, Art. 6).
- **REQ:** Art. 3, Art. 6
- **Files:** `internal/store/migrations/0020_agents_and_hooks.sql`, `internal/store/migrations_test.go`, `.go-arch-lint.yml`, `specs/data-model/umbral-schema.md`
- **Depends on:** Delta `2026-12-multi-agent-hooks-worktrees` approval
- **Done:** `python3 tools/sdd_check.py`, `task arch`, and `go test -race ./internal/store/...` pass.

### [x] 2026-12-11 T-AGH-03 · Hexagonal `internal/agentdefs` module, embedded built-in profiles, and foreign importer
- **What:** Implement `internal/agentdefs/{domain,ports,adapters/{filestore,sqlstore,importer}}` + `service.go` for Markdown+YAML frontmatter parsing/writing, project > user > built-in resolution, CRUD with atomic disk+SQLite sync, embedded `assets/agents` (`orchestrator`, `coder`, `explorer`, `reviewer`, `security-auditor`), and read-only importer for `.claude/agents/*.md`, `.gemini/agents/*.md`, and `.opencode/agents/*.md`.
- **REQ:** REQ-AGP-001, REQ-AGP-003, REQ-AGP-005
- **Files:** `assets/agents/*`, `internal/agentdefs/domain/*`, `internal/agentdefs/ports/*`, `internal/agentdefs/adapters/*`, `internal/agentdefs/service.go`, `internal/agentdefs/service_test.go`
- **Depends on:** T-AGH-02
- **Done:** `TestAgentProfileFrontmatterPrecedenceAndImport_REQ_AGP_001`, `TestAgentProfileCRUDAndValidation_REQ_AGP_003`, and `TestBuiltinAgentProfilesEmbeddedAndOverridable_REQ_AGP_005` pass under `-race`.

---

## Phase 2 — Heterogeneous Multi-Provider Orchestration & Subagent Worktrees

### [x] 2026-12-11 T-AGH-04 · Independent per-agent/subagent provider, model, fallback chain, `local_only` & ACP routing
- **What:** Wire `agentdefs/ports.Registry` into `internal/agents` so threads and `delegate_subagent` resolve their own `provider/model`, `model_class`, ordered cross-provider `fallback_models[]`, `local_only` zero-egress enforcement, `reasoning_effort`, or `runtime: acp` (`acp_agent`), with per-provider/per-model trace and cost attribution.
- **REQ:** REQ-AGP-002, REQ-AGP-006
- **Files:** `internal/agents/runtime.go`, `internal/agents/turn.go`, `internal/agents/subagent.go`, `internal/agents/context_inspect.go`, `internal/agents/subagent_profiles_test.go`
- **Depends on:** T-AGH-03
- **Done:** `TestHeterogeneousProviderAndModelRoutingAcrossOrchestratorAndSubagents_REQ_AGP_002` and `TestContextInspectAndTracesExposeSubagentProfilesAndModels_REQ_AGP_006` pass under `-race`.

### [x] 2026-12-11 T-AGH-05 · Named subagent delegation (`delegate_subagent`), tool scoping, narrow-only ceilings & parallel fan-out
- **What:** Extend `delegate_subagent` (`internal/tools/adapters/builtin/subagent.go`, `internal/tools/ports/tool.go`, `internal/agents/subagent.go`) with `agent`, `model`, `model_class`, and `isolation` parameters; apply profile system prompt, tool allowlist/denylist, skills/MCP filters, narrow-only permission ceilings, upward taint propagation, and bounded parallel fan-out.
- **REQ:** REQ-AGP-004
- **Files:** `internal/tools/ports/tool.go`, `internal/tools/adapters/builtin/subagent.go`, `internal/agents/subagent.go`, `internal/agents/turn.go`, `internal/agents/subagent_test.go`
- **Depends on:** T-AGH-04
- **Done:** `TestNamedSubagentDelegationToolScopingAndNarrowCeiling_REQ_AGP_004` passes under `-race`.

### [x] 2026-12-11 T-AGH-06 · Subagent `isolation: worktree` and safe `.worktreeinclude` materialization
- **What:** Integrate `internal/worktrees` into `DelegateSubagent` when `isolation == "worktree"` (returning `worktree_id`, `branch`, `changed_files`, `diff_stat` without auto-merging) and implement safe `.worktreeinclude` file copying in `internal/worktrees` rejecting traversal, escaping symlinks, `.git` control files, protected dirs, and oversized files.
- **REQ:** REQ-WT-009, REQ-WT-010
- **Files:** `internal/worktrees/include.go`, `internal/worktrees/include_test.go`, `internal/worktrees/worktrees.go`, `internal/agents/subagent.go`, `internal/agents/subagent_worktree_test.go`
- **Depends on:** T-AGH-05
- **Done:** `TestSubagentWorktreeIsolationAndNoAutoMerge_REQ_WT_009` and `TestWorktreeIncludeSafetyAndRejection_REQ_WT_010` pass under `-race`.

---

## Phase 3 — Declarative Hooks Engine (`internal/hooks`) + Trust Pinning

### [x] 2026-12-11 T-AGH-07 · Hexagonal `internal/hooks` domain, TOML loader, Claude/Gemini importer & SHA-256 trust pinning
- **What:** Implement `internal/hooks/{domain,ports,adapters/{tomlconfig,sqlstore}}` + `service.go` supporting all 13 lifecycle events, glob/regex matchers, canonical SHA-256 digest over hook definition + local script bytes, default `held` (`untrusted`) state for project/imported hooks, re-holding on any file edit, and CRUD + trust pinning.
- **REQ:** REQ-HOK-001, REQ-HOK-004, REQ-HOK-005
- **Files:** `internal/hooks/domain/*`, `internal/hooks/ports/*`, `internal/hooks/adapters/*`, `internal/hooks/service.go`, `internal/hooks/trust_test.go`
- **Depends on:** T-AGH-02
- **Done:** `TestHookDiscoveryMatchersAndImport_REQ_HOK_001`, `TestProjectHooksHeldUntilSHA256TrustedAndSubordinateToPolicy_REQ_HOK_004`, and `TestHookCRUDDryRunAndEvents_REQ_HOK_005` pass under `-race`.

### [x] 2026-12-11 T-AGH-08 · Hook execution engine (`command`, `prompt`, `wasm`), JSON stdin/stdout, exit `0`/`2` & redaction
- **What:** Implement `internal/hooks/adapters/runner` executing `command` (bounded timeout, scrubbed env, OS sandbox), `prompt` (multi-provider LLM gate via `internal/llmgw` respecting `local_only`/`router.offline`/`egress_log`), and `wasm` (`internal/wasm` plugin), enforcing JSON `stdin`/`stdout`, exit `0`/`2` semantics, `fail_mode`, OTel spans, and `security.Redactor` scrubbing.
- **REQ:** REQ-HOK-002, REQ-HOK-003, REQ-HOK-006
- **Files:** `internal/hooks/adapters/runner/*`, `internal/hooks/runner_test.go`
- **Depends on:** T-AGH-07
- **Done:** `TestHookJSONContractAndExitCodeSemantics_REQ_HOK_002`, `TestHookHandlersCommandPromptAndWasm_REQ_HOK_003`, and `TestHookRedactionTimeoutsAndFailModes_REQ_HOK_006` pass under `-race`.

### [x] 2026-12-11 T-AGH-09 · Wire `HookMiddleware` into `internal/harness`, `internal/agents`, `internal/worktrees` & `cmd/umbrald`
- **What:** Add `HookMiddleware` to `internal/harness` (strictly subordinate to immutable `PolicyDecision`) and wire `SessionStart`, `UserPromptSubmit`, `BeforeTurn`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `PreCompact`, `SubagentStart`, `SubagentStop`, `WorktreeCreate`, `WorktreeRemove`, `Stop`, and `Notification` dispatch in `cmd/umbrald`.
- **REQ:** REQ-HOK-004, REQ-WT-009
- **Files:** `internal/harness/hooks.go`, `internal/harness/hooks_test.go`, `internal/agents/turn.go`, `internal/agents/subagent.go`, `internal/worktrees/worktrees.go`, `cmd/umbrald/main.go`
- **Depends on:** T-AGH-06, T-AGH-08
- **Done:** `TestHarnessHookMiddlewareCannotWidenPolicyDecision_REQ_HOK_004` and end-to-end worktree/hook tests pass under `-race`.

---

## Phase 4 — API v1.80 & CLI (`umb agent`, `umb hook`)

### [x] 2026-12-11 T-AGH-10 · JSON-RPC v1.80 `agent.profile.*` & `hook.*` handlers, `userOnly` guards & notifications
- **What:** Register §5.61 `agent.profile.*` and §5.62 `hook.*` in `internal/api`, add `thread.create.agent_profile`, wire `agent.profile_changed` / `hook.changed` / `hook.executed` notifications, update `agentpeer_wire_test.go` (`agentRefused`), and verify `api_schema_check.py`.
- **REQ:** REQ-AGP-003, REQ-HOK-005
- **Files:** `internal/api/agent_profiles.go`, `internal/api/hooks.go`, `internal/api/threads.go`, `internal/api/notify.go`, `internal/api/schema.go`, `internal/api/agentpeer_wire_test.go`, `internal/api/agents_hooks_wire_test.go`
- **Depends on:** T-AGH-03, T-AGH-07
- **Done:** `TestAgentProfileAndHookRPCUserOnlyWire_REQ_AGP_003` and `TestHookTrustAndTestRPCWire_REQ_HOK_005` pass under `-race`; `task schema` green.

### [x] 2026-12-11 T-AGH-11 · `umb agent` and `umb hook` CLI commands
- **What:** Implement `cmd/umb/agent.go` (`umb agent list|show|create|update|enable|disable|rm|import`) and `cmd/umb/hook.go` (`umb hook list|show|create|update|enable|disable|trust|test|rm`) with `--json`, sanitized terminal output (`REQ-SEC-035`), and SHA-256 digest preview before trust confirmation.
- **REQ:** REQ-CLI-012
- **Files:** `cmd/umb/main.go`, `cmd/umb/agent.go`, `cmd/umb/hook.go`, `cmd/umb/agent_hook_test.go`
- **Depends on:** T-AGH-10
- **Done:** `TestUmbAgentAndHookCLICommands_REQ_CLI_012` passes under `-race`.

---

## Phase 5 — Umbral Code & Umbral Desktop Interactive UIs, Examples & Spec Fold

### [x] 2026-12-11 T-AGH-12 · Umbral Code (`/agents`, `Alt+G`, `/hooks`, `/agent <name>`, `@agent:<name>`)
- **What:** Add `AgentProfileClient` and `HookClient` daemon ports in `internal/tui/ports` & `adapters/daemon`, implement interactive `/agents` (`Alt+G`) and `/hooks` overlays in `internal/tui` (CRUD, provider/model/fallback & worktree selectors, SHA-256 trust confirmation, dry-run test), `/agent <name>` + `Tab` primary switching, `@agent:<name>` delegation, Command Palette entries, and subagent visibility in `/context`.
- **REQ:** REQ-TUI-013, REQ-AGP-006
- **Files:** `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/daemon.go`, `internal/tui/agents_manager.go`, `internal/tui/hooks_manager.go`, `internal/tui/context_view.go`, `internal/tui/palette.go`, `internal/tui/agents_hooks_test.go`
- **Depends on:** T-AGH-10
- **Done:** `TestUmbralCodeAgentsAndHooksManagers_REQ_TUI_013` passes under `-race`.

### [x] 2026-12-11 T-AGH-13 · Umbral Desktop `Agents` & `Hooks` management views + Bridge methods
- **What:** Add typed `AgentProfile*` and `Hook*` methods to `internal/desktop`, build Fyne `AgentsView` and `HooksView` in `cmd/umbral-desktop/fyneapp` (CRUD forms, per-agent Provider/Model/Fallback/LocalOnly/Worktree controls, SHA-256 trust approval cards for held repo hooks, dry-run hook tester, jump-to-worktree diff/merge), and wire into Command Palette & `/agents` / `/hooks`.
- **REQ:** REQ-DSK-017, REQ-AGP-006
- **Files:** `internal/desktop/agents_hooks.go`, `cmd/umbral-desktop/fyneapp/bridge_iface.go`, `cmd/umbral-desktop/fyneapp/agents_manager.go`, `cmd/umbral-desktop/fyneapp/hooks_manager.go`, `cmd/umbral-desktop/fyneapp/agents_hooks_test.go`, `cmd/umbral-desktop/fyneapp/app.go`
- **Depends on:** T-AGH-10
- **Done:** `TestDesktopAgentsAndHooksViewsCRUDAndTrust_REQ_DSK_017` passes under `-race`.

### [x] 2026-12-11 T-AGH-14 · Repo starter `.umbral/` examples, docs, spec fold & full CI verification
- **What:** Add curated starter examples in `docs/examples/umbral-multi-agent/`, update `assets/skills/umbral-core-guide/`, fold approved delta into `specs/prd/umbral-f2.md`, `specs/technical/umbral-architecture.md`, `specs/api/umbral-daemon-api-v1.md`, and `specs/tasks/umbral-hardening-tasks.md`, archive delta, and verify `task ci` 25/25 green.
- **REQ:** Art. 1, Art. 2, Art. 9
- **Files:** `docs/examples/umbral-multi-agent/*`, `assets/skills/umbral-core-guide/*`, `specs/**`
- **Depends on:** T-AGH-01 … T-AGH-13
- **Done:** Full `task ci` (specs, schema, arch, lint, race tests, packaging) green.

---

## Traceability matrix

| REQ | Tasks | Verification |
|---|---|---|
| REQ-CTX-009 | T-AGH-01 | TestRulesPrecedenceIncludesGeminiAndGlobalAgentsMD_REQ_CTX_009 |
| REQ-AGP-001 | T-AGH-03 | TestAgentProfileFrontmatterPrecedenceAndImport_REQ_AGP_001 |
| REQ-AGP-002 | T-AGH-04 | TestHeterogeneousProviderAndModelRoutingAcrossOrchestratorAndSubagents_REQ_AGP_002 |
| REQ-AGP-003 | T-AGH-03, T-AGH-10 | TestAgentProfileCRUDAndValidation_REQ_AGP_003, TestAgentProfileAndHookRPCUserOnlyWire_REQ_AGP_003 |
| REQ-AGP-004 | T-AGH-05 | TestNamedSubagentDelegationToolScopingAndNarrowCeiling_REQ_AGP_004 |
| REQ-AGP-005 | T-AGH-03 | TestBuiltinAgentProfilesEmbeddedAndOverridable_REQ_AGP_005 |
| REQ-AGP-006 | T-AGH-04, T-AGH-12, T-AGH-13 | TestContextInspectAndTracesExposeSubagentProfilesAndModels_REQ_AGP_006 |
| REQ-HOK-001 | T-AGH-07 | TestHookDiscoveryMatchersAndImport_REQ_HOK_001 |
| REQ-HOK-002 | T-AGH-08 | TestHookJSONContractAndExitCodeSemantics_REQ_HOK_002 |
| REQ-HOK-003 | T-AGH-08 | TestHookHandlersCommandPromptAndWasm_REQ_HOK_003 |
| REQ-HOK-004 | T-AGH-07, T-AGH-09 | TestProjectHooksHeldUntilSHA256TrustedAndSubordinateToPolicy_REQ_HOK_004, TestHarnessHookMiddlewareCannotWidenPolicyDecision_REQ_HOK_004 |
| REQ-HOK-005 | T-AGH-07, T-AGH-10 | TestHookCRUDDryRunAndEvents_REQ_HOK_005, TestHookTrustAndTestRPCWire_REQ_HOK_005 |
| REQ-HOK-006 | T-AGH-08 | TestHookRedactionTimeoutsAndFailModes_REQ_HOK_006 |
| REQ-WT-009 | T-AGH-06, T-AGH-09 | TestSubagentWorktreeIsolationAndNoAutoMerge_REQ_WT_009 |
| REQ-WT-010 | T-AGH-06 | TestWorktreeIncludeSafetyAndRejection_REQ_WT_010 |
| REQ-CLI-012 | T-AGH-11 | TestUmbAgentAndHookCLICommands_REQ_CLI_012 |
| REQ-TUI-013 | T-AGH-12 | TestUmbralCodeAgentsAndHooksManagers_REQ_TUI_013 |
| REQ-DSK-017 | T-AGH-13 | TestDesktopAgentsAndHooksViewsCRUDAndTrust_REQ_DSK_017 |
