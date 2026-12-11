-- migration 0020: Declarative multi-agent profiles, lifecycle hooks, SHA-256 hook trust
-- pinning, and thread agent_profile/isolation metadata (DD-038, DD-039,
-- delta 2026-12-multi-agent-hooks-worktrees).

CREATE TABLE agent_profiles (
  id                TEXT PRIMARY KEY CHECK (id LIKE 'agp\_%' ESCAPE '\'),
  name              TEXT NOT NULL,
  scope             TEXT NOT NULL CHECK (scope IN ('builtin','user','project')),
  workspace_id      TEXT NOT NULL DEFAULT '',
  repo_root         TEXT NOT NULL DEFAULT '',
  file_path         TEXT NOT NULL DEFAULT '',
  mode              TEXT NOT NULL CHECK (mode IN ('primary','subagent','orchestrator','all')),
  runtime           TEXT NOT NULL DEFAULT 'native' CHECK (runtime IN ('native','acp')),
  acp_agent         TEXT NOT NULL DEFAULT '',
  description       TEXT NOT NULL,
  model             TEXT NOT NULL DEFAULT '',
  model_class       TEXT NOT NULL DEFAULT '',
  fallback_json     TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(fallback_json)),
  local_only        INTEGER NOT NULL DEFAULT 0 CHECK (local_only IN (0,1)),
  reasoning_effort  TEXT NOT NULL DEFAULT '',
  permission_mode   TEXT NOT NULL DEFAULT '',
  isolation         TEXT NOT NULL DEFAULT 'inherit' CHECK (isolation IN ('inherit','worktree')),
  tools_json        TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tools_json)),
  disallowed_json   TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(disallowed_json)),
  skills_json       TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(skills_json)),
  mcp_servers_json  TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(mcp_servers_json)),
  hooks_json        TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(hooks_json)),
  max_steps         INTEGER NOT NULL DEFAULT 0,
  budget_tokens     INTEGER NOT NULL DEFAULT 0,
  system_prompt     TEXT NOT NULL DEFAULT '',
  sha256            TEXT NOT NULL,
  enabled           INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
  created_at        INTEGER NOT NULL,
  updated_at        INTEGER NOT NULL,
  UNIQUE(scope, repo_root, name)
);
CREATE INDEX idx_agent_profiles_scope_name ON agent_profiles(scope, name ASC);
CREATE INDEX idx_agent_profiles_repo ON agent_profiles(repo_root, name ASC);

CREATE TABLE hooks (
  id                TEXT PRIMARY KEY CHECK (id LIKE 'hok\_%' ESCAPE '\'),
  name              TEXT NOT NULL,
  scope             TEXT NOT NULL CHECK (scope IN ('user','project','agent')),
  repo_root         TEXT NOT NULL DEFAULT '',
  agent_name        TEXT NOT NULL DEFAULT '',
  file_path         TEXT NOT NULL DEFAULT '',
  event             TEXT NOT NULL,
  matcher           TEXT NOT NULL DEFAULT '*',
  handler_type      TEXT NOT NULL CHECK (handler_type IN ('command','prompt','wasm')),
  command           TEXT NOT NULL DEFAULT '',
  prompt_template   TEXT NOT NULL DEFAULT '',
  model             TEXT NOT NULL DEFAULT '',
  model_class       TEXT NOT NULL DEFAULT 'fast',
  local_only        INTEGER NOT NULL DEFAULT 0 CHECK (local_only IN (0,1)),
  wasm_plugin       TEXT NOT NULL DEFAULT '',
  timeout_ms        INTEGER NOT NULL DEFAULT 10000 CHECK (timeout_ms BETWEEN 100 AND 120000),
  fail_mode         TEXT NOT NULL DEFAULT 'closed' CHECK (fail_mode IN ('open','closed')),
  sha256            TEXT NOT NULL,
  enabled           INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
  created_at        INTEGER NOT NULL,
  updated_at        INTEGER NOT NULL,
  UNIQUE(scope, repo_root, agent_name, name)
);
CREATE INDEX idx_hooks_event ON hooks(event, enabled);
CREATE INDEX idx_hooks_repo ON hooks(repo_root, event);

CREATE TABLE hook_trust (
  hook_id        TEXT PRIMARY KEY REFERENCES hooks(id) ON DELETE CASCADE,
  trusted_sha256 TEXT NOT NULL,
  trusted_at     INTEGER NOT NULL
);

ALTER TABLE threads ADD COLUMN agent_profile TEXT NOT NULL DEFAULT '';
ALTER TABLE threads ADD COLUMN isolation TEXT NOT NULL DEFAULT 'inherit';
