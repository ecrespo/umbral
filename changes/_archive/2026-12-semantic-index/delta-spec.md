# Delta Spec `2026-12-semantic-index`

> **Status:** `APPROVED` (Tech Lead approved 2026-12-12; implementing Phases 1–3)
> **Date:** 2026-12-12
> **Design Decision:** `DD-040` (Pure-Go Local-First Hybrid Semantic Code Index — AST/Structural Chunking + SQLite FTS5 BM25 + Local Embeddings RRF)
> **Closes Open Question:** `Q-F2-07` (`specs/prd/umbral-f2.md` §10)
> **Target API Version:** `v1.81` (strictly additive within `protocol_version = 1`)
> **Target Migration:** `0021_semantic_index.sql` (forward-only, Art. 6)
> **Scope:** `umbrald`, `umb`, **Umbral Code** (`umbral-code`), **Umbral Desktop** (`umbral-desktop`)

---

## 1. Motivation & Baseline Audit

`specs/prd/umbral-f2.md` (§10 `Q-F2-07`) deferred a semantic code index from F2 to F3. Today, agents exploring large repositories rely solely on exact regex/substring `grep_search`, `list_dir`, and `read_file`, which requires multiple tool-call round trips and inflates the active context window when looking for code by **concept or intent** (e.g., *"where are hook SHA-256 trust digests validated?"* or *"how does SSH port forwarding enforce loopback?"*).

Umbral already has the critical building blocks in place:
- `[classes] embed` is already defined in `internal/config/models.schema.json` and `internal/llmgw/router.go` (e.g., `ollama/nomic-embed-text`).
- `modernc.org/sqlite` (pure-Go SQLite WAL + FTS5) is already embedded in `internal/store`.
- `security.Redactor` (`internal/security/domain`) and protected-path guards (`REQ-SEC-025`, `REQ-SEC-027`) already enforce Art. 4 and Art. 5 floors.

**Key architectural constraint:** Umbral builds and ships 22 attested packages across 6 native OS×Arch runners (Linux/macOS/Windows on `amd64` & `arm64`). Introducing CGo dependencies such as C `tree-sitter` grammars or `sqlite-vec` shared libraries would break pure-Go portability and complicate cross-compilation. Therefore, `DD-040` implements the entire semantic index **100% in pure Go** with zero new CGo dependencies.

---

## 2. Architectural Decision (`DD-040`)

### DD-040 · Pure-Go Local-First Hybrid Semantic Code Index
- **Decision:** Add hexagonal module `internal/semindex/{domain,ports,adapters/{chunker,sqlstore,walker}}` + `internal/semindex/service.go` (registered in `.go-arch-lint.yml`, Art. 3) backed by forward-only migration `0021_semantic_index.sql` (`index_roots`, `index_chunks`, `index_chunks_fts`; prefix `idx_`).
  1. **Pure-Go Structural Chunking (`adapters/chunker`):**
     - Native `go/parser` + `go/ast` for `.go` files (functions, methods, types, interfaces, package doc comments with exact `start_line`..`end_line` and qualified symbol names).
     - Structural symbol/heading chunkers for Python, JS/TS, Rust, C/C++, Java, Shell, Markdown (`#`/`##`/`###`), TOML/YAML/JSON, and line-windowed overlapping chunks for remaining UTF-8 text files.
     - Safe file walker (`adapters/walker`) honoring `.gitignore` rules and unconditionally skipping `.git/*`, symlinks escaping the root, binary files (NUL byte detection), files `> 1 MiB`, `.env*` / private key patterns, and Umbral protected directories (`REQ-SEC-025`).
  2. **Incremental Indexing & Redaction:**
     - Computes per-file `content_sha256`; re-chunks and re-embeds **only** added or modified files, and prunes chunks for deleted files.
     - Every chunk passes through `security.Redactor` **before** SQLite storage and **before** any embedding API call (Art. 4).
  3. **Local-First Embeddings + Hybrid FTS5/Cosine RRF Search:**
     - Extend `internal/llmgw` with an optional `ports.EmbeddingProvider` (`Embed(ctx, EmbedRequest) (EmbedResponse, error)`) implemented for `ollama` (`/api/embed`), `openaicompat` (`/v1/embeddings` covering `llama.cpp` and LM Studio), and `openai` (`/v1/embeddings`), exposed via `Router.Embed(ctx, req)`.
     - By default (`[index] allow_remote_embeddings = false`), `semindex` sets `LocalOnly = true` (Art. 4 — zero cloud egress). If no local `[classes] embed` model is configured or reachable, indexing and search **degrade gracefully** to pure FTS5 BM25 lexical ranking (`mode = "lexical_only"`) with zero errors.
     - When vectors are present (`float32` little-endian `BLOB` normalized to unit length), `Search` retrieves top-K candidates from SQLite FTS5 BM25 and exact cosine similarity over the root's chunks, fusing both ranked lists via **Reciprocal Rank Fusion (RRF, `k = 60`)** (`mode = "hybrid"`).
  4. **Agent Tool, RPC, CLI, Code & Desktop Surfaces:**
     - Add built-in `ReadOnly` agent tool `semantic_search` (`query`, `path?`, `top_k?`, `kind?`) so orchestrators and subagents (`explorer`, `coder`, `reviewer`) retrieve targeted code snippets without blowing up context budgets.
     - Add JSON-RPC v1.81 §5.63 `index.*` methods (`index.status`, `index.search`, plus `userOnly` `index.build` and `index.clear`), notification `index.updated`, `umb index status|build|search|clear`, `/index` + Command Palette in **Umbral Code** and **Umbral Desktop**, and index status readout in `/context`.
