# Umbral F2 — the agentic development environment

## Product Requirements Document (PRD)

| Field | Value |
|---|---|
| **Author** | Ernesto Crespo (Tech Lead) · assisted draft |
| **Status** | `RATIFIED` 2026-10-22 by the Tech Lead (PR #32). All slices F2a–F2f (35/35 tasks, including `T-PKG-05` on 2026-12-20) and `DD-034`–`DD-043` folded and implemented |
| **Version** | 0.34 |
| **Date** | 2026-12-13 |
| **Reviewers** | spec-guardian (Analyze and two verify passes); Tech Lead, ratified 2026-10-22 |
| **Source** | `docs/ARCHITECTURE.md` §5.4–5.8 and §10 (F2 ADE row); `specs/prd/umbral-mvp.md` §5.2–5.3; Plan 1.14 §4 |
| **Builds on** | PRD MVP 1.21, API 1.41, Tech 1.55, Data Model 1.23, constitution 1.3 |

---

## 1. Executive Summary

The MVP (F0 + F1) gave Umbral a durable terminal, semantic blocks and **one** agent of its own that
fixes an error offline. F2 turns it into an agentic development environment: **several agents work
at once, each in its own git worktree, one of them a third-party agent (Claude Code, Gemini CLI,
Codex, Goose, OpenCode) hosted through ACP, under the same approvals, audit and traces as Umbral's
own.** Around that core, F2 adds the desktop client, the agent driving interactive programs, the
proactive suggestions of an embedded model, sessions that survive a daemon upgrade and an SSH hop,
Windows, and declarative plugins.

Success is measured by the exit criterion of `docs/ARCHITECTURE.md` §10: **three agents in parallel,
one external through ACP, without interference, with a trace per turn** — offline, with local
models for Umbral's own agents.

F2 is too large for one batch of work. §8 splits it into six slices, each closed by its own
criterion; slice F2a alone meets the phase's exit criterion.

## 2. Context and Problem

### 2.1 Current situation

After F1 a developer can run one Umbral thread per directory. Two threads on the same repository
write the same files; nothing isolates them. A third-party agent started in a pane is an opaque
process: Umbral sees its output and, at best, an external `pane.report_state`, but neither its
permission requests nor its file writes go through Umbral's policy engine or `egress_log`.
`full-auto` mode exists in the policy engine but Art. 5 forbids it outside a sandbox or disposable
worktree, which the MVP does not have.

### 2.2 Problem

The developer who wants to run "Claude Code on the refactor, a local model on the flaky test, and a
second local thread on the docs" today juggles three terminals, three working copies by hand, three
permission models and no shared audit trail.

### 2.3 Opportunity

ACP (agentclientprotocol.com) is the open protocol through which an editor hosts an external agent:
the agent can ask the host to grant permissions, read and write files and create terminals. An ACP
agent still runs its own tools in its own process, and asks only what it is configured to ask (spike
T-F2-00, `docs/spikes/2026-10-acp-opencode.md`). Launched by Umbral with a configuration that makes it
ask before every side effect, a third-party agent sits behind the same policy engine, approval
queue and traces as Umbral's own, without Umbral reimplementing it (Art. 8). What it does not ask —
its reads and its own model calls — is disclosed, not audited.

## 3. Target Users

The two MVP personas, plus:

### Persona 3: Multi-agent developer
- **Description:** uses two or three coding agents a day, local and remote, often on the same repo.
- **Main need:** run them side by side without them overwriting each other, see at a glance which one
  needs a decision, and review each one's diff before it lands.
- **Usage frequency:** daily.
- **Technical level:** high.

## 4. Goals and Success Metrics

| Goal | Metric | Target | Slice |
|---|---|---|---|
| Parallel agents without interference | Reference scenario US-F2-001 (§9): three threads, one ACP, on one repo | 3/3 finish; 0 files changed outside each thread's worktree; each diff merges cleanly or reports its conflict | F2a |
| Every side effect of a hosted agent decided by Umbral | Writes, commands and fetches of an ACP thread performed without a `session/request_permission` decided by Umbral's policy engine, in US-F2-001 | 0 | F2a |
| Traces for every agent | Turns, own or ACP, without an OTel trace | 0 | F2a |
| Interactive programs | US-F2-002: the agent answers a `psql` prompt and a `git rebase -i` editor through `terminal_interact` | ≥ 70 % over 10 runs with `gpt-oss:20b` | F2b |
| Proactive help stays local | Active AI suggestions produced by a remote model | 0 | F2b |
| Upgrades keep work alive | Live panes surviving a daemon upgrade with handoff | 100 % on Linux and macOS, for a daemon no systemd unit runs (a unit is restarted instead, delta `2026-10-service-units`) | F2d |

## 5. Scope

### 5.1 In scope (F2)
- [ ] Worktrees as a daemon primitive: create, list, diff, merge, discard, with provenance.
- [ ] Parallel threads, each with its own worktree as write root, and a concurrency limit.
- [ ] `full-auto` mode, only inside a thread's disposable worktree (Art. 5).
- [ ] ACP client: external agents launched by Umbral with a configuration that makes them ask before every side effect; their permissions, file writes and terminals decided by Umbral's policy engine.
- [ ] Third-party agent detection by declarative manifest, with local override and `umb agent explain`.
- [ ] Policy router: capability filter, local-first / cost / quality policy, per-provider circuit breakers.
- [ ] Full Terminal Use: the `terminal_interact` tool and the input ownership lock with take-over.
- [ ] Embedded model through yzma for the `fast` class.
- [ ] Active AI: one-line suggestions on failed blocks from a local model.
- [ ] Pure-Go Fyne v2 desktop client: panes, blocks, threads, per-hunk diff approval, file tree, MCP digest-pinned trust.
- [ ] Live PTY handoff between daemon versions.
- [ ] Remote daemons over SSH and federation of several machines in one client.
- [ ] Windows: ConPTY, named pipe, PowerShell integration.
- [ ] Plugins with a declarative manifest; pane graphics.
- [ ] The packaging requirements reserved for F2: REQ-PKG-004, 005, 007.

### 5.2 Out of scope (F3 or never)
- Background agents with triggers (cron, webhooks, files, CI) and containers: F3.
- ACP **server** and MCP **server** (Umbral as an agent or tool provider for others): F3.
- WASM plugins, workflows and notebooks: F3.
- Pushing branches or opening pull requests on the user's behalf: F3, with the background agents.
- Session sharing and real-time collaboration: outside the product.

### 5.3 Future considerations
- Semantic code index: **closed and delivered (`Q-F2-07`, `DD-040`, §6.24 `REQ-IDX-001`…`006`)** as a 100% pure-Go local-first hybrid SQLite FTS5 + vector RRF engine (zero CGo).
  otherwise; nothing in F2's exit criterion needs it.

## 6. Functional Requirements (EARS)

Format as in the MVP PRD: **ID** · priority · EARS pattern — criterion. New prefixes: `WT`
(worktrees), `ORC` (parallel threads), `ACP`, `XAG` (third-party agents), `RTR` (router), `FTU`
(Full Terminal Use), `AAI` (Active AI), `DSK` (desktop), `HND` (handoff), `RMT` (remote and
federation), `WIN` (Windows), `PLG` (plugins and graphics), `SBX` (the sandbox, added by delta
`2026-11-sandbox-linux`). Existing prefixes continue their numbering.

### 6.1 Worktrees (WT) — F2a

- **REQ-WT-001** · MUST · event — WHEN a client invokes `worktree.create` for a thread whose cwd is inside a git repository, THE SYSTEM SHALL create a git worktree on a new branch `umbral/<thread_id>` from the repository's current `HEAD` (or the given `base`), under `worktrees/<repo_id>/<thread_id>` beside the daemon's database — `$XDG_DATA_HOME/umbral/worktrees/<repo_id>/<thread_id>` for the default one — outside the repository, so neither the repository's status nor its tools see it; `<repo_id>` is the first 16 hex digits of the SHA-256 of the real path of `git rev-parse --git-common-dir` — and record its repository, base commit, branch, path, thread and creation time.
- **REQ-WT-002** · MUST · state — WHILE a thread has a worktree, THE SYSTEM SHALL use the worktree as the thread's cwd and write root, so that the policy engine treats every write outside it as outside the write root (REQ-AGT-013).
- **REQ-WT-003** · MUST · event — WHEN a client invokes `worktree.diff`, THE SYSTEM SHALL return the unified diff between the worktree's base commit and its working tree, including untracked files, split into files and hunks with stable hunk ids.
- **REQ-WT-004** · MUST · event — WHEN a client invokes `worktree.merge`, THE SYSTEM SHALL squash the worktree's changes into one commit on the branch the worktree was created from, with a generated message the request may replace, in the user's main working copy, running the repository's own commit hooks and signing configuration as `git commit` would, and without checking out any branch. IF the main working copy has uncommitted changes, is on a different branch than the worktree's origin, or is on a detached `HEAD`, THEN THE SYSTEM SHALL refuse with `CONFLICT` and `data.reason` (`dirty`, `other_branch`, `detached`) and change nothing. IF the squash conflicts, THEN THE SYSTEM SHALL abort it, leave both the main working copy and the worktree as they were, and reply `CONFLICT` with `data.reason = conflict` and `data.paths`. THE SYSTEM SHALL run that commit with no terminal (standard input closed, `GIT_TERMINAL_PROMPT=0`) and at most `[worktrees] commit_timeout` (default 60 s); IF a hook rejects the commit, signing fails or asks for a passphrase it cannot get, or the timeout passes, THEN THE SYSTEM SHALL leave both the main working copy and the worktree as they were and reply `CONFLICT` with `data.reason = commit_failed` and the first 4 KiB of git's error output.
- **REQ-WT-005** · MUST · event — WHEN a client invokes `worktree.discard`, THE SYSTEM SHALL require `confirm: true`, remove the worktree directory and its branch, and keep the worktree record with `state = discarded`.
- **REQ-WT-006** · MUST · unwanted — IF a worktree's directory or branch was removed or moved outside Umbral, THEN THE SYSTEM SHALL mark it `state = missing` at the next start or access, and SHALL NOT recreate it or touch any other branch.
- **REQ-WT-007** · MUST · event — WHEN a client closes a group of threads (`worktree.close_group` with a workspace — the threads whose `workspace_id` is that workspace — or a list of threads), THE SYSTEM SHALL report each worktree with its `state` (`active`, `merged`, `discarded`, `missing`) and, for an `active` one, whether it holds changes not merged (`changed`) or none (`clean`), and SHALL discard only the `active` worktrees the request names, so that closing a group never loses an unmerged change silently. A `missing` worktree is reported and has nothing to discard.
- **REQ-WT-008** · MUST · unwanted — IF the target repository is not a git repository, is a bare repository, or its git is older than 2.34, THEN THE SYSTEM SHALL refuse `worktree.create` with `VALIDATION_ERROR` naming the reason, and the thread SHALL keep working without isolation.

### 6.2 Parallel threads (ORC) — F2a

- **REQ-ORC-001** · MUST · ubiquitous — THE SYSTEM SHALL run turns of different threads concurrently, each with its own PTY, write root, approvals and token budget, and SHALL serialize turns only within one thread.
- **REQ-ORC-002** · MUST · unwanted — IF starting a turn would exceed `[agents] max_concurrent_turns` in `config.toml` (default 3), THEN THE SYSTEM SHALL accept `thread.send`, hold the turn with `queued = true` in `thread.get` and attention `working`, and start it when a slot frees, in arrival order. A second `thread.send` to that thread SHALL get `CONFLICT` as for a running turn; `thread.cancel` SHALL drop the held turn with `stop_reason = cancelled`; a held turn interrupted by a daemon stop SHALL be recovered `stopped` like a running one (REQ-AGT-017).
- **REQ-ORC-003** · MUST · state — WHILE several threads are working, THE SYSTEM SHALL show in the TUI's agent panel (and the desktop client) every thread of the workspace (the threads whose `workspace_id` is the focused workspace; `thread.create` takes the workspace, and defaults to the one owning the creating pane) with its attention state, its worktree and its pending approvals, so that the user sees which one needs a decision without opening each.
- **REQ-ORC-004** · MUST · state — WHILE a thread is in `full-auto` mode and its worktree is `active`, THE SYSTEM SHALL allow without approval `WriteFS` tools whose target is inside the worktree and `Exec` tools whose cwd is inside it (Art. 5's disposable worktree), SHALL keep `ask` for `Network` tools, for REQ-SEC-005's destructive list (which counts a command line the system cannot read statically) and under REQ-SEC-006's taint, and SHALL refuse to enter `full-auto` with `VALIDATION_ERROR` for a thread without an active worktree. This applies to an ACP thread's permission requests too (REQ-ACP-003), where an `execute` request's cwd is the one it names or, if none, the agent's session directory. WHEN the worktree leaves `active` (merged, discarded, missing), THE SYSTEM SHALL clear `full-auto`, leaving the thread in the mode it held under it (`ask`, `normal` or `auto-edit`).
- **REQ-ORC-005** · MUST · unwanted — IF two threads' local-model requests compete for one local provider, THEN THE SYSTEM SHALL queue them per provider (a `max_parallel` key in that provider's `[[providers]]` entry of `models.toml`, default 1 for local providers) rather than send them concurrently, and SHALL count queue time separately from `first_token_timeout`.

### 6.3 ACP client (ACP) — F2a

An ACP agent runs its own tools in its own process, and asks the client only what its configuration
makes it ask (spike T-F2-00). So Umbral:
- launches every hosted agent with a configuration that turns each side effect into a
  `session/request_permission`;
- decides those requests with the policy engine;
- discloses what still escapes it.

- **REQ-ACP-001** · MUST · event — WHEN a client creates a thread with `agent = <name>` naming an entry of `[[acp.agents]]` in `config.toml` (command, args, env references), THE SYSTEM SHALL launch that command in the thread's worktree — or, for a thread without one (none was asked for, or REQ-WT-008 refused it), in the thread's directory, which is then its write root — with the environment REQ-ACP-009 defines, complete the ACP `initialize` handshake advertising Umbral's file-system and terminal capabilities, and open an ACP session for the thread.
- **REQ-ACP-002** · MUST · event — WHEN the user sends a message to an ACP thread, THE SYSTEM SHALL forward it as `session/prompt` and map the agent's `session/update` notifications — message and thought chunks, tool calls and their updates — onto the thread's existing notifications and persisted messages, so that an ACP thread is read, waited on and attended like any other (REQ-AGT-011, REQ-AGT-016). Plans and command lists are not mapped in F2. An ACP thread is the level-1 state authority (DD-012) of the pane that owns it, exactly as Umbral's own thread is; its terminals (REQ-ACP-005) are sessions outside the workspace tree.
- **REQ-ACP-003** · MUST · event — WHEN an ACP agent sends `session/request_permission`, THE SYSTEM SHALL decide the action with the policy engine and, for an `ask`, emit `approval.requested` in the same queue as Umbral's own agent:
  - a tool call of kind `edit`, `delete` or `move` is `WriteFS` on its `locations`;
  - `execute` is `Exec` on its command;
  - `fetch` is `Network` on its URL;
  - `read`, `search` and `think` are `ReadOnly`;
  - any other kind is `Exec`, so an unknown kind is never decided more loosely than a command.

  THE SYSTEM SHALL answer the agent with its `allow_once` option for an allow and its `reject_once` option for a deny, and SHALL NEVER select an `allow_always` option. An allowed `fetch` is made by the agent, not by Umbral, so it is recorded on the thread's `tool_calls` row with its URL (REQ-ACP-007) and not in `egress_log` (Art. 4 amendment of 2026-10-22).
- **REQ-ACP-004** · MUST · event — WHEN an ACP agent asks to read or write a file (`fs/read_text_file`, `fs/write_text_file`), THE SYSTEM SHALL decide a write as `WriteFS` and a read inside the write root as `ReadOnly`, SHALL apply `ask` to a read outside the write root, and SHALL perform the operation itself only when allowed. A write to a path that an allowed permission of the same tool call or, lacking a tool call id, of the same turn listed in its `locations` is covered by that decision and is not decided again when that location was allowed by its own decision or is the one the permission's approval showed; any other listed location is decided again when its write arrives. Umbral records each `fs/*` and `terminal/create` request it decides as a `tool_calls` row of its own (`via = acp`), so its approval has a tool call to point at; like every ACP row, it belongs to the turn's assistant message, the one the agent's output is streamed into when the request arrives.
- **REQ-ACP-005** · MUST · event — WHEN an ACP agent asks to create a terminal (`terminal/create`), THE SYSTEM SHALL decide the command as `Exec` (with `ask` for a `cwd` outside the write root), run it in a new session owned by the thread (`owner_thread_id`) as a block with `origin = agent` and `via = acp`, and serve `terminal/output`, `wait_for_exit`, `kill` and `release` from that session. THE SYSTEM SHALL allow at most `[acp] max_terminals` (default 4) per thread and refuse the next one with an ACP error.
- **REQ-ACP-006** · MUST · unwanted — IF an ACP agent's process exits, sends a message that is not valid ACP, or sends no message of any kind for `[acp] silence_timeout` (default 600 s) while no approval of its thread is pending and no request of the agent's to Umbral (`fs/*`, `terminal/*`, a permission) is unanswered or waiting (`terminal/wait_for_exit`), THEN THE SYSTEM SHALL end the turn with `stop_reason = agent_error`, keep the thread and its history, and let the next `thread.send` relaunch the agent.
- **REQ-ACP-007** · MUST · ubiquitous — THE SYSTEM SHALL:
  - record every ACP turn as an OTel trace, with one span per agent tool call and one per mediated request;
  - record each tool call the agent reports in `tool_calls`, with `via = acp`, the risk REQ-ACP-003 maps its kind to, and its `decision`: `allow`, `deny` or `ask` with its approval when Umbral decided it, `unmediated` when the agent ran it without asking (reads, searches);
  - set the thread's `egress_visibility = unobserved` — read `confined` when its agent was launched behind its relay (REQ-SBX-009) in a network the kernel enforces (REQ-SBX-008), as the thread's `network_profile` records at each launch;
  - show the user, when the thread is created, that Umbral does not record the agent's own network traffic (its model calls and anything else its process sends) or its file reads, and that the agent can read the repository's main copy and every other thread's worktree — or, when the thread is confined, what the sandbox keeps from the agent and what it leaves open (REQ-SBX-003, REQ-SBX-005; delta `2026-11-sandbox-linux`, proposed); and, when the thread reads `confined`, that the agent's model calls go through Umbral and are recorded when they leave the machine, that it reaches nothing else over the network but its relay's port and its own — both on any host on Linux, its own reachable from outside the machine on macOS — that a terminal it opens unasked in `full-auto` has no network, and that its file reads are still not recorded (delta `2026-11-model-relay`).
- **REQ-ACP-008** · MUST · event — WHEN the user invokes `thread.cancel` on an ACP thread, THE SYSTEM SHALL send `session/cancel`, terminate the thread's ACP terminals within 500 ms, and terminate the agent process if it has not ended the turn within 5 s.
- **REQ-ACP-009** · MUST · ubiquitous — THE SYSTEM SHALL launch an ACP agent only through a manifest that declares how to make the agent ask before every side effect, and SHALL refuse with `VALIDATION_ERROR` an `[[acp.agents]]` entry whose agent has no such manifest. The manifest:
  - generates a configuration that sets **every** permission the agent has to `ask` — a wildcard where the agent supports one, otherwise the full list. For OpenCode that covers at least `edit`, `bash`, `webfetch`, `websearch`, `external_directory`, `task` and every MCP tool, and the generated configuration declares no MCP servers and no plugins of its own;
  - isolates the agent from configuration Umbral did not write: the process gets its own `HOME` and XDG directories under the daemon's runtime directory, so the user's global agent configuration is not read;
  - names the files through which a repository configures the agent (for OpenCode, `opencode.json`, `opencode.jsonc` and `.opencode/`). IF the launch directory or a directory above it up to the repository's top holds one, THEN THE SYSTEM SHALL refuse to launch, unless the manifest declares a mechanism that overrides it and a test proves that a repository's file setting a permission to `allow` is still asked. Found in the thread's directory before anything is written, the refusal is `thread.create`'s `VALIDATION_ERROR` with `data.reason = project_config`; found only in the worktree just made, the thread and its worktree are kept and `thread.create` answers `agent_unavailable` with `reason = project_config`; found at a later launch, the turn ends `agent_error`.
  - WHERE an entry names a `relay` — a `models.toml` provider — points the agent at the thread's relay (REQ-SBX-009): the endpoint its configuration gives that provider, which must be the provider's base URL or below it (same scheme, host and port, a path below its path), is replaced by the relay's address with its path kept and the relay's token as its key; IF the entry cannot be so pointed, THEN `thread.create` is refused with `VALIDATION_ERROR` and `data.reason = relay` before anything is written. Such an entry names no `env_refs`, so the agent holds no secret of the user's; the manifest gives it a loopback port of its own through its port flag; and where the sandbox enforces a network the agent's profile is a connection to the relay's port and its own and a bind on its own, nothing else (REQ-SBX-008), and a terminal its thread runs unasked in `full-auto` (REQ-SBX-007) has no network. The relay ends with the agent's process, and a restart records every thread's network as `open` until its agent's next launch.

  The process's environment is an allowlist like an MCP stdio server's (Tech §6.1): `PATH`, `LANG` and the isolated `HOME` and XDG variables, a `TMPDIR` of the agent's own under the same root (delta `2026-11-sandbox-linux`), the entry's resolved env references, the generated configuration's location, and the manifest's fixed variables — switches that keep the agent from reaching the network on its own initiative (for OpenCode, `OPENCODE_DISABLE_AUTOUPDATE`, `_DEFAULT_PLUGINS`, `_LSP_DOWNLOAD`, `_MODELS_FETCH` and `_SHARE`), which no env reference names or overrides; no other inherited variable, no secret and no `UMBRAL_*`. An env reference may not name a variable the manifest reserves as the agent's own configuration (for OpenCode, `OPENCODE_*`), which would set a permission around the generated file; such an entry stops the daemon at start. The agent's stderr is discarded, since it can print the credentials its env references carry.
- **REQ-ACP-010** · MUST · ubiquitous — THE SYSTEM SHALL ship built-in ACP hosting manifests for `claude-code`, `codex`, `gemini-cli`, and `grok` (in addition to `opencode`), each enforcing ask-before-side-effect defaults, refusing repository-local agent configuration files (`project_config`), reserving the agent's configuration and credential environment prefixes, disabling self-updates/telemetry/unsolicited network egress, and supporting environment-variable Model Relay routing (`RelayEnv`) with single-port loopback confinement (`Connect: [relayPort]`) when the agent does not bind a server port of its own.

### 6.4 Third-party agents (XAG) — F2a

- **REQ-XAG-001** · MUST · event — WHEN a process in a pane matches a detection manifest (built-ins for `claude-code`, `codex`, `gemini-cli`, `goose`, `grok`, and `opencode`, matching executable name or argv pattern), THE SYSTEM SHALL set the pane's `detected_agent` field to the agent's name and its declared state source (hooks, ACP or none), without deriving any semantic state from it or from the screen: under DD-012 detection labels a pane, and state still comes from the pane's own thread, then external reports, then the shell.
- **REQ-XAG-002** · MUST · optional — WHERE `$XDG_CONFIG_HOME/umbral/agents/*.toml` defines a manifest, THE SYSTEM SHALL load it over the built-in manifests by name, and an invalid file SHALL be skipped whole and reported.
- **REQ-XAG-003** · MUST · event — WHEN a client invokes `agent.explain` for a pane (`umb agent explain <pane>`), THE SYSTEM SHALL return the matched manifest, where it was loaded from, the rule that matched, and the pane's current state authority.

### 6.5 Router (RTR) — F2a

- **REQ-RTR-001** · MUST · ubiquitous — THE SYSTEM SHALL discard, before calling, every candidate that lacks a capability the request needs (tool calling, vision, a context window large enough for the assembled prompt).
- **REQ-RTR-002** · MUST · unwanted — IF a provider fails `[router] breaker_failures` consecutive calls (default 3), THEN THE SYSTEM SHALL open its circuit breaker for `breaker_cooldown` (default 60 s), skip it as a candidate meanwhile, and close it after one successful probe.
- **REQ-RTR-003** · MUST · optional — WHERE `[router] policy` is `local-first`, `cost` or `quality`, THE SYSTEM SHALL order a class's candidates by that policy after REQ-LLM-004 and REQ-SEC-006's hard constraints, and WHEN a client invokes `model.route` with a class and a request shape, THE SYSTEM SHALL return the ordered candidates and why each one was kept or dropped.

### 6.6 Full Terminal Use (FTU) — F2b

- **REQ-FTU-001** · MUST · ubiquitous — THE SYSTEM SHALL offer the agent a `terminal_interact` tool with the actions `send_keys` (keys encoded by the emulator's key encoder), `read_screen` (plain text of the current screen) and `wait_for` (a regex, an idle time or the process's exit, bounded by a timeout), risk `Exec`.
- **REQ-FTU-002** · MUST · state — WHILE the agent owns a pane's input, THE SYSTEM SHALL refuse the user's input with `INPUT_LOCKED` (REQ-TERM-008) except the take-over chord; WHEN the user takes over, THE SYSTEM SHALL move ownership to the user at once and return `taken_over` to the agent's next `terminal_interact` call.
- **REQ-FTU-003** · MUST · unwanted — IF the line the pane's shell would receive when `send_keys` sends Enter — the input assembled across every `send_keys` call since the last Enter — matches the destructive-pattern list, THEN THE SYSTEM SHALL require approval before sending the Enter, like `run_command` (REQ-SEC-005). WHILE a program other than the shell is in the foreground, its input line, assembled the same way, SHALL be matched as text and by the shell parser's patterns, since the shell receives what the program leaves unread, and a match SHALL require approval before the Enter is sent.

### 6.7 Embedded model and Active AI (AAI) — F2b

- **REQ-LLM-009** · MUST · optional — WHERE a provider of `type = "yzma"` is configured with a GGUF path, THE SYSTEM SHALL load it in process and serve the `fast` class with it, without a server and without network. (Supersedes MVP REQ-LLM-008, a COULD.)
- **REQ-AAI-001** · MUST · optional — WHERE `[active_ai] enabled = true` in `config.toml` (default false), WHEN a user's block closes with an exit code other than 0 and 130 (an interrupt), THE SYSTEM SHALL ask a **local** `fast`-class model for a one-line suggestion, one at a time and rate-limited to `[active_ai] per_minute` (default 4), and publish it as `block.suggestion`.
- **REQ-AAI-002** · MUST · event — WHEN the user accepts a suggestion for the pane's last closed block, THE SYSTEM SHALL open a thread with the block attached and the suggestion as the first message's draft, the suggestion attaching nothing of its own, without sending it.
- **REQ-AAI-003** · MUST · unwanted — IF no local `fast` candidate is available, THEN THE SYSTEM SHALL produce no suggestion, and SHALL NEVER send block content to a remote model for Active AI.

### 6.8 Desktop client (DSK) — F2c

- **REQ-DSK-001** · MUST · ubiquitous — THE SYSTEM SHALL provide a **Fyne v2 pure-Go** desktop client that is a thin client of `umbrald` (DD-001): workspaces, tabs, split panes rendered from the daemon's screen state (`vtframe`), blocks, threads, approvals, worktrees, and MCP server trust, using only the published protocol and requiring no embedded browser or OS WebView runtime.
- **REQ-DSK-002** · MUST · event — WHEN an approval carries a diff, or the user opens a worktree's diff, the desktop client SHALL show it per hunk and let the user accept or reject individual hunks; THE SYSTEM SHALL apply only the accepted hunks.
- **REQ-DSK-003** · MUST · ubiquitous — the desktop client SHALL show the thread's worktree as a file tree with changed files marked, and open a file read-only, or editable when the file is inside a worktree.
- **REQ-DSK-004** · MUST · ubiquitous — THE SYSTEM's desktop client SHALL render `vtframe.Frame` terminal screens (styled runs, 256/truecolor foreground and background, cursor position, selection/copy-paste, keyboard input, and resize) natively in Fyne without a WebView, SHALL marshal all asynchronous daemon and frame callbacks onto Fyne's main thread (`fyne.Do`), and SHALL verify every primary view and security flow (terminal roundtrip, per-hunk worktree review + landing warnings, file editor save conflict, and MCP digest-pinned trust) with automated headless Fyne UI tests (`fyne.io/fyne/v2/test`) in addition to the live-daemon `xvfb` window smoke test.
- **REQ-DSK-005** · MUST · event — WHEN the user opens the `Providers` tab in Fyne Desktop (`cmd/umbral-desktop/fyneapp`), THE SYSTEM SHALL list configured providers and their live authentication status through typed `*desktop.Bridge` methods (`auth.status`, `auth.set_key`, `auth.delete_key`, `auth.oauth.start|status|cancel`, `auth.logout`, `provider.test`, `config.reload`), SHALL accept API keys exclusively through masked password inputs, SHALL drive OAuth PKCE/Device Code login with live status polling and cancellation via `fyne.Do`, SHALL never display or log raw secrets, and SHALL preserve `scripts/desktop_imports.sh` boundaries.
- **REQ-DSK-006** · MUST · event — WHEN the user selects a color theme preset (`Umbral Dark`, `Umbral Light`, `High Contrast`, `Nord`, `Solarized Dark`, `Dracula`) or enters a custom hex accent color in Fyne Desktop `Settings`, THE SYSTEM SHALL apply the palette immediately without restarting and SHALL persist it under `[desktop]` in `config.toml` (delta `2026-12-ux-usage-themes-i18n`).
- **REQ-DSK-007** · MUST · event — WHEN the user changes the UI language (`en`, `es`) in Fyne Desktop `Settings`, THE SYSTEM SHALL translate top-bar controls, sidebar labels, tab titles, and settings controls immediately without restarting and SHALL persist `language` under `[desktop]` in `config.toml` (delta `2026-12-ux-usage-themes-i18n`).
- **REQ-DSK-008** · MUST · event — WHEN the user activates the left-sidebar collapse toggle button (`«` / `»`) or shortcut (`Ctrl+B`) in Fyne Desktop, THE SYSTEM SHALL hide or expand the left workspaces/tabs rail immediately so the terminal and agent panes reclaim the full window width, and SHALL persist `sidebar_collapsed` under `[desktop]` in `config.toml` (delta `2026-12-ux-usage-themes-i18n`).
- **REQ-PKG-004** · MUST · event — WHEN the desktop client creates its window, THE SYSTEM SHALL set the Wayland `app_id` and the X11 `WM_CLASS` to `io.github.ecrespo.Umbral`.
- **REQ-PKG-005** · MUST · ubiquitous — THE SYSTEM SHALL embed in the Windows executable an `.ico` with entries at 16, 20, 24, 32, 40, 48, 64 and 256 px, where the 16 and 24 px entries come from the hand-drawn sources.
- **REQ-PKG-007** · MUST · ubiquitous — THE SYSTEM SHALL, on macOS, include an `Assets.car` compiled from `appicon.icon` (Icon Composer) with `CFBundleIconName = appicon`, and a fallback `icons.icns` for macOS ≤ 15.
- **REQ-PKG-008** · SHOULD · ubiquitous — THE SYSTEM SHOULD provide an icon variant for nightly builds, distinguishable at 48 px.

The four `REQ-PKG` requirements above were held in `specs/prd/umbral-f2-desktop.md` since
2026-09-11 (delta `2026-09-visual-identity`, Analyze finding A-12), which this PRD absorbs and
replaces. The kit already carries what they consume: `wails-build/`, `macos/icon-composer-layers/`
and `windows/umbral.ico`. REQ-PKG-007 needs Icon Composer on a Mac, which no CI runner provides,
so its verification is a manual QA step.

### 6.9 Live handoff (HND) — F2d

- **REQ-HND-001** · MUST · event — WHEN a newer `umbrald` is started with `--takeover` against a running daemon of the same protocol major that no turn is running in and that no service manager runs as its unit, THE SYSTEM SHALL transfer every live PTY (file descriptors and child processes), the emulator state and the open blocks to the new daemon, and the old daemon SHALL exit only after the new one confirms; clients SHALL reconnect and resume from a snapshot (REQ-API-001).
- **REQ-HND-002** · MUST · unwanted — IF the handoff fails at any step, THEN THE SYSTEM SHALL keep the old daemon serving with every session intact, and the new daemon SHALL exit with a non-zero status naming the step.

### 6.10 Remote and federation (RMT) — F2d

- **REQ-RMT-001** · MUST · event — WHEN the user adds a remote host (`umb remote add NAME ssh://user@host`), THE SYSTEM SHALL reach the remote `umbrald` over SSH (forwarding its socket, never a TCP port), authenticate with the remote token, and show its workspaces in the client prefixed by the host name.
- **REQ-RMT-002** · MUST · unwanted — IF a remote connection drops, THEN THE SYSTEM SHALL keep the remote sessions alive on the remote daemon, show the host as `disconnected`, reconnect with backoff, and resume every remote pane from a snapshot — independently of every other host.
- **REQ-RMT-003** · MUST · ubiquitous — THE SYSTEM SHALL keep agents, egress and approvals of a remote daemon on that daemon; the local daemon SHALL only relay its protocol, so a remote agent's egress is recorded in the remote `egress_log`.
- **REQ-RMT-004** · MUST · event — WHEN the user adds, discovers (read-only from `~/.ssh/config`), lists, tests, trusts a host key for, or removes a direct SSH host (`ssh.host.*` `userOnly` mutating RPCs, `umb ssh`, Desktop/TUI selector), THE SYSTEM SHALL validate host/user/port/cwd strictly, authenticate exclusively via `ssh-agent` or OS-keyring-protected private keys (never accepting plaintext passwords in URLs or config), verify host keys against `known_hosts` with explicit SHA-256 TOFU confirmation for new hosts, and strictly refuse changed host keys (MITM protection).
- **REQ-RMT-005** · MUST · event — WHEN the user opens a terminal session targeting an `ssh:<name>` direct host (`execution_target`), THE SYSTEM SHALL open an interactive SSH PTY rendered through `libghostty-vt` (`sessions/ports.PTY`) supporting resize, signals, and session recording (`REQ-REC-001`), degrading shell integration cleanly (`integration: none`).
- **REQ-RMT-006** · MUST · event — WHEN an agent thread has `execution_target = ssh:<name>`, THE SYSTEM SHALL route `run_command`, `read_file`, `write_file`, `edit_file`, `list_dir`, `grep`, and `glob` through `tools/ports.TargetExecutor` (`SSHExecutor` using SSH `exec` and pure-Go SFTP) on that remote host, SHALL gate every `WriteFS`/`Exec` call through `security.Decide()` with the destructive-command floor and `[SSH: <host>]` host label shown in approvals, SHALL mark every remote tool result `Tainted: true`, and SHALL record remote executions in `egress_log` (Art. 4, 5).
- **REQ-RMT-007** · MUST · unwanted — IF a thread targets an `ssh_direct` host (`execution_target = ssh:<name>`) and the user attempts to enable `full-auto`, THEN THE SYSTEM SHALL refuse with `VALIDATION_ERROR` because local OS sandbox confinement cannot bound a remote SSH host (Art. 5).
- **REQ-RMT-008** · MUST · event — WHEN the user opens the execution target selector in `umbral-desktop` (`REQ-DSK-011`) or `umbral-tui` (`REQ-TUI-008`), THE SYSTEM SHALL present `This Computer` and `SSH Host` (showing saved hosts, `~/.ssh/config` discovered hosts, and `+ Add SSH Host…`), switch the active composer/session target live, prompt explicit SHA-256 TOFU confirmation on unknown host keys, and display a clear `[SSH: <host>]` badge on the composer and every remote approval prompt.
- **REQ-RMT-009** · MUST · ubiquitous — THE SYSTEM SHALL represent execution targets through a transport-agnostic `ExecutionTarget` value object (`local` | `ssh_direct` | `remote_daemon`) and keep `system.hello` client capability negotiation extensible for future scoped mobile remote-control clients (Android/iPhone) over Zero-Trust transport without weakening local `userOnly` peer-UID guarantees.

### 6.11 Windows (WIN) — F2e

- **REQ-WIN-001** · MUST · ubiquitous — THE SYSTEM SHALL run `umbrald`, `umb` and the clients on Windows 11 x86_64, with PTYs through ConPTY and the protocol over a named pipe whose ACL admits only the current user.
- **REQ-WIN-002** · MUST · ubiquitous — THE SYSTEM SHALL pass the VT conformance suite's MUST cases and the block tests on Windows with PowerShell 7. (Promotes REQ-BLK-008 to MUST on Windows.)
- **REQ-WIN-003** · MUST · ubiquitous — THE SYSTEM SHALL read secrets from the Windows Credential Manager as the keyring (Art. 5).

### 6.12 Plugins and graphics (PLG) — F2f

- **REQ-PLG-001** · MUST · event — WHEN the user installs a plugin (`umb plugin install PATH`), THE SYSTEM SHALL read its declarative manifest — commands, MCP servers, skills, detection manifests, key bindings — show it with its digest, and install exactly that digest after confirmation, executing no plugin code in the daemon (as REQ-SKL-* do for skills).
- **REQ-PLG-002** · MUST · ubiquitous — THE SYSTEM SHALL treat an MCP server a plugin declares as `trust = untrusted` until the user changes it, and a plugin's commands as user commands subject to the policy engine.
  *Reading (delta `2026-10-plugins`, decision 6):* the policy engine decides every way an agent reaches a plugin's command — commands are not offered to the model, `plugin.install|remove|run` are refused to an agent's terminal, `umb plugin install|remove|run` are destructive patterns, and a line the agent types is decided as any other — and, like any command the user launches, one the user runs is not decided.
- **REQ-PLG-003** · SHOULD · optional — WHERE a client advertises the `graphics` capability, THE SYSTEM SHOULD pass Kitty graphics protocol images from a pane to that client, and SHOULD replace them with a placeholder for clients that do not.

### 6.13 The sandbox (SBX) — Hardening

Delta `2026-11-sandbox-linux` (T-HRD-15), proposed. Linux first; macOS is T-HRD-16, `full-auto`
shells T-HRD-17.

- **REQ-SBX-001** · MUST · state — WHILE the sandbox enforces, THE SYSTEM SHALL launch every hosted ACP agent confined before any of the agent's code runs, so that the kernel refuses it a write outside its thread's directory, its isolation root, the device files a shell needs and `[sandbox] write` — nothing of the repository's `.git`, its worktree's own record there included — and refuses it a connection to another process's Unix-domain socket. IF the agent cannot be confined — its directory holds Umbral's data or runtime directory, or lies inside one and is not its own worktree, or its directory or a `[sandbox] write` entry holds or lies inside a `.git` — directory, file or link — found walking up from it, or holds a repository anywhere below it, as a thread made without a worktree in a repository's root, a submodule's checkout or a directory of repositories does, its own worktree aside, or is too large or unreadable to check — THEN THE SYSTEM SHALL not launch it.
- **REQ-SBX-002** · MUST · state — WHILE the sandbox enforces, THE SYSTEM SHALL have the kernel refuse a hosted ACP agent reading or listing Umbral's data directory and runtime directory — the database, the token, the trust store, every other thread's worktree and every other agent's home — and SHALL leave it able to read the repository's main copy.
- **REQ-SBX-003** · MUST · unwanted — IF the system cannot confine a process or `[sandbox] mode = "off"`, THEN THE SYSTEM SHALL launch hosted agents unconfined, report the sandbox's state and the reason in `system.status`, and say on each hosted thread that its agent is unconfined.
- **REQ-SBX-004** · MUST · unwanted — IF a `[sandbox] write` entry is not a clean absolute path, or is, holds or lies inside Umbral's data directory, its runtime directory or a directory the daemon loads code from, THEN THE SYSTEM SHALL refuse to start.
- **REQ-SBX-005** · SHOULD · ubiquitous — THE SYSTEM SHOULD say on each confined thread what the sandbox leaves open: the repository's main copy to read, and the network; and that the agent cannot commit.
- **REQ-SBX-006** · MUST · state — WHILE the sandbox enforces and a thread of Umbral's own agent is in `full-auto` with its worktree `active`, THE SYSTEM SHALL run that thread's commands in a shell confined before any of the shell's code runs, so that the kernel refuses it a write outside the worktree, a directory of its own for temporary files, the device files a shell needs and `[sandbox] write`, and a read of Umbral's data and runtime directories other than its own start-up files; SHALL replace a shell that is not so confined before the thread's next command, and one that is before the next command of a thread that has left `full-auto`; and IF the shell cannot be confined THEN THE SYSTEM SHALL fail the command rather than run it unconfined.
- **REQ-SBX-007** · MUST · state — WHILE the sandbox enforces and a thread hosted by an ACP agent is in `full-auto` with its worktree `active`, THE SYSTEM SHALL start each terminal the agent creates in a shell confined before any of the shell's code runs, so that the kernel refuses it what REQ-SBX-006 refuses a `full-auto` thread's own shell, with a directory for temporary files that no other terminal of the thread can write; and IF the shell cannot be confined THEN THE SYSTEM SHALL refuse the terminal rather than start it unconfined. A hosted thread's terminal in any other mode is not confined: each of its commands is a decision (REQ-ACP-003).
- **REQ-SBX-008** · MUST · optional — WHERE a confined process's profile names a network, THE SYSTEM SHALL have the kernel refuse it every use of the network but TCP on the ports the profile lets it bind and the ports it lets it connect to — on macOS, those ports of the loopback only — so that a datagram, a raw socket and a stream that is not TCP are refused, and SHALL leave it no system service that reaches the network on its behalf; and IF the system cannot enforce a profile's network — the kernel has no rule for it, or the sandbox enforces nothing here — THEN THE SYSTEM SHALL refuse the profile rather than run its process without one. WHERE such a profile lets the process bind a port, THE SYSTEM SHALL let it listen only on a socket bound to a loopback address on one of those ports, so that nothing outside the machine can connect to it: a socket with no bind and one bound to any other address are refused `listen`. The one exception is macOS, accepted by the Tech Lead on 2026-11-21: `sandbox-exec` checks neither the host of a bind nor a connection when it is accepted, so there a listen on every interface on such a port is not refused and a connection from outside the machine reaches it, and a profile that binds is still run rather than refused under the IF clause above, every other use of the network staying refused. On Linux a port the process may connect to is allowed on every host: Landlock names no host.
- **REQ-SBX-009** · MUST · optional — WHERE a hosted agent reaches its model endpoint through Umbral's relay, THE SYSTEM SHALL serve that relay on a loopback address only; SHALL answer only a request that carries the relay's own per-thread token (`Authorization: Bearer`, or `x-api-key` for Anthropic / `x-goog-api-key` for Google schemes); SHALL forward only a `GET` or `POST` that asks for no upgrade, only to the one endpoint the thread's agent is configured for, at that endpoint's path or below it written plainly, stripping agent credentials and injecting the provider's credential via its native header scheme (`x-api-key` + `anthropic-version` for Anthropic API keys, `x-goog-api-key` for Google API keys, or `Authorization: Bearer` for OpenAI/xAI/OpenRouter/OAuth, refreshing OAuth tokens dynamically via `AuthService.Token`) and forwarding only the model protocol headers in the crossing allowlist; SHALL record a request to an endpoint that is not loopback in `egress_log` — its thread, provider, host, and the size and SHA-256 of the request as forwarded but for the key: its method, path and query, the headers that cross and its body — before forwarding it, SHALL forward nothing of it that was not recorded, and SHALL NOT forward one it cannot record; SHALL bound the connections and the requests one relay holds at once; and SHALL stream the endpoint's answer back as it arrives. The body is neither stored nor redacted. A request to a loopback endpoint is not recorded, as Umbral's own are not (Tech Design §4).
- **REQ-SBX-010** · MUST · event — WHEN a thread or tool call explicitly requests on-demand sandboxing (`run_command` with `sandbox = "on"`, or the built-in `sandbox_run` tool), THE SYSTEM SHALL execute the command inside the kernel sandbox (`Landlock+seccomp` on Linux, `Seatbelt` on macOS, or the Windows sandbox adapter) scoped to the target working directory (or an ephemeral isolated directory) with network disabled unless explicitly granted, and SHALL refuse execution fail-closed if confinement was explicitly required and is unavailable (delta `2026-12-config-git-and-ondemand-sandbox`).
- **REQ-SBX-011** · MUST · unwanted — IF an agent turn becomes tainted (`REQ-SEC-006`) while running in `normal` or `auto-edit` mode and the sandbox policy is `"auto"` or `"enforce"`, THEN THE SYSTEM SHALL escalate subsequent `run_command` executions for that turn to the kernel sandbox where available and disclose confinement status in the tool call summary (delta `2026-12-config-git-and-ondemand-sandbox`).
- **REQ-SBX-012** · SHOULD · state — WHILE `umbrald` runs on Windows, THE SYSTEM SHALL provide a Windows process-isolation adapter (`winjob`, Job Object process/memory caps + non-inheritable handles and restricted process controls) and report its exact enforcement capabilities honestly via `system.status` (`REQ-SBX-003`, delta `2026-12-config-git-and-ondemand-sandbox`).
- **REQ-SBX-013** · SHOULD · optional — WHERE `[sandbox.qemu]` configures a QEMU system binary (`qemu-system-x86_64` / `qemu-system-aarch64`) and guest `kernel`/`initrd`, WHEN a caller explicitly requests hypervisor VM isolation (`sandbox_run` with `isolation = "vm"`), THE SYSTEM SHALL execute the command inside an ephemeral QEMU MicroVM (`-accel kvm` on Linux, `-accel hvf` on macOS, `-accel whpx` on Windows, or explicit `tcg` fallback) with `-net none` and only the scoped working directory mounted (never Umbral's data/runtime directories or host `$HOME`), and SHALL fail closed when `isolation = "vm"` is explicitly requested while QEMU or guest images are unavailable (delta `2026-12-config-git-and-ondemand-sandbox`).

### 6.14 Local configuration versioning (CFG) — Hardening

Delta `2026-12-config-git-and-ondemand-sandbox` (`T-CFG-01` … `T-CFG-03`). Strictly local — zero Git remotes, zero push/fetch/pull, and zero network traffic (Art. 4).

- **REQ-CFG-001** · MUST · event — WHEN `umbrald` starts or persists a validated change to `config.toml`, `models.toml`, `rules/`, or `agents/`, THE SYSTEM SHALL record an atomic **local-only** Git commit in the user's Umbral configuration directory using a pure-Go Git engine (`github.com/go-git/go-git/v5`), with **no remotes and zero network/push capability**, staging only allowlisted config files after verifying the active redactor detects zero secrets.
- **REQ-CFG-002** · MUST · event — WHEN a client invokes `config.history`, `config.diff`, `config.snapshot`, or `config.rollback` (via JSON-RPC, `umb config log|diff|snapshot|rollback`, or Desktop `Settings`), THE SYSTEM SHALL list local revisions, render unified diffs, create named snapshots, or atomically restore a prior validated revision and reload live configuration; `config.rollback` SHALL be `userOnly` (`PERMISSION_DENIED` from `agent-terminal` peers).
- **REQ-CFG-003** · MUST · event — WHEN Umbral's own agent inspects or proposes configuration changes via built-in tools (`config_history`, `config_diff`, `config_propose_change`), THE SYSTEM SHALL allow read-only inspection, SHALL route every mutation through `security.Decide()` with `AllowAlways = false` (`REQ-SEC-025`), SHALL validate the resulting TOML before writing, and SHALL record before/after local Git snapshots so the user can roll back cleanly.

### 6.15 Multi-root workspaces & multimodal context (MW) — Hardening

Delta `2026-12-multi-root-workspaces-and-multimodal-context` (`T-MW-01` … `T-MW-09`).

- **REQ-WS-009** · MUST · event — WHEN the user adds, lists, removes, clears, or authorizes write access on context items of a workspace (`workspace.context.list|add|remove|clear|set_write_approved`), THE SYSTEM SHALL persist multiple attached items (`kind` in `folder`, `file`, `image`) per workspace in SQLite (`workspace_context`, migration `0017`) with an explicit per-folder `write_approved` flag defaulting to `false` (read-only until individually approved 1-by-1 by the user), SHALL allow a workspace to hold multiple independent repository folders anywhere on disk without locking threads to a single fixed `cwd`, and SHALL mark mutating methods (`add`, `remove`, `clear`, `set_write_approved`) as `userOnly` (`PERMISSION_DENIED` from `agent-terminal` peers).
- **REQ-WS-010** · MUST · unwanted — IF `workspace.context.add` targets a non-existent path, a path reaching Umbral's protected config/data/runtime directories or `$HOME/.ssh`/`$HOME/.gnupg` (`REQ-SEC-025`), or the filesystem root `/`, THEN THE SYSTEM SHALL refuse the request with `VALIDATION_ERROR` and store nothing.
- **REQ-WS-011** · MUST · ubiquitous — WHILE a thread belongs to a workspace with attached `folder` roots, THE SYSTEM SHALL pass only the folders with `write_approved = true` (plus the thread's own `cwd`/worktree) as `WriteRoots` to `security.Decide()` (keeping unapproved attached folders read-only so writes/execs inside them still ask), SHALL enforce `ProtectedWrites` (`REQ-SEC-025`) and `GitControlFile` (`REQ-SEC-027`) floors across every root, and SHALL allow `run_command` to accept an optional `cwd` targeting any attached root so one thread can inspect, update dependencies, edit code, and run tests across multiple repositories.
- **REQ-CTX-006** · MUST · event — WHEN a workspace has attached folders, files, or images, THE SYSTEM SHALL inject a bounded `<workspace_roots>` manifest (path, write-approval status, git branch/dirty state, detected ecosystems such as Go/Node/Python/Rust) and workspace-level attachments into every turn of threads in that workspace, keeping text attachments bounded and redacted (`REQ-CTX-005`, `REQ-SEC-001`).
- **REQ-CTX-007** · MUST · event — WHEN a message or workspace attaches an `image` (`kind = "image"`), THE SYSTEM SHALL validate its MIME type via magic-byte sniffing (`image/png`, `image/jpeg`, `image/webp`, `image/gif` only), SHALL enforce strict size and count bounds (at most 10 MiB per image and 4 images per turn; at most 16 MiB decoded total), and SHALL reject SVG, unsupported binaries, or symlinks escaping allowed paths with `VALIDATION_ERROR`.
- **REQ-LLM-011** · MUST · event — WHEN a turn carries one or more image attachments, THE SYSTEM SHALL set `Request.Vision = true`, SHALL encode images as native multimodal `FilePart`s across Fantasy providers (`anthropic`, `openai`, `google`, `xai`, `openrouter`) and `images[]` in `ollama`, SHALL respect `router.offline`, and SHALL fail clearly (`PROVIDER_UNAVAILABLE` / `no_vision`) if no vision-capable model is available rather than silently dropping the images.
- **REQ-DSK-009** · MUST · event — WHEN the user opens the `+` ("Add Context") control in `umbral-desktop`'s thread composer, THE SYSTEM SHALL present options to attach Files, Folders (Repositories), Images, Mentions (`@`), and Quick Actions (`/`) using native file/folder pickers, SHALL prompt for explicit 1-by-1 write approval whenever a folder is added, and SHALL display active workspace folders and pending message attachments as removable chips (`×`) above the prompt without locking the user to a single fixed CWD.
- **REQ-TUI-006** · MUST · event — WHEN the user presses `ctrl+a` (Add Context) in `umbral-tui`'s agent panel, THE SYSTEM SHALL open an interactive context attachment overlay allowing the user to add/remove workspace Folders (with explicit 1-by-1 write approval), Files, Images, and Blocks, SHALL render attached workspace roots and pending message attachments as a visible chip strip above the prompt input, and SHALL send attached files/folders/images cleanly on `Enter`.

### 6.16 Application metadata & About views (ABT) — Hardening

Delta `2026-12-about-and-appinfo` (`T-ABT-01`, `T-ABT-02`).

- **REQ-DSK-010** · MUST · event — WHEN the user clicks the Umbral brand logo or brand label in the top `StatusBar` of `umbral-desktop`, THE SYSTEM SHALL display a localized (`en`/`es`) About dialog sourced from `internal/appinfo` (via `internal/desktop`) showing the application icon, name, resolved version/commit, copyright (`Copyright © 2026 Ernesto Crespo`), license (`Apache-2.0`), developer (`Ernesto Crespo`), clickable contact and repository links (`ecrespo@gmail.com`, `https://github.com/ecrespo/umbral`), and a copy-diagnostics action, without requiring network access.
- **REQ-TUI-007** · MUST · event — WHEN the user presses `alt+i` or submits `/about` in `umbral-tui`, THE SYSTEM SHALL open an About overlay sourced from `internal/appinfo` displaying the Umbral banner, version/commit, copyright, `Apache-2.0` license, developer, and contact links, dismissible via `Esc` or `q`.
- **REQ-CLI-011** · MUST · event — WHEN the user runs `umb about [--json]`, THE SYSTEM SHALL print canonical application metadata (name, version, commit, copyright, license, developer, contact, repository) from `internal/appinfo` in human-readable text or JSON without changing `umb version`'s single-line version output contract.

### 6.17 Terminal & agent session recording (REC) — Hardening

Delta `2026-12-session-recording` (`T-REC-01` … `T-REC-06`).

- **REQ-REC-001** · MUST · event — WHEN the user starts a session recording (`recording.start`, Desktop `REC`, TUI `alt+r`, or `umb record start`), THE SYSTEM SHALL persist a `rec_`-prefixed row in `recordings` (migration `0018`) and capture timestamped PTY output/resize/marker frames into an asciicast v2 (`.cast`, mode `0600`) file and/or correlated agent turn/tool/approval/block events into `.agent.jsonl` via non-blocking bus subscription without stalling PTY rendering.
- **REQ-REC-002** · MUST · ubiquitous — THE SYSTEM SHALL scrub every recorded terminal chunk (with chunk-boundary overlap and ANSI SGR awareness) and every agent timeline event through the active `security.Redactor` before writing to disk and on export, SHALL default `capture_input` to `false` so interactive passwords are never recorded, SHALL enforce `max_bytes_per_recording` (default 100 MiB) with clean auto-stop, and SHALL mark all mutating `recording.*` RPCs as `userOnly` (Art. 4, 5, 7).
- **REQ-REC-003** · MUST · event — WHEN the user exports a recording (`recording.export` or `umb record export`), THE SYSTEM SHALL produce valid `cast` (asciicast v2), `markdown` (chronological agent + terminal summary), `jsonl`, or `.tar.gz` `bundle` (including `.cast`, `.agent.jsonl`, `transcript.md`, and SHA-256 `manifest.json`) output verified free of raw secrets (Art. 8).
- **REQ-REC-004** · MUST · event — WHEN a recording is active, `umbral-desktop` and `umbral-tui` SHALL display a live recording indicator with elapsed duration and provide start/stop/pause/resume/list/export/delete controls backed by typed daemon ports (`userOnly: true`).
- **REQ-REC-005** · MUST · unwanted — IF `umbrald` restarts or a recorded terminal session exits while a recording is active or paused, THEN THE SYSTEM SHALL cleanly finalize the recording (`state = stopped`, `ended_at`, `duration_ms`) and flush open buffers so no recording stays stuck in `recording` state or leaves truncated JSONL/cast lines.

### 6.18 Execution target selector (DSK / TUI) — Hardening

Delta `2026-12-execution-target-and-ssh-agent` (`T-SSH-06`, `T-SSH-07`, `T-SSH-08`).

- **REQ-DSK-011** · MUST · event — WHEN the user opens the Antigravity-style execution target selector in `umbral-desktop`'s composer, THE SYSTEM SHALL display localized (`en`/`es`) `This Computer` and `SSH Host >` options (including saved hosts, `~/.ssh/config` discovered hosts, `+ Add SSH Host…`, and SHA-256 TOFU fingerprint confirmation), bind new threads/sessions to the selected `execution_target`, and show a prominent `[SSH: <host>]` badge on the composer and remote approval dialogs.
- **REQ-TUI-008** · MUST · event — WHEN the user presses `alt+h` in `umbral-code` (formerly `umbral-tui`), THE SYSTEM SHALL open an interactive execution target selector (`This Computer` vs saved & `~/.ssh/config` SSH hosts, add/test/trust host), switch the active thread/pane `execution_target`, and render a clear `[SSH: <host>]` badge in the composer and approval prompts.

### 6.19 Umbral Code product identity (TUI) — Pre-0.1.0

Delta `2026-12-rebrand-umbral-code` (`DD-034`, `T-RBD-01`).

- **REQ-TUI-009** · MUST · ubiquitous — THE SYSTEM SHALL ship the interactive terminal client binary as `umbral-code` (product name **Umbral Code**) across all distribution formats (`.deb`, `.rpm`, Flatpak, Snap, AppImage, macOS `.dmg`, Windows `.exe`/installer, and `.tar.gz`), SHALL identify itself as `Umbral Code` in the terminal window title, startup welcome banner, and `/about` overlay while retaining `client_kind: "tui"` on the JSON-RPC v1 wire (`protocol_version = 1`), and SHALL accept the existing `--socket`, `--daemon-path`, `--no-autostart`, `--resume`, `--session`, and `--version` flags unchanged.

### 6.20 Native OSC 7501/9;4 & Terminal Ergonomics (INT / DSK / TUI) — v0.1.x

Delta `2026-12-terminal-palette-and-osc-protocols` (`DD-035`, `T-TUX-01` … `T-TUX-06`).

- **REQ-INT-007** · MUST · event — WHEN a process running inside a managed PTY emits a valid **OSC 7501** (Program Status Protocol) escape sequence (`ESC ] 7501 ; <key=val;...> BEL/ST`), THE SYSTEM SHALL parse its `state` (`idle`, `working`, `blocked`, `done`, `error`, or `clear`/`none`) and optional sanitized `message` (max 240 printable chars, control sequences stripped), SHALL update the pane's integration authority under source `osc:7501` (below Umbral's own agent authority per `REQ-INT-006`, never overriding an active Umbral thread), and SHALL emit `pane.state_changed` and `workspace.updated` when the effective attention state changes.
- **REQ-INT-008** · MUST · event — WHEN a process inside a managed PTY emits a valid **OSC 9;4** progress sequence (`ESC ] 9 ; 4 ; <state> [; <percent>] BEL/ST`), THE SYSTEM SHALL parse `progress_state` (`none`, `normal`, `error`, `indeterminate`, `paused`) and `progress_percent` (`0..100`), SHALL attach the latest progress snapshot to the live `Pane` object, and SHALL emit `pane.updated` (coalesced at ≤10 Hz per pane to protect frame budgets).
- **REQ-DSK-012** · MUST · event — WHEN the user presses `Ctrl+K` or `Ctrl+Shift+P` (`Cmd+K` / `Cmd+Shift+P` on macOS) in `umbral-desktop`, THE SYSTEM SHALL open a keyboard-navigable Command Palette overlay supporting fuzzy search across workspaces, tabs, panes, threads, and built-in actions (`/compact`, switch theme, start/stop recording, toggle sidebar, open settings, open about), showing each command's keybinding.
- **REQ-DSK-013** · MUST · event — WHEN the user presses `Ctrl+Shift+F` while a terminal pane is focused in `umbral-desktop`, THE SYSTEM SHALL display a non-intrusive scrollback search bar with next/previous match navigation; WHEN the user presses `Ctrl+Shift+Up` or `Ctrl+Shift+Down`, THE SYSTEM SHALL jump between OSC 133 command blocks in that pane and SHALL offer a 1-click **"Send to Agent"** action attaching `@block:<id>` to the active thread composer; pane headers SHALL display an `OSC 9;4` progress bar whenever the pane reports active progress.
- **REQ-DSK-014** · MUST · event — WHEN the user requests closing a pane or tab whose latest OSC 133 block is still `running` (or whose associated thread is actively running), `umbral-desktop` SHALL prompt for explicit confirmation before calling `pane.close` / `tab.close`.
- **REQ-TUI-010** · MUST · event — WHEN the user presses `Alt+K` or `F1` (or submits `/palette` in agent mode) in `umbral-code`, THE SYSTEM SHALL open a fuzzy Command Palette overlay listing panes, threads, skills, slash commands (`/compact`, `/record`, `/target`, `/about`), and all active keybindings while preserving `Ctrl+P`/`Ctrl+G` for block navigation.
- **REQ-TUI-011** · MUST · event — WHEN the user navigates blocks in `umbral-code` (`Ctrl+P`/`Ctrl+G` or `Ctrl+Shift+Up`/`Ctrl+Shift+Down`), THE SYSTEM SHALL highlight OSC 133 command blocks and provide a 1-key action (`Alt+F` for the latest failed/selected block, `Alt+A` inside the blocks list) to attach `@block:<id>` directly into the agent composer; `umbral-code` SHALL also render `OSC 7501` status icons and `OSC 9;4` progress percentages in its top tab strip.

### 6.21 Activity Mode, Active TCP Ports, SSH Port Forwarding & Desktop Ergonomics — v0.2

Delta `2026-12-activity-mode-and-port-forwarding` (`DD-036`, `T-TUX-07` … `T-TUX-12`).

- **REQ-DSK-015** · MUST · event — WHEN the user switches the left rail in `umbral-desktop` from `Workspaces` to `Activity`, THE SYSTEM SHALL group and sort all live threads and panes by urgency (`blocked` first, then `working`, then unread `done`), showing agent/tool status and 1-click focus that preserves unsent chat drafts.
- **REQ-TUI-012** · MUST · event — WHEN the user opens the Activity Switcher in `umbral-code` (`Alt+W` or `/activity`), THE SYSTEM SHALL open an Activity Switcher overlay listing all threads and panes with active or waiting agents sorted by urgency (`blocked → working → done`), jumping directly to the chosen pane or thread on `Enter`.
- **REQ-RMT-010** · MUST · ubiquitous — THE SYSTEM SHALL periodically inspect listening TCP ports belonging to local managed PTY process trees (read-only `/proc/net/tcp*` on Linux, safe OS-native fallback elsewhere) and report active ports on `Pane.listening_ports` (capped at 16 sorted unique TCP ports per pane, localhost/loopback metadata only).
- **REQ-RMT-011** · MUST · event — WHEN the user invokes `ssh.forward.add` (`userOnly`, `cli`/`tui`/`desktop`) or clicks a detected port badge in `umbral-desktop`, THE SYSTEM SHALL open an authenticated local TCP forwarder (`127.0.0.1:<local_port>` → remote `<remote_host>:<remote_port>`) over the existing pooled SSH connection (`internal/ssh`), SHALL bind strictly to `127.0.0.1` (never `0.0.0.0`), SHALL restrict `remote_host` to loopback (`127.0.0.1`, `localhost`, `::1`), SHALL expose `ssh.forward.list` and `ssh.forward.remove` (and `umb forward list|add|remove`), and SHALL tear down all tunnels cleanly on SSH disconnect or daemon shutdown.
- **REQ-DSK-016** · MUST · event — `umbral-desktop` SHALL support Drag & Drop of local files, folders, and images onto the chat composer (attaching context chips, with 1-by-1 write approval for folders) and onto a local terminal pane (inserting shell-escaped paths), and SHALL provide a read-only Terminal & Protocol Inspector modal (`Ctrl+Shift+I` / Command Palette) displaying `vtframe` metrics, OSC states, active ports, SSH forwards, and daemon health.

### 6.22 Context Usage Inspector (CTX) — v0.2

Delta `2026-12-context-usage-inspector` (`DD-037`, `T-TUX-13`).

- **REQ-CTX-008** · MUST · event — WHEN the user inspects a thread's context usage (`thread.context`, `umb thread context`, `/context` or `Alt+C` / Command Palette in `umbral-code`, or `/context`, header `Context` button, or Command Palette in `umbral-desktop`), THE SYSTEM SHALL compute a read-only, real-time token breakdown of the thread's context window by category (`user_messages`, `agent_responses`, `tool_calls`, `system_prompt`, `system_tools`, `rules`, `workspace`, `skills`, `mcp_tools`, optional `compaction_summary`, and `free_space`), SHALL report the effective model context window, auto-compact threshold, and itemized loaded skill files, auto-loaded rules files, and attached workspace items with estimated token counts, and SHALL render a visual proportional grid (`●` used categories, `□` free space) alongside the category legend and file lists in both `umbral-code` and `umbral-desktop`.

### 6.23 Multi-Agent Profiles, Declarative Hooks & Subagent Worktrees (CTX / AGP / HOK / WT / CLI / TUI / DSK) — v0.2

Delta `2026-12-multi-agent-hooks-worktrees` (`DD-038`, `DD-039`, `T-AGH-01` … `T-AGH-14`).

- **REQ-CTX-009** · MUST · event — WHEN a turn's prompt is assembled (`REQ-CTX-001`), THE SYSTEM SHALL include `GEMINI.md` and `GEMINI.local.md` in the per-directory precedence chain (`AGENTS` → `CLAUDE` → `GEMINI` → `WARP` → `CRUSH`, each `.local.md` above its own file, nearest directory to `cwd` first) and SHALL append an optional user-global `$XDG_CONFIG_HOME/umbral/AGENTS.md` at lowest precedence when present, bounded by `REQ-CTX-005` and surfaced in `thread.context` (`REQ-CTX-008`).
- **REQ-AGP-001** · MUST · event — WHEN the daemon discovers or loads agent profiles for a workspace or thread, THE SYSTEM SHALL parse Markdown files with YAML frontmatter from `.umbral/agents/<name>.md` (project scope) and `$XDG_CONFIG_HOME/umbral/agents/<name>.md` (user scope) using project > user > built-in precedence, supporting `name`, `description`, `mode` (`primary | subagent | orchestrator | all`), `runtime` (`native | acp`), `acp_agent`, `model`, `model_class`, `fallback_models`, `local_only`, `reasoning_effort`, `permission_mode`, `tools`, `disallowed_tools`, `skills`, `mcp_servers`, `isolation` (`inherit | worktree`), `max_steps`, `budget_tokens`, `hooks`, and the Markdown body as the agent's system prompt, AND SHALL support read-only import/conversion from `.claude/agents/*.md`, `.gemini/agents/*.md`, and `.opencode/agents/*.md` without mutating foreign files.
- **REQ-AGP-002** · MUST · event — WHEN an orchestrator, primary agent, or subagent starts a turn or delegates to a child profile, THE SYSTEM SHALL resolve that agent's own provider and model independently from its profile (or explicit per-delegation override): canonical `provider/model`, `model_class` (`fast | code | plan`), ordered cross-provider `fallback_models[]`, `local_only: true` (refusing any remote provider with `PROVIDER_UNAVAILABLE` per Art. 4), or `runtime: acp` (`acp_agent` behind Umbral's Model Relay & OS Sandbox), SHALL honor `router.offline` and record every outbound call in `egress_log`, and SHALL attribute token and micro-USD cost usage per resolved `provider/model` in `traces` and `usage_summary` while still deducting child spend from the parent thread budget.
- **REQ-AGP-003** · MUST · event — WHEN a client calls `agent.profile.list`, `agent.profile.get`, `agent.profile.create`, `agent.profile.update`, `agent.profile.delete`, `agent.profile.set_enabled`, or `agent.profile.import` (API §5.61), THE SYSTEM SHALL validate profile schemas (rejecting invalid names, path traversal, unknown modes, or `full-auto` without sandbox/worktree with `VALIDATION_ERROR`), SHALL persist metadata in SQLite (`agent_profiles`, prefix `agp_`, migration `0020`) synchronized atomically with the canonical Markdown file on disk, SHALL mark all mutating methods (`create`, `update`, `delete`, `set_enabled`, `import`) as `userOnly` (`PERMISSION_DENIED` to `agent-terminal` peers), and SHALL emit `agent.profile_changed` after persistence (DD-007).
- **REQ-AGP-004** · MUST · event — WHEN `delegate_subagent` (or `@agent:<name>`) invokes a named agent profile, THE SYSTEM SHALL apply the profile's system prompt, tool allowlist/denylist, skills, MCP filter, model/provider routing, step/budget caps, and `isolation` mode, SHALL enforce narrow-only permission ceilings so no subagent profile can escalate above its parent's mode or bypass `security.Decide()` / destructive / protected-write / `.git` control-file floors (Art. 5), SHALL support parallel bounded subagent fan-out within `[agents] max_concurrent_turns` and `MaxSubagentDepth`, and SHALL propagate child taint upward (`REQ-SEC-006`).
- **REQ-AGP-005** · MUST · ubiquitous — THE SYSTEM SHALL embed a curated set of read-only built-in agent profiles (`orchestrator`, `coder`, `explorer`, `reviewer`, `security-auditor`) compiled into `umbrald` (`assets/agents`, `origin = "builtin"`) that validate cleanly at startup, work out of the box without user configuration, and MAY be disabled, cloned, or overridden by user/project profiles of the same name without mutating embedded defaults.
- **REQ-AGP-006** · MUST · event — WHEN a thread has an assigned `agent_profile` or active/completed child subagents, `thread.get`, `thread.list`, `thread.context` (`REQ-CTX-008`), and trace details SHALL expose `agent_profile`, resolved `provider/model` per subagent, subagent token/cost attribution, and any child `worktree_id` so users can inspect multi-agent context and spend in one view.
- **REQ-HOK-001** · MUST · event — WHEN the daemon evaluates lifecycle hooks for a thread or workspace, THE SYSTEM SHALL load declarative hook definitions from `.umbral/hooks.toml` (project scope), `$XDG_CONFIG_HOME/umbral/hooks.toml` (user scope), and optional profile-scoped `hooks` entries (plus read-only import from `.claude/settings.json` and `.gemini/settings.json`), supporting lifecycle events `SessionStart`, `UserPromptSubmit`, `BeforeTurn`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `PreCompact`, `SubagentStart`, `SubagentStop`, `WorktreeCreate`, `WorktreeRemove`, `Stop`, and `Notification`, filtered by glob/regex `matcher` on tool name, agent profile name, or event subtype.
- **REQ-HOK-002** · MUST · event — WHEN a matched hook executes, THE SYSTEM SHALL deliver a versioned JSON payload on `stdin` (`schema_version`, `event`, `thread_id`, `agent_profile`, `model`, `cwd`, `worktree_path`, `tool`, `tool_input`, `tool_output`, `timestamp_ms`), SHALL parse structured JSON from `stdout` (`decision`: `allow | deny | block | ask`, `reason`, `system_message`, `updated_input`), and SHALL enforce deterministic exit-code semantics: exit `0` applies JSON output (default `allow`), exit `2` deterministically blocks/denies the action feeding sanitized `stderr` back as the rejection reason, and any other non-zero exit code is handled per the hook's `fail_mode` (`closed` or `open`).
- **REQ-HOK-003** · MUST · event — THE SYSTEM SHALL support three declarative hook handler types: `command` (bounded timeout, non-interactive argv/shell execution inside OS sandbox when enforcing, scrubbed env), `prompt` (LLM gate routed through `internal/llmgw` using the hook's own configurable `provider/model`, `model_class`, and `local_only` policy, honoring `router.offline` and `egress_log`), and `wasm` (invoking a registered `wazero` plugin from `internal/wasm`).
- **REQ-HOK-004** · MUST · unwanted — IF a hook originates from a project repository (`.umbral/hooks.toml`, project `.umbral/agents/*.md`, or imported external config) and its canonical SHA-256 digest (`sha256:` over event, matcher, type, command/prompt/plugin, timeout, and referenced local script bytes) has not been explicitly pinned via `hook.trust` (`userOnly`), THEN THE SYSTEM SHALL hold that hook in `untrusted` state, SHALL NOT execute it, and SHALL alert interactive clients; furthermore, hooks SHALL remain strictly subordinate to `security.Decide()` (`PolicyDecision` is immutable — a hook MAY tighten `allow → ask/deny` or block execution, and SHALL NEVER downgrade `deny`/`ask` to `allow` or bypass Art. 5 floors).
- **REQ-HOK-005** · MUST · event — WHEN a client calls `hook.list`, `hook.get`, `hook.create`, `hook.update`, `hook.delete`, `hook.set_enabled`, `hook.trust`, or `hook.test` (API §5.62), THE SYSTEM SHALL validate definitions and persist state/trust pins in SQLite (`hooks`, `hook_trust`, prefix `hok_`, migration `0020`), SHALL mark mutating/trust methods (`create`, `update`, `delete`, `set_enabled`, `trust`) as `userOnly`, SHALL support deterministic dry-run execution via `hook.test` with a synthetic event payload, and SHALL emit `hook.changed` and `hook.executed` notifications plus OTel spans (`hook.<event>`, Art. 7).
- **REQ-HOK-006** · MUST · ubiquitous — THE SYSTEM SHALL scrub all hook `stdin`, `stdout`, `stderr`, and `hook.executed` trace/notification payloads through `security.Redactor` (Art. 4, Art. 7), SHALL enforce per-hook execution timeouts (default 10 s, max 120 s) and output caps (64 KiB), and SHALL default `fail_mode` to `closed` for `PreToolUse`/`UserPromptSubmit` security gates and `open` for `PostToolUse`/`Notification` hooks unless explicitly overridden.
- **REQ-WT-009** · MUST · event — WHEN a subagent profile declares `isolation: worktree` or `delegate_subagent` passes `isolation: "worktree"`, THE SYSTEM SHALL create an isolated git worktree for the child thread via `internal/worktrees` before the child turn runs, SHALL dispatch `WorktreeCreate` hooks (if trusted), SHALL run all child file/shell tools confined to that worktree, SHALL dispatch `WorktreeRemove` on discard/cleanup, and SHALL return `worktree_id`, `branch`, `changed_files`, and `diff_stat` in `SubagentResult` without auto-merging into the main working copy (landing stays `userOnly` via `worktree.merge`).
- **REQ-WT-010** · MUST · unwanted — WHEN a worktree is created in a repository containing `.worktreeinclude`, THE SYSTEM SHALL copy only listed regular files relative to the repository root into the new worktree, and IF any entry attempts path traversal (`..`), follows a symlink escaping the repository root, targets `.git` control files (`REQ-SEC-027`) or protected directories (`REQ-SEC-025`), or exceeds size limits (10 MiB per file / 50 MiB total), THEN THE SYSTEM SHALL skip that entry, record a warning, and never copy it.
- **REQ-CLI-012** · MUST · event — WHEN the user runs `umb agent list|show|create|update|enable|disable|rm|import` or `umb hook list|show|create|update|enable|disable|trust|test|rm`, THE SYSTEM SHALL invoke the corresponding `agent.profile.*` / `hook.*` RPCs, SHALL support `--json` and sanitized terminal output (`REQ-SEC-035`), and SHALL display the exact SHA-256 digest and script/command preview before confirming `umb hook trust`.
- **REQ-TUI-013** · MUST · event — WHEN the user opens `/agents` (`Alt+G` / Command Palette) or `/hooks` (Command Palette) in **Umbral Code** (`umbral-code`), THE SYSTEM SHALL provide interactive overlays to list, inspect, create (from templates or custom fields including provider/model/fallback/isolation), edit, enable/disable, delete, and import agents/subagents, and to list, inspect, SHA-256 trust-approve held repo hooks, enable/disable, dry-run test, create, and delete hooks; users SHALL also be able to switch active primary agent via `/agent <name>` (or `Tab` on empty prompt) and invoke subagents via `@agent:<name>`.
- **REQ-DSK-017** · MUST · event — WHEN the user opens the **Agents** or **Hooks** views in **Umbral Desktop** (`umbral-desktop`, via side panel / Command Palette / `/agents` / `/hooks`), THE SYSTEM SHALL render full CRUD management UIs with per-agent Provider, Model, Fallback Chain, `local_only`, Tools, and `isolation: worktree` selectors, SHA-256 trust approval cards for held project hooks, a dry-run hook tester, and direct jump links from subagent worktrees into the existing `Worktrees` diff/merge view.

### 6.24 Local Hybrid Semantic Code Index (`IDX`) — v0.2 (closes `Q-F2-07`)

Delta `2026-12-semantic-index` (`DD-040`, `T-IDX-01` … `T-IDX-09`).

- **REQ-IDX-001** · MUST · event — WHEN `index.build` is invoked for a local repository or workspace root, THE SYSTEM SHALL scan regular UTF-8 files while honoring `.gitignore` rules and excluding `.git/`, `node_modules/`, `vendor/`, binaries, oversized files, secret filenames (`.env*`, `*.pem`, `*.key`, `id_rsa*`), daemon-protected directories, and symlinks escaping the root, SHALL split source files into structural/AST chunks (`go/ast` for Go, structural boundaries + overlapping windows for other languages), SHALL scrub every chunk through `security.Redactor` prior to storage or embedding (Art. 4), and SHALL persist incremental SHA-256-tracked rows in SQLite (`index_roots`, `index_chunks`, `index_chunks_fts`, migration `0021_semantic_index.sql`, prefix `idx_`).
- **REQ-IDX-002** · MUST · event — WHEN the semantic index generates or queries embeddings, THE SYSTEM SHALL route batches through `internal/llmgw`'s `Router.Embed` (`[classes] embed`) with `LocalOnly = true` by default (Art. 4, honoring `[index] allow_remote_embeddings = false`, `router.offline`, circuit breakers, `usage_log`, and `egress_log` when remote opt-in is enabled), supporting local Ollama (`/api/embed`), OpenAI-compatible (`/v1/embeddings`), and opt-in remote OpenAI adapters, AND IF no embedding provider is reachable or configured, THEN THE SYSTEM SHALL degrade gracefully to `lexical_only` mode without failing indexing or search.
- **REQ-IDX-003** · MUST · event — WHEN `index.search` or `semantic_search` runs a query, THE SYSTEM SHALL sanitize user query syntax for FTS5 BM25 retrieval, SHALL compute unit-normalized `float32` cosine similarity over stored vectors when hybrid mode is active, and SHALL fuse lexical and vector candidate ranks deterministically via Reciprocal Rank Fusion (`k = 60`), supporting optional `top_k`, `path_prefix`, and `kind` filters.
- **REQ-IDX-004** · MUST · event — WHEN an agent calls the built-in read-only `semantic_search` tool (`RiskReadOnly`), THE SYSTEM SHALL confine the resolved search path strictly to the thread's workspace/worktree root or explicitly attached workspace roots (refusing `..` traversal, symlink escapes, and remote SSH targets) and SHALL return compact redacted `path:start-end (symbol, kind)` snippets.
- **REQ-IDX-005** · MUST · event — WHEN a client calls `index.status`, `index.build`, `index.search`, or `index.clear` (API v1.81 §5.63), THE SYSTEM SHALL enforce `userOnly` (`PERMISSION_DENIED` to `agent-terminal` peers) on mutating methods (`index.build`, `index.clear`), SHALL keep read methods (`index.status`, `index.search`) open, and SHALL emit `index.updated` bus notifications on state transitions.
- **REQ-IDX-006** · MUST · event — THE SYSTEM SHALL expose local semantic index lifecycle and hybrid search across `umb index status|build|search|clear` (with `--json` and `REQ-SEC-035` sanitized output), Umbral Code's `/index` overlay (Command Palette + `/context` readout), and Umbral Desktop's `Index` modal (Command Palette + `/index` chat command + `/context` readout).

### 6.25 Guided First-Run Onboarding & Full-Schema Settings UI (`CFG`, `ONB`) — v0.2

Delta `2026-12-settings-and-onboarding` (`DD-041`, `T-CFG-04` … `T-CFG-12`).

- **REQ-CFG-004** · MUST · event — WHEN `SaveSettingsPatch` or `SaveModelsPatch` persists configuration updates to `config.toml` or `models.toml`, THE SYSTEM SHALL preserve unrelated sections, comments, and `[sandbox]`/`[acp]` blocks, SHALL validate the resulting document against `LoadSettings` and `models.schema.json` before atomic `0600` rename, SHALL reject any plaintext credential or out-of-range value without modifying disk state (Art. 4), and SHALL record `[onboarding]` (`completed`, `version`, `completed_at`) in `config.toml`.
- **REQ-CFG-005** · MUST · event — WHEN a client calls `config.settings.get`, `config.settings.update`, or `config.onboarding.complete` (API v1.82 §5.64), THE SYSTEM SHALL return the structured `config.toml` sections, secret-free `models.toml` summary (`[router]`, `[classes]`, `[[providers]]`), and `onboarding` state (including local Ollama probe result and `needs_onboarding`), SHALL enforce `userOnly` (`PERMISSION_DENIED` to `agent-terminal` peers) on `config.settings.update` and `config.onboarding.complete`, SHALL create automatic local Git snapshots around mutations (`REQ-CFG-001`), SHALL trigger live reload for live-capable settings/models, SHALL return `restart_required` naming any startup-only keys changed, and SHALL emit `config.updated`.
- **REQ-CFG-006** · MUST · event — WHEN the user opens **Settings** in **Umbral Desktop** (`umbral-desktop`, tab, Command Palette, or `/settings`), THE SYSTEM SHALL organize all configurable `config.toml` and `models.toml` sections into structured categories (*General & Appearance*, *Models & Routing*, *Agents & Harness*, *Semantic Index & Active AI*, *Security, Storage & Advanced*, plus *Config History & Rollback*), SHALL validate inputs inline before saving via `config.settings.update`, SHALL display clear "Applies live" vs. "Requires daemon restart" badges and security warnings on sensitive toggles, and SHALL provide a button to re-run the Onboarding Setup Wizard.
- **REQ-CFG-007** · MUST · event — WHEN the user opens `/settings` (or Command Palette) in **Umbral Code** (`umbral-code`) or runs `umb config show|set` / `umb onboarding status`, THE SYSTEM SHALL allow viewing and updating validated `config.toml` and `models.toml` keys without manual file editing, with sanitized terminal output (`REQ-SEC-035`), inline validation feedback, and `restart_required` disclosure.
- **REQ-ONB-001** · MUST · event — WHEN `umbral-desktop` or `umbral-code` starts and `config.settings.get` reports `onboarding.needs_onboarding == true` (no completed onboarding flag and no user-configured providers, unless `--no-onboarding` is passed), THE SYSTEM SHALL present a guided, skippable **5-step Onboarding Wizard** covering: (1) Language/Theme & Local-First/Offline posture, (2) AI Provider setup (auto-detecting local Ollama or storing API key in OS Keyring / starting OAuth + live connection test), (3) Agent & Safety defaults (budget, concurrency, auto-compact), (4) Local Semantic Index & Active AI (`[classes] embed`), and (5) Review & Save via `config.onboarding.complete`.
- **REQ-ONB-002** · MUST · event — WHEN the user completes or skips the Onboarding Wizard in either `umbral-desktop` or `umbral-code`, THE SYSTEM SHALL persist `[onboarding] completed = true` in `config.toml` so neither client prompts automatically again, SHALL allow re-opening the wizard on demand via `/onboarding`, Command Palette, or `Settings → Run Setup Wizard`, and SHALL NEVER write plaintext secrets to disk during onboarding (Art. 4).
- **REQ-ONB-003** · MUST · event — WHEN the Onboarding Wizard runs in headless or non-interactive test environments, or when the user presses `Skip` / `Esc`, THE SYSTEM SHALL dismiss cleanly without blocking terminal or agent usage and without failing daemon startup.

### 6.26 Desktop Multi-Tab Terminals, Splits, 1:N Thread-Terminal Bindings & Thread List Lifecycle (`WS`, `ORC`, `AGT`, `DSK`, `CLI`) — v0.2

Delta `2026-12-desktop-terminal-tabs-splits-and-thread-bindings` (`DD-042`, `T-MTB-01` … `T-MTB-10`).

- **REQ-WS-012** · MUST · event — WHEN a client invokes `pane.resize` with a `pane_id` and `ratio` (`0.1 <= ratio <= 0.9`), THE SYSTEM SHALL update the enclosing split node's ratio in `tabs.layout_json`, SHALL emit `layout.updated`, SHALL persist the ratio across daemon restarts, and SHALL reject out-of-range ratios with `VALIDATION_ERROR`.
- **REQ-ORC-006** · MUST · event — WHEN a user creates a thread with `pane_ids` or invokes `thread.panes.attach` / `thread.panes.detach` / `thread.panes.list` (API v1.83 §5.65), THE SYSTEM SHALL persist 1:N `thread_panes` bindings (`primary`/`attached`) across tabs/splits of the thread's workspace, SHALL enforce `userOnly` on `attach`/`detach` (Art. 5), SHALL rebind moved panes on `pane.move` (`REQ-WS-007`), SHALL purge closed panes automatically, SHALL filter `thread.list` by `workspace_id`/`tab_id`/`pane_id`, SHALL expose `Thread.AgentSessionID` for live agent PTY viewing, and SHALL emit `thread.panes_changed`.
- **REQ-ORC-007** · MUST · event — WHEN a user sends the first prompt to an untitled thread, pins/unpins or renames a thread via `thread.update`, or deletes a thread via `thread.delete` (`userOnly`), THE SYSTEM SHALL automatically derive and persist a clean single-line dynamic title (`<= 64` runes) from the first user prompt, SHALL sort `thread.list` with pinned threads first (`pinned DESC, updated_at DESC`), SHALL refuse deleting a `running`/`awaiting_approval` or active-worktree thread with `CONFLICT`, and SHALL emit `thread.updated` / `thread.deleted`.
- **REQ-AGT-019** · MUST · event — WHEN an agent invokes the built-in `read_pane` (`RiskReadOnly`) tool, THE SYSTEM SHALL strictly confine reads to open user terminal panes bound to the calling thread in `thread_panes` (refusing unbound panes with `ErrNotAuthorized`), SHALL return bounded tail screen text (`<= 16 KiB`) and recent blocks (`<= 5`, `<= 4 KiB` each) scrubbed through `security.Redactor` (Art. 4), SHALL ALWAYS mark the result `Tainted=true` (`REQ-SEC-034`, Art. 5), and SHALL include `<bound_terminals>` metadata in the turn's system prompt.
- **REQ-DSK-018** · MUST · event — WHEN `umbral-desktop` renders a workspace, THE SYSTEM SHALL display a persistent horizontal **Terminal Tab Bar** above the split-pane area (always visible even when the left sidebar is collapsed) with attention/progress badges, `+ Tab`, Rename, safe-close (`REQ-DSK-014`), and keyboard shortcuts (`Ctrl+Shift+T`, `Ctrl+Shift+W`, `Ctrl+Tab`/`Ctrl+Shift+Tab`, `Alt+1..9`), and SHALL render the left `Workspaces` rail as compact workspace rows with readable label/CWD, tab count, active highlight, `⋮` Rename/New Tab/Close menu, and clean `+ New Workspace` dialog.
- **REQ-DSK-019** · MUST · event — WHEN a user splits or resizes panes in `umbral-desktop`, THE SYSTEM SHALL provide labeled horizontal (`Split H`) and vertical (`Split V`) split controls and shortcuts (`Ctrl+Shift+D`, `Ctrl+Shift+E`), a distinct accent focus border on the active pane, spatial focus navigation (`Ctrl+Alt+Arrows`), Command Palette split/tab actions, and debounced `pane.resize` persistence when dividers move.
- **REQ-DSK-020** · MUST · event — WHEN a user works with threads and terminals in `umbral-desktop`, THE SYSTEM SHALL support filtering threads by `All Workspace | Current Tab | Focused Terminal`, auto-binding the focused pane on `New thread`, displaying a clickable **Bound Terminals** chip bar (`+ Link Terminal` multi-select picker, 1-click jump across tabs, pane-header `🔗` toggle, `/terminals`), and opening a collapsible **Live Agent Terminal** split (`libghostty-vt` attached to `Thread.AgentSessionID`) displaying `run_command` execution live with `Take Over` / `Hand Back` (`REQ-FTU-002`).
- **REQ-DSK-021** · MUST · event — WHEN `umbral-desktop` renders the Threads panel, THE SYSTEM SHALL display **Pinned** threads in a dedicated top section outside date grouping followed by chronological execution-date groups (`Today`, `Yesterday`, `Previous 7 Days`, `Previous 30 Days`, `Older`, localized EN/ES), SHALL display each thread's dynamic title alongside its compact thread ID, and SHALL provide a `⋮` menu on every row offering **Pin/Unpin**, **Rename**, and confirmed **Delete**.
- **REQ-CLI-013** · MUST · event — WHEN a user runs `umb pane resize`, `umb thread create --pane`, `umb thread panes list|attach|detach`, or `umb thread delete`, THE SYSTEM SHALL invoke the corresponding v1.83 daemon RPCs with `--json` support and `REQ-SEC-035` sanitized terminal output.

### 6.27 Rich Chat Rendering, Multimodal Audio/Video & Downloadable Thread Artifacts (`DSK`, `CTX`, `LLM`, `AGT`, `CLI`) — v0.2

Delta `2026-12-rich-chat-media-and-artifacts` (`DD-043`, `T-RCM-01` … `T-RCM-10`).

- **REQ-DSK-022** · MUST · event — WHEN **Umbral Desktop** (`umbral-desktop`) renders a thread transcript in `ThreadsView`, THE SYSTEM SHALL render every `assistant` and `system_note` message as formatted Markdown (`widget.NewRichTextFromMarkdown` with word wrapping) while keeping its **Copy** button bound to the exact unmodified raw Markdown source; AND SHALL render a wrapped strip of `96×72` clickable `canvas.Image` thumbnails below every `user` message carrying `kind == "image"` attachments (both on optimistic send and on `thread.get` reload, stripping redundant `<attachment kind="image">` XML tags and falling back gracefully if missing), where clicking opens a modal preview lightbox with a **Save as…** action.
- **REQ-CTX-010** · MUST · event — WHEN a client submits `kind: "audio"` or `kind: "video"` attachments via `thread.send` (`ref` or `data_b64`), THE SYSTEM SHALL validate raw bytes via magic-byte inspection (`audio/wav`, `audio/mpeg`, `audio/ogg`, `audio/flac`, `audio/mp4`, `audio/webm`; `video/mp4`, `video/webm`, `video/quicktime`), SHALL enforce strict size and per-turn count limits (`<= 20 MiB` / max 2 audio, `<= 32 MiB` / max 1 video, `<= 40 MiB` combined media), SHALL enforce `REQ-SEC-031` confinement for agent-terminal peers, and SHALL persist attachment metadata in `messages.attachments_json`.
- **REQ-LLM-012** · MUST · event — WHEN a thread turn carries validated audio or video `MediaPart` attachments, THE SYSTEM SHALL forward them as `fantasy.FilePart` to providers whose model supports that media kind (including Gemini for `audio/*` and `video/*`, and OpenAI/OpenRouter for `audio/wav` and `audio/mpeg`), AND SHALL fail fast before invoking the model with an actionable validation error disclosing compatible models when the active provider/model lacks audio or video input support.
- **REQ-DSK-023** · MUST · event — WHEN the user attaches or records audio or video in **Umbral Desktop**, THE SYSTEM SHALL support `audio` and `video` in `+ Add Context`, Drag & Drop, and clipboard file-URI paste; SHALL provide a composer **🎙** voice-note recorder capturing 16 kHz mono WAV into `$XDG_CACHE_HOME/umbral/recordings/` (`0600`) via runtime-detected OS tools without extra CGo; SHALL render inline chat audio playback cards (`▶/⏹`, duration, elapsed time, **Save as…**) with at most one active clip and clean shutdown cleanup; AND SHALL render video cards with a cached `ffmpeg` poster thumbnail (`-protocol_whitelist file,pipe`), duration badge, **▶ Play** (`ffplay` / OS player), and **Save as…**.
- **REQ-AGT-020** · MUST · event — WHEN an agent calls the confined built-in `publish_artifact` tool on a deliverable file within the thread's allowed workspace/worktree roots, THE SYSTEM SHALL reject path escapes, out-of-root symlinks, non-regular files, and protected directories with `PERMISSION_DENIED`, SHALL enforce bounds (`<= 64 MiB`, `<= 50`/thread), SHALL copy the file immutably into `$XDG_DATA_HOME/umbral/artifacts/<thread_id>/` (`0600`) with SHA-256 verification, SHALL persist metadata in `thread_artifacts` (migration `0023_thread_artifacts.sql`, `art_` ULID), SHALL expose `thread.artifacts.list` and `thread.get` `artifacts` (API v1.84 §5.66), SHALL emit `thread.artifact_created`, SHALL cascade-delete rows and files on `thread.delete`, and SHALL guide agents in `system.tmpl` to publish user deliverables via `publish_artifact`.
- **REQ-DSK-024** · MUST · event — WHEN a thread has published deliverables (loaded via `thread.get` or received live via `thread.artifact_created`), **Umbral Desktop** SHALL render inline artifact cards in the transcript and a collapsible **Artifacts (N)** tray displaying kind badge, sanitized title, filename, MIME/size, inline media preview when applicable, confined **Open** (strictly within `$XDG_DATA_HOME/umbral/artifacts/`), and **Download / Save as…**.
- **REQ-CLI-014** · MUST · event — WHEN the user runs `umb thread artifacts list <thread_id>`, `umb thread artifacts export <thread_id> <artifact_id> --out <path>`, or attaches `--audio` / `--video` in `umb ai` or `umb thread send`, THE SYSTEM SHALL invoke the corresponding v1.84 RPCs with `--json` support and `REQ-SEC-035` sanitized output.

### 6.28 Umbral Code Unified Full-Screen Modes, Launch CWD Inheritance, Fixed Header & Mouse Scroll/Copy-Paste (`TUI`) — v0.2

Delta `2026-12-tui-unified-modes` (`DD-044`, `T-UMD-01`).

- **REQ-TUI-014** · MUST · event — WHEN **Umbral Code** (`umbral-code`) launches, THE SYSTEM SHALL open its initial shell session in the caller's working directory (`os.Getwd()`, or explicit `-cwd`) via `session.create`'s `cwd` parameter and inherit the focused pane's working directory on new tabs/splits; SHALL render a persistent fixed top header showing the Umbral brand, clickable/keyboard full-screen mode tabs (`SHELL`, `AGENT`, `SETUP`), shell tabs, working directory, active model, and live/approval state strictly bounded to the viewport width and height so the header never disappears on input or scrolling; SHALL render `SHELL`, `AGENT` (`Ctrl+Space`/`F2`/`Ctrl+F`), and tabbed `SETUP` (`F3`/`/setup` grouping Settings, Providers, Models, MCP & Skills, Agents, Hooks, Index, and Onboarding) full-width in the same terminal without splitting the shell beside the agent; AND SHALL provide `libghostty` scrollback scrolling in `SHELL` alongside transcript scrolling in `AGENT`, plus in-app mouse wheel scrolling, left-drag selection with OS clipboard/OSC 52 copy, right/middle-click paste, and clickable header mode/tab switching (while preserving `/mouse` toggle and bracketed paste).

### 6.29 Per-Provider Role Routing & Declarative Agent File Materialization (`LLM`, `AGP`) — v0.2

Delta `2026-12-provider-role-routing-and-agent-files` (`DD-045`, `T-UMD-02`).

- **REQ-LLM-013** · MUST · event — WHEN `models.toml` configures optional per-provider `[providers.roles]` (`plan`, `code`, `fast`) OR when a native thread or subagent runs under a profile with a `model_class` (`plan`, `code`, `fast`) whose parent/selected model belongs to a provider `P` (covering `google`, `anthropic`, `openai`, `xai`, `openrouter`, `ollama`, and `openai-compat`), THE SYSTEM SHALL resolve the requested role within provider `P` first (explicit `[providers.roles].<role>` > provider-family catalog heuristics for `P`'s live models) before falling back to global `[classes].<role>` or the parent model, so a planning/orchestrator agent uses `P`'s planning model while delegated coding subagents automatically use `P`'s coding model across all clients (`umbral-code`, `umbral-desktop`, and `umb`).
- **REQ-AGP-007** · MUST · event — WHEN `config.toml` specifies `[agents] default_profile` and/or `[agents] default_subagent_profile` (editable via `config.settings.update`, `SETUP → Settings`, and `SETUP → Agents`), THE SYSTEM SHALL apply `default_profile` to new native threads that omit `agent_profile` and `default_subagent_profile` to `delegate_subagent` calls that omit `agent`; AND `umbral-code` (`SETUP → Agents` / `/agents init`) and `umbral-desktop` (`Agents` view) SHALL display each profile's declarative `.md` file path and allow materializing any built-in profile into an editable `~/.config/umbral/agents/<name>.md` (user) or `.umbral/agents/<name>.md` (project) configuration file.

## 7. Non-functional requirements

| ID | Requirement | Target |
|---|---|---|
| NFR-F2-01 | Creating a worktree on a 1 GiB repository | < 2 s p95 (no checkout of untracked files) |
| NFR-F2-02 | Overhead of one more idle parallel thread on the daemon | < 15 MiB RSS |
| NFR-F2-03 | ACP mediation latency (agent request → Umbral answer, policy `allow`) | < 20 ms p95 |
| NFR-F2-04 | Active AI suggestion with the embedded model | < 3 s p95 on the reference laptop |
| NFR-F2-05 | Handoff downtime for clients | < 1 s, no PTY output lost |
| NFR-F2-06 | Desktop client input-to-paint latency | < 16 ms p95 for typed text |

The F1 budgets (REQ-TERM-001, REQ-TERM-006, REQ-BLK-006, idle memory) keep applying and keep their gates.

## 8. Slices and exit criteria

| Slice | Content | Closes when |
|---|---|---|
| **F2a Orchestration** | WT, ORC, ACP, XAG, RTR | **US-F2-001 passes** — the phase's exit criterion: the daemon's properties hold in every run measured and at least one run completes every task within its files (delta `2026-10-f2a-close`). Closed 2026-10-24 |
| F2b Agent in the terminal | FTU, LLM-009, AAI | US-F2-002 ≥ 70 %; Active AI offline only |
| F2c Desktop | DSK, PKG-004/005/007 | the desktop QA walk (`docs/qa/f2-desktop.md`) with no failing step |
| F2d Durability and remote | HND, RMT | an upgrade with live panes and a remote host survive a dropped link, measured |
| F2e Windows | WIN | the CI gate green on `windows-latest` |
| F2f Extensibility | PLG | a plugin installed by digest adds an MCP server and a command |

Recommended order: F2a first (the exit criterion and what F2b–F2c build on), then F2b and F2c in
parallel, then F2d, F2e, F2f. Release 0.1's Hardening gates (T-REL-01, T-REL-02, T-HRD-01…03) are
independent of F2 and can close alongside F2a.

## 9. Reference scenarios

- **US-F2-001 — three agents, one repo.** A repository with a failing test, a stale README and a
  function to rename. The user creates three threads in one workspace: a local `gpt-oss:20b` thread
  "fix the failing test", a second local thread "update the README", and an ACP thread with a
  third-party agent "rename `Mean` to `Average` everywhere". Each gets a worktree. All three run
  concurrently. Success: each finishes; `git status` of the main working copy is untouched until a
  merge; each worktree's diff touches only its task's files; merging the three in any order succeeds
  or reports a conflict without losing either side; every turn of every thread has a trace; every
  write, command and fetch of the ACP thread was a `session/request_permission` decided by Umbral's
  policy engine and recorded in `tool_calls`. The ACP agent is OpenCode pointed at the same local
  Ollama, so its model calls stay on the machine; anything else its own process sends is its own
  traffic — measured on OpenCode 1.18.33, before T-HRD-11's switches, its provider package from
  npm and a model catalogue at start — and its thread reads `egress_visibility = unobserved` (REQ-ACP-007), because Umbral
  sees neither (delta `2026-10-usf2-live`).
- **US-F2-002 — interactive programs.** The agent is asked to "answer the prompts": a `psql` session
  waiting for a query, then `git rebase -i` opening an editor with three picks to squash into one.
  Measured on 2026-10-30 with `gpt-oss:20b` (`docs/reports/usf2-002-2026-10-30.md`): 0 of 10 runs
  green — psql 10/10, the rebase 0/10, every failure the model's use of vim (the cursor after an
  edit, `Esc` written as text, an escape glued to `:`); the daemon decided and recorded every call
  and put every destructive one to the user. Whether US-F2-002 passes is the Tech Lead's (delta
  `2026-10-usf2-002-live`).

## 10. Decisions and open questions

Decided by the Tech Lead on 2026-10-22:

- **Q-F2-01 — the reference ACP agent is OpenCode**, pointed at the local Ollama, so its model
  calls stay local. *(0.7: the live run found that the agent's own process still fetches its
  provider package and a model catalogue at start — see §9. 0.15: answered by T-HRD-11 (delta
  `2026-10-opencode-fixed-env`): the manifest switches off the catalogue, updates, default plugins,
  language-server downloads and sharing; the provider package has no `OPENCODE_*` switch and stays
  the agent's own traffic.)*
- **Q-F2-02 — Art. 4 and hosted agents.** A hosted agent's own network traffic (its model calls,
  an allowed `fetch` and anything else its process sends) and its file reads are disclosed, not
  audited: the thread's `egress_visibility = unobserved` (REQ-ACP-007). This is written
  into Art. 4 as a clarifying amendment (§11), not left as an unjustified exception.
- **Q-F2-03 — worktrees live outside the repository**, under `$XDG_DATA_HOME/umbral/worktrees/`
  (REQ-WT-001), departing from architecture §5.8's `.umbral/worktrees/`.
- **Q-F2-04 — a worktree lands as a squash merge** (REQ-WT-004); opening a pull request stays F3.
- **Q-F2-05 — the ACP SDK is `github.com/coder/acp-go-sdk`**, on the spike's evidence
  (`docs/spikes/2026-10-acp-opencode.md`); it enters the constitution's stack table.
- **Q-F2-08 — Art. 5 and hosted agents (Analyze F-01).** Umbral launches a hosted agent only with a
  configuration that makes it ask before every side effect, and decides each request with the policy
  engine; an agent that cannot be made to ask is refused (REQ-ACP-009). A sandbox around the agent's
  process (bubblewrap, landlock, seatbelt) is a later hardening, not an F2 requirement.
- **Q-F2-09 — what `full-auto` allows (Analyze F-07):** `WriteFS` inside the worktree and `Exec` with
  its cwd there; `Network`, the destructive list and taint still ask; a worktree that stops being
  `active` clears `full-auto` and leaves the thread's own mode (REQ-ORC-004).

Still open, with the draft's default:
- **Q-F2-06 — Desktop toolkit (decided 2026-12-02, ADR-0003):** Replaced Wails v3 with pure-Go Fyne v2 (`T-FYN-01` … `T-FYN-08`), eliminating WebKitGTK 6.0 and WebView2 runtime dependencies.
- **Q-F2-07 — Semantic index (decided & closed 2026-12-12, `DD-040`):** Implemented as a 100% pure-Go local-first hybrid SQLite FTS5 + unit `float32` cosine RRF engine (`internal/semindex`, migration `0021`, `REQ-IDX-001` … `006`, `T-IDX-01` … `T-IDX-09`) with zero new CGo dependencies and `allow_remote_embeddings = false` by default (Art. 4).

## 11. Constitution check

- **Art. 2, 3:** every MUST above gets a task and a named test; the new modules (`worktrees`, `acp`)
  get `.go-arch-lint.yml` rules before their code. REQ-PKG-007's Icon Composer step needs a Mac and is
  checked by inspection of the built bundle (`Info.plist`, `Assets.car` present) in a test; only the
  compile itself is manual.
- **Art. 4 — amended (clarification, 2026-10-22):** `egress_log` records every request Umbral itself
  sends off the machine. An external agent Umbral hosts makes its own network requests (model calls,
  an allowed `fetch`, anything else) and reads files in its own process; Umbral cannot observe them, so it discloses them on the thread
  (`egress_visibility = unobserved`, shown when the thread is created) rather than auditing them.
  Umbral's own agents keep the full guarantee, and Active AI is local-only (REQ-AAI-003).
- **Art. 5:** `full-auto` exists only inside an active worktree and frees only `WriteFS` and `Exec`
  there (REQ-ORC-004). Every side effect of a hosted agent is a permission request the policy engine
  decides (REQ-ACP-003, REQ-ACP-009); the agent runs isolated from configuration Umbral did not
  write, and an agent that cannot be made to ask, or a repository that would reconfigure it, is
  refused.
- **Art. 6:** no table is rebuilt: new states and flags are new columns, written by code that enforces
  their values, as migration 0005 did (Data Model §2.5).
- **Art. 7:** ACP turns are traced like Umbral's own (REQ-ACP-007).
- **Art. 8:** ACP is the extension protocol for external agents, as the article requires.
- **Stack constraints:** `github.com/coder/acp-go-sdk` (ACP) and `git` ≥ 2.34 (worktrees) join the
  table with F2a; yzma joins with T-F2-21.

## Change History

| Version | Date | Author | Changes |
|---|---|---|---|
| 0.1 | 2026-10-22 | E. Crespo (assisted draft) | First proposal: F2 scope, 48 requirements in 13 areas, six slices, two reference scenarios, seven open questions |
| 0.2 | 2026-10-22 | E. Crespo (assisted draft) | 52 requirements: 48 new and 4 absorbed. The Tech Lead decides Q-F2-01…04: OpenCode as the reference ACP agent, offline; ACP egress disclosed as `external`; worktrees under `$XDG_DATA_HOME`; squash merge. §6.8 absorbs REQ-PKG-004, 005, 007 and 008 from `umbral-f2-desktop.md`, which is deleted |
| 0.3 | 2026-10-22 | E. Crespo (assisted draft) | Analyze (spec-guardian, FIX FIRST, 22 findings) and spike T-F2-00 applied. ACP rewritten around observed behaviour: hosted agents launched to ask before every side effect (new REQ-ACP-009), reads outside the write root ask, ACP terminals in their own sessions, `agent_error` on silence; `egress_visibility` replaces the overloaded `exposure`. WT-004's refusals, ORC-002's queued turn, ORC-004 per risk, `workspace_id` on threads, FTU-003 on the assembled line, config keys placed in `config.toml`/`models.toml`. Q-F2-05, Q-F2-08 and Q-F2-09 decided; Art. 4 clarified by amendment |
| 0.4 | 2026-10-22 | E. Crespo (assisted draft) | spec-guardian verify pass (FIX FIRST: N-01…N-10 and the partly closed F-items) applied. REQ-ACP-009 forces `ask` on every permission, isolates the agent's `HOME`/XDG and refuses a repository-level agent config; the Art. 4 amendment covers all of a hosted agent's own network; ACP-003 maps `move`/`read`/`search`/`think`; ACP-004 does not decide a write twice and gives `fs/*`/`terminal/create` their own `tool_calls` row; ACP-006's timer pauses on the agent's outstanding requests (default 600 s); ACP-007 records a `decision`; WT-004's `commit_failed` and `commit_timeout`; WT-007's report uses `worktrees.state`; ORC-004 clears `full-auto` without forcing `normal` and covers ACP threads; ACP-001 without a worktree; DD-012 for ACP threads in ACP-002 |
| 0.5 | 2026-10-22 | E. Crespo (assisted draft) | Delta `2026-10-worktree-methods` (T-F2-03): REQ-WT-001's worktrees sit beside the daemon's database, which is `$XDG_DATA_HOME/umbral` by default, so a daemon given `--db` keeps them with its data |
| 0.6 | 2026-10-23 | E. Crespo (assisted draft) | Delta `2026-10-acp-client` (T-F2-07): REQ-ACP-009's `project_config` refusal is a `VALIDATION_ERROR` when found before anything is written, `agent_unavailable` when found only in the new worktree and `agent_error` at a later launch; env references may not name the agent's own configuration variables (`OPENCODE_*`), and the agent's stderr is discarded |
| 0.7 | 2026-10-24 | E. Crespo (assisted draft) | Delta `2026-10-usf2-live` (T-F2-12): §9's US-F2-001 no longer says the scenario runs offline — the hosted agent's model calls stay local, but at start OpenCode fetches its provider package and a model catalogue, its own unobserved traffic; Q-F2-01 says the same |
| 0.8 | 2026-10-24 | E. Crespo (assisted draft) | Delta `2026-10-f2a-close`: §8 says what "US-F2-001 passes" means — the daemon's properties in every run and one run completing every task within its files — and F2a is closed; the status line no longer says nothing is implemented |
| 0.9 | 2026-10-24 | E. Crespo (assisted draft) | Delta `2026-10-hrd02-open-questions` (T-HRD-02, Q11): REQ-ACP-007's disclosure says a hosted agent can read the main copy and every other thread's worktree |
| 0.10 | 2026-10-24 | E. Crespo (assisted draft) | Delta `2026-10-shell-parser` (T-HRD-06): REQ-ORC-004 says the destructive list it keeps asking for includes a command line the system cannot read statically, as REQ-SEC-005 1.23 does |
| 0.11 | 2026-10-26 | E. Crespo (assisted draft) | Delta `2026-10-terminal-interact` (T-F2-20): REQ-FTU-003 says how a program's input is decided, the shell receiving what the program leaves unread |
| 0.12 | 2026-10-26 | E. Crespo (assisted draft) | Delta `2026-10-active-ai` (T-F2-22): REQ-AAI-001 names a user's block, the exits 0 and 130 excluded, one suggestion at a time; REQ-AAI-002 the pane's last block and a suggestion that attaches nothing |
| 0.13 | 2026-10-31 | E. Crespo (assisted draft) | Delta `2026-10-usf2-002-live` (T-F2-23): §9's US-F2-002 says what the live run measured — 0 of 10 green, psql 10/10 and the rebase 0/10 on the model's vim — and leaves whether it passes to the Tech Lead |
| 0.14 | 2026-10-31 | E. Crespo (assisted draft) | Delta `2026-10-plugins` (T-F2-60): REQ-PLG-002 gains its reading — decided whenever an agent reaches a plugin's command, not decided when the user runs one |
| 0.15 | 2026-10-31 | E. Crespo (assisted draft) | Delta `2026-10-opencode-fixed-env` (T-HRD-11): REQ-ACP-009's allowlist gains the manifest's fixed variables, OpenCode's `OPENCODE_DISABLE_*` switches, which no env reference overrides |
| 0.16 | 2026-10-31 | E. Crespo (assisted draft) | Delta `2026-10-service-units` (T-PKG-06): REQ-HND-001 names its two exceptions — a running turn, which REQ-HND-002's refusal already had, and a daemon systemd runs as its unit, which is restarted instead — and §8's metric says so |
| 0.17 | 2026-11-19 | E. Crespo (assisted draft) | Delta `2026-11-sandbox-linux` (T-HRD-15), ratified 2026-11-20: a new §6.13 with REQ-SBX-001 … 005, the sandbox around hosted agents; REQ-ACP-007's disclosure says whether the thread is confined; REQ-ACP-009's environment gains `TMPDIR` |
| 0.18 | 2026-11-19 | E. Crespo (assisted draft) | Delta `2026-11-sandbox-macos` (T-HRD-16), ratified 2026-11-20: REQ-SBX-001 refuses a connection to another process's Unix-domain socket, which the Linux and macOS adapters both meet |
| 0.19 | 2026-11-19 | E. Crespo (assisted draft) | Delta `2026-11-full-auto-sandbox` (T-HRD-17), ratified 2026-11-20: REQ-SBX-006, a `full-auto` thread's shell is confined by the kernel |
| 0.20 | 2026-11-20 | E. Crespo (assisted draft) | Delta `2026-11-hosted-terminal-sandbox` (T-HRD-21), ratified 2026-11-20: REQ-SBX-007, a hosted thread's terminals are confined by the kernel while the thread is in `full-auto` |
| 0.21 | 2026-11-20 | E. Crespo (assisted draft) | Delta `2026-11-model-relay` (T-HRD-20, approved), piece a: REQ-SBX-008, a profile's network — TCP on the ports it names and nothing else. No thread is given one yet. The Tech Lead ratified what the piece found on 2026-11-20, and decided its `listen` limit is to be closed |
| 0.22 | 2026-11-20 | E. Crespo (assisted draft) | Delta `2026-11-model-relay` (T-HRD-20), piece a2, at the Tech Lead's decision of 2026-11-20: REQ-SBX-008 gains its rule on listening — the loopback and the profile's ports only — and loses its sentence on connections arriving |
| 0.23 | 2026-11-21 | E. Crespo (assisted draft) | Delta `2026-11-model-relay` (T-HRD-20), piece a2, measured on the macOS runner: REQ-SBX-008's rule on listening gains its one exception, macOS, where `sandbox-exec` cannot enforce it: a listener on every interface is reached from outside, a limit the Tech Lead accepted on 2026-11-21 |
| 0.24 | 2026-11-21 | E. Crespo (assisted draft) | Delta `2026-11-model-relay` (T-HRD-20), piece b, under the Tech Lead's instruction of 2026-11-20: REQ-SBX-009, the model relay. No hosted thread is given one until piece c |
| 0.25 | 2026-11-21 | E. Crespo (assisted draft) | Delta `2026-11-model-relay` (T-HRD-20), piece c: REQ-ACP-007's `confined` and its disclosure, REQ-ACP-009's `relay` entry |
| 0.26 | 2026-12-01 | E. Crespo (assisted draft) | Delta `2026-12-acp-permission-coverage` (T-HRD-26, lead L03 of the 2026-11-30 audit): REQ-ACP-004 — an approved permission covers the location its approval showed and those its own decision allowed; any other listed location is decided again |
| 0.27 | 2026-12-01 | E. Crespo (assisted draft) | T-HRD-30 (lead L07 of the 2026-11-30 audit, addendum C of delta `2026-11-security-audit`): REQ-SBX-001 — an agent whose directory or `[sandbox] write` holds or lies inside a `.git` found walking up from it, or holds a repository below it, cannot be confined and is not launched |
| 0.28 | 2026-12-03 | E. Crespo (assisted draft) | Folds ratified delta `2026-12-desktop-fyne` (`ADR-0003`, `T-FYN-01` … `T-FYN-08`): §6.8 amends `REQ-DSK-001` to pure-Go Fyne v2 (zero WebView/WebKitGTK/WebView2), adds `REQ-DSK-004` (native VT widget, `fyne.Do` marshaling, headless `fyne/v2/test` suite + `xvfb` smoke), and closes `Q-F2-06` |
| 0.29 | 2026-12-04 | E. Crespo (assisted draft) | Folds approved delta `2026-12-acp-agents-auth-ui` (`T-AUI-01` … `T-AUI-06`): adds `REQ-ACP-010` (`claude-code`, `codex`, `gemini-cli`, `grok` ACP manifests + `RelayEnv`), amends `REQ-XAG-001` (`grok` detection) and `REQ-SBX-009` (multi-provider + OAuth Model Relay), and adds `REQ-DSK-005` (Fyne Desktop `Providers` tab + typed `Bridge` auth methods) |
| 0.30 | 2026-12-11 | E. Crespo (assisted draft) | Folds approved delta `2026-12-multi-agent-hooks-worktrees` (`DD-038`, `DD-039`, `T-AGH-01` … `T-AGH-14`): adds §6.23 with `REQ-CTX-009`, `REQ-AGP-001` … `006`, `REQ-HOK-001` … `006`, `REQ-WT-009`, `REQ-WT-010`, `REQ-CLI-012`, `REQ-TUI-013`, and `REQ-DSK-017` |
| 0.31 | 2026-12-12 | E. Crespo (assisted draft) | Folds approved delta `2026-12-semantic-index` (`DD-040`, `T-IDX-01` … `T-IDX-09`): closes `Q-F2-07` and adds §6.24 with `REQ-IDX-001` … `006` (100% pure-Go local-first hybrid semantic code index) |
| 0.32 | 2026-12-12 | E. Crespo (assisted draft) | Folds approved delta `2026-12-settings-and-onboarding` (`DD-041`, `T-CFG-04` … `T-CFG-12`): adds §6.25 with `REQ-CFG-004` … `007` and `REQ-ONB-001` … `003` (lossless settings/models patchers, JSON-RPC v1.82 §5.64, full-schema Settings UI & 5-step Onboarding Wizard in Desktop, Umbral Code, and `umb` CLI) |
| 0.33 | 2026-12-13 | E. Crespo (assisted draft) | Folds approved delta `2026-12-desktop-terminal-tabs-splits-and-thread-bindings` (`DD-042`, `T-MTB-01` … `T-MTB-10`): adds §6.26 with `REQ-WS-012`, `REQ-ORC-006`, `REQ-ORC-007`, `REQ-AGT-019`, `REQ-DSK-018` … `021`, and `REQ-CLI-013` (horizontal terminal tab bar, compact Workspaces rail, H/V splits with `pane.resize`, 1:N `thread_panes` bindings, confined `read_pane`, Live Agent Terminal split viewer, chronological thread grouping with Pinned top section, `⋮` Pin/Rename/Delete menu, dynamic auto-titles, and CLI parity) |
| 0.34 | 2026-12-13 | E. Crespo (assisted draft) | Folds approved delta `2026-12-rich-chat-media-and-artifacts` (`DD-043`, `T-RCM-01` … `T-RCM-10`): adds §6.27 with `REQ-DSK-022` … `024`, `REQ-CTX-010`, `REQ-LLM-012`, `REQ-AGT-020`, and `REQ-CLI-014` (Markdown chat rendering, inline chat image thumbnails & lightbox, multimodal audio/video attachments & `MediaPart` gateway forwarding, zero-CGo voice-note recording & inline audio/video playback, persistent downloadable `thread_artifacts` via `publish_artifact`, Desktop `Artifacts (N)` tray/cards, and `umb thread artifacts` CLI parity) |
| 0.35 | 2026-12-27 | E. Crespo (assisted draft) | Folds approved delta `2026-12-tui-unified-modes` (`DD-044`, `T-UMD-01`): adds §6.28 with `REQ-TUI-014` (launch CWD inheritance in `umbral-code`, unified full-screen `SHELL`/`AGENT`/`SETUP` modes without side-by-side agent split, persistent fixed viewport-clamped header, `libghostty` shell scrollback, and in-app mouse wheel, drag-select copy, right/middle-click paste, and header click navigation) |
| 0.36 | 2026-12-27 | E. Crespo (assisted draft) | Folds approved delta `2026-12-provider-role-routing-and-agent-files` (`DD-045`, `T-UMD-02`): adds §6.29 with `REQ-LLM-013` (per-provider `[providers.roles]` `plan`/`code`/`fast` + catalog heuristics across Google/Gemini, Anthropic, OpenAI, xAI/Grok, OpenRouter, Ollama) and `REQ-AGP-007` (`[agents] default_profile`/`default_subagent_profile` + declarative `.md` materialization in `umbral-code` and `umbral-desktop`) |
