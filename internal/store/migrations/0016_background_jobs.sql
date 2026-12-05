-- migration 0016 (T-F3-01): persistent queue of worktree-isolated background agent jobs (REQ-BKG-001..003).
CREATE TABLE background_jobs (
  id                 TEXT PRIMARY KEY CHECK (id LIKE 'bgj\_%' ESCAPE '\'),
  title              TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
  prompt             TEXT NOT NULL,
  cwd                TEXT NOT NULL,
  workspace_id       TEXT REFERENCES workspaces(id) ON DELETE SET NULL,
  thread_id          TEXT REFERENCES threads(id) ON DELETE SET NULL,
  worktree_id        TEXT REFERENCES worktrees(id) ON DELETE SET NULL,
  mode               TEXT NOT NULL DEFAULT 'auto-edit' CHECK (mode IN ('ask','normal','auto-edit','full-auto')),
  status             TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','paused','completed','failed','cancelled')),
  max_steps          INTEGER NOT NULL DEFAULT 30 CHECK (max_steps BETWEEN 1 AND 200),
  budget_tokens      INTEGER NOT NULL DEFAULT 200000 CHECK (budget_tokens > 0),
  max_cost_micro_usd INTEGER NOT NULL DEFAULT 500000 CHECK (max_cost_micro_usd >= 0),
  timeout_s          INTEGER NOT NULL DEFAULT 600 CHECK (timeout_s BETWEEN 10 AND 86400),
  error              TEXT NOT NULL DEFAULT '',
  created_at         INTEGER NOT NULL,
  started_at         INTEGER,
  ended_at           INTEGER,
  updated_at         INTEGER NOT NULL
);
CREATE INDEX idx_background_jobs_status ON background_jobs(status, created_at ASC);
