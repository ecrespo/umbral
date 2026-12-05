-- 0013 — durable local trajectory store (T-EVL-01; REQ-TRC-001, REQ-TRC-002, REQ-HRN-006,
-- REQ-HRN-007; Data Model §2.16, delta `2026-12-loop-harness-evals`).
--
-- Forward-only extensions on threads, messages, and usage, plus turns, trace_spans, and
-- trace_annotations so full agent trajectories survive daemon restarts locally in SQLite WAL.
ALTER TABLE threads ADD COLUMN parent_thread_id TEXT REFERENCES threads(id) ON DELETE SET NULL;
ALTER TABLE threads ADD COLUMN plan_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(plan_json));
ALTER TABLE threads ADD COLUMN harness_profile TEXT NOT NULL DEFAULT 'default';

ALTER TABLE messages ADD COLUMN step_index INTEGER NOT NULL DEFAULT 0;
ALTER TABLE messages ADD COLUMN offload_ref TEXT;

ALTER TABLE usage ADD COLUMN cache_read_tokens INTEGER NOT NULL DEFAULT 0;
ALTER TABLE usage ADD COLUMN reasoning_tokens INTEGER NOT NULL DEFAULT 0;
ALTER TABLE usage ADD COLUMN duration_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE usage ADD COLUMN step_index INTEGER NOT NULL DEFAULT 0;
ALTER TABLE usage ADD COLUMN trace_id TEXT;

CREATE TABLE turns (
  id                TEXT PRIMARY KEY CHECK (id LIKE 'trn\_%' ESCAPE '\'),
  thread_id         TEXT NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
  trace_id          TEXT NOT NULL,
  status            TEXT NOT NULL CHECK (status IN ('running','completed','failed','cancelled')),
  stop_reason       TEXT,
  steps             INTEGER NOT NULL DEFAULT 0,
  in_tokens         INTEGER NOT NULL DEFAULT 0,
  out_tokens        INTEGER NOT NULL DEFAULT 0,
  cache_read_tokens INTEGER NOT NULL DEFAULT 0,
  reasoning_tokens  INTEGER NOT NULL DEFAULT 0,
  cost_micro_usd    INTEGER NOT NULL DEFAULT 0,
  harness_profile   TEXT NOT NULL DEFAULT 'default',
  started_at        INTEGER NOT NULL,
  ended_at          INTEGER
);
CREATE INDEX idx_turns_thread_started ON turns(thread_id, started_at DESC);
CREATE INDEX idx_turns_trace          ON turns(trace_id);

CREATE TABLE trace_spans (
  span_id        TEXT PRIMARY KEY,
  trace_id       TEXT NOT NULL,
  parent_span_id TEXT,
  thread_id      TEXT REFERENCES threads(id) ON DELETE CASCADE,
  turn_id        TEXT REFERENCES turns(id) ON DELETE CASCADE,
  kind           TEXT NOT NULL CHECK (kind IN ('turn','step','llm','tool','compact','approval','policy','verify','subagent')),
  name           TEXT NOT NULL,
  step_index     INTEGER NOT NULL DEFAULT 0,
  status         TEXT NOT NULL CHECK (status IN ('ok','error','cancelled')),
  attrs_json     TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(attrs_json)),
  started_at     INTEGER NOT NULL,
  ended_at       INTEGER
);
CREATE INDEX idx_trace_spans_trace ON trace_spans(trace_id, started_at);
CREATE INDEX idx_trace_spans_turn  ON trace_spans(turn_id, started_at);

CREATE TABLE trace_annotations (
  id         TEXT PRIMARY KEY CHECK (id LIKE 'ann\_%' ESCAPE '\'),
  trace_id   TEXT NOT NULL,
  turn_id    TEXT REFERENCES turns(id) ON DELETE CASCADE,
  label      TEXT NOT NULL CHECK (length(label) BETWEEN 1 AND 64),
  score      REAL,
  comment    TEXT NOT NULL DEFAULT '',
  author     TEXT NOT NULL DEFAULT 'user',
  created_at INTEGER NOT NULL
);
CREATE INDEX idx_trace_annotations_trace ON trace_annotations(trace_id, created_at DESC);
