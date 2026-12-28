# Delta `2026-12-provider-role-routing-and-agent-files`

- **Date:** 2026-12-27
- **Status:** Ratified (folded into PRD v0.36 §6.29, Tech Architecture `DD-045`, Hardening Tasks `T-UMD-02`)
- **Affected specs:**
  - `specs/prd/umbral-f2.md` (§6.29 `REQ-LLM-013`, `REQ-AGP-007`)
  - `specs/technical/umbral-architecture.md` (`DD-045`)
  - `specs/tasks/umbral-hardening-tasks.md` (`T-UMD-02`)

## Motivation

When a user selects a provider (Google Gemini, Anthropic, OpenAI, xAI/Grok, OpenRouter, or Ollama),
complex software engineering work benefits from separating the **planning/orchestration** model
(higher reasoning & task decomposition, e.g. Gemini `gemini-4-neon`, Anthropic Opus, OpenAI Pro/o3,
Grok 4) from the **coding/execution subagent** model (faster, code-specialized, e.g. Gemini
`gemini-4-hydrogen`, Anthropic Sonnet, OpenAI Codex, Grok Code, local coder models). Today:

1. `[classes]` in `models.toml` is a flat global list; choosing an explicit model on a parent thread
   pins that single model everywhere, and delegating to `@coder` falls through to global `[classes]`
   which can unexpectedly jump across providers.
2. Declarative agent `.md` files (`~/.config/umbral/agents/*.md` and `.umbral/agents/*.md`) already
   exist (`DD-038`), but users lack a configurable `[agents] default_profile` /
   `default_subagent_profile` and a one-step way to materialize built-in profiles into editable
   `.md` files in user or project scope.

## Requirements

- **REQ-LLM-013** · MUST · event — WHEN `models.toml` configures optional per-provider `[providers.roles]` (`plan`, `code`, `fast`) OR when a native thread or subagent runs under a profile with a `model_class` (`plan`, `code`, `fast`) whose parent/selected model belongs to a provider `P` (covering `google`, `anthropic`, `openai`, `xai`, `openrouter`, `ollama`, and `openai-compat`), THE SYSTEM SHALL resolve the requested role within provider `P` first (explicit `[providers.roles].<role>` > provider-family catalog heuristics for `P`'s live models) before falling back to global `[classes].<role>` or the parent model, so a planning/orchestrator agent uses `P`'s planning model while delegated coding subagents automatically use `P`'s coding model across all clients (`umbral-code`, `umbral-desktop`, and `umb`).
- **REQ-AGP-007** · MUST · event — WHEN `config.toml` specifies `[agents] default_profile` and/or `[agents] default_subagent_profile` (editable via `config.settings.update`, `SETUP → Settings`, and `SETUP → Agents`), THE SYSTEM SHALL apply `default_profile` to new native threads that omit `agent_profile` and `default_subagent_profile` to `delegate_subagent` calls that omit `agent`; AND `umbral-code` (`SETUP → Agents` / `/agents init`) and `umbral-desktop` (`Agents` view) SHALL display each profile's declarative `.md` file path and allow materializing any built-in profile into an editable `~/.config/umbral/agents/<name>.md` (user) or `.umbral/agents/<name>.md` (project) configuration file.
