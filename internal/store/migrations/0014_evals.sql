-- 0014 — local-first offline evaluation datasets, cases, runs, and results (T-EVL-03;
-- REQ-EVL-001, REQ-EVL-002, REQ-EVL-003, REQ-EVL-004; Data Model §2.17,
-- delta `2026-12-loop-harness-evals`).
CREATE TABLE eval_datasets (
  id          TEXT PRIMARY KEY CHECK (id LIKE 'eds\_%' ESCAPE '\'),
  name        TEXT NOT NULL UNIQUE CHECK (length(name) BETWEEN 1 AND 64),
  description TEXT NOT NULL DEFAULT '',
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
);

CREATE TABLE eval_cases (
  id                        TEXT PRIMARY KEY CHECK (id LIKE 'ecs\_%' ESCAPE '\'),
  dataset_id                TEXT NOT NULL REFERENCES eval_datasets(id) ON DELETE CASCADE,
  name                      TEXT NOT NULL,
  source_trace_id           TEXT,
  input_json                TEXT NOT NULL CHECK (json_valid(input_json)),
  reference_trajectory_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(reference_trajectory_json)),
  graders_json              TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(graders_json)),
  tags_json                 TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tags_json)),
  created_at                INTEGER NOT NULL,
  UNIQUE(dataset_id, name)
);
CREATE INDEX idx_eval_cases_dataset ON eval_cases(dataset_id);

CREATE TABLE eval_runs (
  id                   TEXT PRIMARY KEY CHECK (id LIKE 'ern\_%' ESCAPE '\'),
  dataset_id           TEXT NOT NULL REFERENCES eval_datasets(id) ON DELETE CASCADE,
  harness_profile      TEXT NOT NULL DEFAULT 'default',
  model                TEXT NOT NULL,
  judge_model          TEXT,
  git_sha              TEXT NOT NULL DEFAULT '',
  k                    INTEGER NOT NULL DEFAULT 1 CHECK (k >= 1),
  pass_rate            REAL NOT NULL DEFAULT 0,
  pass_at_k            REAL NOT NULL DEFAULT 0,
  pass_pow_k           REAL NOT NULL DEFAULT 0,
  total_cost_micro_usd INTEGER NOT NULL DEFAULT 0,
  started_at           INTEGER NOT NULL,
  ended_at             INTEGER
);
CREATE INDEX idx_eval_runs_dataset_started ON eval_runs(dataset_id, started_at DESC);

CREATE TABLE eval_results (
  id                  TEXT PRIMARY KEY CHECK (id LIKE 'ers\_%' ESCAPE '\'),
  run_id              TEXT NOT NULL REFERENCES eval_runs(id) ON DELETE CASCADE,
  case_id             TEXT NOT NULL REFERENCES eval_cases(id) ON DELETE CASCADE,
  attempt             INTEGER NOT NULL DEFAULT 1 CHECK (attempt >= 1),
  trace_id            TEXT,
  passed              INTEGER NOT NULL CHECK (passed IN (0,1)),
  score               REAL NOT NULL DEFAULT 0,
  grader_results_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(grader_results_json)),
  duration_ms         INTEGER NOT NULL DEFAULT 0,
  cost_micro_usd      INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_eval_results_run ON eval_results(run_id, case_id, attempt);
