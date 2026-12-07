---
name: umbral-multiroot-workflows
description: Orchestrate multi-repository workspaces and multimodal context (+ Add Context for folders, files, and images) in Umbral with explicit 1-by-1 folder write approval. Use whenever updating packages, refactoring code, or running tests across multiple separate repositories or debugging with screenshots/images.
version: 1.0.0
---

# Umbral Multi-Root & Multimodal Workflows

Use this skill when working across multiple separate directories/repositories in one Umbral workspace, or when combining files and screenshots/images in a single agent thread.

## Core Principles

1. **No single-directory lock-in:** A workspace can attach any number of independent repository folders (`folder`), individual files (`file`), and images (`image`) anywhere on disk—except `/` and Umbral's protected config/data/runtime or `$HOME/.ssh`/`$HOME/.gnupg` paths (`REQ-WS-010`, `REQ-SEC-025`).
2. **Explicit 1-by-1 write approval:** Every newly attached folder starts **read-only (`[RO]`)**. Only folders explicitly approved by the user (`[RW]`, `write_approved = true`) enter `WriteRoots` for `security.Decide()`. Protected paths and `.git` control files remain blocked across every root (`REQ-SEC-025`, `REQ-SEC-027`).
3. **Multimodal image bounds:** Attached images are validated by magic bytes (`image/png`, `image/jpeg`, `image/webp`, `image/gif`; SVG rejected), capped at 10 MiB per image, 4 images per turn, and 16 MiB total. Umbral routes automatically to a vision-capable model while honoring `router.offline`.

## Attaching Multi-Repo Context

- **Desktop:** Click **`+ Add Context`** → `Folder (Repository)`, `Files`, or `Images`. Answer the 1-by-1 write approval dialog for each folder (`Approve Write (RW)` or `Keep Read-Only (RO)`). Click any chip's `[RO]`/`[RW]` badge to toggle write permission later, or `×` to detach.
- **TUI:** Press **`ctrl+a`** in the agent panel to attach folders (with `[y/N]` 1-by-1 write approval and `w` toggle), files, images, or blocks.
- **CLI:**
  ```bash
  umb workspace context add w1 --folder /path/to/repo-a
  umb workspace context add w1 --folder /path/to/repo-b
  umb workspace context ls w1
  umb workspace context approve w1 <wctx_id>
  umb ai "compare API contracts" --folder /path/to/repo-a --folder /path/to/repo-b --image mockup.png
  ```

## Playbook: Cross-Repository Dependency Upgrade & Validation

When asked to upgrade dependencies and verify builds/tests across multiple attached repositories:

1. **Inventory every attached root from `<workspace_roots>`:** Note each root's absolute path, `[RW]`/`[RO]` permission state, git branch/dirty state, and detected ecosystem (`go`, `node`, `python`, `rust`, `java`, `ruby`, `php`, `make`).
2. **Respect `[RO]` boundaries:** If a repository that requires edits is attached `[RO]`, do not attempt silent writes—ask the user to approve write access (`[RW]`) for that specific root or confirm per-action approvals.
3. **Create a structured plan (`plan_update`):** Add one checklist step per repository (inspect outdated deps → upgrade manifests → update breaking API call sites → run tests/linters).
4. **Target each root explicitly with `run_command(cwd=...)`:**
   - Pass the repository's absolute root path in `cwd` rather than chaining fragile `cd` commands across repos.
   - Always run the ecosystem's native test and build suite (`go test ./...`, `npm test`, `pytest`, `cargo test`) after upgrading each repo.
5. **Cross-check shared contracts:** If Repo A is a library/backend consumed by Repo B, validate Repo B's integration tests after Repo A's update.
6. **Report per-repository results clearly:** Summarize upgraded versions, required code adaptations, test/lint pass evidence, and any skipped `[RO]` roots.
