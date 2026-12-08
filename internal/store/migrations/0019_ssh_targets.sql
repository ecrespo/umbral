-- migration 0019: Direct SSH hosts and execution targets for threads and sessions
-- (Stage 4d, DD-032, REQ-RMT-004..009, delta 2026-12-execution-target-and-ssh-agent).

CREATE TABLE ssh_hosts (
  id                     TEXT PRIMARY KEY CHECK (id LIKE 'ssh\_%' ESCAPE '\'),
  name                   TEXT NOT NULL UNIQUE,
  hostname               TEXT NOT NULL,
  port                   INTEGER NOT NULL DEFAULT 22 CHECK (port BETWEEN 1 AND 65535),
  username               TEXT NOT NULL DEFAULT '',
  identity_file          TEXT NOT NULL DEFAULT '',
  remote_cwd             TEXT NOT NULL DEFAULT '',
  mode                   TEXT NOT NULL DEFAULT 'direct' CHECK (mode IN ('direct','daemon')),
  known_host_fingerprint TEXT NOT NULL DEFAULT '',
  created_at             INTEGER NOT NULL,
  last_connected_at      INTEGER
);
CREATE INDEX idx_ssh_hosts_name ON ssh_hosts(name ASC);

ALTER TABLE threads ADD COLUMN execution_target TEXT NOT NULL DEFAULT 'local';
ALTER TABLE sessions ADD COLUMN execution_target TEXT NOT NULL DEFAULT 'local';
