---
name: umbral-safety-sandbox-worktrees
description: Apply Umbral's agent safety model—permission modes, security.Decide(), destructive-command floors, git worktree isolation with hunk review, on-demand kernel/QEMU sandboxing (sandbox_run), and egress_log privacy. Use when configuring safe autonomy, explaining why a tool asked or was denied, isolating risky refactors, or running untrusted code.
version: 1.0.0
---

# Umbral Safety, Sandboxing & Git Worktrees

Use this skill to keep every agent turn safe, auditable, and strictly within Umbral's security boundaries (Constitution Articles 4 and 5).

## Permission Modes & Non-Negotiable Floors

- **`ask` (default):** Every `WriteFS`, `Exec`, and `Network` tool call prompts for explicit human approval.
- **`normal`:** Read-only tools auto-run; writes and commands ask.
- **`auto-edit`:** File edits inside approved `WriteRoots` auto-run; `Exec` and destructive actions still ask.
- **`full-auto`:** Allowed **only** inside a kernel-confined sandbox or disposable git worktree.

Three hard floors apply in **every** mode (even `auto-edit` and `full-auto`):
1. **Destructive-command floor (`REQ-SEC-005`):** Shell commands are parsed via `mvdan.cc/sh/v3/syntax` to catch destructive patterns and evasions (`rm -rf`, `git push --force`, `mkfs`, etc.).
2. **Protected paths (`REQ-SEC-025`):** `$XDG_CONFIG_HOME/umbral`, `$XDG_DATA_HOME/umbral`, `$XDG_RUNTIME_DIR/umbral`, `$HOME/.ssh`, and `$HOME/.gnupg` are write-protected (`AllowAlways = false`).
3. **Git control files (`REQ-SEC-027`):** Unasked writes to `.git/*` and `.gitmodules` are blocked to prevent hook/filter injection.

Diagnose any policy outcome without executing the action:
```bash
umb policy explain --thread <thr_id> --tool run_command --target "rm -rf build"
```

## Isolating Changes with Git Worktrees

For multi-file refactors or parallel threads on the same repository:
1. Create a worktree-backed thread so the main working tree stays untouched:
   ```bash
   umb worktree create --repo /path/to/repo --branch feat/refactor
   ```
2. Review diffs hunk-by-hunk in Desktop (`Worktrees` tab) or CLI (`umb worktree diff <wt_id>`), rejecting unwanted hunks before landing.
3. Squash-merge approved changes (`umb worktree merge <wt_id>`) or discard cleanly (`umb worktree discard <wt_id>`).

## On-Demand & Taint-Escalated Sandboxing

- **`sandbox_run` tool:** Run untrusted build scripts, fuzzers, or third-party tests inside an isolated environment:
  - `isolation: "kernel"` — Landlock + seccomp (Linux), `sandbox-exec` (macOS), or Job Objects (Windows).
  - `isolation: "vm"` — Cross-OS QEMU MicroVM (`-net none`, `-nodefaults`, scoped `virtio-9p` mount, hard timeout).
- **Taint escalation (`REQ-SBX-011`):** When a turn reads untrusted external data (`fetch_url`, MCP output, user-installed skills, or `run_command` output), `[sandbox] mode = "auto"` escalates subsequent shell execution into kernel confinement automatically.
- Check live kernel/VM confinement availability with `umb status --json`.

## Privacy & Signed Rules

- Work offline end-to-end with local providers (`ollama`, `llama.cpp`, `lmstudio`, `yzma`) and `[router] offline = true`.
- Verify every outbound model or rule-bundle request is redacted and logged in `egress_log` (Art. 4).
- Verify active signed rule bundles with `umb rules status --json`.
