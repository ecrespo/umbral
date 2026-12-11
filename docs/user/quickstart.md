# Quickstart

This guide takes you from a fresh installation to running shell blocks, asking a local model questions, and reviewing your first agent change in five minutes.

## 1. Check the daemon

Run:

```bash
umb status
```

If `umbrald` is not running yet, `umb` starts it automatically and prints a summary:

```text
umbrald 0.1.0, up 0s
sessions alive: 0
threads running: 0
sandbox: enforcing (landlock)
frames: limit 4.0 MiB · largest in 0 B, out 0 B · refused 0 in, 0 out · near limit 0
```

You do not need any configuration file to use Umbral as a terminal.

## 2. Launch the TUI

```bash
umbral-code
```

You immediately get a durable shell session backed by `libghostty-vt`. Try:
- Run a couple of shell commands (`ls`, `git status`). Umbral's shell integration (bash, zsh, fish) automatically captures each command as a **block** with its command line, working directory, exit code, duration, and output.
- Press `ctrl+b` to toggle the **block list**; use `ctrl+p` and `ctrl+g` to jump between blocks.
- Press `ctrl+s` to split the pane or `ctrl+t` to open a new tab.
- Press `ctrl+q` to quit the TUI. Your shells keep running inside `umbrald` — open `umbral-code` again or inspect them with `umb workspace list`.

## 3. Connect a local model (Ollama)

To enable the agent, create `~/.config/umbral/models.toml` (on macOS: `~/Library/Application Support/Umbral/models.toml`; on Windows: `%APPDATA%\Umbral\models.toml`):

```toml
[router]
policy = "local-first"
offline = false

[classes]
fast = ["ollama/qwen2.5-coder:1.5b"]
code = ["ollama/gpt-oss:20b"]

[[providers]]
id = "ollama"
type = "ollama"
base_url = "http://127.0.0.1:11434"
[providers.options]
num_ctx = 32768
keep_alive = "10m"
```

Replace the model names with any models you have pulled in Ollama (`ollama list`). See [`examples/models.toml`](../../examples/models.toml) and [Model Providers](providers.md) for LM Studio, llama.cpp, embedded GGUF, Hugging Face, and OpenRouter.

Restart `umbrald` cleanly so it loads the new provider file:

```bash
pkill -INT umbrald
umb status
```

`providers:` should now list `ollama (ok)`.

## 4. Ask the agent from the CLI (`umb ai`)

`umb ai` runs a read-only ephemeral turn and attaches piped `stdin` automatically:

```bash
go test ./... 2>&1 | umb ai "Summarize the failing tests and suggest the most likely cause."
```

Or inspect the last command block from inside an Umbral pane:

```bash
umb block last --json | umb ai "Why did this command fail?"
```

`umb ai` streams the answer to `stdout`, never modifies files, and exits `0` on `end_turn` or `1` on error.

## 5. Use the agent panel in `umbral-code`

1. Inside `umbral-code`, press `ctrl+space` to open the **agent panel**.
2. Type a request (for example: *"Add a unit test for the parser"*) and press `enter`.
3. When the agent wants to edit a file or run a command, it pauses and requests an **approval**:
   - Press `ctrl+e` to view the unified diff.
   - Press `ctrl+y` to approve once, `ctrl+r` for the thread, `ctrl+l` to remember always, or `ctrl+x` to deny.
4. Press `esc` to close the panel and return to your terminal.

## 6. Isolate an agent in a git worktree

Inside a git repository, give a thread its own isolated copy so the agent never edits your working tree directly:

```bash
# Create a thread with an isolated git worktree
umb thread create --worktree --title "refactor parser"

# Drive the thread and wait for it to finish or ask for approval
umb thread send thr_01... "Refactor parseLine to handle empty input" --wait done,blocked

# Review the diff hunk by hunk, then land as a single squash commit
umb worktree list
umb worktree diff wtr_01...
umb worktree merge wtr_01...
```

## Next steps

- Learn all TUI chords and the desktop client in [TUI and Desktop Clients](tui-and-desktop.md).
- Configure remote providers safely with your OS keyring in [Model Providers](providers.md).
- Understand permissions, sandboxing, and `egress_log` in [Security and Privacy](security-and-privacy.md).
- Browse every CLI command in the [CLI Reference](../reference/cli.md).
