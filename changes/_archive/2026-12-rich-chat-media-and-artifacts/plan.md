# Implementation Plan — `2026-12-rich-chat-media-and-artifacts`

> **Delta:** `changes/2026-12-rich-chat-media-and-artifacts/delta-spec.md` (`DD-043`)
> **Delivery Strategy:** 3 independent PRs into `develop` (one per phase), one commit per task (`T-RCM-01` … `T-RCM-10`), tests written first (TDD), full CI green before each merge.

---

## Phase 1 — Rich Chat UI in `umbral-desktop`: Inline Image Thumbnails, Lightbox & Markdown Rendering (`T-RCM-01` … `T-RCM-02`)

1. **`T-RCM-01` (`REQ-DSK-022`):**
   - Extend `rawThreadMessage` and `ThreadMessage` in `cmd/umbral-desktop/fyneapp/threads.go` with `Attachments []MessageAttachment` (`kind`, `ref`, `bytes`).
   - Populate `Attachments` both when decoding `thread.get` pages and when appending the optimistic user message in `SendPrompt` / `dispatchQueuedPrompts`.
   - Render a wrapped `flowWrapLayout` thumbnail strip (`96×72` `canvas.Image`, clickable) beneath user messages for all `kind == "image"` attachments whose file exists (graceful labeled chip fallback if missing).
   - Clicking a thumbnail opens a modal **Image Lightbox** showing full-size preview (bounded to window dimensions), filename/dimensions/bytes, and a **Save as…** (`dialog.NewFileSave`) button.
2. **`T-RCM-02` (`REQ-DSK-022`):**
   - Replace `widget.NewLabel` with `widget.NewRichTextFromMarkdown` (`Wrapping = fyne.TextWrapWord`) for `assistant` and `system_note` messages in `ThreadsView.renderDetail()`.
   - Keep `Copy` bound to the unmodified raw Markdown source (`rawText`), keep `tool`/`status` rows monospace, and ensure streaming `text_delta` updates stay smooth without visual flicker or race conditions.
   - Add i18n EN/ES strings (`i18n.go`) for lightbox/save labels and comprehensive headless Fyne unit tests (`chat_rich_media_test.go`).

**Phase 1 Exit Gate:** `cd cmd/umbral-desktop && go test -race ./fyneapp/... && golangci-lint run ./...`, `./scripts/desktop_imports.sh`, `task arch`, PR #1 CI 25/25 green → merge to `develop`.

---

## Phase 2 — Multimodal Audio & Video End-to-End + Voice Notes & Playback (`T-RCM-03` … `T-RCM-06`)

3. **`T-RCM-03` (`REQ-CTX-010`):**
   - Extend `internal/context/domain/attachment.go` with `KindAudio = "audio"`, `KindVideo = "video"`, `SniffAudioMIME`, `SniffVideoMIME`, `NewAudioAttachment`, `NewVideoAttachment`, and strict bounds (`MaxAudioBytes = 20 MiB`, `MaxTurnAudio = 2`, `MaxVideoBytes = 32 MiB`, `MaxTurnVideo = 1`, `MaxTurnMediaTotalBytes = 40 MiB`).
   - Extend `internal/context/adapters/local/local.go` to read/validate `KindAudio` and `KindVideo` files safely (regular files only, bounded `io.LimitReader`).
   - Update `internal/api/threads.go` (`sendAttachments`) & `internal/api/schema.go` to accept `kind: "audio"` and `kind: "video"` (both `ref` and `data_b64`), enforcing agent-terminal confinement (`REQ-SEC-031`), and update `specs/api/umbral-daemon-api-v1.md` §4 / §5.20.
4. **`T-RCM-04` (`REQ-LLM-012`):**
   - Add `MediaPart` (`Kind`, `Filename`, `MediaType`, `Data`) and `Media []MediaPart` on `internal/llmgw/domain.Message`, plus `AudioInput` / `VideoInput` flags on `ModelCapabilities` / provider capability resolution.
   - Update `internal/llmgw/adapters/fantasyconv/fantasyconv.go` to forward `Media` parts as `fantasy.FilePart` alongside `Images`.
   - Wire `internal/agents/runtime.go` & `turn.go` to attach validated audio/video `MediaPart` slices to the turn's user message and fail fast with a clear, actionable `VALIDATION_ERROR` (`issue: "unsupported_media"`) naming compatible configured models when the active provider/model lacks audio or video capability.
5. **`T-RCM-05` (`REQ-DSK-023`):**
   - Build `cmd/umbral-desktop/fyneapp/media_audio.go`:
     - Cross-platform `VoiceRecorder` controller (runtime-probed `pw-record` → `arecord` → `ffmpeg` on Linux; `ffmpeg` on macOS/Windows) writing 16 kHz mono WAV into `$XDG_CACHE_HOME/umbral/recordings/voice-HHMMSS-mmm.wav` (`0600`), with live duration callback, `Stop()`, `Cancel()`, and clean shutdown cleanup.
     - Cross-platform `AudioPlayer` controller (single active clip at a time, elapsed progress ticker, clean `Stop()` on switch or window close; `pw-play`/`paplay`/`aplay`/`ffplay -nodisp` on Linux, `afplay` on macOS, `ffplay`/PowerShell on Windows) + pure-Go WAV duration parser with `ffprobe` fallback.
   - Build `cmd/umbral-desktop/fyneapp/media_video.go`:
     - Cached first-frame poster extractor (`$XDG_CACHE_HOME/umbral/thumbs/<sha256>.png` via `ffmpeg -protocol_whitelist file,pipe -ss 00:00:01 -vframes 1`, fallback frame 0) + duration probe (`ffprobe`).
     - Clean video launcher (`ffplay -autoexit` → OS default player fallback).
