# Tasks — `2026-12-semantic-index`

> **Delta:** `changes/2026-12-semantic-index/delta-spec.md` (`DD-040`, `Q-F2-07`)
> **Status:** Approved 2026-12-12 — implementing Phases 1–3

---

## Phase 1 — Storage, Config, Embeddings Gateway & Hexagonal `internal/semindex` Core

### [x] 2026-12-12 T-IDX-01 · Migration `0021_semantic_index.sql`, `idx_` ID prefix & `[index]` config
- **What:** Add forward-only migration `0021_semantic_index.sql` (`index_roots`, `index_chunks`, `index_chunks_fts` + FTS5 triggers), `PrefixIndexRoot = "idx_"` in `internal/store/ids.go`, `[index]` config schema/validation in `internal/config/config.go`, and update `specs/data-model/umbral-schema.md`.
- **REQ:** Art. 3, Art. 6, REQ-IDX-001
- **Files:** `internal/store/migrations/0021_semantic_index.sql`, `internal/store/ids.go`, `internal/config/config.go`, `internal/config/config_test.go`, `specs/data-model/umbral-schema.md`
- **Depends on:** Delta `2026-12-semantic-index` approval
- **Done:** `go test -race ./internal/store/... ./internal/config/...` and `python3 tools/sdd_check.py` pass.

### [x] 2026-12-12 T-IDX-02 · `internal/llmgw` `EmbeddingProvider` & `Router.Embed` (`LocalOnly` default)
- **What:** Add `EmbedRequest`/`EmbedResponse`, optional `ports.EmbeddingProvider`, `Router.Embed` (default `LocalOnly = true`, honors `offline`, circuit breakers, `egress_log`, `usage_log`), and adapters for `ollama` (`/api/embed`), `openaicompat` (`/v1/embeddings`), and `openai` (`/v1/embeddings`).
- **REQ:** REQ-IDX-002
- **Files:** `internal/llmgw/domain/embed.go`, `internal/llmgw/ports/provider.go`, `internal/llmgw/router.go`, `internal/llmgw/adapters/ollama/ollama.go`, `internal/llmgw/adapters/openaicompat/openaicompat.go`, `internal/llmgw/adapters/openai/openai.go`, `internal/llmgw/embed_test.go`
- **Depends on:** T-IDX-01
- **Done:** `TestRouterEmbedLocalOnlyDefaultOfflineAndEgress_REQ_IDX_002` passes under `-race`.

### [x] 2026-12-12 T-IDX-03 · Hexagonal `internal/semindex` (pure-Go AST/structural chunker, safe walker, SQLite store & hybrid RRF search)
- **What:** Register `semindex-*` components in `.go-arch-lint.yml` and implement `internal/semindex/{domain,ports,adapters/{walker,chunker,sqlstore},service.go,integration/service_test.go}` with `.gitignore` + safety filtering, Go `go/ast` + structural chunking, mandatory `security.Redactor` scrubbing, incremental SHA-256 sync, unit `float32` cosine similarity, FTS5 BM25 + RRF (`k=60`), and graceful `lexical_only` degradation.
- **REQ:** REQ-IDX-001, REQ-IDX-003
- **Files:** `.go-arch-lint.yml`, `internal/semindex/**`
- **Depends on:** T-IDX-01, T-IDX-02
- **Done:** `TestSemanticIndexChunkingRedactionAndIncrementalSync_REQ_IDX_001` and `TestSemanticIndexHybridRRFAndLexicalFallback_REQ_IDX_003` pass under `-race`; `go-arch-lint check` green.

---

## Phase 2 — Built-in `semantic_search` Tool, Daemon Wiring, JSON-RPC v1.81 & `umb index` CLI

### [x] 2026-12-12 T-IDX-04 · Built-in `semantic_search` (`ReadOnly`) tool & `cmd/umbrald` wiring
- **What:** Add `SemanticSearch` port in `internal/tools/ports`, implement `semantic_search` in `internal/tools/adapters/builtin/semantic.go` confined to thread workspace/worktree or approved attached roots, and wire `semindex.Service` into `cmd/umbrald/semindex.go` and `cmd/umbrald/main.go`.
- **REQ:** REQ-IDX-004
- **Files:** `internal/tools/ports/tool.go`, `internal/tools/adapters/builtin/{builtin.go,semantic.go,semantic_test.go}`, `cmd/umbrald/{semindex.go,main.go}`
- **Depends on:** T-IDX-03
- **Done:** `TestSemanticSearchToolConfinementAndRedaction_REQ_IDX_004` passes under `-race`.

### [x] 2026-12-12 T-IDX-05 · JSON-RPC API v1.81 §5.63 (`index.*`, `userOnly` guards, `index.updated` & schema)
- **What:** Bump `specs/api/umbral-daemon-api-v1.md` to v1.81 (§5.63 `index.status`, `index.build`, `index.search`, `index.clear`, §6 `index.updated`, §2 `userOnly`), implement `internal/api/semindex.go`, wire notifications and JSON Schema, and verify `agent-terminal` peer refusal.
- **REQ:** REQ-IDX-005
- **Files:** `specs/api/umbral-daemon-api-v1.md`, `internal/api/{semindex.go,notify.go,schema.go,agentpeer_wire_test.go,semindex_wire_test.go}`, `cmd/umbrald/main.go`
- **Depends on:** T-IDX-04
- **Done:** `TestIndexRPCUserOnlyAndEvents_REQ_IDX_005` passes under `-race`; `task schema` green.