- **Rationale:** Delivers fast, private, zero-CGo semantic + lexical retrieval on any OS/architecture, reuses Umbral's existing `[classes] embed` gateway and SQLite WAL store, and preserves strict Art. 4 privacy and Art. 5 read-only tool safety.
- **Consequence:** Adds `semindex-*` rules to `.go-arch-lint.yml`, `[index]` section to `config.toml`, migration `0021_semantic_index.sql`, and API v1.81 §5.63.

### Architecture & Hybrid Retrieval Flow

```mermaid
flowchart LR
  subgraph Clients["Clients & Agents"]
    AGT["Agent / Subagent (semantic_search tool)"]
    CLI["umb index status|build|search|clear"]
    TUI["Umbral Code (/index, /context)"]
    DSK["Umbral Desktop (Index modal, /context)"]
  end

  subgraph Daemon["umbrald (API v1.81)"]
    API["internal/api (index.* + userOnly guards)"]
    IDX["internal/semindex (Service)"]
    WLK["adapters/walker (.gitignore + safety filter)"]
    CHK["adapters/chunker (Go AST + structural)"]
    RED["security.Redactor (Art. 4)"]
    SQL[("SQLite WAL: index_roots, index_chunks, index_chunks_fts")]
    GW["internal/llmgw (Router.Embed · LocalOnly default)"]
  end

  AGT --> IDX
  CLI --> API
  TUI --> API
  DSK --> API
  API --> IDX
  IDX --> WLK
  WLK --> CHK
  CHK --> RED
  RED --> GW
  RED --> SQL
  GW --> SQL
```

```mermaid
sequenceDiagram
  participant Caller as Agent / CLI / UI
  participant S as semindex.Service
  participant GW as llmgw.Router.Embed
  participant DB as SQLite (FTS5 + Vectors)

  Caller->>S: Search(root, query, topK=8)
  par Lexical Branch
    S->>DB: FTS5 BM25 match(query, limit=40)
    DB-->>S: Lexical ranked chunk IDs
  and Vector Branch (if embeddings available)
    S->>GW: Embed(query, LocalOnly=!allowRemote)
    GW-->>S: unit float32 query vector
    S->>DB: Scan root chunk vectors -> cosine top 40
    DB-->>S: Vector ranked chunk IDs
  end
  S->>S: Reciprocal Rank Fusion (k=60) + deduplicate
  S-->>Caller: SearchResult(mode="hybrid"|"lexical_only", hits[path, symbol, lines, score, snippet])
```

---

## 3. EARS Requirements (`IDX`)

