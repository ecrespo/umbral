# Local Hybrid Semantic Code Index

Umbral includes a **100% pure-Go, local-first hybrid semantic code index** (`DD-040`, `REQ-IDX-001`…`006`) embedded directly inside `umbrald` with zero external vector databases and zero new CGo dependencies.

## How It Works

1. **Safe Workspace Walk:** Scans regular UTF-8 files under a repository root while honoring `.gitignore` rules, skipping `.git/`, `node_modules/`, `vendor/`, binaries, oversized files, secret filenames (`.env*`, `*.pem`, `*.key`, `id_rsa*`), daemon-protected directories, and symlinks escaping the root.
2. **AST & Structural Chunking:** Uses Go's stdlib `go/ast` for `.go` files (splitting by `func`, `method`, and `type` declarations with exact line ranges) and structural boundary + overlapping sliding-window chunking for Python, JavaScript/TypeScript, Rust, Markdown, TOML, YAML, and generic text.
3. **Mandatory Secret Redaction (Art. 4):** Every chunk passes through `security.Redactor` **before** SQLite persistence and **before** reaching any embedding provider.
4. **Incremental SHA-256 Sync:** Unchanged files are skipped on subsequent builds; modified files are re-chunked/re-embedded; deleted or newly ignored files are pruned cleanly.
5. **Hybrid Retrieval (BM25 + Cosine RRF):** Stored in Umbral's SQLite WAL database (`index_roots`, `index_chunks`, `index_chunks_fts` with FTS5 BM25 + unit-normalized `float32` vector BLOBs). Queries fuse FTS5 BM25 and vector cosine similarity using Reciprocal Rank Fusion (`k = 60`).
6. **Local-First Embeddings & Graceful Degradation:** Embeddings route through `[classes] embed` in `models.toml` with **`LocalOnly = true` by default** (Ollama `/api/embed`, llama.cpp/LM Studio `/v1/embeddings`). If no local embedding model is available or Ollama is stopped, indexing and search automatically degrade to **`lexical_only`** mode without error.

---

## Configuration

### 1. Local Embeddings in `models.toml` (Recommended)

Pull a fast local embedding model in Ollama (for example `nomic-embed-text` or `mxbai-embed-large`) and add an `embed` class to `$XDG_CONFIG_HOME/umbral/models.toml`:

```toml
[classes]
embed = ["ollama/nomic-embed-text"]
```

You can also point `[classes] embed` at a local OpenAI-compatible server (`llama.cpp` / LM Studio `/v1/embeddings`).

### 2. Tuning `[index]` in `config.toml`

```toml
[index]
enabled = true
allow_remote_embeddings = false  # Art. 4 default: local providers only
max_file_bytes = 1048576         # 1 MiB
max_chunks_per_root = 50000
chunk_lines = 80
chunk_overlap_lines = 12
```

Set `allow_remote_embeddings = true` **only** if you explicitly want redacted code chunks sent to a remote embedding provider (such as `openai/text-embedding-3-small`) when online (`egress_log` records every remote call).

---

## Using the Index

### CLI (`umb index`)

```bash
# Build or incrementally update the index for the current repository
umb index build

# Force a full re-chunk and re-embed
umb index build --repo /path/to/repo --force

# Inspect all indexed repositories (or one specific root)
umb index status
umb index status --repo /path/to/repo --json

# Run a hybrid conceptual + lexical search
umb index search "where is hook SHA-256 trust pinning enforced" --top-k 8

# Filter by relative path prefix or chunk kind (func|method|type|section|block|text)
umb index search "policy decision" --path-prefix internal/security --kind func

# Clear all persisted chunks and vectors for a repository
umb index clear --repo /path/to/repo
```

### Umbral Code (`umbral-code`)

- Run `/index` in the composer (or open Command Palette `Alt+K` → `/index`) to open the interactive **Local Semantic Code Index** overlay:
  - `[b]` Incremental build · `[B]` Full rebuild · `[/]` Interactive hybrid search · `[c]` Clear · `[r]` Refresh · `[Esc]` Close.
- Open `/context` (`Alt+C`) to see the active workspace's semantic index state (`mode`, file count, chunk count) alongside your token usage breakdown.

### Umbral Desktop (`umbral-desktop`)

- Run `/index` in chat or open Command Palette (`Ctrl+K` / `Cmd+K`) → **Local Semantic Code Index** to open the **Index** modal with root selector, **Build / Rebuild / Clear / Refresh** controls, and live ranked search hits.
- Desktop's `/context` modal displays the active Semantic Index status footer when indexed roots exist.

### Built-in Agent Tool (`semantic_search`)

Agents automatically have access to the read-only `semantic_search` tool (`RiskReadOnly`), strictly confined to the thread's workspace, worktree, or explicitly attached context roots. It returns compact redacted `path:start-end (symbol, kind)` snippets without dumping entire files into the context window.

---

## Security & Trust Boundaries

- **Local-only by default (Art. 4):** `allow_remote_embeddings = false` prevents source chunks from leaving the machine unless you opt in.
- **`userOnly` RPC guards (REQ-IDX-005):** `index.build` and `index.clear` are refused (`PERMISSION_DENIED`) to processes running inside an agent's terminal (`SO_PEERCRED` / `LOCAL_PEERPID`), while `index.status` and `index.search` remain readable.
- **Confinement (REQ-IDX-004):** `semantic_search` rejects `..` traversal, symlink escapes, and paths outside the thread's allowed workspace/attached roots.