### [x] 2026-12-12 T-IDX-06 · `umb index` CLI commands
- **What:** Implement `cmd/umb/index.go` (`umb index status|build|search|clear [--repo PATH] [--top-k N] [--force] [--json]`) with sanitized terminal output (`REQ-SEC-035`) and register in `cmd/umb/main.go`.
- **REQ:** REQ-IDX-006
- **Files:** `cmd/umb/index.go`, `cmd/umb/index_test.go`, `cmd/umb/main.go`
- **Depends on:** T-IDX-05
- **Done:** `TestUmbIndexCLICommands_REQ_IDX_006` passes under `-race`.

---

## Phase 3 — Umbral Code & Umbral Desktop UI, Documentation & Spec Fold

### [x] 2026-12-12 T-IDX-07 · Umbral Code (`/index` overlay, Command Palette & `/context` index readout)
- **What:** Add `IndexClient` port in `internal/tui/ports` & `internal/tui/adapters/daemon/semindex.go`, implement `/index` interactive overlay (status, `b` build, `/` hybrid search, `c` clear), Command Palette entry, and index summary in `/context`.
- **REQ:** REQ-IDX-006
- **Files:** `internal/tui/ports/ports.go`, `internal/tui/adapters/daemon/semindex.go`, `internal/tui/{index_view.go,agent.go,model.go,palette.go,context_view.go,index_view_test.go}`
- **Depends on:** T-IDX-05
- **Done:** `TestUmbralCodeIndexOverlayAndSearch_REQ_IDX_006` passes under `-race`.

### [x] 2026-12-12 T-IDX-08 · Umbral Desktop (`Index` modal/view, Bridge methods & `/context` readout)
- **What:** Add `IndexStatus`, `IndexBuild`, `IndexSearch`, `IndexClear` to `internal/desktop/semindex.go` and `cmd/umbral-desktop/fyneapp/bridge_iface.go`, build Fyne `IndexView` modal wired to Command Palette & `/index` chat command, and display index status in Desktop's `/context` modal.
- **REQ:** REQ-IDX-006
- **Files:** `internal/desktop/semindex.go`, `cmd/umbral-desktop/fyneapp/{bridge_iface.go,index_view.go,app.go,threads.go,context_usage.go,workspace_test.go,index_view_test.go}`
- **Depends on:** T-IDX-05
- **Done:** `TestDesktopIndexViewBuildSearchAndClear_REQ_IDX_006` passes under `-race`; `scripts/desktop_imports.sh` green.

### [x] 2026-12-12 T-IDX-09 · User guide, spec fold (`Q-F2-07` closed), delta archive & full CI verification
- **What:** Write `docs/user/semantic-index.md`, update `docs/index.md`, `docs/reference/{cli,configuration}.md`, and `assets/skills/umbral-core-guide/`, fold `DD-040`, `REQ-IDX-001`…`006`, `Q-F2-07` closure, and `T-IDX-01`…`09` into ratified `specs/`, archive delta under `changes/_archive/2026-12-semantic-index/`, and verify full CI green.
- **REQ:** Art. 1, Art. 2, Art. 9
- **Files:** `docs/user/semantic-index.md`, `docs/index.md`, `docs/reference/{cli,configuration}.md`, `assets/skills/umbral-core-guide/*`, `specs/**`
- **Depends on:** T-IDX-01 … T-IDX-08
- **Done:** Full `task ci` (specs, schema, mermaid, arch, lint, race tests, desktop, packaging) green.

---

## Traceability matrix

| REQ | Tasks | Verification |
|---|---|---|
| REQ-IDX-001 | T-IDX-01, T-IDX-03 | `TestSemanticIndexChunkingRedactionAndIncrementalSync_REQ_IDX_001` |
| REQ-IDX-002 | T-IDX-02 | `TestRouterEmbedLocalOnlyDefaultOfflineAndEgress_REQ_IDX_002` |
| REQ-IDX-003 | T-IDX-03 | `TestSemanticIndexHybridRRFAndLexicalFallback_REQ_IDX_003` |
| REQ-IDX-004 | T-IDX-04 | `TestSemanticSearchToolConfinementAndRedaction_REQ_IDX_004` |
| REQ-IDX-005 | T-IDX-05 | `TestIndexRPCUserOnlyAndEvents_REQ_IDX_005` |
| REQ-IDX-006 | T-IDX-06, T-IDX-07, T-IDX-08 | `TestUmbIndexCLICommands_REQ_IDX_006`, `TestUmbralCodeIndexOverlayAndSearch_REQ_IDX_006`, `TestDesktopIndexViewBuildSearchAndClear_REQ_IDX_006` |
