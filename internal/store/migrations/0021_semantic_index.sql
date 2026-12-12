-- Migration 0021: Local-first hybrid semantic code index (DD-040, Q-F2-07, REQ-IDX-001..006).
-- Pure-Go SQLite WAL + FTS5 + unit-normalized float32 vector blobs; forward-only (Art. 6).

CREATE TABLE index_roots (
  id                 TEXT PRIMARY KEY CHECK (id LIKE 'idx\_%' ESCAPE '\'),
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
  kind               TEXT NOT NULL DEFAULT 'text',
  start_line         INTEGER NOT NULL,
  end_line           INTEGER NOT NULL,
  content            TEXT NOT NULL,
  embedding          BLOB,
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
