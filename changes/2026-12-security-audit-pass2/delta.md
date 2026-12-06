# Delta `2026-12-security-audit-pass2`

- **Date:** 2026-12-06
- **Status:** Approved (per Tech Lead standing instruction)
- **Touches:** `specs/prd/umbral-mvp.md` (`REQ-SEC-026` … `REQ-SEC-038`), `specs/technical/umbral-architecture.md` (`DD-025`), `specs/tasks/umbral-hardening-tasks.md` (`T-HRD-43` … `T-HRD-55`)

## Context
The 2026-11-30 security audit closed leads L01…L15 (`T-HRD-24` … `T-HRD-38`) and left 14 surfaces
marked `deferred` in `docs/security/audit-2026-11-30/coverage-ledger.json`. Surface #2 (agent writes
to `umbrald`'s own state and config) was closed by delta `2026-12-home-cwd-and-state-floor`
(`REQ-SEC-025`, `T-HRD-42`). This delta covers the remaining 13 deferred surfaces across three
prioritized phases (High, Medium, Low).

## Decisions (`DD-025`)
### Phase 1 — High Priority (Trust Boundaries & Sandbox Escape)
- **`REQ-SEC-026` (`T-HRD-43`):** Confined agent processes (`full-auto` shells and hosted ACP agents)
  exclude `$XDG_RUNTIME_DIR/umbral` (daemon sockets and auth token) from readable/writable sandbox
  profiles and scrub `UMBRAL_SOCKET`/`UMBRAL_TOKEN`/`XDG_RUNTIME_DIR` daemon paths from child envs.
- **`REQ-SEC-027` (`T-HRD-44`):** Unasked `WriteFS` operations (`auto-edit`, `full-auto`, hosted-agent
  writes) targeting Git control files (`.git/` internals, worktree `.git` pointer targets,
  `.gitmodules`) ask as a destructive floor (`AllowAlways = false`) in every mode.
- **`REQ-SEC-028` (`T-HRD-45`):** `git` commands invoked during `thread.create` / `worktree.create`
  pass defensive config overrides (`core.hooksPath=/dev/null`, `core.fsmonitor=false`,
  `protocol.file.allow=never`, `credential.helper=`, and disabled clean/smudge filters).
- **`REQ-SEC-029` (`T-HRD-46`):** Hosted ACP threads created without a worktree refuse `full-auto`
  mode and enforce explicit approval mediation with confinement disclosure (`REQ-SBX-006`).

### Phase 2 — Medium Priority (RPC Surface, Prompt Tainting & Terminal Injection)
- **`REQ-SEC-030` (`T-HRD-47`):** Peer-kind allowlists and owning-pane binding restrict
  `pane.report_state`, `pane.release_state`, `pane.report_metadata`, `notification.show`, and
  `agent.explain` so an `agent-terminal` peer cannot spoof foreign panes or user notifications.
- **`REQ-SEC-031` (`T-HRD-48`):** `thread.send` attachments submitted by an `agent-terminal` peer are
  bounded, path-restricted (refusing daemon state/config or out-of-workspace file refs), and mark
  the turn tainted.
- **`REQ-SEC-032` (`T-HRD-49`):** Caller-supplied `env` and `cwd` on `pane.split`, `tab.create`,
  `workspace.create`, `session.create`, and `plugin.run` reject NUL bytes, invalid keys, and
  loader/shell-injection env vars (`LD_PRELOAD`, `DYLD_*`, `BASH_ENV`, `ENV`, `ZDOTDIR`,
  `NODE_OPTIONS`, `PYTHONPATH`, `IFS`) from untrusted peers.
- **`REQ-SEC-033` (`T-HRD-50`):** MCP tool call arguments are deterministically canonicalized and
  sanitized (stripping ANSI/control/bidi runes and bounding length) before policy evaluation and
  approval display.
- **`REQ-SEC-034` (`T-HRD-51`):** Terminal block metadata (`command`, `cwd`, `exit_code`) and
  `run_command` outputs placed in agent context are wrapped in explicit non-instruction delimiters
  with control/bidi spoof runes stripped.
- **`REQ-SEC-035` (`T-HRD-52`):** `umb` CLI human-readable output (non-`--json`) for blocks, threads,
  workspaces, waits, and policies strips ANSI/CSI/OSC escapes, C0/C1 controls, and Unicode bidi
  override runes.

### Phase 3 — Low Priority (Windows IPC, Config Reload & OpenRouter Adapter)
- **`REQ-SEC-036` (`T-HRD-53`):** Windows named-pipe IPC (`umbrald` listener, handoff pipe, peer-SID
  check, ConPTY spawn) enforces owner-only SDDL (`FILE_FLAG_FIRST_PIPE_INSTANCE`), verifies peer SID,
  and prevents handle leakage into ConPTY children.
- **`REQ-SEC-037` (`T-HRD-54`):** Startup and `config.reload` enforce bounded file size, refuse
  symlinks escaping the config root, warn/reject group/world-writable config files on Unix, and keep
  the last known-good configuration atomically on reload failure.
- **`REQ-SEC-038` (`T-HRD-55`):** The OpenRouter provider adapter enforces HTTPS + `PQCTLSConfig()`,
  strips `Authorization` on cross-origin redirects, bounds catalog response size, sanitizes model
  metadata, and persists catalog caches atomically with `0o600` permissions.
