# Extensions, Integrations, and Remotes

Umbral is designed to connect safely with your existing tools — MCP servers, reusable `SKILL.md` skills, declarative plugins, external coding agents running in panes, and remote `umbrald` daemons over SSH.

## MCP servers (with digest-pinned trust)

Umbral supports both local **stdio** and remote **HTTP** Model Context Protocol (MCP) servers.

```bash
# Register a local stdio MCP server with secrets referenced from the OS keyring
umb mcp add github --stdio --env GITHUB_TOKEN=keyring:github/token -- npx -y @modelcontextprotocol/server-github

# Register an HTTP MCP server
umb mcp add docs --http https://mcp.example.com/v1

# List servers and their connection / trust state
umb mcp list

# Inspect discovered tools and record trust for the exact manifest digest
umb mcp trust github

# Remove a server
umb mcp remove github
```

### How MCP trust works

1. **Untrusted by default:** Adding an MCP server does **not** expose its tools to the agent. Until you review and trust the server, the agent cannot invoke any tool it offers.
2. **Digest-pinned:** `umb mcp trust` (or `ctrl+w` in `umbral-code`, or the MCP trust dialog in `umbral-desktop`) computes a cryptographic digest over the server's tool names, descriptions, and schemas. If an upstream update changes any tool definition, the digest no longer matches and Umbral automatically revokes trust until you review the new manifest.
3. **Host-side only:** Calls to `mcp.server.add`, `mcp.server.trust`, and `mcp.server.remove` are rejected with `PERMISSION_DENIED` if invoked from inside an agent's terminal.

## Skills (`SKILL.md`)

Skills are reusable instruction packages stored as a directory containing `SKILL.md` (with YAML frontmatter declaring `name` and `description`) plus optional supporting files.

```bash
# Inspect and install a local skill directory (prompts for confirmation unless --yes)
umb skill install ./my-skill
umb skill install ./my-skill --replace --yes

# Manage installed skills
umb skill list
umb skill show my-skill --body
umb skill disable my-skill
umb skill enable my-skill
umb skill remove my-skill
```

Security properties of Umbral skills:

- **Digest verification:** Umbral hashes every file in the skill at install time and re-verifies the digest on load. Tampered files are refused rather than silently injected into prompts.
- **Untrusted delimiting:** Third-party skill instructions are clearly delimited in the model prompt so they cannot impersonate system policy.
- **Per-skill toggle:** Disable a skill without deleting it whenever you do not want it in context.

## Declarative plugins

Declarative plugins bundle custom pane commands, optional keyboard shortcuts (`ctrl+alt+<key>` in `umbral-code`), and optional MCP server or skill contributions without running arbitrary code inside `umbrald`.

```bash
# Preview what a plugin declares before installing
umb plugin inspect ./my-plugin

# Install, inspect, or remove a plugin
umb plugin install ./my-plugin
umb plugin list
umb plugin show my-plugin
umb plugin remove my-plugin

# Run a command contributed by a plugin (defaults to $UMBRAL_PANE_ID)
umb plugin run my-plugin open-logs --pane w1:p1
```

Because plugins are declarative, `umb plugin inspect` shows every command, binding, and contributed resource before you approve installation.

## External agent integrations (pane state & notifications)

When you run third-party agents (such as Claude Code, Codex, Gemini CLI, or OpenCode) inside regular Umbral panes, Umbral automatically detects known agents and also lets those tools report live state and notifications directly to the daemon:

```bash
# Report that an external agent in the current pane is waiting for user input
umb pane report_state blocked --source claude-code --agent claude --message "Approve bash command"

# Release the override when the agent finishes
umb pane release_state --source claude-code

# Inspect why Umbral detected (or did not detect) an agent in a pane
umb agent explain w1:p1

# Post a foreground client notification
umb notify "Build complete" --source ci-watch --body "42 tests passed" --sound done
```

See [External Agent Integration Prompts](../integration-prompts.md) for copy-pasteable hook snippets and system prompts for Claude Code, Codex, and OpenCode.

## Remote daemons over SSH

You can attach a remote Linux or macOS machine running `umbrald` over your existing OpenSSH configuration (`~/.ssh/config`, SSH agent, ProxyJump) without exposing any TCP port:

```bash
# Register a remote host
umb remote add prod-box ssh://deploy@10.0.1.20

# List remote hosts and link state (connected / disconnected)
umb remote list

# Remove a remote host
umb remote remove prod-box
```

How remote links work:

1. Your local `umbrald` invokes `ssh` (configurable via `[remote] ssh` in `config.toml`) to run `umb remote endpoint` (`[remote] umb`) on the remote host.
2. `umb remote endpoint` returns the remote daemon's socket path and auth token over the SSH stdout channel; the local daemon validates the socket path strictly and tunnels JSON-RPC traffic over SSH.
3. Remote workspaces, tabs, and panes appear in your local tree with host-prefixed IDs. If the SSH link drops, subscribed panes emit `session.unsubscribed` (`reason: "remote_disconnected"`) and re-sync automatically once `remote.state_changed` reports `connected`.

## Related guides

- [TUI and Desktop Clients](tui-and-desktop.md) — Interactive shortcuts for MCP trust (`ctrl+w`, `ctrl+v`) and plugins (`ctrl+alt+<key>`).
- [External Agent Integration Prompts](../integration-prompts.md) — Ready-to-use hooks for Claude Code, Codex, and OpenCode.
- [CLI Reference (`umb`)](../reference/cli.md) — Exact flags for `mcp`, `skill`, `plugin`, `remote`, `pane`, and `notify`.
