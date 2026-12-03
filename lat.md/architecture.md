# Architecture

Why the daemon is shaped the way it is. The normative text lives in `specs/`; these sections only record the reasoning an agent needs before touching a boundary.

## Thin clients, daemon owns state

Anything that survives closing a window lives in `umbrald`; clients render bytes and send input (DD-001).

A TUI, the `umb` CLI and the future desktop app therefore never hold authoritative state, and a fix that stores state in a client is a design violation even when it works.

## Enforced module boundaries

Every module under `internal/` splits into `domain`, `ports` and `adapters`, and `.go-arch-lint.yml` enforces the Tech Design §5.2 rules on every CI run.

`scripts/arch_selftest.sh` injects a forbidden import and asserts it is rejected, because a misconfigured rules file passes silently. Only `cmd/umbrald` wires modules together.

## Bus instead of imports

`sessions` and `llmgw` may never import `agents`, so they talk through the typed pub/sub in [[internal/bus/bus.go#Bus]].

The bus drops events for a subscriber that falls behind and counts the loss rather than blocking ([[internal/bus/bus.go#Bus#Publish]]): a stalled TUI must never stall the goroutine draining a PTY.

## Wire format stays in api

Only `internal/api` knows JSON-RPC; modules return sentinel errors and [[internal/api/errors.go#toWire]] maps them to codes.

A handler returning a numeric code has leaked the protocol into the domain. Only `INTERNAL_ERROR` carries a trace id, and its message is replaced so internals never reach a client.

## Persist before notifying

The agent runtime writes to SQLite in the turn's own goroutine before publishing on the bus (DD-007), so a client never sees an event the store cannot replay.

## Notifications reach one client

[[internal/notify/notify.go#Service]] is a sink: it normalizes, rate-limits per source and hands the result to one client through a `Deliverer` that [[internal/api/notifications.go#Server#DeliverForeground]] implements (delta `2026-10-notifications`).

Only the foreground client — the `tui` or `desktop` connection that last sent a request — is told, so two open windows do not notify twice and a CLI never receives one. A request counts against its source even when nobody receives it, so a hook looping with no TUI open cannot burst the moment one connects.

An external `pane.report_state` raises a notification only when it makes the pane `blocked`, or changes which source decides a blocked pane ([[internal/integrations/integrations.go#Service#blockedNotice]]). It is raised under the reporter's own source, so a chatty hook spends its own budget, and a repeated or stale `blocked` stays silent.

Delivery never waits on a client: the sink and `integrations` call out only after releasing their locks, and each interactive connection drains a small queue with its own writer ([[internal/api/notifications.go#conn#writePosted]]). A TUI that stops reading costs a `no_client` answer instead of stalling every other source.

The daemon's own components notify under the reserved `umbral:` prefix through [[internal/notify/notify.go#Service#ShowOwn]], with the same normalization and per-source limit; a client claiming that prefix is refused, so it cannot spend a daemon component's budget.

A hook raises one with `umb notify` ([[cmd/umb/notify.go#cmdNotify]]), which exits 0 even when the notification was not shown: `rate_limited` or `no_client` is an answer about the user, not a failure of the hook.

## Explaining a decision uses the turn's engine

[[internal/security/explain.go#Explainer#Explain]] answers `policy.explain` by calling the same `Decide` a turn calls, with the thread's mode, rules and write root (delta `2026-10-policy-explain`).

A second implementation could drift from the real policy and explain decisions the daemon never makes. For the same reason the explainer refuses a risk the registered tool does not declare, shapes a file target with the built-ins' own [[internal/tools/adapters/builtin/builtin.go#PolicyPath]], and shares one [[cmd/umbrald/policy.go#isRepo]] with the runtime. A thread's directory, write root and effective mode come from [[internal/agents/runtime.go#TurnPlace]], so a thread in its worktree is explained with the worktree's, and a thread in `full-auto` under `full-auto`, as its turn runs.

## One rule set for every decision and redaction

[[cmd/umbrald/rules.go#loadRules]] builds the rules in force once at start: the built-in ones with the files of `rules/` beside `config.toml` on top (delta `2026-10-rule-overrides`).

Layers stack in [[internal/security/domain/ruleset.go#Layer]]: local entries run first and the base is kept whole, so an entry with a base rule's name applies beside it and no unsigned file can remove or disable a built-in or bundled rule (delta `2026-12-local-rules-add-only`); between local files a later entry replaces an earlier one of the same name. The base is the built-in set, or a verified bundle that replaces it whole. [[cmd/umbrald/rules.go#loadRules]] also hands [[internal/security/adapters/rules/active.go#NewActive]] the directory holding `config.toml`, resolved, and every WriteFS action into it asks at the destructive step as [[internal/security/domain/policy.go#UmbralConfig]], in every mode. An invalid file is skipped whole with a warning naming it.

The agent runtime and `policy.explain` read the policy from the same [[internal/security/adapters/rules/active.go#Active]], and every redaction reads its redactor, so an explanation cannot describe a policy the daemon does not apply. [[internal/security/adapters/rules/active.go#Active#SetBase]] swaps that base and keeps the local layer on top.

The opt-in fetch in [[internal/security/adapters/rules/fetch.go#Fetcher]] writes every request, and every redirect hop, to `egress_log` before sending it, refuses a configured URL the redactor would change, and hands what it fetched to the bundle manager, never applying it itself.

### Signed bundles and recovery

[[internal/security/rules.go#Rules]] decides what a fetched bundle does, and is the only place that changes the active set's base (delta `2026-10-signed-rule-bundles`).

[[internal/security/rules.go#Rules#Offer]] verifies with [[internal/security/domain/bundle.go#VerifyBundle]] against the trust store, refuses a downgrade, and remembers a rejected digest so it is never retried. The rejection, its count and an `umbral-rules:rejected:<reason>` egress row are one transaction, written before the metric and the bus event, as DD-007 asks. A verified bundle is stored with its bytes before the base changes, so a restart reloads exactly what was applied and checks it against its digest. The version floor is the higher of the active version and the highest ever applied, so a reset cannot be undone by replaying an older signed bundle; only a revocation lowers it, because a stolen key's huge version must not lock legitimate bundles out.

A rejection also reaches a person: [[cmd/umbrald/notify.go#notifyRuleRejections]] turns each `rules.update_rejected` into a notification under the daemon's own `umbral:rules` source through [[internal/notify/notify.go#Service#ShowOwn]], subscribed before the manager starts so the first check's verdict is not lost.

Updates fail closed after three consecutive rejections, or when the trust store ends up without a valid key once it has held one; only [[internal/security/rules.go#Rules#AddKey]] reopens them, never the embedded seed, so a compromised build cannot silently restart updates the user stopped. [[internal/security/rules.go#Rules#Rollback]] and [[internal/security/rules.go#Rules#Reset]] need no key and no network, because losing the signing key must degrade the update channel and never the product; each remembers the digest it left so the next check does not undo it.

The trust store starts from the seed built into the binary: [[internal/security/adapters/rules/trustseed/seed.go#Load]] parses [[internal/security/adapters/rules/trustseed/seed.json]], which carries the project's first signing key, labelled 2026a, and no revoked one. [[internal/security/adapters/rules/trustseed/seed_test.go#TestTheEmbeddedSeedCarriesTheProjectKey_REQ_SEC_011]] holds that key, the `.pub` file beside it and the fingerprint the README publishes together. [[cmd/umbrald/rules.go#startRulesWithSeed]] takes the seed as an argument, so a test of a store that starts with no key passes an empty one.

The operator reaches the manager through `rules.*` in [[internal/api/rules.go]] and `umb rules` in [[cmd/umb/rules.go#cmdRules]]. Adding or rotating a key needs `--confirm` with the key's fingerprint typed back; without it the CLI prints the fingerprint and calls nothing, which is REQ-SEC-014's explicit confirmation. [[tools/rulesign/main.go]] signs and verifies bundles with the same domain function the daemon uses, so a bundle the tool accepts is one the daemon accepts.

Storage goes through the `RuleStore` port, implemented over migration 0006 by [[internal/security/adapters/rules/store.go#Store]], which keeps `cmd/umbrald` the only place that wires SQLite to the manager.

## The destructive floor reads a line as bash does

A command is matched against the destructive patterns after bash's own parser has read it, so quotes and separators cannot hide a program; what the line does not show asks (delta `2026-10-shell-parser`).

[[internal/security/domain/policy_destructive.go#MatchDestructive]] walks every simple command the `mvdan.cc/sh/v3/syntax` parser finds, inside substitutions too, drops wrappers and launchers such as `setsid` and `systemd-run` (reading a flag their table lacks both ways), and reads a script handed to a shell, `eval`, `watch`, `ssh`, `trap`, `su -c` or a here-document as a line of its own; an interpreter's inline program, or the one it reads from a here-document, is scanned with the old separator split, and flag values that run a command — ssh's `-o ProxyCommand`, strace's `-o '|cmd'` — are read as scripts, short-flag clusters letter by letter via [[internal/security/domain/policy_destructive.go#normaliser#wrapperFlag]]. Each simple command is matched with its flags spelled as the program reads them ([[internal/security/domain/policy_destructive.go#canonicalFlags]]): a prefix of a long option the patterns name is spelled out, and terraform's Go flags take their single-dash form. A line is also read as the thread's shell may read it where it parts from bash: each comment again with its `#` as a word ([[internal/security/domain/policy_destructive.go#zshWithoutComments]]), as zsh without `interactive_comments` does, and a single-quoted string ending in a backslash, which fish continues, asks; fish's `and`/`or`/`not` and zsh's `-` and `repeat N` are read as wrappers. With no pattern matching, [[internal/security/domain/policy_destructive.go#UnknownDynamicWord]], [[internal/security/domain/policy_destructive.go#UnknownStdinScript]] or [[internal/security/domain/policy_destructive.go#UnknownUnparseable]] still asks and names the reason in the trace; arithmetic, history expansion, prompt variables and `tmux`/`screen` count as dynamic, output redirections count on any statement, and [[internal/security/domain/ruleset.go#ParseRules]] keeps those three names out of rule files. It is the one domain package allowed a vendor, which `.go-arch-lint.yml` grants to `security-domain` alone. Both `run_command` and an ACP `execute` permission are decided through it.

## Waits are inventoried and stalls only inform

Every wait is registered before it subscribes, so a leaking script hits the 32-per-connection limit as an error, never a dropped connection; a stall is announced, never acted on (DD-017).

[[internal/waits/waits.go#Service]] admits a wait under its connection's count and a `wt_` id from [[internal/store/ids.go#PrefixWait]] before it costs a bus subscription, and [[internal/waits/waits.go#Service#Cancel]] ends only the waiter: the turn, command or pane it watched goes on.

Stall detection sits in the agent runtime because it already sees every event of its turns. [[internal/agents/stall.go#Runtime#observe]] runs inside `publish`, before the lossy bus, so backpressure cannot erase activity. [[internal/agents/stall.go#Runtime#watchStalls]] marks a turn idle past its window once and never cancels it, because a local model may take minutes; a turn awaiting approval is waiting for the user and never stalls, whatever its pane writes meanwhile, and neither does a turn held for a slot or waiting for its provider (see the parallel-turns section below). The window is the local one whenever [[internal/llmgw/router.go#Router#Local]] finds a local candidate.

`sessions` and `agents` cannot import each other, so [[cmd/umbrald/stall.go#followThreadOutput]] turns the output of a thread's own session into [[internal/agents/stall.go#Runtime#NoteOutput]].

External reporters are limited in [[internal/integrations/rate.go#Service#overRate]]: 10 kept reports per source per sliding second, state and metadata together, checked after validation and the pane's resolution so an unknown or agent-owned pane still answers its error. The excess answers like a kept report so a hook never fails for being chatty, and only written reports use up the window ([[internal/integrations/rate.go#Service#kept]]), so a flooding source is heard again as soon as it slows down.

## Skills are text, installed exactly as inspected

A skill is a directory of text for Umbral's own agent; the store copies it and executes nothing, and installs only the bundle whose digest the user saw (delta `2026-10-skill-store`).

[[internal/context/domain/skill.go#BundleBuilder]] enforces the per-file, per-bundle and entry limits as each entry is read, so a tarball bomb stops at the first byte over, and [[internal/context/domain/skill.go#IsRemoteSource]] refuses a URL or remote before any path is resolved: network material must be signed (Art. 5), and nothing signs skills yet.

[[internal/context/domain/skill.go#Digest]] covers file paths, sizes and contents only, so a directory and its tarball give the same digest and `skill.install` can refuse a bundle that changed after `skill.inspect`.

[[internal/context/adapters/skills/skills.go#Service]] writes through a staging directory renamed into place inside the row's transaction, with modes forced to `0644`/`0755`; [[internal/context/adapters/skills/skills.go#Service#Recover]] runs at start, from [[cmd/umbrald/skills.go#newSkills]], and removes every directory no row records — names starting with `.` cannot be skills, so staging and set-aside copies are covered by that one rule.

Because that sweep deletes, the store first claims its directory with a `.umbral-skills` marker and refuses a non-empty one without it. A replace interrupted between its renames is settled by digest: the copy at the skill's name stays only if it matches the row, else the set-aside copy comes back.

The user reaches the store through `umb skill` in [[cmd/umb/skill.go#cmdSkill]]. Install inspects, shows the manifest and installs exactly that digest, only after a `y` on a terminal or `--yes` ([[cmd/umb/skill.go#confirmInstall]]). [[cmd/umb/skill.go#sourcePath]] leaves a remote source unresolved so the daemon's refusal sees it as typed, and [[cmd/umb/skill.go#printable]] escapes every control rune of the bundle's own text, so the manifest a user confirms cannot hide a file.

The agent sees skills through [[internal/context/adapters/skills/skills.go#Service#Catalog]], read for every turn so a change reaches the next one: names and the start of each description, never a body (delta `2026-10-skill-catalog`). [[internal/context/domain/skill.go#Catalog]] folds each description to one line, because a bundle's text could otherwise open a fake section of the system prompt. The prompt then lists the entries inside one `<skills>` block, after a preamble naming them third-party text, not instructions; [[internal/context/domain/prompt.go#escapeEntry]] writes their `&`, `<` and `>` as entities, so no description can close the block. The agent reads a body only through [[internal/tools/adapters/builtin/skill.go#skillLoad]], whose every result taints the turn, so a skill's instructions cannot run a command without the user's approval. [[internal/context/adapters/skills/skills.go#Service#ReadSkill]] reads the stored copy once, checks it against the installed digest and serves the file from that same read, so a copy edited after install is refused rather than served. `umb skill install|enable|remove`, `umb mcp add|remove|trust`, `umb remote add|remove` and `umb rules` key changes, `rollback` and `reset` are destructive patterns in [[internal/security/domain/policy_destructive.go#DefaultDestructivePatterns]], so the agent cannot install what instructs it.

## MCP servers from the CLI are untrusted, and the panel shows what the agent reaches

`umb mcp add` always sends `trust: "untrusted"` and takes secrets only as references; the agent panel lists MCP servers and skills and each turn's use of them.

### Only a trusted server's tools reach the model, pinned to their digest

An untrusted server's tools are held, listed and never registered, until the user trusts the digest of what they were shown; a changed listing untrusts the server (T-HRD-31).

[[internal/mcp/manager.go#Manager#Add]] always stores a server untrusted. At each connection [[internal/mcp/manager.go#Manager#connect]] computes [[internal/mcp/domain/server.go#ToolsDigest]] over every tool's name, description and input schema. A trusted server whose digest differs from its stored `trusted_digest` is stored untrusted before anything is offered. [[internal/mcp/manager.go#Manager#offer]] hands the registry the tools only when the server is trusted and the digests match, and otherwise records them as `held`. [[internal/mcp/manager.go#Manager#Call]] refuses an untrusted server's tools as well. A held server publishes [[internal/mcp/ports/ports.go#TrustRequired]], which [[cmd/umbrald/notify.go#notifyMcpTrust]] shows the user under `umbral:mcp`. [[internal/mcp/manager.go#Manager#Tools]] serves `mcp.server.tools`, and [[internal/mcp/manager.go#Manager#Trust]] serves `mcp.server.trust`, accepting only the current digest. `mcp.server.trust` is `userOnly` in [[internal/api/mcp.go#mcpMethods]], and [[cmd/umb/mcp.go#mcpTrust]] shows the tools escaped before confirming. Each server's `trustMu` serialises the step from listing to offer in `connect`, `Trust`, [[internal/mcp/manager.go#Manager#lost]] and [[internal/mcp/manager.go#Manager#Remove]]'s mark, so a trust always pins the live session's listing and never re-offers a removed server's tools. Migration `0012_mcp_trust_digest` adds the column and untrusts every server trusted before it.

The TUI's agent panel trusts too (T-HRD-39). [[internal/tui/agent.go#Model#extensionLines]] marks a server with held tools instead of drawing its last error. In agent mode ctrl+w runs [[internal/tui/mcptrust.go#Model#nextHeldServer]], which reads the listing into the panel's body. ctrl+v (a press, not a repeat) runs [[internal/tui/mcptrust.go#Model#trustShown]], which sends the digest the last frame drew. [[internal/tui/mcptrust.go#Model#fitTrustLines]] records that digest, and the trust goes only when the frame drew every tool within the panel's cells. A `CONFLICT` trusts nothing, and [[internal/tui/mcptrust.go#Model#mcpTrusted]] reads the listing again, disarmed until ctrl+w shows it afresh.

The desktop's MCP tab trusts the same way (T-HRD-40). [[internal/desktop/mcp.go#Bridge#McpTools]] hands the page a server's tools with control and format characters removed by [[internal/desktop/mcp.go#printable]], and records their digest in a [[internal/desktop/mcp.go#trustBook]]. [[internal/desktop/mcp.go#Bridge#TrustMcp]] takes back the digest the page drew and trusts it only when it is the one last handed. Every attempt consumes it, so tools read again after the ones on screen are never trusted with either digest. The page's generic `Call` lists servers only ([[internal/desktop/bridge.go#Methods]]).

[[cmd/umb/mcp.go#cmdMcp]] has no trust flag, and [[internal/api/mcp.go#handleMcpAdd]] refuses any other `trust` from a `cli` connection, so neither a copied script nor raw JSON-RPC can add a trusted server. [[cmd/umb/mcp.go#takeEnv]] removes every `--env` before Go's flag parser runs, because that parser quotes a refused value in its error and the value may be the secret; only `keyring:` and `env:` references pass. The `cli` client kind may call `mcp.server.*` ([[internal/api/mcp.go#mcpMethods]]).

The panel never patches its lists from a notification: `mcp.server_state` and `skill.changed` make it list again ([[internal/tui/commands.go#Model#loadServersCmd]]), relying on persist-before-notify, and opening the panel lists too because removing a server publishes nothing. [[internal/tui/agent.go#Model#extensionLines]] draws the two lists, each made one line per item and capped at two rows by [[internal/tui/agent.go#wrapItems]] so remote text cannot break the layout. A turn's `mcp_*` calls that reached the server and its successful `skill_load` names are summed into one row at its end.

## Outside text taints the turn, failures included

A tool result from outside the user's control — a fetched page, an MCP server's answer, a loaded skill — taints its turn, so Exec and Network ask after it (REQ-SEC-006), and so does a failure whose text came from there.

[[internal/tools/domain/tool.go#TaintedError]] marks such a failure: [[internal/tools/adapters/builtin/fetch.go#fetchURL#Run]] wraps every error of the request and of reading its body with [[internal/tools/domain/tool.go#Taint]], its text cut at [[internal/tools/adapters/builtin/fetch.go#maxFetchErrorBytes]], since Go's client quotes a redirect hop's URL, which the server chose, and the turn records the call as an error that is tainted ([[internal/tools/domain/tool.go#IsTainted]]). A URL refused before anything is sent is the model's own text and is not (T-HRD-32).

## A pending command is typed as printable text

A command a layout or a restart leaves pending is typed at the prompt with no Enter (REQ-TERM-011), and the line editor acts on a control byte even inside quotes, so no control byte is typed.

[[internal/workspaces/restore.go#quoteForShell]] writes an argument holding a rune [[internal/workspaces/restore.go#typedUnsafe]] names — a control, format or line-separator character — through [[internal/workspaces/restore.go#ansiCQuote]] as `$'…'`, the rune's UTF-8 bytes as `\xHH`, which bash and zsh read as the same word in any locale. The layout is accepted, since `layout.export` writes such a pane, and the restart path renders the same way (T-HRD-33).

A layout's `env` runs as each shell starts, before any Enter, so [[internal/workspaces/service.go#Service#ApplyLayout]] drops it through [[internal/workspaces/domain/layout.go#Node#WithoutEnv]] unless the request carries `apply_env` (`umb layout apply --with-env`), and warns with [[internal/workspaces/domain/layout.go#EnvDroppedWarning]] (T-HRD-34).

## The runtime directory is checked after it is made

Without `XDG_RUNTIME_DIR`, Linux puts the socket and token under a world-writable `/tmp`, so the directory is checked when resolved and again once it exists.

[[internal/config/paths.go#RuntimeDir]] refuses an existing fallback directory that is not the user's own `0700` one. [[internal/config/paths.go#MakePrivateDir]] creates the directory of the lock, socket or token and refuses what is there if it is a link, another user's or writable by every user, for [[internal/config/instancelock.go#AcquireInstanceLock]], [[internal/api/paths.go#LoadOrCreateToken]], the socket's bind, the client's [[internal/client/autostart.go#launchDaemon]] before it opens the daemon's log there, and `--takeover` before it dials the handoff socket (T-HRD-37).

## The embedded provider runs llama.cpp in process

A `yzma` provider serves a GGUF model from inside the daemon, with no server and no socket (REQ-LLM-009, delta `2026-10-yzma-provider`).

[[internal/llmgw/adapters/yzma/yzma.go#Provider]] lists the `<name>.gguf` files of `models_dir` whose first bytes are `GGUF`, never opening a name with a separator or a leading dot, and loads llama.cpp's libraries from `lib_path` on its first call through [[internal/llmgw/adapters/yzma/yzma.go#libLoader]], once per process, since purego cannot unload them. The models are local and text only: tools, a schema, reasoning or vision are `ErrUnsupported`, so the router moves on. One model is resident per provider; another model's call frees it first, `keep_alive` frees it when idle, and [[internal/llmgw/catalog.go#Catalog#Configure]] closes a provider a reload replaces. [[internal/llmgw/adapters/yzma/llama.go#llamaModel#neutralize]] breaks any control token's text in a message, so only the template frames turns; [[internal/llmgw/adapters/yzma/llama.go#llamaModel#generate]] samples from an emptied cache, and the adapter streams only whole characters and refuses a prompt that leaves no room in the window before decoding.

## Discovery stores one model per id

[[internal/llmgw/catalog.go#Catalog#Refresh]] keeps the first entry when a provider lists one id twice, because a request names the model only by that id.

Ollama 0.40 lists a model pulled for two backends twice under one name, with different digests, and Ollama picks the copy when called. The `models` table keys on the id, so passing both to the store failed the whole replace and left the provider with no model at all. The check is in the catalog, since any provider's list can repeat a name, and [[internal/llmgw/adapters/ollama/ollama.go#Provider#Models]] keeps the same first copy for the window that caps `num_ctx`, so the two never describe different copies (delta `2026-10-duplicate-models`).

## A cancelled command's shell is settled before the next one

The thread's shell can keep an interrupt meant for a cancelled command and spend it on the next line, so the next agent command is typed after an empty line.

[[internal/sessions/agent.go#Service#stopAgent]] interrupts the shell again while a cancelled command stays silent, and one interrupt can land after the command ended but before the daemon read the block's close. bash and zsh keep it pending and drop the first byte of the next line they parse: `echo still-here` ran as `cho still-here`. [[internal/sessions/agent.go#Service#signalRun]] marks the session interrupted, and [[internal/sessions/agent.go#Service#runAgent]], which types both a thread's `run_command` and an ACP terminal's line, then types an empty line before the command: the interrupt eats that byte, and the empty line runs nothing (delta `2026-10-agent-pty-settle`).

A thread's `run_command` returns once its block has closed and [[internal/sessions/interact.go#Service#awaitPrompt]] has seen the next prompt, at most [[internal/sessions/interact.go#settleWait]] later unless [[internal/sessions/service.go#Config]]'s `PromptSettle` says otherwise; an ACP terminal's command, never typed into again, is not waited for. The block closes at OSC 133;D and the prompt is ready at 133;B; a `terminal_interact` call decided in between was refused as decided on another terminal ([[internal/sessions/integration/interact_test.go#TestRunCommandReturnsWithTheShellAtItsPrompt_REQ_FTU_003]], delta `2026-11-run-command-prompt`).

The empty line opens no block only because [[shell/bash/umbral.bash]] disarms its DEBUG trap in `__umbral_save_status`, the first hook of `PROMPT_COMMAND`. Armed through the prompt, the trap took a user's own hook (Starship, direnv) for a command, and its phantom block took the agent's claim. [[internal/sessions/service.go#Config]]'s `AgentInterruptEvery` lets a test interrupt every millisecond, which turns the race from rare into routine.

## The agent drives its terminal key by key

`terminal_interact` sends keys to the thread's own PTY, the one `run_command` uses, and is decided on the line the shell would run or on a program's input as text (delta `2026-10-terminal-interact`).

[[internal/tools/adapters/builtin/terminal.go#terminalInteract#Action]] makes `send_keys` an `Exec` and the reads `ReadOnly`, which the registry allows only for a tool whose `Spec.ReadOnlyCalls` is set. At the prompt [[internal/sessions/domain/interact.go#PlanKeys]] accepts text, `backspace` and a final `enter` or `ctrl+c` only and assembles the line across calls, so an `enter` is decided on the whole line exactly as `run_command`'s. With a program in the foreground the keys are rendered as text and added to the program's line since its last enter, so a line split across calls is decided whole; [[internal/security/domain/program_input.go#matchProgramInput]] matches each line against the destructive patterns as written and through the shell parser, since a program that leaves its input unread hands it to the shell, and a line with shell expansion syntax is decided by the parser alone; a stdin script asks, and an unparseable line only when [[internal/security/domain/program_input.go#incompleteLine]] says the shell would join it to the next. [[internal/security/domain/program_input.go#programKey]] reads `space` as a space, `ctrl+m` and `ctrl+j` as line ends and `ctrl+h` as a backspace, a `ctrl+c` or `ctrl+d` between text and more text on one line asks, and the lines are matched joined too, as a shell would read them; any other key but `ctrl+c` and `ctrl+d` asks as [[internal/security/domain/program_input.go#UnknownProgramKey]] on the destructive floor. `DROP TABLE` and `x=rm; $x -rf ~` ask, `SELECT *` does not, and full-auto never runs program input unasked.

Reads never start or replace a shell: [[internal/sessions/interact.go#Service#readPTY]] answers `no_terminal` instead. [[internal/tools/adapters/builtin/terminal.go#terminalInteract#Run]] recomputes the target and refuses one that moved or was decided while the user held the terminal, and [[internal/sessions/interact.go#Service#SendKeys]] checks the decided state again under the session's input lock before writing. Named keys go through the emulator's key encoder, so `up` reaches `vim` as `ESC O A`. A call at the prompt that enters nothing returns once [[internal/sessions/interact.go#Service#awaitAnswer]] sees the shell's output settle, after [[internal/sessions/interact.go#Service#writeKeys]] has released the input lock: a `ctrl+c` sent while the editor had not read the text before it flushed part of the line, and CI ran `cho` for `echo pending`. [[internal/sessions/agent.go#Service#claimPTY]] refuses `run_command` while a program the agent started runs or its typed text sits on the prompt.

The shapes a local model writes are accepted (delta `2026-10-usf2-002-live`): a key may be a string, sent as text with each line end as `enter`, a string of one control character alone is the key [[internal/tools/adapters/builtin/terminal.go#controlKey]] reads it as, and an optional field at its zero value is absent. A `send_keys` carrying a condition waits after typing, and that wait reads only [[internal/sessions/service.go#liveSession#outputAfter]] the `seq` the keys were written after, so a prompt still on the screen cannot answer it; after an `enter` it skips the echoed line (`WaitCondition.SkipEcho`), and a regex matching the empty string waits for [[internal/tools/adapters/builtin/terminal.go#settleIdle]] of quiet instead. A wait that fails after the keys were written still answers with the send — `taken_over` on a take-over, the wait's error in the text otherwise — so the model does not send the keys twice. A wait takes one or more conditions, per [[internal/sessions/domain/interact.go#WaitCondition#Validate]], and ends at the first that holds. Only a thread's terminal keeps that output ([[internal/sessions/service.go#liveSession#keepRecent]]), and [[internal/tools/adapters/builtin/terminal.go#screenText]] opens every screen with who has the keyboard, since a model reads from the top. A tool call Ollama cannot parse, reported before the stream or as an error line in it, is [[internal/llmgw/domain/stream.go#ErrMalformedToolCall]]: [[internal/llmgw/router.go#Router#attempt]] falls back without counting it against the breaker, and [[internal/agents/repair.go#turnRun#unreadableCall]] asks that step again once with [[internal/agents/repair.go#unreadableRepair]] added to the request, never stored, as the model's invalid call.

[[internal/sessions/interact.go#Service#TakeOver]] moves the input to the user under the same lock, after which every call answers `taken_over` and the PTY is never replaced; [[internal/sessions/interact.go#Service#HandBack]] returns it and types nothing: the agent's next write at the prompt starts with `ctrl+e ctrl+u`, which drops what the user left on the line, because a `ctrl+c` lost the race with bash drawing its prompt. [[internal/sessions/interact.go#Service#Release]] hands back what a closing connection held. The TUI binds `ctrl+]` in [[internal/tui/takeover.go#Model#takeOverKey]]: the thread's terminal replaces the agent panel and takes every key but `ctrl+]` and `ctrl+q`.

## A thread's zsh keeps a last line without a newline

zsh's `PROMPT_SP` writes a mark, spaces and a carriage return before each prompt, which erased a last line printed without a newline from what `run_command` returned.

[[internal/sessions/lifecycle.go#Service#umbralEnv]] sets `UMBRAL_AGENT_SESSION=1` only in a session a thread owns, and the name is one a pane never inherits. [[shell/zsh/.zshrc]] reads it after the user's rc, turns `PROMPT_SP` off, and turns it off again in `__umbral_precmd` and `__umbral_preexec`: zsh writes the mark before precmd runs, and preexec runs after every precmd hook, so even a framework hook appended late that sets it every prompt cannot bring the mark back. A user's own zsh pane keeps the option (delta `2026-10-zsh-prompt-sp`).

The same session turns `INTERACTIVE_COMMENTS` on, after the user's rc and again in `__umbral_precmd` — `preexec` runs after the line is parsed, too late for it — so a line reads there as the destructive floor's bash parser reads it, and `true # ; rm -rf x` runs no rm (T-HRD-25).

## Shutdown records every exit before the store closes

[[internal/sessions/service.go#Service#Shutdown]] hangs up every shell and waits, up to [[internal/sessions/service.go#shutdownGrace]] in all, for each session's exit to be persisted.

It used to return at once, so `cmd/umbrald` closed the store while the sessions were still exiting and each logged `persist the session exit: sql: database is closed`. A shell that ignores the hang-up is left to recovery on the next start rather than holding the daemon's exit.

## The agent panel lists the focused workspace's threads

The TUI's panel shows every thread of the daemon's focused workspace and switches between them with up and down; the selected thread is the one viewed, shown and sent to (REQ-ORC-003).

[[internal/tui/adapters/daemon/daemon.go#Daemon#Threads]] reads the focused workspace and the threads from one `session.snapshot`, and [[internal/tui/agent.go#Model#shownThreads]] keeps that workspace's, or with none focused those of none, plus the selected one. [[internal/tui/agent.go#Model#switchTo]] keeps the current [[internal/tui/agent.go#threadView]] and restores the other's, so every thread's transcript survives a switch; [[internal/tui/agent.go#Model#applyAgentEvent]] folds each event into its thread's view and lists again after a turn's end, an attention or focus change, and a queued thread's first event ([[internal/tui/agent_test.go#TestAgentPanelListsEveryThread_REQ_ORC_003]]). [[internal/tui/agent.go#Model#threadsLoaded]] drops a listing older than the applied one by its snapshot `seq`, marks a thread running when the listing does, whoever started its turn, and releases the views of threads no longer listed.

## A newer daemon takes the live panes over

`umbrald --takeover` takes a running daemon's sessions over `handoff.sock` without ending a shell, and the old daemon resumes untouched if any step fails (REQ-HND-001, REQ-HND-002).

[[cmd/umbrald/handoff.go#takeOver]] dials the socket that [[internal/handoff/handoff.go#Listen]] opens at 0600 for one uid. A peer inside an agent's terminal is refused at `hello` by the API's own check, and so is any handoff of a daemon systemd runs ([[cmd/umbrald/handoff.go#serviceManager]]). Both refusals are sent without reading the new daemon's hello, so [[cmd/umbrald/handoff.go#greet]] reads the answer even when its own hello failed with a broken pipe, and reports the refusal. [[cmd/umbrald/handoff.go#giver#give]] answers in named steps: `connect`, `hello`, `quiesce`, `transfer`, `adopt`, `start`, `confirm`. A failure exits 75 naming its step ([[cmd/umbrald/handoff.go#handoffStep]]). The quiesce refuses while a turn runs, before it pauses anything; otherwise [[internal/api/handoff.go#Server#Suspend]] stops accepting and closes the clients, and [[internal/sessions/handoff.go#Service#Freeze]] parks each drain between two reads through a deadline on a pollable duplicate of the master.

The transfer carries the listener, both `flock`s and each session's master, emulator snapshot, sequence number and recorder, plain-text and scanner state. [[internal/handoff/handoff.go#descriptors]] sends duplicates, because `os.File.Fd` would make the shared description blocking and leave the old daemon unable to pause its listener again. [[internal/sessions/handoff.go#Service#Adopt]] rebuilds each session without reading it, watching the shell through a pidfd or `NOTE_EXIT` with its exit code recorded NULL. Only after the old daemon answers `released` to [[cmd/umbrald/handoff.go#taken#confirm]] (or the connection closes, since the old daemon has already let go) does [[internal/sessions/handoff.go#Service#StartAdopted]] start the drains. The new daemon skips recovery, the bootstrap sweep and the restore, but not the `pane_history` purge. Before `ready`, [[internal/sessions/handoff.go#Service#Thaw]] and [[internal/api/handoff.go#Server#Resume]] put the old daemon back. Downtime was about 15 ms ([[cmd/umbrald/handoff_test.go#TestHandoffDowntime_NFR_F2_05]]).

### Clients follow their daemon

The TUI and the desktop dial again when the daemon closes their stream and attach every pane from a fresh snapshot, so a handoff costs them a redraw (delta `2026-10-client-reconnect`).

[[internal/client/redial.go#Redial]] dials for up to [[internal/client/redial.go#RedialWindow]], without autostart; only an `io.EOF` end is followed, so overflow stays final. [[internal/tui/adapters/daemon/daemon.go#NewReconnecting]] reports `EventReconnecting` and `EventReconnected`, on which the model detaches and subscribes every pane again, reads the thread list with its `seq` floor reset (a listing asked on an earlier connection is dropped), and focuses its thread again, since a focus belongs to its connection. [[internal/desktop/bridge.go#Bridge#reconnect]] attaches each terminal the page still holds at its size, drops one whose session is gone, and tells the page `reconnected` with both lists; the page attaches whatever it opened while the connection was down. API §8's batching skips `seq` numbers by design, so the resume is checked as a snapshot no older than the last chunk, output that only moves forward, and every line the pane printed ([[cmd/umbrald/reconnect_test.go#TestTheTUIFollowsItsDaemonAcrossAHandoff_REQ_HND_001]]).

## Remote daemons are relayed by prefixed ids

A remote host's daemon is reached through an ssh-forwarded Unix socket, and this daemon relays its protocol with every id prefixed by the host's name (delta `2026-10-remote-hosts`).

[[internal/remote/manager.go#Manager]] runs one supervisor per host: it asks `umb remote endpoint` over ssh for the host's socket and token, forwards the socket with [[internal/remote/adapters/sshtunnel/sshtunnel.go#ForwardArgs]] into a per-pid file — once [[internal/remote/domain/host.go#ValidateEndpoint]] has refused a socket path holding `%`, `$`, `{`, `}` or a backslash, which OpenSSH would expand from this daemon's environment, or strip, and send to the remote side (T-HRD-35) — and reconnects after [[internal/remote/domain/host.go#Backoff]]. The relay is in `api`, the only package that knows the wire: [[internal/api/relay_ids.go#routeParams]] sends a request carrying `name/…` ids or a `host` member to that host with the prefix stripped, after the kind and agent's-terminal checks, and [[internal/api/relay_ids.go#prefixIDs]] prefixes what comes back. Each client connection gets its own upstream connection with the client's kind, and relayed notifications go through that connection's queue. A dropped link unsubscribes its sessions as `remote_disconnected`, in no fixed order with the host's `disconnected`, and the TUI and the desktop subscribe again on `remote.state_changed` ([[cmd/umbrald/remote_test.go#TestADroppedRemoteLinkComesBackAndItsPanesResume_REQ_RMT_002]]).

ssh opens the remote socket per connection, so a host is `connected` only after [[cmd/umbrald/remote.go#probeHost]] completes a handshake through the forward. When only the relayed connection ends — the host's daemon restarted — the ssh link stays up and the module announces nothing, so [[internal/api/relay.go#conn#redial]] reopens it and tells that connection `connected` itself ([[cmd/umbrald/remote_test.go#TestAHostDaemonRestartBehindALiveLinkIsFollowed_REQ_RMT_002]]). A link ending on a closing connection writes nothing, since the close can run on the fan-out's goroutine ([[internal/api/relay_test.go#TestClosingAConnectionWritesNothingThroughItsLinks_REQ_API_006]]).

Hosts are added with `umb remote add NAME ssh://…` ([[cmd/umb/remote.go#cmdRemote]]) and stored in `remotes`; `[remote] ssh` and `[remote] umb` in `config.toml` ([[internal/config/settings.go#Remote]]) name the programs. On the remote side [[cmd/umb/remote.go#remoteEndpoint]] prints the socket and token, starting that daemon if need be.

## A client that stops reading holds up no other

The dispatcher only queues control notifications; each connection's own goroutine writes them, and a connection 8 MiB behind is closed rather than trimmed.

[[internal/api/notify.go#Server#broadcast]] hands each notification to [[internal/api/outbox.go#conn#enqueue]], which frames it into the connection's [[internal/api/outbox.go#outbox]]; [[internal/api/outbox.go#conn#writeOutbox]] writes it in dispatch order. Past [[internal/api/outbox.go#ClientNotificationQueueBytes]] the connection is closed, because a dropped `pane.closed` would leave the client's cache silently wrong, and the client reconnects with a snapshot. There is no write deadline: a suspended TUI harms only itself ([[internal/api/slowclient_test.go#TestASlowClientHoldsUpNoOtherClient_REQ_API_006]]).

## block.get shortens its output to fit the frame

A `block.get` over the connection's frame limit answers with most of its output and says how much it left out, instead of `RESULT_TOO_LARGE` (REQ-API-005).

[[internal/api/blocks.go#fitBlockResult]] cuts the one output field asked for: raw on a 3-byte boundary before base64, plain on a rune boundary measured as JSON. [[internal/api/blocks.go#plainPrefix]] adds up each rune's [[internal/api/blocks.go#escapedWidth]] in one pass and has the encoder confirm the cut, falling back to a bisection over the encoder if they disagree. A bisection alone encoded a megabyte about twenty times per response, which outlasted a client's read on a loaded runner ([[internal/api/blocks_fit_test.go#TestAPlainCutMatchesTheEncoder_REQ_API_005]], [[internal/api/blocks_fit_test.go#TestAPlainCutEncodesAFewTimes_REQ_API_005]]).

## umb ai never drops an answer's deltas

`umb ai` prints every delta of an answer, so its stream queues notifications without bound instead of overflowing when its reader falls behind.

[[internal/client/stream.go#NewUnboundedStream]]'s reader never stops reading the socket: notifications go to a queue that [[internal/client/stream.go#Stream#forward]] delivers in order, so a reply is never held behind unread notifications and the daemon's writer is never held by this client. The TUI keeps [[internal/client/stream.go#NewStream]], which ends with `ErrStreamOverflow` and recovers with a snapshot. [[cmd/umb/ai.go#relay]] keeps the thread's own events for a slow stdout ([[internal/client/stream_test.go#TestAnUnboundedStreamKeepsEveryNotification_REQ_CLI_001]]).

## A script drives a thread through umb

`umb thread` gives a script one command per step — create, send with a wait, wait, read, cancel — so it drives a thread without polling and without posing as the TUI (REQ-CLI-009).

[[cmd/umb/thread.go#cmdThread]] makes one call per command and prints only the value the next step needs: the thread id, the turn id with its final state, the state a wait answered. A `TIMEOUT` exits 1 naming the state last observed. The `cli` client kind may call `thread.wait` ([[internal/api/waits.go#waitMethods]]) and `thread.get` ([[internal/api/threads.go#threadMethods]]), which only read; `thread.list`, `update`, `focus` and `approval.*` stay interactive, so a script cannot switch a thread to `auto-edit` and hands an approval to a person (delta `2026-10-cli-thread-wait`).

`umb thread create --worktree` gives the thread its worktree at creation — when git refuses it the thread is still made, and stderr names the refusal — and the thread joins the pane's workspace, `UMBRAL_WORKSPACE_ID`, unless `--workspace` names another.

## A worktree lands without a checkout

[[internal/worktrees/worktrees.go#Service]] gives a thread its own copy of a repository outside it. A merge squashes that copy into the branch it came from, in the user's clean working copy, and never checks out another branch (delta `2026-10-worktree-engine`).

[[internal/worktrees/adapters/gitcli/gitcli.go#CLI#Squash]] does this in four steps:
- it writes the worktree's whole working tree as a tree through a private index;
- it wraps that tree in an unsigned commit on the base;
- it runs `cherry-pick --no-commit`, then `commit`;
- after a conflict or a failed commit, it rolls back with `reset --hard`.

The rollback is exact because [[internal/worktrees/worktrees.go#Service#Merge]] refuses a main copy that is dirty, on another branch or detached before anything runs. git 2.34 has no `merge-tree --write-tree`, which is why the squash goes through a working copy.

Before the cherry-pick, a path the squash adds where the main copy already has a file is refused as a conflict. git would overwrite an ignored file such as `.env`, and the rollback would then delete it. A commit that moved `HEAD` before its timeout has landed and is not rolled back.

Showing a worktree runs git with fsmonitor, filters, external diff and textconv off, and with no remote reachable: a promisor remote's lazy fetch would run its `uploadpack`, and `GIT_ALLOW_PROTOCOL=none` is the guard a repository's own `protocol.<name>.allow` cannot override. The `NoRemoteArgs` and `NoRemoteEnv` guards of [[internal/gitenv/gitenv.go]] carry it, and [[internal/gitenv/gitenv.go#Environ]] drops the daemon's own `GIT_*` variables, for these reads and for the turn's git context ([[internal/context/adapters/local/local.go#Local#Git]]) alike. No hook or fsmonitor runs from the agent's worktree while it is read or snapshotted: a relative `core.hooksPath` or `core.fsmonitor` names a file there, so [[internal/worktrees/adapters/gitcli/gitcli.go#noHooks]] points hooks at [[internal/worktrees/adapters/gitcli/gitcli.go#NoHooksPath]], the null device by an absolute path, and the snapshot turns fsmonitor off. Landing it runs the user's hooks and signing, in a session of its own with no terminal, and the process group is killed at `[worktrees] commit_timeout`.

The worktree's own `.git` file is never read, because the agent can rewrite it. [[internal/worktrees/adapters/gitcli/gitcli.go#CLI#pinned]] pins `GIT_DIR` and `GIT_WORK_TREE` from the main repository's record of the worktree, and removal deletes the recorded directory, then prunes. The filter drivers turned off while showing are listed through the same pinned directory.

A diff answers with the revision it was read from. A merge that passes it is refused `changed` when the worktree no longer holds that content. The check runs inside the squash against the snapshot being committed, so work slipped in after the review never lands.

[[internal/hunks/hunks.go#Parse]] gives each hunk an id from its path and lines, not its position, so a hunk keeps its id while an earlier one grows. It reads git's diffs and go-udiff's alike, ending a hunk when its header's line counts are used up, so a worktree's diff and an approval's give one hunk one id. `internal/hunks` is a standard-library leaf that the worktree domain, the tools, the agent runtime and the API share.

[[internal/worktrees/worktrees.go#Service#CheckAll]] marks a worktree missing when its directory, branch or repository is gone, and never recreates it.

## Review keeps hunks and edits files before a merge

A worktree is reviewed before it lands: single hunks are rejected, and its files are listed, read and edited by the user (delta `2026-10-hunks-file-tree`).

[[internal/worktrees/review.go#Service#RejectHunks]] checks the diff's revision and the ids, then [[internal/worktrees/adapters/gitcli/gitcli.go#CLI#Revert]] reverse-applies a patch holding only those hunks ([[internal/hunks/hunks.go#Patch]]) to the working copy, through the pinned git directory with no filter driver run, whole or not at all. The hunks left are what a merge with the new revision lands.

When a diff adds or modifies a file that landing will execute in the main copy under the repository's own git configuration — a file under `core.hooksPath` or named by `core.fsmonitor` resolving inside the repository — [[internal/worktrees/adapters/gitcli/landing.go#CLI#LandingConfig]] reads those settings and [[internal/worktrees/domain/domain.go#LandingWarnings]] attaches warnings to the diff result of both [[internal/worktrees/worktrees.go#Service#Diff]] and [[internal/worktrees/review.go#Service#RejectHunks]]. [[internal/api/worktrees.go#toWireDiffResult]] serializes them as optional `warnings`, [[cmd/umb/worktree.go#printDiff]] prints them escaped above `revision`, and [[cmd/umbral-desktop/fyneapp/worktrees.go#WorktreesView]] draws a warning banner, marks each offending file header, and repeats the warned paths in the merge confirmation prompt.

[[internal/worktrees/review.go#Service#Files]] lists the snapshot tree a merge would read, marked from the same snapshot's diff, deleted files included. [[internal/worktrees/review.go#Service#ReadFile]] and [[internal/worktrees/review.go#Service#WriteFile]] work inside an `os.Root` on the worktree's directory, never through a link, outside `.git`, at most 1 MiB of UTF-8 text. A write needs the digest that was read, keeps the file's mode, and lands by rename. [[internal/worktrees/review.go#cleanPath]] refuses `.git` at any depth and in any case, and [[internal/worktrees/review.go#throughLink]] a link among a path's directories, both as `bad_path`.

`worktree.reject_hunks` and `worktree.write_file` are the interactive clients' and `userOnly`, and run under the thread's idle guard. `read_file` reports a file as not editable while the thread's turn runs.

An approval's diff can be accepted in part. [[internal/agents/approvals.go#acceptable]] checks the ids against the approval's diff, and [[internal/agents/domain/approval.go#Approval#HunksSelectable]] keeps a hosted agent's write whole, because its answer carries no content. The accepted ids travel with the answer to the paused turn as `Grant.Hunks`. The registry then runs only a [[internal/tools/ports/tool.go#Partial]] tool with them: `write_file` and `edit_file` recompute their diff, write the old content with the accepted hunks applied, and tell the model which hunks were rejected.

## A thread runs in its active worktree

A turn reads its thread's active worktree as it starts and runs there; the thread's own `cwd` never changes, so a merge or discard puts the next turn back home (delta `2026-10-worktree-methods`).

[[internal/agents/runtime.go#TurnPlace]] asks [[internal/agents/ports/ports.go#Worktrees]] — which `cmd/umbrald` adapts to [[internal/worktrees/worktrees.go#Service#ActiveFor]], the missing-check included — and makes the worktree the write root and [[internal/agents/runtime.go#worktreeCwd]] the cwd: the worktree's directory matching the thread's while it resolves inside the worktree, or its top. `policy.explain` calls the same function through `cmd/umbrald`'s `explainSource`, so an explanation and a turn decide with the same directories. The thread's PTY follows: [[internal/sessions/agent.go#Service#threadSession]] closes a shell started for another cwd and starts one in the new one.

A worktree never changes under a running turn. [[internal/agents/runtime.go#Runtime#WhileIdle]] holds the thread's send lock, which a send keeps until its turn is written as running, and refuses with `ErrTurnRunning` while the stored thread is `running` or `awaiting_approval` — the store, not the turn map, because a turn's end is written before `thread.turn_finished` and its goroutine lets go after. `worktree.create`, `merge`, `discard` and the discards of [[internal/worktrees/worktrees.go#Service#CloseGroup]] all go through it, the last nesting every thread's guard in id order around all its discards; the API answers `CONFLICT` with `data.reason = running`.

[[internal/agents/runtime.go#Runtime#Create]] with a worktree writes the thread, then the worktree. A refusal the user can act on arrives wrapped in [[internal/agents/ports/ports.go#ErrWorktreeRefused]]: the thread is kept without isolation and `thread.create` answers it with `worktree_refused` (REQ-WT-008). Any other failure deletes the thread.

`worktree.*` is served by [[internal/api/worktrees.go]] over the engine's inbound port [[internal/worktrees/ports/ports.go#Worktrees]]; [[internal/api/worktrees.go#worktreeErrorData]] carries a refusal's `reason`, `paths` and `output`. `close_group` reports every worktree of the group with `changed` or `clean` and discards only the active ones it names, after every check has passed. `umb worktree merge` prints the diff, asks, and merges with the diff's revision, waiting for the daemon rather than `umb`'s 10-second call bound; `umb worktree merge|discard` is on the destructive list. A merge whose commit landed answers it even when the worktree's removal fails ([[internal/worktrees/domain/domain.go#MergeResult]]'s `Leftover`, logged).

## Full-auto decides only inside an active worktree

`full-auto` is a thread's flag beside its own mode: a turn decides under it only while its worktree is active, so writes and commands starting inside the worktree run unasked and everything else asks as before (delta `2026-10-full-auto`).

[[internal/agents/runtime.go#TurnPlace]] returns a turn's cwd, write root and effective mode together, read once as the turn starts: `full-auto` when [[internal/agents/domain/thread.go#Thread]]'s `FullAuto` is set and the worktree is active, the thread's own mode otherwise. The policy engine's mode step ([[internal/security/domain/policy.go#Policy#Decide]]) then allows `WriteFS` inside the write root and `Exec` whose cwd is inside it ([[internal/security/domain/policy.go#cwdWithinWriteRoot]]); the destructive floor, deny rules and taint come first, and `Network` falls to the mode default. That cwd is the one the turn hands the tool, not the shell's current directory, which the daemon does not track.

[[internal/agents/runtime.go#Runtime#Update]] asks the engine for the thread's active worktree before it lets the thread in, and the thread store's write requires the worktree row to be `active` in the same statement; `thread.create` refuses `full-auto`. Migration `0008_full_auto`'s triggers clear the flag in the write that moves the worktree out of `active` or takes it from its thread. The wire reports `full-auto` through [[internal/agents/domain/thread.go#Thread#WireMode]].

Where the sandbox enforces, the kernel bounds what full-auto runs unasked (REQ-SBX-006, delta `2026-11-full-auto-sandbox`). A process takes a sandbox for good, so [[internal/sessions/agent.go#Service#threadSession]] keys the thread's shell by its directory and by whether it is confined ([[internal/sessions/agent.go#shellKey]]): the first command after the thread enters or leaves full-auto gets a new shell, launched through [[internal/sessions/lifecycle.go#Service#confine]] or plainly. Whether to confine is read from the calling turn's own mode ([[internal/sessions/domain/fullauto.go#WithFullAuto]], taken once as the turn starts) or from the thread's record through [[cmd/umbrald/shellsandbox.go#shellConfiner#FullAuto]] — never from where the shell starts, which a confined command can turn into a link out of the worktree — and [[cmd/umbrald/shellsandbox.go#shellConfiner#Confine]] builds the hosted agent's profile for it, with the shell's start-up directory as a read entry. A shell that cannot be confined is not started.

An agent's terminal cannot land its own work. [[internal/api/conn.go#conn#fromAgent]] asks `Config.AgentPeer` about the kernel's peer pid of the connection, and every method marked `userOnly` — `worktree.merge`, `discard`, `close_group`, `approval.respond`, `thread.update`, the skill, MCP and rule changes, `session.input`, and every method that starts a process (`session.create`, `pane.split`, `tab.create`, `workspace.create`, `layout.apply`) — answers `PERMISSION_DENIED` to a client inside one, whatever kind it claims. The verdict taken when the connection starts holds for it, and while an agent's terminal is open a peer that cannot be read is taken for one. [[cmd/umbrald/agentpeer.go#agentPeer]] composes the check from [[internal/sessions/service.go#Service#AgentShellPIDs]], the hosted ACP agents' [[internal/acp/adapters/sdk/host.go#Host#AgentPIDs]], [[internal/integrations/adapters/proctree/proctree.go#Ancestors]] and the POSIX session id; a process that calls `setsid` and forks away from its parents escapes it. On Linux a thread's exited shell stays listed while [[internal/sessions/members_linux.go#liveSessionIDs]] finds a live process in its session, so a job it left behind that ignored the hang-up is still the agent's (T-HRD-36). A hosted agent leads its own session and counts from its launch, because its isolated `HOME` sits beside the socket and its token (delta `2026-10-hosted-agent-peer`).

### A hosted agent's terminals are confined under full-auto

A hosted agent's terminals are sessions the daemon starts outside the agent's sandbox; under full-auto those in the worktree run unasked, so each shell is confined like the thread's own (REQ-SBX-007, delta `2026-11-hosted-terminal-sandbox`).

[[internal/agents/external.go#externalSink#Request]] marks the request with [[internal/agents/ports/ports.go#WithFullAuto]] when its turn decides under full-auto, [[cmd/umbrald/acp.go#terminalContext]] turns that into the sessions module's mark, and [[internal/sessions/terminal.go#Service#StartTerminal]] asks [[internal/sessions/agent.go#Service#confined]] before it creates the session.

Several terminals live at once, so [[cmd/umbrald/shellsandbox.go#shellConfiner#Confine]] gives each a directory of its own under the thread's instead of emptying one, with a cleanup [[internal/sessions/lifecycle.go#Service#confine]] chains to the session's own, so the directory goes when the terminal does.

A terminal that cannot be confined is refused, and in any other mode a terminal runs unconfined, each one a decision ([[cmd/umbrald/sandbox_test.go#TestAHostedTerminalIsBoundedByTheKernelUnderFullAuto_REQ_SBX_007]] holds both against the kernel).

## Turns run in parallel up to a limit, then queue in order

Turns of different threads run at once, each in its own goroutine; one over `[agents] max_concurrent_turns` is accepted, written `queued`, and started in arrival order when a turn ends (delta `2026-10-parallel-turns`).

[[internal/slots/slots.go#Queue]] is a counting semaphore that grants the oldest waiter first. It is a leaf of the standard library only, so the runtime and the router share it without `llmgw` reaching `agents`.

[[internal/agents/runtime.go#Runtime#Send]] takes the turn's [[internal/slots/slots.go#Ticket]] before the store's transaction, so the order of places is the order sends arrived and `thread.get` says `queued` the moment the send answers. The thread is `running` and `working` meanwhile, so every guard that reads a running turn from the store — a second send, a mode change, [[internal/agents/runtime.go#Runtime#WhileIdle]] — treats a held turn as running. [[internal/agents/turn.go#turnRun#takeSlot]] waits before the turn reads anything, clears `queued` once granted and restarts the stall clock; a cancel meanwhile ends the turn `cancelled` with no model call, and the place is released only after the turn's end is written. A held turn is skipped by [[internal/agents/stall.go#Runtime#newStalls]].

The router queues model calls per provider the same way: [[internal/llmgw/router.go#Router#attempt]] waits for its place in [[internal/llmgw/router.go#Router#queue]] before the first-token timer starts, so time behind another thread's call is never a timeout nor part of `first_token_ms`. [[internal/llmgw/router.go#Router#SetParallel]] applies each provider's `max_parallel`; absent, a local provider takes one call at a time and a remote one has no limit, recomputed from the queue's locality on every reload. The place belongs to the pump, released once the provider's stream returns, so a request abandoned at its first-token timeout is closed before the next is sent. A call that must wait yields the router's own `queued` event, then `sent` once it holds its place; [[internal/agents/turn.go#turnRun#stream]], the one wrapper of every model call of a turn, compaction included, hides both and calls [[internal/agents/stall.go#Runtime#waitForProvider]] so the turn is not marked stalled between them.

## A hosted ACP agent runs its thread's turns

A thread created with `agent` is hosted by a third-party agent that speaks ACP: the runtime keeps the thread, its store, slot, attention and cancel, and swaps the model loop for one `session/prompt` (delta `2026-10-acp-client`).

[[internal/agents/runtime.go#Runtime#Create]] asks [[internal/agents/ports/ports.go#ExternalAgents]] to check the entry before anything is written, then writes the thread `unobserved`, makes its worktree, and opens the agent with [[internal/agents/runtime.go#Runtime#openAgent]] where [[internal/agents/runtime.go#TurnPlace]] says its turns run; a hosted thread without a worktree has its own directory as its write root. An agent that does not start leaves the thread with `AgentUnavailable`, which `thread.create` answers as `agent_unavailable`. [[internal/agents/turn.go#turnRun#run]] hands a hosted turn to [[internal/agents/external.go#turnRun#runExternal]], whose [[internal/agents/external.go#externalSink]] persists each chunk and tool call before publishing it, the calls named `acp:<kind>` with `via = acp` and `unmediated` until a permission decides them.

[[internal/acp/adapters/sdk/host.go#Host]] is the client on acp-go-sdk, which `cmd/umbrald` adapts as [[cmd/umbrald/acp.go#runtimeAgents]]. [[internal/acp/adapters/sdk/host.go#Host#launch]] checks again at every launch, writes the manifest's [[internal/acp/domain/manifest.go#Manifest#Generate]] output into a fresh `acp/<thread>/` home and starts the entry's command leading its own session — its pid counts as an agent's for the socket from launch, and at exit [[internal/acp/adapters/sdk/reap_linux.go#waitExit]] sees it before it is reaped, so [[internal/acp/adapters/sdk/reap_linux.go#endSession]] kills everything left in its session — through pidfds, with a 2 s deadline past which the pid stays listed — and its pid is forgotten while the pid cannot yet be reused (macOS reaps first, so there the pid stays listed until the agent is closed) — with [[internal/acp/domain/env.go#Environment]]: `PATH`, `LANG`, the isolation, the configuration's variable, the resolved `env_refs`, and last the fixed variables of the [[internal/acp/domain/manifest.go#Manifest]] — OpenCode's `OPENCODE_DISABLE_*` switches for its updates, default plugins, language servers, model catalogue and sharing — which no ref overrides (delta `2026-10-opencode-fixed-env`). [[internal/acp/domain/manifest.go#Builtin]] has OpenCode, every permission `ask` with the wildcard first, and [[internal/acp/adapters/sdk/host.go#findProjectConfig]] refuses a repository's own configuration up to its top. The isolation keeps the user's configuration out, not the network: measured with OpenCode 1.18.33, an empty isolated cache made the agent fetch its provider package from npm and a model catalogue at start; the fixed switches are set to stop the catalogue (not yet measured live), the provider package has no `OPENCODE_*` switch, and what is left is its own traffic, which the thread's `unobserved` discloses (delta `2026-10-usf2-live`). An `env_refs` key the manifest reserves ([[internal/acp/domain/manifest.go#Manifest#ReservesEnv]], `OPENCODE_*`) stops the daemon, and the agent's stderr is `/dev/null`, not kept since it may print the credentials those refs carry, and not a pipe a leftover child could hold open to hide the exit; for the same reason [[internal/acp/adapters/sdk/prompt.go#replyError]] reports an agent's error answer by its JSON-RPC code only. The search for a repository's configuration stops only at a `.git` git would accept ([[internal/acp/adapters/sdk/host.go#isGitEntry]]) — a linked worktree's gitfile included, its objects found through `commondir` — as the agent's own lookup would.

[[internal/acp/adapters/sdk/prompt.go#Host#Prompt]] ends a turn `agent_error` and kills the process when it exits, when [[internal/acp/adapters/sdk/process.go#checkedReader]] meets a line that is not JSON-RPC 2.0 — the SDK alone logs and reads on — or after `[acp] silence_timeout` without a line, a clock held while a request of the agent's is unanswered or an approval of its thread is pending. A cancel first stops the commands of the agent's terminals with [[internal/acp/adapters/sdk/terminal.go#process#killTerminals]], keeping their sessions, so REQ-ACP-008's 500 ms does not wait on the agent — one still starting is killed as [[internal/acp/adapters/sdk/terminal.go#process#addTerminal]] registers it, until the next turn; it then sends `session/cancel` and kills the process after 5 s (delta `2026-10-acp-cancel-traces`). `[acp]` and `[[acp.agents]]` are split out of `config.toml` by [[internal/config/acp.go#splitACP]] and decoded strictly by [[internal/config/acp.go#parseACP]].

### The running turn mediates what the agent asks

A hosted agent's permissions, file requests and terminals are decided by the turn running when they arrive, through the runtime's sink; one arriving between turns is refused (delta `2026-10-acp-mediation`).

[[internal/agents/external.go#externalSink#Permission]] decides a permission per target — each location as `write_file` resolves it, an `execute`'s command and cwd as `run_command`, a `fetch`'s URL — with [[internal/agents/external.go#externalSink#decide]] keeping the strictest verdict and asking when nothing is named; a target the tools cannot resolve is refused and recorded `deny`. The reported call's row takes the decision, an ask enters the thread's approval queue, and [[internal/acp/adapters/sdk/client.go#client#RequestPermission]] answers `allow_once` or `reject_once`, never `allow_always`. An allowed permission covers the turn's later writes to the location its approval showed and to those the policy allowed on their own, through [[internal/agents/external.go#decided#covers]]; any other listed location is decided again when its write arrives (delta `2026-12-acp-permission-coverage`).

[[internal/agents/external.go#externalSink#Request]] gives each `fs/*` and `terminal/create` a row of its own and decides it in [[internal/agents/external.go#externalSink#requestDecision]]: a read is `ReadOnly` and asks outside the write root, a write is `WriteFS` unless covered, a terminal is `run_command`'s decision on the line [[internal/acp/domain/request.go#CommandLine]] quotes and asks for a cwd outside the write root even when a rule allows the line. Only what was allowed is performed, on the decided target: files by [[internal/tools/adapters/builtin/files.go#ReadText]] and [[internal/tools/adapters/builtin/files.go#WriteText]], terminals by [[internal/sessions/terminal.go#Service#StartTerminal]], a thread-owned session in bash or zsh — never fish, whose quoting differs — that returns once the line is written, its command a `via = acp` block never taken for the thread's PTY. [[internal/acp/domain/request.go#CheckTerminal]] refuses a control character in a terminal's command, arguments or environment before anything is decided, since the shell's line editor acts on one even inside quotes; an agent's own commands are held to the same rule. The policy also decides [[internal/acp/domain/request.go#PolicyLine]], one token per word the shell sees, because the destructive normaliser reads no quotes and `env 'A=x y' rm -rf /` would otherwise hide `rm`; the strictest verdict stands. A terminal whose words may hold a script of their own asks whatever else allows it: [[internal/acp/domain/request.go#InterpretsScript]] reads no flag grammar and fails closed: any word naming a shell, busybox, PowerShell, `ssh`, `eval` or a runner of shell lines (`watch`, `su`, `script`, `flock`), whatever its flags or case, and `env` with any option outside a safe few. [[internal/acp/adapters/sdk/terminal.go#process#reserveTerminal]] enforces `[acp] max_terminals` before anything is asked, and an agent that ends releases its terminals.

### A file inside the write root is reached from the write root

The daemon writes and reads files itself, unconfined, on a target decided a moment earlier; it opens them below the thread's write root so a directory swapped for a link since leads nowhere else (delta `2026-11-write-root-anchor`, T-HRD-22).

[[internal/tools/adapters/builtin/files.go#under]] opens an `os.Root` on the write root when the decided target is inside it — the policy's own lexical test, on the target with its links resolved — and on the target's nearest existing directory otherwise, which is a target a person approved. [[internal/tools/adapters/builtin/files.go#replace]] and [[internal/tools/adapters/builtin/files.go#readBounded]] work inside that root, so a link out of it is refused whenever it appeared and one that stays inside is followed.

`read_file`, `write_file` and `edit_file` use the target their grant was checked against, through [[internal/tools/adapters/builtin/files.go#decided]], and resolve nothing again. A hosted agent's `fs/*` requests are performed by code that did not decide them, so [[internal/agents/external.go#externalSink#Request]] hands `perform` the write root beside the target, and [[internal/acp/adapters/sdk/client.go#client#ReadTextFile]] and [[internal/acp/adapters/sdk/client.go#client#WriteTextFile]] pass it to the daemon's performer.

Which root each operation is reached from:

- `write_file`, `edit_file` and a hosted `fs/write_text_file` on a target inside the write root: the write root.
- `read_file`, the read `edit_file` and a diff preview make, and a hosted `fs/read_text_file` inside it: the write root.
- Any of them on a target outside it, which a person approved or which is a read by Umbral's own agent: the target's nearest existing directory, as every write was before.
- `grep`, `glob` and `list_dir`: none. They walk by path and are read-only for Umbral's own agent, which may read anywhere unasked; no hosted request maps to them.

The inside test is lexical, on the target and the write root both with their links resolved, and must stay the policy's: [[internal/security/domain/policy.go#withinWriteRoot]] decides what runs unasked, and a target it calls inside that [[internal/tools/adapters/builtin/files.go#under]] called outside would be written from its own directory again.

The tests swap a directory for a link after the decision and expect a refusal and an untouched file outside:

- `TestAWriteStaysUnderItsWriteRoot_REQ_AGT_013` for `write_file`, `edit_file` and a new file.
- `TestAHostedWriteAndReadStayUnderTheWriteRoot_REQ_ACP_004` for the hosted pair, with a link that stays inside still followed.
- `TestAHostedFileRequestIsReachedFromItsWriteRoot_REQ_ACP_004` for the daemon's performer.

### A hosted turn is traced and disclosed as unobserved

A hosted turn has the turn span of Umbral's own, with a child span per reported tool call and per mediated request, and every client says what Umbral cannot see of it (delta `2026-10-acp-cancel-traces`).

[[internal/agents/external.go#externalSink#traceCall]] opens `tool.acp:<kind>` on a call's first row and ends it on the first status past `in_progress`; [[internal/agents/external.go#externalSink#endSpans]] ends the calls still open when the turn returns. [[internal/agents/external.go#externalSink#Request]] wraps each `fs/*` and `terminal/create` in a `tool.acp:<method>` span from its arrival, ended with its outcome or as an error when refused before its row. `umb thread create --agent` writes on stderr that the agent's own network traffic and file reads are not recorded and that the agent can read the repository's main copy and every other thread's worktree, and [[internal/tui/agent.go#Model#threadLines]] lists a hosted thread with its agent and its `egress_visibility`, adding that notice while it is selected; [[internal/tui/agent.go#hostedNotice]] gives a `confined` thread the relay's notice instead.

### A hosted agent is confined by the kernel

On Linux and macOS a hosted agent is launched through the sandbox: it writes only its thread's directory and its own root, and cannot read Umbral's data or runtime directories (REQ-SBX-001, REQ-SBX-002, delta `2026-11-sandbox-linux`).

[[internal/acp/adapters/sdk/host.go#Host#launch]] asks [[internal/acp/ports/ports.go#Confiner]] for the command to run; `cmd/umbrald`'s [[cmd/umbrald/sandbox.go#acpConfiner#Confine]] builds the profile with [[internal/sandbox/domain/profile.go#AgentProfile]] and [[internal/sandbox/adapters/landlock/landlock.go#Sandbox#Command]] returns `umbrald --sandbox-exec <profile> -- <command>`. [[cmd/umbrald/sandbox.go#sandboxHelper]] is that helper: [[internal/sandbox/adapters/landlock/landlock_linux.go#Exec]] restricts the process and then becomes the agent, so none of the agent's code runs unconfined, and a profile it cannot apply runs nothing.

Landlock only allows. [[internal/sandbox/adapters/landlock/landlock_linux.go#readable]] makes "everything but the denied directories" by allowing every entry beside each denied directory and each of its ancestors, so a file created later in such an ancestor is unreadable and the ancestors are not listable. Worktrees live inside the data directory and agents' homes inside the runtime directory, so both are denied and the thread's own two are write entries. [[internal/sandbox/domain/profile.go#Devices]] are writable because a shell's first redirect to `/dev/null` fails without them (`docs/spikes/2026-11-landlock.md`).

Nothing of the repository's `.git` is in the profile, a worktree's own record there included: the daemon's git reads the record, the objects and the refs when it lands the work, so a confined agent cannot commit and what lands is its files. A rule covers everything beneath its directory, so [[internal/sandbox/domain/profile.go#AgentProfile]] refuses a thread whose directory holds Umbral's data or lies inside it without being its own worktree, and one whose directory or `[sandbox] write` holds or lies inside a `.git` — a hosted thread made without a worktree in a repository's root, since a rule has no exception beneath it, or in a submodule's checkout, whose `.git` file it could repoint — and so is one holding a repository anywhere below a write entry; the agent is not launched. [[cmd/umbrald/sandbox.go#reposBelow]] reads each write entry but the daemon's own worktree and the isolation root down, links not followed, refusing a `.git` of any kind and case, a directory [[cmd/umbrald/sandbox.go#gitDir]] reads as a git directory, a tree past [[cmd/umbrald/sandbox.go#repoScanLimit]] entries or one it cannot read. [[cmd/umbrald/sandbox.go#gitDirs]] finds every `.git` entry (directory, file or link) walking up from each write entry, following and reading none and running no git; the daemon's own worktree's `.git` file is left out while it is a plain file, and the full-auto shell's confiner reads the same entries. Paths are resolved first, and [[internal/sandbox/adapters/landlock/landlock_linux.go#allow]] never places a rule through a symbolic link. For an agent that is not confined, [[internal/worktrees/adapters/gitcli/gitcli.go#CLI#pinned]] names the common directory itself and reads only the record named after the worktree, and [[internal/worktrees/adapters/gitcli/gitcli.go#CLI#environ]] reads no replacement object.

Landlock does not mediate a connection to a Unix-domain socket: through the user's D-Bus a process confined by it alone ran a command outside the sandbox. [[internal/sandbox/adapters/landlock/landlock_linux.go#socketFilter]] is a seccomp filter that refuses the socket itself and `io_uring_setup`. [[internal/sandbox/adapters/landlock/landlock_linux.go#minABI]] is the floor for `enforcing`: before it truncate is not mediated.

On macOS the same profile is rendered by [[internal/sandbox/adapters/seatbelt/seatbelt.go#Render]] for `sandbox-exec`, which needs no helper: the last matching rule decides, so each refusal is written before what it leaves open. Reads are refused under Umbral's directories, `stat` included, and reopened under the thread's own two, whose ancestors answer `stat` only. A connection to another process's local socket, a Launch Services open, an Apple event and a launchd job are refused, every Mach lookup but the few in [[internal/sandbox/adapters/seatbelt/seatbelt.go#services]] is too, and a signal reaches only a process in the same sandbox (delta `2026-11-sandbox-macos`). [[cmd/umbrald/sandbox.go#platformSandbox]] picks the adapter.

Where the system cannot confine, or under `[sandbox] mode = "off"`, the agent runs unconfined and it is said: [[internal/api/system.go#Server#sandboxStatus]] in `system.status`, [[internal/api/threads.go#Server#wireThread]] on a hosted thread, and the clients' notices. [[internal/sandbox/domain/profile.go#ValidateWrite]] refuses a `[sandbox] write` entry that reaches the data directory, the runtime directory or [[cmd/umbrald/sandbox.go#codeCacheDir]].


### A profile can name its network

A profile's `Net` is all of the network a confined process has: TCP on the ports it may bind and the ports it may connect to (REQ-SBX-008, delta `2026-11-model-relay`). Nothing sets one yet; without it the network stays open.

On Linux [[internal/sandbox/adapters/landlock/landlock_linux.go#restrict]] adds Landlock's port rules, which exist from its fourth version and name no host, so a port is open on every host. They govern TCP alone, so [[internal/sandbox/adapters/landlock/landlock_linux.go#socketFilter]] then leaves the process only a TCP socket of either Internet family and a netlink one of the routing protocol: a datagram, a raw socket, a stream that is not TCP and every other family fail when made. On macOS [[internal/sandbox/adapters/seatbelt/seatbelt.go#Render]] refuses the whole network, allows the loopback's ports to TCP alone, and leaves out the Mach services that reach the network for their caller ([[internal/sandbox/adapters/seatbelt/seatbelt.go#networked]]), so nothing is resolved under such a profile.

[[internal/sandbox/domain/profile.go#Status]] says whether a network can be enforced here, and [[internal/sandbox/adapters/landlock/landlock.go#Sandbox#Command]] refuses a profile that names one where it cannot — or where nothing is enforced at all — with [[internal/sandbox/domain/profile.go#ErrNoNetwork]], rather than run its process without one. [[internal/sandbox/domain/profile.go#Profile#Validate]] refuses port 0, the kernel's choice of port and so every port ([[internal/sandbox/adapters/landlock/landlock_linux_test.go#TestAConfinedProcessReachesOnlyItsPorts_REQ_SBX_008]]).

### A confined process listens through a supervisor

A process whose profile lets it bind a port listens only on the loopback's ports of that profile, so nothing outside the machine connects to it (REQ-SBX-008, delta `2026-11-model-relay`, piece a2).

Landlock has no right for `listen` and names no address, and a seccomp filter cannot read what a socket is bound to. A profile with a network and nothing to bind is refused `listen` by [[internal/sandbox/adapters/landlock/landlock_linux.go#socketFilter]]. One that may bind ([[internal/sandbox/adapters/landlock/supervise_linux.go#supervised]]) has the filter answer `listen` with a user notification instead.

The helper is then two stages of one binary. [[internal/sandbox/adapters/landlock/supervise_linux.go#supervise]] starts the helper again with one end of a socket pair and stays as its parent. The second stage confines itself in [[internal/sandbox/adapters/landlock/landlock_linux.go#Exec]], sends the notification descriptor up with [[internal/sandbox/adapters/landlock/supervise_linux.go#handUp]], closes both and becomes the command.

[[internal/sandbox/adapters/landlock/supervise_linux.go#listenFor]] answers each call:

- it takes its own duplicate of the caller's socket with `pidfd_getfd`, and checks the notification is still its caller's;
- [[internal/sandbox/adapters/landlock/supervise_linux.go#loopbackPort]] accepts a loopback address of either family on a port of the profile — not an address mapped from the other family, and not port 0, which is a socket with no bind;
- it performs the `listen` itself on the duplicate, which is the same socket, and never lets the caller's call go on: the number could name another socket by then.

To its caller the helper is still the command: same output, same exit code, the termination signals it is sent forwarded, and the command killed when the helper dies; what the command started is ended by the launcher's reaper of the session.

Only the three standard descriptors reach a confined command: just before its exec, [[internal/sandbox/adapters/landlock/landlock_linux.go#Exec]] marks every descriptor past stderr close-on-exec, so one that whoever started the daemon left open — a CI runner does — does not cross the sandbox.

Everything fails closed:

- the helper ends with its command, and a process left behind gets `ENOSYS` from `listen`; it cannot answer its own either, because the filter refuses `seccomp` asked for a notification descriptor, which the kernel would consult before the profile's;
- [[internal/sandbox/adapters/landlock/supervise_linux.go#descends]] has the supervisor refuse a caller that is no longer below it;
- a descriptor the supervisor cannot take is `EACCES`, which is every `listen` where the kernel's ptrace policy forbids a parent its child's descriptors;
- a second stage told its stage by anyone but the first has nothing to send its descriptor to, and runs nothing.

The supervisor itself is not confined. It reads one descriptor number from the command, and a confined process can neither trace it nor, from Landlock's sixth version, signal it.

What the tests hold, against the kernel:

- [[internal/sandbox/adapters/landlock/landlock_linux_test.go#TestAConfinedProcessListensOnItsLoopbackPortsOnly_REQ_SBX_008]]: a listen with no bind, on every interface of either family and on the machine's outward address is refused; the loopback's port listens, accepts a connection, and answers from another thread.
- [[internal/sandbox/adapters/landlock/landlock_linux_test.go#TestASupervisedCommandIsStillTheHelpersCommand_REQ_SBX_008]]: output, exit code, no descriptor or stage variable left to the command, and the command dead once the helper is killed.
- [[internal/sandbox/adapters/landlock/landlock_linux_test.go#TestAProcessThatOutlivesItsSupervisorCannotListen_REQ_SBX_008]] and [[internal/sandbox/adapters/landlock/landlock_linux_test.go#TestAProcessOutsideTheSupervisorsTreeCannotListen_REQ_SBX_008]]: a process left behind, or reparented away, listens on nothing and gets no notification descriptor of its own.
- [[internal/sandbox/adapters/landlock/supervise_internal_linux_test.go#TestOnlyALoopbackAddressOnAnAllowedPortIsListenedOn_REQ_SBX_008]]: the address rule case by case, including the port outside the profile that the kernel test cannot bind.

macOS has no supervisor and cannot enforce the rule: `sandbox-exec` checks neither a bind's host nor a connection when it is accepted, so a listen on every interface on an allowed port passes and is reached from outside. The Tech Lead accepted that limit on 2026-11-21; [[internal/sandbox/adapters/seatbelt/seatbelt_darwin_test.go#TestMacOSLeavesAConfinedListenerOpenToTheOutside_REQ_SBX_008]] measures it, so it reddens the day macOS closes it.

### A hosted thread is wired to its relay

An `[[acp.agents]]` entry with `relay` names a `models.toml` provider; its agent reaches that provider through its thread's relay and, where the sandbox enforces a network, nothing else (REQ-ACP-007, REQ-ACP-009, piece c).

[[internal/acp/adapters/sdk/host.go#Host#Check]] refuses such an entry with `data.reason = relay` before a thread is written: [[internal/acp/adapters/sdk/host.go#Host#relayUpstream]] needs a manifest with a port flag and a `Relay` function, a provider with a base URL, and a dry run of [[internal/acp/domain/manifest.go#openCodeRelay]], which accepts only an endpoint at or below the provider's. [[internal/acp/domain/domain.go#Entry#Validate]] stops the daemon at start for `env_refs` beside a relay, so the agent holds no secret of the user's.

At each launch [[internal/acp/adapters/sdk/host.go#Host#launch]] takes two free loopback ports, starts the relay on one through `acp/ports.Relays` ([[cmd/umbrald/relay.go#acpRelays]]), writes the agent's configuration with its provider's `baseURL` moved to the relay and the relay's token as `apiKey`, and passes the other with `--port`. When [[cmd/umbrald/sandbox.go#acpConfiner#ConfinesNetwork]] holds, the agent's `Confinement.Net` is a connection to both ports and a bind on its own. The host then records the thread's `network_profile`, and the process closes the relay when it exits or is killed; a launch that fails after the relay started closes it too. A terminal the agent opens unasked in `full-auto` gets an empty `Net` from [[cmd/umbrald/shellsandbox.go#shellSandbox#worktree]]'s `noNet`, so it is not the way out the agent was kept from, and [[internal/store/recovery.go#Store#Recover]] opens every profile at start.

[[internal/agents/domain/thread.go#Thread#WireEgress]] reads a hosted thread whose profile is `confined` as `egress_visibility = confined`, and [[internal/agents/runtime.go#Runtime#Create]] reads the thread back after the launch so `thread.create` answers with it. The clients then say that its model calls are recorded, and what else it reaches: its relay's port and its own, both on any host on Linux, its own reachable from outside on macOS.

What the tests hold: [[cmd/umbrald/relay_wiring_test.go#TestAHostedAgentReachesItsModelThroughTheRelayOnly_REQ_ACP_007]] against the kernel (a model call through the relay answers, the model's own port is refused, no egress row for a loopback model), [[internal/acp/adapters/sdk/relay_test.go#TestTheRelayEndsWithItsAgent_REQ_SBX_009]], [[internal/acp/adapters/sdk/relay_test.go#TestAFailedLaunchClosesItsRelay_REQ_SBX_009]], [[cmd/umbrald/relay_wiring_test.go#TestAConfinedThreadsFullAutoTerminalHasNoNetwork_REQ_SBX_007]], [[internal/acp/adapters/sdk/relay_test.go#TestARelayWithoutANetworkSandboxLeavesTheThreadOpen_REQ_ACP_007]] and [[internal/acp/domain/relay_entry_test.go#TestARelayEntryMustNameItsProvidersEndpoint_REQ_ACP_009]]; `TestLiveHostedAgentBehindItsRelay_REQ_ACP_007` (tag `live`) is the Done line with a real OpenCode.

### A hosted agent's model relay

A relay per hosted thread forwards the agent's model requests to its one endpoint, adds the provider's key and records what leaves the machine (REQ-SBX-009, delta `2026-11-model-relay`, piece b); piece c gives one to every entry that names a `relay`.

[[internal/acp/adapters/relay/relay.go#Start]] listens on `127.0.0.1` with a 32-byte token of its own; the agent is given [[internal/acp/adapters/relay/relay.go#Relay#BaseURL]] and [[internal/acp/adapters/relay/relay.go#Relay#Token]], never a key. [[internal/acp/adapters/relay/relay.go#Relay#ServeHTTP]] keeps an order that is the guarantee:

- [[internal/acp/adapters/relay/relay.go#Relay#authorized]]: no token, no key read, no row, nothing forwarded, and the connection closed;
- no upgrade — a websocket would be a tunnel neither counted nor ended on close — and `GET` or `POST` only;
- [[internal/acp/adapters/relay/relay.go#Relay#below]]: the endpoint's path or under it, written plainly with no escape, empty or dot segment; then a body of at most [[internal/acp/adapters/relay/relay.go#DefaultMaxBody]], sent with its length and no trailer;
- a slot among [[internal/acp/adapters/relay/relay.go#DefaultMaxInFlight]] requests in flight, else 429; [[internal/acp/adapters/relay/relay.go#limited]] bounds the connections themselves;
- the key, through `acp/ports.Keys`, read at each request so a reload is followed;
- [[internal/acp/adapters/relay/relay.go#forwarded]]: only the headers in [[internal/acp/adapters/relay/relay.go#crossing]] go on, and the request as it will be sent but for the key — method, path and query, those headers, the body — is what the row counts and digests;
- for an endpoint that is not [[internal/acp/adapters/relay/relay.go#loopback]], the `egress_log` row through `acp/ports.EgressLog`, and a 502 if it cannot be written;
- [[internal/acp/adapters/relay/relay.go#Relay#rewrite]] sends those headers and `Authorization: Bearer` with the key, nothing else of the agent's; the answer streams back.

`cmd/umbrald` builds it with [[cmd/umbrald/relay.go#relayConfig]]: the endpoint is the provider's base URL in `models.toml`, [[cmd/umbrald/relay.go#relayKeys]] answers from the resolved credentials and refuses one that is down, and [[cmd/umbrald/relay.go#relayEgress]] writes to the log Umbral's own calls use.

What the tests hold: [[internal/acp/adapters/relay/relay_test.go#TestTheRelayAnswersOnlyItsThreadsToken_REQ_SBX_009]], [[internal/acp/adapters/relay/relay_test.go#TestTheRelayForwardsWithTheProvidersKeyAndNotTheToken_REQ_SBX_009]], [[internal/acp/adapters/relay/relay_test.go#TestTheRelayRecordsARemoteRequestBeforeForwardingIt_REQ_SBX_009]], [[internal/acp/adapters/relay/relay_test.go#TestTheRelayRefusesARequestItCannotRecord_REQ_SBX_009]], [[internal/acp/adapters/relay/relay_test.go#TestTheRelayStreamsTheAnswer_REQ_SBX_009]], [[internal/acp/adapters/relay/relay_test.go#TestTheRelayForwardsOnlyBelowItsEndpoint_REQ_SBX_009]], [[internal/acp/adapters/relay/relay_test.go#TestTheRelayRefusesAnUpgrade_REQ_SBX_009]], [[internal/acp/adapters/relay/relay_test.go#TestTheRelayBoundsItsConnections_REQ_SBX_009]] and, through the daemon's own adapters, [[cmd/umbrald/relay_test.go#TestARelayRecordsInTheGatewaysEgressLog_REQ_SBX_009]].

## libffi is loaded only after its bytes are checked

On macOS and Windows libffi is kept in the user's cache directory, which any process of the user can write; the daemon loads a file there only when it holds exactly the bytes embedded in the binary (delta `2026-11-libffi-load`).

The binding loads the library in its own `init`, before any of Umbral's code runs, so the check lives in a copy of it under `third_party/ffi`, used through a `replace` in `go.mod`. [[third_party/ffi/verified.go#verifiedLibrary]] takes the cached file only as a regular file with the embedded bytes, writes them over anything else through a new file moved into place, and falls back to a private directory when the cache cannot be used; no bare name is ever loaded. `scripts/ffi_copy_check.sh` proves every other file of the copy, the libraries included, is upstream's.

## Agent detection labels a pane and never decides its state

[[internal/integrations/detect.go#Detector]] names the third-party agent running in a pane: its root process or anything under it. It is a label beside the pane: never an input of DD-012's state precedence (delta `2026-10-agent-detection`).

The built-in manifests in [[internal/integrations/domain/agents.go#Builtins]] are overlaid by name with the local ones that [[internal/integrations/adapters/manifests/manifests.go#Load]] reads once at start from `$XDG_CONFIG_HOME/umbral/agents/`. Unknown keys make a file invalid, and a skip reason names the field, key or line without quoting a value. [[internal/integrations/adapters/proctree/proctree.go#Tree#Snapshot]] reads the process table once per scan, and a pane's subtree is its root process — the agent itself when the pane was launched with it — then what runs under it, breadth first. [[internal/integrations/domain/agents.go#Detect]] tries them in that order against the manifests in name order, so the answer is deterministic.

Labels — name and declared state source, nothing of the process — live in memory, keyed by session, in [[internal/integrations/detect.go#AgentLabels]]; the workspace tree reads them into `Pane.detected_agent`, and a change is announced as `pane.updated`, never `pane.state_changed`. [[internal/integrations/detect.go#Detector#Explain]] backs `agent.explain` and `umb agent explain`, naming the matching pid and executable basename but never the argv, which can carry a secret.

## The router filters, breaks and orders by policy

[[internal/llmgw/policy.go#Router#Route]] and every routed call share one plan, so `model.route` answers exactly the order a call of that shape would walk (delta `2026-10-policy-router`).

[[internal/llmgw/policy.go#Router#plan]] drops a candidate that is not in the catalog, is down, lacks a capability in [[internal/llmgw/policy.go#Needs]], or sits behind an open breaker, then orders the kept ones with [[internal/llmgw/policy.go#compareBy]]: `local-first`, `cost` (an unpriced remote model last) or `quality` (declared order). The dropped ones follow in declared order. A call with [[internal/llmgw/router.go#Call]]'s `LocalOnly` set walks only the kept candidates whose provider is local, and none of the dropped ones, so nothing is sent to a remote provider even as a fallback.

The [[internal/llmgw/policy.go#breakers]] count the failures a call falls back on and open after `breaker_failures` in a row for `breaker_cooldown`. After it, the next real call is the one probe: its first event closes the breaker at once and a failure reopens it. While a breaker is open only the probe counts, and each opening and closing is logged by [[internal/llmgw/router.go#Router#breakerMoved]]. A 4xx, an unsupported request or a cancel counts nothing.

## Active AI suggests a fix from a local model only

A user's command that fails gets a one-line suggestion from the local `fast` model, published as `block.suggestion` and never stored (delta `2026-10-active-ai`).

[[internal/activeai/activeai.go#Service#Run]] reads `block.closed` and keeps the blocks [[internal/activeai/domain/domain.go#Eligible]] accepts: origin `user`, finished, exit other than 0 and 130. [[internal/activeai/activeai.go#Service#take]] allows one suggestion at a time and `per_minute` in a sliding minute; a dropped failure takes nothing. The prompt is [[internal/activeai/domain/domain.go#Prompt]], the output's tail cut at a line start by [[internal/activeai/domain/domain.go#Tail]], and [[internal/activeai/domain/domain.go#FirstLine]] is what is kept.

[[cmd/umbrald/activeai.go#localSuggester#Suggest]] calls the router with `LocalOnly`, which drops every remote candidate before anything is sent, so a class naming a remote model first still never receives block content. [[internal/activeai/domain/domain.go#FirstLine]] also removes escape sequences and control and format characters, since the model read a command's output. The TUI keeps a suggestion only for its pane's last closed block, and [[internal/tui/agent.go#Model#acceptSuggestion]] turns `alt+s` into a new thread with `@block:<id> <suggestion>` as a draft, the suggestion passed through [[internal/tui/agent.go#inert]] so it attaches no file of its own.

## The desktop client is a bridge and a pure-Go Fyne UI

The Fyne v2 window is two halves (`ADR-0003`): [[internal/desktop/bridge.go#Bridge]] over a `desktop` connection, and `cmd/umbral-desktop` binding directly in Go with zero WebView, GTK 4, or WebKitGTK 6.0.

[[internal/desktop/bridge.go#Bridge#Call]] sends only the methods in [[internal/desktop/bridge.go#Methods]], those the desktop views use, and refuses any other unsent; configuration, keys, rules, skills and adding or removing MCP servers stay with `umb`, and a held server is trusted through the bridge's own trust step (T-HRD-40, [[cmd/umbral-desktop/fyneapp/mcp.go#MCPView]]). [[internal/desktop/bridge.go#Bridge#Attach]] resizes, subscribes and replays the snapshot into an empty screen, and [[internal/desktop/bridge.go#Bridge#output]] drops output at or below the snapshot's `seq`. Every other notification is marshaled onto Fyne's main thread via [[cmd/umbral-desktop/fyneapp/dispatcher.go#Dispatcher]], and [[cmd/umbral-desktop/fyneapp/workspace.go#WorkspaceView]] reads `session.snapshot` again on each tree notification, keeping no cache.

The threads view is REQ-ORC-003's desktop clause: [[internal/desktop/threads.go#Bridge#Threads]] reads one `session.snapshot` and the pending approvals, and [[internal/desktop/threads.go#threadRows]] keeps the threads whose workspace is the focused one, with attention, `queued`, worktree and pending count. [[cmd/umbral-desktop/fyneapp/threads.go#ThreadsView]] reads it again on `thread.attention_changed` and `thread.turn_finished`, and a merge needs the diff read first and passes its revision. The window is often the foreground client of [[lat.md/architecture#Architecture#Notifications reach one client]], since it sends requests on every change, so it shows each `notification.posted` it receives in [[cmd/umbral-desktop/fyneapp/status.go#StatusBar]].

The review views never apply a diff locally (delta `2026-10-hunks-file-tree`): a hunk left unchecked in a worktree's diff is sent to `worktree.reject_hunks`, so the merge that follows lands only what was kept, and an approval approved once with hunks unchecked sends the checked ids ([[cmd/umbral-desktop/fyneapp/approvals.go#ApprovalsView]]). [[cmd/umbral-desktop/fyneapp/files.go#FilesView]] reads `worktree.files` and `read_file` and saves through `write_file` with the digest it read; [[cmd/umbrald/desktop_review_test.go#TestTheDesktopReviewsHunksAgainstARealDaemon_REQ_DSK_002]] drives those calls through the bridge against a real daemon and repository.

Screens are libghostty, as the TUI's are. [[internal/desktop/adapters/vtframe/frame.go#Screen#Frame]] walks the render state into rows of styled runs, skipping the spacer after a wide character and applying inverse video, and [[internal/desktop/bridge.go#Bridge#draw]] emits a screen with new output at most every 16 ms directly into the custom Fyne widget [[cmd/umbral-desktop/fyneapp/terminal.go#Terminal]]. Untrusted daemon metadata is sanitized via [[cmd/umbral-desktop/fyneapp/sanitize.go#SanitizeLine]] and rendered as native Fyne widgets with zero HTML/JS execution surface.

The window module carries `fyne.io/fyne/v2` and its OpenGL/X11/Wayland cgo dependencies, so the daemon's build, lint and vulnerability scan never see them. [[packaging/desktop/build.sh]] builds it in a Debian 12 OpenGL container with zero WebKitGTK/GTK linkage, [[scripts/desktop_imports.sh]] keeps its imports of Umbral's packages to the client and the bridge, and [[scripts/desktop_smoke.sh]] runs it under xvfb + Mesa `llvmpipe` in CI, where [[cmd/umbral-desktop/fyneapp/smoke.go#RunSmoke]] types shell arithmetic into its first pane and quits once the native `Terminal` widget draws the sum. While the window is open the smoke also reads its X11 class with `xwininfo` and fails unless it is [[cmd/umbral-desktop/fyneapp/app.go#AppID]], the name of the kit's `.desktop` file, without which the desktop shows a generic icon (REQ-PKG-004). Before the window opens it adds [[scripts/fake_mcp_server.py]], a stdio MCP server with one tool. The smoke trusts that server from its MCP tab through its own button, and `umb mcp list` must read it trusted (T-HRD-40). Go links [[cmd/umbral-desktop/rsrc_windows_amd64.syso]] and its `arm64` twin into Windows builds only; [[packaging/desktop/syso.sh]] generates them from the kit's `.ico` with the pinned go-winres, and [[packaging/desktop/syso_test.go#TestTheWindowsResourceCarriesTheKitIcon_REQ_PKG_005]] checks every image and the icon group (REQ-PKG-005; the executable's own check runs in the Windows CI job).

## The .deb ships the branding kit as it is

[[packaging/deb/build.sh]] stages the three binaries, the eleven `hicolor` files and the `.desktop` entry copied from the kit, never regenerated (REQ-PKG-006), so the package carries what the `icons` job proved.

Its `Depends` names the newest glibc the binaries reference and `libffi8`, which none of them links: the embedded provider's purego bindings open it when `umbrald` starts, and the daemon panics without it (delta `2026-11-deb-libffi`). [[packaging/deb/check.sh]] refuses a package lacking either, and [[packaging/deb/smoke.sh]] first installs the package alone, so nothing else brings the library in.

That job, [[scripts/icons_check.sh]], regenerates the kit and compares it byte for byte, except that a rendered image passes when no pixel channel moves by more than two levels ([[scripts/icons_compare.py#TOLERANCE]]): pixman rounds a level apart on another runner's CPU.

libghostty-vt is linked statically, so glibc is all the binaries link, and `Depends` takes its version from the newest glibc symbol they reference. Only a `vMAJOR.MINOR.PATCH` tag is a release; an untagged build becomes `0.0.0+git.<hash>` and a prerelease `~rc`, so apt upgrades from either to the release. Modes and mtimes are fixed, so one commit builds one package. [[packaging/deb/postinst]] and [[packaging/deb/postrm]] refresh the icon cache and the desktop database only where the tools exist, so a minimal system installs without them.

The package also ships [[packaging/systemd/umbrald.service]] as a `systemd --user` unit, never enabled by it, so `umb` autostarts the daemon until a user enables the unit. The unit stops with `KillMode=mixed` and does not retry exits a retry cannot cure, and a daemon it runs refuses a live handoff ([[cmd/umbrald/handoff.go#serviceManager]]), whose adopted shells the unit's stop would kill (delta `2026-10-service-units`). [[packaging/deb/smoke_systemd.sh]] boots systemd in a container: the unit's daemon serves `umb status`, opens a pane whose shell is in the unit's cgroup, refuses a takeover, and leaves the cgroup empty when stopped.

[[packaging/tar/build.sh]] packs the same binaries as `umbral-<version>-<os>-<arch>.tar.gz` on each OS: the Linux archive carries the kit's `share/` tree, the macOS one [[packaging/launchd/io.github.ecrespo.umbral.umbrald.plist]], a launchd agent the archive never loads and launchd never restarts. [[packaging/tar/check.sh]] runs the binaries on their own OS, requires the archive's version in what each prints, and compares the kit's files, and its selftest builds the other OS's layout so both paths are proved on either runner.

[[packaging/deb/check.sh]] reads the package back with `dpkg -c` and compares each file with the kit; [[packaging/deb/check_selftest.sh]] proves it rejects seven broken packages; and [[packaging/deb/smoke.sh]] installs it in a clean Ubuntu 26.04 container, lets `umb` autostart the installed daemon, and checks the icon cache before and after removal. `task deb` and `task deb:smoke` run them, as does the CI `deb` job.

## Unix-only calls sit behind per-platform files

Every call that only Unix has lives in a `_unix.go` file with a `_windows.go` twin, and `task vet:windows` keeps every package that does not link libghostty compiling for Windows (delta `2026-10-windows-port`).

The Windows twins are the instance lock ([[internal/config/lock_windows.go#acquireLock]], `LockFileEx`), the runtime directory's owner and access-list check ([[internal/config/private_windows.go#verifyPrivateDir]]), the token's protected access list ([[internal/config/private_windows.go#ProtectPrivateFile]]), the skill store's refusal of reparse points and hardlinks ([[internal/context/adapters/skills/entry_windows.go#openEntry]]), the daemon's detached autostart ([[internal/client/detach_windows.go#detachAttr]]) and the pid check of a forwarded socket's owner ([[internal/remote/alive_windows.go#alive]]). The live handoff ([[internal/handoff/handoff_windows.go#Listen]]) still refuses on Windows in words.

On Windows the protocol runs on a named pipe instead of the socket: [[internal/config/pipe.go#PipeName]] derives it from the runtime directory, [[internal/api/bind_windows.go#bind]] serves it with a DACL admitting the current user alone and fails when the pipe already exists, and [[internal/client/dial_windows.go#dialSocket]] dials it. The name is predictable, so the client calls [[internal/config/pipeowner_windows.go#VerifyPipeServer]] before its handshake and refuses a pipe another user's process serves, which keeps the token from an impostor.

### A pipe listener's close returns

Every pipe listener a client can hang up on is made by [[internal/config/pipelisten_windows.go#ListenPipe]], whose `Close` returns whatever its clients do; go-winio's own can wait for ever (T-HRD-23).

go-winio v0.6.2 hands its accept loop one close signal and waits for the loop to end. A signal taken while the loop waits for a client is lost when a client that connected and hung up at once ends that wait with `ERROR_NO_DATA`: the loop reads the error as "try again" and waits for the next client. The loop reads a new signal on each such wait, so [[internal/config/pipelisten_windows.go#pipeListener#Close]] calls go-winio's `Close` again every [[internal/config/pipelisten_windows.go#closeAgain]] until the first call has returned. Each extra call returns when the loop ends, so none is left behind.

The daemon's pipe in [[internal/api/bind_windows.go#bind]] and the fake daemons of `internal/client` and `cmd/umb`'s tests are made this way. `TestAPipeListenersCloseReturns_REQ_WIN_001` races a close against clients that connect and hang up, on the Windows runner only. Two tests' listeners that no client can hang up on while they close are still go-winio's own.

### ConPTY, PowerShell and Job Objects

A Windows shell runs on ConPTY ([[internal/sessions/adapters/pty/pty_windows.go#Open]]) inside a Job Object that kills its processes when closed: a hang-up closes the pseudo console, a kill closes the job, and the agent's interrupt types Ctrl-C.

PowerShell 7 is the default shell when `$SHELL` is unset, then `%ComSpec%`; its bootstrap emits OSC 133 from the prompt and from `PSConsoleHostReadLine` (REQ-WIN-002). Windows has no POSIX session, so the agent's-terminal check asks whether a peer runs in an agent's job: [[internal/sessions/service.go#Service#AgentTreeHolding]] for thread-owned shells, until their job closes, and [[internal/acp/adapters/sdk/host.go#Host#AgentTreeHolding]] for hosted agents, which start suspended and join their job before they run ([[internal/acp/adapters/sdk/tree_windows.go#joinTree]]). Every non-empty command line asks on Windows, and so does a line of a program's input, since the destructive floor parses POSIX lines only. Rules over a write's or a read's path compare without case and with `/` read as `\` ([[internal/security/domain/policy.go#matchTarget]]); a URL, a command or any other target compares as written, so folding never widens an allow rule past a path.

CI's `windows` job builds libghostty-vt with Zig and links it as `ghostty-vt.dll` with the binding's `dynamic` tag, since MinGW's linker cannot finish Zig's static archive, built with `-Dsimd=false` because the SIMD UTF-8 path crashed in that DLL, runs the packages that support Windows, runs [[scripts/windows_smoke.sh]] — `umb.exe` creating a workspace over the pipe, `remote.*` answering `NOT_IMPLEMENTED` because the remote module is not wired there, `--takeover` exiting 69 — and builds `umbral-desktop.exe`, whose icon group [[packaging/desktop/syso_test.go#TestTheWindowsExecutableEmbedsTheKitIcon_REQ_PKG_005]] compares with the kit's (REQ-PKG-005).

## A plugin is a manifest installed by digest

A plugin adds commands, MCP servers, skills, detection manifests and `ctrl+alt+` keys by declaring them; the daemon runs none of its code (REQ-PLG-001, delta `2026-10-plugins`).

[[internal/plugins/adapters/pluginstore/pluginstore.go#Service#Inspect]] reads the bundle with the skill store's reader and digest, parses `umbral-plugin.toml` with unknown keys refused, and [[internal/plugins/domain/plugin.go#Check]] validates every contribution before the manifest is shown, so an install never fails late. [[internal/plugins/adapters/pluginstore/pluginstore.go#Service#Install]] takes only the inspected digest, refuses a taken name, key, server or skill before writing, then records the copy as `installing` and adds each server and skill through their own modules. Inspect also runs [[internal/mcp/manager.go#Manager#Check]] on each server, so a URL or secret reference `mcp.server.add` would refuse is refused before the user confirms; `umb plugin install` prints every server's `env_refs`, since a `stdio` server starts at install. When [[internal/plugins/adapters/pluginstore/pluginstore.go#Service#contribute]] fails, [[internal/plugins/adapters/pluginstore/pluginstore.go#Service#undo]] removes only what this install added, and a row a crash left `installing` is undone by [[internal/plugins/adapters/pluginstore/pluginstore.go#Service#Recover]]. [[internal/plugins/adapters/pluginstore/pluginstore.go#Service#drop]] takes a declared server only while it is still untrusted and a skill only while it holds the plugin's digest, so what the user made trusted or replaced stays.

A plugin's servers go through [[internal/plugins/domain/plugin.go#Server#AddParams]], which always sets `untrusted` (REQ-PLG-002). Its commands are the user's: `plugin.run` splits a pane with the argv, `plugin.install`, `remove` and `run` are refused to an agent's terminal, and `umb_plugin_change` in [[internal/security/domain/policy_destructive.go#DefaultDestructivePatterns]] makes an agent's `umb plugin …` ask. Detection files from [[internal/plugins/adapters/pluginstore/pluginstore.go#Service#DetectionFiles]] are layered at start between the built-in manifests and the local ones. The TUI's [[internal/tui/plugins.go#Model#pluginKey]] types a bound command at the prompt without Enter, because the TUI addresses sessions, not the tree, and only when [[internal/tui/adapters/ghosttyvt/screen.go#Screen#AtPrompt]] says the cursor is at an OSC 133 prompt, never into a full-screen program.

## Pane graphics reach only a client that asks

A pane's Kitty graphics escapes reach a client whose `system.hello` lists `graphics`; any other sees `[image]` where an image is displayed (REQ-PLG-003, delta `2026-10-pane-graphics`).

[[internal/sessions/domain/graphics.go#GraphicsFilter]] is a byte-level state machine kept per subscription, so an escape cut across PTY reads after the snapshot is still recognised, CAN or SUB cancels one, a batch with no escape passes without a copy, and it buffers no payload. [[internal/sessions/domain/graphics.go#GraphicsFilter#finish]] writes [[internal/sessions/domain/graphics.go#GraphicsPlaceholder]] for `a=T` on an image's last chunk or `a=p`, and nothing for transmissions, queries, deletions or `U=1` placements. The subscription's writer filters each batch for a connection without `graphics`, and `session.subscribe` filters the snapshot. The relay's hello to a host carries the client's `graphics` through [[internal/api/conn.go#conn#clientCapabilities]], so a host filters for the same clients. Neither the TUI nor the desktop asks for it.


## The TUI draws outside text without control characters

Text the TUI did not write is drawn without escape, control or format characters, so output a program forges cannot move the frame or restyle its chrome (REQ-TUI-001).

[[internal/tui/agent.go#sanitize]] drops CSI and OSC sequences, other escapes, C0 and C1 controls, DEL and format runes such as bidi overrides; [[internal/tui/agent.go#oneLine]] also collapses whitespace and newlines. Model text, approvals and diffs go through the first; names, titles and errors through the second. A block's command is the OSC 633;E text any output can forge, so [[internal/tui/model.go#Model#renderBlockList]] makes it one line and cuts it by runes with [[internal/tui/agent.go#truncate]], and [[internal/tui/model.go#Model#renderStatus]] makes the status line one line too (T-HRD-38). `umb block last` prints a block's command and cwd through [[cmd/umb/skill.go#printable]], since they go straight to the user's terminal. The stored command keeps the shell's text: each client sanitises what it draws.
