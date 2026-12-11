# Configuring model providers

Umbral's agent talks to language models through *providers* you declare in one file.
This guide covers:
- writing that file;
- storing keys safely;
- staying offline;
- reading what the daemon thinks of each provider.

The reference is Tech Design §5.1. `examples/models.toml` is a complete, commented starting
point, and a test loads it exactly as shipped.

## Where the file lives

`$XDG_CONFIG_HOME/umbral/models.toml`, usually `~/.config/umbral/models.toml`, beside
`config.toml`. Without it, Umbral has no providers: the terminal works, but the agent cannot
answer.

```sh
mkdir -p ~/.config/umbral
cp examples/models.toml ~/.config/umbral/models.toml
```

**The daemon reads the file when it starts, and can reload it live.** After editing
`models.toml` or `config.toml`, apply changes without restarting `umbrald`:

```sh
umb config reload
```

`config.reload` (§5.28) validates both files before applying anything — if any provider entry is
invalid or contains a plaintext secret, nothing is applied and the error names the exact field.

## The shape

```toml
[router]
policy = "local-first"          # local-first | cost | quality
offline = false                 # true: only providers whose base_url is loopback
max_cost_usd_per_thread = 1.5   # what one thread may spend; leave out for no cap

[classes]                       # fast | code | plan | embed — candidates in order
fast = ["ollama/qwen2.5-coder:1.5b"]
code = ["ollama/gpt-oss:20b", "openrouter/moonshotai/kimi-k2"]

[[providers]]
id = "ollama"                   # a-z, 0-9, _ and -; unique
type = "ollama"                 # ollama | openai-compat | lmstudio | llamacpp | openrouter | yzma | anthropic | openai | google | xai
base_url = "http://127.0.0.1:11434"
[providers.options]             # tuning for the adapter, never a credential
num_ctx = 32768
keep_alive = "10m"

[[providers]]
id = "openrouter"
type = "openrouter"
base_url = "https://openrouter.ai/api/v1"
api_key = "keyring:umbral/openrouter"
```

- **A class lists candidates as `<provider id>/<model>`**, in order of preference.
  - A thread uses its class: `code` by default. The agent's compaction uses `fast`.
  - The router takes the first candidate that is up and can do what the call needs, such as
    tool calls.
  - It falls back to the next candidate on a 429, a 5xx, a transport error, an empty stream or
    a slow first token. It does not fall back once a token has reached you.
- **Model names are what the provider lists.** Inspect the live catalog or routing plan from the CLI:
  ```sh
  umb model list
  umb model route code
  umb provider list
  umb provider test anthropic
  ```
