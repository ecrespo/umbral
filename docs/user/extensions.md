# MCP, Skills, Plugins, and Remotes

Umbral connects safely with external tools and knowledge — **MCP servers** (both as a client and as a server), reusable **`SKILL.md` Agent Skills**, **declarative & WASM plugins**, external coding agents in panes, and **remote `umbrald` daemons with localhost-only SSH port forwarding**.

---

## 1. MCP Servers (Client Mode — Digest-Pinned Trust)

Umbral connects to both local **stdio** and remote **Streamable HTTP** Model Context Protocol (MCP) servers (`REQ-MCP-001`…`004`).

```bash
# Register a local stdio MCP server with secrets referenced from the OS keyring
umb mcp add github --stdio --env GITHUB_TOKEN=keyring:github/token -- npx -y @modelcontextprotocol/server-github

# Register a Streamable HTTP MCP server
umb mcp add docs --http https://mcp.example.com/v1

# List servers, connection state, and trust state (trusted / held)
umb mcp list

# Inspect every tool's name, description, schema, and canonical SHA-256 digest, then pin trust
umb mcp trust github

# Remove a server
umb mcp remove github
```

### Managing MCP in `umbral-code` and `umbral-desktop`

- **`umbral-code`:** Press **`Alt+E`** to open the MCPs & Skills Manager, or press **`Ctrl+W`** in the agent panel to inspect the next held server's full tool listing & `sha256:` digest and **`Ctrl+V`** to trust that exact digest (if a listing overflows the panel without full visibility, `Ctrl+V` is disabled and you use `umb mcp trust` instead).
- **`umbral-desktop`:** Open the **`MCP`** tab (badge shows the number of held servers), click **Show tools** to inspect sanitized definitions and the exact digest, then click **Trust these tools**.

### Security Model for MCP

1. **Held (untrusted) by default:** Newly added servers expose zero tools to agents until explicitly trusted.
2. **Cryptographic digest pinning (`REQ-SEC-006`):** Trust binds to the SHA-256 digest over every tool's name, description, and JSON input schema. If an upstream server silently mutates a tool description or schema (rug-pull attack), the digest no longer matches and Umbral immediately re-holds the server.
3. **Host-side only (`userOnly`):** `mcp.server.add`, `mcp.server.trust`, and `mcp.server.remove` answer `PERMISSION_DENIED` to any call coming from an agent terminal.
4. **Per-agent MCP scoping:** Declarative agent profiles (`.umbral/agents/*.md`) can restrict `mcp_servers: [...]` so specialist subagents see only the MCP servers they need.

---

## 2. Exposing Umbral as an MCP or ACP Server

External IDEs or orchestrators can connect **into** `umbrald` using Umbral's built-in MCP or ACP server (`REQ-MCPS-001`…`003`, `REQ-ACPS-001`…`002`):

```bash
# Standard stdio transport (default, zero open TCP ports)
umb mcp serve
umb acp serve

# Opt-in loopback-only Streamable HTTP with Bearer authentication
export UMBRAL_SERVER_TOKEN="choose-a-strong-random-token"
umb mcp serve --http 127.0.0.1:8787 --token-env UMBRAL_SERVER_TOKEN
```

Non-loopback bind addresses are strictly refused. Every response is scrubbed through `security.Redactor`, and every mutating action passes through `umbrald` and `security.Decide()`.

---

## 3. Agent Skills (`SKILL.md`)

Skills are reusable instruction packages structured as a directory containing `SKILL.md` (YAML frontmatter with `name`, `description`, optional `version`) plus optional `references/` or `scripts/` files (`REQ-SKL-001`…`004`).

### Embedded Built-in Skills

`umbrald` ships embedded built-in skills (including **`umbral-core-guide`**, which teaches agents how to operate `umb`, `umbral-code`, `umbral-desktop`, agents, hooks, and worktrees). You can export built-ins to reuse them in other tools:

```bash
umb skill export-builtins ~/.agents/skills
```

### Installing, Inspecting & Invoking Skills

