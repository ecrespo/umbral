# Umbral MVP — local-first agentic terminal

## Product Requirements Document (PRD)

| Field | Value |
|---|---|
| **Author** | Ernesto Crespo (Tech Lead) · assisted draft |
| **Status** | `DRAFT` |
| **Version** | 1.27 |
| **Date** | 2026-09-11 |
| **Reviewers** | pending |
| **Last updated** | 2026-12-01 |
| **Source** | `docs/ARCHITECTURE.md` v0.1 |

---

## 1. Executive Summary

We will build **Umbral**, an agentic terminal written in Go. It is meant for developers who live in
the terminal and want an agent that can read their context: command blocks, files, git and project
rules. The agent proposes and executes changes with explicit approval, using **local models**.
Umbral removes the dependency on agentic terminals whose agent requires a cloud account.

Success is measured by one concrete criterion: completing the flow "command fails → ask for a fix →
approve the diff → green test" end to end, **offline**, with a local model on a laptop.

The MVP covers phases F0 (terminal core and blocks) and F1 (agent, model gateway, MCP, CLI and
security) from the architecture document. The desktop GUI, multi-agent orchestration and background
agents come in later versions.

## 2. Context and Problem

### 2.1 Current Situation

Mature ADEs (Warp) combine blocks, universal input, an agent with MCP and cloud agents, but their
cloud orchestration does not support bringing your own key. Wave Terminal offers AI with your own
provider and Ollama, but its agent is mostly a chat on top of the terminal. Crush (Go) is an
excellent agent, but it is not a terminal emulator.

### 2.2 Problem

No terminal combines these four properties at once:

- a full emulator with semantic blocks;
- an agent with tools and fine-grained permissions;
- offline operation with local models as first-class citizens;
- extension through open protocols (MCP, ACP) without lock-in.

### 2.3 Opportunity

Open models of around 20B parameters (e.g. `gpt-oss:20b`) already run on laptops with an iGPU and
unified memory. The Go ecosystem already provides the building blocks:

- libghostty-vt for emulation;
- Fantasy for multi-provider access;
- the official MCP SDK;
- yzma for embedded inference.

## 3. Target Users

### Persona 1: Backend engineer / Tech Lead
- **Description:** senior developer working on Linux, handling several repos and operating services.
- **Main need:** diagnose and fix failures (tests, builds, deployments) without leaving the terminal and without sending code to the cloud.
- **Usage frequency:** daily.
- **Technical level:** high.

### Persona 2: Operator / SRE
- **Description:** works over SSH with many long-running sessions.
- **Main need:** sessions that survive closing the window, searchable history and explanations of output.
- **Usage frequency:** daily.
- **Technical level:** high.

## 4. Goals and Success Metrics

### 4.1 Product Goals

| Goal | Metric | Target | Deadline |
|---|---|---|---|
| Offline fix flow | % of runs of the reference scenario (§9, US-003) that end with a green test using local `gpt-oss:20b` | ≥ 70 % over 20 runs | end of F1 |
| Terminal usable daily | VT conformance suite (Technical Design §8) | 100 % of MUST cases green | end of F0 |
| Tool reliability | Rate of invalid tool calls after repair, per supported local model | < 5 % | end of F1 |
| Verifiable privacy | Remote requests without an `egress_log` entry | 0 | continuous |

"After repair" in the tool-reliability goal counts the invalid calls the one repair of
REQ-AGT-006 did not fix — each turn it ends `tool_error` holds one — over every tool call, per
local model (delta `2026-10-us003-e2e`). The rate before repair, over the same calls, and the
share of repairs that failed are reported beside it; neither is the target.

### 4.2 User Goals

| User goal | Indicator |
|---|---|
| Fix an error without copy-pasting | The failed block is attached with one action, without manual selection |
| Trust the agent | Every action with side effects goes through a visible, audited approval |
| Resume work | Reopening the client shows previous sessions, blocks and threads |

## 5. Scope

### 5.1 In Scope
- [ ] `umbrald` daemon with locally durable PTY sessions and VT emulation.
- [ ] Workspace / tab / pane model owned by the daemon, with portable layouts and rollup state.
- [ ] Protocol surface for clients and scripts: bootstrap snapshot, sequenced events, waits and published JSON Schema.
- [ ] Integration surface: environment variables, external state reports and display metadata.
- [ ] Structure restored after a daemon restart, with optional pane screen replay.
- [ ] Blocks through shell integration (bash, zsh, fish) and FTS search.
- [ ] TUI client (Bubble Tea v2) with tabs, splits, block navigation and an agent panel.
- [ ] Agent runtime with built-in tools, modes, permissions and limits.
- [ ] Context: rules files, `@` attachments, git and compaction.
- [ ] Model gateway: Ollama, llama.cpp, LM Studio, OpenRouter and generic OpenAI-compatible; presets for the Hugging Face router and OmniRoute.
- [ ] MCP client (stdio and streamable HTTP).
- [ ] Skills for Umbral's agent: text bundles installed locally with `umb skill`, loaded on demand.
- [ ] `umb` CLI (`ai`, `block`, `status`, the workspace tree, `limits`, `skill`, `mcp`).
- [ ] Secret redaction with signed rule updates, key management and recovery.
- [ ] `egress_log`, keyring with an opt-in environment fallback, and an authenticated socket.
- [ ] Wait monitoring: inventory, safe cancellation and stalled-turn detection.
- [ ] Icons and `.desktop` file for release 0.1.
- [ ] OpenTelemetry traces per turn.

### 5.2 Out of Scope
- Pure-Go Fyne v2 desktop GUI: phase F2. The TUI validates the core first.
- Full Terminal Use (the agent driving interactive programs): F2.
- Active AI and the embedded yzma model: F2.
- ACP client and server, MCP server: F2/F3.
- Parallel threads with worktrees and background agents: F2/F3.
- SSH with a remote agent and remote durability: F2.
- Windows: F2. It requires ConPTY and its own tests.
- Detection of third-party agents by process and declarative manifests: F2, once ACP lands.
- Worktrees as a daemon primitive and multi-machine federation over SSH: F2.
- Plugins with a declarative manifest and pane graphics: F2.
- Live handoff of PTYs between daemon versions: F2.
- Real-time collaboration and any cloud backend: outside the product.

### 5.3 Future Considerations
- Full policy router (cost/quality, per-provider circuit breakers): F2.
- Third-party agent runtime: detection manifests with local override, `agent explain`, and lifecycle authority delegated to hooks or ACP: F2.
- Semantic code index (tree-sitter + embeddings): F2.
- WASM plugins, workflows and notebooks exportable to Obsidian: F3.

## 6. Functional Requirements (EARS)

Format: **ID** · priority · EARS pattern — criterion. Every MUST has a task and a test in
`specs/tasks/`.

### 6.1 Sessions and emulation (TERM)

- **REQ-TERM-001** · MUST · event — WHEN an authenticated client invokes `session.create`, THE SYSTEM SHALL launch the requested shell in a PTY and reply with a `session_id` in under 300 ms p95.
- **REQ-TERM-002** · MUST · ubiquitous — THE SYSTEM SHALL process PTY output with the VT emulator and pass 100 % of the MUST cases of the conformance suite (alt-screen, truecolor, bracketed paste, resize and reflow).
- **REQ-TERM-003** · MUST · state — WHILE a session is alive, THE SYSTEM SHALL keep the PTY and screen state even when no client is connected.
- **REQ-TERM-004** · MUST · event — WHEN a client subscribes to an existing session, THE SYSTEM SHALL send a screen snapshot and up to 10,000 lines of scrollback before the first live chunk.
- **REQ-TERM-005** · MUST · unwanted — IF the shell process exits, THEN THE SYSTEM SHALL emit `session.exited` with the exit code and keep the session's blocks in the database. Retention (Data Model §4) is the one exception: an ephemeral thread's agent blocks are deleted with the thread, since the schema cannot hold an agent block without its thread; the session itself stays (delta `2026-10-retention`).
- **REQ-TERM-006** · MUST · ubiquitous — THE SYSTEM SHALL forward PTY output to subscribed clients adding under 5 ms p95 of latency, measured inside the daemon.
- **REQ-TERM-007** · MUST · event — WHEN a client invokes `session.resize`, THE SYSTEM SHALL apply the new size to the PTY and the emulator, and notify `session.resized` to every subscribed client.
- **REQ-TERM-008** · MUST · unwanted — IF a client sends input to a session whose input lock belongs to the agent, THEN THE SYSTEM SHALL reject it with `INPUT_LOCKED` without writing it to the PTY.
- **REQ-TERM-009** · MUST · event — WHEN the daemon starts after a shutdown, THE SYSTEM SHALL restore the saved workspace, tab and pane structure with their labels and cwd, launch a fresh shell in each restored pane, and mark the sessions of the previous run as `exited`.
- **REQ-TERM-010** · MUST · optional — WHERE `[experimental] pane_history = true` in `$XDG_CONFIG_HOME/umbral/config.toml`, THE SYSTEM SHALL replay the stored recent screen of each restored pane before its new shell output; the setting SHALL be disabled by default because pane output can contain secrets. Capture happens every 10 s and on clean shutdown, so a crash loses at most the last window.
- **REQ-TERM-011** · MUST · unwanted — IF a restored pane has a stored launch command, THEN THE SYSTEM SHALL leave it visible in the pane without running it, and SHALL run it only after the user confirms, so that a restart never re-executes commands on its own. `layout.apply` behaves the same way: it returns the commands as pending, never as launched. IF a client invokes `layout.apply` without asking explicitly for the layout's `env` (`apply_env`), THEN THE SYSTEM SHALL drop every pane's `env`, which the shell reads as it starts, and say so in the response.
- **REQ-TERM-012** · MUST · event — WHEN the daemon starts, THE SYSTEM SHALL delete the shell bootstrap directories left in its runtime directory by previous runs, before it restores the workspace tree, so that a daemon killed without a chance to clean up does not leave files that nothing will ever remove. THE SYSTEM SHALL create those directories inside its own runtime directory rather than the shared temporary directory, and SHALL log and continue when one cannot be removed.
- **REQ-TERM-013** · MUST · ubiquitous — THE SYSTEM SHALL set `TERM=xterm-256color` and `COLORTERM=truecolor` in the environment of every process it launches in a pane, replacing the values the daemon itself inherited, so that a program in a pane addresses the emulator that renders it rather than whatever terminal — or none — the daemon was started from; a value the pane's own `env` declares (REQ-WS-005) SHALL take precedence.

### 6.2 Blocks (BLK)

