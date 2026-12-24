# Tasks — `2026-12-rich-chat-media-and-artifacts`

> **Delta:** `changes/2026-12-rich-chat-media-and-artifacts/delta-spec.md` (`DD-043`)
> **Status:** Closed 2026-12-13 — folded into ratified `specs/` and archived

---

## Phase 1 — Rich Chat UI in `umbral-desktop`: Inline Image Thumbnails, Lightbox & Markdown Rendering

### [x] 2026-12-13 T-RCM-01 · Chat history inline image thumbnails, modal lightbox & Save As
- **What:** Map `attachments` from `thread.get` and optimistic send onto `ThreadMessage`; render a wrapped `flowWrapLayout` strip of `96×72` `canvas.Image` thumbnails beneath user messages (with graceful missing-file chip fallback); clicking a thumbnail opens a modal lightbox preview with filename/size and **Save as…** (`dialog.NewFileSave`).
- **REQ:** REQ-DSK-022
- **Files:** `cmd/umbral-desktop/fyneapp/{threads.go,context_composer.go,media_lightbox.go,chat_rich_media_test.go,i18n.go}`
- **Depends on:** Delta `2026-12-rich-chat-media-and-artifacts` approval
- **Done:** `TestDesktopChatHistoryImageThumbnailsAndLightbox_REQ_DSK_022` passes under `-race`.

### [x] 2026-12-13 T-RCM-02 · Markdown rendering for assistant & system chat messages (raw Markdown Copy preserved)
- **What:** Render `assistant` and `system_note` rows in `ThreadsView` via `widget.NewRichTextFromMarkdown` (`TextWrapWord`), keeping **Copy** bound to the exact unmodified raw Markdown source and keeping streaming updates flicker-free and race-free.
- **REQ:** REQ-DSK-022
- **Files:** `cmd/umbral-desktop/fyneapp/{threads.go,chat_rich_media_test.go}`
- **Depends on:** T-RCM-01
- **Done:** `TestDesktopChatMarkdownRenderPreservesRawCopy_REQ_DSK_022` passes under `-race`; `golangci-lint` and `scripts/desktop_imports.sh` green.

---

## Phase 2 — Multimodal Audio & Video End-to-End + Voice Notes & Playback

### [x] 2026-12-13 T-RCM-03 · Validated `audio` & `video` attachments in context domain, local reader & JSON-RPC v1.84
- **What:** Add `KindAudio` & `KindVideo` magic-byte sniffers (`SniffAudioMIME`, `SniffVideoMIME`) and bounds (`20 MiB`/2 audio, `32 MiB`/1 video, `40 MiB` combined) in `internal/context`, wire local file reading in `internal/context/adapters/local`, accept `audio`/`video` in `internal/api/threads.go` (`sendAttachments`, `REQ-SEC-031` confinement) & `schema.go`, and document in `specs/api/umbral-daemon-api-v1.md` v1.84.
- **REQ:** REQ-CTX-010
- **Files:** `internal/context/{domain/attachment.go,domain/media_attachment_test.go,adapters/local/local.go}`, `internal/api/{threads.go,schema.go,threads_wire_test.go}`, `specs/api/umbral-daemon-api-v1.md`
- **Depends on:** Delta approval
- **Done:** `TestAudioAndVideoAttachmentSniffingBoundsAndWire_REQ_CTX_010` passes under `-race`; `task schema` green.

### [x] 2026-12-13 T-RCM-04 · Multimodal `MediaPart` gateway forwarding (`fantasy.FilePart`) & provider capability disclosure
- **What:** Add `MediaPart` & `Message.Media` to `internal/llmgw/domain`, forward via `fantasy.FilePart` in `internal/llmgw/adapters/fantasyconv`, declare `AudioInput`/`VideoInput` model capabilities, wire `internal/agents/{runtime.go,turn.go}` to attach audio/video media to turns, and fail fast with clear `unsupported_media` guidance listing compatible configured models when the active provider/model lacks support.
- **REQ:** REQ-LLM-012
- **Files:** `internal/llmgw/{domain/stream.go,adapters/fantasyconv/fantasyconv.go,adapters/fantasyconv/fantasyconv_media_test.go}`, `internal/agents/{runtime.go,turn.go,media_turn_test.go}`
- **Depends on:** T-RCM-03
- **Done:** `TestMultimodalMediaForwardingAndUnsupportedModelDisclosure_REQ_LLM_012` passes under `-race`.

