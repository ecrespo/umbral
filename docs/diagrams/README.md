# Diagrams

> Version 3.1 (2026-12-05): audited every module against `develop` (`188/192` tasks built, 38 `internal/` packages, 17/17 CI green). Upgraded `umbral-architecture` to **v3.1** (all F0–F3 & H1–H4 components solid, including `background` `bgj_`, `mcpserver`/`acpserver`, and pure-Go `wazero` WASM; explicit dashed **Pending · Release 0.1 Gates** box for `T-REL-01`, `T-REL-02`, `T-HRD-01`, `T-PKG-05`, F2b–F2f close QA, and 2nd security audit) and upgraded `umbral-agent-harness-loops` to **v2.0** (Loops 1–4, `internal/harness`, `internal/traces`, `internal/evals`, `internal/triggers`, `F3a` background jobs, and `F3b` MCP/ACP server all marked solid; pending manual QA marked dashed). Re-rendered SVGs and 2× HiDPI PNGs with embedded Virgil font and full strokes.
>
> Version 3.0 (2026-12-05): updated `umbral-architecture` to mark Loop Engineering, Agent Harness & `agentevals` (`H1`–`H4`) as built, and added the approved **Phase F3 Platform** architecture (`DD-020` Background Agents `bgj_` + git worktrees, `DD-021` MCP & ACP Server over stdio + loopback HTTP, `DD-022` pure-Go `wazero` WASM plugins).
>
> Version 2.0 (2026-12-04): updated `umbral-architecture` to reflect closed F0–F1, built F2/Hardening modules (`umbral-desktop` pure-Go Fyne v2, worktrees, Landlock/seccomp/sandbox-exec, Model Relay, native Anthropic/OpenAI/Google Gemini/xAI providers + OAuth 2.0, 5 built-in ACP manifests, multi-platform packaging), and the specified **Agent Harness, Four-Loop Stack & Agent Evals** layers (`H1`–`H4`). Added dedicated `umbral-agent-harness-loops` infographic.
>
> Version 1.2 (2026-09-27): F0 marked closed; modules not built yet are drawn dashed; the four F1 deltas of 2026-09-26 are in.
>
> Version 1.1 (2026-09-20): includes the `workspaces`, `waits`, `integrations` and `notify` modules and the phase boxes updated to specs 1.1.

| File | What it is |
|---|---|
| `umbral-architecture.excalidraw` | Editable source of the system architecture infographic (v3.1). Open it at <https://excalidraw.com> (menu → Open) or with the Excalidraw extension for VS Code. |
| `umbral-architecture.svg` | Vector render with the embedded Virgil font. |
| `umbral-architecture.png` | High-DPI raster of `umbral-architecture.svg`, embedded in the root `README.md`. |
| `umbral-agent-harness-loops.excalidraw` | Editable source of the Four-Loop Stack, Composable Agent Harness, and Local Trace → `agentevals` Flywheel diagram (v2.0). |
| `umbral-agent-harness-loops.svg` | Vector render of the Agent Harness & Loops diagram with the embedded Virgil font. |
| `umbral-agent-harness-loops.png` | High-DPI raster of `umbral-agent-harness-loops.svg`, embedded in the root `README.md`. |

The SVG and PNG files are regenerated from the `.excalidraw` scenes; after editing either `.excalidraw` file, re-export its SVG and PNG and replace both files.

The embedded Virgil font is © Excalidraw, licensed under the SIL Open Font License 1.1.