6. **`T-RCM-06` (`REQ-DSK-023`):**
   - Integrate `+ Add Context` (**Attach Audio**, **Attach Video**), Drag & Drop / clipboard classification (`audio`/`video` extensions), and the composer **🎙 Record** button (`● Recording 00:08` + **Stop** / **Cancel**) into `context_composer.go` & `threads.go`.
   - Render inline audio cards (`▶ Play / ⏹ Stop`, duration, progress bar, **Save as…**) and video poster cards (`160×96` poster thumbnail, duration badge, **▶ Play**, **Save as…**) in both composer chips and chat history messages.
   - Ensure `AudioPlayer.Stop()` and `VoiceRecorder.Cancel()` are wired into Desktop window close lifecycle.

**Phase 2 Exit Gate:** `go test -race ./internal/context/... ./internal/llmgw/... ./internal/agents/... ./internal/api/...`, `cd cmd/umbral-desktop && go test -race ./fyneapp/...`, `task schema`, `task arch`, `golangci-lint`, PR #2 CI 25/25 green → merge to `develop`.

---

## Phase 3 — Persistent Downloadable Thread Artifacts, CLI Parity, Docs & Spec Fold (`T-RCM-07` … `T-RCM-10`)

7. **`T-RCM-07` (`REQ-AGT-020`):**
   - Add forward-only SQLite migration `internal/store/migrations/0023_thread_artifacts.sql` (`thread_artifacts`) and update `specs/data-model/umbral-schema.md` (v1.37).
   - Add `domain.Artifact`, `ArtifactStore` port, SQLite adapter in `internal/agents/adapters/threadstore/`, `Service.PublishArtifact` / `ListArtifacts`, `KindThreadArtifactCreated` bus event, and filesystem cleanup under `$XDG_DATA_HOME/umbral/artifacts/<thread_id>/` on `thread.delete`.
   - Implement built-in `publish_artifact` tool in `internal/tools/adapters/builtin/artifact.go` (workspace/worktree path confinement, symlink & protected-dir rejection, regular-file check, `<= 64 MiB` & `<= 50`/thread bounds, SHA-256 + `0600` immutable copy, `REQ-SEC-035` sanitization).
   - Wire `thread.artifacts.list`, `thread.get` `artifacts`, and `thread.artifact_created` in `internal/api/` + `cmd/umbrald/` (API v1.84 §5.66), and update `internal/context/domain/templates/system.tmpl` to instruct agents to call `publish_artifact` for presentations, reports, diagrams, datasets, and generated media.
8. **`T-RCM-08` (`REQ-DSK-024`, `REQ-CLI-014`):**
   - Add typed `ThreadArtifactsList` to `internal/desktop/` + `fyneapp.BridgeClient`.
   - Render inline artifact cards in `ThreadsView` chat and a collapsible **Artifacts (N)** tray (next to `Plan (X/Y)`), with kind badge, sanitized title, filename, MIME/format, byte size, **Open** (confined strictly to `$XDG_DATA_HOME/umbral/artifacts/`), **Download / Save as…** (`dialog.NewFileSave`), and inline media preview/playback for image/audio/video artifacts; refresh live on `thread.artifact_created`.
   - Add CLI commands `umb thread artifacts list <thread_id>`, `umb thread artifacts export <thread_id> <artifact_id> --out <path>`, and `--audio` / `--video` flags on `umb ai` / `umb thread send` with `--json` and sanitized output.
9. **`T-RCM-09` (`REQ-CTX-010`, `REQ-LLM-012`, `REQ-AGT-020`):**
   - Write real-daemon E2E integration test (`cmd/umbrald/rich_media_artifacts_e2e_test.go`) exercising: audio/video attachment validation & forwarding to a mock multimodal provider, unsupported-media rejection on a text-only provider, `publish_artifact` confinement (rejecting `../` and `~/.ssh`), immutable copy survival after deleting source file, `thread.artifacts.list` & `thread.get` `artifacts`, `thread.artifact_created` notification, and cascade deletion of DB rows + artifact files on `thread.delete`.
10. **`T-RCM-10` (`Art. 1`, `Art. 2`, `Art. 9`):**
    - Update `docs/user/tui-and-desktop.md`, `docs/reference/cli.md`, and `assets/skills/umbral-core-guide/`.
    - Fold `DD-043`, PRD §6.27 (`REQ-DSK-022`…`024`, `REQ-CTX-010`, `REQ-LLM-012`, `REQ-AGT-020`, `REQ-CLI-014`), Schema v1.37, API v1.84, and `T-RCM-01`…`10` into ratified `specs/`.
    - Archive delta under `changes/_archive/2026-12-rich-chat-media-and-artifacts/`, rebuild binaries, and verify full CI 25/25 green.
