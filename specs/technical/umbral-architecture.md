# Umbral MVP — Technical Design Document

## Metadata

| Field | Value |
|---|---|
| **Author** | Ernesto Crespo · assisted draft |
| **Status** | `DRAFT` |
| **Version** | 1.143 |
| **Date** | 2026-12-13 |
| **Related PRD** | `specs/prd/umbral-mvp.md` |
| **Related API Spec** | `specs/api/umbral-daemon-api-v1.md` |
| **Reference architecture** | `docs/ARCHITECTURE.md` · `docs/adr/ADR-0001-architectural-style.md` |

---


> **F1's ratified deltas are all written here.** The last, §9.4's `umb mcp` and §5.3e's
> extensions view, by T-F1-37.
>
> Written by T-F1-33: §5.1's live keys and `[api]` table, §7.2's `umbral_frames_refused_total` and
> §9.4's `umb limits`.
>
> Each task writes its part. Until then, the design is in `changes/_archive/2026-09-*`.

## 1. Context

Umbral is a local Go daemon (`umbrald`) that owns:

- the PTYs and their VT emulation;
- the blocks derived from shell integration;
- the agent runtime;
- the model gateway.

The clients (TUI and CLI in the MVP) are thin and speak JSON-RPC over a Unix socket. Separating the
lifecycle of shells and agents from the window's lifecycle is what enables durable sessions,
multiple clients and, later, background agents.

The style follows ADR-0001: local client-server, with the daemon as a **modular monolith**, a
**hexagonal** interior, a **microkernel** for tools and providers, and an in-process **event bus**.

## 2. Technical Goals

- **Correctness:** VT conformance is the foundation; no block loses output; every agent action is
  persisted before it is notified.
- **Performance:** added latency < 5 ms p95; `session.create` < 300 ms p95; search < 200 ms p95 with
  100,000 blocks.
- **Maintainability:** boundaries verified by `go-arch-lint`; unit coverage ≥ 75 % in `domain` and in
  the policy and router packages.
- **Operability:** traces per turn, metrics per provider, `umb status` as the diagnostic entry point.

## 3. Proposed Architecture

### 3.1 High-Level Diagram (MVP)

```mermaid
flowchart LR
  subgraph Clients
    TUI["umbral-tui"]
    CLI["umb"]
  end
  subgraph D["umbrald"]
    API["api JSON-RPC"]
    BUS(("bus"))
    WSP["workspaces"]
    SES["sessions"]
    AGT["agents"]
    INT["integrations"]
    CTX["context"]
    TOOLS["tools"]
    GW["llmgw"]
    MCPC["mcp client"]
    SEC["security"]
    STORE[("SQLite WAL + FTS5")]
  end
  subgraph Models
    LOC["Ollama / llama.cpp / LM Studio"]
    REM["OpenRouter / HF router / OmniRoute / openai-compat"]
  end
  EXT["MCP servers"]
  TUI --> API
  CLI --> API
  API --> BUS
  BUS --> WSP
  BUS --> SES
  BUS --> AGT
  WSP --> SES
  INT --> WSP
  API --> INT
  AGT --> CTX
  AGT --> TOOLS
  AGT --> GW
  AGT --> SEC
  TOOLS --> SES
  TOOLS --> MCPC
  MCPC --> EXT
  GW --> SEC
  GW --> LOC
  GW --> REM
  SES --> STORE
  AGT --> STORE
  SEC --> STORE
```

### 3.2 Components

| Component | Technology | Responsibility | Main REQs |
|---|---|---|---|
| `api` | own JSON-RPC 2.0 over a Unix `net.Listener` | handshake, auth, dispatch, notification fan-out with a per-client queue | SEC-003, SEC-007 |
| `tui` | Bubble Tea v2 (`charm.land/bubbletea/v2`), go-libghostty for the client's own renderer (DD-001) | tabs, panes, block list, keyboard, agent panel | TUI-* |
| `sessions` | `creack/pty`, go-libghostty, `shell/` bootstrap, `klauspost/compress/zstd` | PTY, VT, blocks, input lock, snapshots | TERM-*, BLK-* |
| `agents` | own runtime over ports | per-turn loop, modes, limits, cancellation, persist-first | AGT-* |
| `context` | `text/template`, a byte estimate of tokens (Q-03) | rules, attachments, git, budget, compaction; the skill store in `context/adapters/skills` — bundles checked, staged and renamed into `skills/` beside the database, recorded in `skills` (delta `2026-10-skill-store`); the catalog of enabled skills each turn lists, through `context/ports.SkillCatalog` (delta `2026-10-skill-catalog`) | CTX-*, SKL-001/002/004/006/007 |
| `tools` | microkernel registry | built-in tools and MCP adapter; JSON Schema validation; `skill_load` behind `tools/ports.SkillReader` (delta `2026-10-skill-catalog`) | AGT-002/006, MCP-001, SKL-004/005 |
| `llmgw` | `charm.land/fantasy` + native Ollama adapter | catalog, candidates per class, fallback, normalized streaming, usage | LLM-* |
| `mcp` | `modelcontextprotocol/go-sdk` | connection, reconnection with backoff, prefixing | MCP-* |
| `security` | own rules + `zalando/go-keyring` | policies, destructive patterns, taint, redaction, egress | SEC-*, AGT-004/009/013/014 |
| `store` | `modernc.org/sqlite` | migrations, repositories, FTS5 | Data Model |
| `workspaces` | own tree + SQLite | workspaces, tabs, panes, identifiers, layouts, rollup, restore | WS-*, TERM-009/010 |
| `waits` | server-owned, event-driven | pinned waits on threads and output | AUT-* |
| `integrations` | socket + env | external state reports, display metadata, authority | INT-* |
| `notify` | client channel | normalization, rate limit, typed reasons | NTF-* |
| `worktrees` | the `git` CLI ≥ 2.34 + SQLite | a thread's worktree outside the repository: create, diff with stable hunk ids, single hunks reverted, its file tree read and edited by the user, squash merge, discard, missing detection | WT-* (F2) |
| `hunks` | stdlib only | the unified-diff parser, the stable hunk id of REQ-WT-003, a patch of chosen hunks and a content with chosen hunks applied (delta `2026-10-hunks-file-tree`) | WT-003, DSK-002 |
| `handoff` | stdlib + `golang.org/x/sys` | the channel a newer `umbrald --takeover` takes the running daemon's sessions over: length-prefixed JSON frames with descriptors as `SCM_RIGHTS` on `handoff.sock`, the peer's uid and pid from the kernel (delta `2026-10-pty-handoff`) | HND-001, HND-002 |
| `remote` | the system's `ssh` + SQLite | remote daemons: one supervisor per host asks `umb remote endpoint` over ssh for the socket and token, forwards the socket with `ssh -N -L`, reconnects with backoff; `api` relays the protocol over it (delta `2026-10-remote-hosts`) | RMT-001, RMT-002, RMT-003 |
| `plugins` | the skill store's bundle reader + SQLite | declarative plugins: a manifest of commands, MCP servers, skills, detection manifests and key bindings, inspected and installed by digest into `plugins/` beside the database; its servers and skills added through their own modules' services (delta `2026-10-plugins`) | PLG-001, PLG-002 |
| `acp` | `github.com/coder/acp-go-sdk` over stdio | third-party agents hosted through a manifest: launch in an isolated home, `initialize`, `session/new`, prompt, the silence timer | ACP-* (F2) |
| `sandbox` | Landlock through `golang.org/x/sys/unix` (Linux) | confines a process to a profile — what it may write, what it may not read — through a helper that restricts itself and then becomes the command (delta `2026-11-sandbox-linux`) | SBX-* (Hardening) |
| `obs` | OpenTelemetry Go, `log/slog` | traces, metrics | OBS-* |

### 3.3 Main flow: US-003 scenario ("fix it")

```mermaid
sequenceDiagram
  actor U as User
  participant T as umbral-tui
  participant A as agents
  participant C as context
  participant S as security
  participant G as llmgw
  participant X as tools
  participant P as sessions

  U->>T: attaches failed block and types "fix it"
  T->>A: thread.send with @block
  A->>C: assemble prompt
  C->>S: redact content
  S-->>C: redacted content
  C-->>A: prompt within budget
  A->>G: stream with tools
  G-->>T: thread.delta
  G-->>A: tool call edit_file
  A->>S: decide policy
  S-->>A: allow in auto-edit inside workspace
  A->>X: edit_file
  A->>G: continue turn
  G-->>A: tool call run_command
  A->>S: decide policy
  S-->>T: approval.requested
  U->>T: approve once
  T->>A: approval.respond
  A->>X: run_command
  X->>P: run in the thread PTY
  P-->>A: block.closed exit 0
  A-->>T: thread.turn_finished end_turn
```

**Error and compensation flow:**

1. Provider returns 429/5xx or no first token within the deadline → `llmgw` tries the next candidate
   of the class (REQ-LLM-003). No candidates left → `PROVIDER_UNAVAILABLE` and the turn ends with
   `stop_reason = provider_error`.
2. Invalid call — an unknown tool, input that is not JSON, or input the schema refuses; empty
   input is `{}` → recorded `invalid_args`, counted, and answered with a repair message; the
   model's next step is its one retry, and an invalid call there ends the turn with `tool_error`
   (REQ-AGT-006). A step of only valid calls spends the retry. In the step that fails again, the
   calls before the invalid one keep their results and the ones after it are neither run nor
   recorded. A daemon-side fault (`ErrInvalidEnv`) is a plain tool `error`: no repair, no count
   (delta `2026-10-tool-call-repair`). The repair message carries the schema validator's own
   English text for each failing location — `list_dir: /: additional properties 'depth' not
   allowed` — never the error kind's Go value, which told the model nothing it could act on
   (delta `2026-10-us003-e2e`). A tool call the provider cannot read — Ollama reports `error parsing tool call` as an HTTP
   500 before any event or, streaming, as an error line after its reasoning — is marked
   `ErrMalformedToolCall` by the adapter. Before the first event it stays a 500, so another
   candidate is tried, without counting against its breaker. When the router gives up and any
   candidate failed that way, or the stream failed that way, the runtime counts an invalid call
   and asks the same step again once with a repair message added to the request, never stored —
   there is no call to answer — and a second unreadable step, or one in a repair step, is counted
   and ends the turn with `tool_error`. What the step streamed before is kept as any failed
   step's is, and the log line names the model, not the error, which carries the model's output
   (delta `2026-10-usf2-002-live`).
3. `thread.cancel` → the turn's `context.Context` is cancelled and the process groups the thread
   PTY's shell launched get `SIGTERM`; after 300 ms, `SIGKILL` (REQ-AGT-007). `thread.cancel`
   answers once the turn has recorded its end, leaving the thread `stopped` (delta
   `2026-10-thread-cancel`). The shell itself is
   kept (§5.3b; delta `2026-09-builtin-tools`, decision 9).
4. Daemon crash → messages and tool calls are already persisted (REQ-AGT-011). On restart, `running`
   turns become `stopped` and `pending` approvals become `expired`.
5. MCP server lost → a crash, or a call unanswered in 10 s, marks it `unavailable` and fails the
   pending calls; it is reconnected after 1, 2, 4, 8 and 16 s, and only a connection up for a
   minute resets the count. Its tools stay offered meanwhile and fail at once. A call the turn
   cancels leaves the server alone (REQ-MCP-003, delta `2026-10-mcp-client`).

## 4. Design Decisions

### DD-001: The daemon owns the VT state; clients render from bytes

- **Decision:** `umbrald` keeps an authoritative libghostty emulator per session. It is used for
  snapshots, block plain text and alt-screen detection. Clients receive raw bytes
  (`session.output`) and process them with their own renderer.
- **Alternatives:**

| Option | Pros | Cons |
|---|---|---|
| **A: VT in the daemon + bytes to clients (chosen)** | snapshots and blocks independent of the client; simple clients | double parsing (daemon and client) |
| B: the daemon sends cell diffs | single parse | complex custom protocol; couples clients to the cell model |
| C: VT only in the client | simple | no durability and no blocks without a connected client |

- **Consequences:** the snapshot sent on subscribe must be serialized in a format the client can
  replay (**Q-01**). The client's renderer is libghostty too, in `internal/tui/adapters/`, not a
  second VT implementation: the two sides parse the same byte stream, so two emulators would be two
  chances to disagree, and what the user sees would drift from what the block history recorded. The
  price is that `umbral-tui` links cgo and needs `task deps:ghostty`, the same as the daemon.

### DD-002: Blocks from OSC 133 / 633 / 7, with a degraded mode

- **Decision:** blocks derive from OSC sequences emitted by an injected bootstrap
  (`ENV`/`ZDOTDIR`/`--init-file` depending on the shell). No sequences within 5 s →
  `integration: none` (REQ-BLK-003).
- **Discarded alternative:** heuristics on the prompt; they are fragile with custom prompts
  (Starship, p10k).

### DD-003: Per-session input lock (`input_owner`)

- **Decision:** the agent's `run_command` runs in a **PTY dedicated to the thread** (not in the user's
  session). In the MVP the lock applies to that PTY and prepares the ground for Full Terminal Use (F2).
- **Consequence:** REQ-TERM-008 applies to sessions created by the agent when the user tries to type
  into them.

### DD-004: Gateway with task classes and ordered candidates

- **Decision:** the configuration declares classes (`fast`, `code`, `plan`, `embed`), each with an
  ordered list of `provider/model`. The MVP router applies, in order:
  1. offline filter (REQ-LLM-004);
  2. capability filter (tools, window);
  3. health;
  4. declared order.

  F2 (delta `2026-10-policy-router`, T-F2-11) adds vision to the capability filter, a circuit
  breaker per provider after health, and `[router] policy` in place of the declared order:
  `local-first` puts local candidates first, `cost` orders by price (an unpriced remote model
  last), `quality` keeps the declared order; ties keep it, and a pinned model is not reordered.
  `model.route` (API §5.40) answers the same plan a call walks. A breaker counts the failures a
  call falls back on — a 429, a 5xx, a transport failure, a missing first token — and opens at
  `breaker_failures` in a row for `breaker_cooldown`; then one call probes it, a first event
  closing it and a failure reopening it. A 4xx, an unsupported request or a cancel counts
  nothing, nor does a 500 that is the provider unable to read the model's tool call
  (`ErrMalformedToolCall`, §3.3 item 2), which still falls back; the breakers live in memory,
  kept across a reload.