- **REQ-BLK-001** · MUST · event — WHEN the shell emits `OSC 133;C`, THE SYSTEM SHALL create a block in state `running` with the command (`OSC 633;E`), the cwd (`OSC 7`) and the start time.
- **REQ-BLK-002** · MUST · event — WHEN the shell emits `OSC 133;D;<exit>`, THE SYSTEM SHALL close the block with its exit code and duration, and publish `block.closed`.
- **REQ-BLK-003** · MUST · unwanted — IF a session emits no shell-integration sequences within the first 5 s, THEN THE SYSTEM SHALL mark it `integration: none` and keep delivering output without creating blocks. WHEN a shell-integration sequence arrives after that window, THE SYSTEM SHALL set `integration: osc133` and record blocks from it; THE SYSTEM SHALL NOT move a session from `osc133` back to `none`. The window is a heuristic about silence, not a verdict about the shell: without the promotion a shell slower than five seconds is advertised as having no integration while its blocks are being recorded, and `session.get` and `block.list` disagree about the same session.
- **REQ-BLK-004** · MUST · event — WHEN a `running` block enables the alternate screen, THE SYSTEM SHALL mark it `interactive` and exclude alternate-screen content from its stored output.
- **REQ-BLK-005** · MUST · ubiquitous — THE SYSTEM SHALL provide shell-integration bootstrap scripts for bash, zsh and fish, injected when the session is created.
- **REQ-BLK-006** · MUST · event — WHEN a client invokes `block.search`, THE SYSTEM SHALL return command and output matches in under 200 ms p95 with 100,000 stored blocks.
- **REQ-BLK-007** · MUST · ubiquitous — THE SYSTEM SHALL store, for every closed block, a plain-text version without escape sequences, which is the one used as agent context.
- **REQ-BLK-008** · SHOULD · ubiquitous — THE SYSTEM SHOULD provide a shell-integration bootstrap for PowerShell.

### 6.3 Agent (AGT)

- **REQ-AGT-001** · MUST · event — WHEN the user sends a message to a thread with `thread.send`, THE SYSTEM SHALL run the agent loop and emit the response chunks as `thread.delta` notifications.
- **REQ-AGT-002** · MUST · ubiquitous — THE SYSTEM SHALL offer the model the built-in tools `run_command`, `read_file`, `write_file`, `edit_file`, `grep`, `glob`, `list_dir` and `fetch_url`, each with a JSON Schema and a declared risk level.
- **REQ-AGT-003** · MUST · event — WHEN the agent runs `run_command`, THE SYSTEM SHALL execute it in a PTY dedicated to the thread and record it as a block with `origin = agent`.
- **REQ-AGT-004** · MUST · event — WHEN the policy engine returns `ask` for a tool, THE SYSTEM SHALL emit `approval.requested` and pause the turn until it receives `approval.respond`.
- **REQ-AGT-005** · MUST · unwanted — IF the user denies an approval, THEN THE SYSTEM SHALL return a `denied_by_user` tool result to the model and continue the turn without running the tool.
- **REQ-AGT-006** · MUST · unwanted — IF the arguments of a tool call do not validate against its schema, THEN THE SYSTEM SHALL retry once with a repair message and, if it fails again, end the turn with `stop_reason = tool_error`. An invalid call is one whose tool does not exist, whose input is not JSON, or whose input fails the schema; the retry is the model's next step, one per invalid call (delta `2026-10-tool-call-repair`).
- **REQ-AGT-007** · MUST · event — WHEN the user invokes `thread.cancel`, THE SYSTEM SHALL stop the turn and terminate the processes it launched in under 500 ms.
- **REQ-AGT-008** · MUST · unwanted — IF a turn reaches `max_steps` (50 by default), the thread's token budget, or the thread's cost cap `router.max_cost_usd_per_thread` where one is set, THEN THE SYSTEM SHALL stop it with `stop_reason = max_steps` or `budget`. The cost cap is checked before every priced call against what the thread has spent, earlier turns included, so a thread overshoots it by one call at most; a `thread.send` to a thread that has reached it answers `BUDGET_EXCEEDED` (delta `2026-10-cost-cap`).
- **REQ-AGT-009** · MUST · state — WHILE a thread is in `ask` mode, THE SYSTEM SHALL expose only `ReadOnly` tools to the model.
- **REQ-AGT-010** · MUST · event — WHEN the user changes a thread's model, THE SYSTEM SHALL use the new model from the next turn on, keeping the full history.
- **REQ-AGT-011** · MUST · ubiquitous — THE SYSTEM SHALL persist every message, tool call, result and approval decision of a thread before sending it to the client, and SHALL stop the turn with `stop_reason = storage_error` when a write fails, without running or announcing what it could not record.
- **REQ-AGT-013** · MUST · state — WHILE a thread is in `auto-edit` mode, THE SYSTEM SHALL allow without approval `WriteFS` tools whose path is inside the thread's **write root** and non-destructive, non-deleting `Exec` commands whose working directory is inside the thread's **write root**, SHALL still request approval (`ask`) for file/directory deletion commands (`rm`, `unlink`, `rmdir`, `os.remove`, `shutil.rmtree`, `.unlink`, …), destructive commands (`REQ-SEC-005`), interactive program input, tainted `Exec` (`REQ-SEC-006`), and `Network` calls, and SHALL request approval (`ask`) with reason `outside_write_root` for `WriteFS` or eligible `Exec` targeting outside the write root.
- **REQ-AGT-014** · MUST · state — WHILE a thread is in `normal` mode (the default), THE SYSTEM SHALL apply `ask` to every tool that is not `ReadOnly`, unless the user has persisted `allow` rules.
- **REQ-AGT-015** · MUST · unwanted — IF `thread.send` arrives with a `client_msg_id` already processed in the same thread, THEN THE SYSTEM SHALL reply with the original `turn_id` and `message_id` without creating a new turn or running any tool again.
- **REQ-AGT-016** · MUST · state — WHILE a thread has finished a turn that no client has viewed, THE SYSTEM SHALL expose its attention state as `done`, and SHALL change it to `idle` when a client focuses the thread.
- **REQ-AGT-017** · MUST · event — WHEN the daemon starts after a shutdown, THE SYSTEM SHALL restore every thread with its full message history, mark interrupted turns `stopped`, and accept `thread.send` on them without losing previous context.
- **REQ-AGT-018** · MUST · ubiquitous — THE SYSTEM SHALL restrict `fetch_url` to the `http` and `https` schemes, a 10 s timeout and 2 MiB of body, SHALL refuse to connect to loopback, link-local or private address ranges, directly or through a redirect, and SHALL mark the result as untrusted content.
- **REQ-AGT-012** · SHOULD · event — WHEN `edit_file` or `write_file` requires approval, THE SYSTEM SHOULD include the unified diff of the proposed change in `approval.requested`.

### 6.4 Context (CTX)

- **REQ-CTX-001** · MUST · event — WHEN a turn's prompt is assembled, THE SYSTEM SHALL include the rules files `AGENTS.md`, `CLAUDE.md`, `WARP.md` and `CRUSH.md` (and their `.local.md` variants), searched from the repo root down to the thread's cwd. Precedence is by depth — the file closest to the cwd wins — and, at equal depth, `AGENTS.md` → `CLAUDE.md` → `WARP.md` → `CRUSH.md`, with each `.local.md` above its own file.
- **REQ-CTX-002** · MUST · event — WHEN a message includes `@file`, `@directory` or `@block:<id>` attachments, THE SYSTEM SHALL add their content: file text, directory listing or the block's plain text.
- **REQ-CTX-003** · MUST · state — WHILE the thread's cwd is inside a git repository, THE SYSTEM SHALL include the current branch, `git status --short` and `git diff --stat` in the context, bounded, and without running any command the repository's configuration names.
- **REQ-CTX-004** · MUST · unwanted — IF the estimated context exceeds the model window minus the response reserve, THEN THE SYSTEM SHALL compact the history with a summary before sending and record the `context.compacted` event.
- **REQ-CTX-005** · MUST · unwanted — IF an attachment exceeds 256 KiB, THEN THE SYSTEM SHALL truncate it and state in the context how many bytes were omitted.

### 6.5 Models (LLM)

- **REQ-LLM-001** · MUST · ubiquitous — THE SYSTEM SHALL support local (`ollama`, `openai-compat`, `lmstudio`, `llamacpp`, `yzma`) and native remote (`anthropic`, `openai`, `google`, `xai`, `openrouter`) model providers behind its `llm.Provider` port, with provider-specific wire protocols and authentication headers (`Authorization: Bearer`, `x-api-key` + `anthropic-version`, `x-goog-api-key`) and zero plaintext credentials in configuration.
- **REQ-LLM-002** · MUST · event — WHEN the daemon starts, or a client invokes `model.list` with `refresh = true`, THE SYSTEM SHALL discover the models of every configured provider (`/v1/models`, `/api/tags`) and update the catalog.
- **REQ-LLM-003** · MUST · unwanted — IF a provider replies 429 or 5xx, or does not deliver the first token within `first_token_timeout` (30 s remote, 120 s local), before the first token reaches the caller, THEN THE SYSTEM SHALL try the next candidate of the task class and record the failure in `usage`.
- **REQ-LLM-004** · MUST · optional — WHERE `router.offline = true`, THE SYSTEM SHALL discard every remote candidate and, if no local one remains, reply `PROVIDER_UNAVAILABLE`.
- **REQ-LLM-005** · MUST · ubiquitous — THE SYSTEM SHALL record, for every model call made to a provider, the input tokens, output tokens, time to first token and cost in micro-USD.
- **REQ-LLM-006** · MUST · ubiquitous — THE SYSTEM SHALL send Ollama the model's configured `num_ctx` in every request.
- **REQ-LLM-007** · SHOULD · ubiquitous — THE SYSTEM SHOULD include configuration presets for the Hugging Face router (`https://router.huggingface.co/v1`) and for a self-hosted OmniRoute instance.
- **REQ-LLM-008** · COULD · ubiquitous — THE SYSTEM MAY run an embedded model through yzma for the `fast` class. Superseded in F2 by REQ-LLM-009 (`specs/prd/umbral-f2.md`), a MUST for the `fast` class.
- **REQ-LLM-010** · MUST · ubiquitous — THE SYSTEM SHALL provide first-class adapters for `anthropic` (`/v1/messages`, prompt caching, `/v1/models` discovery), `openai` (native Chat Completions and optional Responses API, `organization`/`project`, `/v1/models` discovery), `google` (Gemini Developer API via `x-goog-api-key` and Vertex AI / Google OAuth via Bearer token, `/v1beta/models` discovery), and `xai` (Grok, defaulting to `https://api.x.ai/v1`, `/v1/models` discovery), each routing every outbound HTTP call through secret redaction and `egress_log` (Art. 4) and injecting per-request credentials through a dynamic `TokenSource`.

### 6.6 Security (SEC)

