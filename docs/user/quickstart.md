# Step-by-Step Getting Started Guide

This walkthrough takes you from zero to a complete local-first workflow covering **`umbrald`** (the daemon), **`umb`** (CLI), **`umbral-code`** (terminal client), **`umbral-desktop`** (native Fyne GUI), **multi-provider agents & subagents**, **SHA-256 trust-pinned hooks**, **MCP**, **Skills**, and **isolated git worktrees**.

---

## Step 1 — Verify `umbrald` and Autostart

Run:

```bash
umb status
```

If `umbrald` is not running yet, `umb` starts it automatically and prints a live health summary:

```text
umbrald 0.1.0, up 0s
sessions alive: 0
threads running: 0
sandbox: enforcing (landlock)
frames: limit 4.0 MiB · largest in 0 B, out 0 B · refused 0 in, 0 out · near limit 0
```

You need **zero configuration** to use Umbral as a durable terminal with command blocks and workspaces.

> Tip: If `umbrald` ever fails to start after editing config files, run `umbrald --check` to see the exact validation error, or inspect `$XDG_RUNTIME_DIR/umbral/umbrald.log`.

---

## Step 2 — Launch `umbral-code` or `umbral-desktop`

Choose either thin client — or run **both** at the same time connected to the same `umbrald` daemon:

```bash
# Terminal client (Bubble Tea v2 + libghostty-vt)
umbral-code

# Native desktop client (pure-Go Fyne v2, zero WebView)
umbral-desktop
```

Try these right away in `umbral-code`:
- Run shell commands (`ls`, `git status`): OSC 133 shell integration records every command as a **block** (command, CWD, exit code, duration, output).
- Press `ctrl+b` to toggle the block list, `ctrl+p` / `ctrl+g` to jump across blocks, `ctrl+s` to split a pane, `ctrl+t` for a new tab.
- Press `alt+k` (or `F1`) to open the fuzzy **Command Palette**.
- Press `ctrl+q` to quit `umbral-code`: your shells keep running inside `umbrald`. Reopen `umbral-code` or run `umb workspace list` to confirm.

---

## Step 3 — Connect Your AI Providers (Guided Setup Wizard, CLI, or TOML)

Umbral lets you mix **local** (Ollama, LM Studio, llama.cpp, embedded `yzma`) and **remote** (Anthropic, OpenAI, Google Gemini, xAI, OpenRouter) providers simultaneously.

### Recommended — Zero-TOML 5-Step Onboarding Wizard (`/onboarding`)

On first launch (when no providers are configured yet and onboarding has not been completed), both **`umbral-desktop`** and **`umbral-code`** automatically open the **5-step Onboarding Setup Wizard** (`REQ-ONB-001`…`003`):

1. **Welcome, Appearance & Privacy:** Pick Language (`en`/`es`), Theme preset, and Local-only / Offline posture.
2. **AI Provider Setup:** Automatically detects local Ollama models on `127.0.0.1:11434` (one-click select) or lets you pick a cloud provider, enter an API key stored **strictly in your OS Keyring** (never written to TOML, Art. 4), and run a live connection test.
3. **Agent & Safety Defaults:** Configure default token budget, max concurrent turns, and auto-compact threshold.
4. **Local Semantic Code Index & Active AI:** Toggle on-device hybrid code search (`[classes] embed`) and Active AI suggestions.
5. **Review & Start:** Secret-free review, atomic validated persistence with an automatic local Git snapshot, and live provider reload.

- Press **`Skip`** or **`Esc`** at any time to dismiss the wizard without blocking terminal access.
- Pass `--no-onboarding` or set `UMBRAL_NO_ONBOARDING=1` for headless/CI launches.
- Re-open the wizard anytime via **`/onboarding`**, the Command Palette, or **Settings → Run Setup Wizard**.
- Adjust any `config.toml` or `models.toml` setting later without editing TOML by hand using **`/settings`** (in `umbral-desktop` or `umbral-code`) or `umb config show` / `umb config set KEY VALUE`.

### Option A — Local Ollama (zero cloud egress, manual TOML)

Create `~/.config/umbral/models.toml` (macOS: `~/Library/Application Support/Umbral/models.toml`, Windows: `%APPDATA%\Umbral\models.toml`):