### [x] 2026-12-13 T-RCM-05 · Cross-platform no-CGo `VoiceRecorder`, inline `AudioPlayer` & `VideoPoster` helpers for Desktop
- **What:** Implement mockable, process-hygiene-safe controllers in `cmd/umbral-desktop/fyneapp/{media_audio.go,media_video.go}`: WAV 16 kHz mono recorder (`pw-record`/`arecord`/`ffmpeg` -> `$XDG_CACHE_HOME/umbral/recordings/`, `0600`), single-active inline audio player (`pw-play`/`paplay`/`aplay`/`afplay`/`ffplay -nodisp`) with pure-Go WAV duration + `ffprobe` fallback, and cached `ffmpeg` video poster extractor (`-protocol_whitelist file,pipe`) + `ffplay`/OS player launcher.
- **REQ:** REQ-DSK-023
- **Files:** `cmd/umbral-desktop/fyneapp/{media_audio.go,media_video.go,media_av_test.go}`
- **Depends on:** T-RCM-02
- **Done:** `TestDesktopVoiceRecorderAudioPlayerAndVideoPoster_REQ_DSK_023` passes under `-race` with zero leaked subprocesses.

### [x] 2026-12-13 T-RCM-06 · Desktop composer `🎙` voice recording, audio/video attach & inline chat media cards
- **What:** Wire **Attach Audio** / **Attach Video** (`+ Add Context`, Drag & Drop, clipboard file URI), composer **🎙 Record** (`● Recording 00:08`, **Stop**, **Cancel**), inline audio cards (`▶/⏹`, duration, progress, **Save as…**), and video poster cards (`160×96` poster, duration badge, **▶ Play**, **Save as…**) into `context_composer.go`, `threads.go`, `app.go` (close cleanup), and `i18n.go`.
- **REQ:** REQ-DSK-023
- **Files:** `cmd/umbral-desktop/fyneapp/{context_composer.go,threads.go,app.go,i18n.go,media_av_test.go}`
- **Depends on:** T-RCM-04, T-RCM-05
- **Done:** `TestDesktopChatVoiceNoteAudioPlaybackAndVideoPosterCard_REQ_DSK_023` passes under `-race`.

---

## Phase 3 — Persistent Downloadable Thread Artifacts, CLI Parity, Docs & Spec Fold

### [x] 2026-12-13 T-RCM-07 · Migration `0023_thread_artifacts.sql`, `publish_artifact` built-in tool, API v1.84 §5.66 & prompt guidance
- **What:** Add `0023_thread_artifacts.sql` (`thread_artifacts`) & schema v1.37; implement `domain.Artifact`, `threadstore` CRUD, `Service.PublishArtifact`/`ListArtifacts`, `$XDG_DATA_HOME/umbral/artifacts/<thread_id>/` immutable `0600` storage + cascade delete cleanup; implement confined `publish_artifact` tool (`internal/tools/adapters/builtin/artifact.go`); wire `thread.artifacts.list`, `thread.get` `artifacts`, and `thread.artifact_created` in `internal/api/` + `cmd/umbrald/`; update `internal/context/domain/templates/system.tmpl` with deliverable/presentation publishing guidance.
- **REQ:** REQ-AGT-020
- **Files:** `internal/store/migrations/0023_thread_artifacts.sql`, `specs/data-model/umbral-schema.md`, `internal/agents/{domain/artifact.go,ports/store.go,adapters/threadstore/,service.go}`, `internal/tools/{ports/,adapters/builtin/artifact.go,adapters/builtin/artifact_test.go,adapters/builtin/builtin.go}`, `internal/context/domain/templates/system.tmpl`, `internal/api/{threads.go,notify.go,schema.go}`, `cmd/umbrald/`
- **Depends on:** T-RCM-03
- **Done:** `TestPublishArtifactConfinementPersistenceAndCascade_REQ_AGT_020` passes under `-race`; `task schema` green.