- **REQ-IDX-001** · MUST · event — WHEN `index.build` (or `umb index build`) indexes a workspace or repository root, THE SYSTEM SHALL walk files respecting `.gitignore`, SHALL skip `.git/*`, escaping symlinks, binary files, files exceeding `[index] max_file_bytes` (default `1 MiB`), protected directories (`REQ-SEC-025`), and `.env`/private-key files, SHALL split source files using pure-Go structural chunking (native `go/ast` for `.go` plus symbol/heading/windowed chunkers for other languages), SHALL scrub every chunk through `security.Redactor` before persistence or embedding, and SHALL update SQLite incrementally by per-file `content_sha256` (migration `0021_semantic_index.sql`, prefix `idx_`).
- **REQ-IDX-002** · MUST · event — WHEN `internal/llmgw` executes `Router.Embed` for `[classes] embed` (supporting Ollama `/api/embed` and OpenAI-compatible `/v1/embeddings` including `llama.cpp` and LM Studio), THE SYSTEM SHALL default to `LocalOnly = true` (refusing remote providers unless `[index] allow_remote_embeddings = true` is explicitly configured in `config.toml`), SHALL honor `[router] offline` and record every remote embedding call in `egress_log` and `usage_log` (Art. 4), and SHALL degrade gracefully to `lexical_only` (FTS5 BM25) when no embedding model is available rather than failing index builds or queries.
- **REQ-IDX-003** · MUST · event — WHEN `index.search` or the `semantic_search` tool queries an indexed root, THE SYSTEM SHALL execute SQLite FTS5 BM25 search and, when embeddings exist for that root and query, exact unit-normalized cosine similarity search, SHALL combine results using Reciprocal Rank Fusion (RRF, `k = 60`), and SHALL return bounded, redacted hits (`path`, `symbol`, `kind`, `start_line`, `end_line`, `score`, `snippet`, `mode: "hybrid" | "lexical_only"`) within `[index] max_results` (default `10`, max `50`).
- **REQ-IDX-004** · MUST · event — WHEN an agent or subagent invokes the built-in `semantic_search` tool (`ReadOnly` risk, `internal/tools/adapters/builtin`), THE SYSTEM SHALL confine search strictly to the thread's workspace/worktree root (or explicitly approved attached `workspace_context` folders), SHALL return redacted compact snippets with exact `path:start_line-end_line` citations, and SHALL never trigger an unrequested remote network call or mutate index state.
- **REQ-IDX-005** · MUST · event — WHEN a client calls `index.status`, `index.build`, `index.search`, or `index.clear` (API v1.81 §5.63), THE SYSTEM SHALL mark mutating methods (`index.build`, `index.clear`) as `userOnly` (`PERMISSION_DENIED` to `agent-terminal` peers), SHALL validate root paths (clean absolute path, rejecting path traversal and protected dirs), SHALL enforce `[index] max_chunks_per_root` (default `50000`) and bounded worker concurrency so daemon idle memory stays within NFR budgets, and SHALL emit `index.updated` notifications upon state transitions (`indexing`, `ready`, `error`, `cleared`).
- **REQ-IDX-006** · MUST · event — WHEN the user operates the semantic index via `umb index status|build|search|clear [--json]`, **Umbral Code** (`/index`, Command Palette, `/context`), or **Umbral Desktop** (Command Palette `/index`, Index drawer/dialog, `/context`), THE SYSTEM SHALL display root index state (`ready`/`indexing`/`empty`), mode (`hybrid` vs `lexical_only`), chunk/file counts, embedding model, interactive search results, and 1-click rebuild/clear actions with sanitized output (`REQ-SEC-035`).

---

## 4. Data Model Additions (`0021_semantic_index.sql`)

Forward-only SQLite migration `0021_semantic_index.sql` (strictly additive, Art. 6):