- **How the router walks them** (T-F1-07, `internal/llmgw/router.go`):
  - A candidate must be in the catalog: not yet discovered, or `down` for any reason — offline
    included — it is skipped. The capability filter drops it when the request has tools and it
    has none, asks for a response schema or for reasoning it does not advertise, or does not
    fit its window, estimated at four characters a token plus `max_output_tokens`. A class
    with nothing left is `PROVIDER_UNAVAILABLE` before anything is sent (REQ-LLM-004).
  - The request is redacted once, before the first candidate (REQ-SEC-001, all content): the
    system prompt, every message, every tool call's arguments and result, every tool's
    description and every string in its input schema, and every string in the response
    schema (values; a schema's property names are sent as written). The caller's request is
    left as it was. The call's context
    carries its thread, so the egress row of the payload that left — the redacted one — names
    it (REQ-SEC-002).
  - **Fallback is decided before the first event reaches the caller.** A 429, a 5xx, a
    transport failure, a stream that ends empty, or no event within the first-token timeout
    (30 s remote, 120 s local) moves to the next candidate (REQ-LLM-003). The clock starts
    before the request is sent, so a server that holds its headers times out too. A 4xx or a request
    that could not be built ends the call. Once an event is delivered the caller has it, so a
    later failure ends the call rather than starting it again elsewhere. When the last
    candidate fails the call is `PROVIDER_UNAVAILABLE`.
  - An adapter that cannot carry what a request asks for — the Fantasy-based ones and
    reasoning or a response schema, until they do — refuses it before sending, and the
    router moves on without recording a call.
  - **Per-provider queues** (REQ-ORC-005, T-F2-04; delta `2026-10-parallel-turns`): a
    candidate's call first waits for its place in its provider's arrival-order queue, sized by
    the provider's `max_parallel` in `models.toml`: absent, one call at a time for a local
    provider and no limit for a remote one. The first-token clock, `first_token_ms` and the
    latency start once the call holds its place, so time spent behind another thread's call is
    never a timeout; it is logged as `queued_ms` at debug level. A call that must wait first
    yields the router's own `queued` event, and `sent` once it holds its place; no adapter
    produces either. The runtime holds the turn's stall clock between the two, for the main call
    and a compaction's alike, so the wait is not a stall but a provider silent once sent is. A call given up in the queue was never sent and records no
    `usage` row. The place is released when the provider's stream has returned, not when the
    call is abandoned, so a request dropped at its first-token timeout is closed before the next
    one is sent. The limit of a provider `max_parallel` does not name is recomputed from its
    locality on every reload. The breaker is consulted before the queue, so a probe waits there
    holding the breaker's one probe.
  - **Every call that was made is one `usage` row** (REQ-LLM-005), failures included, with
    status `rate_limited`, `timeout` or `error` and the error text. `first_token_ms` is NULL
    when no event arrived. The cost is `(in × price_in + out × price_out) / 10^6` micro-USD,
    rounded to the nearest unit; a model whose price the provider does not publish costs 0.
    A row that cannot be written is logged and does not fail the call.
  - These choices go beyond REQ-LLM-003 and REQ-LLM-005's text and are delta
    `2026-09-router-fallback`.
- **Meta-providers** (OpenRouter, OmniRoute) are just another candidate; their internal fallback is
  not duplicated.

### DD-005: Native Ollama adapter in addition to openai-compat

- **Decision:** Ollama uses the native `/api/chat` to send `num_ctx` (REQ-LLM-006), `keep_alive` and
  `format` with a JSON Schema. llama.cpp and LM Studio use openai-compat through Fantasy.
- **Consequence:** one more adapter to maintain, but it avoids Ollama's short default `num_ctx`.
- **`num_ctx` in every request** (T-F1-06, REQ-LLM-006): the provider's `[providers.options]
  num_ctx` when models.toml sets it; otherwise 32768, capped at the model's own window once
  discovery (`/api/tags`, `details.context_length`) knows it — never Ollama's default. `keep_alive`
  goes at the request's top level and every other option in `options`; `think` is sent only when
  the call asks (`true`/`false` or an effort level), `format` only with a schema. With tool calls,
  Ollama's `done_reason: stop` is reported as `tool_calls`, as the openai-compat adapter reports it.

### DD-006: Policy engine as a pure function

- **Decision:** `Decide(Action, Mode, Rules, Taint) → allow|ask|deny` with no I/O, tested with tables.
  Precedence, highest first:
  1. destructive patterns (always `ask`);
  2. `deny` rules;
  3. taint (`ask` for Exec/Network);
  4. mode (`ask` exposes only ReadOnly; `auto-edit` allows WriteFS inside the workspace; `full-auto`
     also allows Exec whose cwd is inside it);
  5. `allow` rules;
  6. mode default.
- **How it meets the §5.3 table:** an exposure step comes first, a destructive pattern is a floor a
  `deny` rule still overrides, `auto-edit` asks outside the write root whatever the `allow` rules,
  and rules read each command of a line — §5.3 "How the table and DD-006 meet" (delta
  `2026-09-policy-precedence`).

### DD-007: Persist before notifying

- **Decision:** the runtime writes the message, tool call or approval to SQLite in the turn's own
  goroutine, before publishing it on the bus (REQ-AGT-011). Accepted cost: ~0.2 ms per event with WAL.
  Streamed text is persisted chunk by chunk, reasoning is published only, and a write that fails
  stops the turn with `storage_error` (§5.3d; delta `2026-09-agent-runtime`, decisions 1 and 3).

### DD-008: Redaction at the egress edge

- **Decision:** redaction happens in `security` right before `llmgw` serializes the request. Local
  providers also receive redacted content (defense in depth and consistent prompts).
- **`egress_log`** only records non-loopback destinations. It is written by an HTTP transport
  under every adapter (T-F1-05, `llmgw/adapters/fantasyconv`), so model discovery is recorded as
  well as model calls; the row is written before the request is sent, and a row that cannot be
  written stops the request. The daemon's own requests, such as discovery, carry no thread.
- **The rules** (T-F1-04, `internal/security/domain/redact.go`) run in order, each match — or,
  for a `KEY=value` rule, the value only — becoming `[REDACTED:<rule>]`, and a match that already
  is nothing but placeholders is left alone, so redacting twice changes nothing — any other match
  is replaced whole, placeholders it holds included: `pem_private_key`
  (through `-----END…-----`, or to the end of a truncated text), `anthropic_key` (`sk-ant-`),
  `openrouter_key` (`sk-or-v1-`), `openai_key` (`sk-`, `sk-proj-`…), `github_token` (`gh[pousr]_`,
  `github_pat_`), `gitlab_token` (`glpat-`, `gldt-`…), `huggingface_token` (`hf_`),
  `aws_access_key_id` (`AKIA`, `ASIA`…), `aws_secret_access_key`, `gcp_api_key` (`AIza`),
  `gcp_private_key_id`, `jwt`, `slack_token` (`xox?-`) and `dotenv_secret` (an upper-case name
  with a `_`-separated segment `SECRET(S)`, `TOKEN`, `PASSWORD`, `PASSWD`, `PASS`, `PWD`, `KEY`,
  `APIKEY`, `ACCESSKEY`, `CREDENTIAL(S)` or `AUTH`, followed only by `_KEY`, `_SECRET`, `_TOKEN`,
  `_BASE`, `_VALUE`, `_DATA` or digits, and a value of 6 or more characters — so `MAX_TOKENS`,
  `BYPASS_CACHE`, `SSH_KEY_PATH` and `TOKEN_TTL` are not secrets).
  A rule bundle replaces the list (REQ-SEC-010).
- **The generic detector** (`high_entropy`) looks at runs of `[A-Za-z0-9+/=_-]`. REQ-SEC-001's
  two thresholds, ≥ 4.5 bits per character and ≥ 20 characters, are necessary and not sufficient
  ("only fires on"). Two things above them are still not secrets and are left alone: an Umbral id
  (`thr_` + ULID), which the model needs, and a token built like an identifier — split at `_ - + / =`,
  case changes and letter–digit boundaries, no more than a tenth of its characters in pieces
  shorter than three (`TestPolicyAutoEditWorkspace_REQ_AGT_013` reaches 4.56 bits). Measured on
  random keys: the filter costs about 0.05 %, but the 4.5-bit floor itself passes ~98 % of
  40-character keys, ~70 % at 32 and ~5 % at 24 — entropy over a string's own characters cannot
  reach 4.5 bits below 23 characters (log2 22 ≈ 4.46). Short keys of unknown formats rely on
  the named rules. A key containing a `.` is split into candidates, and a lower-case
  `password: …` is caught by no named rule. Delta `2026-09-redaction-thresholds`
  holds these decisions and the PRD amendment they need.

### DD-009: The daemon owns the workspace tree; the client only renders it

- **Decision:** `workspaces` owns workspaces, tabs, panes and their layout; the TUI keeps no private
  structure. Public identifiers (`w1`, `w1:t1`, `w1:p1`) are allocated by the daemon and are the
  addressing surface for the CLI, the API and future clients.
- **Alternative rejected:** keeping tabs and splits inside the TUI. That would make the layout
  unreachable from scripts, would force the F2 desktop client to reinvent it, and would leave no
  place to attach the rollup state.
- **Consequence:** a moved pane changes its identifier; the previous one stays an alias while the
  terminal lives (REQ-WS-007), so long-running commands that captured `UMBRAL_PANE_ID` keep working.

### DD-010: Snapshot plus sequenced events, instead of resynchronizing

- **Decision:** every notification carries a `seq` that is monotonic per session, and
  `session.snapshot` reports the `seq` it contains. A client subscribes first, buffers, takes the
  snapshot and then applies the buffered events with a higher `seq`.
- **Rejected:** having the client ask for a full state refresh after each reconnect: it is expensive
  and still leaves a gap.

### DD-011: Waits belong to the server and pin their turn

- **Decision:** `thread.wait` and the `wait` inside `thread.send` are resolved in the daemon with bus
  events, never by client polling. The wait is pinned to the turn in progress, so a later turn does
  not satisfy it, and `thread.send` with `wait` is one ordered submission.
- **Consequence:** a timeout does not prove that nothing was sent. The contract states it and the CLI
  repeats it, because the safe recovery is to read the thread before resending.
- **How it holds (delta `2026-10-wait-engine`):**
  - **Order and answers.** A wait subscribes before it pins, so no event between the two is lost.
    The daemon does everything a request must do before reading the next one, then answers the
    wait when it settles, out of order, while the connection keeps being served (API §1).
    Closing the connection ends its waits.
  - **A lossy bus.** The bus may drop events (§3), so a thread wait also re-reads the store
    once a second as a backstop. This is not the client polling this decision forbids: the
    client makes one call and gets one answer.
  - **A later turn never answers for the pinned one.**
    - A turn's end event carries the state its end wrote.
    - The runtime remembers the last 4096 ends of its run.
    - A wait that reads a later turn first takes the pinned turn's own end from either of
      those, or answers `unknown`. `unknown` also covers a turn that ended before the daemon
      started and one whose end could not be written.

### DD-012: One state authority per pane, with a fixed precedence

- **Decision:** the attention state of a pane comes from exactly one source, in this order:
  1. Umbral's own agent, for the panes of its threads (it cannot be displaced). A thread hosted by
     an ACP agent is the same authority for the pane whose live session it owns: its attention
     state is written by the same runtime, turn by turn, and its terminals are sessions outside
     the workspace tree (REQ-ACP-002, delta `2026-10-acp-client`);
  2. an external integration that reported with `pane.report_state` and has not released authority;
  3. Umbral's own derivation from the block lifecycle (`running` → `working`, closed → `idle`).
- **Rationale:** the failure mode to avoid is two sources disagreeing. Screen heuristics are
  deliberately left out of the MVP: they are fragile and they would be a third source of truth.
  Third-party agent detection arrives in F2 as the lowest-priority layer, behind hooks and ACP.
- **Detection labels and never decides** (delta `2026-10-agent-detection`, T-F2-10). It names the
  agent running under a pane's shell — `Pane.detected_agent`, from manifests matched against the
  process table — and the state source that agent's manifest declares, but it is not an input of
  this precedence: a detected agent's pane keeps whatever state the three sources above give it
  until the agent itself reports through hooks or ACP. No scan announces `pane.state_changed`.
- **Consequence:** display metadata is a separate channel (DD-013) precisely so that improving what
  is shown never requires touching the state that drives waits.

### DD-013: Semantic state and presentation are different channels

- **Decision:** `pane.report_state` carries semantics; `pane.report_metadata` carries presentation
  (title, displayed name, state labels, tokens with TTL). Metadata never alters waits, rollups or
  notifications, has bounded size and does not survive a restart.

### DD-014: Restore in tiers, each with a written guarantee

| Case | Processes | Structure | Recent screen | Thread |
|---|---|---|---|---|
| Client detaches | keep running | returns | from the live terminal | keeps running |
| Daemon restart | lost | restored (REQ-TERM-009) | only with `pane_history` (REQ-TERM-010) | history restored, turn `stopped` (REQ-AGT-017) |
| Daemon update (restart) | lost | restored | as above | as above |
| Daemon update (`umbrald --takeover`, F2; not under a systemd unit, where it is refused and the unit is restarted as in the row above) | keep running | kept | from the live terminal | kept; refused while a turn runs |

Live PTY handoff between daemon versions is F2 (T-F2-40, delta `2026-10-pty-handoff`). A new
`umbrald --takeover` dials the running daemon's `handoff.sock`, which is 0600 and accepts only
a peer of the same uid outside any agent's terminal. It speaks length-prefixed JSON frames with descriptors as `SCM_RIGHTS`
(the leaf `internal/handoff`), in named steps: `connect`, `hello`, `quiesce`, `transfer`,
`adopt`, `start`, `confirm`.

- **Hello.** A daemon systemd runs as its unit (`SYSTEMD_EXEC_PID` equal to its own pid; an
  inherited value names another process) refuses: its
  exit would end its unit, and the unit's stop would kill the shells it handed over, which are
  still the unit's processes. It says to run `systemctl --user restart umbrald` instead
  (delta `2026-10-service-units`). Under launchd a handoff goes ahead (that delta's decision 4).
- **Quiesce.** The old daemon refuses while a turn runs, before it pauses anything. Otherwise it stops accepting, closes
  every client and parks each drain between two reads with a deadline on a pollable
  duplicate of the master.
- **Transfer.** It sends the API listener, both `flock`s and each session: the master and pid,
  the emulator snapshot, the sequence number, and the recorder, plain-text and scanner state.
  Each descriptor goes as a duplicate, because `os.File.Fd` would make the shared description
  blocking.
- **Adopt and start.** The new daemon watches each shell through a pidfd (Linux) or `NOTE_EXIT`
  (macOS) and records `exit_code` NULL. It skips `Recover`, the bootstrap sweep and the
  restore, reads back the focus only, and still runs the `pane_history` purge. It starts its
  drains and accepts only after the old daemon answers `released`, or closes the connection
  having let go.
- **Failure.** It exits 75 naming the step. Any failure before `ready` resumes the old daemon
  with its sessions untouched (REQ-HND-002).

Clients reconnect and resume from `session.snapshot`. The TUI and the desktop dial again on
their own and attach every pane from a fresh snapshot (T-F2-42, §5.3h).

### DD-015: The protocol schema is generated from the code

- **Decision:** the binary can print the JSON Schema of the protocol and CI compares it against the
  API Spec (methods, error codes, notifications). A method that exists in code but not in the
  document turns CI red.
- **Rationale:** it is the cheapest mechanism that keeps Art. 9 ("code and spec must never diverge
  silently") from depending on discipline alone.

### DD-016: Rule material is signed, and recovery never depends on the network

- **Decision:** the redaction rules and the destructive-pattern list travel as a versioned bundle
  with a detached Ed25519 signature. The daemon verifies the signature against a trust store of
  public keys, refuses downgrades, and on three consecutive failures — or with no valid key — it
  disables remote updates and keeps working with what it already has.
- **Key loss is the case that had to be designed for:** `rules.rollback` returns to the previous
  verified bundle and `rules.reset` returns to the rules built into the binary. Both work offline
  and need no key, so losing the signing key degrades the update channel but never the product.
  The local override directory is never touched by any of this, and it can only add rules: a
  built-in or bundled rule is replaced or dropped by a signed bundle alone. `umbral_config` is
  reserved beside the three `unknown` names (delta `2026-12-local-rules-add-only`).
- **Rejected:** TLS alone. The threat is a compromised endpoint, and TLS does not address it.
- **Cost accepted:** key management (creation, rotation, revocation) and the release process that
  signs each bundle. `docs/runbooks/rule-signing.md` carries it: the Tech Lead is the sole signer,
  the key lives only in an `age`-encrypted offline file with a separate backup, it never enters
  CI, and it rotates yearly. Delta `2026-09-rule-signing-custody` states what follows.
- **Formats:**
  - A bundle is the exact bytes of a UTF-8 JSON document whose top-level `version` is a positive
    integer. The built-in rules are version 0.
  - Its signature is fetched from `[update] rules_url` + `.sig` and holds
    `{"signatures":[{"fingerprint":"SHA256:…","sig":"<base64>"}]}`: Ed25519 over the bundle's
    exact bytes.
  - A public key is its 32 raw bytes in standard base64. Its fingerprint is `SHA256:` and the
    unpadded standard base64 of SHA-256 over those bytes.
  - A bundle verifies when some entry names the fingerprint of a valid key (no `revoked_at`) and
    checks out; `verified_with` records the most recently added such key. It is `unknown_key`
    only when no entry names one.
  - A fetched bundle whose SHA-256 equals the active one's is up to date. It is not a rejection:
    nothing is notified and nothing counts toward the three failures.
  - A fetch that fails — network, HTTP error, 404 — is logged and retried at the next check. It is
    not a failed verification: only a bundle that arrived and was rejected counts.
  - Keys are named by fingerprint on the wire. Their ids are `key_` + ULID (Art. 6).
  - The rules travel as `{"version"?, "redaction"?: [{"name", "pattern", "group"?}],
    "destructive"?: [{"name", "pattern"}]}`, decoded strictly: names match `^[a-z0-9_]{1,64}$`
    and are unique per list, patterns are RE2 of at most 4096 bytes, at most 256 entries a list.
    A local override file has the same shape and its `version` is ignored. A `null` document, an
    unknown member (a `group` on a destructive entry included) or trailing content is invalid.
- **Layers (delta `2026-10-rule-overrides`):** the base is the built-in rules, or the active
  bundle, which replaces them whole. Each file of `$XDG_CONFIG_HOME/umbral/rules/` is layered on
  the base in lexical order and runs before it, and the base is kept whole: an entry with a
  base rule's name applies beside it, never in its place, so no unsigned local file removes or
  disables a built-in or bundled rule — only a signed bundle may (delta
  `2026-12-local-rules-add-only`, T-HRD-27). Between local files, a later entry replaces an
  earlier one of the same name. Only regular `*.json` files of at most 1 MiB are read, never through a link, once at
  start. An invalid file is skipped whole with a warning naming it and the reason.
  `cmd/umbrald` holds one active set whose policy the agent runtime and `policy.explain` both
  read, and whose redactor every redaction uses.
- **Applying a bundle (delta `2026-10-signed-rule-bundles`, T-F1-30):** `internal/security`'s
  `Rules` manager owns the decision, over a `RuleStore` port whose SQL adapter writes migration
  0006's tables (Data Model §2.4e).
  - Order: an identical digest is up to date; a digest in `rule_rejections` is skipped silently;
    otherwise the signature (`unsigned`, `unknown_key`, `invalid_signature`), the document
    (`invalid_bundle`: invalid rules or a `version` not positive) and the floor (`downgrade`):
    the higher of the active version and the highest version ever applied, so a reset does not
    let a compromised endpoint replay an older signed bundle. Unverified bytes are never parsed,
    so a rejection before the signature carries version 0.
  - A rejection writes its `rule_rejections` row, the failure count and an `egress_log` row
    `umbral-rules:rejected:<reason>` in one transaction, then counts
    `umbral_rule_updates_rejected_total`, announces `rules.update_rejected` and — through
    `cmd/umbrald`, which subscribes before the manager starts — raises a user notification under
    `umbral:rules`. The rules in force stay. A rejected bundle is never retried; rejections are
    keyed by the bundle's digest, so an endpoint serving the real next bundle with a bad `.sig`
    blocks that one bundle, and the project publishes the next version (accepted).
  - A verified bundle is stored with its exact bytes and `verified_with`, the former active row
    becomes inactive and rows other than the active, the previous and `builtin` are pruned —
    persisted before the active set's base changes (DD-007). At start the active row's bytes are
    checked against its digest; a mismatch falls back to the built-in rules with an error.
  - **Fail closed:** the third consecutive rejection sets a latch, a bundle applied resets the
    count, and a failed fetch or a skipped repeat neither counts nor resets. The store ending up
    without a valid key sets it too, once it has ever held one, so a fresh install takes the first
    key its seed brings. Only `rules.key.add` (or `rotate`'s add) clears it; with it set the
    fetcher makes no request.
  - **Rollback and reset** need no key, no network and no clear latch. `rules.rollback` makes the
    previous bundle active, deletes the row it left and remembers that digest as `rolled_back`;
    `rules.reset` makes `builtin` active and remembers the former digest as `reset`, keeping the
    remote rows for a later rollback. Neither is a rejection.
  - Every trust-store change is a `trust_key_events` row (REQ-SEC-014). `umb rules key add` and
    `rotate` take `--confirm FINGERPRINT`; without it they print the fingerprint and call nothing.
    Removing the last valid key needs `--force`.
  - `tools/rulesign` (`keygen`, `sign`, `verify`) is the runbook's signing tool; it depends on
    `security-domain` only, so `verify` runs the daemon's own verification.
- **Trust on a fresh install:**
  - The binary embeds the project's public keys, a `retired` list and a `revoked` list
    (`internal/security/adapters/rules/trustseed/seed.json`, embedded; it carries the
    project's key `umbral-rules-2026a` since T-HRD-01, each key created offline by the Tech Lead,
    runbook §4.1), matched by fingerprint. `retired` only keeps a
    rotated-out key's `source` as `builtin`.
  - On start the daemon adds each seed key `trust_keys` lacks, and revokes each listed one not
    yet revoked.
  - The seed never re-enables updates that REQ-SEC-015 disabled. Only a manual
    `rules.key.add` does, and it does so even for a key the seed already inserted.
  - Removing a key sets `revoked_at` rather than deleting the row, so a removed seed key stays
    removed.
- **Planned rotation never revokes:** during the overlap, bundles carry both signatures. The
  retired key moves to the seed's `retired` list, but installed stores keep it. Revocation is for a compromise.
- **Revoking a key discards what it verified:**
  - Every bundle the key verified goes, together with the memory of downgrade rejections.
  - The active bundle stays if it survives. Otherwise the newest remaining `remote` bundle, or
    the built-in rules, becomes active. It is never a `local` row, and the override directory is
    never touched.
  - The highest surviving version becomes REQ-SEC-013's floor (`highest_version`).
  - Without this, a stolen key could sign an enormous version and lock every legitimate bundle
    out.

### DD-017: Waits are observable and cancellable, and a stall is not a failure

- **Decision:** the daemon keeps an inventory of active waits (`wait.list`) with age and a stalled
  flag, allows cancelling a wait without touching what it observes (`wait.cancel`), and marks a turn
  `stalled` when it produces no model event, tool call or output within the window.
- **Rationale:** the realistic failure is not an attack, it is a script that leaks waits or a
  provider that stops answering. Exceeding a limit degrades that operation, never the connection.
- **Consequence:** `stalled` is informational. Umbral notifies and offers the choice; it never kills
  a turn on its own, because a local model can legitimately take minutes.
- **How (delta `2026-10-wait-monitoring`, T-F1-31):**
  - **The inventory.** `internal/waits` registers every wait — `thread.wait`, `thread.send`'s
    `wait` and `block.wait_output` — under a `wt_` id and the connection holding it, before it
    subscribes. The 32-per-connection limit is checked there, over every kind, so a leak is
    refused with `VALIDATION_ERROR` before it costs a subscription, and the connection stays.
    `wait.cancel` ends the wait with `CANCELLED` and touches nothing it observed.
  - **Stall detection lives in the agent runtime,** which already sees every event of its turns:
    `publish` updates a running turn's activity clock before the event reaches the bus, so the
    bus's backpressure can lose no activity. A ticker marks a turn idle for its window stalled,
    publishes `thread.stalled` once and counts `umbral_waits_stalled_total`; the next activity
    clears the mark silently. A turn awaiting an approval waits for the user and never stalls.
  - **Output counts as activity.** `sessions` and `agents` may not import each other, so
    `cmd/umbrald` follows `block.started` (a block carrying a `thread_id` ties its session to
    that thread) and `session.output` on two subscriptions, so an output flood cannot push out
    the ownership, and calls the runtime's `NoteOutput`.
  - **The window** is `[waits] stall_local_s` when any candidate of the thread's model or class
    is a local provider (`Router.Local`), and `stall_remote_s` otherwise.
  - **The report rate** lives in `integrations`: a sliding one-second window per source, 10
    kept reports, shared by `pane.report_state` and `pane.report_metadata`, checked after
    validation and the pane's resolution, and counting only reports that were written. A discarded report answers as a kept one would, writes nothing and counts
    `umbral_reports_rate_limited_total`; it does not use up the window. `release_state` is not
    limited.

### DD-018: Composable Agent Harness & Four-Loop Stack (H1, H2, H4)

- **Decision:** Separate the agent's execution machinery (the **harness**) from the core turn loop in `internal/agents` through a composable middleware pipeline (`internal/harness`) implementing a four-loop architecture:
  1. **Loop 1 (Execution):** `BeforeTurn`, `BeforeModel`, `AfterModel`, `BeforeTool`, `AfterTool`, `OnError` hooks; parallel `ReadOnly` tool fan-out with deterministic result ordering; `DoomLoopMiddleware` (fingerprints repeated `(tool, args/target, error)` cycles and injects a corrective nudge or stops thrashing); sliding-window `ToolRepairMiddleware` (replacing brittle 1-shot `StopToolError` aborts); `OffloadMiddleware` (persists large tool outputs as durable artifacts and places compact pointers in context); and cache-safe compaction (keeping `req.System` prefix immutable for KV prompt caching and reusing persisted compaction checkpoints across turns).
  2. **Loop 2 (Verification Gate):** `BeforeStop` hook executing bounded deterministic verifiers (e.g. `go test`, build, lint) and optional opt-in `RubricMiddleware` before accepting `end_turn`, feeding concrete failure output back into Loop 1.
  3. **Planning & Scoped Subagents (H2):** `plan_update` built-in tool backed by `threads.plan_json`, `thread.fork` checkpointing at step `N`, and `delegate_subagent` spawning child threads (`threads.parent_thread_id`) with inherited/narrowed mode, sub-budget, taint propagation, and worktree/sandbox isolation.
  4. **Loop 3 (Event-Driven Triggers, H4, opt-in):** `internal/triggers` launches scoped threads from local events (failed command blocks, git/fs hooks, local cron) behind mandatory rate limits, cost/step caps, offline guards, and policy floors (`security.Decide()` is never bypassed).
- **Rationale:** Empirical Umbral benchmark reports (`US-003`, `US-F2-001`, `US-F2-002`) demonstrated oscillation loops, premature `end_turn` with broken builds, brittle single-attempt tool-repair aborts, and cache-hostile compaction. Composable middleware isolates each concern behind pure domain contracts (Art. 3) without inflating `turn.go`.
- **Consequence:** Every harness middleware is independently unit-testable, configurable via `[harness]` profiles in `config.toml`, and strictly subordinate to `security.Decide()` and OS sandbox confinement (Art. 5).

### DD-019: Local-First Trajectory Store & `agentevals` Engine (H3 — Loop 4)

- **Decision:** Persist durable turn records, step/compaction/approval/policy spans, and human/automated annotations locally in SQLite WAL (`internal/traces`, migration `0013`), and implement a pure-Go evaluation engine (`internal/evals`, migration `0014`) modeled on `langchain-ai/agentevals` with zero mandatory cloud or SaaS dependency:
  - **Deterministic Trajectory Matchers (default, zero LLM cost, 100% offline):** `strict`, `unordered`, `subset`, and `superset` trajectory modes combined with `tool_args_match_mode` (`exact`, `ignore`, `subset`, `superset`) and per-tool custom overrides, plus workspace/shell/diff/policy/zero-egress state graders.
  - **Opt-in LLM-as-a-Judge Evaluators:** reference-free and reference-based trajectory rubrics routed through Umbral's own `llmgw.Router` (supporting local Ollama/yzma offline as well as Anthropic, OpenAI, Google Gemini, xAI, and OpenRouter under redaction and `egress_log`).
  - **Hill-Climbing Flywheel:** `umb trace list|show|annotate|export`, `umb eval dataset from-trace`, `umb eval run|compare` (`pass@k`, `pass^k`, cost, latency, tool-error rate, `--baseline` and `--fail-under` regression gates), plus Fyne Desktop's **Traces & Evals** tab and TUI `alt+t` inspector.
- **Rationale:** OTel export alone vanishes without an external collector, and `Runtime.ends` is volatile memory. Making SQLite traces the canonical local source of truth preserves Art. 4 (local-first privacy) while turning every failed turn into a one-command regression test.
- **Consequence:** `internal/obs` remains an isolated leaf sink; `internal/traces` and `internal/evals` enforce redaction on export and keep all `trace.*` and `eval.*` RPCs `userOnly`.

### DD-020: Background Agents Queue & Worktree Isolation (F3a)

- **Decision:** Persist asynchronous background agent jobs in SQLite WAL (`background_jobs`, migration `0016`, `internal/background`) with mandatory git worktree isolation (`REQ-WT-001`), per-job step/token/cost/timeout budgets, and a strict policy ceiling (`auto-edit` max by default; `full-auto` permitted strictly when kernel OS sandbox confinement is actively enforcing). All `background.*` RPCs are `userOnly`.
- **Rationale:** Long-running autonomous tasks must survive daemon restarts without mutating the developer's main checkout or escaping budget and policy boundaries.
- **Consequence:** `internal/background` owns job state transitions and restart recovery while delegating thread execution and worktree lifecycle through ports wired in `cmd/umbrald`.

### DD-021: MCP Server & ACP Server Transports and Policy Mediation (F3b)

- **Decision:** Expose Umbral as both an MCP Server (`internal/mcpserver`, `umb mcp serve`) and an ACP Server (`internal/acpserver`, `umb acp serve`) over **stdio by default** (zero open TCP ports) and opt-in **Streamable HTTP strictly bound to `127.0.0.1`** with constant-time bearer token authentication. All read and mutating operations route through `umbrald`, redact secrets (`REQ-SEC-004`), and pass through `security.Decide()`.
- **Rationale:** External editors (Zed, Neovim, JetBrains, VS Code) and external agents can leverage Umbral's terminal blocks, workspaces, worktrees, traces, evals, and agent runtime without weakening Art. 4 (local-first) or Art. 5 (safety/secrets).
- **Consequence:** Non-loopback bind addresses are rejected at startup; external ACP/MCP clients can never bypass `userOnly` gates or escalate permissions.

### DD-022: Pure-Go `wazero` WASM Plugin Sandbox (F3c)

- **Decision:** Execute WebAssembly plugin modules inside `internal/wasm` using pure-Go `github.com/tetratelabs/wazero` (zero cgo, Art. 1), enforcing SHA-256 digest pinning, memory page limits, wall-clock execution timeouts, and capability-based WASI confinement (no raw sockets, explicit directory mounts only). Register trusted tools as `wasm_<plugin>_<tool>` (`internal/tools/adapters/wasmtools`) with mandatory `tainted = true` output propagation (`REQ-SEC-006`).
- **Rationale:** Pure-Go `wazero` preserves cross-platform single-binary builds (Linux/macOS/Windows) without adding native C/Rust runtime dependencies while isolating untrusted plugin code.
- **Consequence:** WASM tools run strictly subordinate to `security.Decide()` and taint any turn that consumes their output.

### DD-023: Post-Quantum Hybrid Cryptography (`2026-12-post-quantum-crypto`)

- **Decision:** Adopt NIST-standardized hybrid post-quantum cryptography across Umbral's four cryptographic boundaries while preserving 100% backward compatibility with `v0.1.0` keys and peers:
  1. **Transport (`REQ-SEC-021`):** `security/domain.PQCTLSConfig()` sets `MinVersion: tls.VersionTLS12` and `CurvePreferences` starting with `tls.X25519MLKEM768` (FIPS 203) before classical curves, wired into outbound HTTP clients (`fantasyconv`, `rules/fetch`, `builtin/fetch`, `obs/telemetry`).
  2. **Rule-bundle signatures (`REQ-SEC-022`):** `security/domain` and `tools/rulesign` support hybrid `ed25519+mldsa65` (Ed25519 + NIST FIPS 204 ML-DSA-65 via pure-Go `cloudflare/circl/sign/mldsa/mldsa65`, permitted in `security-domain` via `.go-arch-lint.yml` `canUse`) with a strict AND-combiner requiring both classical and PQC signatures to pass.
  3. **Integrity digests (`REQ-SEC-023`):** `security/domain.Digest` and `VerifyDigest` provide constant-time verification for `sha256:`, `sha3-256:`, and `sha3-512:` (FIPS 202).
  4. **At-rest sealed envelopes (`REQ-SEC-024`):** Pure Go stdlib `X25519 + ML-KEM-768` (`crypto/mlkem` + `crypto/ecdh`) combined via domain-separated `SHA3-256` KDF into `AES-256-GCM` with AAD binding.
- **Rationale:** Hybrid classical + PQC combiners guarantee security even if either the classical or post-quantum primitive is later broken, with zero cgo and full cross-platform portability (Linux/macOS/Windows).
- **Consequence:** Existing `Ed25519` trust seeds (`umbral-rules-2026a`) continue verifying unchanged; operators can rotate smoothly to `rulesign keygen --pqc` keys at any time.

#### DD-024 · Protected State/Credential Write Floor, Live PTY CWD & Desktop CWD/Mode Controls (`2026-12-home-cwd-and-state-floor`)
- **Decision:**
  1. `cmd/umbrald` populates `Policy.ProtectedWrites` (`REQ-SEC-025`, `T-HRD-42`) with the symlink-resolved paths of `$XDG_CONFIG_HOME/umbral`, `$XDG_DATA_HOME/umbral` (`umbral.db`), `$XDG_RUNTIME_DIR/umbral` (sockets/token), `$HOME/.ssh`, and `$HOME/.gnupg`, ensuring working inside `$HOME` never auto-approves writes into daemon state or user credentials.
  2. On Linux, `sessions.Service.LiveCWD` falls back to `/proc/<pid>/cwd` for running PTY shells so `workspaces.Service` snapshots reflect the shell's live working directory even when custom prompts suppress OSC 7.
  3. `internal/context/domain/templates/system.tmpl` explicitly distinguishes Umbral's built-in tools from external MCP server path restrictions.
  4. `umbral-desktop` exposes an editable `CWD` input (with `~/` expansion) on workspace creation in the left rail, displays thread `CWD` in thread detail, and allows selecting/updating thread mode (`ask` / `normal` / `auto-edit`) via `thread.update`. With multi-root workspace context (`DD-028`, `REQ-WS-009`, `REQ-DSK-009`), the `Threads` list omits an upfront `CWD` entry and resolves new-thread `cwd` automatically (`ssh:<host>` remote CWD → first existing attached `workspace_context` folder → focused pane/workspace `cwd` when it exists on disk → `$HOME`, protected by `REQ-SEC-025`).
  5. Inherited pane startup (`workspaces.Service.Restore`, `CreateTab`, and `SplitPane` when `cwd` is omitted) falls back to the user's home directory with a warning log when a persisted/inherited `cwd` no longer exists on disk (`os.ErrNotExist`), while explicit caller-supplied nonexistent `cwd` values (`workspace.create`, `pane.split` with explicit `cwd`) continue to return `VALIDATION_ERROR`.
  6. Client daemon autostart (`internal/client.Connect`, `REQ-CLI-003`) monitors the launched `umbrald` process for early exit and surfaces newly written error diagnostics from `umbrald.log` (including a `chmod 600` remediation hint on `0022` config-mode failures) inside `UnavailableError` without stalling for the full `StartTimeout`.
- **Rationale:** Enables productive agent workflows in `$HOME` subdirectories (e.g. `~/books`) without weakening daemon state or credential isolation.
- **Consequence:** `T-HRD-42` closes Security Audit Pass 2 deferred surface #2 while eliminating stale-CWD and MCP-vs-builtin confusion in desktop sessions.

#### DD-025 · Security Audit Pass 2 — Defense-in-Depth Hardening (`2026-12-security-audit-pass2`)
- **Decision:** Close the remaining 13 deferred surfaces from `docs/security/audit-2026-11-30/coverage-ledger.json` in three prioritized phases (`REQ-SEC-026` … `REQ-SEC-038`, `T-HRD-43` … `T-HRD-55`):
  - **Phase 1 (High):** Runtime socket/token exclusion from confined sandbox profiles and child env scrubbing (`REQ-SEC-026`), Git control-file write floor in `security/domain` (`REQ-SEC-027`), defensive `git -c` flags in `worktrees/adapters/gitcli` (`REQ-SEC-028`), and refusal of `full-auto` on non-worktree hosted ACP threads (`REQ-SEC-029`).
  - **Phase 2 (Medium):** Owning-pane peer binding on `pane.report_*` / `notification.show` / `agent.explain` (`REQ-SEC-030`), `agent-terminal` `thread.send` attachment bounds & tainting (`REQ-SEC-031`), `env`/`cwd` injection validation across session/workspace/plugin RPCs (`REQ-SEC-032`), canonical sanitized MCP tool-call summaries (`REQ-SEC-033`), delimited/sanitized block & `run_command` context (`REQ-SEC-034`), and ANSI/bidi sanitization in `umb` CLI output (`REQ-SEC-035`).
  - **Phase 3 (Low):** Windows named-pipe owner-only SDDL + SID check + ConPTY handle isolation (`REQ-SEC-036`), strict size/symlink/permission checks & atomic rollback in `config.reload` (`REQ-SEC-037`), and OpenRouter HTTPS/PQCTLS/redirect/cache hardening (`REQ-SEC-038`).
- **Rationale:** Every deferred surface from the initial audit becomes covered by deterministic regression tests across Linux, macOS, and Windows.
- **Consequence:** Closes the 2026-11-30 security audit `coverage-ledger.json` with 0 remaining `deferred` entries.

#### DD-026 · Per-Provider Usage Observability, Desktop Themes/i18n & Collapsible Sidebar (`2026-12-ux-usage-themes-i18n`)
- **Decision:**
  1. **Usage summary (`REQ-OBS-006`):** Query the existing SQLite `usage` table (`internal/store/usage.go`) to aggregate `calls`, `ok_calls`, `error_calls`, `in_tokens`, `out_tokens`, and `cost_micro_usd` grouped by `provider` and by `(provider, model_id)` over `today`, `7d`, `30d`, or `all`. Expose `usage.summary` in `internal/api/usage.go`, `umb usage` in `cmd/umb/usage.go`, an `alt+u` overlay in `internal/tui/`, and a `Usage` tab in `cmd/umbral-desktop/fyneapp/`.
  2. **Desktop Appearance & Preferences (`REQ-DSK-006`, `REQ-DSK-007`, `REQ-DSK-008`):** Persist `[desktop]` keys (`theme`, `accent`, `language`, `sidebar_collapsed`) in `config.toml` via `internal/config/desktop.go` (atomic rewrite preserving comments/other sections, safe `0o600` permissions). `cmd/umbral-desktop/fyneapp/` implements 6 palette presets + optional custom hex accent in `UmbralTheme`, an embedded `en`/`es` i18n translator (`i18n.go`), a `Settings` tab (`settings.go`), and a top-bar collapse/expand toggle button (`«` / `»`) + `Ctrl+B` shortcut for the left workspaces rail.
- **Rationale:** Gives users immediate visibility into token spend per provider/model across all three clients and makes `umbral-desktop` comfortable on smaller screens and across preferred themes/languages without adding external dependencies or schema migrations.
- **Consequence:** Zero SQLite migrations; all desktop preferences remain local-first in `$XDG_CONFIG_HOME/umbral/config.toml`.

#### DD-027 · Strictly Local Git Config Versioning (`go-git/v5`), Agent Config Self-Use & On-Demand / Cross-OS QEMU Sandbox (`2026-12-config-git-and-ondemand-sandbox`)
- **Decision:**
  1. **Local-Only Pure-Go Config Versioning (`REQ-CFG-001`…`003`):** Introduce hexagonal module `internal/configver/{domain,ports,adapters/gogit}` using `github.com/go-git/go-git/v5` (`>= v5.19.2`, pure Go, zero CGo, zero `git` binary dependency). The repository lives strictly inside the user's local Umbral configuration directory (`$XDG_CONFIG_HOME/umbral` / `%APPDATA%\Umbral` / `~/Library/Application Support/Umbral`) with **no Git remotes and zero network/push capability** (Art. 4). Only allowlisted config files (`config.toml`, `models.toml`, `rules/*.toml`, `agents/*.toml`, `.gitignore`) are staged, and every file must pass Umbral's active redactor with zero secret matches before commit. Wire automatic local snapshots on startup, `config.reload`, `limits.set`, and rollback; expose `config.history`, `config.diff`, `config.snapshot`, and `userOnly` `config.rollback` over JSON-RPC, `umb config`, and Desktop `Settings`, plus agent built-ins `config_history`, `config_diff` (`RiskReadFS`), and `config_propose_change` (`RiskWriteFS`, `AllowAlways=false` via `UmbralConfig` floor).
  2. **On-Demand & Taint-Escalated Sandbox (`REQ-SBX-010`, `REQ-SBX-011`):** Extend `[sandbox] mode` with `"auto"` (in addition to `"enforce"` and `"off"`), add per-call `sandbox: "auto" | "on" | "off"` on `run_command`, auto-escalate tainted turns to kernel confinement where available, and register the ephemeral `sandbox_run` built-in tool (`isolation: "kernel" | "vm"`) failing closed when explicitly requested confinement is unavailable.
  3. **Windows Process-Isolation Adapter (`REQ-SBX-012`):** Add `internal/sandbox/adapters/winjob` providing Job Object resource/process caps and restricted child execution on Windows with honest `system.status` reporting.
  4. **Cross-OS QEMU MicroVM Adapter (`REQ-SBX-013`):** Add pure-Go `internal/sandbox/adapters/qemu` configurable via `[sandbox.qemu]` (`binary`, `kernel`, `initrd`, `memory_mb`, `cpus`, `accel = "auto"|"kvm"|"hvf"|"whpx"|"tcg"`), enforcing `-net none`, `-nodefaults`, scoped `virtio-9p` workdir mounts (never Umbral data/runtime or host `$HOME`), serial capture, and hard timeout teardown across Linux, macOS, and Windows.
- **Rationale:** Gives users and Umbral's agent safe, auditable, 1-command rollback of local configuration changes without ever pushing config to GitHub or external remotes, while providing defense-in-depth execution isolation (fast OS kernel confinement + optional hypervisor QEMU MicroVM) across Linux, macOS, and Windows.
- **Consequence:** Pure-Go `go-git/v5` is strictly isolated in `internal/configver/adapters/gogit` (`.go-arch-lint.yml`); upgrading to `go-git/v6` once GA is a single-adapter swap. Zero SQLite schema migrations.

#### DD-028 · Multi-Root Workspaces, 1-by-1 Folder Write Approval & Multimodal Context (`2026-12-multi-root-workspaces-and-multimodal-context`)
- **Decision:**
  1. **Multi-Root Workspace Context (`REQ-WS-009`, `REQ-WS-010`, migration `0017`):** Add `workspace_context` SQLite table storing N attached folders (repositories), files, and images per workspace, served via `workspace.context.list|add|remove|clear|set_write_approved` (`userOnly` writes) and broadcast via `workspace.context_changed`. Every attached folder defaults to `write_approved = false` (read-only) until individually approved 1-by-1 by the user.
  2. **Multi-Root Policy & Tools (`REQ-WS-011`, `REQ-CTX-006`):** Extend `security/domain.Action` and `tools/domain.Env` with `WriteRoots []string` containing ONLY `write_approved = true` workspace folders (plus the thread's own CWD/worktree), preserving `REQ-SEC-025` (`ProtectedWrites`) and `REQ-SEC-027` (`GitControlFile`) hard floors across every root. Inject a bounded `<workspace_roots>` manifest (git branch/dirty state + detected ecosystems) into turn context and add optional `cwd` to `run_command` targeting any attached workspace root.
  3. **Multimodal Images (`REQ-CTX-007`, `REQ-LLM-011`):** Add `KindImage` with magic-byte sniffing (`png`/`jpeg`/`webp`/`gif`, rejecting SVG and >10 MiB / >4 images), wire `llmgw/domain.Message.Images` through `fantasy.FilePart` (Anthropic, OpenAI, Google, xAI, OpenRouter) and Ollama `images[]`, auto-setting `Request.Vision = true` and respecting `router.offline`.
  4. **Antigravity-Style `+ Add Context` UX (`REQ-DSK-009`, `REQ-TUI-006`):** Provide `+` Add Context menu (`Files`, `Folder`, `Images`, `@ Mentions`, `/ Actions`), 1-by-1 folder write approval dialog, and removable context chips in both `umbral-desktop` (Fyne) and `umbral-tui` (`ctrl+a` overlay).
- **Rationale:** Enables multi-repository workflows (such as updating dependencies and validating builds across multiple repos in separate directories in one thread) and multimodal visual debugging without locking workspaces to a single CWD or weakening Umbral's per-root security boundaries.
- **Consequence:** Additive migration `0017_workspace_context.sql`; zero breaking changes to existing single-CWD workspaces or threads.

#### DD-029 · Canonical Application Metadata & About Surfaces (`2026-12-about-and-appinfo`)
- **Decision:** Introduce a pure stdlib leaf package `internal/appinfo` (registered in `.go-arch-lint.yml` with zero project or vendor dependencies) as the single source of truth for application identity, version/commit resolution (`debug.ReadBuildInfo()` fallback), copyright (`Copyright © 2026 Ernesto Crespo`), license (`Apache-2.0`), developer (`Ernesto Crespo`), contact email (`ecrespo@gmail.com`), and repository/issues URLs. Expose it to `cmd/umbral-desktop` through `internal/desktop/about.go` so `scripts/desktop_imports.sh` remains unchanged. Wire it into `umbral-desktop` (clickable logo/brand in `StatusBar` opening a localized `en`/`es` About dialog, `REQ-DSK-010`), `umbral-tui` (`alt+i` and `/about` overlay, `REQ-TUI-007`), and `umb about [--json]` (`REQ-CLI-011`).
- **Rationale:** Guarantees that Desktop, TUI, CLI, and packaging descriptors never drift on version, license, copyright, or contact details, and keeps About views 100% offline-capable (Art. 4).
- **Consequence:** Zero SQLite migrations and zero JSON-RPC wire changes; Flatpak metainfo `<project_license>` is aligned to `Apache-2.0`.

#### DD-030 · Embedded First-Party Base Skills & External Agent Export (`2026-12-builtin-umbral-skills`)
- **Decision:** Embed curated first-party Umbral base skills in a leaf `assets/skills` package (`builtinskills` in `.go-arch-lint.yml`, using `go:embed all:*` just like `shell/shell.go`) and serve them as an immutable in-memory overlay inside `internal/context/adapters/skills.Service` with `Origin: "builtin"` (`Source: "builtin:umbral"`). Persist user enable/disable toggles in the existing `skills` table (`source = "builtin:umbral"`, ignored by on-disk `Recover()`), allow explicit user shadowing via `skill.install --replace`, and refuse `skill.remove` on unshadowed built-ins. Introduce `tools/ports.SkillOriginReader` so `skill_load` returns `Tainted: false` strictly for compile-time embedded built-ins and `Tainted: true` for all user-installed skills, while every tool remains gated by `security.Decide()`. Provide offline `umb skill export-builtins <dest>` and `/skill <name>` composer shortcuts in Desktop and TUI.
- **Rationale:** Gives Umbral's own agent out-of-the-box procedural mastery of Umbral's CLI, multi-root workspaces, safety/worktrees/sandbox, MCP/ACP/WASM/triggers/evals, and remote SSH/recording workflows, while shipping portable standard `SKILL.md` packages usable by external agents (Antigravity, Claude Code, Codex, OpenCode) with zero SQLite migrations and tamper-proof embedded storage.
- **Consequence:** Zero SQLite schema migrations; optional `origin` field added to API §4 `Skill` (`omitempty`, backward-compatible).

#### DD-031 · Terminal & Agent Session Recording (`2026-12-session-recording`)
- **Decision:** Add hexagonal module `internal/recordings/{domain,ports,adapters/recstore}` + `internal/recordings/service.go` (registered in `.go-arch-lint.yml`) backed by forward-only SQLite migration `0018_recordings.sql` (`recordings` table, `rec_` ULID prefix) and `0600` files under `$XDG_DATA_HOME/umbral/recordings/`. Capture PTY output/resize/exit and agent delta/tool/approval/block/turn events through a buffered `bus.Bus` subscription (never blocking PTY I/O). Write standard asciicast v2 (`.cast`) with agent step markers (`"m"`) alongside correlated `.agent.jsonl` timelines. Run every chunk through a 512-byte sliding-window ANSI-aware streaming redactor before writing to disk and again on export; keep `capture_input = false` by default and auto-stop cleanly at `max_bytes_per_recording` (100 MiB default). Export open formats (`cast`, `markdown`, `jsonl`, `.tar.gz` `bundle` with SHA-256 manifest) via `userOnly` `recording.*` JSON-RPC methods, `umb record`, Fyne Desktop `● REC`, and TUI `alt+r` / `/record`.
- **Rationale:** Provides reproducible, lock-in-free recordings of both terminal sessions and agent reasoning/tool execution for debugging, demos, post-mortems, and audits while preserving Art. 4/5 secret redaction and non-blocking terminal latency.
- **Consequence:** Additive migration `0018_recordings.sql`; crash recovery at daemon startup finalizes any orphaned `recording`/`paused` rows.

#### DD-032 · Execution Target Selector (`This Computer` / `SSH Host`), Direct SSH Terminal & Remote Agent Execution, and Future Mobile Remote-Control Extensibility (`2026-12-execution-target-and-ssh-agent`)
- **Decision:** Add hexagonal module `internal/ssh/{domain,ports,adapters/{sshstore,sshconfig,sshclient,sshpty}}` + `internal/ssh/service.go` (registered in `.go-arch-lint.yml`) backed by forward-only SQLite migration `0019_ssh_targets.sql` (`ssh_hosts`, `ssh_` prefix; additive `execution_target TEXT NOT NULL DEFAULT 'local'` on `threads` and `sessions`). Introduce transport-agnostic `ExecutionTarget` (`local` | `ssh_direct` | `remote_daemon`), `SSHPTY` implementing `sessions/ports.PTY` over `golang.org/x/crypto/ssh`, and `tools/ports.TargetExecutor` routing `run_command`, `read_file`, `write_file`, `edit_file`, `list_dir`, `grep`, and `glob` to `SSHExecutor` (SSH `exec` + pure-Go `github.com/pkg/sftp`). Authenticate exclusively via `SSH_AUTH_SOCK` (`ssh-agent`) or OS-keyring-protected private keys; enforce strict `known_hosts` verification (`github.com/skeema/knownhosts`) with explicit SHA-256 TOFU confirmation (`ssh.host.trust_fingerprint`) and strict MITM rejection (never `InsecureIgnoreHostKey`). Enforce Art. 5 on every remote tool call: `security.Decide()` + destructive floor + `[SSH: <host>]` approval label, refuse `full-auto` with `VALIDATION_ERROR` on `ssh_direct` threads, return `Tainted: true`, and record remote executions in `egress_log`. Surface an Antigravity-style `This Computer` / `SSH Host >` selector in Desktop and TUI (`alt+h`), plus `umb ssh`.
- **Future Mobile Remote-Control Extensibility Blueprint (Android / iPhone, Roadmap F5):** Preserve three clean extension seams without adding dead code: (1) `ExecutionTarget` is an open enum extensible to future `mobile_bridge` / `container` targets; (2) `system.hello` client capability negotiation and `ClientKind` remain extensible to a future `ClientMobile = "mobile"` paired via revocable per-device scoped tokens (`read`, `approve`, `interactive`) over Zero-Trust transport (Tailscale / WireGuard / SSH reverse tunnel / mTLS — never an unencrypted public port), keeping local Unix-socket `userOnly` peer-UID guarantees intact; (3) because `umbrald` owns all sessions, recordings, threads, and approvals (`DD-001`), a future Android/iOS client consumes `session.snapshot`, thread streams, and `approval.respond` as a thin JSON-RPC client without duplicating agent logic.
- **Rationale:** Lets users operate both interactive terminals and Umbral's agent on remote Linux/Unix servers without installing `umbrald` remotely, while maintaining strict SSH host-key security, OS-sandbox honesty (no `full-auto` remotely), and a clean path to mobile remote control.
- **Consequence:** Adds pure-Go `github.com/pkg/sftp` (zero cgo) and additive migration `0019_ssh_targets.sql`; local execution behavior is bit-for-bit unchanged when `execution_target == "local"`.

#### DD-033 · Native Multi-Architecture Packaging Pipeline (`2026-12-multiarch-packaging`)
- **Decision:** Parameterize every Linux and Windows packaging builder/checker (`packaging/rpm/`, `packaging/flatpak/`, `packaging/snap/`, `snap/snapcraft.yaml`, `packaging/appimage/`, `packaging/windows/`, `packaging/desktop/syso_test.go`) to auto-detect host architecture (`amd64`/`x86_64` vs. `arm64`/`aarch64`), pin SHA-256 digests for `appimagetool-aarch64.AppImage` (`v1.9.1`) and `runtime-aarch64` (`20251108`), and expand `.github/workflows/ci.yml` and `.github/workflows/release.yml` to build and verify natively on 6 GitHub-hosted runners: `ubuntu-latest` (`linux/amd64`), `ubuntu-24.04-arm` (`linux/arm64`), `macos-latest` (`darwin/arm64`), `macos-15-intel` (`darwin/amd64`), `windows-latest` (`windows/amd64`), and `windows-11-arm` (`windows/arm64`). On `windows-11-arm`, CGo compiles via pinned Zig `zig cc -target aarch64-windows-gnu` when no native ARM64 `gcc` is installed, linking `rsrc_windows_arm64.syso` (`IMAGE_FILE_MACHINE_ARM64`) and emitting `Umbral-<version>-windows-arm64-setup.exe` (`ArchitecturesAllowed=arm64`).
- **Rationale:** Native builds eliminate cross-compilation blind spots and allow every package's smoke test, icon check, and binary version check to execute directly on its target CPU architecture while keeping Sigstore `--deny-self-hosted-runners` attestations intact across all 22 release packages.
- **Consequence:** Release `SHA256SUMS`, SLSA build provenance, and CycloneDX SBOM attestations expand from 11 to 22 verified packages; CycloneDX SBOM generation stays scoped to `ubuntu-latest` so exactly one `.cdx.json` artifact is produced per tag.

#### DD-034 · Rebranding `umbral-tui` → Umbral Code (`2026-12-rebrand-umbral-code`)
- **Decision:** Rename the interactive Bubble Tea v2 terminal/coding client entrypoint and binary from `cmd/umbral-tui` (`umbral-tui`) to `cmd/umbral-code` (`umbral-code`, `umbral-code.exe` on Windows), brand its window title, startup banner, and `/about` overlay as **Umbral Code** (`REQ-TUI-009`), and update all build/CI/packaging scripts while keeping `client_kind: "tui"` unchanged on the JSON-RPC v1 wire (`protocol_version = 1`).
- **Rationale:** Establishes a clear three-tier product lineup before `v0.1.0` (`umbrald` daemon, `umbral-desktop` **Umbral**, `umbral-code` **Umbral Code**, `umb` scripting CLI) with zero legacy alias debt and zero protocol breakage.
- **Consequence:** `.go-arch-lint.yml`'s `cmd/**` component rule continues to cover `cmd/umbral-code` unchanged; every distribution format ships `umbral-code` alongside `umbrald` and `umb`.

#### DD-035 · Native OSC 7501 / OSC 9;4 Protocols & Terminal Ergonomics (`2026-12-terminal-palette-and-osc-protocols`)
- **Decision:** Add pure stdlib parsers for **OSC 7501** (Program Status Protocol, `REQ-INT-007`) and **OSC 9;4** (ConEmu/Ghostty Progress Bars, `REQ-INT-008`) in `internal/sessions/domain/osc_status.go`, invoked by `internal/sessions/adapters/shellinteg/scanner.go`. Publish `SessionProgramStatus` and rate-coalesced (≤10 Hz per pane) `SessionProgress` events on the daemon bus: `cmd/umbrald` routes `SessionProgramStatus` into `internal/integrations` under source `osc:7501` (respecting `REQ-INT-006` so Umbral's own agent is never overridden) and stores ephemeral progress on `liveSession` exposed on `Pane.progress_state` / `Pane.progress_percent` (API v1.77, omitted when `none`). Add fuzzy Command Palettes (`Ctrl+K`/`Ctrl+Shift+P` in `umbral-desktop`, `Alt+K`/`F1` in `umbral-code`), Desktop scrollback search (`Ctrl+Shift+F`), OSC 133 block jumping (`Ctrl+Shift+Up/Down`) with 1-click/1-key `@block:<id>` attachment (`Alt+F` in `umbral-code`), pane header progress bars, Desktop safe close confirmation (`REQ-DSK-014`), and `OSC 7501`/`9;4` tab-strip badges in `umbral-code`.
- **Rationale:** Adopts open Ghostty/terminal-native protocols so external CLIs and coding agents report status and build progress with zero hooks or daemon coupling, while giving both thin clients fast keyboard-first navigation without adding database migrations or new RPC methods.
- **Consequence:** Zero new SQLite migrations and zero new JSON-RPC methods; `Pane` gains two optional omitempty fields (`progress_state`, `progress_percent`) additive within `protocol_version = 1`.

#### DD-036 · Activity Mode, Listening TCP Port Discovery & Localhost-Only SSH Port Forwarding (`2026-12-activity-mode-and-port-forwarding`)
- **Decision:** Add urgency-sorted Activity views in `umbral-desktop` (`Workspaces | Activity` left-rail toggle, `REQ-DSK-015`) and `umbral-code` (`Alt+W`/`/activity`/`Alt+A` Activity Switcher, `REQ-TUI-012`) ranking `blocked → working → done` while preserving unsent drafts. Add read-only OS-native listening TCP port discovery (`internal/sessions/adapters/portscan/`, Linux `/proc/<pid>/fd` + `/proc/net/tcp{,6}`, capped at 16 sorted ports per pane) surfaced ephemerally on `Pane.listening_ports` (`REQ-RMT-010`, API v1.78). Extend `internal/ssh` with a localhost-only TCP port forwarder (`127.0.0.1:<local_port>` → loopback `<remote_host>:<remote_port>` over pooled SSH `DialTCP`), exposed via `ssh.forward.list`, `ssh.forward.add` (`userOnly`), `ssh.forward.remove` (`userOnly`), `ssh.forward_changed`, `umb forward`, and 1-click Desktop port badges (`REQ-RMT-011`). Add Desktop Drag & Drop (`dnd.go`) and a read-only Terminal & Protocol Inspector modal (`inspector.go`, `Ctrl+Shift+I`, `REQ-DSK-016`).
- **Rationale:** Gives operators instant triage across parallel agents/panes, surfaces running dev servers without external dependencies, and provides secure localhost-only SSH tunneling over existing authenticated SSH connections.
- **Consequence:** Zero new SQLite migrations; API v1.78 adds 3 `ssh.forward.*` methods, `ssh.forward_changed`, and optional `Pane.listening_ports` within `protocol_version = 1`.

#### DD-037 · Context Usage Visual Inspector (`2026-12-context-usage-inspector`)
- **Decision:** Add read-only `InspectContext(ctx, threadID)` in `internal/agents/context_inspect.go` (optional `ports.InspectContextThreads` interface) exposed via JSON-RPC `thread.context` (API v1.79 §5.60, `cli`/`tui`/`desktop`) and `umb thread context <thread_id>`. Assemble the thread's real prompt inputs (`SystemInput`, exposed built-in vs `mcp_` tool specs, post-checkpoint `rebuildHistory`, prior summary, workspace context items, and `effectiveCompactionWindow`) without mutating state or calling an LLM, returning per-category token estimates (`user_messages`, `agent_responses`, `tool_calls`, `system_prompt`, `system_tools`, `rules`, `workspace`, `skills`, `mcp_tools`, `compaction_summary`, `free_space`) plus itemized `skill_files`, `system_files`, and `workspace_files`. Surface a proportional color-coded dot/hollow-square grid, category legend, auto-compact threshold, and file lists in both `umbral-code` (`internal/tui/context_view.go`, `/context` / `Alt+C` / Command Palette) and `umbral-desktop` (`cmd/umbral-desktop/fyneapp/context_usage.go`, `/context` / header `Context` button / Command Palette) (`REQ-CTX-008`).
- **Rationale:** Gives users immediate transparency into exactly what consumes their context window (system prompt, rules, skills, MCP schemas, tool outputs, conversation) and when auto-compaction triggers, directly motivating proactive `/compact` or trimming attached skills/files.
- **Consequence:** Zero new SQLite migrations and zero runtime LLM overhead; API v1.79 adds read-only `thread.context` within `protocol_version = 1`.

#### DD-038 · Declarative Multi-Agent Profiles & Heterogeneous Provider/Model Routing (`2026-12-multi-agent-hooks-worktrees`)
- **Decision:** Add hexagonal module `internal/agentdefs/{domain,ports,adapters/{filestore,sqlstore,importer}}` + `internal/agentdefs/service.go` (registered in `.go-arch-lint.yml`, Art. 3) backed by forward-only migration `0020_agents_and_hooks.sql` (`agent_profiles`, prefix `agp_`, and additive `threads.agent_profile` / `threads.isolation` columns). Canonical agent profiles are Markdown files with YAML frontmatter in `.umbral/agents/<name>.md` (project scope) and `$XDG_CONFIG_HOME/umbral/agents/<name>.md` (user scope), mirrored/indexed in SQLite with compile-time embedded built-ins (`assets/agents`: `orchestrator`, `coder`, `explorer`, `reviewer`, `security-auditor`) and read-only foreign import from `.claude/agents`, `.gemini/agents`, and `.opencode/agents`. Every profile independently specifies provider/model routing (`provider/model`, `model_class`, ordered cross-provider `fallback_models[]`, `local_only`, `reasoning_effort`, or `runtime: acp` + `acp_agent`), tool allow/deny lists, narrow-only permission ceiling, skills, MCP filters, and `isolation: inherit | worktree`. `internal/agents` resolves primary threads and `delegate_subagent` calls across independent providers/models while honoring `router.offline`, `egress_log`, budget deduction, and upward taint propagation (`REQ-AGP-001` … `006`, `REQ-CTX-009`).
- **Rationale:** Decouples orchestrators, primary agents, and specialist subagents from a single model/provider while keeping Art. 4 egress controls and Art. 5 narrow-only security floors invariant.
- **Consequence:** Adds `agentdefs-*` and `builtinagents` rules in `.go-arch-lint.yml`, migration `0020`, `agent.profile.*` RPCs in API v1.80, `umb agent`, `/agents` (`Alt+G`), and Desktop `Agents` view.

#### DD-039 · Declarative Lifecycle Hooks with SHA-256 Trust Pinning & Subagent Worktree Isolation (`2026-12-multi-agent-hooks-worktrees`)
- **Decision:** Add hexagonal module `internal/hooks/{domain,ports,adapters/{tomlconfig,sqlstore,runner}}` + `internal/hooks/service.go` (registered in `.go-arch-lint.yml`) backed by `hooks` and `hook_trust` tables (`hok_`, migration `0020`), wired into `internal/harness` as `HookMiddleware` (receiving `HookMiddlewareConfig`) and into `internal/worktrees` / `internal/agents` for session, subagent, and worktree lifecycle events. Project-scoped hooks (`.umbral/hooks.toml` or imported `.claude/settings.json`/`.gemini/settings.json`) are strictly **held** (`trust_state = held`) until explicitly pinned by canonical SHA-256 digest via `hook.trust` (`userOnly`); any edit invalidates the digest (`stale_digest`) and re-holds execution. Hooks support `command`, `prompt` (with independent `provider/model`/`local_only` routing), and `wasm` handlers with JSON `stdin`/`stdout`, exit `0`/`2` semantics, 64 KiB output cap, `security.Redactor` scrubbing, and strict subordination to immutable `PolicyDecision` (Art. 5). Extend `delegate_subagent` with `isolation: "worktree"` and safe root-jailed `.worktreeinclude` materialization (`REQ-HOK-001` … `006`, `REQ-WT-009`, `REQ-WT-010`).
- **Rationale:** Enables deterministic Claude/Gemini-style guardrails, formatters, and isolated parallel subagent worktrees without turning cloned repositories into silent RCE vectors.
- **Consequence:** Zero silent hook execution on `git clone`; API v1.80 adds `hook.*` RPCs, `umb hook`, `/hooks` in Umbral Code, and Desktop `Hooks` view with SHA-256 trust cards and dry-run testing.

#### DD-040 · 100% Pure-Go Local-First Hybrid Semantic Code Index (`2026-12-semantic-index`, closes `Q-F2-07`)
- **Decision:** Add hexagonal module `internal/semindex/{domain,ports,adapters/{walker,chunker,sqlstore}}` + `internal/semindex/service.go` (registered in `.go-arch-lint.yml`, Art. 3) backed by forward-only migration `0021_semantic_index.sql` (`index_roots`, `index_chunks`, `index_chunks_fts` + FTS5 triggers, prefix `idx_`). File discovery enforces `.gitignore`, binary/size/secret-filename/protected-dir exclusions, and symlink root jailing; chunking uses Go stdlib `go/ast` for `.go` and structural boundary + overlapping sliding windows for other languages; every chunk is redacted through `security.Redactor` prior to persistence or embedding (Art. 4). Extend `internal/llmgw` with optional `ports.EmbeddingProvider` and `Router.Embed` (`[classes] embed`, `LocalOnly = true` by default per `[index] allow_remote_embeddings = false`, supporting Ollama `/api/embed`, OpenAI-compatible `/v1/embeddings`, and opt-in OpenAI `/v1/embeddings`) with graceful `lexical_only` degradation when offline or unconfigured. Hybrid queries fuse sanitized SQLite FTS5 BM25 and unit-normalized `float32` cosine similarity via deterministic Reciprocal Rank Fusion (`k = 60`). Exposed via built-in `ReadOnly` tool `semantic_search` (confined to thread workspace/worktree/attached roots), JSON-RPC API v1.81 §5.63 (`index.*` with `userOnly` on `build`/`clear` and `index.updated` notifications), `umb index`, Umbral Code `/index`, and Umbral Desktop `Index` modal (`REQ-IDX-001` … `006`).
- **Rationale:** Delivers fast conceptual + symbol code retrieval across all 6 OS×Arch targets without introducing CGo tree-sitter/sqlite-vec cross-compilation hazards or external vector database daemons.
- **Consequence:** Zero new CGo; all 22 release packages stay untouched; `.go-arch-lint.yml` gains `semindex-*` rules and `internal/tools/ports` stays decoupled via a narrow `SemanticSearcher` interface wired in `cmd/umbrald/semindex.go`.

#### DD-041 · Guided First-Run Onboarding & Full-Schema Settings UI (`2026-12-settings-and-onboarding`)
- **Decision:** Add lossless, comment- and `[sandbox]`/`[acp]`-preserving atomic patchers `SaveSettingsPatch` (`internal/config/settings_write.go`) and schema-validated secret-rejecting `SaveModelsPatch` (`internal/config/models_write.go`), plus the shared `[onboarding]` section (`completed`, `version`, `completed_at`) in `config.toml`. Expose structured JSON-RPC API v1.82 §5.64 (`config.settings.get`, `config.settings.update` `userOnly`, `config.onboarding.complete` `userOnly`, and bus notification `config.updated`) wired in `cmd/umbrald/settings.go` with loopback-only Ollama discovery (`127.0.0.1:11434/api/tags`), OS Keyring-only API key storage via `AuthService.SetKey` (Art. 4 — zero plaintext secrets in TOML), automatic `configver` local Git snapshots before/after mutations (`REQ-CFG-001`), live reload for live-capable keys/models, and transparent `restart_required` disclosure for startup-only keys. Deliver consistent full-schema Settings and skippable 5-step Onboarding Wizards across `umbral-desktop` (Fyne categorized Settings accordion + Onboarding modal), `umbral-code` (`/settings` + `/onboarding` overlays with `--no-onboarding` / `UMBRAL_NO_ONBOARDING` suppression), and `umb` CLI (`umb config show|set`, `umb onboarding status|skip`) (`REQ-CFG-004` … `007`, `REQ-ONB-001` … `003`).
- **Rationale:** Eliminates routine manual TOML editing for first-run setup and day-to-day tuning while preserving human-readable config files, local Git rollback, Art. 4 zero-secrets guarantees, and Art. 5 `userOnly` boundaries.
- **Consequence:** Both Desktop and Umbral Code share one `[onboarding]` flag so completing or skipping setup in either client never re-prompts in the other; headless/CI/smoke runs are cleanly suppressed via `--no-onboarding`, `UMBRAL_NO_ONBOARDING`, and `UMBRAL_DESKTOP_SMOKE`.

```mermaid
flowchart LR
  subgraph Clients["Thin Clients"]
    DSK["umbral-desktop (Settings + 5-Step Onboarding)"]
    TUI["umbral-code (/settings + /onboarding)"]
    CLI["umb config show|set & umb onboarding"]
  end
  subgraph Daemon["umbrald (JSON-RPC v1.82 §5.64)"]
    API["config.settings.* & config.onboarding.complete (userOnly)"]
    AUTH["security.AuthService (OS Keyring & OAuth)"]
    VER["configver (Local-Only Git Snapshot)"]
    CFG["internal/config (Lossless Patchers + Schema Validator)"]
    REL["Live Reload + restart_required"]
  end
  FILES[("config.toml + models.toml (0600, zero secrets)")]

  DSK --> API
  TUI --> API
  CLI --> API
  API --> AUTH
  API --> VER
  API --> CFG
  CFG --> FILES
  API --> REL
```

#### DD-042 · Desktop Multi-Tab Terminals, Splits, 1:N Thread-Terminal Bindings & Live Agent Terminal (`2026-12-desktop-terminal-tabs-splits-and-thread-bindings`)
- **Decision:** Add `pane.resize` (`0.1..0.9`) layout persistence in `internal/workspaces` (`REQ-WS-012`), migration `0022_thread_panes.sql` adding `threads.pinned` and 1:N `thread_panes` (`primary`/`attached`, `ON DELETE CASCADE`), `thread.panes.list|attach|detach` (`userOnly` on mutators), `thread.delete` (`userOnly`, `CONFLICT` when running/worktree-active), dynamic auto-titling on first `thread.send`, `Thread.AgentSessionID` exposure, and `pane.move`/`pane.close` maintenance hooks (`REQ-ORC-006`, `REQ-ORC-007`). Add the confined `RiskReadOnly` built-in tool `read_pane` (`internal/tools/adapters/builtin/readpane.go`) strictly restricted to bound panes, scrubbed through `security.Redactor`, capped at 16 KiB screen / 4 KiB per block, and always `Tainted=true` (`REQ-AGT-019`, Art. 4/5). In `umbral-desktop`, render a persistent horizontal `TerminalTabBar` above the split-pane area, redesign the left `Workspaces` rail into compact workspace rows with `⋮` menus and a clean `+ New Workspace` modal, upgrade H/V splits with accent focus highlight, spatial navigation, and debounced `pane.resize` persistence (`REQ-DSK-018`, `REQ-DSK-019`), and upgrade `ThreadsView` with Pinned + chronological execution-date groups, dynamic titles + compact IDs, `⋮` Pin/Rename/Delete menu, 1:N Bound Terminals chip bar + multi-select picker, and a collapsible Live Agent Terminal split viewer (`libghostty-vt` attached to `Thread.AgentSessionID`) with `Take Over` / `Hand Back` (`REQ-DSK-020`, `REQ-DSK-021`, `REQ-FTU-002`).
- **Rationale:** Gives Desktop users first-class multi-tab/multi-split terminal workflows and live visibility into agent command execution while strictly preserving Art. 5 isolation (agent commands NEVER inject into user interactive PTYs; kernel Landlock/`sandbox-exec` confinement and `agentPeer` boundaries stay intact on the thread's dedicated agent PTY).
- **Consequence:** A single thread can observe 0, 1, or N user terminals across tabs/splits via read-only `read_pane`, while users watch `run_command` execute live in the thread's own confined Agent PTY with instant 1-click `Take Over` / `Hand Back`.

```mermaid
flowchart LR
  subgraph Desktop["umbral-desktop (Fyne v2)"]
    RAIL["Left Workspaces Rail"]
    TABS["Horizontal TerminalTabBar"]
    SPLITS["Recursive H/V Splits (libghostty-vt)"]
    THRS["ThreadsView (Pinned + Date Groups + Bindings)"]
    AGPTY["Live Agent Terminal Split (Take Over / Hand Back)"]
  end
  subgraph Daemon["umbrald (JSON-RPC v1.83)"]
    WS["workspaces (pane.resize + layout.updated)"]
    AGT["agents (thread_panes 1:N + auto-title + pin/delete)"]
    READ["read_pane tool (bound-only, redacted, tainted)"]
    SESS["sessions (User PTYs + Thread Agent PTY)"]
  end

  RAIL --> WS
  TABS --> WS
  SPLITS --> WS
  SPLITS --> SESS
  THRS --> AGT
  AGPTY --> SESS
  AGT --> READ
  READ --> SESS
```

#### DD-043 · Rich Chat Rendering, Multimodal Audio/Video & Downloadable Thread Artifacts (`2026-12-rich-chat-media-and-artifacts`)
- **Decision:** Upgrade `umbral-desktop` chat transcripts to render `assistant` and `system_note` messages as formatted Markdown (`widget.NewRichTextFromMarkdown`, preserving raw Markdown on **Copy**) and render clickable `96×72` image thumbnails + modal lightbox + **Save as…** beneath `user` messages (`REQ-DSK-022`). Extend `internal/context` and `internal/api` with magic-byte-validated `audio` (`<= 20 MiB`, max 2/turn) and `video` (`<= 32 MiB`, max 1/turn, `<= 40 MiB` combined) attachments (`REQ-CTX-010`), forward them via `MediaPart` → `fantasy.FilePart` in `internal/llmgw` with fail-fast capability disclosure (`ProviderSupportsMedia`, `REQ-LLM-012`), and add zero-CGo OS-native `VoiceRecorder` (16 kHz mono WAV), single-active inline `AudioPlayer`, and cached `ffmpeg` (`-protocol_whitelist file,pipe`) video poster cards launching `ffplay`/OS player (`REQ-DSK-023`). Add forward-only migration `0023_thread_artifacts.sql` (`thread_artifacts`), the confined built-in tool `publish_artifact` copying workspace deliverables immutably under `$XDG_DATA_HOME/umbral/artifacts/<thread_id>/` with SHA-256 and cascade delete on `thread.delete` (`REQ-AGT-020`), JSON-RPC v1.84 §5.66 (`thread.artifacts.list`, `thread.get` `artifacts`, `thread.artifact_created`), Desktop inline artifact cards + collapsible `Artifacts (N)` tray with confined **Open** & **Download / Save as…** (`REQ-DSK-024`), and `umb thread artifacts list|export` + `--audio`/`--video` CLI parity (`REQ-CLI-014`).
- **Rationale:** Delivers a modern rich-media chat and deliverable workflow (presentations, reports, diagrams, voice notes, video clips) across Linux, macOS, and Windows while introducing zero new CGo dependencies and preserving Art. 4 offline confinement and Art. 5 path isolation.
- **Consequence:** All packaging pipelines (Debian 12, ARM64, macOS Intel/ARM64, Windows amd64/arm64, Flatpak, Snap, AppImage) remain unaffected, while agents can publish durable downloadable artifacts that survive branch switches and worktree cleanups.

#### DD-044 · Umbral Code Unified Full-Screen Modes, Launch CWD Inheritance, Fixed Header & Mouse Copy/Paste (`2026-12-tui-unified-modes`)
- **Decision:** Pass the caller's working directory (`os.Getwd()`, overridable via `-cwd`) from `cmd/umbral-code` through `tui/ports` (`SessionCWDCreator`) into `session.create`'s `cwd` parameter, and inherit the focused pane's `cwd` when opening new tabs or splits. Replace the side-by-side 30–72 column agent column in `internal/tui` with full-width single-viewport modes (`SHELL`, `AGENT`, `SETUP`) rendered inside the same terminal while keeping shell sessions and agent turns alive in the background without shrinking shell panes. Render a permanent compact top header (`>_ umbral │ [SHELL] [AGENT] [SETUP] │ tabs │ cwd │ model │ ● live`) strictly clamped to `m.height` rows × `m.width` cells so host emulators never wrap or push the header off-screen. Expose `libghostty` viewport scrollback (`ScrollViewport`, `ScrollBottom`, `ScrollOffset`) in `internal/tui/adapters/ghosttyvt/screen.go`, and enable in-app mouse handling by default (toggleable via `/mouse`) for wheel scrolling in `SHELL`/`AGENT`/`SETUP`, left-drag text selection with OS clipboard + OSC 52 copy, right/middle-click OS clipboard paste, and clickable mode/tab headers (`REQ-TUI-014`).
- **Rationale:** Real daily-driver sessions in Wave/iTerm2/Ghostty showed that starting in `$HOME` forced manual `cd` on every launch, splitting the terminal horizontally cramped both the shell prompt and agent diffs/settings, the auto-dismissed welcome banner and unclipped lines displaced the header, and `SHELL` mode lacked scrollback and mouse copy/paste ergonomics.
- **Consequence:** Zero SQLite migrations, zero JSON-RPC API changes, and zero new CGo dependencies; `umbral-code` behaves like a cohesive modal terminal workspace with full-width readability and intact native copy/paste/scroll ergonomics.

#### DD-045 · Per-Provider Role Routing & Declarative Agent File Materialization (`2026-12-provider-role-routing-and-agent-files`)
- **Decision:** Extend `models.toml` (`models.schema.json`, `config.Provider.Roles`, `config.ProviderPatch.Roles`) with an optional `[providers.roles]` map (`plan`, `code`, `fast`) per provider, wired into `llmgw.Router.SetProviderRoles(...)` and `llmgw.Router.ResolveProviderRole(ctx, providerID, role)`. When resolving a role for a specific provider `P` (covering `google`, `anthropic`, `openai`, `xai`, `openrouter`, `ollama`, and `openai-compat`), check in order: (1) explicit `[providers.roles].<role>` for `P`, (2) provider-family catalog heuristics matching `P`'s discovered non-down models (e.g. `google`: `plan` → Neon/Pro, `code` → Hydrogen/Flash; `anthropic`: `plan` → Opus, `code` → Sonnet; `openai`: `plan` → Pro/o3, `code` → Codex/GPT; `xai`: `plan` → Grok-4/Reasoning, `code` → Grok-Code; `openrouter`: flagship planner vs coder models; `ollama`: reasoning/general planner vs coder models). In `internal/agents`, apply `[agents] default_profile` and `[agents] default_subagent_profile` from `config.toml`; when a thread or delegated subagent has a profile `model_class` (`plan`, `code`, `fast`) without an explicit `model:` override and a known provider context (the selected/parent model's provider), resolve the role model within that provider first before falling back to global `[classes]` or the parent model (`REQ-LLM-013`, `REQ-AGP-007`). Expose `.md` file paths, default profile switching, and one-key materialization of built-in profiles into `~/.config/umbral/agents/<name>.md` or `.umbral/agents/<name>.md` in both `umbral-code` (`SETUP → Agents`, `/agents init`) and `umbral-desktop` (`Agents` view).
- **Rationale:** Implementing provider-role routing inside the daemon (`umbrald`) guarantees identical planner-vs-coder specialization across `umbral-code`, `umbral-desktop`, and `umb`, keeps users on their chosen provider without accidental cross-provider jumps, and makes declarative `.md` agent files discoverable and customizable without hand-writing YAML frontmatter.
- **Consequence:** Backward-compatible schema additions in `models.toml` and `config.toml`; zero SQLite migrations; existing explicit `model:` overrides on profiles and global `[classes]` chains continue to work unchanged.

#### DD-046 · Autonomous Context Continuation (Auto-Fork) & Live Agent Budget Controls (`2026-12-auto-continue-fork`)
- **Decision:** Add live-reloaded `[agents] auto_continue` (default `true`), `[agents] auto_continue_max_hops` (`1..10`, default `6`), default subagent profile (`default_subagent_profile = "coder"`), and make `[agents] default_budget_tokens` and `compact_threshold_tokens` live-reloaded on `agents.Runtime` without restarting `umbrald`; first-run onboarding seeds `default_profile = "orchestrator"` and interactive thin clients (`umbral-code` `-mode auto-edit` default and `umbral-desktop`) start in `auto-edit` mode (in-repo `WriteFS` auto-allowed while `Exec`/`Network`/destructive/tainted actions remain gated by `security.Decide()` per Art. 5, and raw headless `thread.create` / `umb ai` keep `normal`). When a top-level native turn exits `runTurn` with `StopBudget` or `StopMaxSteps` (after releasing its slot and turn lock) while `auto_continue` is enabled, `Runtime.maybeAutoContinue` verifies guardrails (non-subagent, non-cancelled, `hop < max_hops`, cumulative ancestor-chain `CostMicroUSD < max_cost_usd_per_thread`, remaining unfinished work), appends a structured `RoleSystemNote` memory-handoff checkpoint preserving `USER GOAL`, completed steps, trailing subagent/tool outputs, plan state, and next action, invokes `Runtime.Fork` (propagating taint per `REQ-SEC-006`, plan, bound panes, mode, model, and profile into a fresh budget; fork/auto-continue hops do not consume `DefaultMaxSubagentDepth`), publishes `thread.auto_continued`, and starts the continuation turn automatically (`REQ-HRN-009`). Both `umbral-code` and `umbral-desktop` auto-follow `thread.auto_continued` when viewing the parent thread, display a clear continuation marker, and expose live controls (`/autocontinue` and Settings).
- **Rationale:** Automating the `/fork` handoff inside `umbrald` eliminates repetitive manual intervention on long multi-step engineering tasks while keeping every budget segment auditable, traced (`Art. 7`), bounded by hop and cumulative USD caps (`Art. 6`), and immediately interruptible via `Ctrl+C` / Stop (`Art. 5`).
- **Consequence:** Zero SQLite migrations; one additive §6 notification (`thread.auto_continued`); opt-in default (`auto_continue = false`) preserves existing strict single-budget stop behavior unless enabled.

#### DD-047 · Per-Project Provider & Model Routing Overrides (`2026-12-project-models-config`)
- **Decision:** Introduce pure-domain `llmgw/domain.ProjectRouting` attached per call via `WithProjectRouting(ctx, pr)` and loaded by `internal/config.LoadProjectModels(cwd)` using `.umbral/models.local.toml` > `.umbral/models.toml` > global `~/.config/umbral/models.toml` precedence (`REQ-CFG-008`). Project files may override `[router]` (`policy`, `offline`, `max_cost_usd_per_thread`), `[classes]` (`plan`, `code`, `fast`, `embed`), `[defaults]` (`model`, `profile`, `subagent_profile`), and `[roles.<provider>]` (`plan`, `code`, `fast`), while strictly refusing any credential or endpoint key (`api_key`, `api_key_ref`, `oauth`, `base_url`, `lib_path`, `models_dir`), out-of-root symlinks, oversized files (> 64 KiB), or attempts to weaken global `offline = true`. Wire `agents.Config.ProjectRouting` in `cmd/umbrald`, pass project context into every `llmgw.Router` call (`Stream`, `Available`, `Window`, `Local`, `ResolveProviderRole`) per `thread.Cwd`, and expose `config.project.get` / `config.project.update` (`userOnly`, API v1.85 §5.67), `umb config project show|init|reset`, and `/project` in `umbral-code`.
- **Rationale:** Keeping credentials/endpoints strictly global (Art. 4) while allowing per-project routing files lets developers isolate OpenRouter, Gemini, and Ollama model configurations per repository — even concurrently across tabs/workspaces — without mutating `~/.config/umbral/models.toml`.
- **Consequence:** Zero SQLite migrations; zero new cross-module imports (`llmgw/domain` is already shared by `config`, `llmgw`, `agents`, `api`, and `tui`); fully live on every turn without restarting `umbrald`.

## 5. Patterns and Conventions

### 5.1 Code Structure

```
cmd/umbrald/                 # composition root (the only place with wiring)
cmd/umb/                     # CLI
cmd/umbral-code/             # Bubble Tea v2 client (Umbral Code)
internal/<module>/domain/    # pure types and rules
internal/<module>/ports/     # published interfaces
internal/<module>/adapters/  # implementations
internal/api/                # JSON-RPC server: the only package that knows the wire format
internal/client/             # JSON-RPC client, daemon autostart; used by cmd/umb and the TUI
internal/config/             # runtime file locations and the TOML configuration
internal/store/              # SQLite, migrations, restart recovery
internal/tui/                # Bubble Tea v2 model and views
internal/tui/ports/          # the screen the model renders from
internal/tui/adapters/       # libghostty renderer (DD-001: the client parses for itself)
internal/bus/                # typed pub/sub
internal/workspaces/         # tree, identifiers, layout, restore
internal/waits/              # pinned waits
internal/integrations/       # external reports and metadata: domain (a report's rules), ports,
                             # adapters/reportstore (pane_state_reports), the service that
                             # announces pane.state_changed (delta `2026-10-integration-surface`)
internal/acp/                # hosted ACP agents (delta `2026-10-acp-client`): domain (entries,
                             # manifests, the environment allowlist, kind→risk, stop reasons),
                             # ports (Secrets, Mediator, Sink), adapters/sdk (the host on
                             # acp-go-sdk) and adapters/sdk/acptest (a fake agent for tests)
shell/                       # bash, zsh, fish bootstrap
testdata/vt/                 # VT conformance suite
```

### Configuration

`$XDG_CONFIG_HOME/umbral/config.toml`, read once when the daemon starts, **except the keys listed
as live**, which the daemon can change while it runs. Today there is one live key,
`api.max_message_bytes`, and only `limits.set` changes it (API Spec §5.38): it rewrites that one
line and applies the value to new connections. Every other key still needs a restart; a general
`config.reload` is T-F1-02's. Three rules, and the second is the one that matters:

- **Absent is the default configuration, not an error.** Umbral runs with no configuration at all;
  a local-first tool owes a new user a working daemon before it owes them a settings file.
- **Malformed refuses to start.** Falling back to defaults after the user asked for something is
  how `pane_history = true` silently becomes false and someone believes their screens are being
  captured when they are not. This is REQ-SEC-010's "SHALL NOT fall back to an empty rule set"
  pointed the other way: when a user has stated an intention, guessing is worse than stopping.
- **An unknown key warns.** A configuration written for a later version still starts this one.

The daemon reads two sections:

```toml
[experimental]
pane_history = false   # REQ-TERM-010: capture and replay pane screens. Off by default,
                       # because pane output can contain secrets.

[api]
max_message_bytes = 4194304   # live. The frame limit after the handshake (API Spec §1):
                              # bytes, or a quoted "8MiB"/"512KiB"; 1 MiB to 64 MiB.
```

A value outside 1–64 MiB is malformed and stops the daemon like any other. The parser is a subset
of TOML, not a TOML library: comments, `[section]` headers and `key = value` lines, where a quoted
value ends at its closing quote and only a comment may follow it. An inline table or an array is
outside the subset and stops the daemon, naming the line, rather than being read as an unknown key
whose settings are silently ignored. `limits.set` edits the file with
the same honesty: the key's own line under `[api]`, or a new `[api]` section; a dotted key or an
inline table holding it is refused as `CONFIG_INVALID` naming the line, and a symlinked file is
rewritten through its target so the link survives.

`[secrets] allow_env` (off by default) lets `env:<VAR>` stand in for a keyring the machine does
not have (REQ-SEC-012).

`[retention]` sets Data Model §4's windows in whole days, 1 to 3650: `raw_output_days` (30),
`plain_output_days` (180), `closed_structure_days` (30) and `audit_days` (365). A value out of
range stops the daemon naming the key. Not live: a change needs a restart (delta
`2026-10-retention`).

`[sandbox]` configures the sandbox around hosted agents (REQ-SBX-003, REQ-SBX-004, §5.3f):
`mode`, `enforce` (the default) or `off`, and `write`, a list of clean absolute paths a confined
process may also write — build caches such as `~/.cache/go-build`, written out in full. An
unknown mode, a path that is not clean and absolute, or one that reaches the data directory, the
runtime directory or the libffi cache stops the daemon. Not live (delta `2026-11-sandbox-linux`).

`[waits]` sets REQ-AUT-008's stall windows in whole seconds, 5 to 3600: `stall_local_s` (120)
for a turn whose model or class has a local candidate, `stall_remote_s` (30) for every other.
A value out of range stops the daemon naming the key. Not live: a change needs a restart
(delta `2026-10-wait-monitoring`).

`[agents] max_concurrent_turns` is how many agent turns, of all threads, run at once: a whole
number from 1 to 64 (3). A turn over it is held, `queued`, and started in arrival order when a
turn ends (REQ-ORC-002). A value out of range stops the daemon naming the key. Not live: a change
needs a restart (delta `2026-10-parallel-turns`).

`[active_ai]` turns on Active AI (REQ-AAI-001), off by default: `enabled` (false) and
`per_minute` (4, 1 to 60), the suggestions asked in any sliding 60 s. A user's block that finishes
with an exit code other than 0 and 130 sends its command, exit code, directory and the last 2 KiB
of its plain output to the `fast` class with `LocalOnly` set, so the router drops every remote
candidate before anything is sent (REQ-AAI-003); the first line of the answer, at most 200
characters with escape sequences and control and format characters removed, is published as `block.suggestion` and not stored. One suggestion is made at a time,
within 10 s; a failure over the rate or while one is being made is dropped and does not count. The TUI keeps a suggestion only for its pane's last closed block and inserts it into the draft with its attachment tokens made inert.
The module is `activeai`, a leaf over its own ports, which `cmd` implements over the router and
the block reader. A value out of range stops the daemon naming the key. Not live: a change needs
a restart (delta `2026-10-active-ai`).

`[remote]` says how remote daemons are reached (REQ-RMT-001): `ssh`, the ssh binary (`ssh` on
`PATH`), and `umb`, the command the remote side runs to print its endpoint (`umb`), which ssh
hands to the remote user's shell. Neither may be empty or start with `-`. The hosts themselves
live in the `remotes` table and are added with `remote.add` (API §5.44); their forwarded sockets
are `remotes/<name>.<pid>.sock` beside the daemon's own, in a 0700 directory, named with the
daemon's pid so the two daemons of a live handoff never remove each other's, and those of a
daemon that is gone are swept at start. Not live: a change needs a restart (delta
`2026-10-remote-hosts`).

`[worktrees] commit_timeout` bounds a worktree merge's commit in whole seconds, 5 to 3600 (60).
It covers the repository's hooks and signing. When it passes, the commit's whole process
group is killed and the merge is refused `commit_failed` (REQ-WT-004). A value out of range
stops the daemon naming the key. Not live: a change needs a restart (delta
`2026-10-worktree-engine`).

`[acp]` and `[[acp.agents]]` are the third-party agents the daemon hosts (REQ-ACP-001). They
need arrays and tables, which the rest of the file's subset refuses, so their lines are split
out and read with `go-toml`, strictly: an unknown key or a value of the wrong type stops the
daemon naming its line. `[acp] silence_timeout` is whole seconds, 5 to 86400 (600), and
`max_terminals` 1 to 32 (4). Each `[[acp.agents]]` has a `name` (lowercase letters, digits and
dashes), a `command`, optional `args`, `manifest` (its name when absent), `env_refs` mapping a
variable to `keyring:<path>` or `env:<VAR>` and never to a value — `PATH`, `HOME`, `LANG`, `XDG_*`
and `UMBRAL_*` are Umbral's to set — and `config`, merged into the configuration the manifest
generates under the keys the manifest allows (for OpenCode `model`, `small_model`, `provider`,
`enabled_providers`, `disabled_providers`). A manifest that does not exist is not a start error:
`thread.create` refuses the entry `no_manifest`. Not live (delta `2026-10-acp-client`).

`[otel] endpoint` (unset by default) exports traces and metrics over OTLP/HTTP (REQ-OBS-003).
- **Local only.** It must be an `http://` or `https://` base URL, with no path, query,
  fragment or credentials, whose host is `localhost` or a loopback address. Anything else stops
  the daemon.
- **Why.** A remote collector would make every export an egress Art. 4 requires to be redacted
  and recorded; a local collector forwards wherever the user sends it.
- **Not live.** It needs a restart, and `config.get` reports the endpoint in use.
- §7 says what is exported.

`[update] rules_check` (off by default) turns on signed rule updates (REQ-SEC-011, DD-016).
`[update] rules_url` is where they come from. Its default is the project's latest release asset,
`https://github.com/ecrespo/umbral/releases/latest/download/rules.json`, and the signature is at
the same URL plus `.sig`. Neither is contacted while `rules_check` is off (Art. 4). On, they are
fetched at start and every 24 h, and each request — each redirect hop included, since the default
URL redirects to another host — is written to `egress_log` before it is sent; a hop off `https` is
not followed, nor is a sixth redirect. Bodies are capped at 4 MiB and only a 200 is accepted; a
failure is logged by host, retried at the next check and offers nothing. `rules_url` must be
`https://` with a host and no credentials, and with `rules_check` on, a URL the active redactor
would change (with or without `.sig`) stops the daemon (Art. 4). Redirect targets are the
server's own and are recorded, not redacted, as `fetch_url`'s are.

**Providers: `models.toml`.** Beside `config.toml`, in the same directory. It names the
providers, the model classes and the routing policy, and never a key: a credential is a
reference. The shape is the reference architecture's (`docs/ARCHITECTURE.md` §7):

```toml
[router]
policy = "local-first"          # local-first | cost | quality
offline = false                 # REQ-LLM-004: local providers only
max_cost_usd_per_thread = 1.5   # micro-USD at load (Art. 6); a thread stops at it (REQ-AGT-008); absent or 0 = no cap
breaker_failures = 3            # REQ-RTR-002: consecutive failed calls that open a provider's breaker, 1-100
breaker_cooldown = 60           # seconds an open breaker skips its provider before one probe, 1-3600

[classes]                       # fast | code | plan | embed: candidates in order
code = ["ollama/gpt-oss:20b", "openrouter/moonshotai/kimi-k2"]

[[providers]]
id = "ollama"                   # [a-z0-9_-], unique
type = "ollama"                 # ollama | openai-compat | lmstudio | llamacpp | openrouter | yzma | anthropic | openai | google | xai
base_url = "http://127.0.0.1:11434"
max_parallel = 1                # REQ-ORC-005: calls sent at once, 1-64; absent = 1 local, no limit remote
[providers.options]             # passed to the adapter, e.g. num_ctx, keep_alive
num_ctx = 32768

[[providers]]
id = "openrouter"
type = "openrouter"
base_url = "https://openrouter.ai/api/v1"
api_key = "keyring:umbral/openrouter"   # or "env:<VAR>" where REQ-SEC-012 allows it

[[providers]]
id = "embedded"
type = "yzma"                   # REQ-LLM-009: a GGUF model inside the daemon
lib_path = "/home/me/.local/llama-cpp/b11899/llama-b11899"   # llama.cpp b11480+, `task deps:llama`
models_dir = "/home/me/models"  # each <name>.gguf is the model embedded/<name>
[providers.options]             # num_ctx 512-32768 (4096), temperature 0-2 (0.2), keep_alive s (300)
num_ctx = 4096
```

- **It is real TOML**, read with `pelletier/go-toml/v2` and validated against a JSON Schema
  embedded in the binary (`internal/config/models.schema.json`): unknown keys, unknown types,
  classes or policies, a provider without `id` or `base_url` and duplicate ids are refused. A
  file the schema refuses stops the daemon, like any other malformed setting, and an absent
  file is no providers.
- **A plaintext key refuses its entry, not the file** (REQ-SEC-004). Any `api_key` that is not
  `keyring:<path>` or `env:<VAR>` is a key in the clear: that provider is left out, reported as
  `down` with `plaintext_secret`, and logged with the field and what to write instead, never
  the value. The rest of the file loads. So does an option under `[providers.options]` whose
  name says it is a credential (`key`, `token`, `secret`, `password`, `passwd`, `auth`,
  `credential`, `bearer`): options tune the adapter and never carry a key.
  `max_cost_usd_per_thread` is at most 1e6. A malformed `keyring:` or `env:` reference is a
  malformed file, and its message names the provider and the field, not the value.
- **Credentials resolve at start and on `config.reload`** (API Spec §5.28). `keyring:<path>` is
  `service/account` in the OS keyring (a path without `/` is an account of the `umbral`
  service). The keyring is probed only when a provider names one — asking a locked keyring for
  anything can raise an unlock prompt. If it is unreachable, the daemon starts anyway and every
  keyring provider is `down` with `keyring_unavailable` (REQ-SEC-008). `env:<VAR>` is accepted
  only where the keyring is unavailable and `allow_env` is on, and the provider is then
  `degraded` with `env_secret` (REQ-SEC-012); anywhere else it is `down` with
  `env_secret_not_allowed`. A resolved key lives in memory in a type that prints as
  `[REDACTED]` under every format verb.
- **The catalog** (T-F1-05, T-PRV-04, `internal/llmgw`). Each provider becomes an adapter —
  `anthropic` (`/v1/messages`, `x-api-key` + `anthropic-version` or OAuth Bearer, `/v1/models`),
  `openai` (Chat Completions or optional `use_responses_api`, `organization`/`project`, `/v1/models`),
  `google` (Gemini Developer API via `x-goog-api-key` or Vertex AI / Google OAuth Bearer, `/v1beta/models`),
  `xai` (Grok, defaulting to `https://api.x.ai/v1`, `/v1/models`),
  `openai-compat`, `lmstudio` and `llamacpp` through Fantasy's openaicompat provider, `openrouter`
  through its OpenRouter provider (whose built-in URL the adapter's HTTP client rewrites to
  `base_url`), `ollama` through the native adapter of DD-005, and `yzma` in process (below).
  Every native remote provider wraps `fantasyconv.EgressTransport` with `fantasyconv.AuthTransport`,
  injecting static API keys or dynamic per-request OAuth tokens (`TokenSource`) without letting credentials
  enter `egress_log`. A provider down for its credential gets no adapter at all, so nothing can
  call it. Discovery reads `<base_url>/models` (`/api/tags` for `ollama`, `/v1beta/models` for `google`) at start and after every reload, in the background,
  and stores the result in `models`, one row per id: a provider that lists one id twice — Ollama 0.40
  does for a model pulled for two backends — keeps its first entry, in the catalog and for `num_ctx`
  alike (delta `2026-10-duplicate-models`); the models of a provider that does not answer stay, `down`
  with `discovery_failed`. A model's health and reason are its provider's — `ok` once it answered,
  `degraded` when its key came from the environment — with no column of their own. `local` is true
  for a loopback `base_url` only. A gateway on loopback that forwards to the cloud — a self-hosted OmniRoute —
  is therefore local to Umbral: offline mode does not stop it and its onward requests are not in
  `egress_log`, which `examples/models.toml` says next to the preset (delta
  `2026-09-provider-config`, 8e). With `router.offline = true` a remote provider is not contacted
  at all and its models are listed `down` with `offline`. The rows of a provider removed from
  `models.toml` are deleted on the next refresh. A provider's key stays in a type that prints as
  `[REDACTED]` up to the call that puts it in a header.
- **The embedded provider** (T-F2-21, REQ-LLM-009, delta `2026-10-yzma-provider`,
  `internal/llmgw/adapters/yzma`). A `type = "yzma"` provider loads a GGUF model into the
  daemon through `github.com/hybridgroup/yzma`'s `pkg/llama`, which binds llama.cpp's shared
  libraries with purego: no cgo, no server, no socket and no `egress_log` row, so offline mode
  keeps it. `lib_path` is the absolute directory of those libraries, release b11480 or later
  (`task deps:llama` installs the pinned b11899 and checks its SHA-256); they are loaded on the
  first call and once per process, so a provider built after that load — or after a load that
  failed half way — with another `lib_path` is `down` with `invalid_config`, and one whose call
  would load a second set fails it permanently. `models_dir` is an absolute directory: each regular file, or symlink to one, named
  `<name>.gguf` that starts with the bytes `GGUF` is the model `<provider>/<name>`; discovery
  reads the directory and the four bytes and nothing else, and a name with a separator or a
  leading dot is never opened. The models are `local`, with no tools, vision, structured output
  or reasoning switch, and a window of `options.num_ctx` (4096, 512 to 32768); a request that
  needs one of those is `ErrUnsupported`, so the router moves on, and an unknown option is
  `invalid_config`. A call renders the system prompt and the messages with the model's own chat
  template (a tool result as user text, and a message's text never able to name the
  vocabulary's control tokens: their text in it is broken by a zero-width space), is refused permanently when the prompt and
  `MaxOutputTokens` (256 by default) do not fit the window, samples at `options.temperature`
  (0.2; 0 is greedy) from an emptied cache, streams whole characters as `text_delta`, checks
  the context between tokens, and ends with `usage` (prompt and answer tokens, cost 0) and
  `done` (`stop`, or `length` at the limit). One call runs at a time and one model is resident
  per provider: a call for another frees it first, and `options.keep_alive` seconds without a
  call (300; 0 keeps it) free it, and so does a `config.reload` that replaces the provider: the
  catalog closes a replaced provider holding something once its running call ends. A crash inside llama.cpp ends the daemon, since purego gives
  no isolation; what can be checked first — the libraries' load, the magic, the window — is.
- **Presets** (T-F1-08, REQ-LLM-007): `config.Presets` holds the Hugging Face router
  (`https://router.huggingface.co/v1`, key `keyring:umbral/huggingface`) and OmniRoute
  (`http://127.0.0.1:20128/v1`, no key), both `openai-compat`. `examples/models.toml` carries
  them beside Ollama and OpenRouter, commented, and a test loads it as shipped.
- **`config.reload` validates both files before applying anything**, and an entry it would
  refuse refuses the reload, with one `details` entry per entry, or one naming the file that
  does not parse. It applies the providers, the `[router]` table and `allow_env`; the other keys
  of `config.toml` still need a restart, as above.
- **Daemon-owned authentication and OAuth 2.0** (T-PRV-01…07, REQ-SEC-019, REQ-SEC-020, REQ-CLI-010,
  delta `2026-12-providers-oauth`). `internal/security/ports.Keyring` supports `Set` and `Delete`
  against the OS keyring (`zalando/go-keyring`), and `internal/security/domain` defines
  `OAuthTokenBundle` (with redacted `String`/`Format`), pure stdlib RFC 7636 PKCE S256 helpers, and
  `xai_key` (`xai-...`) redaction. `internal/security/adapters/oauth` implements PKCE loopback
  (`127.0.0.1:0` with constant-time CSRF `state` validation), OpenRouter PKCE key exchange, RFC 8628
  Device Code polling, and refresh-token rotation, routing every non-loopback token exchange through
  fail-closed `egress_log` redaction and refusing calls while `router.offline = true`.
  `security.AuthService` owns active login flows, stores tokens exclusively in the OS keyring
  (`umbral/oauth/<provider>`), performs single-flight per-provider refresh (`sync.Mutex` per provider)
  with keyring write-back, and triggers `providerConfig.Reload` on credential changes. JSON-RPC
  methods `auth.set_key`, `auth.delete_key`, `auth.oauth.start|status|cancel`, `auth.logout`,
  `auth.status`, `provider.test`, and `config.reload` are open to `interactive` and `cli` clients
  and marked `userOnly` so hosted agent peers receive `PERMISSION_DENIED` (`REQ-ORC-004`).
- **The cost cap** (delta `2026-10-cost-cap`). The agent runtime reads
  `max_cost_usd_per_thread` live (`agents.Config.MaxCostMicroUSD`). `Store.BeginTurn` refuses a
  send to a thread whose `cost_micro_usd` has reached it, in the same transaction as the token
  budget. A turn checks the thread's spend plus its own before every priced call — each step,
  and between a step's compaction and its main call — and stops with `budget`. A positive cap
  that rounds to 0 micro-USD is a malformed file.

### 5.2 Dependency rules (Art. 3, verified by `go-arch-lint`)

| From | May import |
|---|---|
| `*/domain` | stdlib and other `*/domain`; `security/domain` also `mvdan.cc/sh/v3/syntax`, the shell parser behind the destructive floor, which does no I/O (delta `2026-10-shell-parser`); `worktrees/domain` also `hunks`, a stdlib-only leaf with no I/O, read as a domain package (delta `2026-10-hunks-file-tree`) |
| `*/ports` | its own `domain` and other `*/domain` |
| `*/adapters` | its own `ports`, its own `domain` and external libraries |
| `agents` | `ports` of `sessions`, `tools`, `context`, `llmgw`, `security`, `store` |
| `llmgw`, `sessions` | never `agents` |
| `api` | `bus`, `store`, `config`, and the `ports` **and `domain`** of the modules it serves. The two arrive together and cannot be separated: a port's method signatures are written in domain types, so importing `sessions/ports` without `sessions/domain` does not compile. The grant is per module, not blanket — `api` may not reach the `domain` of a module whose ports it does not hold |
| `client` | `config` only, and never `api`: the client and the server of one protocol must not depend on each other, so what they share — where the socket and the token live — lives in `config` |
| `tui` | `client`, its own `ports`, and the `domain` packages; never `api`, and never its own adapters — `cmd/umbral-tui` wires those, as `cmd/umbrald` does for the daemon |
| `tui/ports` | `sessions/domain`, for the size and cursor types the daemon already defines |
| `tui/adapters/**` | its own `ports`, `client`, `sessions/domain` and external libraries, like every other module's adapters. The `client` allowance is what keeps method names and parameter shapes in one adapter instead of in the model |
| `desktop` | `client`, its own `ports` and `sessions/domain`; no external library. It is the desktop client's core, which `cmd/umbral-desktop` — a module of its own on pure-Go Fyne v2 — binds directly in Go (delta `2026-10-desktop-client`, `2026-12-desktop-fyne`, `ADR-0003`) |
| `desktop/ports` | `sessions/domain`, for the terminal size |
| `desktop/adapters/**` | its own `ports`, `sessions/domain` and libghostty, for the frame renderer |
| `tools/adapters` | also `sessions/ports`, for `AgentTerminal` and `AgentKeys` alone: `run_command` and `terminal_interact` run in the thread's PTY, which the sessions module owns (T-F1-10, T-F2-20) |
| `workspaces` | `ports` of `sessions` and `store`; never `agents`, `api` or `waits` |
| `waits` | `ports` and `domain` of `agents` and `sessions`, plus `bus`; never `api`. It reads the store only through the agents runtime, and its own domain reuses the sessions domain's escape-sequence stripper (delta `2026-10-wait-engine`) |
| `integrations` | `ports` of `workspaces` and `store`, plus `bus`; never `agents` or `api`. The tree resolves a pane's state in DD-012's order (`workspaces/domain.ResolveAttention`); `integrations` writes the external reports and announces every change. It hears the changes it did not make — blocks, integration verdicts, exits, thread attention — through events `cmd/umbrald` subscribes it to, and re-reads the whole tree on each (delta `2026-10-integration-surface`). Display metadata is written by `integrations` and read by the tree into a `Pane`'s `metadata`, never on the state path: `ResolveAttention`, the rollup, waits and notifications do not read it, and a written report is announced as `pane.updated` only (delta `2026-10-display-metadata`). Third-party agent detection lives here too (delta `2026-10-agent-detection`): `integrations/adapters/manifests` reads the local manifests and `integrations/adapters/proctree` the process table, without running a command; the detector reaches a pane's shell pid through `integrations/ports.Shells`, which `cmd/umbrald` satisfies with the sessions service, and keeps its labels in memory, keyed by session, for the tree to read through `workspaces/ports.AgentLabels` — never on the state path |
| `notify` | `bus` and stdlib only; it is a sink and imports no other module. `api` implements its `Deliverer` port — the foreground client of API §5.35 — and is handed to it by `cmd/umbrald` once the server exists; `cmd/umbrald` adapts `integrations`' `Notifier` port to it for an external `blocked`. Both modules deliver outside their locks, and `api` through a per-connection queue, so a client that stops reading stalls no source (delta `2026-10-notifications`) |
| `acp` | its own `ports` and `domain`, and `security/domain` for a kind's risk; its adapters use `acp-go-sdk`. It imports no other module. The agents runtime reaches it through a port of its own, `agents/ports.ExternalAgents`, which `cmd/umbrald` adapts, as it does `Worktrees`; `config` reads its entries into `acp/domain.Entry` (delta `2026-10-acp-client`) |
| `harness` | its own `ports` and `domain`, plus `agents/domain`, `llmgw/domain`, `tools/domain`, and `context/domain` (H1–H2, DD-018). Zero direct imports of `store`, `obs`, or `sessions`; `agents` invokes it through `harness/ports` |
| `traces` | its own `ports` and `domain`, plus `agents/domain` and `llmgw/domain`; its adapters use `store` and `security/domain` for redaction on export (H3, DD-019). Never imports `obs` (leaf sink) |
| `evals` | `evals/domain` is pure stdlib (trajectory matchers & `pass@k`/`pass^k` statistics); `evals` service uses `evals/ports`, `evals/domain`, `traces/domain`, `llmgw/domain`; its adapters use `store`, `traces/ports`, `llmgw/ports`, and `agents/ports` (H3, DD-019) |
| `triggers` | its own `ports` and `domain`, `bus`, and `agents/ports`; never bypasses `security.Decide()` or rate/budget guards (H4, DD-018) |
| `background` | its own `ports` and `domain`, plus `security/domain`; adapters use `store`; delegates worktrees and threads through ports wired in `cmd/umbrald` (F3a, DD-020) |
| `mcpserver` | its own `ports` and `domain`; zero direct imports of `store` or `agents` — reaches the daemon solely through its backend port with redaction (F3b, DD-021) |
| `acpserver` | its own `ports` and `domain`; streams thread/plan/approval state solely through its session backend port (F3b, DD-021) |
| `wasm` | `wasm/domain` and `wasm/ports` are pure stdlib; `wasm/adapters/wazero` is the only package importing `github.com/tetratelabs/wazero`; `tools/adapters/wasmtools` depends only on `wasm/ports`, `wasm/domain`, `tools/*`, and `security/domain` (F3c, DD-022) |
| `agentdefs` | `agentdefs/domain` and `agentdefs/ports` are pure stdlib; `agentdefs` service uses its own `ports`, `domain`, `bus`, and `assets/agents` (`builtinagents`); its adapters use `store` and `gopkg.in/yaml.v3`. `agents` consumes it only via `agents/ports.AgentProfiles` wired in `cmd/umbrald` (DD-038) |
| `hooks` | `hooks/domain` and `hooks/ports` are pure stdlib; `hooks` service uses its own `ports`, `domain`, `bus`, and `security/domain` (redaction); its adapters use `store`, `pelletier/go-toml/v2`, `llmgw/ports`, and `wasm/ports`. `harness` consumes it only via `HookMiddlewareConfig{Dispatcher: ...}` wired in `cmd/umbrald` (DD-039) |
| `semindex` | `semindex/domain` is pure stdlib (types, unit `float32` vector math, RRF); `semindex/ports` imports only `semindex/domain` and `bus`; `semindex` service uses its own `ports`, `domain`, `bus`, and `security/domain` (redaction); its adapters (`walker`, `chunker`, `sqlstore`) use stdlib `go/ast`, `database/sql`, and `store` (IDs). `tools/adapters/builtin` consumes it solely through `tools/ports.SemanticSearcher` adapted in `cmd/umbrald/semindex.go` (DD-040) |
| `sandbox` | its own `ports` and `domain`; its adapters use `golang.org/x/sys/unix`. It imports no other module, and none imports it: `acp` declares a port of its own, `Confiner`, which `cmd/umbrald` adapts to the sandbox, building each agent's profile from the data and runtime directories only it knows (T-HRD-15) |
| `worktrees` | its own `ports` and `domain`, and the `hunks` leaf; its adapters run the `git` binary and use `store` and the `gitenv` leaf. It imports no other module. Its `ports` publish `Worktrees`, the inbound port `api` serves as `worktree.*`; the agents runtime reaches a thread's worktree through a port of its own, `agents/ports.Worktrees`, which `cmd/umbrald` adapts, and decides through `agents/ports.WorktreeThreads` when one may change: never while the thread's turn runs (T-F2-03). Reading a worktree to show it runs with fsmonitor, filter drivers, external diff and textconv off, and reaches no remote (T-HRD-28). No hook and no fsmonitor runs from the agent's worktree while it is read — the snapshot's `add -A` included, the landing snapshot too — since a relative `core.hooksPath` or `core.fsmonitor` names a file there: hooks point at the null device by an absolute path (`\\.\NUL` on Windows, where `NUL` is relative to git) and fsmonitor is off (T-HRD-29). Landing then runs, in the main copy, the hook or fsmonitor files the approved diff brought, as the user's commit would (REQ-WT-004); `worktree.diff` and `worktree.reject_hunks` read the main repository's `core.hooksPath` and `core.fsmonitor` (resolving relative paths, repo-local absolute paths, symlinks inside the repo and shell-wrapped fsmonitor commands, ignoring booleans and bare `PATH` names) and warn on every added or modified file they reach so the reviewer sees it before merging (T-HRD-41). Landing it — the commit, in the main copy — runs as the user's `git commit` would — hooks and signing included — in a session with no terminal, killed whole at `[worktrees] commit_timeout` (delta `2026-10-worktree-engine`) |
| `security` | stdlib, `go-keyring` in its adapter, `bus` in its ports (to name `rules.update_rejected`) and the root `llmgw/domain` (for the egress record a rejection writes). Its root holds policy.explain, which reads a thread's mode, directory and rules through its own `ExplainSource` port and asks the same pure `Decide` a turn uses; `cmd/umbrald` adapts the agent thread store to that port and hands both the runtime and the explainer one `isRepo`, so an explanation and a turn agree about the write root (delta `2026-10-policy-explain`). Its root also holds the `Rules` manager of signed bundles (DD-016), which reaches storage through its own `RuleStore` port and replaces the active set's base through `RuleBase`. `tools/rulesign` depends on `security/domain` only (delta `2026-10-signed-rule-bundles`) |
| `context` | its own `ports` and `domain`, `store`, `bus` and the `gitenv` leaf in its adapters, and `bus` in its ports, to name `skill.changed` (delta `2026-10-skill-store`) |
| `mcp` | its own `ports` and `domain`, plus `bus`. `tools/adapters` may use `mcp/domain`, for `mcptools`, which offers a server's tools; `api` the `ports` and `domain` of `mcp`; only `cmd/*` wires the manager to the registry (delta `2026-10-mcp-client`) |
| `activeai` | its own `ports` and `domain`, `ports` and `domain` of `sessions` (for `block.closed` and the escape-sequence stripper), plus `bus`, which its `ports` import to name `block.suggestion`; never `llmgw`, `agents` or `api`. `cmd/umbrald` implements its `Model` port over the router, always `LocalOnly`, and its `Blocks` port over the block reader (delta `2026-10-active-ai`) |
| `hunks` | stdlib only: a leaf that `worktrees/domain`, the agents runtime, `tools/adapters` and `api` read diffs through, so a worktree's diff and an approval's give the same id to the same hunk (delta `2026-10-hunks-file-tree`) |
| `gitenv` | stdlib only: a leaf the `context` and `worktrees` adapters build every `git`'s environment through — the daemon's own `GIT_*` variables dropped, and for a read no lazy fetch and no transport (T-HRD-28) |
| `handoff` | stdlib and `golang.org/x/sys` only: a leaf that moves frames and descriptors and knows nothing of what they are. Only `cmd/umbrald` imports it, which owns the steps and every module a handoff touches (delta `2026-10-pty-handoff`) |
| `remote` | its own `ports` and `domain`, plus `bus`, which its `ports` import to name `remote.state_changed`; its adapters run the `ssh` binary and use `store`. It imports no other module. `api` imports the `ports` and `domain` of `remote`: the relay — routing by `host/` ids, a connection per client and host, ids prefixed back — lives in `api`, the only package that knows the wire format, and `cmd/umbrald` probes a host's daemon through `client` (delta `2026-10-remote-hosts`) |
| `plugins` | its own `ports` and `domain`, `context/domain` (the bundle builder and digest a plugin shares with a skill) and `mcp/domain` (the server shape `mcp.server.add` checks); `bus` in its ports, to name `plugin.changed`; its adapters parse TOML and use `store`. It imports no other module: `cmd/umbrald` hands it the MCP manager, the skill store, the bundle reader and the detection parser through its outbound ports, and `api` serves its inbound port as `plugin.*` (delta `2026-10-plugins`) |
| `slots` | stdlib only: the arrival-order semaphore of the runtime's turn slots and the router's per-provider queues (T-F2-04). `agents` and `llmgw` may import it, so neither reaches the other through it |
| `obs` | stdlib, and OpenTelemetry from T-F1-18; imported only by `cmd/*`. Modules count through a port of their own, which `cmd/umbrald` gives the `obs` implementation (delta `2026-10-tool-call-repair`) |
| `cmd/*` | everything |

Each of those four modules needs its own `components` entry and `deps` block in
`.go-arch-lint.yml` before its first file lands, or `task arch` passes by having nothing to
check. T-F0-14, T-F0-15 and T-F0-16 name that file for exactly this reason.

### 5.2b Environment injected into panes (REQ-INT-001)

| Variable | Value |
|---|---|
| `UMBRAL_ENV` | always `1` inside a managed pane |
| `UMBRAL_SOCKET_PATH` | socket of the session that owns the pane |
| `UMBRAL_BIN_PATH` | absolute path of the `umb` binary |
| `UMBRAL_WORKSPACE_ID`, `UMBRAL_TAB_ID`, `UMBRAL_PANE_ID` | location of the pane |
| `UMBRAL_SESSION_ID` | terminal session attached to the pane |
| `TERM` | `xterm-256color` (REQ-TERM-013) |
| `COLORTERM` | `truecolor` (REQ-TERM-013) |
| `UMBRAL_SESSION` | `1`, the marker sessions carried before REQ-INT-001, kept for compatibility |

Umbral's values win over any caller-supplied value — except `TERM` and `COLORTERM`, which
replace only the daemon's own inherited values: a pane or layout that declares them in its `env`
keeps what it declared. The daemon's terminal is never a pane's; under `systemd` or `launchd` it
has none, and a shell with no `TERM` runs readline as a dumb terminal (delta
`2026-09-pane-term`). An integration reports only when
`UMBRAL_ENV=1`, so the same hook is inert outside Umbral.

Every inherited or declared `UMBRAL_*` value is dropped before Umbral's are set, not merely
overridden: a daemon autostarted by `umb` from another daemon's pane inherits that pane's
`UMBRAL_PANE_ID`, and a session in no pane — a thread's PTY — would otherwise keep it. Such a
session gets `UMBRAL_ENV`, `UMBRAL_SESSION_ID`, `UMBRAL_SOCKET_PATH` and `UMBRAL_BIN_PATH`, and no
workspace, tab or pane id. `UMBRAL_BIN_PATH` is the `umb` beside `umbrald`, then the first on
`PATH`; with neither it is left out and the daemon logs a warning. A moved pane's processes keep
the ids they started with, which still reach the pane as aliases (REQ-WS-007). Delta
`2026-10-integration-surface`, decision 11.

A session the daemon owns for a thread — its PTY or an ACP terminal's session — also gets
`UMBRAL_AGENT_SESSION=1`, dropped like every `UMBRAL_*` value so no pane carries it. It is not
part of REQ-INT-001's interface: only the zsh bootstrap reads it, and turns `PROMPT_SP` off after
the user's rc and again in its precmd and preexec hooks — zsh writes the mark before precmd, and
preexec runs after every precmd hook, a late-appended one included — so a last line printed without a newline is not
erased from what `run_command` returns. A user's own zsh pane keeps the option (delta
`2026-10-zsh-prompt-sp`).

### 5.3 Default policies

| Risk | `ask` mode | `normal` mode | `auto-edit` mode | `full-auto` mode |
|---|---|---|---|---|
| ReadOnly | allow | allow | allow | allow |
| WriteFS (inside the write root) | not exposed | ask (with diff) | allow | allow |
| WriteFS (outside the write root) | not exposed | ask | ask (`outside_write_root`) | ask (`outside_write_root`) |
| Exec (cwd inside the write root) | not exposed | ask | ask | allow |
| Exec (cwd outside the write root) | not exposed | ask | ask | ask (`outside_write_root`) |
| Network | not exposed | ask | ask | ask |
| Destructive pattern | — | ask, ignores `always` | ask, ignores `always` | ask, ignores `always` |

**Write root** = the git root of the thread's cwd or, when there is no repo, the cwd itself. It is
the agent's write boundary and has nothing to do with the structural workspace of §3.2 (finding
B-09).

**`full-auto`** (REQ-ORC-004, T-F2-05, delta `2026-10-full-auto`) is a thread's flag, never a
stored mode: `threads.full_auto` sits beside `threads.mode`, the mode the thread returns to. A turn
decides under `full-auto` only while the flag is set **and** its worktree is active, so its write
root is always the worktree (`agents.TurnPlace` reads both, for the turn and for
`policy.explain`). `thread.update` refuses it to a thread without an active worktree, checked by
the runtime and again in the write that sets the flag, and `thread.create` refuses it outright.
Migration 0008's triggers clear the flag in the same write that moves the worktree out of
`active` — a merge, a discard, a `close_group` or the missing check — or takes it from its thread.
Taint and the destructive floor still ask, and so does `Network`, unless a user `allow` rule
allows it as in `normal`.

- **An Exec's cwd** is the directory the turn hands `run_command`: the worktree's directory
  matching the thread's. The thread's PTY keeps its shell between commands, so a line that ran
  `cd` elsewhere leaves the next one starting there; and any line can `cd` out or write outside
  through a path of its own. The policy cannot see either: the worktree is Art. 5's disposable
  boundary for what `full-auto` allows, not a sandbox. Where the sandbox enforces, the kernel
  is the boundary instead: the shell of Umbral's own thread in `full-auto` is confined to its
  worktree (REQ-SBX-006, delta `2026-11-full-auto-sandbox`, T-HRD-17; §5.3f), and a hosted
  agent's process is (REQ-SBX-001, T-HRD-15). Where it does not — another system, an old
  kernel, `[sandbox] mode = "off"` — `full-auto` runs as this paragraph says, and the
  thread's `sandbox` reads `unconfined`. A hosted agent's terminals are sessions the daemon
  starts, outside the agent's own sandbox: under `full-auto`, where those inside the worktree
  run unasked, each is started in a shell confined as the thread's own would be
  (REQ-SBX-007, delta `2026-11-hosted-terminal-sandbox`, T-HRD-21), or refused; in any other
  mode each is a decision and runs unconfined.
- **An agent's terminal cannot land its own work.** The destructive pattern `umb_worktree_change`
  is a textual barrier: a renamed binary, or a launcher the normaliser does not know, escapes it. So `internal/api` reads the connecting
  process from the kernel (`SO_PEERCRED`, `LOCAL_PEERPID`) and refuses a client inside an agent's
  terminal — a thread's live PTY shell, or a hosted ACP agent's process, is the process or a
  parent of it, or leads its POSIX session — every method marked `userOnly` (API §2 "An agent's terminal"): `worktree.merge`,
  `discard` and `close_group`, `approval.respond`, `thread.update`, the skill, MCP and rule
  changes, `session.input`, and every method that starts a process (`session.create`,
  `pane.split`, `tab.create`, `workspace.create`, `layout.apply`). `cmd/umbrald` composes the check
  from `sessions.Service.AgentShellPIDs`, the ACP host's `AgentPIDs` (delta
  `2026-10-hosted-agent-peer`), `proctree.Ancestors` and `getsid`; the verdict taken
  as the connection starts holds for it, and a peer that cannot be read while an agent's
  terminal is open is refused. A thread's shell that has exited counts while its POSIX session
  holds a live process, read from `/proc` on Linux, whose kernel keeps the session id allocated
  meanwhile; on macOS a process an exited shell left behind is not recognised (T-HRD-36). Only
  Linux and macOS report a peer's pid. A process that calls
  `setsid` and then forks away from its parents escapes it, and so does a command handed to a
  launcher outside the terminal (`systemd-run --user`, `at`, `ssh localhost`).
- **An Exec with no cwd asks** under `full-auto`: it is not known to start inside the worktree.

**How the table and DD-006 meet** (T-F1-03, `internal/security/domain/policy*.go`; delta
`2026-09-policy-precedence`):

- **Step 0, exposure, comes first.** A tool the mode does not show the model is `deny` with
  reason `not_exposed`: `ask` shows ReadOnly only (REQ-AGT-009) — a destructive command
  included, which is what the `—` cell means — and an unknown mode shows nothing.
- **A destructive pattern is a floor:** at least `ask`, never offered as `always`, and a matching
  `deny` rule still denies. Otherwise DD-006's order holds.
- **`auto-edit` decides writes at step 4 both ways:** inside the write root `allow`, outside it
  `ask` with `outside_write_root`, whatever the `allow` rules say (REQ-AGT-013). In `normal`, an
  `allow` rule may allow a write anywhere (REQ-AGT-014).
- **Rules** match a glob over the tool name and a glob over the target (the command line, the
  path or the URL); `*` spans `/`. A rule with a `thread_id` applies to that thread only. For a
  command line, split at the separators below: a `deny` rule matches the whole line or any part;
  `allow` rules must match every part; a line with no command is never allowed by a rule.
- **The trace is complete:** every step is evaluated whatever decided; one is marked as
  deciding, and every other match notes that it was overridden (API §5.36, REQ-SEC-009).
- **Destructive patterns** are matched against each simple command of an `Exec` target after
  normalisation. The line is parsed as bash parses it (`mvdan.cc/sh/v3/syntax`), so quotes,
  escapes and separators mean what they mean to the shell and every simple command is found,
  inside `$(…)`, subshells, functions and loops too. Each loses its leading `VAR=value` words and
  the wrappers `sudo`, `doas`, `env`, `xargs`, `nice`, `nohup`, `time`, `command`, `exec` and
  `builtin` with their flags — also `ionice`, `stdbuf`, `timeout` (and its duration), `chroot`
  (and its root), `parallel`, `busybox`, and the launchers `setsid` and `systemd-run`; its
  program is reduced to its base name; and its words, with any output redirection, are joined by
  single spaces, a flag in the spelling its program reads it (T-HRD-24): a long option the
  patterns name is spelled out from any prefix of it, since GNU getopt and git accept an
  unambiguous one (`rm --recursiv`, `git reset --har`, `git push --forc`), and a Go-flag
  program's options — terraform's — take their single-dash form, `--destroy` and
  `-destroy=true` read as `-destroy`. A prefix is read as the option it may stand for without
  the program's full list, so an ambiguous one asks once more; words after `--` are read so
  too, since a `--` may be an option's value (`git push -o -- --forc`). Rule bundles' and local overrides' patterns match the same canonical string, so one
  written against a raw spelling (`--auto-approve`, `--recursiv`) never matches.
  A script the line hands to a shell is normalised again as a line of its own:
  `sh`/`bash`/`zsh -c '…'`, `eval`'s and `watch`'s words, `ssh`'s command after its host, an
  `alias` definition, `trap`'s first operand, the `-c` of `su`, `runuser`, `script` and `flock`,
  find's `-exec`/`-execdir`/`-ok`/`-okdir`, and the here-document or here-string a shell, `at`,
  `batch`, `ssh`, `su` or `source /dev/stdin` reads. A wrapper's flag missing from its table is
  read both ways, as taking a value and not; a shell's unknown long option asks. The inline
  program of an interpreter (`python -c`, `perl -e`, `node -e`, awk) is not shell; its words are
  read with the separator split the normaliser used before the parser, and one reading its
  program from stdin reads a here-document's or here-string's, or asks. ssh's `-o ProxyCommand`
  and its kin are scripts, the keyword split as OpenSSH splits it, and its `-F` asks; strace's
  `-o '|cmd'` or `--output` is a script; a cluster of short flags is read letter by letter; and
  PowerShell's parameters are read after `-`, `--`, `/` or a Unicode dash, its encoded ones asking. Three things make a line ask with no pattern,
  named in the trace (delta `2026-10-shell-parser`): `dynamic_word`, a word built at run time — a
  variable, a command, process or arithmetic substitution, `$'…'`, a brace expansion, an unquoted
  glob — or arguments taken from stdin (`xargs`, `parallel`) or split from a string (`env -S`);
  `stdin_script`, a shell, `at`, `batch` or `ssh` reading its commands from stdin with no
  here-document or here-string; and `unparseable`, a line bash cannot parse, or scripts nested
  more than three deep; also arithmetic, which evaluates a variable as an expression, an
  interactive shell's history expansion (`!`, `^old^new`, `fc`, `r`), zsh's `=cmd`, `hash -p`,
  and `tmux` or `screen` driving a terminal. A prompt variable (`PS0`…`PS4`, `PROMPT_COMMAND`,
  zsh's `PROMPT`) and `complete -C`/`bind -x` hold scripts, read as such; output redirections
  count on any statement, a block, subshell or loop included. The floor is not a sandbox: a
  program that runs a command it is given and is not in the lists, or a renamed binary, still
  escapes it, which is why the daemon's peer check, not a pattern, refuses an agent's
  terminal the `userOnly` methods. A write into Umbral's configuration directory — the one holding `config.toml`, `models.toml` and the rule overrides, resolved at start through its nearest existing ancestor — is a floor at the same step: every WriteFS action into it asks with the detail `umbral_config`, never as `always`, in every mode and whatever the `allow` rules say, so no file tool of the agent's writes the rule overrides (delta `2026-12-local-rules-add-only`, T-HRD-27). A relative target is placed against the action's cwd, never against the directory itself, and the match ignores case on macOS and Windows. A command's own writes there (`run_command`, `terminal_interact`, a hosted agent's process) are not this floor's: they are decided as commands and bounded by the sandbox, and the data directory, which holds the remembered rules but also every thread's worktree, is not protected by it (the delta's residuals). Lines are parsed as bash even in a zsh or fish thread, and also read as those dialects may read them where they part (T-HRD-25): each comment bash finds is read again with its `#` as a word, as an interactive zsh without `interactive_comments` reads it — and a thread's own zsh session turns that option on after the user's rc and before every prompt — while a single-quoted string ending in a backslash, which fish continues past its quote, asks as a word built at run time; a comment zsh cannot read (an apostrophe in it) asks so too. fish's `and`, `or`, `not` and zsh's `-` and `repeat N` are read as wrappers. A word the line spells statically is read as the shell reads it, so
  `env 'A=x y' rm -rf /` is `rm`. The rules' split above is unchanged. The built-in list: recursive `rm`; `git push` with
  `--force`, `-f` (alone or in a
  short-option cluster, `-uf`), `--force-with-lease`, `--mirror` or a `+refspec`; `git reset --hard`;
  `git clean -f`; `mkfs`; `dd of=`; `kubectl delete`; `terraform destroy`/`apply -destroy`;
  `helm uninstall` (or `delete`, `del`, `un`); `docker`/`podman system prune` and
  `volume rm|remove|prune`; `find -delete`;
  `shred`, `wipefs`; `shutdown`, `reboot`, `halt`, `poweroff`; SQL `DROP TABLE|DATABASE|SCHEMA`;
  a redirection onto a block device; recursive `chmod`/`chown` of `/`; `umb skill install`,
  `enable` or `remove` and `umb mcp add`, so the agent cannot change what instructs it or which
  tools it has (REQ-SKL-005, deltas `2026-09-skills-cli`, `2026-09-cli-mcp` and
  `2026-10-skill-catalog`); `umb worktree merge` or `discard`, so it cannot land or drop its own
  work without the user's review (delta `2026-10-worktree-methods`); `umb rules key add`, `rotate`
  or `remove`, `rollback` or `reset`, and `umb mcp remove`, so it cannot change the rules that
  decide for it or drop a server the user added; `umb mcp trust`, so it cannot offer itself a
  server's tools (`umb_mcp_trust`, delta `2026-12-mcp-trust-pin`); `umb remote add` or `remove`, so it cannot change
  which machines the daemon reaches (delta `2026-10-remote-hosts`); `umb plugin install`, `remove`
  or `run`, so it cannot add tools or instructions through a plugin, or launch a plugin's command
  as the user (`umb_plugin_change`, delta `2026-10-plugins`). The daemon refuses all of these `umb` methods to
  an agent's terminal whatever the line looks like; the patterns ask for what escapes that check
  (delta `2026-10-rules-mcp-patterns`). A rule bundle replaces it (REQ-SEC-010).
- **MCP tools are `Network`**, whatever their transport and whatever the server says of them:
  what they do happens outside Umbral's view. They ask by default (REQ-MCP-004), a tainted turn
  asks for them, `ask` mode does not offer them, and a rule `mcp_<server>_*` or one naming the
  tool decides instead. The target is the call's arguments as compact JSON. Server names are
  `[a-z0-9]{1,32}`, so a server's prefix covers its own tools only (delta `2026-10-mcp-client`).
- **The write-root test is lexical**: the target is resolved against the thread's cwd and
  cleaned, so `..` cannot escape, and a sibling sharing the root's prefix is outside. Resolving
  symlinks is the caller's (the tool, T-F1-09), which does I/O.

### 5.3b Built-in tools (T-F1-09)

The tools module's registry (`internal/tools/adapters/registry`) holds every tool with a JSON
Schema and a risk (REQ-AGT-002); the built-ins are `internal/tools/adapters/builtin`
with `run_command` from T-F1-10. Delta `2026-09-builtin-tools`:

- **Every call goes through the registry**, which validates the input against the schema
  (`invalid_args` otherwise), refuses a cwd or write root that is not absolute, and runs the
  call only under the grant decided on its own action — recomputed at invoke, so a target that
  moved since is refused — when that grant is an `allow` or an approved `ask`. The risk decided
  on is the one the tool registered with.
- **Targets follow symlinks**: the path the policy sees, and the cwd and write root, are
  resolved through the nearest existing ancestor, so a link out of the write root asks. A write
  or a read of a file goes to the target the grant was checked against, resolving nothing
  again, inside an `os.Root`: opened on the write root for a target inside it — the policy's
  own lexical test — so no directory between the two, replaced by a link since the check,
  leads out of it; and on the target's nearest existing directory for any other, which a
  person approved. It fails if a component below that root or the target became a link out
  of it since the check (delta `2026-11-write-root-anchor`, T-HRD-22).
- **File tools read only regular files of at most 16 MiB**, opened without blocking.
- **`write_file` and `edit_file` preview a unified diff** for `approval.requested`
  (REQ-AGT-012); `edit_file` needs `old_string` to match exactly once unless `replace_all`;
  a write goes through a temporary file and a rename, and keeps an existing file's mode.
- **`fetch_url` is egress** (Art. 4): a URL the redaction rules would change is refused; every
  request, each redirect hop, is recorded in `egress_log` (`provider = 'fetch_url'`, the URL as
  payload) before it is sent, failing closed. It connects to no loopback, private, link-local,
  shared or multicast address, checked at dial time after resolution, redirected or not, with
  no proxy; `http`/`https` only, five redirects, 10 s, 2 MiB (REQ-AGT-018). Its result is
  tainted (REQ-SEC-006), and so is a failure once the request is made: Go's client quotes a
  redirect hop's URL, which the server chose, in the error the model reads. The call is
  recorded as an error that is tainted, through the tools domain's `TaintedError`, its text cut
  at 4 KiB since the client quotes a `Location` it cannot parse whole; a URL refused before
  anything is sent is the model's own and is not (T-HRD-32, delta
  `2026-11-security-audit` addendum D).
- **`skill_load` reads an installed skill** (REQ-SKL-004, delta `2026-10-skill-catalog`):
  `{name, file?}`, ReadOnly, its target `name` or `name/file`. It serves an enabled skill only —
  `SKILL.md` whole, or one file of the stored bundle checked as a bundle entry — cut at
  256 KiB as `read_file` cuts; a file the bundle lacks is `VALIDATION_ERROR`. Each load reads
  the stored copy once, under the store's lock, as install read the bundle (regular files and
  directories only, a link in the copy refusing the load, the bundle limits), checks that read
  against the installed digest and serves the entry from it (`.` is `SKILL.md`); a copy changed
  after install, or one that no longer reads as a bundle, is `VALIDATION_ERROR` naming the skill
  and telling the user to reinstall it, the reader's detail logged rather than sent to the model
  (delta `2026-10-skill-load-digest`). Its
  result is tainted (REQ-SKL-005, REQ-SEC-006); a refusal is a tool error in the daemon's own
  words. Each turn's system prompt lists the catalog — every enabled skill by name, at most 64,
  its description made one line (whitespace collapsed, control and format characters dropped)
  and cut to 256 characters — under `# Skills`, after the rules files and inside
  the budget, read again for every turn (REQ-SKL-007). The entries sit in one `<skills>`
  block, after a preamble naming the descriptions as their authors' untrusted third-party text,
  not instructions, with `&`, `<` and `>` in each entry escaped so none can close the block;
  the 256-character cut applies before escaping, and the budget counts the rendered entry (delta
  `2026-10-catalog-third-party`).
- **A thread with an active worktree runs in it** (REQ-WT-002): each turn reads, as it starts,
  the thread's active worktree through `agents/ports.Worktrees` — the check that marks a gone one
  `missing` included — and runs with the worktree as its write root and, as its cwd, the
  worktree's directory matching the thread's own while its real path stays inside the worktree,
  or the worktree's top otherwise. Attachments resolve there too, and `policy.explain` explains
  with the same directories (`agents.TurnPlace`, which also returns the mode the turn decides under). A git failure here stops the turn
  `storage_error` rather than run it in the main copy. The thread's `cwd` does not change, so a
  merge or a discard puts its next turn back in its own directory. `worktree.create`, `merge` and
  `discard` take the thread's send lock and refuse with `CONFLICT` `running` while the stored
  thread is `running` or `awaiting_approval`, so a turn never changes directory or loses its
  worktree part way; a discarding `close_group` holds every one of its threads' locks, in
  thread-id order, across all its discards. `thread.create` with `worktree` writes the thread,
  then the worktree; when git refuses the worktree the thread is kept without isolation and the
  answer names the refusal (REQ-WT-008), and any other failure deletes the thread (delta
  `2026-10-worktree-methods`).
- **`run_command` runs in the thread's own PTY** (REQ-AGT-003): a session created on first use
  in the thread's cwd, owned by the thread, its input held by the agent, and reused after, so
  the shell's state carries over. A thread whose cwd changes — it moved into its worktree, or
  back out once the worktree was merged or discarded (REQ-WT-002) — has that shell closed and a
  new one started in the new cwd at its next command. The command — one line, with no control character, which the shell's line editor would act on even inside quotes — is typed as the agent; the block
  it opens is marked origin `agent` with the thread, and the call returns when that block
  has closed and the shell has drawn its next prompt, or 500 ms after the close for a shell
  slower than that — so a `terminal_interact` call decided right after it is decided on the
  prompt its keys will find; a cancel, the command's time bound or the shell's exit ends that
  wait, which never extends the bound, and an ACP terminal's command is not waited for (delta
  `2026-11-run-command-prompt`) — with the exit code and the last 64 KiB of output, marked not persisted when the
  block's row could not be written. 120 s by default, 600 at most. Cancelling sends SIGTERM to
  the process group of every child of the shell and SIGINT to the shell, then SIGKILL 300 ms
  later, returning within 500 ms with the shell alive (REQ-AGT-007). While the cancelled command
  holds the PTY in silence, the shell is interrupted again every 100 ms. An interrupt that lands
  after the command ended stays pending in bash and zsh and would drop the first byte of the
  next line, so the agent's next command after an interrupt is typed after an empty line, which
  runs nothing and opens no block; the bash integration disarms its DEBUG trap in its first
  `PROMPT_COMMAND` hook, so no hook of the prompt is taken for a command (delta
  `2026-10-agent-pty-settle`).
- **Output is bounded**: `read_file` 256 KiB, `grep` 500 matches of 300 characters, `glob` and
  `list_dir` 1000 entries; searches skip `.git`, binary files and files over 4 MiB.

### 5.3c Context assembly (T-F1-11)

The context module (`internal/context`) gathers what a turn's prompt carries besides the
conversation. The domain renders it with `text/template` (`domain/templates`); the adapter
`adapters/local` reads the machine behind the port `Gatherer`, and `@block` text comes through
the port `Blocks`, which `cmd/umbrald` wires to the block history together with the agent
runtime (T-F1-13).

- **Rules files** (REQ-CTX-001) are searched from the cwd up to the repository root — the same
  root §5.3 calls the write root: the nearest directory at or above the cwd holding `.git`, or the
  cwd alone outside a repository. They are listed in the system prompt highest precedence first,
  and the prompt says the earlier one wins. A candidate is read only if its resolved path stays
  inside the resolved root — a clone can carry `AGENTS.md -> ~/.aws/credentials` — and is a
  regular file with no NUL byte; each is capped like an attachment.
- **Attachments** (REQ-CTX-002, REQ-CTX-005): a `file` is a regular file, opened without
  blocking, relative to the thread's cwd; a `dir` is a one-level listing, sorted, directories
  ending in `/`; a `block` is its command, its exit code (or that it did not report one) and its
  plain text. Each keeps at most 256 KiB, cut on a UTF-8 boundary, and says how many bytes it
  left out, counted against the file's size, not what was read. Content with a NUL byte is
  binary: none of it is included, and the context says so. An attachment that names nothing of
  its kind is `domain.ErrUnknownAttachment`, which `thread.send` answers with `VALIDATION_ERROR`.
  A `stdin` attachment (REQ-CLI-001, delta `2026-10-umb-ai`) arrives inline with the request,
  so the runtime builds it without the gatherer (`domain.NewStdinAttachment`); it takes the same
  256 KiB cap, is recorded with `ref: "stdin"`, and when the client stopped reading before the
  end the context says `[the client stopped reading stdin after <n> bytes; the rest was never
  read]` — bytes past the client's limit were never counted, so no omitted count is given.
- **Git** (REQ-CTX-003): the repository root, the branch (or `(detached at <sha>)`),
  `git status --short` and `git diff --stat`, run at the repository root, 5 s each, each section
  capped at 32 KiB. **No command the repository's configuration names runs**: in `auto-edit` the
  agent may write `.git/config`, and reading context is not a tool call the policy decides on. Git
  runs with `core.fsmonitor=false`, every configured filter driver overridden empty and not
  required, no external diff or textconv, `--ignore-submodules=dirty`, no optional locks and no
  prompt; a filter name no `-c` override can carry stops git reading the worktree. Nor does it
  reach a remote: a promisor remote's lazy fetch would run the `uploadpack` the configuration
  names. `GIT_ALLOW_PROTOCOL=none` is the guard that holds on every supported git, since git
  checks that allow-list before any `protocol.*` setting; `protocol.allow=never` alone does not,
  because a repository's own `protocol.<name>.allow` is read before it. `GIT_NO_LAZY_FETCH=1`
  (git 2.45 and later) stops the fetch before a transport is chosen. The daemon's own `GIT_DIR`,
  `GIT_WORK_TREE`, `GIT_INDEX_FILE`, object-store and `GIT_CONFIG_*` variables are dropped, so
  the cwd's repository is the one read. `internal/gitenv`, a standard-library leaf, builds this
  environment for the worktree engine's reads too (T-HRD-28). Accepted consequence: in a
  blobless or partial clone a read never fetches a blob that was never fetched, so a section or
  a worktree diff needing one says it could not be read; status and diff over checked-out
  content are unaffected. "Not a
  repository", or no git, means no section; any other failure — a timeout, a `safe.directory`
  refusal — is a section saying the state could not be read, and why.
- **Budget and compaction** (REQ-CTX-004, REQ-HRN-004, T-F1-12, `domain/budget.go`; deltas
  `2026-09-context-budget`, `2026-12-proactive-context-compaction`): no model's tokenizer is loaded — a BPE table costs tens of MiB of the
  daemon and covers one family — so everything sent is estimated at a token per three bytes of
  UTF-8, rounded up, plus four a message. That over-counts English and code and matches CJK, so the
  error compacts early rather than overflow; the router's looser four-characters filter (DD-004)
  then passes whatever was compacted to fit. The reserve is the call's `max_output_tokens`, or a
  quarter of the window up to 8192, never over half of it. To prevent large-window models (e.g. 1M
  context) or unknown-window models (`window == 0`) from burning a thread's token budget before
  compacting, the runtime computes an effective compaction window bounded by `[agents]
  compact_threshold_tokens` (when set) or a budget-aware soft cap `clamp(budget_tokens / 6, 24000,
  64000)`, taking `min(modelWindow, soft)` when `modelWindow > 0`. In cache-safe mode
  (`CompactCacheSafe`), stale tool outputs over 2 KiB outside the last 6 messages are micro-pruned
  proactively once estimated history exceeds `min(16000, available/2)` with zero LLM calls and an
  immutable `req.System`. Over the effective window minus the reserve, the oldest messages are
  summarized by the `fast` class — falling back to the thread's own model when `fast` is
  unavailable — and the newest that fit are kept, starting with the user's latest request
  (kept verbatim mid-turn) and never with a tool result apart from its call. The summary, at most
  a fifth of the budget, is persisted as a `system_note` checkpoint (and rides as a leading user
  checkpoint message in cache-safe mode, or in the system prompt under a header in legacy mode),
  and a later compaction replaces it by summarizing it again. Users may also trigger compaction on
  demand on an idle thread via `thread.compact` (API §5.58). What must stay not
  fitting, or a summary that cannot be made, is `ErrContextOverflow`, with no request sent.
- **Redaction** is not the context module's: the router redacts everything once before the first
  candidate (DD-004), attachments included.

### 5.3d Agent runtime (T-F1-13)

`internal/agents` runs threads (REQ-AGT-001…015). Its core (`agents-service`) reaches the other
modules only through their ports — the thread store (`adapters/threadstore`), the model router
(`Models`: `Stream` with a thread's model or class, and `Window`), the tool registry, the context
gatherer — and publishes through a `Publisher`; `cmd/umbrald` wires them. Delta
`2026-09-agent-runtime`:

- **`thread.send`** validates, returns the original `{turn_id, message_id}` for a client id the
  thread already has (checked first, under a per-thread lock, and again in the store's
  transaction — REQ-AGT-015), reads the attachments, and persists the user message — its text with
  the attachments rendered after it — while marking the thread `running`, in one transaction. A
  turn already running is `CONFLICT`; a spent budget `BUDGET_EXCEEDED`. The turn then runs on the
  runtime's context, not the request's.
- **Turn slots** (REQ-ORC-001, REQ-ORC-002, T-F2-04; delta `2026-10-parallel-turns`): turns of
  different threads run at once, each in its own goroutine with its own PTY, write root,
  approvals and budget, and one thread's turns stay serial under its send lock. At most
  `[agents] max_concurrent_turns` run together. A send takes its place in an arrival-order queue
  (`internal/slots`) before its transaction, and a send over the limit writes the thread
  `running`, `working` and `queued`. Its turn waits for its place before it reads anything,
  clears `queued` once granted, and releases the place after its end is written. A cancel while
  it waits ends it `cancelled` with no model call, and so does a daemon stop; a held turn is not
  stall-checked until it starts, and its stall clock starts then. Nor is a turn while its model
  call waits for its provider, between the router's `queued` and `sent` events (DD-004). The place, not the thread, is what is queued: a
  `worktree.*` change still sees the thread `running` and refuses (§5.2's `worktrees` row).
- **A turn** reads its thread once — so a model change applies from the next turn
  (REQ-AGT-010) — along with its rules, the tools its mode exposes (`ask`: ReadOnly only,
  REQ-AGT-009), the system prompt (§5.3c) and the history rebuilt from the stored messages and
  tool calls. Each step compacts if it must (§5.3c), calls the model, and runs the tools asked
  for through `security.Decide` and the registry: `deny` is `denied_by_policy`, `ask` pauses the
  turn on an approval (below), `allow` runs. It ends at the model's
  answer without tools, at `max_steps`, or when the thread's tokens reach its budget
  (REQ-AGT-008).
- **Persist before notify** (DD-007): the assistant message is inserted with its first text
  delta and each later delta appended before it is published; every tool-call status is saved,
  then published; a compaction's summary is a `system_note` before `context.compacted`; the
  turn's usage and state are written before `thread.turn_finished`. Reasoning deltas are
  published only. **A write that fails stops the turn** with `storage_error`, publishing and
  running nothing it could not record (Analyze C-01); `ErrContextOverflow` is `context_overflow`;
  a routing failure `provider_error`.
- **Approvals** (REQ-AGT-004, 005, REQ-SEC-005, T-F1-14; delta `2026-09-approvals`): an `ask`
  persists the approval — target as `summary`, the tool's diff for writes (REQ-AGT-012) — and the
  thread as `awaiting_approval`, publishes `approval.requested`, and waits. `approval.respond`
  writes the decision, and the rule a `thread` or `always` scope remembers (tool plus the exact
  target), in one transaction, then resumes the turn; a destructive command, a target holding
  `*` or `?`, or a compound command line is kept `once`. A denial is a `denied_by_user` result the model reads; a turn
  cancelled while it waits leaves the approval `expired`.
- **Attention** (REQ-AGT-016, T-F1-24; delta `2026-10-attention-focus`): the runtime keeps, in
  memory, which thread each viewer views — a viewer is an API connection, which `thread.focus`
  names and its close forgets. A turn's end writes `idle` and `seen_at` while any viewer views its
  thread, `done` otherwise; a focus moves `done` to `idle`. Every change of attention — turn start,
  approval asked and answered, turn end, focus — is written, then published as
  `ThreadAttentionChanged`, under a per-thread attention lock that a focus and a turn's check for
  viewers share, so a focus never lands between that check and the write. The answered approval's
  `working` is written by `approval.respond` and published by the resuming turn. The locks live for
  the daemon's run, one per thread. The wait engine subscribes to the event, so a wait for `idle`
  settles on a focus.

### 5.3e The TUI's agent panel and unified modes (T-F1-20, DD-044)

The agent view and setup console are part of the TUI model (`internal/tui/agent.go`,
`internal/tui/setup_mode.go`), not packages of their own. They share the model's layout, key
routing, persistent top header, and event loop. Under `DD-044` (`REQ-TUI-014`), `SHELL`,
`AGENT`, and `SETUP` each render full-width (`m.width` columns) in the same terminal viewport
without splitting the shell beside the agent, while shell sessions stay alive at full width in
the background (`session.resize` only reflects terminal window size, shell splits, or the block
list). A permanent compact header sits at the top of every frame (`>_ umbral`, mode tabs
`SHELL` / `AGENT` / `SETUP`, shell tabs, active working directory, model, and status badges),
and every frame is strictly bounded to `m.height` rows × `m.width` cells.

- **Keys & Mouse.**
  - `ctrl+space` / `f2` (and `ctrl+f` on macOS) toggles full-screen mode between `SHELL` and
    `AGENT` (REQ-TUI-002, REQ-TUI-014). `f3` (or `/setup`) enters/exits full-screen tabbed
    `SETUP` (`Settings`, `Providers`, `Models`, `MCP & Skills`, `Agents`, `Hooks`, `Index`,
    `Onboarding`); direct shortcuts (`alt+m`, `alt+p`, `alt+e`, `alt+g`, `/settings`, etc.)
    jump straight to the matching `SETUP` tab.
  - alt+a attaches the selected block (REQ-TUI-003), and acts only while the block list is
    open. Otherwise it reaches the shell as ESC a.
  - esc snaps back to live bottom when scrolled up, closes a sub-overlay/SETUP view back to
    the prior mode, clears the input, or returns from `AGENT` to `SHELL` when the input is
    empty.
  - In agent mode, ctrl+c stops a turn and never reaches the shell. It stops the turn whose
    approval is shown, else the panel's own. It takes back a message still waiting for
    `thread.create`, and clears the input when there is nothing to stop.
  - Text pasted via bracketed paste (`tea.PasteMsg`) or right/middle mouse click goes into the
    active mode (agent input in `AGENT`, focused shell PTY in `SHELL`).
  - Left-click drag selects visible text in `SHELL` or `AGENT` and copies it to the OS
    clipboard (plus OSC 52); wheel scroll drives `libghostty` scrollback in `SHELL` and
    transcript scrolling in `AGENT`; clicking mode pills or shell tabs in the top header
    switches immediately (`/mouse` toggles mouse capture when host-native mouse is desired).
- **Approvals.**
  - Approvals are every thread's: `approval.list` at start, then `approval.requested`,
    deduplicated by id. The TUI is the client that answers them (API §2).
  - They are answered oldest first, with control chords and never with letters, so a word typed
    as an approval arrives cannot answer it:
    - ctrl+y approves `once`;
    - ctrl+r approves for the `thread`;
    - ctrl+l approves `always`;
    - ctrl+x denies;
    - ctrl+e shows or hides the diff.
  - A thread's `thread.turn_finished`, or a `thread.cancel` answered `stopped_at: null`, takes
    that thread's approvals off the panel.
  - An answer that never reached the daemon puts its approval back. A `CONFLICT` or `NOT_FOUND`
    answer means it was already decided or has expired.
  - In shell mode the status line says the agent is waiting while any approval is pending.
- **Every thread of the focused workspace** (T-F2-06, REQ-ORC-003, delta `2026-10-panel-threads`).
  - Under the extensions view the panel lists the threads of the daemon's focused workspace,
    read with it from one `session.snapshot`, or those of no workspace when none is focused. A
    row is the thread's id, `attention_state`, a hosted thread's agent and `egress_visibility`,
    `queued` when held, worktree id or `no worktree`, pending approvals and title; six rows at
    most, the rest `… n more`. The selected thread is marked `>` and listed even when it belongs
    elsewhere; a selected hosted thread adds a line saying Umbral does not record its agent's own
    network traffic or file reads, and that the agent can read the repository's main copy and
    every other thread's worktree (REQ-ACP-007, delta `2026-10-acp-cancel-traces`; PRD F2 0.9, T-HRD-12).
  - In agent mode up and down select the previous or next thread; with none selected down takes
    the first. The selected thread is the one viewed (`thread.focus`), shown, sent to and
    stopped. A switch is refused while the panel's thread is being created.
  - The list is read at start, on opening, after the panel creates a thread, and on
    `approval.requested`, `thread.turn_finished`, `thread.attention_changed`, `workspace.focused`
    and `workspace.closed`, and on the first event of a thread listed `queued`. Listings run
    concurrently: one whose snapshot `seq` is below the listing applied is dropped. Rows follow
    the daemon's order, most recently updated first, so a listing can reorder them.
  - A thread is running in the panel once a delta or tool call of it arrives, or a listing shows
    it `running` or `awaiting_approval`, whoever started the turn; only its turn's end, or a
    cancel that stopped nothing, makes it idle again.
  - Once a thread is selected, a message always goes to a selected thread: a TUI run creates at
    most one thread of its own. Picking "no thread" to create another is not offered.
- **The panel's thread.**
  - With none selected, the first message creates a thread in the directory of the focused
    pane's last command, the `cwd` of its latest `block.closed`, and in the focused workspace.
    That is where the command started, so a `cd` counts from the command after it.
  - A pane that has run nothing uses its session's starting directory.
  - The transcript shows the selected thread. Every thread's events are kept in its own view
    from the start of the run, so switching back finds what arrived meanwhile; nothing is read
    back with `thread.get`. A view lives while its thread is listed: each listing drops the views
    of threads it does not list, an ephemeral thread's (`umb ai`) among them. Tool calls are one
    row each, matched by id.
- **What is sent and drawn.**
  - `@block:`, `@file:` and `@directory:` (or `@dir:`) tokens become `thread.send`
    attachments.
  - Every send carries a fresh ULID `client_msg_id`. A message typed while a turn runs is
    refused in the client.
  - Model text, approval summaries and diffs are drawn without escape, control or format
    characters (bidi overrides, zero-width spaces), with tabs expanded.
  - A block's command in the block list, the OSC 633;E text any program's output can forge, and
    the status line, which can carry a daemon's error or a plugin's command, are made one line
    the same way, and the block list cuts the command by runes (T-HRD-38).
  - A long approval keeps its head, and it and its diff are cut to the panel's height with
    `… n more lines`, so the keys and the input stay visible.
  - Rows are measured in runes, not terminal cells: wide characters can overflow a row.
- **The extensions view** (REQ-TUI-004, T-F1-37, delta `2026-10-umb-mcp-panel`).
  - Under the header, `mcp:` lists every configured MCP server with its state, and its last
    error cut to 40 runes; `skills:` lists every installed skill, `on` or `off`. Either says
    `none` when empty. Rows break between items, never inside one, and each list takes at most
    two rows, the rest counted as `… n more`. Names, states and errors are made one line
    (sanitized, whitespace and newlines collapsed to a space) before they are drawn.
  - Both lists come from `mcp.server.list` and `skill.list`: at start, whenever the panel
    opens, and on every `mcp.server_state` or `skill.changed`. The client lists again rather
    than patching from the payload; the daemon stores before it publishes (DD-007), so the
    listing sees the change. Removing a server publishes nothing, which is why every opening of
    the panel lists too: ctrl+space, attaching a block, or an approval arriving. A daemon without the module answers `NOT_IMPLEMENTED`, drawn as `none`.
  - The view is read-only but for one step: servers are added and removed with `umb mcp`,
    skills with `umb skill`. A server with tools held (`McpServer.held`, REQ-SEC-006) is drawn
    `NAME STATE, N tools held (ctrl+w)` instead of with its last error, which says the same;
    `(ctrl+space, ctrl+w)` while the keyboard is the shell's.
  - **Trusting a server** (T-HRD-39, delta `2026-12-mcp-trust-pin` decision 7). In agent mode,
    ctrl+w opens the trust view on the next server with tools held, in the list's order, and
    reads `mcp.server.tools`. The view takes the transcript's room: what is asked, the digest
    and the keys first, then each tool's name, description and input schema, every one made
    one line. ctrl+v sends `mcp.server.trust` with the digest the last frame drew, and only
    when that frame drew every tool, measured in terminal cells, not runes; a cut listing names
    `umb mcp trust NAME`, which prints it whole. Both keys are chords and neither sits beside
    an approval's (ctrl+y, r, l, x), so neither a letter typed into the input, nor enter, nor
    a slip toward an approval trusts anything; a ctrl+v the terminal reports as a repeat is
    ignored. A `CONFLICT` (the tools changed, or the server is no longer connected) trusts
    nothing, says so and reads the listing again, which no ctrl+v trusts until ctrl+w shows it
    afresh: a second press aimed at the old tools must not trust the new ones. esc closes the
    view.
  - For each thread's view, a turn's MCP tools (`mcp_*` calls that ended `ok` or `error`,
    not refused or malformed ones) and the skills its successful `skill_load` calls named
    (`args.name`) are gathered once each, and its end adds one row,
    `mcp tools: … · skills loaded: …`, before `turn ended`. A turn that used neither adds none.

### 5.3f Hosted ACP agents (T-F2-07)

A thread created with `agent` (API §5.19) is hosted by a third-party agent that speaks the Agent
Client Protocol, `internal/acp/adapters/sdk` on `github.com/coder/acp-go-sdk`. The runtime keeps
everything else of the thread — the store, the turn's slot, attention, waits, cancel — and swaps
the model loop for one `session/prompt` (delta `2026-10-acp-client`).

- **Launch.** One process per thread, started in the directory its turns run in: the active
  worktree's directory matching `cwd`, or `cwd` itself, which is then its write root
  (REQ-ACP-001). The launch goes through the entry's manifest (REQ-ACP-009):
  - the generated configuration — for OpenCode `"*"` and every named permission `ask`, the
    wildcard first since its last matching rule wins, no MCP server, no plugin, no autoupdate, no
    sharing, plus the entry's allowed `config` keys — is written to the thread's isolated home;
  - that home is `acp/<thread_id>/` of the daemon's runtime directory: `home`, `config`, `data`,
    `cache` and `state`, made `0700` afresh at every launch and removed when the process ends;
  - the environment is `PATH` and `LANG` of the daemon's, `HOME` and `XDG_*` of the isolation,
    the manifest's variable naming the configuration (`OPENCODE_CONFIG`), the entry's resolved
    `env_refs` — resolved like an MCP server's, the keyring or the env fallback of REQ-SEC-012 —
    and, last, the manifest's fixed variables (OpenCode's `OPENCODE_DISABLE_AUTOUPDATE`,
    `_DEFAULT_PLUGINS`, `_LSP_DOWNLOAD`, `_MODELS_FETCH` and `_SHARE`, each `1`), and nothing
    else. An `env_refs` key the manifest reserves as the agent's own configuration (for
    OpenCode `OPENCODE_*`: `OPENCODE_CONFIG_CONTENT`, `OPENCODE_PERMISSION`, …) stops the daemon
    at start, since it would set a permission around the generated file; so does one naming a
    fixed variable (delta `2026-10-opencode-fixed-env`);
  - the process leads its own session, and so its own process group, which a kill ends whole,
    and has no controlling terminal. It counts for the agent's-terminal check of §5.3 from its
    launch. On Linux, when it exits, every process left in its session — whatever its
    process group, found in `/proc` — is killed and then it stops counting, all while it is
    still an unreaped zombie (`waitid` with `WNOWAIT`), so nothing reaches a process that
    reused its pid; each is signalled through a pidfd after its session is read again, and a
    signal a close would send after that is skipped. A session not seen empty within 2 s keeps
    the pid listed for good (fail closed). A pid is counted, not set, so an older agent's
    release never unlists a newer one that reused it. macOS has no `WNOWAIT`:
    there it counts until the thread's agent is closed, so what it left is refused until then,
    and a child it left behind is not killed (delta `2026-10-hosted-agent-peer`);
  - its stderr is `/dev/null`, as an MCP server's is discarded — a pipe would keep the exit
    from being seen while a child of the agent still held it: it holds the `env_refs`' credentials, and a
    provider's error often prints the key it refused (Art. 7). No log line and no
    `agent_unavailable.message` carries it. An error the agent answers a request with is
    reported by its JSON-RPC code alone, for the same reason.
- **Lifetime.** The process runs until it fails, its thread's launch directory changes (a
  worktree made or left — the next send relaunches in the new one) or the daemon stops; F2a
  does not stop an idle agent.
- **Refusals.** `thread.create` checks the entry, the manifest, the `config` keys and the
  repository configuration in `cwd` and above it, up to the nearest `.git` git would take for a
  repository (a gitdir — `HEAD`, and `objects` and `refs` there or under its `commondir`, as a
  linked worktree's — a symlink to one, or a `gitdir:` file naming one),
  before writing anything. Every launch checks them again in the launch directory: the worktree
  comes from the same repository, and the agent itself could have written `opencode.json` since
  the last one. Found in a worktree `thread.create` has just made, the thread and its worktree are
  kept and the answer carries `agent_unavailable.reason = project_config`; found at a later
  launch, the turn ends `agent_error` and the reason is logged (PRD F2 0.6, REQ-ACP-009).
- **Handshake.** `initialize` advertises `fs.readTextFile`, `fs.writeTextFile` and `terminal`, then
  `session/new` opens a session in the launch directory with no MCP server. A relaunch opens a new
  session; `session/load` is not used in F2a. Its deadline is `[acp] silence_timeout`, so a
  `thread.create` with `agent` can wait that long for an agent that starts but does not answer.
- **A turn.** The persisted user message is the prompt, rendered as Umbral's own turn renders it:
  an attachment is read by Umbral and its text goes to the agent, whose own model call Umbral
  neither sees nor redacts (the thread is `egress_visibility = unobserved`). Message chunks are appended to the turn's
  assistant message, made at the first chunk or tool call, and published as `thread.delta`;
  thought chunks are published, not kept; each tool call and update is written to `tool_calls`
  with `via = acp`, `tool = acp:<kind>` — a kind outside API §4's nine, `switch_mode` included,
  is `other` — the kind's risk and `decision = unmediated`, then
  published. Every write precedes its notification (DD-007), and a failed write ends the turn
  `storage_error` with the process killed.
- **What the agent asks of Umbral** (delta `2026-10-acp-mediation`). Permissions, `fs/*` and
  `terminal/create` go to the sink of the turn running when they arrive — the agent runtime's,
  which holds the thread's mode, rules, write root and approval queue; one arriving between turns
  is refused.
  - *Permissions* are decided per target: an `edit`, `delete` or `move` on each location,
    resolved like `write_file`'s; an `execute` as `run_command` on `raw_input.command` in its
    `cwd` or `workdir`; a `fetch` on `raw_input.url`; a call naming nothing, or of any other kind,
    asks. The strictest verdict wins, under the tool `acp:<kind>`, so a remembered approval
    matches the same kind and target. Umbral answers `allow_once` or `reject_once`, never
    `allow_always`, and the reported call's row takes the `decision` (`allow`, `deny`, `ask` with
    its approval) — a target Umbral cannot resolve is `deny`; a call never asked about stays
    `unmediated`. Umbral's own calls record their
    `decision` too.
  - *Files* need an absolute path. A read is `ReadOnly` and asks outside the write root in every
    mode; a write is `WriteFS`, its approval showing `write_file`'s diff, and is not asked again
    when an allowed permission of the same turn listed its path and that path was either the one
    the permission's approval showed or allowed by its own decision; another listed path is
    decided again (delta `2026-12-acp-permission-coverage`). Both are performed by Umbral on
    the decided target, reached from the write root the turn decided against when it is inside
    it, with `read_file`'s and `write_file`'s guards (16 MiB, non-blocking open,
    atomic rename), a read returning at most 4 MiB; each is a row of its own,
    `acp:fs/read_text_file` or `acp:fs/write_text_file`.
  - *Terminals.* `terminal/create` is `Exec` on its line — command and args quoted for a POSIX
    shell, `env` as an `env NAME=value` prefix — in its `cwd`, and asks for a cwd outside the write
    root even when a rule allows the line. A control character in the command, an argument or
    `env` is refused before anything is decided: the shell's line editor would act on it. The
    policy also decides the same words with whitespace, separators, quotes and backslashes inside
    each made `_` — a second view of the line, kept from before the normaliser parsed quotes — and the strictest verdict stands; a
    terminal naming a program that runs a script it is given (a shell, busybox, PowerShell, `ssh`,
    `eval`, `watch`, `su`, `script`, `flock`) or `env` with an option outside a safe few always
    asks — a floor, like the destructive list, not a sandbox. At most `[acp] max_terminals` live per thread, counted
    before anything is asked. Allowed, it is `sessions.StartTerminal`: a new session owned by the
    thread, with shell integration, no pane and bash (else zsh; never fish, whose quoting differs,
    and refused without either), whose one command is typed as the agent and recorded as a block with `origin = agent` and `via = acp`; it is never taken
    for the thread's PTY. `terminal/output` serves the stream stripped to plain text, its last
    MiB at most and `outputByteLimit`'s tail, with the exit code once the block closed;
    `kill` stops the command's process group and keeps the shell; `release`, the agent's exit or
    its close end the session. Its row is `acp:terminal/create`.
- **Ending.** A line on the agent's stdout that is not a JSON-RPC 2.0 object (or is over 16 MiB)
  ends the connection at once: the SDK alone would log it and read on. The process exiting, that,
  or `[acp] silence_timeout` without a message end the turn `agent_error`, kill the process and
  leave the next send to relaunch it (REQ-ACP-006). The silence clock restarts while a request of
  the agent's is unanswered or an approval of the thread is pending. A cancelled turn first kills
  the commands of the agent's terminals, as a cancelled `run_command`'s, keeping their sessions
  for the agent to read and release — a terminal still starting then is killed as it is
  registered, until the next turn — then sends `session/cancel`; the process is killed if the
  turn has not ended 5 s later (REQ-ACP-008, delta `2026-10-acp-cancel-traces`). The daemon stops
  the runtime before the host, so a shutdown ends a hosted turn `cancelled`.
- **Traces.** A hosted turn has the turn span of Umbral's own (§7.1). Each tool call the agent
  reports is a child span `tool.acp:<kind>`, opened by its first update or permission and ended by
  the first status that is not `pending` or `in_progress`, or by the turn's end; each mediated
  request is a child span `tool.acp:<method>`, opened as it arrives and ended with its outcome,
  or as an error when it is refused before its row is written (REQ-ACP-007).
- **Disclosure.** `umb thread create --agent` (§9.4) and the agent panel (§5.3e) say that Umbral
  does not record a hosted agent's own network traffic or file reads, from the thread's
  `egress_visibility`, and that the agent can read the repository's main copy and every other
  thread's worktree (REQ-ACP-007, PRD F2 0.9, T-HRD-12): the CLI on stderr at creation, the panel in the thread's row
  and in a line under the list while the thread is selected. The desktop's thread view says the
  same of a thread whose `egress_visibility` is `unobserved`, though it creates no hosted thread.

- **The sandbox** (REQ-SBX-001 … 005, delta `2026-11-sandbox-linux`, proposed; measured in
  `docs/spikes/2026-11-landlock.md`). On Linux with Landlock every hosted agent is launched as
  `umbrald --sandbox-exec <profile> -- <command>`: the daemon's own binary restricts itself and
  then becomes the agent, so no code of the agent's runs unconfined, and a profile that cannot
  be applied runs nothing.
  - *Write:* the thread's directory; the agent's isolation root, which now also holds its
    `TMPDIR`; the device files `/dev/null`, `/dev/zero`, `/dev/full` and `/dev/tty`, not the
    pseudo-terminals; and `[sandbox] write`. Nothing of the repository's `.git`, a worktree's
    own record there included: the daemon's git reads the record, the objects and the refs
    when it lands the thread's work, so an agent that wrote them could change what lands
    after the review or what that git runs. A confined agent therefore cannot commit; what
    lands is its worktree's files, which Umbral snapshots itself.
  - *Read:* everything the user can read except Umbral's data directory and its runtime
    directory, which hold the database, the trust store, the token, the other threads'
    worktrees and the other agents' homes. Landlock has no deny rule, so the list is generated
    at each launch: every entry beside each denied directory and beside each of its ancestors.
    A file created later directly in such an ancestor is not readable by the agent, and the
    ancestors are not listable by it.
  - *Nothing the agent can write is believed.* No launch reads the worktree's `.git` file;
    every path is resolved first and no rule is placed through a symbolic link. For an agent
    that is not confined, the worktree engine names the common directory itself
    (`GIT_COMMON_DIR`) on every call through a worktree's record, reads only the record named
    after the worktree and reads no replacement object (`GIT_NO_REPLACE_OBJECTS`). A thread whose directory holds the data or runtime directory, or
    lies inside one without being its own worktree, is not launched, and neither is one that
    could write the daemon's executable, nor one whose directory or a `[sandbox] write` entry
    holds or lies inside a `.git` found walking up from it — a directory, a file naming one or
    a link, never followed or read, the daemon's own worktree's `.git` file aside while it is
    a plain file. That is a hosted thread made without a worktree in a repository's root,
    whose rule would cover `.git/hooks` and `.git/config` since a rule has no exception
    beneath it, or in a submodule's checkout, whose `.git` file it could point at a git
    directory of its own (T-HRD-30). Each write entry but the daemon's own worktree — git
    checks out no `.git` — and the isolation root is also read down before launch, links not
    followed: a `.git` of any kind and any case, or a directory git reads as a git directory
    (a `HEAD` with `objects` and `refs`, or with `commondir`, links counted), below it refuses
    it, as does a tree past 100 000 entries (GOROOT's 13 500 take 85 ms, so about 0.6 s
    extrapolated) or one that cannot be read, since what is not checked is not confined. The
    scan sees what exists at launch: a repository put beneath a write entry while the agent
    runs is writable until its relaunch (delta `2026-11-security-audit` C3b). No git runs, and
    the full-auto shell's confiner reads the same entries:
    `agent_unavailable` says it cannot be confined.
  - *Local sockets:* Landlock does not mediate a connection to a Unix-domain socket, and
    through the user's D-Bus a process confined by it alone ran a command outside the sandbox.
    A seccomp filter refuses `socket(AF_UNIX)` and `io_uring_setup`; on Landlock 6 and later
    signals and abstract sockets are scoped to the sandbox too.
  - *Network:* not confined (delta `2026-11-open-questions`, S1); T-HRD-20 is the relay.
  - *Floor:* `enforcing` needs Landlock 3 (kernel 6.2), which mediates truncate, on amd64 or
    arm64; below it the sandbox is `unavailable`.
  - *Degraded:* without Landlock, on another system, or with `[sandbox] mode = "off"`, the
    agent runs unconfined and it is said: `system.status`'s `sandbox`, a hosted `Thread`'s
    `sandbox`, `umb status`, and the disclosure above, which then adds that the agent runs
    unconfined. Confined, the disclosure names what the sandbox keeps from the agent and what
    it leaves open instead of the sibling worktrees.
  - *A `full-auto` thread's shell* (delta `2026-11-full-auto-sandbox`, T-HRD-17, REQ-SBX-006)
    is launched under the same profile while the sandbox enforces: it writes the worktree and
    `shells/<thread>` in the runtime directory, where its `TMPDIR` and `TMPPREFIX` point. The
    profile's `read` entries — only a shell's own `shellinteg-*` start-up directory is
    accepted — are read inside a denied directory and never written. Whether a thread's shell
    is confined is part of what it was started for, like its directory: the first command
    after the thread enters or leaves `full-auto` gets a new shell, and one that cannot be
    confined is not started. `sessions` asks through a port of its own, `ShellConfiner`,
    and confines when the calling turn's own mode says `full-auto` — read once at the turn's
    start and carried with the call (`sessdomain.WithFullAuto`, from the tool's `Env`) — or
    when `cmd/umbrald` reads it from the thread's record and `TurnPlace`; never from where
    the shell starts, which a confined command can turn into a link out of the worktree. A
    turn's mark on a record that no longer says `full-auto` fails the command. The shell's
    own directory must be the one the daemon just made, not a link; its environment is the
    daemon's.
  - *A hosted thread's terminals under `full-auto`* (delta `2026-11-hosted-terminal-sandbox`,
    T-HRD-21, REQ-SBX-007) go through the same port and profile. The agent runtime marks the
    `terminal/create` it lets through with its turn's mode (`agents/ports.WithFullAuto`),
    `cmd/umbrald` turns that into `sessdomain.WithFullAuto`, and `StartTerminal` asks as
    `threadSession` does. A hosted agent holds several terminals at once, so each gets
    `shells/<thread>/term-<random>` and the thread's directory is not emptied at a launch;
    `Confine` hands back a cleanup that removes a terminal's directory when its session
    ends.
  - *A profile's network* (delta `2026-11-model-relay`, T-HRD-20 piece a, REQ-SBX-008). A
    profile may carry `net`: the TCP ports the process may bind and the ports it may connect
    to, which is then all of the network it has. Without `net` the network is open, as it
    was; nothing sets one until T-HRD-20c. `Status.Network` says whether a network can be
    enforced, and a profile that names one where it cannot — or where the sandbox enforces
    nothing at all, and a profile without one runs as it came — is refused with
    `ErrNoNetwork`, never run without it: the caller asks `Status` first. Port 0 is refused,
    being every port.
    - *Linux*: Landlock's port rules, from its fourth version (kernel 6.7). They name no
      host — a port is open on every host — and they are TCP's alone, so the seccomp filter
      then leaves only a TCP socket of either Internet family and a netlink one of the
      routing protocol: a datagram, a raw socket, a stream that is not TCP (MPTCP, SCTP), any
      other netlink protocol and every other family fail with `EACCES` when made.
      A fast-open send is refused by the kernel.
    - *Listening, on Linux* (piece a2). Landlock has no right for `listen` and names no
      address: a socket that listens without a bind gets a port of the kernel's choosing,
      and a bind on every interface passes the port rule. Neither it nor a seccomp filter
      can read what a socket is bound to. A profile with no port to bind is refused
      `listen` by the filter. One that may bind is run under a supervisor: the helper
      starts itself again as a second stage, which confines itself, installs the filter
      with a notification on `listen`, sends that descriptor up a socket pair and becomes
      the command; the first stage stays as its parent. For each `listen` it takes its own
      duplicate of the caller's socket (`pidfd_getfd`), reads its address, and — for a
      loopback address of either family on a port of the profile — performs the `listen`
      itself on that duplicate; anything else is `EACCES`. It never lets the caller's own
      call go on, where another thread could have changed what the number names. The
      helper exits as the command did — 128 plus the signal for one a signal killed —
      forwards the termination signals it is sent, and the command is killed when the
      helper dies; what the command started is ended by the session's reaper, as before.
      The helper ends with its command. A process left behind then gets `ENOSYS` from
      `listen`, and cannot answer its own: the filter refuses `seccomp` asked for a
      notification descriptor, which the kernel would otherwise consult before the
      profile's (spec-guardian's review did so, and listened on every interface). The
      supervisor answers its descendants only — a process reparented away is `EACCES`, as
      is one whose descriptors it cannot take: a process that is not dumpable, and every
      process where Yama's ptrace scope is 2 or 3. The supervisor is not confined: it
      holds no input of the command's but a descriptor number.
      - *macOS*: `(deny network*)`, then the loopback's ports by `tcp` filters, so a datagram
      to an allowed port is refused too; and the Mach services that reach the network for
      their caller — name resolution, the network's configuration, certificate checks — are
      left out, so nothing is resolved and no certificate is checked under such a profile.
      It cannot enforce the rule on listening, and a profile that binds is still rendered:
      a limit the Tech Lead accepted on 2026-11-21 (REQ-SBX-008's macOS exception), which
      `TestMacOSLeavesAConfinedListenerOpenToTheOutside_REQ_SBX_008` measures so that it
      reddens the day macOS closes it. Measured on the runner on 2026-11-21: a
      `local` filter's host is not checked, so a listen on `0.0.0.0` on an allowed port
      passed, and a connection to the machine's outward address reached it. A rule that
      also required a loopback peer refused the listen itself. Allowing the port, refusing
      every peer and letting the loopback's back in listened and still let the outside
      connection through: inbound is checked at `listen`, which has no peer.
    - *The model relay* (piece b, REQ-SBX-009). `internal/acp/adapters/relay` serves one
      thread's relay on `127.0.0.1`, on the port it is given, and forwards to the one
      endpoint of `models.toml` its agent uses: a provider with no base URL, one loaded in
      process, has none. Each relay has a token of its own, 32 random bytes, which the agent
      sends as its bearer token and which is compared in constant time; a request without it
      reaches neither the key, the log nor the endpoint, and its connection is closed. Only a
      `GET` or `POST` is forwarded, and none that asks for an upgrade: a websocket would be a
      tunnel the relay neither counts nor ends on `Close`. The path must be the endpoint's or
      below it, written plainly — letters, digits and `-._~/`, no escape, no empty or dot
      segment — since a server that reads `;`, `\\` or a second decoding as a separator could
      leave the endpoint's path; the body is at most 32 MiB, sent with its length and no
      trailer, so what crosses is what was recorded. A relay serves 32 connections and
      forwards 8 requests at once (429 past that); a request is read within 2 minutes and an
      idle connection closed after 30 s, while the answer has no limit. The relay then reads the provider's key through `acp/ports.Keys` —
      `cmd/umbrald` answers from the credentials `models.toml` resolved, at each request, so
      a reload is followed, and a credential that is down forwards nothing — records a
      request to an endpoint that is not loopback through `acp/ports.EgressLog`, the
      gateway's `egress_log`, with the thread, the provider, the host, and the size and
      SHA-256 of the request as it is forwarded but for the key — `METHOD path?query`, the
      headers that cross in a fixed order, a blank line, the body — so no byte the agent
      sends out escapes the count; it forwards only once that row is written. Of the agent's
      headers only `Content-Type`, `Accept`, `User-Agent`, `OpenAI-Beta`, `HTTP-Referer` and
      `X-Title` cross; the key is sent as `Authorization: Bearer`, as every provider type the gateway
      has takes it; nothing is added that names the agent. The answer is streamed back as
      it arrives.
    - *The wiring* (piece c, REQ-ACP-007, REQ-ACP-009). An `[[acp.agents]]` entry with
      `relay = "<provider>"` is checked at `thread.create`: its manifest must have a port flag
      and a way to point the agent at a relay, the provider must have a base URL, and the
      endpoint the entry's `config` gives the provider must be that URL or below it
      (`data.reason = relay` otherwise). At each launch the host takes two free loopback
      ports through `acp/ports.Relays`, which `cmd/umbrald` serves with the relay above: one
      for the relay, one passed with the port flag (`--port`). The generated OpenCode
      configuration has the provider's `options.baseURL` moved to the relay, its path kept,
      and `options.apiKey` set to the relay's token; no `env_refs` are resolved, and an entry
      that names both is refused at start. Where `Confiner.ConfinesNetwork` — the sandbox
      enforces and has the network rules — the agent's `Confinement.Net` is a connection to
      both ports and a bind on its own, rendered into `Profile.Net`; elsewhere the agent still
      goes through the relay, with its network open. The host then records the thread's
      `network_profile` (`confined` or `open`, migration 0011), which `egress_visibility`
      reads as `confined` on the wire, and `thread.create` answers with it. The relay is
      closed when the agent's process exits or is killed, a failed launch included. A
      terminal such a thread opens unasked in `full-auto` is confined (REQ-SBX-007) with an
      empty `Net`: no network at all. Recovery sets every `network_profile` back to `open`.
      Both loopback ports are released before use; a process that takes the agent's port
      first makes that launch fail, and one that takes the relay's makes the relay's start
      fail, so the token never reaches another listener.
  - *macOS* (delta `2026-11-sandbox-macos`, T-HRD-16): the same profile rendered for
    `/usr/bin/sandbox-exec`, with no helper. Writes are refused and then allowed under the
    write entries and on the device files; reads, `stat` included, are refused under the
    denied directories and allowed again under the thread's own two, whose ancestors answer
    `stat` only. A connection to another process's Unix-domain socket is refused, the
    resolver's excepted, and so are a Launch Services open, an Apple event and a launchd job.
    Every Mach lookup is refused but thirteen (logging, directory, DNS, trust), and a signal
    reaches only a process in the same sandbox. `enforcing` is probed by running the tool once.
  - *`[sandbox]`* (§5.1): `mode`, `enforce` or `off`; `write`, clean absolute paths. An entry
    that reaches the data directory, the runtime directory or the cache the daemon loads libffi
    from (T-HRD-18) stops the daemon at start.

### 5.3g Full terminal use (T-F2-20)

`terminal_interact` (REQ-FTU-001) drives the thread's PTY key by key: the paneless session
`run_command` already uses, never a user's pane. Delta `2026-10-terminal-interact`:

- **One tool, three actions.** `send_keys` takes 1 to 64 keys, each a printable text or a named
  key (`enter`, `tab`, `backspace`, `escape`, `space`, the arrows, `home`, `end`, `page_up`,
  `page_down`, `insert`, `delete`, `f1` … `f12`, a letter or digit with `ctrl` or `alt`), at
  most 4096 bytes of text a call. A named key is encoded by the session's emulator with
  libghostty's key encoder set from the terminal's modes, so `up` reaches `vim` as `ESC O A`;
  raw bytes and escape sequences are refused. `read_screen` returns the screen's plain text (its
  last 64 KiB), the cursor, the size and whether the shell is at its prompt. `wait_for` waits for
  one or more of a regex on the screen, `idle_ms` (100 to 10 000) without output, or `exit`
  (the shell back at its prompt, or the session gone), ending at the first that holds, within
  `timeout_ms` (default 10 s, at most 120 s), and returns `matched`, `idle`, `exited` or
  `timeout` with the screen.
- **The calls a local model writes** (delta `2026-10-usf2-002-live`). A key may be a string:
  text, each line end in it (`\n`, `\r`, `\r\n`) an `enter`, a key named between angle brackets
  (`<Esc>`, `<CR>`, `<C-c>`, `<ctrl+c>`, case aside) that key and a bracketed word naming none
  text; a string of one control character alone is the key that encodes it (ESC `escape`, LF
  and CR `enter`, TAB `tab`, DEL and BS `backspace`, the rest of `0x01`–`0x1a` ctrl and a
  letter). A string is decided as the
  keys it stands for and adds no capability; a control character inside text, an escape
  sequence and NUL are refused. A zero value (`exit: false`, `idle_ms: 0`, `regex: ""`,
  `timeout_ms: 0`, `keys: []`) is absent. A `send_keys` that also carries a condition sends,
  then waits as `wait_for` would and answers with the send, the wait's reason and the screen;
  the call is decided on its keys alone, a take-over between the two answers `taken_over`, any other failure of the wait is the send's
  result with the wait's error, never a bare error that would have the keys sent again, and
  that wait's regex is matched against the plain text the terminal wrote after the keys — the
  thread's own terminal keeps its last 256 KiB of output by `seq`, a user's pane none — never
  the screen, where the previous prompt would match at once — after the echoed line when the
  keys end with `enter`. A regex that matches the empty string is a wait for 500 ms of quiet.
  A `read_screen` with a condition is a `wait_for`, and stays a read. A screen in a result opens
  with who has the keyboard (`[the shell is at its prompt; cursor at …]` or `[a program is in
  the foreground, not the shell: …]`), then its text.
- **Risk.** The tool is `Exec` and listed so; a tool whose `Spec.ReadOnlyCalls` is set may lower
  one call's action to `ReadOnly`, which `read_screen` and `wait_for` do. The registry lets a
  call lower its risk this way and never otherwise change it. A read uses the thread's PTY only
  when it has one in the turn's cwd — never starting or replacing a shell — and answers
  `no_terminal` otherwise.
- **What is decided.** At the shell's prompt (integration `osc133`, no block open, no agent
  command in flight) only text, `backspace` and a final `enter` or `ctrl+c` are accepted: the
  sessions module keeps the line typed since the last `enter` or `ctrl+c`, and an `enter` is
  decided on that whole line exactly as `run_command`'s, the shell parser and the destructive
  floor included (REQ-FTU-003); the line becomes a block with origin `agent`. Keys at the prompt
  that do not submit are decided as the keys rendered as text. With a program in the foreground
  the target is the program's input since its last line end, kept across calls, with
  the keys rendered as text (`SELECT 1;<enter>`, `<ctrl+c>`, a literal `<` doubled), marked
  `ProgramInput`. Each line is matched against the destructive patterns as written, whitespace
  collapsed, and is also read by the shell parser, since a program that leaves its input unread
  hands it to the shell when it ends: a pattern the parser finds asks, and a line with shell
  expansion syntax (`$name`, `${`, `$(`, a backquote) is decided by the parser alone, dynamic
  words included; a script read from stdin asks, and so does a line the shell would read on into
  the next one, while one it rejects outright (SQL's parentheses) does not. A `space` key is a
  space, `ctrl+m` and `ctrl+j` end a line, `ctrl+h` is a backspace, a `ctrl+c` or `ctrl+d` between
  text and more text on a line asks, a rule matching the line cut there or run on (neither
  ends the line kept across calls), the
  lines are matched joined as well, as a shell reading them would, and any other key
  but `ctrl+c` and `ctrl+d` asks as `unmodelled_key` on the destructive floor, since history,
  completion or a cursor move can run a line the target does not show. `DROP TABLE x;` and
  `x=rm; $x -rf ~` ask, `SELECT *` and `SELECT $1` do not.
  Full-auto never runs program input unasked, and an allow rule covers a program's line only
  when it covers every command a shell would read in it. Text typed to a program and never
  entered is dropped from the shell's next line by the agent's next write there. A line built
  otherwise and typed ahead to a program that does not read it is a residual.
- **The decision holds for the terminal it saw.** The tool recomputes its target and program
  flag from the terminal's state at run time and refuses a pair that differs from the grant's,
  which is all the verdict reads; the sessions module checks that state (prompt or not, the line
  so far, taken over or not) again under the session's input lock before writing, and writes
  nothing when it changed.
- **Sharing the PTY with `run_command`.** `run_command` is refused while a program
  `terminal_interact` started is in the foreground or text it typed is on the prompt's line. An
  interrupt typed at the prompt is the call's last key; the next call writes an empty line first,
  the same remedy as §5.3b's late interrupt, and waits up to 500 ms for its prompt so that prompt
  does not withdraw the claim of the line after it.
- **A call at the prompt waits for the shell's answer to settle.** Keys that enter nothing wait
  for the shell's output after the write to pause for 50 ms, at most 500 ms (a shell that writes
  nothing costs all of it): text the line editor has not read is still in the tty's input queue,
  where a `ctrl+c` that follows flushes part of it. The wait runs after the input lock is
  released, so a take-over is never held behind it.
- **Take-over (REQ-FTU-002).** `thread.take_over` moves the PTY's input to the human under the
  same lock every write takes and announces `session.input_owner`; while the user holds it every
  `terminal_interact` call returns the result `taken_over` and writes nothing, `run_command` is
  refused, and the PTY is never replaced by a turn in another cwd; a call decided while it was
  held writes nothing even if it runs after the hand-back. `thread.hand_back` gives it back and
  types nothing; the agent's next write at the prompt starts with `ctrl+e ctrl+u`, so what the
  user left on the line — now, or typed ahead while a program ran — is dropped (a line editor
  that rebinds those keys or sits in vi command mode, and a continuation line, are residuals). A hand-back of a terminal not held does nothing, and
  the connection that took one over hands it back when it closes. The TUI's chord
  is `ctrl+]` in the agent panel: the selected thread's terminal replaces the panel, every key
  but `ctrl+]` and `ctrl+q` goes to it, and `ctrl+]` again hands it back. The daemon never looks
  for the chord in `session.input`.
- **A cancelled turn** ends its call; a program the agent started stays in the foreground.

### 5.3h The desktop client (T-F2-30, T-FYN-01…08, ADR-0003)

The desktop client is two halves (`delta 2026-10-desktop-client`, migrated from Wails v3 to pure-Go
Fyne v2 in `delta 2026-12-desktop-fyne` / `ADR-0003`). `internal/desktop` is its core: a bridge
over a `desktop` connection that the UI calls and that emits daemon/frame/reconnect events, tested
by the daemon's suite against a real daemon. `cmd/umbral-desktop` is a Go module of its own on
`fyne.io/fyne/v2` (`v2.8.3`), built in `packaging/desktop/Dockerfile` (Debian 12 `glibc 2.36` with
OpenGL/X11/Wayland headers and **zero GTK 4 or WebKitGTK 6.0 dependency**, `task desktop`) and in
CI's `desktop`, `windows`, and macOS jobs, never by root `go build ./...`. Its UI lives in pure Go
under `cmd/umbral-desktop/fyneapp` (decoupled from GLFW/OpenGL and `libghostty-vt` via
`BridgeClient` and `internal/desktop/ports.Frame`), enabling fast headless `fyne.io/fyne/v2/test`
UI tests under `go test -race ./...`. `go-arch-lint` excludes the module, and
`scripts/desktop_imports.sh` (in `task arch`, with a selftest) is its boundary rule: of Umbral's
packages it imports `internal/client`, `internal/desktop`, `internal/desktop/ports`, and
`internal/desktop/adapters/vtframe` only.

- **Calls.** `fyneapp` calls `Bridge.Call` with one of `desktop.Methods` — the methods its views of
  REQ-DSK-001 use — `Attach`, `Detach`, `Input` and `Resize` for terminals, `Threads` for the
  threads view, and `McpTools`/`TrustMcp` for MCP trust. A method outside the allowlist is refused
  unsent; configuration, keys, rules, skills, adding and removing MCP servers, and limits stay with
  `umb`. The list holds `mcp.server.list`, and never `mcp.server.tools` or `mcp.server.trust`.
- **Events & main-thread marshaling (REQ-DSK-004).** `fyneapp.Dispatcher` receives `desktop.Bridge`
  events (`daemon`, `frame`, `reconnecting`, `reconnected`, `disconnected`) from background
  goroutines and marshals every UI update onto Fyne's main thread via `fyne.Do`.
- **Following the daemon (REQ-HND-001, delta `2026-10-client-reconnect`).** When the daemon
  closes the stream, as on a live handoff, the bridge emits `reconnecting` and dials again
  through `client.Redial`, for up to 30 s and without autostart. On the new connection it
  attaches every terminal again at its size, then emits `reconnected` with `lost`, the
  sessions it could not attach. `WorkspaceView` updates the status bar and re-attaches from a fresh
  `session.snapshot`. The TUI's adapter does the same: its model subscribes every pane again, reads
  the thread list with its `seq` floor reset, and focuses its thread again on the new connection.
- **Native VT terminal widget (REQ-DSK-004).** The client runs `libghostty-vt` via `vtframe.New`,
  as the TUI does, and delivers `ports.Frame` (visible rows of styled runs, 256/truecolor fg/bg,
  bold/italic/underline/strikethrough, and cursor) directly into `fyneapp.Terminal`, a custom Fyne
  `widget.BaseWidget` with zero WebView. `Terminal` coalesces repaints on `fyne.Do`, computes
  `(cols, rows)` from monospace font metrics to debounce `Bridge.Resize`, and encodes keyboard
  input (`TypedRune`, `TypedKey`, Ctrl/Alt chords, copy/paste, and `ctrl+]` take-over) into VT
  bytes via `Bridge.Input`. Attaching resizes, subscribes and replays the snapshot into an empty
  screen; output at or below its `seq` is dropped, and `session.unsubscribed` re-attaches.
- **The tree & theme.** `WorkspaceView` reads `session.snapshot` on every tree notification and
  renders the sidebar (with workspace `attention_state` rollups) and the focused tab's recursive
  `container.Split` layout; it keeps no cache. `UmbralTheme` defaults to Umbral's dark palette
  (matching `umbral-tui`) with an optional light variant, and embeds the verified 256 px kit icon
  (`REQ-PKG-006`).
- **Threads (REQ-ORC-003).** `Bridge.Threads` lists the threads whose `workspace_id` is the
  focused workspace, from one `session.snapshot` and the pending approvals, each with its
  attention state, `queued`, worktree and pending count; `ThreadsView` refreshes on
  `thread.attention_changed` and `thread.turn_finished`, focuses the thread it shows, unfocuses it
  when it leaves, and displays sandbox/egress confinement notices (`REQ-SBX-003`/`006`).
- **Review and files (REQ-DSK-002, REQ-DSK-003; delta `2026-10-hunks-file-tree`, T-HRD-41).**
  The UI never applies a diff itself. `HunkPicker` renders each hunk with a checkbox (all checked)
  in both `WorktreesView` and `ApprovalsView`. When `worktree.diff` or `worktree.reject_hunks`
  returns `warnings` (files under `core.hooksPath` or named by `core.fsmonitor`), `WorktreesView`
  draws a prominent warning banner above the diff, marks each offending file header, and repeats
  every warned path in the Merge confirmation dialog; rejecting the offending hunks clears the
  warning on the refreshed diff. "Reject unchecked" sends `worktree.reject_hunks` with the diff's
  revision and renders the updated diff; an approval approved once with some unchecked sends the
  checked ids in `approval.respond`'s `hunks`, and approve-for-thread requires every hunk checked.
  `FilesView` renders a `widget.Tree` over `worktree.files` with changed-file markers (`[M]`, `[A]`,
  `[D]`), opens files through `worktree.read_file` (read-only unless `editable`), and "Save" sends
  `worktree.write_file` with the optimistic-lock `expected_sha256` while preserving local edits on
  `CONFLICT`.
- **MCP servers (REQ-SEC-006; T-HRD-40, T-FYN-06).** `MCPView` lists every server with its state
  and held tools, and exposes a tab badge counting held servers from start. While a server's tools
  are open, only an `mcp.server_state` naming that server redraws the tab; neighbor server events
  leave the open listing intact. `Bridge.McpTools` reads `mcp.server.tools` and records the digest
  it hands the view. Every string is sanitized (`SanitizeLine`/`SanitizeMultiline`, control and
  bidi format runes removed). `MCPView.ShowTools` clears prior tools and digest before fetching,
  draws each tool's name, description, and schema wrapped, and places "Trust these tools" strictly
  after the last tool. `MCPView.Trust` consumes the single-use digest before calling
  `Bridge.TrustMcp` and refuses locally with `ErrNotShown` if no digest is displayed. A `CONFLICT`
  (`ErrMcpToolsChanged`) or error trusts nothing and clears the listing until a fresh "Show tools".
- **Headless tests & live smoke (REQ-DSK-004).** `cmd/umbral-desktop/fyneapp` verifies theme,
  icon checksum (`REQ-PKG-006`), `fyne.Do` dispatcher, VT terminal rendering/encoding, workspace
  splits/reconnect, blocks sanitization, threads/approvals per-hunk selection, worktree landing
  warnings, file tree save-lock conflicts, MCP digest-pinned trust, and the smoke driver via
  headless `fyne.io/fyne/v2/test` under `-race`. In addition, `scripts/desktop_smoke.sh` verifies
  zero WebKitGTK/GTK linkage (`ldd`), runs `bin/umbral-desktop` under `xvfb` with Mesa `llvmpipe`
  software OpenGL against a real `umbrald`, confirms X11 `WM_CLASS = io.github.ecrespo.Umbral`,
  types `echo smoke-$((<marker>+1))` into the first pane and verifies the shell's computed output
  is drawn, and trusts held `scripts/fake_mcp_server.py` from the MCP tab (`umb mcp list` agrees).
  A `notification.posted` received as foreground client is shown in the top `StatusBar`.

### 5.3i Windows (T-F2-50)

Windows 11 x86_64 runs the daemon, `umb`, the TUI and the desktop (REQ-WIN-001…003, delta
`2026-10-windows-port`). Every call only Unix has sits in a `_unix.go` file with a `_windows.go`
twin, and `task vet:windows` keeps the packages that do not link libghostty compiling for Windows.

- **Paths.** Runtime `%LOCALAPPDATA%\Umbral\run`, data `%LOCALAPPDATA%\Umbral\data`, config
  `%APPDATA%\Umbral`; a set `XDG_*` variable still wins. The private check reads the owner, the current user,
  and an access list allowing only that user, SYSTEM and the Administrators, refusing an allow
  entry of a kind it does not read; the token gets a protected list for the user alone.
  The instance lock is `LockFileEx`.
- **Transport.** The named pipe of API §2 through `Microsoft/go-winio`, with 64 KiB buffers. A
  connection's close flushes for up to a second on its own goroutine, since closing a pipe's
  server end discards what the client has not read.
- **PTY.** ConPTY through `aymanbagabas/go-pty`. Each shell runs in a Job Object with
  `KILL_ON_JOB_CLOSE`: a hang-up closes the pseudo console, a kill closes the job, an interrupt
  types Ctrl-C and its second half terminates the shell's descendants. The daemon clears its
  inherited "ignore Ctrl-C" flag once. A shell must have an extension `PATHEXT` runs.
- **Shell.** `$SHELL`, then `pwsh`, then `%ComSpec%`. PowerShell 7 dot-sources
  `shell/pwsh/umbral.ps1`, which emits OSC 133 `A`/`B`/OSC 7 from its prompt, `633;E` and `C`
  from `PSConsoleHostReadLine`, and `D` with the exit code (REQ-WIN-002). `cmd.exe` and Windows
  PowerShell 5.1 run with `integration: none`.
- **Peer check.** API §2: Toolhelp ancestors, dropping a parent created after its child, and Job
  Object membership through `IsProcessInJob`, failing closed. A hosted ACP agent starts
  suspended, joins its job and is resumed; the job is closed when its turn is killed and when it
  exits. Detection reads a process's executable only.
- **Policy.** The destructive floor reads POSIX lines only, so every non-empty command line asks
  on Windows (`windows_shell`), and so does a line of a program's input, which the shell may
  read next; path rules compare without case and with `/` read as `\`.
- **Secrets.** The Windows Credential Manager through `go-keyring`.
- **Not on Windows yet.** `umbrald --takeover` exits `EX_UNAVAILABLE` (69) with "live handoff is
  not supported on Windows", and the `remote` module is not wired, so every `remote.*` method
  answers `NOT_IMPLEMENTED`.
- **CI.** A `windows-latest` job runs the packages that support Windows with the race detector,
  builds libghostty-vt with Zig and links it as `ghostty-vt.dll` (`-tags dynamic`; the static
  archive needs Zig's compiler-rt and `ntdll`), runs the emulator tests, builds every
  binary and `umbral-desktop.exe`, and checks the executable's icon group (REQ-PKG-005).

### 5.4 Error Handling

```go
var (
    ErrNotFound            = errors.New("not_found")             // -32002
    ErrConflict            = errors.New("conflict")              // -32003
    ErrPermissionDenied    = errors.New("permission_denied")     // -32004
    ErrProviderUnavailable = errors.New("provider_unavailable")  // -32005
    ErrBudgetExceeded      = errors.New("budget_exceeded")       // -32006
    ErrInputLocked         = errors.New("input_locked")          // -32008
    ErrConfigInvalid       = errors.New("config_invalid")        // -32009
)
// api translates with errors.Is → JSON-RPC code; every INTERNAL_ERROR includes trace_id.
```

### 5.3j Plugins (T-F2-60)

A plugin is declarative: a bundle with `umbral-plugin.toml` that names what it adds, and nothing
the daemon runs (REQ-PLG-001, delta `2026-10-plugins`). `plugins/adapters/pluginstore` holds it.

- **Reading.** The skill store's bundle reader reads the directory or `.tar.gz` with its limits,
  and its digest is the skill store's. The manifest is TOML with unknown keys refused, then
  `plugins/domain.Check` validates every contribution before anything is shown: names, argv
  words without control characters, each server as `mcp.server.add` would take it, each skill
  directory as a skill bundle (named from its `SKILL.md`, its digest recorded), each detection
  file through the detection parser, each key `ctrl+alt+[a-z0-9]` bound to a command of the
  plugin; each server also through the MCP manager's `Check`, which refuses what `Add` would
  for the request alone — a URL the redactor changes, a secret reference the backend refuses.
- **Installing.** The digest is checked against `expected_sha256`; then the name, keys, servers
  and skills are checked free; the copy is staged and renamed to `plugins/<name>/` inside the
  row's transaction, the row `installing`; then each server is added untrusted — a `stdio` one
  starts at once with its references resolved — and each skill installed from the stored copy,
  through the modules' own services, and the row becomes `installed`. A failure there removes
  what this install added and nothing else, and fails it whole. Data Model §6 step 10 undoes an
  `installing` row a crash left.
- **Removing** takes a declared server only while it is still `untrusted` and a skill only while
  it holds the digest the plugin installed: one the user made trusted or replaced is the user's.
- **What reaches the agent.** Servers are always `untrusted` (REQ-PLG-002), so their results taint
  a turn. Commands are never offered to the model: `plugin.run` splits a pane with the argv as the
  user's command, `plugin.install`, `remove` and `run` are refused to an agent's terminal, and
  `umb_plugin_change` makes an agent's `umb plugin …` ask.
- **Detection and keys.** Detection manifests are read at the daemon's start, after the built-in
  ones and before `agents/*.toml`, each layer overriding the last by name. The TUI lists plugins
  at start and on `plugin.changed`; a bound key types the command, POSIX-quoted, at the focused
  pane's prompt without Enter, and only when the emulator says the cursor is at an OSC 133
  prompt — the TUI's `Screen.AtPrompt`, false on the alternate screen.

### 5.3k Pane graphics (T-F2-61)

A pane's Kitty graphics escapes reach a client only when its hello asked for `graphics`
(REQ-PLG-003, delta `2026-10-pane-graphics`). `api` records the answer per connection; a
subscription of a connection that did not ask runs its batches through
`sessions/domain.GraphicsFilter`, and `session.subscribe` filters the snapshot with a fresh one.
The filter is a byte-level state machine with no payload buffer: it drops `ESC _ G … ESC \` and
writes `[image]` where an image is displayed (`a=T` on its last chunk, `a=p`, not `U=1`); CAN
and SUB cancel an escape as they do in the VT parser, and a plain batch passes without a copy.
A subscription's filter starts outside any escape, so one left open by the snapshot's last chunk
is not recognised (delta decision 5). The
relay's hello to a host carries `graphics` when its client's did. Neither the TUI nor the desktop
asks for it, since neither draws images.

## 6. Security

### 6.1 Attack Surface

| Vector | Mitigation | REQ |
|---|---|---|
| Another local process uses the socket | `0600` socket + per-installation token | SEC-003, SEC-007 |
| Prompt injection from web output or MCP | context taint → ask for Exec/Network | SEC-006 |
| Destructive commands | patterns always ask | SEC-005 |
| Secret exfiltration | redaction + `egress_log` + offline mode | SEC-001, SEC-002, LLM-004 |
| Keys on disk | only `keyring:<path>`; plaintext rejected | SEC-004 |
| Malicious MCP server | `trust = untrusted` by default when added; ask by default; every MCP tool `Network`; its results, reported failures and protocol errors tainted; a stdio process inherits only an allowlist of the environment; a remote server's requests in `egress_log`, secrets refused, redirects to the same host only (delta `2026-10-mcp-client`) | MCP-004, SEC-006, Art. 4 |

### 6.2 Sensitive Data

| Data | Classification | Storage | Access |
|---|---|---|---|
| API keys | secret | OS keyring | `llmgw`, in memory |
| Block output | confidential | local SQLite, unredacted | local user |
| Content sent to models | confidential | redacted; hash in `egress_log` | — |
| Socket token | secret | `0600` file | local clients |

## 7. Observability

### 7.1 Logging

`slog` JSON: `{time, level, msg, trace_id?, span_id?, module, thread_id?, session_id?, duration_ms?}`.
Never prompt contents or output (only sizes and hashes).
- **Which lines have a trace.** `obs.LogHandler` adds `trace_id` and `span_id` to every line
  logged with a turn's context: the runtime's lines about a turn, and the router's when a
  `usage` write fails.
- A line logged outside any turn has neither, because there is no trace for it to name.

### 7.2 Metrics

| Metric | Type | Description |
|---|---|---|
| `umbral_session_output_latency_seconds` | Histogram | PTY read → notification queued (REQ-TERM-006). **Not exported yet**: no REQ asks for it and no task owns it |
| `umbral_llm_first_token_seconds` | Histogram per `provider`/`model` | time to a model call's first event |
| `umbral_llm_tokens_total` | Counter per `direction` (`input`/`output`)/`model` | tokens of each model call |
| `umbral_tool_calls_invalid_total` | Counter per `model` | REQ-OBS-002. Labelled by the model the router reports in the step's usage, else the thread's `model`, else `unknown` |
| `umbral_approvals_total` | Counter per decision/reason | approvals. **Not exported yet**, for the same reason as the latency |
| `umbral_frames_refused_total` | Counter per `direction` (`in`/`out`) | frames over the frame limit (REQ-OBS-005): inbound ones that closed their connection, outbound ones replaced by `RESULT_TOO_LARGE` or `limits.notification_dropped`; `system.status` and `limits.get` carry the same counts under `frames` |
| `umbral_waits_active` | Gauge | REQ-OBS-004: the waits open now, read from the wait engine |
| `umbral_waits_stalled_total` | Counter | REQ-OBS-004: turns marked stalled (REQ-AUT-008), once per stall |
| `umbral_reports_rate_limited_total` | Counter | REQ-OBS-004: reports discarded for their source's rate (REQ-AUT-005), state and metadata together |
| `umbral_rule_updates_rejected_total` | Counter per `reason` | REQ-OBS-004: rule bundles discarded (REQ-SEC-013); counted from T-F1-30 |

**How metrics are exposed.**
- The modules count into `obs.Metrics` through ports of their own; `internal/obs` registers
  the instruments.
- "Exposed" (REQ-OBS-002, REQ-OBS-004) means exported to the `[otel] endpoint` collector every
  30 s, and at shutdown.
- With no endpoint they are not visible anywhere. There is no scrape endpoint and no API
  method for them.

### 7.3 Traces
One root span `agent.turn` per turn, with children `llm.call` and `tool.<name>` (REQ-OBS-001).

- **Who makes them.**
  - The agent runtime and the router trace through ports of their own: `agents/ports.Tracer`
    (`Turn`, `Tool`) and `llmgw/ports.Tracer` (`ModelCall`). Both are required.
  - `cmd/umbrald` adapts them to `internal/obs`, the only package that imports OpenTelemetry.
  - The span lives in the context each method returns. That context is how a turn's model
    calls, tools and log lines join its trace.
- **`agent.turn`.** Every turn starts a new trace.
  - Attributes:
    - `gen_ai.operation.name = invoke_agent`;
    - `gen_ai.conversation.id`, the thread;
    - `umbral.turn.id` and `umbral.turn.stop_reason`;
    - the turn's tokens and cost;
    - `umbral.model`.
  - The stop reasons `provider_error`, `tool_error`, `storage_error` and `context_overflow` are
    errors.
- **`llm.call`.** One for each call the router records in `usage`: a fallback's failed
  attempts count, a candidate the adapter refused to carry does not.
  - It is timed from the call's own start and end.
  - Attributes:
    - `gen_ai.operation.name = chat`;
    - `gen_ai.system`, the provider entry;
    - `gen_ai.request.model`;
    - `gen_ai.usage.input_tokens` and `gen_ai.usage.output_tokens`;
    - `umbral.usage.status`, cost and first-token time.
  - **Never the error's text**, which can echo what was sent.
- **`tool.<name>`.**
  - Attributes:
    - `gen_ai.operation.name = execute_tool`;
    - `gen_ai.tool.name` and `gen_ai.tool.call.id`;
    - `umbral.tool.status` and `umbral.tool.risk`.
  - A tool the registry does not have is `tool.unknown`, so model text never becomes a span
    name.
  - A call that stops before recording a status ends as `error`.
- **Export.**
  - Spans are made whether or not they are exported.
  - With `[otel] endpoint` (§5.1) they go out over OTLP/HTTP, batched, and are flushed at
    shutdown within 5 s.
  - The daemon sets every exporter option itself, so no `OTEL_EXPORTER_OTLP_*` variable can
    redirect the export or add to it.
  - There is no proxy, and an export failure is a `warn` line.

## 8. Testing Strategy

| Level | Target | Tools | What it covers |
|---|---|---|---|
| Unit | ≥ 75 % in domain, policy and router | `go test`, tables | policies, router, redaction, OSC parser, budget |
| VT conformance | 100 % of the MUST cases in §8.1 | `testdata/vt/*.golden` + libghostty Formatter | VT-01 … VT-20: alt-screen, truecolor, bracketed paste, reflow, wide chars, graphemes (REQ-TERM-002) |
| Integration | critical flows | real PTY with bash/zsh/fish in CI; temporary SQLite | blocks, snapshots, cancellation |
| API contract | every method | test JSON-RPC client | errors and notifications from the API Spec |
| Providers | adapters | fake OpenAI-compat and Ollama servers; optionally real Ollama with `-tags live` | streaming, 429/5xx, timeouts |
| E2E | US-003 | `e2e/us003/fixture` + `ollama/gpt-oss:20b`, driven by `e2e/us003/run.sh` (`cmd/umbrald/us003_live_test.go`, `-tags live`) | 70 % target over 20 runs; see below |
| Waits and automation | AUT-* | scripted fake provider + fake PTY | pinning, race between send and wait, timeouts |
| Integrations | INT-* | test process that reports over the socket | authority, stale `seq`, release, metadata limits |
| Rules and signing | SEC-011/013/014/015/016 | test bundles with valid, invalid and unknown-key signatures | verification, downgrade, fail closed, offline recovery |
| Waits under load | AUT-005/006/007/008 | script that leaks waits; provider that stops answering | limits, inventory, cancellation, stall detection |
| Restore | TERM-009/010, AGT-017 | daemon restart in a temporary directory | structure, optional screen, thread history |
| Protocol contract | API-* | generated schema vs. API Spec | drift between code and spec |
| Performance | NFRs | `go test -bench`, 100,000-block fixture | TERM-006, BLK-006, TERM-001 |

Convention: every test that verifies a REQ cites it, e.g. `TestBlockClosedOnOSC133D_REQ_BLK_002`.

**The live US-003 run** (T-F1-21, delta `2026-10-us003-e2e`). Each of `UMBRAL_US003_RUNS` runs
(20 by default) copies the fixture — a module of its own, outside `./...` and excluded from
`go-arch-lint` — commits it under git, types `go test ./...` in a new pane, and sends `fix it`
with the failing block attached to an `auto-edit` thread in the copy.

- **Approvals:** `run_command` is approved `once` only for a plain `go test` — one command, no
  quote or shell metacharacter, package patterns inside the repository, and only `-v`,
  `-race`, `-short`, `-failfast`, `-run`, `-count` and `-timeout`. Anything else asked about is
  denied. A turn gets 10 minutes and is then cancelled.
- **Success:** `go test -count=1 ./...` passes outside the daemon, the test file is
  byte-identical, and git reports no path changed but the fixed file.
- **Offline, shown:** `[router] offline = true` with a remote candidate listed first in every
  class, `GOTOOLCHAIN=local` and `GOPROXY=off` in the daemon's environment, and after the run
  zero rows in `egress_log` and zero `usage` rows for the remote provider. The daemon has its
  own XDG directories and `HOME`; the Go build and module caches are the developer's.
- **The report** (`docs/reports/us003-<date>.md`): runs green, the egress and remote counts,
  invalid calls before and after repair (PRD §4.1), repairs that failed, latency p50/p90/max,
  tokens, and per run its stop reason, calls, deltas, tools, approvals and denials, every
  invalid call with its repair message and every failed `usage` row.

### 8.1 Appendix: VT conformance cases (finding A-02)

Closed list that defines "100 % of the MUST cases" in REQ-TERM-002. Each case is a
`testdata/vt/VT-NN-<slug>.in` / `.golden` pair: the `.in` file holds the byte stream fed to the
emulator, the `.golden` file the expected screen as plain text plus the per-cell attributes.
Sources: `vttest`, `esctest` and the Ghostty VT reference.

| ID | Case | Priority |
|---|---|---|
| VT-01 | Cursor movement CUP/CUU/CUD/CUF/CUB and screen bounds | MUST |
| VT-02 | Erase ED/EL (0, 1, 2) | MUST |
| VT-03 | DECSTBM scroll region with IND/RI/NEL | MUST |
| VT-04 | Basic SGR: 16 colors, bold, italic, underline, inverse, reset | MUST |
| VT-05 | SGR 256 colors (38;5 / 48;5) | MUST |
| VT-06 | SGR truecolor (38;2 / 48;2) | MUST |
| VT-07 | Alternate screen 1049: enter, exit and restore content and cursor | MUST |
| VT-08 | Bracketed paste 2004 | MUST |
| VT-09 | SGR 1006 mouse reporting | MUST |
| VT-10 | Wide characters (CJK) with width 2 | MUST |
| VT-11 | Grapheme clusters (ZWJ emoji) as one logical cell | MUST |
| VT-12 | Combining characters | MUST |
| VT-13 | DECAWM autowrap at the right margin | MUST |
| VT-14 | Reflow of wrapped lines on resize | MUST |
| VT-15 | HT/HTS/TBC tabs with default stops | MUST |
| VT-16 | DECSC/DECRC cursor save/restore | MUST |
| VT-17 | IL/DL/ICH/DCH insert/delete | MUST |
| VT-18 | OSC 0/2 (title) | MUST |
| VT-19 | OSC 7 (cwd) | MUST |
| VT-20 | OSC 133 A/B/C/D and OSC 633;E intercepted without visible effects | MUST |
| VT-21 | Kitty keyboard protocol (push/pop of flags) | SHOULD |
| VT-22 | OSC 8 hyperlinks | SHOULD |

A MUST case with no `.in` / `.golden` pair on disk fails the suite; it is never skipped.
Adding or removing a MUST case requires a Delta, because REQ-TERM-002 is measured against this
list. `assertEveryMustCaseIsPresent` in `internal/sessions/adapters/ghostty/conformance_test.go`
enforces both rules, with `mustCases` pinned to the 20 MUST rows above.

## 9. Migration / Rollout Plan

- New project, no data migration.
- 0.1 distribution (ratified deltas `2026-12-distribution-packages` and `2026-12-multiarch-packaging`, `REQ-PKG-010` … `REQ-PKG-017`):
  - **Linux `amd64` + `arm64` (headless CLI/TUI vs. Desktop split):** Debian & Ubuntu `.deb` (`umbral` + `umbral-desktop`), Fedora `.rpm` (`umbral` + `umbral-desktop`), universal desktop formats (Flatpak `.flatpak`, Snap `.snap` classic, AppImage `.AppImage`), and generic `.tar.gz` (16 packages total across `amd64` and `arm64`);
  - **macOS `arm64` + Intel `amd64` (headless CLI/TUI vs. Desktop split):** `.tar.gz` (CLI/TUI + daemon + `launchd`) and `.dmg` (`Umbral.app` desktop bundle) for both Apple Silicon and Intel, attested via Sigstore and unsigned/unnotarized in 0.1 (4 packages total);
  - **Windows 11 `amd64` + `arm64`:** per-user `.exe` installers (`Umbral-<version>-windows-amd64-setup.exe` and `Umbral-<version>-windows-arm64-setup.exe`, attested via Sigstore; Authenticode optional in 0.1; 2 packages total);
  - `umbrald` as a user service (`systemd --user` / `launchd`).
- Compatibility: `protocol_version = 1`, N and N-1 supported (API Spec §9).

### 9.4 The `umb` surface

Commands: `umb status`, `umb block last`, `umb ai`, `umb api schema`, `umb limits`, `umb notify` (API Spec §5.35), `umb policy explain` (API Spec §5.36), `umb rules` (API Spec §5.34: `status`, `key list|add|remove|rotate`, `rollback`, `reset`), `umb wait ls` and `umb wait cancel WAIT_ID` (API Spec §5.33), `umb thread` (below), `umb skill` (API Spec §5.37, below), `umb mcp` (API Spec §5.27, below), `umb version`,
`umb help`, and the workspace tree below. Flags shared by every command: `--socket PATH` (default: the runtime
directory of API Spec §2), `--daemon-path PATH` (default: `PATH`, then the directory holding
`umb`), `--no-autostart`, and `--json`, which every command but `umb ai` takes.

**`umb block last`** prints a block's command and cwd with every control and format rune
written as a Go escape: both come from the PTY stream, which any output can forge, and go
straight to the user's terminal (T-HRD-38). `--json` carries them as the daemon sent them.

**`umb worktree diff`** and **`umb worktree merge`** print every `worktree.diff` landing
warning (`warning: …`, escaped through `printable`) above the `revision` line — directly above
the merge confirmation prompt — and `--json` preserves `warnings` (T-HRD-41).

**`umb ai`** (REQ-CLI-001; delta `2026-10-umb-ai`). `umb ai PROMPT… [--model M] [--timeout D]`;
positionals are joined with spaces and may come before or after the flags, and an empty prompt
is exit 1 before anything is read or sent. There is no `--json`: the output is the answer.

- **stdin.** A terminal is never read; an empty pipe attaches nothing. Otherwise stdin is read to
  its end, or to 1 MiB and one byte, before anything is sent — a pipe that never closes is waited
  on, as by any filter, and `--timeout` bounds the turn, not the input. Past 1 MiB the first
  1 MiB is sent with `truncated: true` and stderr says so. What is sent also fits the frame limit
  `system.hello` announced: the request is measured without the data, the largest prefix whose
  base64 fits (64 bytes kept for the id) is sent, marked `truncated`, and stderr says why with
  the next limit to set, as for `RESULT_TOO_LARGE` below.
- **The thread.** `thread.create {mode: "ask", cwd: <the shell's directory>, ephemeral: true,
  title: "umb ai", model?}`: read-only tools only (§5.3). Never reused; Data Model §4 purges it.
- **The send.** A ULID `client_msg_id` and `wait: {until: ["done", "stopped", "blocked"],
  timeout_ms}`; `--timeout` is 10 min by default, 1 s to 1 h. `idle` is not a target: a turn
  nobody views ends `done`, and a wait for `idle` would run to its deadline (API Spec §5.29).
- **Streaming.** Every `thread.delta` of its thread whose `kind` is `text` is printed as it
  arrives; reasoning and other threads' deltas are not. One goroutine drains the stream and holds
  this thread's events, unbounded, for the printer, so a slow stdout never fills the client's
  bounded buffer. The output ends with a newline.
- **Exit codes** (REQ-CLI-004): 0 only for `thread.turn_finished` with `end_turn`; 1 naming any
  other `stop_reason`; 1 after cancelling the turn when the wait answers `blocked` (`umb` cannot
  answer an approval), on `TIMEOUT`, and on Ctrl-C (the cancel with its own 3 s deadline); 1 when
  the wait answered but no `thread.turn_finished` arrived within 5 s; 1 for a daemon error; 69
  when the daemon is unavailable.

**The frame limit** (REQ-OBS-005, REQ-CLI-007; delta `2026-09-frame-limit-monitoring`).

- `umb limits [--json]` calls `limits.get` and prints the limit new connections get, then the
  `frames` line.
- `umb limits set --max-message <size>` reads the size — bytes, or with `KiB` or `MiB` — and calls
  `limits.set` with it in bytes. A size `umb` cannot read is exit 1 before connecting; the range
  check and the write are the daemon's, so there is nothing for `umb` to roll back.
- `umb status` shows each provider's health with its reason when it has one —
  `providers: hf (down: keyring_unavailable), openrouter (degraded: env_secret)` (REQ-SEC-008,
  REQ-SEC-012).
- `umb status` gains one line, the same one `umb limits` prints:

  ```
  frames: limit 4.0 MiB · largest in 12 KiB, out 3.1 MiB · refused 0 in, 2 out · near limit 5
  ```

- When any command receives `RESULT_TOO_LARGE`, it exits 1 and says, with the smallest
  power-of-two MiB that holds the answer:

  ```
  umb: the answer is larger than the 4.0 MiB frame limit (5.3 MiB).
       Raise it with: umb limits set --max-message 8MiB
  ```

  Past the 64 MiB ceiling there is nothing to raise it to, and the second line says so instead.

**`umb thread`** (REQ-CLI-009; delta `2026-10-cli-thread-wait`). One call per command, to the
`thread.*` method of the same name, each printing the one value a script's next step needs.

- `umb thread create [CWD] [--mode M] [--title T] [--model M] [--agent A]` prints the thread id;
  `CWD` defaults to `.` and is made absolute; the flags are sent only when given. With `--agent`,
  stderr says the agent's own network traffic and file reads are not recorded and that the agent
  can read the repository's main copy and every other thread's worktree, and why the agent
  did not start when the answer carries `agent_unavailable` (delta `2026-10-acp-cancel-traces`).
- `umb thread send THREAD TEXT… [--wait STATES] [--timeout D]` joins the text with spaces and
  prints the turn id, or `<turn id> <final_state>` with `--wait`.
- `umb thread wait THREAD --until STATES [--timeout D]` prints the state the wait answered, which
  may lie outside `--until` (API Spec §5.29); a missing `--until` is exit 1 before connecting.
- `umb thread get THREAD` asks for pages of 1000 and follows `next_cursor` to the last, so the
  turn's answer is there however long the thread is. It prints the thread's id and attention
  state, then `role: content` per message, oldest first, with control runes escaped and a
  message's extra lines indented by two spaces, so model text can neither drive the terminal nor
  pass for a message of its own; a script reads `--json`, which holds every page's messages.
  `umb thread cancel THREAD` prints `cancelled THREAD`.
- Positionals and flags may be interleaved; a word of `send`'s text that starts with `-` goes
  after `--`, as in `umb thread send thr_… -- --help me`.
- `STATES` is comma-separated. `--timeout` defaults to 10 minutes; the daemon checks its range
  (API Spec §8), and the call is given that plus the usual 10 s.
- `--json` prints the method's result. `TIMEOUT` is exit 1 naming `data.last_state`; every other
  error is exit 1 too (REQ-CLI-004).

**`umb skill`** (REQ-SKL-001, REQ-SKL-003; deltas `2026-09-skills-cli` and `2026-10-umb-skill`).
`umb skill install PATH [--yes] [--replace]`, `list`, `show NAME [--body]`, `enable NAME`,
`disable NAME` and `remove NAME`, each one `skill.*` method of API Spec §5.42.

- **The path.** A local `PATH` is made absolute against `umb`'s working directory, because the
  daemon's means nothing to the user. A remote one (`://`, `git@`, `user@host:path`) is sent as
  typed, so the daemon's classification is the one that refuses it (REQ-SKL-006).
- **Install** calls `skill.inspect`, prints the manifest — name, version, description, every
  file with its size, the total and the digest — and then calls `skill.install` with that
  manifest's `sha256` as `expected_sha256`, and `replace: true` with `--replace`. Between the
  two it needs a confirmation: `--yes`, or, when stdin is a terminal, a `y` or `yes` typed after
  a prompt on stderr. Anything else, end of input included, installs nothing and exits 1. With
  no terminal and no `--yes` it exits 1 after the manifest, saying to run again with `--yes`;
  `skill.install` is never called.
- **`--json`** prints the method's result verbatim: the `Skill` for install, enable and disable,
  `{items}` for list, `{skill, body}` for show and `{}` for remove. Install's manifest then goes
  to stderr, so stdout holds one JSON document.
- **`show --body`** sends `include: "body"` and prints SKILL.md's body after the fields;
  without it `include` is not sent. A skill an install stored disabled, because 64 were
  enabled, is said to be so.
- **Untrusted text.** A skill's name, version, description, file paths, source and body come
  from a bundle the user has not yet trusted, and the manifest is what they confirm. Every rune
  a terminal would act on rather than show — C0 and C1 controls, DEL, newlines, bidi and other
  format characters — is printed as its Go escape (`\x1b`, `\n`, `\u202e`), so a path cannot
  hide a file or draw a fake line. `show --body` keeps the body's newlines and tabs. `--json`
  output is JSON-escaped already.
- **Deadlines.** Each call has its own 10 s deadline, and install's starts after the
  confirmation, so the time spent reading the manifest never counts against it.
- **Exit codes** are REQ-CLI-004's: a daemon error is 1, with its message and domain code.

**`umb mcp`** (REQ-CLI-008; deltas `2026-09-cli-mcp` and `2026-10-umb-mcp-panel`).
`umb mcp add NAME --stdio [--env NAME=REF]… -- COMMAND [ARGS…]`, `umb mcp add NAME --http URL`,
`list`, `remove NAME` and `trust NAME [--yes]`, each one or two `mcp.server.*` methods of API
Spec §5.27.

- **`trust`** calls `mcp.server.tools` and prints every tool the server offers, with its name,
  description and input schema escaped by `printable`/`printableText`, because they are the
  server's text, and the digest after them. It then calls `mcp.server.trust` with that digest
  once the user types `y` on a terminal or passed `--yes`. With no terminal and no `--yes`
  nothing is trusted. With `--json` the tools go to stderr and stdout carries the trusted
  `McpServer` (delta `2026-12-mcp-trust-pin`).

- **Always untrusted.** `add` sends `trust: "untrusted"` explicitly and has no flag to change
  it: trusting a server is a policy decision, not a line in a copied script. The daemon holds
  the rule too, refusing any other `trust` from a `cli` connection (API §5.27).
- **`--env`** takes `NAME=keyring:<path>` or `NAME=env:<VAR>`, repeatable, and becomes
  `env_refs`. Anything else, an empty reference included, exits 1 before `umb` connects. It is
  taken out of the arguments before the flag parser sees them, because that parser quotes an
  invalid value in its error and the value may be the secret; the error names the variable,
  never the value. Whether an `env:` reference is accepted is the daemon's (§5.27, the
  degraded mode of REQ-SEC-012).
- **The command** is everything after `--`, so the server's own flags are not `umb`'s. A
  `stdio` server needs one; an `http` server takes none and no `--env` (§5.27), and either
  mistake exits 1 without sending anything.
- **`list`** prints one line per server: name, transport, trust, state and, when there is one,
  the last error, separated by two spaces and escaped like `umb skill`'s text. `--json` prints
  `{items}`, `add`'s `McpServer` and `remove`'s `{}` verbatim.

**`umb plugin`** (REQ-PLG-001, REQ-PLG-002; delta `2026-10-plugins`). `umb plugin inspect PATH`,
`install PATH [--yes]`, `list`, `show NAME`, `remove NAME` and `run PLUGIN COMMAND [--pane ID]`,
each one `plugin.*` method of API Spec §5.45.

- **Install** is `umb skill install`'s flow: the path made absolute, `plugin.inspect`, the
  manifest printed — every command's argv, every MCP server marked `(untrusted)` with each
  `env_refs` entry as `NAME <- reference`, since a `stdio` server starts at install, every skill,
  detection file and key — with the files and the digest, then a `y` on a terminal or `--yes`,
  then `plugin.install` with that digest as `expected_sha256`. Anything else installs nothing and
  exits 1. Everything printed from the bundle is escaped, as `umb skill`'s text is.
- **`run`** splits `--pane`, by default `$UMBRAL_PANE_ID`, with the command and prints the new
  pane's id; outside a pane with none named it fails before connecting.
- **`--json`** prints the method's result; install's manifest then goes to stderr.

**The workspace tree** (REQ-CLI-005, REQ-CLI-006; deltas `2026-09-cli-workspace-surface` and
`2026-09-cli-allowlist`). Every command is one call to the method named `<family>.<subcommand>`
and prints its result; `--json` prints the daemon's answer verbatim. Identifiers are positional
and passed through untouched — resolving them, aliases included, is the daemon's (REQ-WS-007).
Positionals may come before or after the flags.

| Command | Parameters sent |
|---|---|
| `umb workspace create [dir] [--label L] [--tab-label L] [--no-focus]` | `cwd` = `dir` made absolute against the shell's directory, default the shell's directory |
| `umb workspace list` · `focus <w>` · `rename <w> <label>` · `close <w>` | `workspace_id`, `label` |
| `umb tab create <w> [--label L] [--no-focus]` · `list <w>` · `focus <t>` · `rename <t> <label>` · `close <t>` | `workspace_id` / `tab_id`, `label` |
| `umb pane split <p> [--direction right\|down] [--ratio R] [--cwd D] [--no-focus] [-- cmd args…]` | `direction` defaults to `right`; `ratio` only when given, zero included; `cwd` made absolute; everything after `--` is `command`, verbatim |
| `umb pane list <t>` · `get <p>` · `focus <p>` · `rename <p> <label>` · `close <p>` | `tab_id` / `pane_id`, `label` |
| `umb layout export [t]` | `tab_id`; without one the daemon's focused tab (API Spec §5.7) |
| `umb layout apply <w> --from FILE\|- [--tab-label L] [--no-focus] [--with-env]` | `workspace_id`, and `root` read from the file or stdin; `--with-env` sends `apply_env: true` (T-HRD-34) |
| `umb pane report_state <state> [p] --source S [--agent A] [--message M] [--seq N]` | `pane_id` (default `$UMBRAL_PANE_ID`), `state`, `source`; `agent`, `message` when non-empty; `seq` only when given (API Spec §5.31) |
| `umb pane release_state [p] --source S` | `pane_id` (default `$UMBRAL_PANE_ID`), `source` |

`report_state` and `release_state` keep the method's underscore, like every tree command, and
print nothing on success: a hook's answer is its exit code. Outside a pane, with none named, they
fail before connecting. The socket does **not** default to `$UMBRAL_SOCKET_PATH`; a hook passes
`--socket "$UMBRAL_SOCKET_PATH"`, so no other `umb` started from a pane — a test run included — is
redirected to that pane's daemon unasked.

`--no-focus` sends `focus: false`; an omitted flag is an omitted parameter, so the daemon's
default applies. Only `pane split` takes a command after `--`; any other command given one is
exit 1. `layout apply --from` accepts what `layout export --json` writes — a whole Layout, of
which only `root` is portable — or a bare node, and refuses anything else before connecting.
Its warnings (API Spec §5.8) go to stderr in human mode, so a person sees them and a pipe does
not carry them; with `--json` they are in the object. A misspelled subcommand is exit 1 with
the family's usage, and never opens a connection. `pane.move` has no command (the CLI delta's
decision 3). A label that begins with `-` cannot be given, since it parses as a flag.

Exit codes are REQ-CLI-004. Two output rules go with them: `--json` prints one object per
line, so the output composes with a shell loop and with `jq`; and a write that fails is
exit 1 rather than a silent 0, except for `EPIPE`, which is what `| head` does on purpose.

An autostarted daemon is detached (`setsid`) so it outlives the `umb` that started it, and
its stdout and stderr are appended to `umbrald.log` in the runtime directory. They cannot
come back to the terminal, where they would corrupt `--json` output, and they must not go
to the null device, which would discard the structured log Art. 7 requires from every
daemon started the ordinary way.

Before it recovers the database or binds the socket, a daemon takes an exclusive advisory
lock on `umbrald.lock` in the runtime directory, and a daemon that cannot take it exits 0
without serving. Startup recovery (Data Model §6) rewrites live rows on the premise that
the previous process is gone; a second daemon running it over a first one's sessions would
destroy state that is not stale, and autostart makes two daemons starting at once ordinary.
`flock` rather than a pid file, so a killed daemon leaves nothing to clean up.

Recovery's premise is about the database, and that lock is about the runtime directory; the two
coincide only while both are defaulted. So, after the instance lock and before opening the
database, a daemon also takes an exclusive `flock` on `<database>.lock` beside the database file
(`umbral.db.lock` by default) — a file of its own, because SQLite takes POSIX locks on the
database and mixing lock families on one file differs across platforms. A daemon that cannot
take it is one of *another* runtime directory pointed at a database already in use: it logs
which database, does not open it, and exits **75** (`EX_TEMPFAIL`) — not 0, since nothing serves
the caller's socket (delta `2026-09-database-lock`). Neither lock file is ever removed: a daemon
that had opened the file when the holder let go would lock that inode while the removal
unlinked it, and a third would then lock a fresh one — two owners. Under `flock` a leftover
file means nothing. The lock is keyed on the database's directory, so a symlinked data
directory shares it; a symlink to the database *file* from elsewhere does not.

A shell's bootstrap files — the generated rc that injects the OSC 133 markers — live in
`shellinteg-<random>/` inside that same runtime directory, not in the shared temporary
directory. The session removes its own when the shell exits, which is what keeps a
long-running daemon tidy; a daemon killed with `SIGKILL` cannot, and the directory name is
recorded nowhere, so the next start would have no way to learn it existed. Immediately after
taking the instance lock and before restoring the tree, a daemon therefore deletes every
`shellinteg-*` it finds there (REQ-TERM-012).

The lock is what makes the sweep safe rather than an age heuristic: holding it means no other
daemon of this installation is running, so everything under that directory belongs to a
process that is gone. Sweeping the shared temporary directory instead would race a daemon of
another installation starting a session at that moment. A removal that fails is logged and
startup continues — the litter is kilobytes, and refusing to serve over it would turn a
cosmetic problem into an outage.

### 9.3 Visual identity and packaging

Folded from `changes/_archive/2026-09-visual-identity/`.

- **Single source:** `assets/branding/umbral-icons/tools/svgs.py` holds every shape and
  `tools/build.py` renders every format. The 16 and 24 px sizes have their own hand-hinted
  sources; 32 px and above come from the 128 master.
- **Linux:** the `share/icons/hicolor` tree plus `io.github.ecrespo.Umbral.desktop`. The
  Breeze variant is shipped in the kit but not installed by default.
- **Windows (F2):** `umbral.ico` plus the MSIX `Assets/` set. `packaging/desktop/syso.sh`
  (`task desktop:syso`) runs `github.com/tc-hib/go-winres@v0.3.3`, the pure-Go tool behind
  Wails' `generate syso`, outside the module, and writes `cmd/umbral-desktop/rsrc_windows_amd64.syso`
  and `_arm64.syso` from the kit's `umbral.ico`: its eight images as they are and go-winres's
  default manifest (`asInvoker`, system DPI awareness). Go links them into Windows builds only.
  `packaging/desktop/syso_test.go` walks each object's resource directory — its machine, one icon group, each entry's
  RT_ICON holding the kit's image byte for byte — and CI's `desktop` job regenerates and compares them (`--check`); the
  `windows` job builds `umbral-desktop.exe` and reads the same group out of it (delta `2026-10-wails-icons`, §5.3i).
- **Window id (REQ-PKG-004):** `app.NewWithID("io.github.ecrespo.Umbral")` sets the Wayland
  `app_id` natively via Fyne's GLFW driver, and `cmd/umbral-desktop/wmclass_linux.go` calls
  `XSetClassHint` via `driver.NativeWindow` on X11 so `WM_CLASS` equals
  `("io.github.ecrespo.Umbral", "io.github.ecrespo.Umbral")`; `scripts/desktop_smoke.sh` verifies
  the live window's `WM_CLASS` with `xwininfo` under `xvfb`, and the Wayland `app_id` and dock icon
  are step 1 of `docs/qa/f2-desktop.md`.
- **macOS (F2):** the layers in `macos/icon-composer-layers/` are assembled in Icon Composer
  into `appicon.icon`; `umbral.icns` is the fallback for macOS ≤ 15.
- **Debian package (release 0.1, delta `2026-10-deb-package`):** one package, `umbral`, built by
  `packaging/deb/build.sh` with `dpkg-deb` from binaries already built. `umbrald`, `umb` and
  `umbral-tui` go in `/usr/bin`, the kit's eleven `hicolor` files and `.desktop` file in
  `/usr/share` as they are (REQ-PKG-006), and the licence in `/usr/share/doc/umbral/copyright`.
  `Depends: libc6 (>= N), libffi8`: N is the newest `GLIBC_` symbol version the binaries
  reference, libc being all they link since libghostty-vt is static; `libffi8` is linked by
  none of them and opened by `umbrald` when it starts, through the purego bindings of the
  embedded provider (§5.1), whether or not one is configured, and without it the daemon panics
  before it listens (delta `2026-11-deb-libffi`). On macOS and on Windows no system
  library is needed: the binding embeds libffi and keeps it in the user's cache directory, a
  path the user's own processes can write. `third_party/ffi`, a copy of the binding used
  through a `replace`, loads the file there only when it is a regular file holding exactly the
  embedded bytes, writes them over anything else, falls back to a private directory when the
  cache cannot be used, and never loads by a bare name; `scripts/ffi_copy_check.sh` proves the
  rest of the copy is upstream's, byte for byte (T-HRD-18, delta `2026-11-libffi-load`).
  `packaging/deb/check.sh` refuses a package
  whose `Depends` lacks either, and `smoke.sh` first installs the package alone, without its
  `Recommends`, and starts the daemon before any other package is added. The Linux tar.gz
  archive has no dependency metadata, so its `README` names the library. `Recommends: git`.
  The version comes from `git describe`: only a
  `vMAJOR.MINOR.PATCH` tag is a release, a prerelease maps to `~`, commits after a tag to
  `+N.gHASH`, and an untagged build to `0.0.0+git.HASH`, below every release. `postinst` and
  `postrm` run `gtk-update-icon-cache` and `update-desktop-database` where they exist. Modes and
  mtimes (`SOURCE_DATE_EPOCH`, the commit's time) are fixed, so one commit builds one package.
  The maintainer is GitHub's no-reply address.
- **`systemd --user` unit (T-PKG-06, delta `2026-10-service-units`):**
  `packaging/systemd/umbrald.service` ships at `/usr/lib/systemd/user/umbrald.service`, not
  enabled: no `.wants` link is packaged and no maintainer script calls `systemctl`, so `umb`
  keeps autostarting the daemon until a user runs `systemctl --user enable --now
  umbrald.service`. `ExecStart=/usr/bin/umbrald` with no flags: the user manager sets
  `XDG_RUNTIME_DIR`, where the socket goes. `KillMode=mixed`: a stop sends SIGTERM to the daemon
  alone, which closes its terminals so each shell gets SIGHUP, and kills what is left after
  `TimeoutStopSec`. `Restart=on-failure` with `RestartPreventExitStatus=64 65 75 78` — a bad
  flag, a database newer than the binary or a failed recovery, a database held elsewhere, a
  settings or models file that cannot be read — and an exit 0 because an autostarted daemon
  already serves the installation ends the unit. A daemon under systemd refuses a live handoff
  (DD-014). Its panes get the user manager's environment, which `~/.config/environment.d`
  extends, not a terminal's.
- **tar.gz archives and the `launchd` plist (T-PKG-07, delta `2026-10-service-units`):** `packaging/tar/build.sh` packs one
  directory, `umbral-<version>-<os>-<arch>`, as `umbral-<version>-<os>-<arch>.tar.gz`: `bin/` with
  the three binaries, `LICENSE` and a `README`; the Linux archive adds the kit's `share/`
  (`applications/` and `icons/hicolor/`, as they are, REQ-PKG-006), and the macOS one
  `share/launchd/io.github.ecrespo.umbral.umbrald.plist`. The plist, from `packaging/launchd/`,
  runs `/usr/local/bin/umbrald` at load and is never restarted by launchd (`KeepAlive` false):
  an exit no retry cures would otherwise respawn every 10 s, and `umb` autostarts the daemon
  when it is needed. The archive never loads it. The socket is found from `HOME` on macOS (API
  Spec §2); the panes get launchd's environment, which `launchctl setenv` extends. A live
  handoff is expected to work under launchd — the old daemon's exit is not restarted, and each
  pane's shell leads its own session, outside the job's process group — reasoned, not measured. Archives carry no owner names, the
  commit's mtimes, and on macOS no AppleDouble or extended-attribute entries.
  Each archive is built on its own OS by CI's `archives` job, since the binaries link
  libghostty-vt through cgo, and by `task tar`; macOS archives are unsigned in 0.1.
- **Verification:** `scripts/icons_check.sh`, run by `task icons` and by the `icons` CI job.
  It verifies `CHECKSUMS.sha256`, regenerates the kit with `build.py` and compares every
  artifact byte for byte, except that a rendered image — a PNG, or an `.icns` or `.ico` whose
  entries are PNGs — also passes with the same sizes and entries when no channel of any pixel
  moves by more than 2 (`scripts/icons_compare.py`): cairo rasterises through pixman, whose
  SIMD paths round a level apart on another CPU, and the runner image of 2026-10-25 renders
  the images of 512 px and over that way. It then validates the `.desktop` file and asserts
  the release 0.1 launcher. The regeneration step is what REQ-PKG-006 needs: checking the checksums alone
  would pass a source edit committed together with its new checksum. The package is verified
  by the `deb` CI job and `task deb`/`task deb:smoke`: `packaging/deb/check.sh` compares what
  `dpkg -c` lists with the kit and the unit with `packaging/systemd`, runs `systemd-analyze
  verify` and refuses an enabled unit; its selftest proves it rejects eight broken packages and
  checks the version ordering; `smoke.sh` installs and uses it in a clean Ubuntu 26.04
  container, and `smoke_systemd.sh` boots one with systemd, where a lingering user's
  `systemctl --user start umbrald` serves `umb status --no-autostart` and opens a pane whose
  shell is in the unit's cgroup, `umbrald --takeover` is refused with that cgroup unchanged, and
  a stop leaves the cgroup empty.
  `task ci` does not run them, because they need `dpkg-deb` and docker. An archive is verified
  by `packaging/tar/check.sh` — one top directory and no `._*` entries, the binaries printing
  the archive's version on their own OS, the Linux `share/` byte for byte the kit's, the macOS plist identical to
  `packaging/launchd/`'s and passing `plutil -lint` — and its selftest, which builds the other
  OS's layout from the same binaries and proves twelve broken archives are rejected; CI's
  `archives` job runs both on `ubuntu-latest` and `macos-latest` and lints the plist.
  A `v*` tag starts `.github/workflows/release.yml` (REQ-PKG-009, delta `2026-11-signed-releases`):
  it refuses a tag on neither `develop` nor `main`, builds and checks the `.deb` and both
  archives as those jobs do, writes `SHA256SUMS` and a CycloneDX SBOM of the module graph,
  attests build provenance and the SBOM through Sigstore under the workflow's own identity —
  there is no release-signing key to keep — then checks what it made before it releases
  anything: `sha256sum -c`, every package listed, and each package's provenance and SBOM
  attestations verified as signed by this workflow at this tag, so a run that lost an
  attestation step fails; and leaves a draft release a person publishes, marked a
  pre-release when the tag has a `-` (`v0.1.0-rc.1`). GitHub rewrites an asset name's
  characters outside letters, digits, `.`, `_` and `-`, so the `.deb` is renamed before the sums
  (a prerelease's `~` becomes `-`; the control file keeps `0.1.0~rc.1`), and the check refuses
  any asset whose name GitHub would change. The macOS archive is attested and not notarised.
  Its first run, T-REL-03 on `v0.1.0-rc.1`, found that rename.
- **Multi-platform 0.1.0 packages (`T-PKG-09` … `T-PKG-15`, ratified delta `2026-12-distribution-packages`):**
  - **CLI/TUI vs. Desktop split:** on Linux (`.deb`, `.rpm`) the headless `umbral` package ships only `umbrald`, `umb`, `umbral-tui`, icons, the TUI `.desktop`, and `umbrald.service` (no GTK/WebKit dependency), while `umbral-desktop` is a separate package depending on `umbral` and the desktop runtime. On macOS, `.tar.gz` stays headless CLI/TUI + `launchd`, while `.dmg` ships `Umbral.app`. Flatpak (`.flatpak`), Snap (`.snap`, `confinement: classic`), and AppImage (`.AppImage`, bundling `libffi.so.8`) are self-contained Linux desktop packages that also expose `umb`/`umbrald`/`umbral-tui`. Windows ships a per-user `x86_64` `.exe` installer (`%LOCALAPPDATA%\Programs\Umbral`, user `PATH`, Start Menu, WebView2 check, optional desktop component).
  - **Linux glibc baseline:** release Linux binaries for `.deb`, `.rpm`, and `.AppImage` compile against a Debian-stable glibc baseline (`glibc ≥ 2.36`) so one binary set installs cleanly across Debian 12/13, Ubuntu 24.04/26.04, and Fedora.
  - **Verification & release:** each format adds `packaging/<format>/` build, check, selftest, and clean-container/runner smoke scripts, plus `SHA256SUMS` and Sigstore provenance + CycloneDX SBOM attestations in `.github/workflows/release.yml` (`REQ-PKG-009`).

## 10. Open Questions

- [ ] **Q-01**: does libghostty's `Formatter` serialize the screen in a replayable VT format (with styles) for the snapshot? If not, fallback: replay the raw byte buffer, bounded to the last N lines. — Owner: Tech Lead, before T-F0-06.
- [ ] **Q-02**: which local models meet the < 5 % invalid tool call threshold? Candidates: `gpt-oss:20b`, Qwen3-Coder. — Owner: Tech Lead, during F1.
- [x] **Q-03**: tokenizer per family (tiktoken for OpenAI/gpt-oss, ×1.1 approximation for the rest). Is it enough for REQ-CTX-004? — **Answered by T-F1-12:** no tokenizer is loaded; every family is estimated at a token per three bytes, deliberately high (§5.3c, delta `2026-09-context-budget`).

## Constitution check

- **Art. 3:** §5.2 rules encoded in `.go-arch-lint.yml` (T-F0-01). `security/domain`'s one vendor, the shell parser, is the Art. 3 amendment of 2026-10-24 (delta `2026-10-shell-parser`), granted to that component alone.
- **Art. 4 and 5:** DD-006 and DD-008 plus the §5.3 table.
- **Art. 6:** prefixed ULIDs and UTC ms timestamps (Data Model). The workspace tree uses the structural identifiers `w<n>`, `w<n>:t<m>` and `w<n>:p<m>` (DD-009), which is the exception written into Art. 6 by the amendment of 2026-09-20 (delta `2026-09-art6-structural-ids`).
- **Art. 7:** §7.3.
- **No exceptions.**

## Change History

| Version | Date | Author | Changes |
|---|---|---|---|
| 1.0 | 2026-09-11 | E. Crespo (assisted draft) | Initial version |
| 1.1 | 2026-09-11 | E. Crespo (assisted draft) | delta `2026-09-analyze-fixes`: appendix §8.1 with the VT conformance cases VT-01…VT-22 (A-02) |
| 1.2 | 2026-09-11 | E. Crespo (assisted draft) | delta `2026-09-visual-identity`: §9.3 visual identity and packaging |
| 1.3 | 2026-09-11 | E. Crespo (assisted draft) | delta `2026-09-block-lifecycle-decisions`: `klauspost/compress/zstd` recorded as a `sessions` dependency in §3.2 |
| 1.4 | 2026-09-20 | E. Crespo (assisted draft) | Adds the `workspaces`, `waits`, `integrations` and `notify` modules, DD-009 to DD-015, the injected environment and the new test levels |
| 1.5 | 2026-09-20 | E. Crespo (assisted draft) | Closes the Analyze findings: DD-016 (signing and recovery), DD-017 (wait observability), renames the agent's boundary to "write root" (B-09) and adds two test levels. §8.1 was already folded in 1.1 |
| 1.6 | 2026-09-20 | E. Crespo (assisted draft) | delta `2026-09-art6-structural-ids`: the Constitution check records the Art. 6 exception behind DD-009 (C-05) |
| 1.7 | 2026-09-20 | E. Crespo (assisted draft) | delta `2026-09-cli-surface`: §5.1 lists the packages that existed but were unlisted, §5.2 gains the `api`, `client` and `tui` rows, and §9.4 records the `umb` surface, the daemon log and the instance lock |
| 1.8 | 2026-09-20 | E. Crespo (assisted draft) | delta `2026-09-tui-renderer`: §5.1 lists the TUI's `ports` and `adapters`, §5.2 gains their rows, and DD-001 records which renderer the client uses and why it is the daemon's |
| 1.9 | 2026-09-20 | E. Crespo (assisted draft) | delta `2026-09-restore-semantics`: a Configuration section specifies `$XDG_CONFIG_HOME/umbral/config.toml`, its `[experimental] pane_history` key and that a malformed file stops the daemon rather than falling back to defaults |
| 1.10 | 2026-09-20 | E. Crespo (assisted draft) | delta `2026-09-bootstrap-sweeper`: §9.2 places a shell's bootstrap files in the runtime directory and specifies the sweep at start, with the instance lock as the argument for why it needs no age heuristic |
| 1.11 | 2026-09-26 | E. Crespo (assisted draft) | delta `2026-09-cli-allowlist`: §9.4 writes down the grammar of `umb workspace`/`tab`/`pane`/`layout` — positionals, flags, defaults, the `--` rule for `pane split`, what `layout apply --from` accepts and where its warnings go — and lists `umb api schema`, which it had omitted |
| 1.12 | 2026-09-26 | E. Crespo (assisted draft) | delta `2026-09-database-lock`: §9.4 adds the database lock — `<database>.lock` beside the database, taken after the instance lock and before opening it, exit 75 when a daemon of another runtime directory holds it — so recovery cannot run over live sessions through a shared `--db` |
| 1.13 | 2026-09-26 | E. Crespo (assisted draft) | delta `2026-09-pane-term`: §5.2b gains `TERM` and `COLORTERM` (REQ-TERM-013) and their precedence |
| 1.14 | 2026-09-27 | E. Crespo (assisted draft) | delta `2026-09-frame-limit-monitoring` (T-F1-33): §5.1 names live keys — today only `api.max_message_bytes`, changed by `limits.set` — adds the `[api]` table and says how a quoted value and its comment are read; §7.2 adds `umbral_frames_refused_total`; §9.4 adds `umb limits`, `umb limits set`, the `frames` line of `umb status` and the `RESULT_TOO_LARGE` hint |
| 1.15 | 2026-09-27 | E. Crespo (assisted draft) | T-F1-02: §5.1 specifies `[secrets] allow_env` and `models.toml` — the reference architecture's shape, real TOML validated by an embedded JSON Schema, credentials as references, a plaintext key refusing its entry, the keyring probed only when needed, the REQ-SEC-008/012 outcomes and what `config.reload` applies; §9.4's `umb status` shows each provider's reason. Delta `2026-09-provider-config` (proposed). |
| 1.16 | 2026-09-27 | E. Crespo (assisted draft) | T-F1-03: §5.3 writes down how the table's "not exposed" cells and DD-006's precedence meet — in `ask` mode a tool that is not ReadOnly is denied as `not_exposed` before any step, destructive included — lists the built-in destructive patterns and how a command line is normalised, and states how rules read a compound line and what the trace holds. Delta `2026-09-policy-precedence` (proposed). |
| 1.17 | 2026-09-27 | E. Crespo (assisted draft) | T-F1-04: DD-008 lists the built-in redaction rules and how the generic detector reads REQ-SEC-001's thresholds — as necessary conditions, with Umbral ids and identifier-shaped tokens left alone — and records the recall the 4.5-bit floor allows at each length. Delta `2026-09-redaction-thresholds`. |
| 1.18 | 2026-09-27 | E. Crespo (assisted draft) | T-F1-05: §5.1 gains the `llamacpp` provider type (REQ-LLM-001 names it; the reference architecture's list did not) and describes the catalog: which adapter serves each type, background discovery, a down or offline-remote provider never contacted, and the reasons `discovery_failed`, `no_adapter`, `invalid_config` and `offline`; DD-008 says `egress_log` is written at the HTTP transport, discovery included, and fails closed. Delta `2026-09-provider-config` (proposed). |
| 1.19 | 2026-09-27 | E. Crespo (assisted draft) | T-F1-06: DD-005 says which `num_ctx` every Ollama request carries when models.toml sets none (32768 capped at the model's window), where `keep_alive`, `think` and `format` go, and how a tool call's finish reason is reported; §5.1's catalog serves `ollama`. Delta `2026-09-provider-config` (proposed). |
| 1.20 | 2026-09-27 | E. Crespo (assisted draft) | T-F1-07: DD-004 says how the router walks candidates — which filters drop one, when a failure falls back and when it ends the call, when the first-token clock starts, redaction of all content once before the first candidate, and what `usage` records for each call, failures included. Delta `2026-09-router-fallback`. |
| 1.21 | 2026-09-27 | E. Crespo (assisted draft) | T-F1-08: §5.1 lists the REQ-LLM-007 presets and says that a loopback gateway which forwards to the cloud counts as local. Delta `2026-09-provider-config` (8e, proposed). |
| 1.22 | 2026-09-27 | E. Crespo (assisted draft) | T-F1-09: §5.3b describes the tool registry and the built-ins — the grant every call needs, symlink resolution of targets, the diff preview, `fetch_url` as Art. 4 egress with its address checks, and output bounds. Delta `2026-09-builtin-tools` (proposed). |
| 1.23 | 2026-09-27 | E. Crespo (assisted draft) | T-F1-10: §5.3b adds `run_command` — the thread's PTY made on first use and reused, the command's block marked as the agent's and waited for, its time bound, a result that does not wait on its row, and a cancel that sends SIGTERM then SIGKILL to what the command launched and keeps the shell; §3 step 3 and §5.2 follow. Delta `2026-09-builtin-tools` (decisions 6–10, proposed). |
| 1.24 | 2026-09-27 | E. Crespo (assisted draft) | Ratifies deltas `2026-09-provider-config`, `2026-09-policy-precedence`, `2026-09-redaction-thresholds`, `2026-09-router-fallback` and `2026-09-builtin-tools`: their sections lose "proposed", and DD-006 points at §5.3's reconciliation with the table. |
| 1.25 | 2026-09-27 | E. Crespo (assisted draft) | T-F1-11: §5.3c describes context assembly — rules files from the cwd up to the write root, highest precedence first, never followed out of it; `file`, `dir` and `block` attachments capped at 256 KiB with the omitted bytes stated, binary content left out; git context run without any command a repository's config can name (fsmonitor, filter drivers, diff drivers), bounded, and a failing git stated. Delta `2026-09-context-assembly` (proposed). |
| 1.26 | 2026-09-27 | E. Crespo (assisted draft) | T-F1-12: §5.3c adds the budget and compaction; Q-03 is answered — no tokenizer, a deliberately high byte estimate — and §3's module table says so. Delta `2026-09-context-budget` (proposed). |
| 1.27 | 2026-09-27 | E. Crespo (assisted draft) | T-F1-13: §5.3d describes the agent runtime — `thread.send`'s idempotency and transaction, a turn's loop and limits, persist-before-notify for streamed text and tool calls, and `storage_error` for a failed write (Analyze C-01). Delta `2026-09-agent-runtime` (proposed). |
| 1.28 | 2026-09-27 | E. Crespo (assisted draft) | T-F1-14: §5.3d adds the approval flow — pause, persist-then-resume, what `thread` and `always` remember, which decisions stay `once`, and what a cancel leaves. Delta `2026-09-approvals` (proposed). |
| 1.29 | 2026-09-27 | E. Crespo (assisted draft) | Ratifies the four deltas of T-F1-11…T-F1-14 as written: `2026-09-context-assembly` (§5.3c), `2026-09-context-budget` (§3, §5.3c, Q-03), `2026-09-agent-runtime` (§5.3d, DD-007) and `2026-09-approvals` (§5.3d). Analyze C-01 is closed by `storage_error`. |
| 1.30 | 2026-09-27 | E. Crespo (assisted draft) | Closes Analyze C-02: DD-016 points at `docs/runbooks/rule-signing.md` for custody, and states the bundle and signature formats, the trust seed built into the binary, rotation with two signatures instead of revocation, removal as revocation, and revocation discarding the bundles a key verified; §4 gains `[update] rules_check`/`rules_url`. Delta `2026-09-rule-signing-custody` (ratified). |
| 1.31 | 2026-10-01 | E. Crespo (assisted draft) | Ratifies delta `2026-10-tool-call-repair` (T-F1-15): §3.3 item 2 says what an invalid call is, what the one retry is and what the failing step leaves; §5.2 gains the `obs` row; §7.2 gives `umbral_tool_calls_invalid_total` its label and its interim home |
| 1.32 | 2026-10-01 | E. Crespo (assisted draft) | Ratifies delta `2026-10-thread-cancel` (T-F1-16): §3.3 item 3 says `thread.cancel` answers once the turn has ended, leaving the thread `stopped` |
| 1.33 | 2026-10-01 | E. Crespo (assisted draft) | Ratifies delta `2026-10-mcp-client` (T-F1-17): §3.3 item 5 (losing an MCP server), §5.2 the `mcp` row, §5.3 MCP tools are `Network`, §6.1 the MCP threat row |
| 1.34 | 2026-10-03 | E. Crespo (assisted draft) | Ratifies delta `2026-10-wait-engine` (T-F1-23): DD-011 says how waits hold — subscribe before pinning, out-of-order answers, the store backstop, a replaced turn answering with its own end or `unknown`; §5.2's `waits` row names the domains it uses |
| 1.35 | 2026-10-03 | E. Crespo (assisted draft) | Ratifies delta `2026-10-agent-panel`, amended after review (T-F1-20): §5.3e records the agent panel's keys, its approvals of every thread and how they are answered and dropped, the thread's directory, what is sent and how model text is drawn; §3.2's `tui` row names the panel |
| 1.36 | 2026-10-03 | E. Crespo (assisted draft) | Ratifies delta `2026-10-otel` (T-F1-18): §5.1 adds `[otel] endpoint`, local only; §7.1 says which lines carry a trace id; §7.2 adds the four REQ-OBS-004 metrics, the labels, and what "exposed" means; §7.3 says who makes each span, what it carries and how it is exported |
| 1.37 | 2026-10-04 | E. Crespo (assisted draft) | Ratifies delta `2026-10-umb-ai` (T-F1-19): §5.3c builds the `stdin` attachment inline and says what a client's truncation tells the model; §9.4 adds `umb ai` — stdin, the frame-limit fit, the thread, the wait's targets, streaming and exit codes — and `--json` is not among its flags |
| 1.38 | 2026-10-04 | E. Crespo (assisted draft) | Ratifies delta `2026-10-us003-e2e` (T-F1-21): §3.3 item 2 says the repair message carries the validator's text; §8 describes the live US-003 run — approvals, success, offline evidence and the report |
| 1.39 | 2026-10-04 | E. Crespo (assisted draft) | Ratifies delta `2026-10-retention` (T-F1-22): §5.1 adds `[retention]` and its four keys |
| 1.40 | 2026-10-04 | E. Crespo (assisted draft) | Ratifies delta `2026-10-cost-cap`: §5.1 says what enforces `max_cost_usd_per_thread`, and that a reload applies the `[router]` table |
| 1.41 | 2026-10-17 | E. Crespo (assisted draft) | Ratifies delta `2026-10-attention-focus` (T-F1-24): §5.3d says how the runtime keeps views, writes and announces attention under a per-thread lock, and wakes the waits |
| 1.42 | 2026-10-17 | E. Crespo (assisted draft) | Ratifies delta `2026-10-integration-surface` (T-F1-25): §5.1 lays out `internal/integrations`; §5.2's `integrations` row says the tree resolves DD-012 and how the module hears the changes it did not make; §5.2b drops inherited `UMBRAL_*` values, leaves a thread PTY's location out and says how `UMBRAL_BIN_PATH` is found; §9.4 adds `umb pane report_state` and `release_state` |
| 1.43 | 2026-10-18 | E. Crespo (assisted draft) | Ratifies delta `2026-10-display-metadata` (T-F1-26): §5.2's `integrations` row says display metadata is written by the module, read by the tree and kept off the state path |
| 1.44 | 2026-10-18 | E. Crespo (assisted draft) | Delta `2026-10-notifications` (T-F1-27): §5.2's `notify` row says how the sink reaches a client and how `integrations` reaches the sink without importing it, both outside their locks; §9.4 lists `umb notify` |
| 1.45 | 2026-10-18 | E. Crespo (assisted draft) | Delta `2026-10-policy-explain` (T-F1-28): §5.2 gains a `security` row for policy.explain's root, which reads threads and rules through its own port; §9.4 lists `umb policy explain` |
| 1.46 | 2026-10-18 | E. Crespo (assisted draft) | Delta `2026-10-rule-overrides` (T-F1-29): DD-016 gives the rules' JSON shape, a bundle replacing the built-ins and local files layered by name on top; §4 says when rules are fetched, that each redirect hop is recorded and that a `rules_url` carrying a secret stops the daemon; the trust seed moves under `internal/security/adapters/rules/` |
| 1.47 | 2026-10-18 | E. Crespo (assisted draft) | Delta `2026-10-signed-rule-bundles` (T-F1-30): DD-016 states how a bundle is verified, applied, rejected and never retried, the fail-closed latch, rollback and reset, the trust-key history and `tools/rulesign`; §5.2's `security` row gains the `Rules` manager and its imports; §9.4 lists `umb rules`. The floor is the higher of the active and the highest applied version, so a reset reopens no older bundle; a rejection also notifies the user under `umbral:rules` |
| 1.48 | 2026-10-18 | E. Crespo (assisted draft) | Delta `2026-10-wait-monitoring` (T-F1-31): DD-017 says where the wait inventory, the limit, stall detection, the output bridge and the report rate live; §5.1 adds `[waits]`; §9.4 lists `umb wait` |
| 1.49 | 2026-10-18 | E. Crespo (assisted draft) | Delta `2026-10-skill-store` (T-F1-34): §3.2's `context` row names the skill store; §5.2 gains a `context` row whose ports name `skill.changed`; the pending note keeps the catalog, `skill_load`, the destructive patterns and §9.4 |
| 1.50 | 2026-10-18 | E. Crespo (assisted draft) | Delta `2026-10-umb-skill` (T-F1-35): §9.4 writes `umb skill` — install's inspect, manifest, confirmation and digest; the path resolved by `umb` unless remote; `--json` keeping stdout for the result; bundle text printed escaped; one deadline per call |
| 1.51 | 2026-10-18 | E. Crespo (assisted draft) | Delta `2026-10-skill-catalog` (T-F1-36): §3.2's `tools` row gains `skill_load`; §5.3's built-in destructive list gains `umb skill install|enable|remove` and `umb mcp add`; §5.3b gains `skill_load` and the per-turn catalog; the pending note keeps only §9.4's `umb mcp` |
| 1.52 | 2026-10-18 | E. Crespo (assisted draft) | Delta `2026-10-umb-mcp-panel` (T-F1-37): §9.4 writes `umb mcp` — always untrusted, `--env` references taken out before flag parsing, the command after `--`, the list format; §5.3e gains the extensions view; the pending-from-F1 note is closed |
| 1.53 | 2026-10-18 | E. Crespo (assisted draft) | Delta `2026-10-duplicate-models`: §5.1's discovery stores one row per id, a provider's first entry for an id it lists twice |
| 1.54 | 2026-10-22 | E. Crespo (assisted draft) | Ratifies delta `2026-10-cli-thread-wait` (T-F1-38): §9.4 adds `umb thread` |
| 1.55 | 2026-10-22 | E. Crespo (assisted draft) | Ratifies delta `2026-10-agent-pty-settle` (T-HRD-03): §5.3b says how a cancelled command's shell is settled before the agent's next command. 1.54 is delta `2026-10-cli-thread-wait`'s |
| 1.56 | 2026-10-22 | E. Crespo (assisted draft) | Delta `2026-10-worktree-engine` (T-F2-02): §3.2 and §5.2 add `worktrees`; §5.1 adds `[worktrees] commit_timeout` |
| 1.57 | 2026-10-22 | E. Crespo (assisted draft) | Delta `2026-10-agent-detection` (T-F2-10): DD-012 says detection labels a pane and never decides its state; §5.2's `integrations` row adds the manifests and process-tree adapters, the `Shells` port and the in-memory labels |
| 1.58 | 2026-10-22 | E. Crespo (assisted draft) | Delta `2026-10-policy-router` (T-F2-11): DD-004 adds vision, the breakers and the policies; §5.1's `[router]` gains `breaker_failures` and `breaker_cooldown` |
| 1.59 | 2026-10-22 | E. Crespo (assisted draft) | Delta `2026-10-worktree-methods` (T-F2-03): §5.2's `worktrees` row names its inbound port and the runtime's two; §5.3b says a thread with an active worktree runs in it and its PTY follows its cwd; §5.3's destructive list gains `umb worktree merge` and `discard` |
| 1.60 | 2026-10-23 | E. Crespo (assisted draft) | Delta `2026-10-parallel-turns` (T-F2-04): §5.1 adds `[agents] max_concurrent_turns` and a provider's `max_parallel`; DD-004's walk queues each call per provider before its first-token clock; §5.2 adds `slots`; §5.3d's runtime holds turns over the limit, `queued`, in arrival order |
| 1.61 | 2026-10-23 | E. Crespo (assisted draft) | Delta `2026-10-full-auto` (T-F2-05): DD-006 step 4 and §5.3's `full-auto` column; §5.3 says when a turn decides under it, how the flag follows the worktree, and that an agent's terminal is refused the methods that land, drop or approve its work |
| 1.62 | 2026-10-23 | E. Crespo (assisted draft) | Delta `2026-10-panel-threads` (T-F2-06): §5.3e lists every thread of the focused workspace, switches with up and down, keeps a transcript per thread and creates the panel's thread in the focused workspace |
| 1.63 | 2026-10-23 | E. Crespo (assisted draft) | Delta `2026-10-acp-client` (T-F2-07): §3.2 and §5.2 add `acp`; §5.1 lays out `internal/acp` and adds `[acp]` and `[[acp.agents]]`; DD-012 makes a hosted ACP thread the level-1 authority of its pane; §5.3f describes the host |
| 1.64 | 2026-10-24 | E. Crespo (assisted draft) | Delta `2026-10-acp-mediation` (T-F2-08): §5.3f — the running turn mediates a hosted agent's permissions, files and terminals; the `Mediator` port is gone |
| 1.65 | 2026-10-24 | E. Crespo (assisted draft) | Delta `2026-10-acp-cancel-traces` (T-F2-09): §5.3f — a cancel kills the terminals' commands before `session/cancel`, a hosted turn's spans, the disclosure; §5.3e the panel's hosted-thread row and notice; §9.4 `umb thread create --agent` |
| 1.66 | 2026-10-24 | E. Crespo (assisted draft) | T-HRD-03, references only: §9.4's `umb skill` points at API §5.42, where `skill.*` moved from the duplicated §5.37 |
| 1.67 | 2026-10-24 | E. Crespo (assisted draft) | Delta `2026-10-deb-package` (T-PKG-03): §9.3 the Debian package — layout, `Depends`, version scheme, maintainer scripts, reproducibility and its verification |
| 1.68 | 2026-10-24 | E. Crespo (assisted draft) | Delta `2026-10-hosted-agent-peer` (T-HRD-05): §5.3 the agent's-terminal check counts hosted ACP agents; §5.3f a hosted agent leads its own session, and its group is killed when it exits |
| 1.69 | 2026-10-24 | E. Crespo (assisted draft) | Delta `2026-10-shell-parser` (T-HRD-06): §5.2 `security/domain` may use the shell parser; §5.3 the destructive floor parses the line as bash does, reads `setsid` and `systemd-run` as wrappers and `ssh`, here-documents and `alias` as scripts, and asks for a word built at run time, a script read from stdin or a line it cannot parse; the Constitution check names the Art. 3 amendment |
| 1.70 | 2026-10-24 | E. Crespo (assisted draft) | Delta `2026-10-rules-mcp-patterns` (T-HRD-07): §5.3's built-in destructive list gains `umb_rules_change` and `umb_mcp_remove` |
| 1.71 | 2026-10-24 | E. Crespo (assisted draft) | Delta `2026-10-skill-load-digest` (T-HRD-08): §5.3b `skill_load` reads the stored copy once, checks its digest and serves the entry from that read; a changed copy is `VALIDATION_ERROR` naming the skill |
| 1.72 | 2026-10-24 | E. Crespo (assisted draft) | Delta `2026-10-catalog-third-party` (T-HRD-09): §5.3b the skill catalog sits in a `<skills>` block whose preamble names the descriptions third-party text, its entries escaped |
| 1.73 | 2026-10-24 | E. Crespo (assisted draft) | Delta `2026-10-zsh-prompt-sp` (T-HRD-10): §5.2b a thread-owned session gets `UMBRAL_AGENT_SESSION=1`, and the zsh bootstrap turns `PROMPT_SP` off there only |
| 1.74 | 2026-10-26 | E. Crespo (assisted draft) | Delta `2026-10-terminal-interact` (T-F2-20): new §5.3g, `terminal_interact` on the thread's PTY, what its calls are decided on (a program's line kept across calls and read by the shell parser too; full-auto asks), reads that never start a shell, `thread.take_over`/`hand_back` with the line dropped by the agent's next write and release on close, and the TUI's `ctrl+]`; §5.2 `tools/adapters` may also use `AgentKeys` |
| 1.75 | 2026-10-26 | E. Crespo (assisted draft) | Delta `2026-10-yzma-provider` (T-F2-21): §5.1's embedded provider — `type = "yzma"` on yzma's purego `pkg/llama`, `lib_path` loaded once per process, `models_dir`'s GGUF files as local text-only models, the window, one resident model freed by another call, `keep_alive` or a reload, and the `models.toml` example. |
| 1.76 | 2026-10-26 | E. Crespo (assisted draft) | Delta `2026-10-terminal-interact` decision 9: §5.3g a `terminal_interact` call at the prompt that enters nothing returns once the shell's output after it has settled |
| 1.77 | 2026-10-26 | E. Crespo (assisted draft) | Delta `2026-10-active-ai` (T-F2-22): §5.1 adds `[active_ai]` (`enabled`, `per_minute`), the router's `LocalOnly`, and the `activeai` leaf module; §5.2 its row |
| 1.78 | 2026-10-26 | E. Crespo (assisted draft) | Delta `2026-10-desktop-client` (T-F2-30): §5.2 rows for `desktop`, its ports and adapters; §5.3h the Wails client — a module of its own built in a container and CI, its import rule, the bridge's method list, frames of styled runs, attaching, the threads view of REQ-ORC-003 and the smoke |
| 1.79 | 2026-10-30 | E. Crespo (assisted draft) | Delta `2026-10-hunks-file-tree` (T-F2-31): the `hunks` leaf in the module and dependency tables, `worktrees` reverting single hunks and serving its file tree; §5.3h the desktop review of hunks and the Files view. Delta `2026-10-icons-render-tolerance`: §9.3's regeneration compares rendered images within two levels |
| 1.80 | 2026-10-31 | E. Crespo (assisted draft) | Delta `2026-10-usf2-002-live` (T-F2-23): §5.3g the calls a local model writes — string keys, a lone control character as its key, zero values absent, `send_keys` that waits on the output after its keys, combined conditions, the holder line first; §3.3 item 2 an unreadable tool call is one retry with a repair message; DD-004's breakers do not count it |
| 1.81 | 2026-10-31 | E. Crespo (assisted draft) | Delta `2026-10-wails-icons` (T-PKG-04): §9.3 the Windows resource objects generated from the kit's icon and checked, the executable's check moved to T-F2-50; the window id read from the live window |
| 1.82 | 2026-10-31 | E. Crespo (assisted draft) | Delta `2026-10-pty-handoff` (T-F2-40): §5.2 the `handoff` leaf; DD-014 the live handoff over `handoff.sock`, its steps, what the new daemon skips, and the resume on failure; T-F2-42 for the clients' reconnection |
| 1.83 | 2026-10-31 | E. Crespo (assisted draft) | Delta `2026-10-client-reconnect` (T-F2-42): §5.3h and DD-014 the TUI and the desktop follow their daemon across a handoff through `client.Redial` and attach every pane again from a fresh snapshot |
| 1.84 | 2026-10-31 | E. Crespo (assisted draft) | Delta `2026-10-remote-hosts` (T-F2-41): §3 and §5.2 the `remote` module; §5.1 `[remote]` and the forwarded sockets; the relay lives in `api` (API §5.44); §5.3's destructive list gains `umb_remote_change` |
| 1.85 | 2026-10-31 | E. Crespo (assisted draft) | Delta `2026-10-windows-port` (T-F2-50): §5.3i Windows — paths, the named pipe, ConPTY in Job Objects, the PowerShell bootstrap, the peer check by job membership, every command asking, Credential Manager, what is not on Windows yet and the CI job; §9.3 the executable's icon check |
| 1.86 | 2026-10-31 | E. Crespo (assisted draft) | Delta `2026-10-plugins` (T-F2-60): §3 and §5.2 the `plugins` module; §5.3's destructive list gains `umb_plugin_change`; §5.3j plugins — reading, installing, what reaches the agent, detection and keys; §9.4 `umb plugin` |
| 1.87 | 2026-10-31 | E. Crespo (assisted draft) | Delta `2026-10-pane-graphics` (T-F2-61): §5.3k pane graphics — a client's `graphics`, the filter and placeholder for any other, the relay |
| 1.88 | 2026-10-31 | E. Crespo (assisted draft) | Delta `2026-10-opencode-fixed-env` (T-HRD-11): §5.3f — the manifest's fixed variables, OpenCode's `OPENCODE_DISABLE_*` switches, set last and reserved |
| 1.89 | 2026-10-31 | E. Crespo (assisted draft) | T-HRD-12, no delta (PRD F2 0.9 REQ-ACP-007 already says it): §5.3e, §5.3f and §9.4 — the disclosure adds that a hosted agent can read the repository's main copy and every other thread's worktree |
| 1.90 | 2026-10-31 | E. Crespo (assisted draft) | T-PKG-06, delta `2026-10-service-units`: §9.3 the `systemd --user` unit — shipped, not enabled, `KillMode=mixed`, its restart policy, the manager's environment and its verification; DD-014 a daemon under systemd refuses a live handoff |
| 1.91 | 2026-10-31 | E. Crespo (assisted draft) | T-PKG-07, delta `2026-10-service-units`: §9.3 the tar.gz archives and the `launchd` agent plist (never restarted by launchd), and their verification |
| 1.92 | 2026-11-17 | E. Crespo (assisted draft) | T-PKG-08, delta `2026-11-deb-libffi`: §9.3 the Debian package depends on `libffi8`, which `umbrald` opens at start and no binary links; its check, the smoke's first install of the package alone, and the Linux archive's `README` |
| 1.93 | 2026-11-18 | E. Crespo (assisted draft) | T-HRD-01: DD-016 the embedded trust seed carries the project's key `umbral-rules-2026a` and no longer ships empty |
| 1.94 | 2026-11-18 | E. Crespo (assisted draft) | Ratifies delta `2026-11-signed-releases` (T-REL-03): §9.3 what a `v*` tag builds, attests and leaves as a draft release; §5.3 points at the ratified, unbuilt sandbox of delta `2026-11-agent-sandbox` |
| 1.95 | 2026-11-18 | E. Crespo (assisted draft) | Delta `2026-11-open-questions`: §9.3 where each OS's libffi comes from, and the user-writable path macOS and Windows load it from (T-HRD-18) |
| 1.96 | 2026-11-19 | E. Crespo (assisted draft) | Delta `2026-11-run-command-prompt` (T-HRD-13): §5.3b `run_command` returns once the shell has drawn its next prompt, at most 500 ms after its block closes. Ratified by the Tech Lead on 2026-11-19 |
| 1.97 | 2026-11-19 | E. Crespo (assisted draft) | T-REL-03: §9.3 the release workflow verifies its checksums and both attestations of every package before it creates the draft release |
| 1.98 | 2026-11-19 | E. Crespo (assisted draft) | Delta `2026-11-sandbox-linux` (T-HRD-15, ratified 2026-11-20): §3.2 and §5.2 the `sandbox` module; §5.3f a hosted agent's profile — nothing of the repository's `.git` — the helper, the degraded mode and `[sandbox]`; the worktree engine names the common directory and reads no replacement object |
| 1.99 | 2026-11-19 | E. Crespo (assisted draft) | Delta `2026-11-sandbox-macos` (T-HRD-16, ratified 2026-11-20): §5.3f the macOS adapter, `sandbox-exec` with a rendered profile |
| 1.100 | 2026-11-19 | E. Crespo (assisted draft) | Delta `2026-11-libffi-load` (T-HRD-18, ratified 2026-11-20): §9.3 on macOS and Windows the daemon loads only a libffi whose bytes it has checked, through a patched copy of the binding |
| 1.101 | 2026-11-19 | E. Crespo (assisted draft) | Delta `2026-11-full-auto-sandbox` (T-HRD-17, ratified 2026-11-20): §5.3 `full-auto`'s boundary is the kernel's where the sandbox enforces; §5.3f a `full-auto` thread's shell is confined, on the turn's own mode or the thread's record, the profile's read entries, the `ShellConfiner` port |
| 1.102 | 2026-11-20 | E. Crespo (assisted draft) | Delta `2026-11-hosted-terminal-sandbox` (T-HRD-21, ratified 2026-11-20): §5.3 and §5.3f a hosted thread's terminals are confined under `full-auto`, each with a directory of its own |
| 1.103 | 2026-11-20 | E. Crespo (assisted draft) | Delta `2026-11-model-relay` (T-HRD-20 piece a, approved): §5.3f a profile's network, on Linux and macOS, and its limits |
| 1.104 | 2026-11-20 | E. Crespo (assisted draft) | Delta `2026-11-write-root-anchor` (T-HRD-22, proposed): §5.3 and §5.3f, a file inside the write root is written and read from the write root, so a directory replaced by a link after the decision does not lead out of it |
| 1.105 | 2026-11-20 | E. Crespo (assisted draft) | Delta `2026-11-model-relay` (T-HRD-20 piece a2): §5.3f, a process that may bind listens through a supervisor, on the loopback and its ports only |
| 1.106 | 2026-11-21 | E. Crespo (assisted draft) | Delta `2026-11-model-relay` (T-HRD-20 piece a2), measured on the macOS runner: §5.3f, macOS cannot enforce the rule on listening; the limit, accepted by the Tech Lead, is measured |
| 1.107 | 2026-11-21 | E. Crespo (assisted draft) | Delta `2026-11-model-relay` (T-HRD-20 piece b): §5.3f, the model relay — a loopback listener per thread, its token, the provider's key added, the `egress_log` row written before a request leaves, the answer streamed |
| 1.108 | 2026-11-21 | E. Crespo (assisted draft) | Delta `2026-11-model-relay` (T-HRD-20 piece c): §5.3f, the relay's wiring — the entry's `relay`, two loopback ports, the agent pointed at its relay without its key, the network profile where it is enforced, `network_profile` and `confined` |
| 1.109 | 2026-12-01 | E. Crespo (assisted draft) | Delta `2026-12-acp-permission-coverage` (T-HRD-26): §5.3f — a permission's approval covers what it showed and what its own decision allowed, not every listed location |
| 1.110 | 2026-12-01 | E. Crespo (assisted draft) | T-HRD-28 (delta `2026-11-security-audit`, lead L05): §5.3c — the git context reaches no remote (`GIT_ALLOW_PROTOCOL=none`, which a repository's `protocol.<name>.allow` cannot override, plus `GIT_NO_LAZY_FETCH` and `protocol.allow=never`), never fetches a partial clone's missing blob, and drops the daemon's own `GIT_*` variables; the leaf `internal/gitenv` shared with the worktree engine's reads |
| 1.111 | 2026-12-01 | E. Crespo (assisted draft) | T-HRD-29 (delta `2026-11-security-audit`, lead L06): §5.2 `worktrees` — no hook or fsmonitor runs from the worktree while it is read or snapshotted (hooks at the null device by an absolute path, fsmonitor off); the landing commit still runs the user's, and landing reviewed hook files is an open question |
| 1.112 | 2026-12-01 | E. Crespo (assisted draft) | T-HRD-24 (delta `2026-11-security-audit`, lead L01, addendum A): §5.3 — the destructive floor matches a flag in its program's canonical spelling: long-option prefixes spelled out, a Go-flag program's `--x` and `-x=true` read as `-x`, and rule bundles' patterns read that canonical string; `git push`'s `-f` in a short-option cluster, helm's `del`/`un` and `volume remove` added to the built-in list |
| 1.113 | 2026-12-01 | E. Crespo (assisted draft) | T-HRD-25 (delta `2026-11-security-audit`, lead L02, addendum B): §5.3 — the destructive floor reads each comment again as zsh without `interactive_comments` would, a thread's zsh turns that option on, and a single-quoted string ending in a backslash asks for fish, and fish's `and`/`or`/`not` and zsh's `-`/`repeat` are wrappers |
| 1.114 | 2026-12-01 | E. Crespo (assisted draft) | T-HRD-30 (delta `2026-11-security-audit`, lead L07, addendum C): §5.3 sandbox — an agent whose directory or `[sandbox] write` holds or lies inside a `.git` (directory, file or link) found walking up from it, or holds a repository below it, is not launched |
| 1.115 | 2026-12-01 | E. Crespo (assisted draft) | Delta `2026-12-local-rules-add-only` (T-HRD-27): §4 *Layers* — a local override adds and never removes a built-in or bundled rule; DD-016 — only a signed bundle may, and `umbral_config` is reserved; §5.3 — a write into Umbral's configuration directory is a destructive floor |
| 1.116 | 2026-12-01 | E. Crespo (assisted draft) | T-HRD-32 (delta `2026-11-security-audit`, lead L09, addendum D): §5.3b — a `fetch_url` that fails once its request is made is a tainted error |
| 1.117 | 2026-12-01 | E. Crespo (assisted draft) | T-HRD-36 (delta `2026-11-security-audit`, lead L13, addendum H): §5.3 — a thread's exited shell is an agent's terminal while its POSIX session holds a live process, on Linux |
| 1.118 | 2026-12-01 | E. Crespo (assisted draft) | T-HRD-38 (delta `2026-11-security-audit`, lead L15, addendum I): §5.3e — the block list's commands and the status line are drawn as one sanitized line, the commands cut by runes; §9.4 — `umb block last` prints a block's command and cwd escaped |
| 1.119 | 2026-12-01 | E. Crespo (assisted draft) | Delta `2026-12-layout-env-consent` (T-HRD-34): §9.4 — `umb layout apply --with-env` |
| 1.120 | 2026-12-01 | E. Crespo (assisted draft) | Delta `2026-12-mcp-trust-pin` (T-HRD-31): §5.3's destructive list gains `umb_mcp_trust`; §9.4 `umb mcp trust` |
| 1.121 | 2026-12-01 | E. Crespo (assisted draft) | Delta `2026-12-mcp-trust-pin` decision 7 (T-HRD-39): §5.3e — the extensions view marks held tools, and ctrl+w / ctrl+v trust a server from the agent panel, pinned to the digest the frame drew whole in cells, re-armed by ctrl+w after a refused trust |
| 1.122 | 2026-12-01 | E. Crespo (assisted draft) | Delta `2026-12-mcp-trust-pin` decision 7 (T-HRD-40): §5.3h — the desktop's MCP tab, `Bridge.McpTools` and `Bridge.TrustMcp`, a digest the bridge recorded and the page drew; `desktop.Methods` gains `mcp.server.list` only; the xvfb smoke trusts a held fake MCP server from the tab |
| 1.123 | 2026-12-02 | E. Crespo (assisted draft) | T-HRD-41 (delta `2026-11-security-audit`, addendum J): §5.2 `worktrees`, §5.3h and §9.4 — `worktree.diff` and `worktree.reject_hunks` warn on added or modified files under `core.hooksPath` or named by `core.fsmonitor` inside the repository; `umb worktree diff`/`merge` and the desktop's Worktrees review show the warning |
| 1.124 | 2026-12-02 | E. Crespo (assisted draft) | Ratifies delta `2026-12-distribution-packages` (`T-PKG-09` … `T-PKG-15`): §9 and §9.3 — 0.1.0 multi-platform packages (Debian/Ubuntu `.deb`, Fedora `.rpm`, Flatpak, Snap, AppImage, Windows `.exe`, macOS `.dmg`), glibc baseline, and CLI/TUI (`umbral`) vs. Desktop (`umbral-desktop`) separation on Linux and macOS |
| 1.125 | 2026-12-03 | E. Crespo (assisted draft) | Folds ratified delta `2026-12-desktop-fyne` (`ADR-0003`, `T-FYN-01` … `T-FYN-08`): §5.2, §5.3h, and §9.3 — replaces Wails v3 / GTK 4 / WebKitGTK 6.0 with pure-Go Fyne v2 (`cmd/umbral-desktop/fyneapp`), `fyne.Do` marshaling, native VT widget, headless `fyne/v2/test` suite, X11 `XSetClassHint` + Wayland `app_id`, and Debian 12 OpenGL container |
| 1.126 | 2026-12-04 | E. Crespo (assisted draft) | Folds approved delta `2026-12-providers-oauth` (`T-PRV-01` … `T-PRV-07`): §5.1 — native `anthropic`, `openai`, `google`, and `xai` adapters with `AuthTransport`, `[providers.oauth]` (`google`, `openrouter`, `custom` PKCE + Device Code), OS keyring R/W, daemon `AuthService` with single-flight refresh, `egress_log` + `offline` guard, `userOnly` `auth.*`/`provider.test`/`config.reload` RPCs, and `umb auth`/`provider`/`model`/`config reload` |
| 1.127 | 2026-12-04 | E. Crespo (assisted draft) | Folds approved delta `2026-12-acp-agents-auth-ui` (`T-AUI-01` … `T-AUI-06`): §5.3f — built-in ACP manifests for `claude-code`, `codex`, `gemini-cli`, and `grok` with `RelayEnv` single-port confinement, `grok` detection, and multi-provider/OAuth Model Relay (`x-api-key`, `x-goog-api-key`, Bearer, `AuthService.Token`); §5.3h — typed `*desktop.Bridge` auth methods and Fyne Desktop `Providers` tab; §5.3e — Bubble Tea TUI `alt+p` Providers & Auth view |
| 1.128 | 2026-12-04 | E. Crespo (assisted draft) | Approved SDD package `2026-12-loop-harness-evals` (phases H1–H4): adds DD-018 (Composable Agent Harness & Four-Loop Stack), DD-019 (Local-First Trajectory Store & Go `agentevals` Engine), and §5.2 dependency boundaries for `harness`, `traces`, `evals`, and `triggers` |
| 1.129 | 2026-12-05 | E. Crespo (assisted draft) | Approved SDD package `2026-12-f3-platform` (Phase F3 Platform): adds DD-020 (Background Agents Queue & Worktree Isolation), DD-021 (MCP Server & ACP Server), DD-022 (Pure-Go `wazero` WASM Plugin Sandbox), and §5.2 boundaries for `background`, `mcpserver`, `acpserver`, and `wasm` |
| 1.130 | 2026-12-05 | E. Crespo (assisted draft) | Approved delta `2026-12-post-quantum-crypto` (`T-PQC-01` … `T-PQC-04`): adds DD-023 (hybrid TLS `X25519MLKEM768`, hybrid `Ed25519 + ML-DSA-65` FIPS 204 offline signatures, `sha256:`/`sha3-256:`/`sha3-512:` algorithm-agile digests, and `X25519 + ML-KEM-768` + AES-256-GCM sealed envelope) and `.go-arch-lint.yml` `mldsa65` allowance for `security-domain` |
| 1.131 | 2026-12-05 | E. Crespo (assisted draft) | Approved delta `2026-12-home-cwd-and-state-floor` (`T-HRD-42`): adds DD-024 (protected-write floor for daemon data/runtime and `$HOME/.ssh`/`$HOME/.gnupg`, Linux `/proc/<pid>/cwd` live PTY fallback, native-vs-MCP prompt clarity, and Desktop CWD + thread mode controls) |
| 1.132 | 2026-12-06 | E. Crespo (assisted draft) | Approved delta `2026-12-security-audit-pass2` (`T-HRD-43` … `T-HRD-55`): adds DD-025 covering all remaining 13 deferred surfaces of the 2026-11-30 security audit in High, Medium, and Low phases |
| 1.133 | 2026-12-07 | E. Crespo (assisted draft) | Approved delta `2026-12-multiarch-packaging` (`T-PKG-16` … `T-PKG-19`): adds DD-033 and updates §9 for native multi-architecture packaging across Linux `arm64`, macOS Intel `amd64`, and Windows `arm64` (22 attested release packages) |
| 1.134 | 2026-12-08 | E. Crespo (assisted draft) | Approved delta `2026-12-desktop-auto-cwd-and-ux-polish`: refines DD-024 — `umbral-desktop` `Threads` list removes upfront `CWD:` input in favor of automatic resolution (SSH remote CWD → existing `workspace_context` folder → existing pane CWD → `$HOME`) + `+ Add Context`; inherited pane restore/tab/split falls back to `$HOME` on `os.ErrNotExist`; `internal/client` autostart fails fast on early `umbrald` exit and surfaces `umbrald.log` diagnostics |
| 1.135 | 2026-12-11 | E. Crespo (assisted draft) | Approved delta `2026-12-rebrand-umbral-code` (`T-RBD-01`): adds DD-034 — renames `cmd/umbral-tui` (`umbral-tui`) to `cmd/umbral-code` (`umbral-code`, product name **Umbral Code**) across code, TUI chrome, CI, and all 8 packagers while keeping `client_kind: "tui"` on the JSON-RPC v1 wire (`REQ-TUI-009`) |
| 1.136 | 2026-12-11 | E. Crespo (assisted draft) | Approved delta `2026-12-terminal-palette-and-osc-protocols` (`T-TUX-01` … `T-TUX-06`): adds DD-035 — native OSC 7501 (`osc:7501`) and OSC 9;4 (`Pane.progress_state`/`progress_percent`, API v1.77), Desktop & Umbral Code Command Palettes, Desktop scrollback search + OSC 133 jump-to-prompt + safe close confirmation, and Umbral Code 1-key failed-block attach + OSC tab badges (`REQ-INT-007`, `REQ-INT-008`, `REQ-DSK-012` … `REQ-DSK-014`, `REQ-TUI-010`, `REQ-TUI-011`) |
| 1.137 | 2026-12-11 | E. Crespo (assisted draft) | Approved delta `2026-12-activity-mode-and-port-forwarding` (`T-TUX-07` … `T-TUX-12`): adds DD-036 — Activity Mode in Desktop & Umbral Code, read-only local listening TCP port scanner (`Pane.listening_ports`), localhost-only SSH port forwarding (`ssh.forward.*`, `umb forward`, API v1.78), Desktop port badges, Drag & Drop, and Terminal Inspector modal (`REQ-DSK-015`, `REQ-TUI-012`, `REQ-RMT-010`, `REQ-RMT-011`, `REQ-DSK-016`) |
| 1.138 | 2026-12-11 | E. Crespo (assisted draft) | Approved delta `2026-12-context-usage-inspector` (`T-TUX-13`): adds DD-037 — read-only `thread.context` API (v1.79 §5.60) and visual Context Usage grid & category/file breakdown in `umb thread context`, `umbral-code` (`/context`, `Alt+C`), and `umbral-desktop` (`/context`, `Context` button, Command Palette) (`REQ-CTX-008`) |
| 1.139 | 2026-12-11 | E. Crespo (assisted draft) | Approved delta `2026-12-multi-agent-hooks-worktrees` (`T-AGH-01` … `T-AGH-14`): adds DD-038 (hexagonal `internal/agentdefs` + embedded `assets/agents` + heterogeneous multi-provider orchestrator/subagent routing), DD-039 (hexagonal `internal/hooks` + SHA-256 trust pinning + `HookMiddleware` subordinate to `PolicyDecision` + subagent worktree isolation & `.worktreeinclude`), and §5.2 dependency boundaries |
| 1.140 | 2026-12-12 | E. Crespo (assisted draft) | Approved delta `2026-12-semantic-index` (`T-IDX-01` … `T-IDX-09`, closes `Q-F2-07`): adds DD-040 (100% pure-Go hexagonal `internal/semindex`, migration `0021`, `llmgw.Router.Embed` local-first, FTS5 + unit `float32` cosine RRF, confined `semantic_search` tool, API v1.81 §5.63, CLI/Code/Desktop UI) and §5.2 `semindex` dependency boundaries |
| 1.141 | 2026-12-12 | E. Crespo (assisted draft) | Approved delta `2026-12-settings-and-onboarding` (`T-CFG-04` … `T-CFG-12`): adds DD-041 (lossless comment-preserving `SaveSettingsPatch` & schema-validated secret-rejecting `SaveModelsPatch`, `[onboarding]` state, API v1.82 §5.64 `userOnly` RPCs + `config.updated`, loopback Ollama probe, OS Keyring-only keys, auto-snapshots, live vs. restart disclosure, full Settings UI & 5-step Onboarding Wizard in Desktop, Umbral Code, and `umb` CLI) |
| 1.142 | 2026-12-13 | E. Crespo (assisted draft) | Approved delta `2026-12-desktop-terminal-tabs-splits-and-thread-bindings` (`T-MTB-01` … `T-MTB-10`): adds DD-042 (`pane.resize`, migration `0022_thread_panes.sql`, 1:N `thread_panes`, `pinned`, dynamic auto-title, `thread.delete`, confined `read_pane`, Desktop horizontal `TerminalTabBar`, compact Workspaces rail, H/V splits, chronological thread grouping + `⋮` actions, and Live Agent Terminal split viewer over `Thread.AgentSessionID`) |
| 1.143 | 2026-12-13 | E. Crespo (assisted draft) | Approved delta `2026-12-rich-chat-media-and-artifacts` (`T-RCM-01` … `T-RCM-10`): adds DD-043 (Markdown chat rendering, chat history image thumbnails & lightbox, magic-byte-validated `audio`/`video` attachments, `MediaPart` → `fantasy.FilePart` with capability disclosure, zero-CGo voice-note recording & inline audio/video playback, migration `0023_thread_artifacts.sql`, confined `publish_artifact` tool, API v1.84 §5.66, Desktop `Artifacts (N)` tray/cards, and `umb thread artifacts` CLI parity) |
