-- migration 0018 (T-REC-01, REQ-REC-001, DD-031)
-- Durable metadata for terminal (asciicast v2 .cast), agent (.agent.jsonl),
-- and combined synchronized session recordings.
CREATE TABLE recordings (
  id              TEXT PRIMARY KEY CHECK (id LIKE 'rec\_%' ESCAPE '\'),
  kind            TEXT NOT NULL CHECK (kind IN ('terminal','agent','combined')),
  session_id      TEXT NOT NULL DEFAULT '',
  thread_id       TEXT NOT NULL DEFAULT '',
  workspace_id    TEXT NOT NULL DEFAULT '',
  title           TEXT NOT NULL DEFAULT '',
  state           TEXT NOT NULL CHECK (state IN ('recording','paused','stopped')),
  cast_path       TEXT NOT NULL DEFAULT '',
  agent_path      TEXT NOT NULL DEFAULT '',
  cols            INTEGER NOT NULL DEFAULT 80 CHECK (cols > 0),
  rows            INTEGER NOT NULL DEFAULT 24 CHECK (rows > 0),
  capture_input   INTEGER NOT NULL DEFAULT 0 CHECK (capture_input IN (0, 1)),
  started_at      INTEGER NOT NULL,
  ended_at        INTEGER,
  duration_ms     INTEGER NOT NULL DEFAULT 0 CHECK (duration_ms >= 0),
  bytes_written   INTEGER NOT NULL DEFAULT 0 CHECK (bytes_written >= 0),
  event_count     INTEGER NOT NULL DEFAULT 0 CHECK (event_count >= 0),
  redaction_count INTEGER NOT NULL DEFAULT 0 CHECK (redaction_count >= 0)
);
CREATE INDEX idx_recordings_started_at ON recordings(started_at DESC);