```sql
CREATE TABLE index_roots (
    id                 TEXT PRIMARY KEY,          -- idx_<ULID>
    root_path          TEXT NOT NULL UNIQUE,
    state              TEXT NOT NULL CHECK (state IN ('idle','indexing','ready','error')),
    mode               TEXT NOT NULL DEFAULT 'lexical_only' CHECK (mode IN ('lexical_only','hybrid')),
    embed_model        TEXT NOT NULL DEFAULT '',
    embed_dims         INTEGER NOT NULL DEFAULT 0,
    file_count         INTEGER NOT NULL DEFAULT 0,
    chunk_count        INTEGER NOT NULL DEFAULT 0,
    last_error         TEXT NOT NULL DEFAULT '',
    last_indexed_at    INTEGER NOT NULL DEFAULT 0,
    created_at         INTEGER NOT NULL,
    updated_at         INTEGER NOT NULL
);

CREATE TABLE index_chunks (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    root_id            TEXT NOT NULL REFERENCES index_roots(id) ON DELETE CASCADE,
    rel_path           TEXT NOT NULL,
    file_sha256        TEXT NOT NULL,
    chunk_index        INTEGER NOT NULL,
    symbol             TEXT NOT NULL DEFAULT '',
    kind               TEXT NOT NULL DEFAULT 'text',  -- func|method|type|section|block|text
    start_line         INTEGER NOT NULL,
    end_line           INTEGER NOT NULL,
    content            TEXT NOT NULL,                 -- already scrubbed by security.Redactor
    embedding          BLOB,                          -- unit-normalized float32 LE (NULL in lexical_only)
    updated_at         INTEGER NOT NULL,
    UNIQUE(root_id, rel_path, chunk_index)
);

CREATE INDEX idx_chunks_root_path ON index_chunks(root_id, rel_path);
CREATE INDEX idx_chunks_root_sha  ON index_chunks(root_id, file_sha256);

CREATE VIRTUAL TABLE index_chunks_fts USING fts5(
    rel_path,
    symbol,
    content,
    content='index_chunks',
    content_rowid='id',
    tokenize='porter unicode61'
);

CREATE TRIGGER index_chunks_ai AFTER INSERT ON index_chunks BEGIN
    INSERT INTO index_chunks_fts(rowid, rel_path, symbol, content)
    VALUES (new.id, new.rel_path, new.symbol, new.content);
END;

CREATE TRIGGER index_chunks_ad AFTER DELETE ON index_chunks BEGIN
    INSERT INTO index_chunks_fts(index_chunks_fts, rowid, rel_path, symbol, content)
    VALUES ('delete', old.id, old.rel_path, old.symbol, old.content);
END;

CREATE TRIGGER index_chunks_au AFTER UPDATE ON index_chunks BEGIN
    INSERT INTO index_chunks_fts(index_chunks_fts, rowid, rel_path, symbol, content)
    VALUES ('delete', old.id, old.rel_path, old.symbol, old.content);
    INSERT INTO index_chunks_fts(rowid, rel_path, symbol, content)
    VALUES (new.id, new.rel_path, new.symbol, new.content);
END;
```

---

## 5. Configuration (`config.toml` `[index]`) & JSON-RPC API v1.81 (§5.63)

### `[index]` in `config.toml`

| Key | Type | Default | Bounds / Meaning |
|---|---|---|---|
| `enabled` | bool | `true` | Enable the local semantic index service. |
| `allow_remote_embeddings` | bool | `false` | Opt-in to allow non-loopback providers in `[classes] embed` (default `false` enforces `LocalOnly`, Art. 4). |
| `max_file_bytes` | int | `1048576` (1 MiB) | `4096` – `10485760` (10 MiB). Larger files are skipped. |
| `max_chunks_per_root` | int | `50000` | `100` – `500000` hard cap per indexed root. |
| `chunk_lines` | int | `80` | `20` – `400` target lines for windowed chunks. |
| `chunk_overlap_lines` | int | `12` | `0` – `100` overlap lines between adjacent windowed chunks. |

### JSON-RPC v1.81 §5.63 `index.*`

- `index.status` (`cli`/`tui`/`desktop`): `{root_path?}` → `{roots: [IndexRootStatus]}`
- `index.build` (`userOnly`, `cli`/`tui`/`desktop`): `{root_path, force?}` → `{root: IndexRootStatus, files_added, files_updated, files_removed, chunks_indexed, duration_ms}`
- `index.search` (`cli`/`tui`/`desktop`): `{root_path, query, top_k?, path_prefix?, kind?}` → `{mode: "hybrid"|"lexical_only", embed_model, hits: [SearchHit]}`
- `index.clear` (`userOnly`, `cli`/`tui`/`desktop`): `{root_path}` → `{cleared: bool}`
- Notification (§6): `index.updated` `{root_id, root_path, state, mode, file_count, chunk_count}`

---

## 6. Spec Files to Update Upon Approval & Closure

1. `specs/prd/umbral-f2.md`: Add §6.24 (`REQ-IDX-001` … `006`) and close `Q-F2-07` in §10.
2. `specs/technical/umbral-architecture.md`: Add `DD-040` and §5.2 dependency boundary row for `semindex`.
3. `specs/api/umbral-daemon-api-v1.md`: Bump to `v1.81`, add §5.63 `index.*`, `index.updated` notification, and §2 `userOnly` rows.
4. `specs/data-model/umbral-schema.md`: Add migration `0021_semantic_index.sql` DDL.
5. `specs/tasks/umbral-hardening-tasks.md`: Fold `T-IDX-01` … `T-IDX-09` and traceability matrix rows on closure.
6. `.go-arch-lint.yml`: Register `semindex-domain`, `semindex-ports`, `semindex-adapters`, `semindex-service`.
