# Umbral Multi-Agent, Hooks & Worktrees Starter Pack

This example demonstrates a complete **heterogeneous multi-provider** team configuration aligned with `AGENTS.md`, `DD-038`, and `DD-039`:

## What Is Included

| File | Purpose | Model / Provider | Isolation |
|---|---|---|---|
| `.umbral/agents/orchestrator.md` | Plans tasks and delegates to specialist subagents | `anthropic/claude-sonnet-4-5` (fallbacks: `google/gemini-2.5-pro`, `openai/o3`) | `inherit` |
| `.umbral/agents/local-explorer.md` | Fast read-only codebase explorer (`local_only: true`, Art. 4) | `ollama/qwen2.5-coder:32b` (fallback: `ollama/llama3.2:latest`) | `inherit` |
| `.umbral/agents/go-tdd-worker.md` | Test-first Go implementer in an isolated git worktree | `openai/o3` (fallbacks: `anthropic/claude-sonnet-4-5`, `ollama/qwen2.5-coder:32b`) | `worktree` |
| `.umbral/agents/sec-reviewer.md` | Independent second-opinion security & SDD reviewer | `google/gemini-2.5-pro` (fallback: `anthropic/claude-sonnet-4-5`) | `inherit` |
| `.umbral/agents/claude-acp-specialist.md` | Hosted external ACP agent (`runtime: acp`, `acp_agent: claude-code`) | Hosted ACP behind Umbral sandbox | `worktree` |
| `.umbral/hooks.toml` | `PreToolUse` force-push guard, `PostToolUse` `gofmt`, local-only `prompt` gate, `WorktreeCreate` hook | Local `ollama/qwen2.5-coder:32b` for prompt hook | Trust-pinned SHA-256 |
| `.worktreeinclude` | Safe regular files copied into new subagent worktrees (`REQ-WT-010`) | — | Jailed to repo root |

## Quick Start

1. Copy `.umbral/` and `.worktreeinclude` into your repository root.
2. Inspect discovered profiles and held repository hooks:
   ```bash
   umb agent list
   umb hook list
   ```
3. Review each held project hook's exact SHA-256 digest and pin trust explicitly (project hooks never execute silently on clone):
   ```bash
   umb hook show <hook_id>
   umb hook trust <hook_id> --sha256 <exact_sha256>
   umb hook test <hook_id> --tool run_command
   ```
4. Launch **Umbral Code** (`umbral-code`) or **Umbral Desktop** (`umbral-desktop`):
   - Press `Alt+G` or run `/agents` to inspect, create, enable/disable, delete, or import profiles (`.claude/agents`, `.gemini/agents`, `.opencode/agents`).
   - Run `/hooks` to trust-pin held hooks and run dry-run tests.
   - Switch active primary profile with `/agent orchestrator` (or press `Tab` on an empty prompt in Umbral Code).
   - Delegate directly with `@agent:go-tdd-worker implement feature X` and inspect subagent models, tokens, and worktree diffs in `/context`.
