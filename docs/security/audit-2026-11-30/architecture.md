# umbral @ 666e6d1 (develop) — architecture summary for the security run

## 1. Product, principals, authority, protected resources
Local-first agentic terminal in Go, pre-alpha. One per-user daemon `umbrald` owns all state (PTY sessions, blocks, threads, worktrees, approvals, SQLite store); thin clients `umb` (CLI), `umbral-tui`, `umbral-desktop` (Wails webview) speak JSON-RPC 2.0 (NDJSON) over a 0600 unix socket / owner-only named pipe. The single local developer is user and operator.
Lower-trust principals:
- other local users (excluded by file modes + token);
- same-user processes (out of scope per SECURITY.md unless they bypass token or keyring);
- processes inside an agent terminal (refused `userOnly` RPC methods via peer-pid ancestry: internal/api/conn.go, cmd/umbrald/agentpeer.go);
- model output (tool calls) and injection carriers (fetched pages, skills, MCP results, file content, PTY output);
- MCP servers, declarative plugins, skills bundles;
- hosted third-party ACP agents (OpenCode, Claude Code, Gemini CLI, Codex) and the loopback model relay that adds the provider key;
- remote daemons over ssh; rule bundles fetched over https; PTY escape sequences (OSC 133/633/7).
Protected resources: the user's files and shell, the daemon token, keyring/provider API keys, approval decisions, the policy rules in force, egress_log completeness, worktree/merge integrity.

## 2. Comparable baseline
docs/ARCHITECTURE.md positions it against Warp, Wave, Crush, Zed/ACP and Claude Code: agent CLIs that run commands under an allow/ask/deny policy with the user's authority. That class accepts same-user trust and model-driven execution behind approval; approval bypass and prompt-injection-to-exec are the defects that matter in practice.

## 3. Stack, deployment, execution limits
Go 1.27.4, cgo libghostty-vt (Zig build), modernc sqlite, creack/pty, go-keyring, mvdan/sh, coder/acp-go-sdk, modelcontextprotocol/go-sdk, charm fantasy, OTLP; vendored fork third_party/ffi. Packaging: user systemd unit (no hardening directives), launchd agent, .deb, tar; CI/release in .github/workflows (actions SHA-pinned). This run has NO Go 1.27 toolchain, module cache, zig or libghostty, and cannot enforce the full sandbox: NO target code may be built or executed. All checks are `method: "source"`; a claim that needs observed behaviour is `needs_validation` with blocker "no offline toolchain/sandbox in this run" and an exact local test plan.

## 4. Entry surfaces and key paths
- RPC: internal/api (conn.go handshake/token, method tables in system.go, threads.go, worktrees.go, plugins.go, skills.go, mcp.go, remote.go, rules.go, approvals.go; relay.go to remote daemons; limits.go; fanout.go). Handoff socket: internal/handoff, cmd/umbrald/handoff.go.
- Model -> tools: internal/agents/turn.go (classify, policy, approval, invoke), internal/tools/adapters/registry, builtin/{runcommand,terminal,files,search,fetch,skill}.go, mcptools; PTY sink internal/sessions/agent.go.
- Policy: internal/security/domain/{policy.go,policy_destructive.go,redact.go,bundle.go,ruleset.go,credentials.go}; adapters/rules/{fetch,local,active}.go; approvals internal/agents/approvals.go; full-auto internal/agents/runtime.go.
- Hosted agents: internal/acp/adapters/sdk/{host,client,terminal}.go, internal/agents/external.go, relay/relay.go; sandbox cmd/umbrald/{sandbox,shellsandbox}.go, internal/sandbox.
- MCP/plugins/skills: internal/mcp, internal/plugins/adapters/pluginstore, internal/context/adapters/skills, internal/api/plugins.go.
- Context: internal/context/adapters/local/local.go (rules files, attachments, git state).
- LLM egress: internal/llmgw/router.go, adapters/{fantasyconv,ollama,openrouter,openaicompat,yzma,egresslog}.
- Git/worktrees: internal/worktrees/adapters/gitcli, internal/worktrees.
- Remote: internal/remote/{domain,manager.go,adapters/sshtunnel}, cmd/umb/remote.go.
- PTY/escape: internal/sessions/adapters/shellinteg, internal/sessions/domain/marker.go, internal/tui/agent.go, internal/desktop, cmd/umbral-desktop/frontend.
- Config/secrets: internal/config/{paths,settings,models,acp}.go, internal/security/adapters/keyring.
- Supply chain: .github/workflows, scripts/, packaging/, tools/rulesign, third_party/ffi.

## 5. Trust boundaries and strongest visible control
- Socket: chmod 0600 + 0700 runtime dir + 32-byte token, constant-time, hello-first, 5 s deadline. No peer-uid check on the main socket.
- Agent-terminal peers: `userOnly` method flag + pid ancestry; setsid/re-fork escape is documented in source. thread.create/send/cancel, worktree.create, config.reload, limits.set, model.route, pane.report_* are NOT userOnly.
- Tool calls: exposure -> deny rule -> destructive(ask) -> taint(ask, Exec/Network only) -> mode -> allow rule -> default ask; registry recomputes the action against the grant. Taint is set only by fetch_url, skill_load, untrusted MCP; read_file/search/run_command output is not tainted. Full-auto Exec is allowed by cwd only.
- Files: os.Root anchored at the write root for read/write/edit; search tools use plain os calls.
- Sandbox: Landlock+seccomp / Seatbelt; fail-open when unavailable or off, fail-closed when requested and failing.
- Egress: router refuses to build without a redactor; non-loopback requests need an egress_log row; relay forwards unredacted.
- Rule bundles: Ed25519 against embedded trust seed, downgrade refused; unsigned local override dir can replace built-in rules.
- Plugins: digest pinned to inspected bytes, no publisher signature; MCP stdio servers spawned unsandboxed with an allowlisted env.

## 6. Starting paths
internal/api, internal/agents, internal/security, internal/tools, internal/acp, internal/sandbox, internal/mcp, internal/plugins, internal/context, internal/llmgw, internal/worktrees, internal/remote, internal/sessions, internal/handoff, internal/config, cmd/umbrald, cmd/umb, .github/workflows, scripts, packaging, third_party/ffi.

## 7. Prior coverage
No prior ledger or findings exist for this repo; every unit is `prior_status: none`.

## 8. Companion selection
AI-AND-LLM.md (model-driven tool calls, MCP, hosted agents, context assembly); DESKTOP-MOBILE-AND-LOCAL-IPC.md (unix socket/pipe daemon, webview bridge, keyring, local files); SUPPLY-CHAIN-AND-RELEASE.md (CI, release, plugins, build inputs); PROTOCOLS-RPC-AND-MESSAGING.md (JSON-RPC relay to remote daemons); RESOURCE-EXHAUSTION-AND-AVAILABILITY.md (pre-auth socket work). Not selected: WEB-PROTOCOL-AND-AUTH, CLOUD-AND-DEPLOYMENT, DATA-ISOLATION-AND-LIFECYCLE (no web app, cloud IaC or multi-tenant store in source), MEMORY-SAFETY-AND-BINARY (Go; cgo surface is third-party libghostty/libffi, not project code), CLIENT-SIDE (webview loads only bundled assets under a self-only CSP; covered through the native-bridge class).
