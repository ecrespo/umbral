-- migration 0022 (T-MTB-02): 1:N bindings between agent threads and user terminal panes,
-- plus persistent thread pinning for desktop/TUI thread lists (DD-042, REQ-ORC-006, REQ-ORC-007).
ALTER TABLE threads ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0, 1));

CREATE TABLE thread_panes (
  thread_id  TEXT NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
  pane_id    TEXT NOT NULL REFERENCES panes(id) ON DELETE CASCADE,
  role       TEXT NOT NULL DEFAULT 'attached' CHECK (role IN ('primary', 'attached')),
  created_at INTEGER NOT NULL,
  PRIMARY KEY (thread_id, pane_id)
);

CREATE INDEX idx_thread_panes_pane ON thread_panes(pane_id, thread_id);