```bash
# Inspect manifest, file list, size, and SHA-256 before installing
umb skill inspect ./my-skill

# Install a local skill directory (prompts unless --yes)
umb skill install ./my-skill
umb skill install ./my-skill --replace --yes

# List, read body, toggle, or remove
umb skill list
umb skill show my-skill --body
umb skill disable my-skill
umb skill enable my-skill
umb skill remove my-skill
```

- **Invoke in chat:** Type **`/skill <name> <task>`** in `umbral-code` or `umbral-desktop` (or assign `skills: [my-skill]` inside `.umbral/agents/<name>.md`).
- **Interactive management:** Press **`Alt+E`** in `umbral-code` or open the **`Skills`** tab in `umbral-desktop`.
- **Tamper verification:** Umbral hashes every file in the skill at install time and re-verifies the digest on every `skill_load`. Modified or injected files are refused with `VALIDATION_ERROR`, and skill catalog descriptions are delimited inside `<skills>` blocks as untrusted third-party text.

---

## 4. Declarative & Pure-Go WASM Plugins

Umbral supports both declarative plugins (custom pane commands, `ctrl+alt+<key>` bindings, MCP/skill bundles) and sandboxed **pure-Go `wazero` WASM plugins** (which can also back `handler_type = "wasm"` lifecycle hooks):

```bash
umb plugin inspect ./my-plugin
umb plugin install ./my-plugin
umb plugin list
umb plugin show my-plugin
umb plugin run my-plugin open-logs --pane w1:p1
umb plugin remove my-plugin
```

See [Platform F3 (Background Jobs, MCP/ACP Server & WASM)](platform-f3.md) for WASM plugin details.

---

## 5. External Agent Pane Integrations

When running third-party coding agents inside standard Umbral panes, Umbral detects them automatically and lets them report live status and notifications:

```bash
umb pane report_state blocked --source claude-code --agent claude --message "Approve bash command"
umb pane release_state --source claude-code
umb agent explain w1:p1
umb notify "Build complete" --source ci-watch --body "All tests passed" --sound done
```

See [External Agent Integration Prompts](../integration-prompts.md) for copy-pasteable snippets.

---

## 6. Remote Daemons over SSH & Localhost Port Forwarding

### Remote `umbrald` over SSH

Attach remote Linux or macOS machines over your existing OpenSSH config (`~/.ssh/config`, SSH agent, ProxyJump) with zero exposed TCP ports:

```bash
umb remote add prod-box ssh://deploy@10.0.1.20
umb remote list
umb remote remove prod-box
```

You can also switch execution targets directly in `umbral-code` (**`Alt+H`** / `/target`) or `umbral-desktop` (**`This Computer` / `SSH Host`** selector with TOFU host-key verification).

### Active TCP Port Discovery & Localhost-Only SSH Port Forwarding (`REQ-RMT-010`, `REQ-RMT-011`)

Umbral discovers listening TCP ports inside managed PTY process trees (up to 16 ports per pane) and lets you forward remote loopback ports over your authenticated SSH connection:

```bash
# Forward remote 127.0.0.1:8080 to local 127.0.0.1:8080 (always binds strictly to 127.0.0.1)
umb forward add prod-box --remote-port 8080 --local-port 8080

# List and remove active forwards
umb forward list
umb forward remove fwd_01...
```

In `umbral-desktop`, detected port badges appear on the terminal header — click any badge to create a localhost-only tunnel in one click. All tunnels bind strictly to `127.0.0.1` and tear down automatically on disconnect or shutdown.

---

## Related Guides

- [Declarative Lifecycle Hooks](hooks.md) — `PreToolUse`, `PostToolUse`, `WorktreeCreate`, and SHA-256 trust pinning.
- [Agents, Subagents, and Multi-Provider Routing](agents-and-subagents.md) — Scoping MCP servers and skills per agent profile.
- [Umbral Code & Umbral Desktop Guide](tui-and-desktop.md) — Shortcuts for MCP trust, skills, and SSH targets.
- [CLI Reference (`umb`)](../reference/cli.md) — Complete flag reference.
