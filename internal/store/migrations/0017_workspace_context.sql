-- migration 0017 (T-MW-01): persistent multi-root workspace context items (folders, files, images)
-- with explicit per-folder 1-by-1 write_approved authorization (REQ-WS-009, REQ-WS-010, REQ-WS-011).
CREATE TABLE workspace_context (
  id             TEXT PRIMARY KEY CHECK (id LIKE 'wctx\_%' ESCAPE '\'),
  workspace_id   TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  kind           TEXT NOT NULL CHECK (kind IN ('folder', 'file', 'image')),
  path           TEXT NOT NULL,
  label          TEXT NOT NULL DEFAULT '',
  mime_type      TEXT NOT NULL DEFAULT '',
  bytes          INTEGER NOT NULL DEFAULT 0 CHECK (bytes >= 0),
  write_approved INTEGER NOT NULL DEFAULT 0 CHECK (write_approved IN (0, 1)),
  created_at     INTEGER NOT NULL,
  UNIQUE(workspace_id, kind, path)
);
CREATE INDEX idx_workspace_context_ws ON workspace_context(workspace_id, created_at ASC);
