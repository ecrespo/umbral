-- migration 0023 (T-RCM-07): persistent downloadable deliverables published by agent threads
-- (DD-043, REQ-AGT-020).
CREATE TABLE thread_artifacts (
  id           TEXT PRIMARY KEY,
  thread_id    TEXT NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
  message_id   TEXT,
  title        TEXT NOT NULL,
  kind         TEXT NOT NULL DEFAULT 'file'
               CHECK (kind IN ('presentation', 'document', 'diagram', 'spreadsheet', 'image', 'audio', 'video', 'file')),
  mime_type    TEXT NOT NULL,
  filename     TEXT NOT NULL,
  storage_path TEXT NOT NULL,
  source_path  TEXT NOT NULL DEFAULT '',
  bytes        INTEGER NOT NULL CHECK (bytes >= 0),
  sha256       TEXT NOT NULL,
  created_at   INTEGER NOT NULL
);

CREATE INDEX idx_thread_artifacts_thread ON thread_artifacts(thread_id, created_at ASC);
