# Delta `2026-12-multi-root-workspaces-and-multimodal-context`

- **Date:** 2026-12-06
- **Status:** Ratified (Tech Lead explicit approval on 2026-12-06: multi-root workspaces with Antigravity-style `+ Add Context` for Folders, Files, Images, and Mentions in both TUI and Desktop; 1-by-1 explicit write approval per attached folder/repository)
- **Scope:**
  1. **Multi-Root Workspaces & Context Persistence (`REQ-WS-009` … `REQ-WS-011`):**
     - Additive forward-only SQLite migration `0017_workspace_context.sql` (`workspace_context` table) storing multiple attached `folder`, `file`, and `image` items per workspace, with `write_approved` (`0`/`1`, default `0`) so every attached folder starts read-only until individually approved 1-by-1 by the user.
     - JSON-RPC methods `workspace.context.list`, `workspace.context.add`, `workspace.context.remove`, `workspace.context.clear`, `workspace.context.set_write_approved` (§5.55; mutating methods are `userOnly: true`), notification `workspace.context_changed` (§6), and `umb workspace context` CLI.
     - Extends `security/domain.Action` and `tools/domain.Env` with `WriteRoots []string` containing ONLY `write_approved = true` workspace folders (plus thread CWD/worktree), while keeping `REQ-SEC-025` (`ProtectedWrites`) and `REQ-SEC-027` (`GitControlFile`) floors inviolable.
     - Extends `run_command` with optional `cwd` targeting any attached workspace root and injects a `<workspace_roots>` manifest (git branch/dirty state + detected ecosystems) into turn context.
  2. **Multimodal Image Attachments (`REQ-CTX-006`, `REQ-CTX-007`, `REQ-LLM-011`):**
     - Adds `KindImage` with magic-byte MIME validation (`image/png`, `image/jpeg`, `image/webp`, `image/gif`; rejects SVG and unsupported binaries), bounded to <= 10 MiB per image and <= 4 images per message.
     - Wires `llmgw/domain.Message.Images` through `fantasy.FilePart` (Anthropic, OpenAI, Google, xAI, OpenRouter) and Ollama `images[]`, auto-setting `Request.Vision = true` and respecting `router.offline`.
  3. **Antigravity-Style `+ Add Context` UX (`REQ-DSK-009`, `REQ-TUI-006`):**
     - `umbral-desktop`: `+ Add Context` popover menu (`Files`, `Folder`, `Images`, `@ Mentions`, `/ Actions`), native file/folder pickers, 1-by-1 folder write approval prompt, removable workspace & message context chips.
     - `umbral-tui`: interactive `ctrl+a` Add Context overlay (Folders, Files, Images, Blocks), 1-by-1 write approval toggle, and visible chip strip above the composer input.
- **Architecture:** `DD-028` in `specs/technical/umbral-architecture.md`.
- **Tasks:** `T-MW-01` … `T-MW-09` in `specs/tasks/umbral-hardening-tasks.md`.