```toml
[router]
policy = "local-first"
offline = false

[classes]
fast = ["ollama/qwen2.5-coder:7b"]
code = ["ollama/qwen2.5-coder:32b"]
plan = ["ollama/qwen2.5-coder:32b"]

[[providers]]
id = "ollama"
type = "ollama"
base_url = "http://127.0.0.1:11434"
[providers.options]
num_ctx = 32768
keep_alive = "10m"
```

### Option B — Add Remote Providers via OS Keyring or OAuth

Never paste API keys in plaintext into `models.toml`. Store keys in your OS keyring or sign in with OAuth:

```bash
# Store API keys securely in OS keyring (reads from stdin, never echoed)
umb auth set-key anthropic
umb auth set-key openai
umb auth set-key gemini

# Or authenticate interactively with OAuth (PKCE / Device Code)
umb auth login gemini
umb auth status

# Test provider reachability and reload config without restarting shells
umb provider test anthropic
umb config reload
```

You can also manage API keys, OAuth logins, and provider tests interactively via **`Alt+P`** in `umbral-code` or the **`Providers`** tab in `umbral-desktop`.

---

## Step 4 — Run Your First Agent Turn & Inspect `/context`

### From the CLI (`umb ai`)

`umb ai` runs a fast read-only turn and attaches piped `stdin` automatically:

```bash
go test ./... 2>&1 | umb ai "Explain the root cause of the failing tests."
umb block last --json | umb ai "Why did this command fail?"
```

### In `umbral-code` or `umbral-desktop`

1. In `umbral-code`, press **`F2`** (or `Ctrl+Space`) to focus the agent panel. In `umbral-desktop`, open the **`Threads`** tab.
2. Attach files, folders (with explicit 1-by-1 `[RO]`/`[RW]` write approval), images, or failed command blocks (`Alt+F` in `umbral-code`, `+ Add Context` or Drag & Drop in `umbral-desktop`).
3. Send a prompt (`Enter` in `umbral-code`, `Ctrl+Enter` in `umbral-desktop`).
4. When the agent requests a write or command approval:
   - In `umbral-code`: `Ctrl+E` toggles the unified diff, `Ctrl+Y` approves once, `Ctrl+R` approves for the thread, `Ctrl+L` remembers always, `Ctrl+X` denies.
   - In `umbral-desktop`: approve or reject hunks inline inside the chat stream (threads waiting for approval also display a `⚠` badge on the `Threads` tab and surface at the top of the `Activity` rail).
5. Run **`/context`** (`Alt+C` in `umbral-code`, **Context** button in `umbral-desktop`, or `umb thread context <id>`) to inspect the proportional dot-grid breakdown of your context window, auto-compact threshold, loaded rules/skills/workspace files, and delegated subagents. Run **`/compact`** whenever you want to compress history into a checkpoint.

---

## Step 5 — Configure Multi-Provider Agents & Subagents

Umbral ships 5 embedded built-in profiles (`orchestrator`, `coder`, `explorer`, `reviewer`, `security-auditor`) and loads project profiles from `.umbral/agents/*.md` and user profiles from `$XDG_CONFIG_HOME/umbral/agents/*.md`.

1. Inspect built-in and project profiles:
   ```bash
   umb agent list
   ```
2. Create a local-only explorer and a worktree-isolated coding worker on different providers:
   ```bash
   umb agent create \
     --name local-explorer \
     --scope project --mode subagent \
     --model ollama/qwen2.5-coder:32b --local-only \
     --description "Fast local-only codebase explorer"

   umb agent create \
     --name go-tdd-worker \
     --scope project --mode subagent \
     --model openai/o3 --fallback anthropic/claude-sonnet-4-5 \
     --isolation worktree \
     --description "Writes failing tests first in an isolated git worktree"
   ```
3. Or copy the ready-to-use multi-provider team from [`docs/examples/umbral-multi-agent/`](../examples/umbral-multi-agent/README.md) or import existing `.claude/agents`, `.gemini/agents`, or `.opencode/agents` directories via `umb agent import`.
4. Use them interactively:
   - Open **`/agents`** (`Alt+G` in `umbral-code`, **`Agents`** tab in `umbral-desktop`) for full CRUD.
   - Switch active primary agent with **`/agent orchestrator`** (or press `Tab` on an empty prompt in `umbral-code`).
   - Delegate directly with **`@agent:go-tdd-worker add boundary tests for parser`**.