### [x] 2026-12-13 T-RCM-08 · Desktop Artifact cards & collapsible `Artifacts (N)` tray + CLI `umb thread artifacts` parity
- **What:** Add `ThreadArtifactsList` to `internal/desktop/` & `fyneapp.BridgeClient`; render inline artifact cards and collapsible `Artifacts (N)` tray in `ThreadsView` with **Open** (confined to `$XDG_DATA_HOME/umbral/artifacts/`), **Download / Save as…** (`dialog.NewFileSave`), inline media preview/playback when artifact is image/audio/video, and live `thread.artifact_created` refresh; add `umb thread artifacts list|export` and `--audio`/`--video` on `umb ai`/`umb thread send`.
- **REQ:** REQ-DSK-024, REQ-CLI-014
- **Files:** `internal/desktop/artifacts.go`, `cmd/umbral-desktop/fyneapp/{bridge_iface.go,artifacts.go,artifacts_test.go,threads.go,i18n.go}`, `cmd/umb/{thread.go,ai.go,artifacts_test.go}`
- **Depends on:** T-RCM-06, T-RCM-07
- **Done:** `TestDesktopArtifactCardsOpenAndSaveAs_REQ_DSK_024` and `TestUmbThreadArtifactsAndMediaCLI_REQ_CLI_014` pass under `-race`.

### [x] 2026-12-13 T-RCM-09 · Real-daemon E2E test for multimodal audio/video & downloadable thread artifacts
- **What:** End-to-end test against real `umbrald` verifying audio/video attachment validation + multimodal forwarding, unsupported-model disclosure, `publish_artifact` confinement (`../` & `~/.ssh` refused), immutable copy survival after source removal, `thread.artifacts.list`/`thread.get`/`thread.artifact_created`, and cascade cleanup of SQLite rows + artifact files on `thread.delete`.
- **REQ:** REQ-CTX-010, REQ-LLM-012, REQ-AGT-020
- **Files:** `cmd/umbrald/rich_media_artifacts_e2e_test.go`
- **Depends on:** T-RCM-07, T-RCM-08
- **Done:** `TestRichMediaAndThreadArtifactsEndToEnd_REQ_AGT_020` passes under `-race`.

### [x] 2026-12-13 T-RCM-10 · User docs, `umbral-core-guide` skill, spec fold (`DD-043`), delta archive & CI verification
- **What:** Update `docs/user/tui-and-desktop.md`, `docs/reference/cli.md`, and `assets/skills/umbral-core-guide/`; fold `DD-043`, PRD §6.27 (`REQ-DSK-022`…`024`, `REQ-CTX-010`, `REQ-LLM-012`, `REQ-AGT-020`, `REQ-CLI-014`), Schema v1.37, API v1.84, and `T-RCM-01`…`10` into ratified `specs/`; archive delta to `changes/_archive/2026-12-rich-chat-media-and-artifacts/`; rebuild local binaries and verify all CI gates 25/25 green.
- **REQ:** Art. 1, Art. 2, Art. 9
- **Files:** `docs/**`, `assets/skills/umbral-core-guide/*`, `specs/**`
- **Depends on:** T-RCM-01 … T-RCM-09
- **Done:** Full CI green across all gates.

---

## Traceability matrix

| REQ | Tasks | Verification |
|---|---|---|
| REQ-DSK-022 | T-RCM-01, T-RCM-02 | `TestDesktopChatHistoryImageThumbnailsAndLightbox_REQ_DSK_022`, `TestDesktopChatMarkdownRenderPreservesRawCopy_REQ_DSK_022` |
| REQ-CTX-010 | T-RCM-03, T-RCM-09 | `TestAudioAndVideoAttachmentSniffingBoundsAndWire_REQ_CTX_010` |
| REQ-LLM-012 | T-RCM-04, T-RCM-09 | `TestMultimodalMediaForwardingAndUnsupportedModelDisclosure_REQ_LLM_012` |
| REQ-DSK-023 | T-RCM-05, T-RCM-06 | `TestDesktopVoiceRecorderAudioPlayerAndVideoPoster_REQ_DSK_023`, `TestDesktopChatVoiceNoteAudioPlaybackAndVideoPosterCard_REQ_DSK_023` |
| REQ-AGT-020 | T-RCM-07, T-RCM-09 | `TestPublishArtifactConfinementPersistenceAndCascade_REQ_AGT_020`, `TestRichMediaAndThreadArtifactsEndToEnd_REQ_AGT_020` |
| REQ-DSK-024 | T-RCM-08 | `TestDesktopArtifactCardsOpenAndSaveAs_REQ_DSK_024` |
| REQ-CLI-014 | T-RCM-08 | `TestUmbThreadArtifactsAndMediaCLI_REQ_CLI_014` |
