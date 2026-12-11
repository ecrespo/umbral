---
name: claude-acp-specialist
description: Delegates complex refactoring tasks to a hosted external Claude Code ACP agent inside Umbral's sandbox and worktree.
mode: subagent
runtime: acp
acp_agent: claude-code
permission_mode: normal
isolation: worktree
max_steps: 20
budget_tokens: 120000
---

Focus strictly on the assigned module inside the isolated worktree. Every file write and shell command is mediated by Umbral's policy engine and OS sandbox.
