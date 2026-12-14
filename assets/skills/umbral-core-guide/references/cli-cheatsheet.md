# Umbral CLI (`umb`) Cheatsheet

## Exit Codes (`sysexits.h`)
- `0`: command succeeded
- `1`: validation error, policy refusal, wait timeout, or daemon error
- `69` (`EX_UNAVAILABLE`): `umbrald` could not be reached or autostarted within 3s

Pass `--json` to any supported subcommand for stable machine-readable output.

## Command Families

| Family | Purpose | Key Examples |
|---|---|---|
| `status` | Daemon health, providers, sandbox, MCP | `umb status --json` |
| `about` / `version` | App metadata & bare version | `umb about --json`, `umb version` |
| `workspace` / `tab` / `pane` / `layout` | Workspace tree, split resize & portable layouts | `umb workspace create`, `umb pane split w1:p1`, `umb pane resize w1:p1 --ratio 0.4`, `umb layout export w1:t1 --json` |
| `workspace context` | Multi-root folders, files, images & 1-by-1 write approval | `umb workspace context add w1 --folder /repo`, `umb workspace context approve w1 <id>` |
| `block` | Command block history & FTS5 search | `umb block last`, `umb block get <blk_id>`, `umb block search "<query>"` |
| `ai` | One-shot read-only prompt (supports `--folder`, `--file`, `--image`) | `umb ai "summarize" --file README.md --image ui.png` |
| `thread` / `wait` | Scriptable agent turns, 1:N pane bindings, artifacts, delete & fork | `umb thread create --pane w1:p1`, `umb thread panes attach <id> w1:p2`, `umb thread artifacts list <id>`, `umb thread artifacts export <id> <art_id> --out deck.html`, `umb thread delete <id>`, `umb thread fork <id> --step 2` |
| `worktree` | Git worktree isolation & review | `umb worktree list`, `umb worktree diff <wt_id>`, `umb worktree merge <wt_id>` |
| `auth` / `provider` / `model` | Keyring/OAuth auth, provider tests & model routing | `umb auth status`, `umb auth login gemini`, `umb model list`, `umb model route` |
| `policy` / `rules` | Explain decisions & manage signed rule bundles | `umb policy explain`, `umb rules status` |
| `skill` | Inspect, install, toggle & export Agent Skills | `umb skill list`, `umb skill export-builtins ~/.agents/skills` |
| `agent` | Declarative multi-agent/subagent profiles & heterogeneous model routing | `umb agent list`, `umb agent create ...`, `umb agent import .claude/agents` |
| `hook` | Declarative lifecycle hooks, SHA-256 trust pinning & dry-run tests | `umb hook list`, `umb hook trust <id> --sha256 <hex>`, `umb hook test <id>` |
| `index` | Local hybrid semantic code index (FTS5 + local embeddings RRF) | `umb index build`, `umb index status`, `umb index search "<query>"`, `umb index clear` |
| `mcp` / `acp` | MCP client/server & ACP external agents | `umb mcp trust <name>`, `umb mcp serve`, `umb acp serve` |
| `plugin` | Declarative & pure-Go WASM plugins | `umb plugin list`, `umb plugin install <path>` |
| `config` / `onboarding` | View/update settings, live reload, onboarding status & local Git history | `umb config show`, `umb config set router.offline true`, `umb onboarding status`, `umb config log`, `umb config rollback <rev>` |
| `trace` / `eval` | Local trajectory inspection & agentevals grading | `umb trace list`, `umb trace export <id>`, `umb eval run <dataset>` |
| `trigger` / `bg` | Opt-in event triggers & background worktree jobs | `umb trigger list`, `umb bg submit ...`, `umb bg list` |
| `remote` | Federated remote daemons over SSH | `umb remote add prod ssh://user@host`, `umb remote list` |
| `usage` / `limits` | Token/cost breakdown & RPC frame limits | `umb usage --period 7d`, `umb limits --json` |
| `api` | Live JSON Schema of daemon protocol | `umb api schema --json` |
