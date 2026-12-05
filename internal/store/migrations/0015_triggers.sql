-- migration 0015 (T-TRG-01): opt-in local Loop 3 event triggers and audit trail (REQ-TRG-001, REQ-TRG-002).
CREATE TABLE triggers (
  id                 TEXT PRIMARY KEY CHECK (id LIKE 'trg\_%' ESCAPE '\'),
  name               TEXT NOT NULL UNIQUE CHECK (length(name) BETWEEN 1 AND 64),
  kind               TEXT NOT NULL CHECK (kind IN ('block_failed','git_hook','fs_watch','cron')),
  filter_json        TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(filter_json)),
  prompt_template    TEXT NOT NULL,
  workspace_id       TEXT REFERENCES workspaces(id) ON DELETE SET NULL,
  mode               TEXT NOT NULL DEFAULT 'ask' CHECK (mode IN ('ask','normal','auto-edit')),
  max_cost_micro_usd INTEGER NOT NULL DEFAULT 100000 CHECK (max_cost_micro_usd >= 0),
  rate_limit_per_hr  INTEGER NOT NULL DEFAULT 10 CHECK (rate_limit_per_hr BETWEEN 1 AND 120),
  enabled            INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0,1)),
  created_at         INTEGER NOT NULL
);

CREATE TABLE trigger_runs (
  id          TEXT PRIMARY KEY CHECK (id LIKE 'trr\_%' ESCAPE '\'),
  trigger_id  TEXT NOT NULL REFERENCES triggers(id) ON DELETE CASCADE,
  thread_id   TEXT REFERENCES threads(id) ON DELETE SET NULL,
  status      TEXT NOT NULL CHECK (status IN ('launched','rate_limited','skipped_offline','budget_exceeded','error')),
  reason      TEXT NOT NULL DEFAULT '',
  created_at  INTEGER NOT NULL
);
CREATE INDEX idx_trigger_runs_trigger ON trigger_runs(trigger_id, created_at DESC);
