# Delta `2026-12-builtin-umbral-skills`

- **Date:** 2026-12-07
- **Status:** Ratified (Tech Lead explicit approval on 2026-12-07: first-party embedded Umbral base skills catalog, Option A `Tainted: false` for compile-time embedded built-ins while keeping `Tainted: true` for all user-installed skills and `security.Decide()` mandatory for every tool)
- **Scope:**
  1. **Embedded Built-in Skills Engine (`REQ-SKL-008`):**
     - Adds leaf embed package `assets/skills` (`builtinskills` in `.go-arch-lint.yml`, mirroring `shell/shell.go`) embedding first-party Umbral base skills via `go:embed`.
     - Adds `Origin` (`"builtin"` | `"user"`) to `context/domain.Skill` and optional wire field `origin` on API §4 `Skill`.
     - Serves built-in skills directly from compile-time `embed.FS` overlay inside `internal/context/adapters/skills` (never copied onto writable disk so on-disk tampering is impossible); persists user enable/disable toggles in SQLite (`source = "builtin:umbral"`); refuses `skill.remove` on unshadowed built-ins with `VALIDATION_ERROR` ("disable it instead"); allows explicit user override via `skill.install --replace`.
     - Adds `tools/ports.SkillOriginReader` (`ReadSkillWithOrigin`) so `skill_load` sets `Tainted: false` strictly for compile-time embedded `builtin` skills (first-party product documentation) and keeps `Tainted: true` for all user-installed skills (`REQ-SKL-005`), while every `run_command`/`WriteFS`/`Exec` action remains unconditionally gated by `security.Decide()`.
  2. **Export & Quick Invocation (`REQ-SKL-009`):**
     - Adds `umb skill export-builtins <dir> [--force] [--json]` (works offline without a running daemon) to export valid Agent Skills (`SKILL.md` + `references/`) for external agents (Antigravity, Claude Code, Codex, OpenCode).
     - Adds `[builtin]` badge and safe actions (Disable/Enable without Remove) in Desktop `Skills` tab (`cmd/umbral-desktop/fyneapp/skills.go`) and TUI `alt+e` (`internal/tui/extensions.go`), plus `/skill <name>` quick-insert in Desktop `/ Actions` and TUI composer.
  3. **Official Umbral Base Skills Catalog (`REQ-SKL-010`):**
     - Ships 5 curated, validated Agent Skills in `assets/skills/`:
       - `umbral-core-guide` (+ `references/cli-cheatsheet.md`, `references/shortcuts.md`)
       - `umbral-multiroot-workflows`
       - `umbral-safety-sandbox-worktrees`
       - `umbral-platform-extensibility`
       - `umbral-remote-ssh-and-recording`
     - Verified at test time against `domain.BundleBuilder` / `ReadBundleFS` rules (valid YAML frontmatter, size/entry limits, zero symlinks, valid reference links).
- **Architecture:** `DD-030` in `specs/technical/umbral-architecture.md`. Zero SQLite schema migrations required.
- **Tasks:** `T-BSK-01` … `T-BSK-04` in `specs/tasks/umbral-hardening-tasks.md`.
