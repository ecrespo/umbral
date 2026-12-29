# Delta `2026-12-project-models-config` — Per-Project Provider & Model Routing (`DD-047`)

- **Date:** 2026-12-29
- **Status:** Approved & folded (`REQ-CFG-008`, `DD-047`, API v1.85 §5.67, `T-UMD-04`)

## Summary
Allow each repository/project to keep its own isolated provider/model routing configuration under `.umbral/models.local.toml` (personal, gitignoreable, highest precedence) or `.umbral/models.toml` (shared team defaults) without modifying the user's global `~/.config/umbral/models.toml`.

## Security Boundaries (Art. 4 & Anti-Exfiltration)
- Project model files **MUST NOT** declare credentials, `api_key`, `api_key_ref`, `oauth`, `base_url`, `token`, `secret`, `lib_path`, or `models_dir`: endpoints and credentials remain strictly in `$XDG_CONFIG_HOME/umbral/models.toml` + OS Keyring.
- Project model files are symlink-jailed inside the repository root (`EvalSymlinks` containment check) and bounded to 64 KiB.
- Global `[router] offline = true` cannot be disabled by a repository file; a project may only restrict routing further (`offline = true`) or choose among already-configured providers/models.

## Precedence & Runtime Behavior
1. `<repo>/.umbral/models.local.toml` (highest precedence, mode `0600`)
2. `<repo>/.umbral/models.toml` (shared repo defaults, mode `0644`)
3. `$XDG_CONFIG_HOME/umbral/models.toml` (global baseline, untouched)

Supported sections:
- `[router]`: `policy` (`local-first | cost | quality`), `offline` (`bool`), `max_cost_usd_per_thread` (`>= 0`)
- `[classes]`: `plan`, `code`, `fast`, `embed` (`[]string` of `provider/model`)
- `[defaults]`: `model`, `profile`, `subagent_profile`
- `[roles.<provider>]`: `plan`, `code`, `fast`

Routing overrides travel per-call on `context.Context` (`llmgw/domain.WithProjectRouting`) derived from `thread.Cwd`, so concurrent threads in different projects use isolated providers/models simultaneously across `umbral-code`, `umbral-desktop`, and `umb`.
