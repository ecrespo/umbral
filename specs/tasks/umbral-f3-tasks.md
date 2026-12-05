# Tasks — Umbral Phase F3 Platform (Background Agents, MCP/ACP Server & WASM Plugins)

## Conventions

- One task per atomic commit with footers `Refs: T-F3-…` and `REQ: …`.
- Tests first, always (`-race` green, `gofumpt`, `golangci-lint`, `task arch`, `task schema`, `task specs`).
- States: `[ ]` pending, `[~]` in progress, `[x] YYYY-MM-DD` done.

---

## Slice F3a · Background Agents (Persistent Queue + Mandatory Worktree Isolation)

### [x] 2026-12-05 T-F3-01 · Migration `0016_background_jobs.sql` and `internal/background` core service with guardrails
- **What:** Add migration `0016_background_jobs.sql` (`background_jobs`), prefix `bgj` in `internal/store/ids.go`, and implement `internal/background/{domain,ports,service}` enforcing mandatory worktree isolation, per-job step/token/cost/timeout budgets, state machine (`queued|running|paused|completed|failed|cancelled`), restart recovery, and strict policy ceiling (`auto-edit` max; `full-auto` strictly when OS sandbox is enforcing). Update `.go-arch-lint.yml`.
- **REQ:** REQ-BKG-001, REQ-BKG-003
- **Files:** `internal/store/migrations/0016_background_jobs.sql`, `internal/store/ids.go`, `internal/background/domain/**`, `internal/background/ports/**`, `internal/background/service.go`, `internal/background/service_test.go`, `.go-arch-lint.yml`
- **Depends on:** T-TRG-04
- **Done:** `TestBackgroundJobsEnforceWorktreeBudgetAndSandboxPolicyCeiling_REQ_BKG_003` and `task arch` pass under `-race`.

### [x] 2026-12-05 T-F3-02 · SQLite `bgstore` adapter and worktree-isolated background worker runner
- **What:** Implement `internal/background/adapters/bgstore` (SQLite persistence & restart recovery) and the bounded worker loop launching worktree-isolated threads, enforcing timeouts/pause/cancel, and tracking cost/step completion.
- **REQ:** REQ-BKG-001, REQ-BKG-002
- **Files:** `internal/background/adapters/bgstore/**`, `internal/background/worker.go`, `internal/background/worker_test.go`
- **Depends on:** T-F3-01
- **Done:** `TestBackgroundWorkerPersistsQueueRecoversRestartAndIsolatesWorktree_REQ_BKG_001` passes under `-race`.

### [x] 2026-12-05 T-F3-03 · `background.*` `userOnly` RPCs, `cmd/umbrald` wiring, `umb bg` CLI, and UI visibility
- **What:** Serve `background.submit`, `background.list`, `background.get`, `background.pause`, `background.resume`, and `background.cancel` (all `userOnly`), wire into `cmd/umbrald`, add `umb bg submit|list|get|pause|resume|cancel`, and update `specs/api/umbral-daemon-api-v1.md` and `docs/reference/cli.md`.
- **REQ:** REQ-BKG-002, REQ-BKG-003
- **Files:** `internal/api/background.go`, `internal/api/background_test.go`, `internal/api/agentpeer_wire_test.go`, `cmd/umbrald/background.go`, `cmd/umb/bg.go`, `specs/api/umbral-daemon-api-v1.md`
- **Depends on:** T-F3-02
- **Done:** `TestBackgroundRPCsAreUserOnlyAndDriveLifecycle_REQ_BKG_002` and `task schema` pass under `-race`.

---

## Slice F3b · MCP Server & ACP Server (Stdio + Loopback Streamable HTTP)

### [x] 2026-12-05 T-F3-04 · `internal/mcpserver` JSON-RPC protocol core, tool/resource catalog, redaction, and transports
- **What:** Implement `internal/mcpserver/{domain,ports,server.go,http.go}` serving MCP `initialize`, `tools/list`, `tools/call`, `resources/list`, `resources/read` over stdio and opt-in loopback-only (`127.0.0.1`) Streamable HTTP with constant-time bearer auth, exposing Umbral read & policy-mediated mutating surfaces with mandatory secret redaction. Update `.go-arch-lint.yml`.
- **REQ:** REQ-MCPS-001, REQ-MCPS-002, REQ-MCPS-003
- **Files:** `internal/mcpserver/**`, `.go-arch-lint.yml`
- **Depends on:** T-F3-03
- **Done:** `TestMCPServerStdioLoopbackAuthRedactionAndPolicyMediation_REQ_MCPS_001` passes under `-race`.

