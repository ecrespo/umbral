# Implementation Plan — `2026-12-semantic-index`

> **Delta:** `changes/2026-12-semantic-index/delta-spec.md` (`DD-040`, `Q-F2-07`, `REQ-IDX-001` … `006`)
> **Methodology:** Strict TDD (failing test citing `REQ_IDX_NNN` first, then implementation, then mutation check), one commit per task, one PR per phase into `develop`, green 25/25 CI before starting the next phase.

---

## Phase 1 — Storage, Config, Embeddings Gateway & Hexagonal `internal/semindex` Core (`T-IDX-01` … `T-IDX-03`)

**Branch:** `feat/T-IDX-01-phase1-semindex-core`

1. **`T-IDX-01` (Migration `0021_semantic_index.sql`, `PrefixIndexRoot`, `[index]` config):**
   - Add `internal/store/migrations/0021_semantic_index.sql` (`index_roots`, `index_chunks`, `index_chunks_fts` + triggers), `PrefixIndexRoot = "idx_"` in `internal/store/ids.go`, and update `specs/data-model/umbral-schema.md`.
   - Add `[index]` config struct and strict validation bounds in `internal/config/config.go` (`enabled`, `allow_remote_embeddings`, `max_file_bytes`, `max_chunks_per_root`, `chunk_lines`, `chunk_overlap_lines`).
   - Verify with `go test -race ./internal/store/... ./internal/config/...` and `python3 tools/sdd_check.py`.

2. **`T-IDX-02` (`llmgw` `EmbeddingProvider` & `Router.Embed` with `LocalOnly` default):**
   - Add `EmbedRequest` / `EmbedResponse` in `internal/llmgw/domain`, optional `EmbeddingProvider` in `internal/llmgw/ports`, `Router.Embed` in `internal/llmgw/router.go` (default `LocalOnly`, honors `offline`, circuit breaker, `egress_log`, `usage_log`).
   - Implement `Embed` on `internal/llmgw/adapters/ollama` (`/api/embed`), `internal/llmgw/adapters/openaicompat` (`/v1/embeddings`), and `internal/llmgw/adapters/openai` (`/v1/embeddings`).
   - Tests: `TestRouterEmbedLocalOnlyDefaultOfflineAndEgress_REQ_IDX_002`.

3. **`T-IDX-03` (Hexagonal `internal/semindex` — Pure-Go AST/Structural Chunker, Safe Walker, SQLite Store & Hybrid RRF Engine):**
   - Register `semindex-*` components in `.go-arch-lint.yml`.
   - Implement `internal/semindex/domain` (chunk types, unit-vector encode/decode `float32` LE, cosine similarity, RRF `k=60`), `ports`, `adapters/walker` (`.gitignore` + binary/symlink/size/protected-dir/secret-file exclusion), `adapters/chunker` (Go `go/ast` + Python/JS/TS/Rust/Markdown/TOML/windowed chunkers), `adapters/sqlstore` (incremental SHA-256 upsert/prune + FTS5 BM25 + vector scan), and `service.go` (mandatory `security.Redactor` scrubbing + graceful `lexical_only` fallback).
   - Tests: `TestSemanticIndexChunkingRedactionAndIncrementalSync_REQ_IDX_001`, `TestSemanticIndexHybridRRFAndLexicalFallback_REQ_IDX_003`.

---

## Phase 2 — Built-in `semantic_search` Tool, Daemon Wiring, JSON-RPC v1.81 & `umb index` CLI (`T-IDX-04` … `T-IDX-06`)

**Branch:** `feat/T-IDX-04-phase2-tool-api-cli`

4. **`T-IDX-04` (Built-in `semantic_search` `ReadOnly` Tool + Daemon Wiring):**
   - Add `SemanticSearch` port in `internal/tools/ports`, implement `semantic_search` tool in `internal/tools/adapters/builtin/semantic.go` (`ReadOnly` risk, strictly confined to workspace/worktree or approved attached folders, compact redacted `path:start-end` output).
   - Wire `internal/semindex` into `cmd/umbrald/semindex.go` and `cmd/umbrald/main.go`; include `semantic_search` in default `explorer`, `coder`, `reviewer`, and `orchestrator` tool lists where appropriate.
   - Tests: `TestSemanticSearchToolConfinementAndRedaction_REQ_IDX_004`.

5. **`T-IDX-05` (JSON-RPC API v1.81 §5.63 `index.*` + `userOnly` Guards + Schema Check):**
   - Update `specs/api/umbral-daemon-api-v1.md` to v1.81 (§5.63 `index.status`, `index.build`, `index.search`, `index.clear`, §6 `index.updated`, §2 `userOnly`).
   - Implement `internal/api/semindex.go`, register in `internal/api/schema.go` and `notify.go`, add `index.build`/`index.clear` to `agentpeer_wire_test.go` `userOnly` table, and write `internal/api/semindex_wire_test.go`.
   - Verify `task schema` and `TestIndexRPCUserOnlyAndEvents_REQ_IDX_005`.

6. **`T-IDX-06` (`umb index` CLI):**
   - Implement `cmd/umb/index.go` (`umb index status|build|search|clear [--repo PATH] [--top-k N] [--force] [--json]`) with sanitized terminal output (`REQ-SEC-035`) and register in `cmd/umb/main.go`.
   - Tests: `TestUmbIndexCLICommands_REQ_IDX_006`.

---

## Phase 3 — Umbral Code & Umbral Desktop Integration, Docs & Spec Fold (`T-IDX-07` … `T-IDX-09`)

**Branch:** `feat/T-IDX-07-phase3-ui-docs-fold`

7. **`T-IDX-07` (Umbral Code `/index` Overlay, Command Palette & `/context` Indicator):**
   - Add `IndexClient` port in `internal/tui/ports` & `internal/tui/adapters/daemon/semindex.go`.
   - Implement `/index` overlay (`internal/tui/index_view.go`: root status, `b` build/rebuild, `/` live hybrid search, `c` clear, `Esc` close), Command Palette item, and index status line in `/context`.
   - Tests: `TestUmbralCodeIndexOverlayAndSearch_REQ_IDX_006`.

8. **`T-IDX-08` (Umbral Desktop `Index` Modal/View, Bridge Methods & `/context` Indicator):**
   - Add typed `IndexStatus`, `IndexBuild`, `IndexSearch`, `IndexClear` methods in `internal/desktop/semindex.go` and `cmd/umbral-desktop/fyneapp/bridge_iface.go`.
   - Implement `IndexModal` / view (`cmd/umbral-desktop/fyneapp/index_view.go`) wired to Command Palette (`/index`), chat `/index` slash command, and `/context` modal status readout.
   - Tests: `TestDesktopIndexViewBuildSearchAndClear_REQ_IDX_006`.

9. **`T-IDX-09` (User Documentation, Spec Fold, Delta Archive & Full Verification):**
   - Add `docs/user/semantic-index.md`, update `docs/index.md`, `docs/reference/{cli,configuration}.md`, and `assets/skills/umbral-core-guide/`.
   - Fold `DD-040`, `REQ-IDX-001`…`006`, `Q-F2-07` closure, and `T-IDX-01`…`09` into ratified `specs/`, archive `changes/2026-12-semantic-index/` → `changes/_archive/2026-12-semantic-index/`.
   - Run full local gates (`sdd_check`, `mermaid_check`, `api_schema_check`, `go-arch-lint`, `desktop_imports`, `golangci-lint`, `-race`) and verify 25/25 CI green.
