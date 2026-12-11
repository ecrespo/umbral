# Delta: Proactive Context Compaction & On-Demand `thread.compact`

- **ID:** `2026-12-proactive-context-compaction`
- **Date:** 2026-12-11
- **Status:** `RATIFIED` (Tech Lead standing instruction, approved by user)
- **Related REQs:** `REQ-CTX-004`, `REQ-HRN-004`, `REQ-AGT-008`, `REQ-CLI-009`, `REQ-DSK-001`, `REQ-TUI-001`
- **Specs touched:**
  - `specs/api/umbral-daemon-api-v1.md` (v1.76: §2, §5.58 `thread.compact`, Change Log)
  - `specs/technical/umbral-architecture.md` (§5.3c Budget and compaction)

## Context & Root Cause

During real-world multi-step agent sessions (e.g., classifying and moving 50+ PDFs with `gemini/gemini-3.1-flash-lite`, whose context window is 1,048,576 tokens), threads routinely exhausted their 400,000-token thread budget (`BUDGET_EXCEEDED`) without context compaction ever firing:

1. Automatic compaction in `internal/agents/turn.go` compared the estimated request size solely against the model's full `Window()` (1M+ tokens), ignoring the thread's token budget (`BudgetTokens`) and skipping compaction completely when `Window() == 0`.
2. Zero-cost `MicroPruneToolOutputs` (`REQ-HRN-004`) only executed *after* the request already exceeded `Window() - Reserve`, so large stale tool outputs were resent verbatim on every subsequent step.
3. Summarization always called the `"fast"` model class with no fallback to the thread's own model, causing compaction to fail in single-model / single-provider setups.
4. Users had no way to compact an active session proactively on demand (`thread.compact` / `/compact`) before approaching the token budget.

## Decisions

1. **Smart automatic compaction window + `[agents] compact_threshold_tokens`:**
   - Add optional `[agents] compact_threshold_tokens` to `config.toml` (`8000..10000000`, default `0`).
   - When `0`, the runtime computes a soft compaction window bounded by the thread's token budget: `clamp(thread.BudgetTokens / 6, 24000, 64000)` (64,000 when `BudgetTokens <= 0`).
   - The effective compaction window is `min(modelWindow, soft)` when `modelWindow > 0`, and `soft` when `modelWindow == 0`, so both 1M-window models and unknown-window models compact proactively while small-window models preserve their native window bound.
2. **Proactive zero-cost micro-pruning & idempotent checkpoints:**
   - `CompactCacheSafe` runs `MicroPruneToolOutputs` (>2 KiB outside the last 6 messages) proactively when estimated prompt tokens exceed `ProactivePruneThreshold` (`min(16000, available/2)`), without spending an LLM call and while keeping `req.System` byte-for-byte immutable for prompt caching.
   - `withSummaryCheckpoint` replaces any existing leading checkpoint message rather than duplicating it across steps of the same turn.
3. **Summarizer fallback:**
   - When summarizing for compaction, try the `"fast"` class first; if no candidate is available or the call fails (other than context cancellation), fall back to the thread's own `(ModelClass, Model)`.
4. **On-demand `thread.compact` RPC (§5.58, API v1.76):**
   - Additive JSON-RPC v1 method `thread.compact` (`userOnly`, allowed for `cli`, `tui`, `desktop`).
   - Params: `{thread_id, focus?}` (`focus` optional guidance, max 1000 chars).
   - Result: `{before_tokens, after_tokens, compacted, summary_preview?}`.
   - Refuses with `CONFLICT` while a turn is running/queued or awaiting approval, `NOT_FOUND` for unknown thread, `VALIDATION_ERROR` for empty `thread_id`, oversized `focus`, or hosted ACP threads.
   - Returns `{before_tokens, after_tokens, compacted: false}` when fewer than 4 messages exist after the last compaction checkpoint.
   - Persists the summary as a `RoleSystemNote` message in the existing `messages` table (zero SQLite migration, DD-007) and publishes `context.compacted`.
5. **Client surfaces:**
   - CLI: `umb thread compact <thread_id> [--focus "..."] [--json]`.
   - Desktop (`umbral-desktop`): `/compact [focus]` in chat composer and `+ Add Context` → `/ Actions`; `Compact` button on the budget-reached banner; live rendering of `context.compacted` notifications.
   - TUI (`umbral-tui`): `/compact [focus]` in agent panel composer and live rendering of `context.compacted` notifications.