### [x] 2026-12-05 T-F3-05 · `umb mcp serve` CLI bridge to `umbrald`
- **What:** Add `umb mcp serve [--http 127.0.0.1:PORT]` connecting to `umbrald` over its authenticated local socket, forwarding read and policy-mediated mutating MCP tool calls with redaction, refusing non-loopback `--http` addresses, and printing the generated bearer token only to stderr/ephemeral output.
- **REQ:** REQ-MCPS-001, REQ-MCPS-002, REQ-MCPS-003
- **Files:** `cmd/umb/mcp_serve.go`, `cmd/umb/mcp.go`, `cmd/umb/mcp_serve_test.go`
- **Depends on:** T-F3-04
- **Done:** `TestUmbMCPServeEnforcesLoopbackAndRedactsDaemonResponses_REQ_MCPS_003` passes under `-race`.

### [x] 2026-12-05 T-F3-06 · `internal/acpserver` ACP JSON-RPC server core and transports
- **What:** Implement `internal/acpserver/{domain,ports,server.go,http.go}` exposing Umbral's own agent runtime as an ACP server (`initialize`, `session/new`, `session/prompt`, `session/cancel`) over stdio and opt-in loopback (`127.0.0.1`) Streamable HTTP with bearer auth, streaming deltas, tool-call updates, and structured plan progress while preventing mode escalation or approval bypass. Update `.go-arch-lint.yml`.
- **REQ:** REQ-ACPS-001, REQ-ACPS-002
- **Files:** `internal/acpserver/**`, `.go-arch-lint.yml`
- **Depends on:** T-F3-04
- **Done:** `TestACPServerStreamsSessionsAndEnforcesPolicyAndTraceMediation_REQ_ACPS_001` passes under `-race`.

### [x] 2026-12-05 T-F3-07 · `umb acp serve` CLI bridge to `umbrald`
- **What:** Add `umb acp serve [--http 127.0.0.1:PORT]` bridging external ACP editors/clients to `umbrald`'s thread runtime, enforcing loopback-only HTTP binding, bearer auth, and policy mediation.
- **REQ:** REQ-ACPS-001, REQ-ACPS-002
- **Files:** `cmd/umb/acp_serve.go`, `cmd/umb/main.go`, `cmd/umb/acp_serve_test.go`
- **Depends on:** T-F3-06
- **Done:** `TestUmbACPServeBridgesSessionAndRefusesModeEscalation_REQ_ACPS_002` passes under `-race`.

---

## Slice F3c · Pure-Go `wazero` WASM Plugins & Platform Closure

### [x] 2026-12-05 T-F3-08 · `internal/wasm` pure-Go `wazero` runtime with memory/time caps, WASI confinement & SHA-256 pinning
- **What:** Add `github.com/tetratelabs/wazero` and implement `internal/wasm/{domain,ports,adapters/wazero}` with memory page limits, wall-clock execution timeouts, context cancellation, strict WASI confinement (no network sockets, explicit directory mounts only), and mandatory SHA-256 digest verification before compilation. Update `.go-arch-lint.yml`.
- **REQ:** REQ-WSM-001, REQ-WSM-002
- **Files:** `go.mod`, `go.sum`, `internal/wasm/**`, `.go-arch-lint.yml`
- **Depends on:** T-F3-07
- **Done:** `TestWazeroSandboxEnforcesDigestMemoryTimeoutAndWASIConfinement_REQ_WSM_001` passes under `-race`.

### [x] 2026-12-05 T-F3-09 · WASM tool registration (`wasm_<plugin>_<tool>`) and mandatory taint propagation
- **What:** Implement `internal/tools/adapters/wasmtools` registering trusted WASM plugin tools under `wasm_<plugin>_<tool>` with declared risk classification (`ReadOnly` default; `WriteFS` only when explicitly granted and mediated by `security.Decide()`) and marking every WASM tool output `tainted = true` (`REQ-SEC-006`). Extend `internal/plugins/domain` manifests with optional `wasm` tool descriptors.
- **REQ:** REQ-WSM-002, REQ-WSM-003
- **Files:** `internal/plugins/domain/**`, `internal/tools/adapters/wasmtools/**`, `.go-arch-lint.yml`
- **Depends on:** T-F3-08
- **Done:** `TestWASMToolsRegisterWithPolicyAndPropagateTaint_REQ_WSM_003` passes under `-race`.

### [x] 2026-12-05 T-F3-10 · Wire WASM plugin tools into `cmd/umbrald` and real compiled `.wasm` module execution test
- **What:** Wire `wazero` runtime and `wasmtools` loader into `cmd/umbrald` so installed plugins with pinned `.wasm` modules register their tools automatically into the daemon tool registry, verified with an in-repo minimal valid WASM binary fixture.
- **REQ:** REQ-WSM-001, REQ-WSM-002, REQ-WSM-003
- **Files:** `cmd/umbrald/wasm.go`, `cmd/umbrald/main.go`, `internal/wasm/adapters/wazero/runtime_test.go`
- **Depends on:** T-F3-09
- **Done:** `TestWASMPluginLoadsPinnedModuleAndEnforcesConfinement_REQ_WSM_002` passes under `-race`.

