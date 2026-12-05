# Loop 3 Opt-In Event Triggers

Umbral's **Loop 3** automation (`REQ-TRG-001`, `REQ-TRG-002`) lets you opt into local event-driven triggers that launch bounded, policy-governed agent threads when a command fails, a local cron schedule ticks, a git hook runs, or a watched file changes.

## Safety guardrails (non-negotiable)

Every trigger enforces the following guardrails in `internal/triggers`:

1. **Disabled by default:** `umb trigger add` always creates triggers in `disabled` state. Nothing runs until you explicitly run `umb trigger enable <id-or-name>`.
2. **Strict policy floor:** `mode` may only be `ask` (default), `normal`, or `auto-edit`. `full-auto` is strictly forbidden, and every mutating or destructive tool call still passes through `security.Decide()`.
3. **No agent self-modification (`userOnly`):** Every `trigger.*` RPC refuses connections originating inside an agent's terminal (`REQ-ORC-004`).
4. **Anti-recursion:** `block_failed` triggers listen only to user-originated commands (`OriginUser`) and ignore exit codes `0` and `130` (Ctrl+C).
5. **Rate limits, deduplication & cost/step caps:** Every trigger enforces `rate_limit_per_hr` (1–120, default 10), a deduplication window (default 60 s), `max_steps` (default 15, max 50), and `max_cost_micro_usd` (default `$0.10`).
6. **Offline respect:** When `router.offline = true` and no local model is available, triggers record `skipped_offline` in `trigger_runs` and never contact remote providers.
7. **Full local audit trail:** Every launch, rate-limit hit, offline skip, budget cap, or error is stored in SQLite (`trigger_runs`) and viewable with `umb trigger runs`.

## CLI quickstart

```bash
# 1. Create a trigger (disabled by default)
umb trigger add \
  --name fix-go-test \
  --kind block_failed \
  --command-regex '^go test' \
  --mode normal \
  --rate-limit 5 \
  --prompt 'Diagnose failed command {{command}} (exit {{exit_code}}) in {{cwd}}'

# 2. Explicitly enable it
umb trigger enable fix-go-test

# 3. Inspect configured triggers and their audit log
umb trigger list
umb trigger runs fix-go-test

# 4. Pause or remove
umb trigger disable fix-go-test
umb trigger remove fix-go-test
```

## Supported event kinds & template variables

| Kind | Filter fields | Template placeholders |
|---|---|---|
| `block_failed` | `exit_code`, `command_regex`, `dedup_window_s`, `max_steps` | `{{command}}`, `{{exit_code}}`, `{{cwd}}`, `{{block_id}}` |
| `cron` | `schedule` (5-field local cron, e.g. `*/15 * * * *`), `cwd` | `{{cwd}}`, `{{summary}}` |
| `git_hook` | `branch_regex`, `cwd` | `{{branch}}`, `{{hook}}`, `{{cwd}}`, `{{summary}}` |
| `fs_watch` | `path_glob`, `cwd` | `{{path}}`, `{{cwd}}` |