- **`[providers.options]`** go to the adapter. For Ollama, `num_ctx` sets the context window on
  every request (default 32768, capped at the model's own) and `keep_alive` how long the model
  stays loaded.
- **The file is strict TOML, validated against a schema.** The daemon refuses to start, and says
  why, when the file has:
  - an unknown key, type, class or policy;
  - a provider without `id` or `base_url`;
  - two providers with the same `id`.

  An absent file is fine; a broken one is not, because a guessed configuration would route
  your code somewhere you did not choose.

## Keys: never in the file

`api_key` is a **reference**, never the key itself:

| Reference | Meaning |
|---|---|
| `keyring:<service>/<account>` | An entry in the OS keyring. A path with no `/` is an account of the `umbral` service. |
| `env:<VAR>` | An environment variable. Only accepted as a fallback; see below. |

Store a key in the keyring using `umb auth set-key` (reads silently from the TTY or `--stdin`,
never as a command-line argument):

```sh
# Interactive no-echo prompt (Linux, macOS, Windows):
umb auth set-key anthropic
umb auth set-key openai
umb auth set-key gemini
umb auth set-key grok
umb auth set-key openrouter

# Or from a password manager / pipe:
pass show api/anthropic | umb auth set-key anthropic --stdin
```

Then reference it in `models.toml`:

```toml
[[providers]]
id = "anthropic"
type = "anthropic"                        # defaults to https://api.anthropic.com
api_key = "keyring:umbral/anthropic"

[[providers]]
id = "openai"
type = "openai"                           # defaults to https://api.openai.com/v1
api_key = "keyring:umbral/openai"

[[providers]]
id = "gemini"
type = "google"                           # defaults to https://generativelanguage.googleapis.com
api_key = "keyring:umbral/google"

[[providers]]
id = "grok"
type = "xai"                              # defaults to https://api.x.ai/v1
api_key = "keyring:umbral/xai"
```

## OAuth 2.0 login (PKCE and Device Code)

Providers that support OAuth 2.0 can authenticate through `umbrald` using `[providers.oauth]`
instead of `api_key`. Umbral supports three presets:
- `google`: Google OAuth 2.0 PKCE loopback (`127.0.0.1:0`) for Gemini / Vertex AI;
- `openrouter`: OpenRouter's official PKCE exchange (stores the returned key in the OS keyring);
- `custom`: Generic OAuth 2.0 / OIDC with `flow = "pkce"` or `flow = "device"` (RFC 8628) for
  enterprise gateways or user-configured OAuth clients.

```toml
[[providers]]
id = "gemini-oauth"
type = "google"
[providers.oauth]
preset = "google"
client_id = "<your-google-desktop-oauth-client-id>"
# Optional client_secret must also be a keyring reference, never plaintext:
# client_secret = "keyring:umbral/google-client-secret"
```

Sign in, check status, and revoke tokens from the CLI:

```sh
umb auth login gemini-oauth        # opens browser (or pass --no-browser on headless hosts)
umb auth status
umb provider test gemini-oauth
umb auth logout gemini-oauth
```

Tokens are stored exclusively in the OS keyring (`umbral/oauth/<provider>`), refreshed
automatically in single-flight before expiry, logged in `egress_log` (with secrets redacted), and
strictly refused while `router.offline = true`.

## Managing providers from Desktop and TUI

- **Fyne Desktop (`umbral-desktop`):** open the **Providers** tab in the right side panel to view
  every configured provider's live auth status, enter API keys through a masked password input,
  start or cancel OAuth 2.0 logins with live polling, run **Test** probes, revoke credentials, and
  trigger **Reload Config**.
- **Bubble Tea TUI (`umbral-code`):** enter agent mode (`ctrl+space`) and press `alt+p` to open the
  **Providers & Auth** view. Use `up`/`down` to pick a provider, `k` for masked API key entry, `l`
  for OAuth login (`c` to cancel), `t` to test connectivity, `d` to delete key / logout, `r` to
  reload configuration, and `esc` to close.
- **Hosted ACP agents behind Model Relay:** `claude-code`, `codex`, `gemini-cli`, `grok`, and
  `opencode` ship with built-in ACP manifests. Setting `relay = "<provider-id>"` on an
  `[[acp.agents]]` entry routes the agent's model traffic through Umbral's per-thread loopback
  relay with native Anthropic (`x-api-key`), Google (`x-goog-api-key`), OpenAI/xAI (`Bearer`), and
  dynamic OAuth token injection so the hosted agent never receives your real credential.

**A key written in the clear refuses its own entry, not the file.** That provider is left out,
reported `down` with `plaintext_secret`, and the log names the field and what to write instead.
It never repeats the value. Every other provider still loads. An option whose name looks like a
credential (`token`, `secret`, `password`, `auth`…) is refused the same way.

**A machine without a keyring** (a container, a bare SSH session) can use the environment, if
you allow it in `config.toml`:

```toml
[secrets]
allow_env = true
```

With that, `api_key = "env:OPENROUTER_API_KEY"` works only while the keyring is unreachable,
and the provider shows `degraded` with `env_secret`. The environment is the weaker store, since
every child process inherits it. Without `allow_env`, an `env:` reference is `down` with
`env_secret_not_allowed`.

## Local, remote and offline

**A provider is local when its `base_url` is a loopback address** (`127.0.0.1`, `::1`,
`localhost`). Everything else is remote.

Every request to a remote provider is recorded **before it is sent** in `egress_log`, with:
- the host;
- the bytes;
- a SHA-256 of the payload;
- the provider;
- the thread.

The payload is redacted of anything that looks like a secret first.

**`offline = true`** discards every remote candidate.
- A remote provider is never contacted, not even to list its models.
- Its models show as `down` with `offline`.
- A class whose candidates are all remote answers `PROVIDER_UNAVAILABLE`.

Measured on 2026-10-04 (`docs/reports/us003-2026-10-04.md`): twenty agent runs, offline, with a
remote candidate listed first, sent zero requests off the machine.

**A loopback gateway counts as local.** OmniRoute, or a proxy you run yourself, has a loopback
`base_url`. What it forwards to the cloud is invisible to Umbral: `offline` does not stop it,
and its onward requests are not in `egress_log`. The example file keeps it out of every class
for that reason. Leave it out of yours whenever a call must stay on the machine.

**Active AI uses the same `local`.** With `[active_ai] enabled = true` in `config.toml`, a
failed command's text and the end of its output go to the first local candidate of `fast`, and
never to a remote one. A loopback gateway in `fast` is local here too, so keep it out of `fast`
if you turn Active AI on.

## Presets

`examples/models.toml` carries two ready entries (REQ-LLM-007):
- **Hugging Face router**: `type = "openai-compat"`, `base_url = "https://router.huggingface.co/v1"`,
  `api_key = "keyring:umbral/huggingface"`. A `:<backend>` suffix on the model pins the inference
  provider, as in `openai/gpt-oss-120b:cerebras`.
- **OmniRoute**: `type = "openai-compat"`, `base_url = "http://127.0.0.1:20128/v1"`, no key. Set
  the port to your instance's.

## Is it working?

```sh
umb status
```

`providers:` lists each provider with its health and, when its credential is the problem, a
reason:

| Reason | What to do |
|---|---|
| `keyring_unavailable` | No keyring answered. Unlock or install one, or use `allow_env` with `env:` references. |
| `secret_not_found` | The keyring answered, but has no such entry. Check the service and account. |
| `keyring_error` | The keyring failed for another reason; the daemon's log has it. |
| `plaintext_secret` | `api_key` holds a key. Move it to the keyring and write a `keyring:` reference. |
| `env_secret` | Working, from the environment, because the keyring is unavailable (`degraded`). |
| `env_secret_not_allowed` | An `env:` reference without `[secrets] allow_env = true`, or with a keyring present. |

The catalog (`model.list`) carries each **model's** health, which is its provider's:
- It starts as `unknown` and becomes `ok` once the provider has answered.
- `down` with `discovery_failed` means the provider did not answer when its models were listed:
  check `base_url` and that the server runs.
- `down` with `offline` is a remote provider while `router.offline = true`, working as intended.

Discovery runs in the background at start, so an empty catalog in the first second can mean it
has not finished.

Ask the agent something to check the whole path:

```sh
echo "hello" | umb ai "Reply with one word."
```

It exits 0 when the model answered. On failure it exits 1, naming what went wrong: for
instance `PROVIDER_UNAVAILABLE` when no candidate of the class is up.

## Cost

Each model call is recorded in `usage` with its tokens and its cost in micro-USD. Local models
cost nothing.

`max_cost_usd_per_thread` caps what one thread may spend, in USD (at most 1e6).
- Before each model call, the agent's own context summaries included, the thread's spend so far
  is checked. A turn that has reached the cap stops with `stop_reason = budget`.
- A `thread.send` to a thread that has already spent it answers `BUDGET_EXCEEDED`.
- `umb ai` starts a new thread each time; a turn of it that reaches the cap exits 1 with
  `budget`.
- The call that crosses the cap is not cut off mid-answer: it finishes and is paid for, and the
  turn stops before the next call. A thread can therefore end slightly above the cap.
- Leave the key out, or set it to 0, for no cap.
- A `config.reload` applies a new cap to the next model call.

Local models cost nothing, so they never reach the cap. The token budget (`budget_tokens`, 400k
by default) and the step limit (`max_steps`) apply as well.