- **REQ-SEC-001** · MUST · ubiquitous — THE SYSTEM SHALL apply the redaction rules to all content before sending it to a provider, replacing every match with `[REDACTED:<rule>]`. The rules are prefix patterns (`sk-`, `ghp_`, `AKIA`, PEM blocks, JWT) plus a generic detector that only fires on strings of at least 23 characters with entropy ≥ 4.5 bits per character (a string's own entropy cannot reach 4.5 bits below 23 characters). The thresholds are necessary, not sufficient: Umbral's type-prefixed ids and identifier-shaped tokens are left alone. The generic detector is a backstop whose recall depends on length — about 98 % of random 40-character keys, 70 % at 32 and 5 % at 24 — and known formats are the named rules' job (delta `2026-09-redaction-thresholds`).
- **REQ-SEC-002** · MUST · event — WHEN a request is sent to a remote provider, or a tool sends one off the machine (`fetch_url`), THE SYSTEM SHALL record in `egress_log` the destination host, bytes sent, SHA-256 of the payload, provider and thread.
- **REQ-SEC-003** · MUST · unwanted — IF a socket connection does not present the valid local token in `system.hello`, THEN THE SYSTEM SHALL reply `UNAUTHORIZED` and close the connection.
- **REQ-SEC-004** · MUST · unwanted — IF the configuration contains a plaintext API key, THEN THE SYSTEM SHALL reject that provider entry and indicate that `keyring:<path>` must be used.
- **REQ-SEC-005** · MUST · ubiquitous — THE SYSTEM SHALL require approval for commands matching the destructive-pattern list (`rm -rf`, `git push --force`, `mkfs`, `dd of=`, `kubectl delete`, …), regardless of `allow` rules and the thread mode. A command line the system cannot read statically — a word built at run time, a script read from stdin, or a line it cannot parse — SHALL count as matching the list (delta `2026-10-shell-parser`). A file write the agent asks for — a `WriteFS` tool action, Umbral's own or a hosted agent's — into Umbral's configuration directory, the one holding `config.toml`, `models.toml` and the rule overrides, SHALL count as a match too; what a command writes there is bounded by the command's own decision and, for a hosted agent, by the sandbox.
- **REQ-SEC-006** · MUST · state — WHILE a turn's context contains content marked as untrusted (results from `fetch_url`, from MCP servers with `trust = untrusted`, or from `skill_load` — the skill descriptions in the catalog are not in this list, because they are capped at 256 characters, shown to the user at install and listed by `umb skill list`; delta `2026-09-skills-cli`), THE SYSTEM SHALL require approval for tools with risk `Exec` and `Network`. An MCP server's tool names, descriptions and input schemas never reach a turn while the server is untrusted: its tools are offered only once the user has seen them and trusted the server, and only while their digest is the one the user trusted. A trusted server whose tools change is untrusted again, and the user is alerted (delta `2026-12-mcp-trust-pin`).
- **REQ-SEC-007** · MUST · ubiquitous — THE SYSTEM SHALL create the socket with permissions `0600` in `$XDG_RUNTIME_DIR/umbral/`.
- **REQ-SEC-008** · MUST · unwanted — IF the operating system keyring is unavailable when the daemon starts (headless Linux without Secret Service, locked keychain), THEN THE SYSTEM SHALL start without aborting, disable the providers whose credential is `keyring:<path>`, mark their models `health = down` with reason `keyring_unavailable`, and show that reason in `umb status`.
- **REQ-SEC-009** · MUST · event — WHEN a client invokes `policy.explain` with a candidate action, THE SYSTEM SHALL return the resulting decision and the ordered trace of the rules evaluated (destructive pattern, `deny` rule, taint, thread mode, `allow` rule, mode default), naming the rule that decided.
- **REQ-SEC-010** · MUST · optional — WHERE the rule override directory `$XDG_CONFIG_HOME/umbral/rules/` contains valid files, THE SYSTEM SHALL load the redaction rules and destructive patterns from it, SHALL add them to the rules in force and apply them first, SHALL never let them remove a rule built into the binary or carried by a verified bundle — not even one of the same name — and SHALL ignore invalid files with a warning without falling back to an empty rule set.
- **REQ-SEC-011** · MUST · optional — WHERE `[update] rules_check = true` (disabled by default), THE SYSTEM SHALL fetch the rule bundle from the configured URL, verify its Ed25519 signature against a key in the trust store, verify that its version is strictly greater than the installed one, record the request in `egress_log`, and apply it only when every check passes; it SHALL never override the local rule directory.
- **REQ-SEC-012** · MUST · optional — WHERE the keyring is unavailable and `[secrets] allow_env = true`, THE SYSTEM SHALL accept `env:<VAR>` as a credential source, SHALL report the affected providers as `degraded` with reason `env_secret` in `umb status`, and SHALL never write the value to logs, traces or `egress_log`.
- **REQ-SEC-013** · MUST · unwanted — IF a bundle arrives unsigned, with an unknown key, with an invalid signature or with a version lower than or equal to the installed one, THEN THE SYSTEM SHALL discard it, keep the rules in force, record the reason in `egress_log` and notify the user; it SHALL NOT retry that bundle.
- **REQ-SEC-014** · MUST · event — WHEN the user manages the trust store (`umb rules key add|list|remove|rotate`), THE SYSTEM SHALL show the key's SHA-256 fingerprint and require explicit confirmation before adding or rotating, SHALL refuse to remove the last valid key unless `--force` is given, and SHALL record every change with its timestamp.
- **REQ-SEC-015** · MUST · unwanted — IF the trust store ends up without a valid key, or three consecutive verifications fail, THEN THE SYSTEM SHALL disable remote updates (fail closed), keep working with the rules in force, and require a manual `umb rules key add` to re-enable them.
- **REQ-SEC-016** · MUST · event — WHEN the user invokes `umb rules rollback` or `umb rules reset`, THE SYSTEM SHALL return to the previous verified bundle, or to the rules built into the binary, without network access and without needing a valid key, keeping the local override directory untouched.
- **REQ-SEC-017** · MUST · unwanted — IF a connection has not completed `system.hello` within 5 s of being accepted, THEN THE SYSTEM SHALL reply `UNAUTHORIZED` with a null id and close the connection, whatever the connection sent in the meantime.
- **REQ-SEC-018** · MUST · unwanted — IF a JSON-RPC notification arrives before the handshake, or a `system.hello` without an `id` or with a null `id` arrives at any time, THEN THE SYSTEM SHALL reply `UNAUTHORIZED` with a null id and close the connection, without comparing any token it carries.
- **REQ-SEC-019** · MUST · event — WHEN the user sets or removes a provider API key or OAuth token bundle through Umbral's `auth.*` surface, THE SYSTEM SHALL persist and delete the secret exclusively in the OS keyring (`keyring.Set`/`Delete`), SHALL never persist raw secrets or OAuth tokens to SQLite, `models.toml`, or logs, SHALL redact `xai-` keys alongside Anthropic, OpenAI, Google, and JWT credentials, and SHALL refuse all `auth.*` RPC methods from hosted agent peers (`REQ-ORC-004`).
- **REQ-SEC-020** · MUST · event — WHEN a provider is configured with OAuth 2.0 (`[providers.oauth]` supporting `preset = "google" | "openrouter" | "custom"`, PKCE loopback `127.0.0.1:0` callback, and RFC 8628 Device Code), THE SYSTEM SHALL execute login and single-flight token refresh inside `umbrald`, SHALL store the resulting token bundle (or OpenRouter API key) exclusively in the OS keyring, SHALL record every non-loopback OAuth token exchange and refresh request in `egress_log` with credentials redacted (fail-closed), and SHALL refuse OAuth login and token refresh when `router.offline = true` (Art. 4).
- **REQ-SEC-021** · MUST · ubiquitous — THE SYSTEM SHALL configure outbound TLS transports (model providers, remote rule-bundle fetcher, `fetch_url`, and telemetry exporters) with a minimum of TLS 1.2 and explicit `CurvePreferences` prioritizing NIST FIPS 203 hybrid post-quantum key exchange (`X25519MLKEM768`) before classical curves (`X25519`, `P-256`, `P-384`), and SHALL expose a helper to detect whether a negotiated connection used a post-quantum hybrid group.
- **REQ-SEC-022** · MUST · event — WHEN signing or verifying rule bundles (`rulesign` and `security/domain.VerifyBundle`), THE SYSTEM SHALL support hybrid post-quantum `ed25519+mldsa65` (Ed25519 + NIST FIPS 204 ML-DSA-65) keys alongside existing `Ed25519` keys, SHALL require **both** the classical and ML-DSA-65 signatures to verify over the exact bundle bytes (AND-combiner) for any hybrid key, and SHALL reject tampered, missing, or mismatched hybrid signatures with `invalid_signature`.
- **REQ-SEC-023** · MUST · ubiquitous — THE SYSTEM SHALL provide algorithm-agile, constant-time integrity digest computation and verification supporting `sha256:` (FIPS 180-4), `sha3-256:` (FIPS 202), and `sha3-512:` (FIPS 202), and SHALL reject unprefixed, malformed, or unsupported digest algorithms.
- **REQ-SEC-024** · MUST · event — WHEN sealing or opening post-quantum encrypted envelopes at rest, THE SYSTEM SHALL combine classical `X25519` and NIST FIPS 203 `ML-KEM-768` shared secrets via a domain-separated `SHA3-256` KDF to key `AES-256-GCM` with authenticated additional data (AAD), failing closed on any ciphertext, key-encapsulation, or AAD tampering.
- **REQ-SEC-025** · MUST · unwanted — IF an agent `WriteFS` action targets any path inside Umbral's resolved configuration directory (`$XDG_CONFIG_HOME/umbral`), data directory (`$XDG_DATA_HOME/umbral` holding `umbral.db`), runtime directory (`$XDG_RUNTIME_DIR/umbral` holding sockets and auth token), or sensitive home credential directories (`$HOME/.ssh`, `$HOME/.gnupg`) — including via symlink or relative traversal — THEN THE SYSTEM SHALL treat the write as a protected-write floor asking in every mode (`normal`, `auto-edit`, and `full-auto`, even when `WriteRoot` is `$HOME`), SHALL never permit remembering it as `always`, and SHALL honor any matching `deny` rule (delta `2026-12-home-cwd-and-state-floor`, Security Audit Pass 2 surface #2).
- **REQ-SEC-026** · MUST · state — WHILE a `full-auto` shell or hosted ACP agent runs inside a kernel sandbox profile, THE SYSTEM SHALL exclude Umbral's runtime directory (`$XDG_RUNTIME_DIR/umbral` holding `umbral.sock`, `handoff.sock`, and `token`) from readable and writable sandbox paths and SHALL scrub `UMBRAL_SOCKET` and `UMBRAL_TOKEN` from the confined child environment (delta `2026-12-security-audit-pass2`, surface #3).
- **REQ-SEC-027** · MUST · unwanted — IF an agent `WriteFS` operation targets Git control files (`.git/` internals including `.git/config`, `.git/hooks/*`, `.git/HEAD`, `.git/info/*`, a worktree `.git` pointer target, or `.gitmodules`), THEN THE SYSTEM SHALL treat the write as a destructive floor requiring explicit interactive approval in every mode (`auto-edit` and `full-auto` included) and SHALL never permit remembering it as `always` (delta `2026-12-security-audit-pass2`, surface #12).
- **REQ-SEC-028** · MUST · event — WHEN `umbrald` invokes `git` during `thread.create` or `worktree.create` against any repository path, THE SYSTEM SHALL pass defensive overrides (`-c core.hooksPath=/dev/null`, `-c core.fsmonitor=false`, `-c protocol.file.allow=never`, `-c credential.helper=`, and disabled clean/smudge filters) so an attacker- or agent-modified `.git/config` cannot execute arbitrary commands (delta `2026-12-security-audit-pass2`, surface #14).
- **REQ-SEC-029** · MUST · unwanted — IF a hosted ACP thread is created without an isolated worktree, THEN THE SYSTEM SHALL refuse `full-auto` mode, SHALL keep filesystem/exec actions mediated by approval policy, and SHALL surface the exact confinement disclosure (`REQ-SBX-006`) (delta `2026-12-security-audit-pass2`, surface #5).
- **REQ-SEC-030** · MUST · unwanted — IF an authenticated RPC peer invokes `pane.report_state`, `pane.release_state`, `pane.report_metadata`, `notification.show`, or `agent.explain`, THEN THE SYSTEM SHALL enforce per-`client_kind` scope and bind `agent-terminal` peers strictly to their own owning pane/session, rejecting cross-pane spoofing with `PERMISSION_DENIED` and sanitizing all reported fields (delta `2026-12-security-audit-pass2`, surface #4).
- **REQ-SEC-031** · MUST · event — WHEN an `agent-terminal` peer submits attachments via `thread.send`, THE SYSTEM SHALL enforce strict count and byte bounds, SHALL refuse file-reference attachments targeting Umbral state/config paths or paths outside the thread's workspace/CWD, and SHALL mark the turn tainted (delta `2026-12-security-audit-pass2`, surface #6).
- **REQ-SEC-032** · MUST · unwanted — IF `pane.split`, `tab.create`, `workspace.create`, `session.create`, or `plugin.run` receives caller-supplied `env` or `cwd` containing NUL bytes, malformed env keys, or loader/shell-injection variables (`LD_PRELOAD`, `LD_LIBRARY_PATH`, `DYLD_*`, `BASH_ENV`, `ENV`, `ZDOTDIR`, `NODE_OPTIONS`, `PYTHONPATH`, `IFS`), THEN THE SYSTEM SHALL validate and reject unsafe entries with `VALIDATION_ERROR` (delta `2026-12-security-audit-pass2`, surface #11).
- **REQ-SEC-033** · MUST · event — WHEN an MCP tool call is evaluated by `security.Decide()` or rendered for approval, THE SYSTEM SHALL produce a deterministic canonical summary of tool name and arguments with ANSI, C0/C1 control, and Unicode bidi override runes stripped and bounded in length (delta `2026-12-security-audit-pass2`, surface #13).
- **REQ-SEC-034** · MUST · event — WHEN terminal block metadata (`command`, `cwd`, `exit_code`) or `run_command` output is placed into an agent turn's context, THE SYSTEM SHALL strip control/bidi spoof sequences and wrap untrusted output in explicit non-instruction delimiters (delta `2026-12-security-audit-pass2`, surface #9).
- **REQ-SEC-035** · MUST · event — WHEN `umb` renders human-readable text output (non-`--json`) for blocks, threads, workspaces, waits, or policy rules to a terminal, THE SYSTEM SHALL strip ANSI/CSI/OSC escape sequences, C0/C1 control characters, and Unicode bidi override runes (delta `2026-12-security-audit-pass2`, surface #1).
- **REQ-SEC-036** · MUST · state — WHILE `umbrald` serves IPC on Windows, THE SYSTEM SHALL construct main and handoff named pipes with an owner-only SID DACL (`FILE_FLAG_FIRST_PIPE_INSTANCE`), SHALL verify connecting client SIDs before serving RPC frames, and SHALL prevent handle inheritance into ConPTY child processes (delta `2026-12-security-audit-pass2`, surface #7).
- **REQ-SEC-037** · MUST · event — WHEN `umbrald` loads or reloads `config.toml`, `models.toml`, or `agents/*.toml`, THE SYSTEM SHALL enforce bounded file sizes, SHALL reject symlinks escaping the configuration directory, SHALL reject group/world-writable config files on Unix (`mode & 0o022 != 0`), and SHALL preserve the last known-good configuration atomically on reload failure (delta `2026-12-security-audit-pass2`, surface #8).
- **REQ-SEC-038** · MUST · event — WHEN the OpenRouter adapter fetches models or routes requests and persists its model catalog cache, THE SYSTEM SHALL enforce HTTPS with `PQCTLSConfig()`, SHALL strip `Authorization` on cross-origin HTTP redirects, SHALL bound catalog payload sizes, SHALL sanitize model metadata, and SHALL write cache files atomically with `0o600` permissions (delta `2026-12-security-audit-pass2`, surface #10).

### 6.7 MCP

- **REQ-MCP-001** · MUST · event — WHEN an MCP server is configured (stdio or streamable HTTP), THE SYSTEM SHALL connect it and expose its tools to the model with the prefix `mcp_<server>_<tool>`.
- **REQ-MCP-002** · MUST · event — WHEN a server added with `mcp.server.add` during a thread is trusted by the user (`mcp.server.trust`, REQ-SEC-006), THE SYSTEM SHALL offer its tools from the next turn on without restarting the thread.
- **REQ-MCP-003** · MUST · unwanted — IF an MCP server crashes or does not respond within 10 s, THEN THE SYSTEM SHALL mark it `unavailable`, return an error to pending tool calls and retry the connection with exponential backoff (1, 2, 4, 8 and 16 s, at most 5 attempts; only a connection up for a minute resets the count — delta `2026-10-mcp-client`).
- **REQ-MCP-004** · MUST · ubiquitous — THE SYSTEM SHALL apply the `ask` policy to MCP tools by default, unless there are explicit per-server or per-tool rules. Only a trusted server's tools are offered at all (REQ-SEC-006).

### 6.8 CLI and TUI

- **REQ-CLI-001** · MUST · event — WHEN `umb ai "<prompt>"` runs with data on stdin, THE SYSTEM SHALL create an ephemeral thread in `ask` mode with stdin as an attachment (at most 1 MiB) and stream the response to stdout.
- **REQ-CLI-002** · MUST · event — WHEN `umb block last --json` runs, THE SYSTEM SHALL print the last closed block of the current session as JSON, following the API `Block` schema. The current session is the one named by `UMBRAL_SESSION_ID`, the variable the daemon injects into every managed pane (REQ-INT-001). WHERE that variable is absent, because the command was run outside a managed pane, THE SYSTEM SHALL print the last closed block of the whole history instead, which is what "the last thing that ran" means to someone in a plain terminal; THE SYSTEM SHALL NOT fail for want of a session.
- **REQ-CLI-004** · MUST · ubiquitous — THE SYSTEM SHALL use these exit codes in `umb`, so that a script can tell the three outcomes apart: `0` the command answered, `1` the daemon reported an error or the request was rejected, `69` (`EX_UNAVAILABLE`) the daemon is unavailable and could not be started. A command whose output could not be written SHALL exit `1` rather than `0`, except when the failure is a closed pipe, which is what `| head` does deliberately.
- **REQ-CLI-003** · MUST · unwanted — IF the daemon is not running, THEN `umb` SHALL try to start it and, if that fails within 3 s, exit with code 69 and an actionable message.
- **REQ-CLI-005** · MUST · event — WHEN `umb workspace`, `umb tab`, `umb pane` or `umb layout` runs with one of the subcommands the daemon serves, THE SYSTEM SHALL invoke the JSON-RPC method of the same name and print its result, addressing workspaces, tabs and panes by the public identifiers of REQ-WS-002 given as positional arguments, so that the addressing surface that Art. 6's exception is justified by exists. THE SYSTEM SHALL print the daemon's answer as JSON WHERE `--json` is given, and SHALL use the exit codes of REQ-CLI-004.
- **REQ-CLI-006** · MUST · event — WHEN `umb layout export --json` runs, THE SYSTEM SHALL write the layout to stdout in the form `umb layout apply` consumes, and WHEN `umb layout apply --from <file>` runs, THE SYSTEM SHALL read the layout from that file, or from stdin WHERE the file is `-`, so that a script reproduces a tab in another workspace through a pipe and without a shared filesystem location.
- **REQ-CLI-007** · MUST · event — WHEN `umb limits set --max-message <size>` runs, THE SYSTEM SHALL validate the size, persist it as `[api] max_message_bytes` and apply it to connections opened afterwards, leaving the file untouched on an invalid value; and WHEN any `umb` command receives `RESULT_TOO_LARGE`, it SHALL exit 1 naming the size, the limit and the command that raises it.
- **REQ-CLI-008** · MUST · event — WHEN `umb mcp add`, `umb mcp list` or `umb mcp remove` runs, THE SYSTEM SHALL invoke the `mcp.server.*` method of the same name and print its result, in JSON with `--json`, with REQ-CLI-004's exit codes; a server added this way is always `untrusted`, and a plaintext `--env` value SHALL be refused before anything is sent.
- **REQ-CLI-009** · MUST · event — WHEN `umb thread create`, `send`, `wait`, `get` or `cancel` runs, THE SYSTEM SHALL invoke the `thread.*` method of the same name and print the value the next step of a script needs — the thread id, the turn id and, with `--wait`, its final state, the state a wait answered, the messages — in JSON with `--json`, with REQ-CLI-004's exit codes, so that a script drives a thread and waits on it without polling (US-008); a wait that reaches its timeout SHALL exit `1` naming the state it last observed.
- **REQ-CLI-010** · MUST · event — WHEN `umb auth set-key`, `umb auth login`, `umb auth status`, `umb auth logout`, `umb provider list`, `umb provider test`, `umb model list`, `umb model route`, or `umb config reload` runs, THE SYSTEM SHALL invoke the corresponding daemon RPC (`auth.*`, `provider.test`, `model.*`, `config.reload`), SHALL read secrets only from a no-echo TTY prompt or `--stdin` (never as a positional CLI argument), SHALL never print raw secrets or OAuth tokens, and SHALL follow `REQ-CLI-004` JSON and exit-code conventions.
- **REQ-TUI-001** · MUST · ubiquitous — THE SYSTEM SHALL provide in the TUI tabs, splits, jumping between blocks and an agent panel with pending approvals.
- **REQ-TUI-002** · MUST · event — WHEN the user presses the mode shortcut (`ctrl+space` by default), the TUI SHALL toggle input between shell and agent.
- **REQ-TUI-003** · MUST · event — WHEN the user picks "attach to agent" on a block, the TUI SHALL open the agent panel with `@block:<id>` preloaded in the input.
- **REQ-TUI-004** · MUST · state — WHILE the agent panel is open, THE SYSTEM SHALL show the configured MCP servers with their current state and the installed skills with whether they are enabled, and, for each turn, which MCP tools were called and which skills were loaded.
- **REQ-TUI-005** · MUST · event — WHEN the user toggles the Providers & Auth view inside the Bubble Tea v2 TUI agent panel (`alt+p`), THE SYSTEM SHALL list configured providers with live auth status and expiry over `tui/ports.Daemon`, SHALL support masked API key entry (`k`), OAuth login (`l`) with URL/user-code display, polling, and cancellation (`c`), live provider testing (`t`), credential removal / logout (`d`), and live config reload (`r`), and SHALL never render raw API keys or OAuth tokens in `View()`.

### 6.9 Workspaces, tabs and panes (WS)

- **REQ-WS-001** · MUST · event — WHEN a client invokes `workspace.create`, THE SYSTEM SHALL create the workspace together with its first tab and its root pane, and return the three records in a single response.
- **REQ-WS-002** · MUST · ubiquitous — THE SYSTEM SHALL address workspaces, tabs and panes with public identifiers of the form `w<n>`, `w<n>:t<m>` and `w<n>:p<m>`, unique and stable within a session while the object exists.
- **REQ-WS-003** · MUST · event — WHEN a client invokes `pane.split` with a direction and a ratio, THE SYSTEM SHALL create the new pane in that position, attach a terminal session to it and return the resulting pane and layout.
- **REQ-WS-004** · MUST · event — WHEN a client invokes `layout.export`, THE SYSTEM SHALL return the tab layout as a binary tree of pane and split nodes including each pane's label, cwd and launch command.
- **REQ-WS-005** · MUST · event — WHEN a client invokes `layout.apply` with such a tree, THE SYSTEM SHALL create a tab that reproduces the structure, labels, cwd and commands, and the env when the client asks for it (REQ-TERM-011), and SHALL state in the response that live processes and scrollback are not reproduced, and that the env was not applied when it was dropped.
- **REQ-WS-006** · MUST · state — WHILE a workspace contains panes or threads, THE SYSTEM SHALL expose a rollup state equal to the most urgent state among them, in the order `blocked` > `working` > `done` > `idle` > `unknown`. A workspace with no panes or threads reports `idle`, and `unknown` propagates only when every child is `unknown` — so `unknown` is one of the five values a client must render, not an internal placeholder.
- **REQ-WS-007** · MUST · unwanted — IF a pane is moved to another workspace, THEN THE SYSTEM SHALL assign it a new public identifier, keep the previous identifier resolvable as an alias for the life of that terminal, and emit `pane.moved` instead of a close/create pair.

### 6.10 Protocol and clients (API)

- **REQ-API-001** · MUST · event — WHEN a client invokes `session.snapshot`, THE SYSTEM SHALL return the focused workspace, tab and thread, the workspace, tab, pane and thread records, the layout of each tab, and the `seq` of the last notification included in that snapshot.
- **REQ-API-002** · MUST · ubiquitous — THE SYSTEM SHALL number every notification with a `seq` that is monotonic per daemon run and shared by every connection, so that a client that subscribed before requesting its snapshot can discard the events already contained in it. The number lives in the notification's envelope and is distinct from `session.output`'s per-session `seq`, which anchors bytes to a screen (API Spec §1, §6).
- **REQ-API-003** · MUST · unwanted — IF a client invokes a method name that this daemon version does not know, THEN THE SYSTEM SHALL reply `METHOD_NOT_FOUND` and keep the connection and every other capability usable. IF the name is known but its capability is switched off in this build, THEN THE SYSTEM SHALL reply `NOT_IMPLEMENTED` under the same guarantee (API Spec §9).
- **REQ-API-004** · MUST · ubiquitous — THE SYSTEM SHALL be able to print the JSON Schema of the protocol built into the binary, covering requests, responses, errors and notifications, so that clients and tests can validate against it. The comparison against the API Spec is blocking for method names, required parameters and error codes, and non-blocking for descriptions and added optional fields.
- **REQ-API-005** · MUST · unwanted — IF a response or a notification would exceed the connection's frame limit, THEN THE SYSTEM SHALL NOT write it: a response SHALL be replaced by `RESULT_TOO_LARGE` carrying its size and the limit, with the connection kept open; a notification by `limits.notification_dropped` under the same `seq`; and `block.get` SHALL instead shorten its output to fit and report the omitted bytes in `output_response_truncated_bytes`.
- **REQ-API-006** · MUST · unwanted — IF a client stops reading its connection, THEN THE SYSTEM SHALL keep delivering notifications to every other client without delay, and SHALL close that client's connection once it is more than the per-client queue limit (API Spec §8) of control notifications behind, rather than drop any of them.

### 6.11 Automation and waits (AUT)

- **REQ-AUT-001** · MUST · event — WHEN a client invokes `thread.wait` with one or more target states, THE SYSTEM SHALL pin the thread's current turn and return as soon as that pinned turn reaches one of those states, without a replacement turn satisfying the wait.
- **REQ-AUT-002** · MUST · unwanted — IF `thread.send` is invoked with `wait` on a thread that is already `awaiting_approval`, THEN THE SYSTEM SHALL return `THREAD_BLOCKED` without persisting the message and without starting the wait.
- **REQ-AUT-003** · MUST · event — WHEN a client invokes `block.wait_output` with a regular expression, THE SYSTEM SHALL evaluate the pane's recent output line by line and return the first matching line with its block.
- **REQ-AUT-004** · MUST · unwanted — IF a wait reaches its timeout, THEN THE SYSTEM SHALL return `TIMEOUT` including the last observed state, and SHALL NOT resend the prompt or retry the operation.

- **REQ-AUT-005** · MUST · unwanted — IF a connection exceeds the limit of concurrent waits, THEN THE SYSTEM SHALL reject the new wait with `VALIDATION_ERROR` naming the limit; IF a `source` exceeds the report rate, THEN THE SYSTEM SHALL reply `ok` and discard the report. In neither case SHALL it close the connection or affect other sources.
- **REQ-AUT-006** · MUST · event — WHEN a client invokes `wait.list`, THE SYSTEM SHALL return every active wait with its identifier, owning connection, target thread or block, target states, age and whether it is marked stalled.
- **REQ-AUT-007** · MUST · event — WHEN a client invokes `wait.cancel`, THE SYSTEM SHALL end that wait with `CANCELLED` for whoever is waiting, without touching the turn, the process or the pane it was observing.
- **REQ-AUT-008** · MUST · unwanted — IF a running turn produces no model event, tool call or output for the stall window (120 s for local models, 30 s for remote ones, configurable), THEN THE SYSTEM SHALL mark it `stalled`, notify it and expose it in `wait.list` and `thread.list`, without cancelling it: the user decides between resuming and cancelling.

### 6.12 Integrations and external state (INT)

- **REQ-INT-001** · MUST · ubiquitous — THE SYSTEM SHALL inject `UMBRAL_ENV=1`, `UMBRAL_SOCKET_PATH`, `UMBRAL_BIN_PATH`, `UMBRAL_WORKSPACE_ID`, `UMBRAL_TAB_ID`, `UMBRAL_PANE_ID` and `UMBRAL_SESSION_ID` into every process it launches in a pane, and its own variables SHALL take precedence over caller-supplied values.
- **REQ-INT-002** · MUST · event — WHEN an external process invokes `pane.report_state` with a stable `source`, THE SYSTEM SHALL record that semantic state for the pane and use it for rollups, waits and notifications.
- **REQ-INT-003** · MUST · unwanted — IF a report from the same `source` arrives with a sequence number lower than or equal to the last accepted one, THEN THE SYSTEM SHALL accept the request and discard the update.
- **REQ-INT-004** · MUST · ubiquitous — THE SYSTEM SHALL keep display metadata (title, displayed name, state labels and tokens with TTL) separate from semantic state, and metadata SHALL never alter waits, rollups or notifications.
- **REQ-INT-005** · MUST · event — WHEN a `source` invokes `pane.release_state`, THE SYSTEM SHALL drop that source's authority over the pane and fall back to its own detection.

- **REQ-INT-006** · MUST · unwanted — IF an external `source` tries to report state for a pane that hosts a thread of Umbral's own agent, THEN THE SYSTEM SHALL reply `PERMISSION_DENIED` and keep its own authority; that pane accepts display metadata only.

### 6.13 Notifications (NTF)

- **REQ-NTF-001** · MUST · event — WHEN a component requests a notification, THE SYSTEM SHALL normalize the text (strip control characters, collapse whitespace, cap the title at 80 and the body at 240 characters), deliver it to the foreground client and return a typed reason among `shown`, `disabled`, `rate_limited` and `no_client`.
- **REQ-NTF-002** · MUST · unwanted — IF one `source` requests more than 5 notifications within 60 s, THEN THE SYSTEM SHALL discard the excess and return `rate_limited` without blocking other sources.

### 6.14 Packaging and identity (PKG)

Folded from `changes/_archive/2026-09-visual-identity/`. REQ-PKG-004, REQ-PKG-005, REQ-PKG-007
and REQ-PKG-008 depend on the desktop client or on a release channel this MVP does not have, and
live in `specs/prd/umbral-f2.md` §6.8 (finding A-12); their IDs stay reserved here. REQ-PKG-009
is from delta `2026-11-signed-releases`, and REQ-PKG-010 … REQ-PKG-016 are from ratified delta
`2026-12-distribution-packages` (release 0.1.0 multi-platform distribution, splitting headless
`umbral` CLI/TUI and `umbral-desktop` on Linux and macOS).

- **REQ-PKG-001** · MUST · ubiquitous — THE SYSTEM SHALL install its icon in the `hicolor` theme with the name `io.github.ecrespo.Umbral`, in `scalable/apps` (SVG) and as PNG at 16, 22, 24, 32, 48, 64, 128, 256 and 512 px, plus `symbolic/apps/io.github.ecrespo.Umbral-symbolic.svg`.
- **REQ-PKG-002** · MUST · ubiquitous — THE SYSTEM SHALL install `io.github.ecrespo.Umbral.desktop` with `Icon=io.github.ecrespo.Umbral` and `StartupWMClass=io.github.ecrespo.Umbral`, and that file SHALL pass `desktop-file-validate` without errors.
- **REQ-PKG-003** · MUST · optional — WHERE only the TUI is distributed (release 0.1), the `.desktop` file SHALL use `Exec=umbral-tui` with `Terminal=true`.
- **REQ-PKG-006** · MUST · unwanted — IF a build pipeline tries to regenerate `icon.ico` or `icons.icns` from a single PNG, THEN the build SHALL use the kit's files and fail if their SHA-256 differ from `assets/branding/umbral-icons/CHECKSUMS.sha256`.
- **REQ-PKG-009** · MUST · event — WHEN a release is tagged, THE SYSTEM's pipeline SHALL publish each package with a SHA-256 checksum, a Sigstore build-provenance attestation bound to the workflow and the tag, and a CycloneDX SBOM of the module graph.
- **REQ-PKG-010** · MUST · ubiquitous — THE SYSTEM's `.deb` distribution SHALL ship separate `umbral` (headless daemon + CLI + TUI + `systemd --user` unit) and `umbral-desktop` (pure-Go Fyne v2 declaring standard OpenGL/X11/Wayland runtime libraries, zero WebKitGTK) packages that install cleanly and pass daemon startup and icon-cache smoke verification on both **Debian stable** (Debian 12/13) and **Ubuntu LTS** (24.04 / 26.04), built against a glibc baseline compatible with the oldest supported Debian/Ubuntu release.
- **REQ-PKG-011** · MUST · ubiquitous — THE SYSTEM SHALL provide reproducible Fedora `.rpm` packages (`x86_64`), split into `umbral` (headless daemon + CLI + TUI, `hicolor` icons, `.desktop`, disabled `/usr/lib/systemd/user/umbrald.service`, `glibc` and `libffi` dependencies, `Recommends: git`) and `umbral-desktop` (pure-Go Fyne v2 declaring standard OpenGL/X11/Wayland runtime libraries, zero WebKitGTK), passing clean Fedora container install and daemon smoke verification.
- **REQ-PKG-012** · MUST · ubiquitous — THE SYSTEM SHALL provide a Flatpak manifest (`io.github.ecrespo.Umbral.yml`), AppStream metainfo (`io.github.ecrespo.Umbral.metainfo.xml`), and build pipeline producing a `.flatpak` desktop bundle (`x86_64`) carrying `REQ-PKG-001`/`002`/`006` assets and documenting the exact host-execution and sandbox boundary (`flatpak-spawn --host` vs. in-sandbox execution and Landlock/seccomp availability) without hiding degraded confinement.
- **REQ-PKG-013** · MUST · ubiquitous — THE SYSTEM SHALL provide a `snap/snapcraft.yaml` definition and verification check producing a `.snap` package (`amd64`) bundling `umbrald`, `umb`, `umbral-tui`, and `umbral-desktop`, desktop integration, and `REQ-PKG-001`/`006` assets under `confinement: classic`.
- **REQ-PKG-014** · MUST · ubiquitous — THE SYSTEM SHALL provide a self-contained Linux `x86_64` AppImage (`Umbral-<version>-x86_64.AppImage`) bundling `umbrald`, `umb`, `umbral-tui`, `umbral-desktop`, `libffi`, `io.github.ecrespo.Umbral.desktop`, and `REQ-PKG-001`/`006` icons, with an `AppRun` entrypoint supporting both interactive desktop/TUI launch and CLI dispatch (`umb` / `umbrald` / `umbral-tui`), verified via extraction checks and a clean container smoke test without system package installation.
- **REQ-PKG-015** · MUST · ubiquitous — THE SYSTEM SHALL provide a Windows `x86_64` installer (`Umbral-<version>-windows-amd64-setup.exe`) bundling `umbrald.exe`, `umb.exe`, `umbral-tui.exe`, and `umbral-desktop.exe` (with the embedded multi-size `umbral.ico` of `REQ-PKG-005`), defaulting to per-user installation (`%LOCALAPPDATA%\Programs\Umbral`, no elevation required), updating user `PATH`, creating Start Menu shortcuts, and registering clean uninstallation — with **no WebView2 Runtime dependency**.
- **REQ-PKG-016** · MUST · ubiquitous — THE SYSTEM SHALL split macOS `arm64` distribution into the headless CLI/TUI archive (`umbral-<version>-darwin-arm64.tar.gz`) and a desktop disk image (`Umbral-<version>-darwin-arm64.dmg`) containing `Umbral.app` (bundle identifier `io.github.ecrespo.Umbral`, bundling the desktop client, embedded `umbrald`/`umb`/`umbral-tui`, `Info.plist`, `icons.icns` / `Assets.car` per `REQ-PKG-006`/`007`, and the `launchd` agent template) alongside an `/Applications` symlink, passing `hdiutil verify`, `plutil -lint`, icon checksum checks, and launch smoke verification.
- **REQ-PKG-017** · MUST · ubiquitous — THE SYSTEM SHALL extend the release packaging and verification matrix of `REQ-PKG-009` … `REQ-PKG-016` across native multi-architecture targets: **Linux `arm64` (`aarch64`)** (`.deb`, `.rpm`, `.flatpak`, `.snap`, `.AppImage`, and `.tar.gz`), **macOS Intel (`amd64`)** (`.tar.gz` and `.dmg`), and **Windows `arm64`** (`Umbral-<version>-windows-arm64-setup.exe` with `ArchitecturesAllowed=arm64` and `rsrc_windows_arm64.syso`), verifying every package on its native GitHub-hosted runner and publishing all 22 packages with `SHA256SUMS`, Sigstore build provenance, and CycloneDX SBOM attestations (delta `2026-12-multiarch-packaging`).

### 6.15 Observability (OBS)

- **REQ-OBS-001** · MUST · event — WHEN a turn runs, THE SYSTEM SHALL emit an OTel trace with one span per model call and one per tool, with the GenAI attributes for model, provider and tokens.
- **REQ-OBS-002** · MUST · ubiquitous — THE SYSTEM SHALL expose the metric `umbral_tool_calls_invalid_total` labeled by model.
- **REQ-OBS-004** · MUST · ubiquitous — THE SYSTEM SHALL expose the metrics `umbral_waits_active`, `umbral_waits_stalled_total`, `umbral_reports_rate_limited_total` and `umbral_rule_updates_rejected_total`, labelled by reason where applicable.
- **REQ-OBS-003** · SHOULD · optional — WHERE `otel.endpoint` is configured, THE SYSTEM SHOULD export traces through OTLP.
- **REQ-OBS-005** · MUST · ubiquitous — THE SYSTEM SHALL report, per daemon run, the frame limit, the largest frame read and written, the frames refused in each direction and the frames written above 75 % of their limit, through `system.status` and `limits.get`, and SHALL log every refusal with its method and size and without its content.
- **REQ-OBS-006** · MUST · event — WHEN a client invokes `usage.summary` (via RPC, `umb usage [--period today|7d|30d|all] [--json]`, `umbral-tui` `alt+u`, or the `Usage` tab in `umbral-desktop`), THE SYSTEM SHALL aggregate `in_tokens`, `out_tokens`, `cost_micro_usd`, and call counts from the SQLite `usage` table grouped by `provider` and by `(provider, model_id)` over the requested window (`today`, `7d`, `30d`, `all`) without introducing new schema migrations (delta `2026-12-ux-usage-themes-i18n`).

### 6.16 Skills (SKL)

Skills are text bundles the user installs locally for **Umbral's own agent**; they load no code into the product, which is what separates them from the plugins §5.2 defers to F2 (delta `2026-09-skills-cli`).

- **REQ-SKL-001** · MUST · event — WHEN `umb skill install <path>` runs with a local directory or `.tar.gz` that passes the bundle checks, THE SYSTEM SHALL show its manifest and digest, ask for confirmation on a terminal or require `--yes` otherwise, and install exactly the bundle whose digest was shown, without executing any of its content.
- **REQ-SKL-002** · MUST · unwanted — IF a bundle breaks a check, its digest changed after inspection, or a skill with its name is installed and `--replace` was not given, THEN THE SYSTEM SHALL refuse it with `VALIDATION_ERROR` or `CONFLICT` naming the reason and leave the store and the stored copies unchanged.
- **REQ-SKL-003** · MUST · event — WHEN `umb skill list`, `show`, `enable`, `disable` or `remove` runs, THE SYSTEM SHALL invoke the `skill.*` method of the same name and print its result, in JSON with `--json`, with the exit codes of REQ-CLI-004.
- **REQ-SKL-004** · MUST · event — WHEN a turn's prompt is assembled, THE SYSTEM SHALL include the name and the first 256 characters of the description of every enabled skill, at most 64, and SHALL include a skill's body or files only when the agent calls `skill_load`.
- **REQ-SKL-005** · MUST · ubiquitous — THE SYSTEM SHALL treat `skill_load` output as untrusted content for REQ-SEC-006, run nothing from a skill except through `run_command` under the policy engine, and let no skill change a policy, an approval or the tool registry.
- **REQ-SKL-006** · MUST · unwanted — IF the source of `umb skill install` is not a local path, THEN THE SYSTEM SHALL refuse it with `VALIDATION_ERROR`, until signed skill bundles are specified (Art. 5).
- **REQ-SKL-007** · MUST · event — WHEN a skill is installed, replaced, enabled, disabled or removed while a thread exists, THE SYSTEM SHALL reflect the change from that thread's next turn on, without restarting the thread.
- **REQ-SKL-008** · MUST · ubiquitous — THE SYSTEM SHALL embed curated first-party Umbral base skills (`Origin: "builtin"`) inside `umbrald` via `go:embed` without writing mutable copies to disk, SHALL expose them alongside user-installed skills in `skill.list`, `skill.get`, `skill_load`, Desktop `Skills`, and TUI `alt+e`, SHALL persist user enable/disable toggles across restarts and refuse `skill.remove` on unshadowed built-ins with `VALIDATION_ERROR`, and SHALL set `Tainted: false` in `skill_load` strictly for compile-time embedded `builtin` skills while keeping `Tainted: true` for all user-installed skills and `security.Decide()` mandatory for every tool call (delta `2026-12-builtin-umbral-skills`).
- **REQ-SKL-009** · MUST · event — WHEN the user runs `umb skill export-builtins <dest> [--force] [--json]` (offline-capable without a daemon) or invokes `/skill <name>` from Desktop `/ Actions` or the TUI composer, THE SYSTEM SHALL export valid Agent Skills (`SKILL.md` + `references/`) readable by external agents or queue a skill-directed prompt without bypassing `REQ-SKL-005` (`security.Decide()`).
- **REQ-SKL-010** · MUST · ubiquitous — THE SYSTEM SHALL validate every embedded first-party Umbral base skill at test time through the same `ReadBundleFS` / `BundleBuilder` rules used for user installs (valid YAML frontmatter, name/description bounds, size and entry caps, zero symlinks, and complete internal reference targets).

## 7. Non-Functional Requirements

### Performance

Reference hardware: the automated gate runs on the CI runner (GitHub `ubuntu-latest`, 4 vCPU) and
manual validation runs on a ThinkPad P14s Gen 6 AMD. If the runner cannot reach a number, the gate
threshold is adjusted and the laptop figure stays as the product target, with both written down
(finding A-08).

- `session.create` < 300 ms p95 (REQ-TERM-001).
- Latency added by the daemon < 5 ms p95 (REQ-TERM-006).
- `block.search` < 200 ms p95 with 100,000 blocks (REQ-BLK-006).
- Idle daemon memory < 80 MiB with 5 sessions and no embedded model loaded.

### Security
- Local `0600` socket with a per-installation token (REQ-SEC-003, REQ-SEC-007).
- Secrets only in the keyring (REQ-SEC-004).
- Explicit consent for side effects (Art. 5).

### Availability
- A client crash does not affect sessions or threads.
- A daemon crash keeps closed blocks and thread history (SQLite WAL); live PTYs are lost in the MVP (durability across daemon restarts: F2).

### Portability
- Linux x86_64/arm64 (Wayland vs. X11 is irrelevant for the TUI) and macOS arm64.

### Observability
- Traces per turn, JSON logs with `trace_id`, usage metrics per provider (REQ-OBS-*).

## 8. Constraints and Dependencies

### Technical Constraints
- Stack fixed by the constitution (Go, libghostty, SQLite, JSON-RPC).
- libghostty-vt does not promise API stability: it is isolated behind the `Emulator` port and pinned.
- Building libghostty with cgo requires native builds per platform.

### Business Constraints
- Licenses: no AGPL code (Warp) or FSL code (Crush) is copied. Apache-2.0/MIT code is reused respecting its notices.

### External Dependencies

| Dependency | Type | Owner | Status | Risk |
|---|---|---|---|---|
| go-libghostty | library (cgo) | Mitchell Hashimoto / Ghostty | active, unstable API | High |
| charm.land/fantasy | library | Charm | active | Medium |
| modelcontextprotocol/go-sdk | library | MCP + Google | stable v1.x | Low |
| Ollama / llama.cpp / LM Studio | local service | third parties | stable | Medium (variable tool calling) |
| OpenRouter, HF router, OmniRoute | remote/self-hosted service | third parties | stable | Low |

## 9. User Stories

### Epic: Fix things without leaving the terminal

**US-001:** As a Tech Lead, I want every command to become a block with its exit code, so I can find and reuse results.
- Criteria: REQ-BLK-001, REQ-BLK-002, REQ-BLK-006, REQ-BLK-007.

**US-002:** As a Tech Lead, I want to attach a failed block to the agent with one action, so I don't have to copy and paste.
- Criteria: REQ-TUI-003, REQ-CTX-002.

**US-003 (reference scenario):** As a Tech Lead, in a Go repo with a broken test, I want to ask "fix it" and approve the diff, so I end with `go test ./...` green **offline**.
- Criteria: REQ-AGT-001…011, REQ-LLM-001, REQ-LLM-004, REQ-SEC-001.

**US-004:** As an SRE, I want to close the window and reopen it without losing my shells, so long-running processes are not interrupted.
- Criteria: REQ-TERM-003, REQ-TERM-004.

**US-005:** As a user, I want to pipe output to the agent from any terminal, so I can use it without the TUI.
- Criteria: REQ-CLI-001.

**US-006:** As a privacy-conscious user, I want to see what left my machine, so I can audit it.
- Criteria: REQ-SEC-001, REQ-SEC-002.

**US-007:** As a Tech Lead running several projects, I want one glance to tell me which workspace needs a decision, so I don't poll every terminal.
- Criteria: REQ-WS-006, REQ-AGT-016, REQ-NTF-001.

**US-008:** As a Tech Lead, I want a script (or another agent) to open a workspace, launch a thread and wait until it finishes or asks something, so I can automate routine work.
- Criteria: REQ-WS-001, REQ-AUT-001, REQ-AUT-002, REQ-API-001.

**US-009:** As an SRE, I want to reopen Umbral after a restart and find my project structure, so I don't rebuild it by hand.
- Criteria: REQ-TERM-009, REQ-AGT-017.

**US-010:** As a security-minded user, I want to ask why a command needed approval, so I can tune my rules with evidence.
- Criteria: REQ-SEC-009, REQ-SEC-010.

## 10. Wireframes / Mockups

TUI as text:

```
┌ tabs: [1 api] [2 infra] ──────────────────────────────────── ollama/gpt-oss:20b ┐
│ ▸ go test ./...                        ✗ exit 1 · 4.2s            [@ attach]      │
│   --- FAIL: TestParse (0.00s)                                                     │
│ ▸ git status                           ✓ exit 0 · 0.1s                            │
├───────────────────────────────── agent · mode auto-edit ──────────────────────────┤
│ Edited parser.go:42 (diff below). Now I want to run the tests…                    │
│ ⚠ Approval: run_command `go test ./...`   [a]pprove  [d]eny  a[l]ways             │
│ > fix it @block:blk_01J9…                                        ctrl+space ⇄ shell│
└───────────────────────────────────────────────────────────────────────────────────┘
```

## 10.1 Glossary

| Term | Definition |
|---|---|
| Workspace | Top-level container, usually one repository or investigation. Owns tabs and panes and exposes a rollup state. |
| Tab | A layout inside a workspace: a binary tree of panes. |
| Pane | A terminal inside a tab. It hosts at most one session at a time. |
| Session | A PTY with its VT emulator state. |
| Write root | The thread's write boundary: the git root of its cwd, or the cwd itself when there is no repository (REQ-AGT-013). Named this way, rather than "workspace", so it is not confused with the structural workspace of the WS area (finding B-09). |
| Attention state | `blocked`, `working`, `done`, `idle`: what the sidebar rolls up and what waits observe. |
| Semantic state vs. metadata | Semantic state drives waits, rollups and notifications; metadata only changes what is displayed. |

## 11. Risks and Mitigations

| Risk | Probability | Impact | Mitigation |
|---|---|---|---|
| Weak tool calling in local models | High | High | Repair (REQ-AGT-006), class fallback (REQ-LLM-003), metric REQ-OBS-002 |
| go-libghostty API changes | Medium | High | `Emulator` port, pinned version, conformance suite |
| Prompt injection from output or web content | Medium | High | Taint (REQ-SEC-006), destructive patterns (REQ-SEC-005) |
| Excessive scope | High | Medium | MVP = F0 + F1; everything else "Out of Scope" |

## 12. Estimated Timeline

| Phase | Estimated duration | Deliverable |
|---|---|---|
| Spec & Design | 1 week | Approved specs + Analyze without CRITICAL findings |
| F0 Core | 4-5 weeks | Daemon + TUI with blocks and scriptable structure |
| F1 Agentic | 6-7 weeks | US-003 scenario offline, thread drivable from scripts |
| Hardening | 1-2 weeks | Release 0.1 (Linux + macOS) |

---

## Constitution check

- **Art. 2:** every MUST REQ has a task and a test in `specs/tasks/`.
- **Art. 4:** REQ-LLM-004, REQ-SEC-001 and REQ-SEC-002 make offline mode and egress auditing verifiable.
- **Art. 5:** REQ-AGT-004/005/009 and REQ-SEC-005/006 cover permissions and sandboxing.
- **Art. 6:** cost in micro-USD (REQ-LLM-005). REQ-WS-002's structural identifiers are the exception the Art. 6 amendment of 2026-09-20 authorises; every other public identifier is a prefixed ULID.
- **Art. 8:** REQ-API-002/003/004 make the contract explicit: sequenced events, a missing method degrades one action instead of the connection, and the schema is published from the binary itself.
- **Art. 4 check on REQ-SEC-011:** remote rule updates are disabled by default, are configured explicitly by the user, and every fetch is recorded in `egress_log`, so offline operation and egress auditing are preserved. No amendment is required.
- **Art. 5 check on REQ-INT-002:** an external report changes the *displayed and awaited* state of a pane; it never grants tool permissions, which keep flowing through the policy engine.
- **Art. 5 (amended 2026-09-20):** REQ-SEC-012 allows `env:<VAR>` only when the keyring is unavailable, the fallback is enabled explicitly and the state is reported as degraded. REQ-SEC-011 and REQ-SEC-013 require a valid signature for any rule material arriving over the network.
- **Requested exception:** Windows is out of the MVP. The constitution sets it from F2, so this is not a violation.

## Change History

| Version | Date | Author | Changes |
|---|---|---|---|
| 1.0 | 2026-09-11 | E. Crespo (assisted draft) | Initial version from ARCHITECTURE v0.1 |
| 1.1 | 2026-09-11 | E. Crespo (assisted draft) | delta `2026-09-analyze-fixes`: REQ-SEC-008 (degraded start without a keyring, A-03) and REQ-AGT-015 (`thread.send` idempotency, A-04) |
| 1.2 | 2026-09-11 | E. Crespo (assisted draft) | delta `2026-09-visual-identity`: §6.10 with REQ-PKG-001, 002, 003 and 006; REQ-PKG-004, 005, 007 and 008 moved to the F2 PRD per finding A-12 |
| 1.3 | 2026-09-11 | E. Crespo (assisted draft) | delta `2026-09-block-lifecycle-decisions`: REQ-BLK-003 gains the late-marker promotion and the one-way rule |
| 1.4 | 2026-09-20 | E. Crespo (assisted draft) | Adds the WS, API, AUT, INT and NTF areas, REQ-TERM-009/010, REQ-AGT-016/017 and REQ-SEC-009/010/011, plus the glossary. Rationale in `docs/adr/ADR-0002-orchestration-surface.md` |
| 1.5 | 2026-09-20 | E. Crespo (assisted draft) | Closes the Analyze findings: folds the two pending deltas (REQ-SEC-008, REQ-AGT-015, PKG area), adds signing and key management (SEC-011/013/014/015/016), the environment fallback (SEC-012), wait monitoring (AUT-005…008), `fetch_url` limits (AGT-018), authority for its own agent (INT-006), metrics (OBS-004), reference hardware and redaction thresholds |
| 1.6 | 2026-09-20 | E. Crespo (assisted draft) | delta `2026-09-art6-structural-ids`: the Constitution check names the Art. 6 exception for structural identifiers (C-05) |
| 1.7 | 2026-09-20 | E. Crespo (assisted draft) | delta `2026-09-cli-surface`: REQ-CLI-002 says what the current session is and what happens without one; REQ-CLI-004 fixes the `umb` exit codes |
| 1.8 | 2026-09-20 | E. Crespo (assisted draft) | delta `2026-09-notification-sequencing`: REQ-API-002 counts per daemon run, shared by every connection, instead of "per session" — a word that in this system already names a PTY |
| 1.9 | 2026-09-20 | E. Crespo (assisted draft) | delta `2026-09-restore-semantics`: REQ-TERM-010 names `$XDG_CONFIG_HOME/umbral/config.toml` as the file the setting lives in, and REQ-TERM-011 states that a restored pane's command is left visible and never run, `layout.apply` included |
| 1.10 | 2026-09-20 | E. Crespo (assisted draft) | delta `2026-09-bootstrap-sweeper`: REQ-TERM-012 — the daemon sweeps the shell bootstrap directories a killed run left in its runtime directory, and creates them there rather than in the shared temporary directory |
| 1.11 | 2026-09-21 | E. Crespo (assisted draft) | delta `2026-09-cli-workspace-surface` (ratified 2026-09-26): REQ-CLI-005 and REQ-CLI-006 — `umb workspace`/`tab`/`pane`/`layout` over the methods of the same name, addressed by the `w<n>` identifiers, and a layout round trip through a pipe. Without them F0 exit criterion 4 cannot be performed and Art. 6's exception cites a command that does not exist |
| 1.12 | 2026-09-26 | E. Crespo (assisted draft) | delta `2026-09-pane-term`: REQ-TERM-013 — every pane gets `TERM=xterm-256color` and `COLORTERM=truecolor` over the daemon's own, under the pane's declared `env`. Without it a daemon started with no terminal gave every shell a dumb one, and the first keystroke at a fresh prompt was lost |
| 1.13 | 2026-09-26 | E. Crespo (assisted draft) | Four deltas ratified together for F1: `2026-09-handshake-hardening` (REQ-SEC-017, REQ-SEC-018), `2026-09-frame-limit-monitoring` (REQ-API-005, REQ-OBS-005, REQ-CLI-007), `2026-09-skills-cli` (§6.16, REQ-SKL-001 to 007; REQ-SEC-006 gains `skill_load` output) and `2026-09-cli-mcp` (REQ-CLI-008, REQ-TUI-004). §5.1's `umb` line also names the workspace tree, true since REQ-CLI-005 |
| 1.14 | 2026-09-27 | E. Crespo (assisted draft) | Ratifies the five deltas of T-F1-02…T-F1-10. `2026-09-redaction-thresholds`: REQ-SEC-001 states the 23-character floor, that the thresholds are necessary and not sufficient, and the generic detector's recall. `2026-09-router-fallback`: REQ-LLM-003 falls back only before the first token reaches the caller; REQ-LLM-005 counts calls made to a provider. `2026-09-builtin-tools`: REQ-SEC-002 covers `fetch_url`; REQ-AGT-018 refuses private ranges on every connection, not only redirects. `provider-config` and `policy-precedence` change no REQ text. |
| 1.15 | 2026-09-27 | E. Crespo (assisted draft) | Ratifies the four deltas of T-F1-11…T-F1-14 (`2026-09-context-assembly`, `2026-09-context-budget`, `2026-09-agent-runtime`, `2026-09-approvals`) and folds their optional sharpenings: REQ-AGT-011 stops the turn with `storage_error` when a write fails (closes Analyze C-01); REQ-CTX-003 is bounded and runs no command the repository's configuration names. |
| 1.16 | 2026-10-01 | E. Crespo (assisted draft) | Ratifies delta `2026-10-tool-call-repair` (T-F1-15): REQ-AGT-006 says what an invalid call is and that the retry is one per invalid call |
| 1.17 | 2026-10-01 | E. Crespo (assisted draft) | Ratifies delta `2026-10-mcp-client` (T-F1-17): REQ-MCP-003 states the backoff and what resets it |
| 1.18 | 2026-10-04 | E. Crespo (assisted draft) | Ratifies delta `2026-10-us003-e2e` (T-F1-21): §4.1 says how "the rate of invalid tool calls after repair" is counted — the calls the one repair did not fix, over every tool call, per model |
| 1.19 | 2026-10-04 | E. Crespo (assisted draft) | Ratifies delta `2026-10-retention` (T-F1-22): REQ-TERM-005 names its one retention exception, an ephemeral thread's agent blocks |
| 1.20 | 2026-10-04 | E. Crespo (assisted draft) | Ratifies delta `2026-10-cost-cap`: REQ-AGT-008 stops a turn at the thread's cost cap too, checked before every priced call, and `thread.send` answers `BUDGET_EXCEEDED` past it |
| 1.21 | 2026-10-22 | E. Crespo (assisted draft) | Ratifies delta `2026-10-cli-thread-wait` (T-F1-38): REQ-CLI-009, `umb thread` over `thread.create`, `send`, `wait`, `get` and `cancel` |
| 1.22 | 2026-10-23 | E. Crespo (assisted draft) | Ratifies delta `2026-10-slow-client-queue` (T-HRD-04): REQ-API-006, a client that stops reading holds up no other and is closed past the queue limit |
| 1.23 | 2026-10-24 | E. Crespo (assisted draft) | Delta `2026-10-shell-parser` (T-HRD-06): REQ-SEC-005 counts a command line the system cannot read statically as matching the destructive list |
| 1.24 | 2026-11-18 | E. Crespo (assisted draft) | Ratifies delta `2026-11-signed-releases` (T-REL-03): REQ-PKG-009, a tagged release publishes each package with a checksum, a Sigstore attestation and an SBOM |
| 1.25 | 2026-12-01 | E. Crespo (assisted draft) | Delta `2026-12-local-rules-add-only` (T-HRD-27, lead L04 of the 2026-11-30 audit): REQ-SEC-010 — the override directory's rules are added and never remove a built-in or bundled rule; REQ-SEC-005 — a `WriteFS` action into Umbral's configuration directory asks as a destructive action |
| 1.26 | 2026-12-01 | E. Crespo (assisted draft) | Delta `2026-12-layout-env-consent` (T-HRD-34, lead L11 of the 2026-11-30 audit): REQ-TERM-011 and REQ-WS-005 — `layout.apply` applies a layout's `env` only with `apply_env`, and says when it dropped it |
| 1.27 | 2026-12-01 | E. Crespo (assisted draft) | Delta `2026-12-mcp-trust-pin` (T-HRD-31, lead L08 of the 2026-11-30 audit): REQ-SEC-006 — an untrusted MCP server's tool metadata never reaches a turn, and the trust is pinned to the tools' digest; REQ-MCP-002 offers a server's tools once it is trusted; REQ-MCP-004 says so |
| 1.28 | 2026-12-02 | E. Crespo (assisted draft) | Ratifies delta `2026-12-distribution-packages` (`T-PKG-09` … `T-PKG-15`): §6.14 gains `REQ-PKG-010` … `REQ-PKG-016` for release 0.1.0 multi-platform packages (Debian/Ubuntu `.deb`, Fedora `.rpm`, Flatpak, Snap, AppImage, Windows `.exe`, macOS `.dmg`) with headless CLI/TUI (`umbral`) separated from `umbral-desktop` on Linux and macOS |
| 1.29 | 2026-12-03 | E. Crespo (assisted draft) | Folds ratified delta `2026-12-desktop-fyne` (`ADR-0003`, `T-FYN-01` … `T-FYN-08`): §6.14 removes the WebView2 Runtime dependency from `REQ-PKG-015` and notes standard OpenGL/X11/Wayland runtime libraries (zero WebKitGTK) for `umbral-desktop` in `REQ-PKG-010`/`011` |
| 1.30 | 2026-12-04 | E. Crespo (assisted draft) | Folds approved delta `2026-12-providers-oauth` (`T-PRV-01` … `T-PRV-07`): §6.5 amends `REQ-LLM-001` and adds `REQ-LLM-010` for native `anthropic`, `openai`, `google`, and `xai` providers; §6.6 adds `REQ-SEC-019` (OS keyring R/W, `xai-` redaction, `userOnly` `auth.*`) and `REQ-SEC-020` (daemon OAuth 2.0 PKCE + Device Code + single-flight refresh); §6.8 adds `REQ-CLI-010` (`umb auth`, `umb provider`, `umb model`, `umb config reload`) |
| 1.31 | 2026-12-04 | E. Crespo (assisted draft) | Folds approved delta `2026-12-acp-agents-auth-ui` (`T-AUI-01` … `T-AUI-06`): §6.8 adds `REQ-TUI-005` (TUI Providers & Auth view via `alt+p` inside agent mode with masked API key input, OAuth login/polling/cancel, provider test, logout/delete, and config reload) |
| 1.32 | 2026-12-05 | E. Crespo (assisted draft) | Folds approved delta `2026-12-post-quantum-crypto` (`T-PQC-01` … `T-PQC-04`): §6.6 adds `REQ-SEC-021` (hybrid TLS `X25519MLKEM768` preference), `REQ-SEC-022` (hybrid `Ed25519 + ML-DSA-65` FIPS 204 offline rule-bundle signatures), `REQ-SEC-023` (algorithm-agile `sha256:`/`sha3-256:`/`sha3-512:` constant-time digests), and `REQ-SEC-024` (hybrid `X25519 + ML-KEM-768` + AES-256-GCM sealed envelope) |
| 1.33 | 2026-12-05 | E. Crespo (assisted draft) | Folds approved delta `2026-12-home-cwd-and-state-floor` (`T-HRD-42`): §6.6 adds `REQ-SEC-025` widening the protected-write floor to cover Umbral's data (`umbral.db`), runtime (sockets/token), and `$HOME/.ssh` / `$HOME/.gnupg` directories alongside `$XDG_CONFIG_HOME/umbral` |
| 1.34 | 2026-12-06 | E. Crespo (assisted draft) | Folds approved delta `2026-12-security-audit-pass2` (`T-HRD-43` … `T-HRD-55`): §6.6 adds `REQ-SEC-026` … `REQ-SEC-038` closing all remaining 13 deferred surfaces of the 2026-11-30 security audit across High, Medium, and Low priority phases |
| 1.35 | 2026-12-07 | E. Crespo (assisted draft) | Folds approved delta `2026-12-multiarch-packaging` (`T-PKG-16` … `T-PKG-19`): §6.14 adds `REQ-PKG-017` expanding native multi-architecture packaging and verification to Linux `arm64`, macOS Intel `amd64`, and Windows `arm64` (22 attested release packages across 6 OS×Arch targets) |

## Approvals

| Role | Name | Date | Status |
|---|---|---|---|
| Product Owner | Ernesto Crespo | | ☐ Pending |
| Tech Lead | Ernesto Crespo | | ☐ Pending |