### [x] 2026-12-05 T-F3-11 · Phase F3 Platform E2E integration tests, documentation & `README.md` closure
- **What:** Add real-daemon E2E test covering Background Agents (`background_jobs` + worktree + policy ceiling), MCP Server & ACP Server (stdio + loopback bearer HTTP + redaction + policy mediation), and `wazero` WASM plugin tool execution (digest + timeout + taint); write `docs/user/platform-f3.md`, update `docs/reference/cli.md`, and close Phase F3 in `README.md`.
- **REQ:** REQ-BKG-001, REQ-BKG-002, REQ-BKG-003, REQ-MCPS-001, REQ-MCPS-002, REQ-MCPS-003, REQ-ACPS-001, REQ-ACPS-002, REQ-WSM-001, REQ-WSM-002, REQ-WSM-003
- **Files:** `cmd/umbrald/platform_f3_e2e_test.go`, `docs/user/platform-f3.md`, `docs/reference/cli.md`, `README.md`
- **Depends on:** T-F3-10
- **Done:** `TestEndToEndF3PlatformBackgroundMCPACPWASM_REQ_MCPS_002` and full verification suite pass green.

---

## Traceability matrix

| REQ | Tasks | Verification |
|---|---|---|
| REQ-BKG-001 | T-F3-01, T-F3-02, T-F3-11 | `TestBackgroundWorkerPersistsQueueRecoversRestartAndIsolatesWorktree_REQ_BKG_001` |
| REQ-BKG-002 | T-F3-02, T-F3-03, T-F3-11 | `TestBackgroundRPCsAreUserOnlyAndDriveLifecycle_REQ_BKG_002` |
| REQ-BKG-003 | T-F3-01, T-F3-03, T-F3-11 | `TestBackgroundJobsEnforceWorktreeBudgetAndSandboxPolicyCeiling_REQ_BKG_003` |
| REQ-MCPS-001 | T-F3-04, T-F3-05, T-F3-11 | `TestMCPServerStdioLoopbackAuthRedactionAndPolicyMediation_REQ_MCPS_001` |
| REQ-MCPS-002 | T-F3-04, T-F3-05, T-F3-11 | `TestEndToEndF3PlatformBackgroundMCPACPWASM_REQ_MCPS_002` |
| REQ-MCPS-003 | T-F3-04, T-F3-05, T-F3-11 | `TestUmbMCPServeEnforcesLoopbackAndRedactsDaemonResponses_REQ_MCPS_003` |
| REQ-ACPS-001 | T-F3-06, T-F3-07, T-F3-11 | `TestACPServerStreamsSessionsAndEnforcesPolicyAndTraceMediation_REQ_ACPS_001` |
| REQ-ACPS-002 | T-F3-06, T-F3-07, T-F3-11 | `TestUmbACPServeBridgesSessionAndRefusesModeEscalation_REQ_ACPS_002` |
| REQ-WSM-001 | T-F3-08, T-F3-10, T-F3-11 | `TestWazeroSandboxEnforcesDigestMemoryTimeoutAndWASIConfinement_REQ_WSM_001` |
| REQ-WSM-002 | T-F3-08, T-F3-09, T-F3-10, T-F3-11 | `TestWASMPluginLoadsPinnedModuleAndEnforcesConfinement_REQ_WSM_002` |
| REQ-WSM-003 | T-F3-09, T-F3-10, T-F3-11 | `TestWASMToolsRegisterWithPolicyAndPropagateTaint_REQ_WSM_003` |

---

## Execution log

| Date | Tasks | Status | Summary |
|---|---|---|---|
| 2026-12-05 | T-F3-01…11 | specified | Approved SDD package `2026-12-f3-platform` created: PRD (`specs/prd/umbral-f3.md`), DD-020/021/022 in `specs/technical/umbral-architecture.md`, migration `0016_background_jobs.sql` in `specs/data-model/umbral-schema.md`, and tasks `T-F3-01`…`T-F3-11`. Ready to start Slice F3a (`T-F3-01`). |
| 2026-12-05 | T-F3-01…11 | done | Phase F3 Platform closed: F3a Background Agents (migration `0016_background_jobs.sql`, `internal/background` + SQLite `bgstore` + worktree worker + `userOnly` `background.*` RPCs + `umb bg` CLI + sandbox-gated `full-auto` ceiling), F3b MCP Server & ACP Server (`internal/mcpserver`, `internal/acpserver`, `umb mcp serve`, `umb acp serve`, stdio + loopback Bearer HTTP + redaction + policy mediation), F3c pure-Go `wazero` WASM Plugins (`internal/wasm`, `internal/tools/adapters/wasmtools`, `pluginstore` `[[wasm_tools]]`, `cmd/umbrald` loader, SHA-256 pinning, memory/timeout/WASI confinement & mandatory taint propagation), E2E test (`TestEndToEndF3PlatformBackgroundMCPACPWASM_REQ_MCPS_002`), `docs/user/platform-f3.md`, `docs/reference/cli.md`, and `README.md` updated. |