Read the full guide in [Agents, Subagents, and Multi-Provider Routing](agents-and-subagents.md).

---

## Step 6 — Add Declarative Lifecycle Hooks (SHA-256 Trust Pinned)

Add deterministic guardrails or post-edit formatters in `.umbral/hooks.toml` (project scope) or `~/.config/umbral/hooks.toml` (user scope):

```bash
# List discovered hooks — repository hooks start [HELD] until reviewed!
umb hook list

# Inspect exact command and SHA-256 digest, then pin trust
umb hook show hok_01...
umb hook trust hok_01... --sha256 <exact_sha256>

# Dry-run test a hook with a synthetic payload
umb hook test hok_01... --tool edit_file
```

In `umbral-code` run **`/hooks`** (`t`→`y` to trust, `x` to dry-run); in `umbral-desktop` open the **`Hooks`** tab (which shows a count badge whenever repo hooks await trust approval). See [Declarative Lifecycle Hooks](hooks.md).

---

## Step 7 — Connect MCP Servers & Agent Skills

### MCP servers (digest-pinned trust)

```bash
# Add a stdio MCP server using a keyring secret
umb mcp add github --stdio --env GITHUB_TOKEN=keyring:github/token -- npx -y @modelcontextprotocol/server-github

# Inspect every tool schema & SHA-256 digest, then pin trust
umb mcp trust github
```

Or manage and trust MCP servers interactively via `Alt+E` / `Ctrl+W`+`Ctrl+V` in `umbral-code` or the **`MCP`** tab in `umbral-desktop`.

### Skills (`SKILL.md`)

```bash
# List installed and built-in skills (includes umbral-core-guide)
umb skill list

# Install a local skill directory
umb skill install ./my-skill

# Export built-in skills to ~/.agents/skills for reuse by other tools
umb skill export-builtins ~/.agents/skills
```

Invoke a skill inside any chat with **`/skill <name> <task>`**. See [MCP, Skills, Plugins, and Remotes](extensions.md).

---

## Step 8 — Review and Land Isolated Git Worktrees

Whether created directly for a thread (`umb thread create --worktree`) or automatically by a subagent (`isolation: worktree`), changes stay isolated on their own git branch until **you** review and land them:

```bash
umb worktree list
umb worktree diff wtr_01...
umb worktree merge wtr_01... --message "feat: add parser boundary tests"
# or discard cleanly:
umb worktree discard wtr_01...
```

In `umbral-desktop`, the **`Worktrees`** tab gives you hunk-by-hunk checkboxes, inline file editing, landing warnings for `.git` hooks/`fsmonitor`, and 1-click Merge or Discard. See [Agent, Modes, and Worktrees](agent-and-worktrees.md).

---

## Step 9 — Version & Roll Back Local Config Safely

Umbral tracks `~/.config/umbral/` in a **strictly local-only** pure-Go Git repository (zero remotes, secret-redacted):

```bash
umb config snapshot -m "working multi-agent setup"
umb config log
umb config rollback <rev>
```

---

## Next Steps

- [Installation](installation.md) — Multi-architecture packages (`.deb`, `.rpm`, Flatpak, Snap, AppImage, `.dmg`, `.exe`, `.tar.gz`) and building from source.
- [Umbral Code & Umbral Desktop Guide](tui-and-desktop.md) — Every keyboard shortcut, overlay, and GUI tab.
- [Agents & Subagents](agents-and-subagents.md) — Multi-provider orchestration, `.umbral/agents/*.md`, and starter templates.
- [Declarative Hooks](hooks.md) — All 13 events, JSON contract, SHA-256 trust pinning, and `prompt`/`wasm` hooks.
- [MCP, Skills, Plugins, and Remotes](extensions.md) — MCP client/server, `SKILL.md`, WASM plugins, SSH remotes, and port forwarding.
- [Configuration Reference](../reference/configuration.md) & [CLI Reference](../reference/cli.md).
