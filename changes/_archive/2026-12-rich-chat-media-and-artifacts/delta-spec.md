# Delta Specification — `2026-12-rich-chat-media-and-artifacts`

| Field | Value |
|---|---|
| **Delta ID** | `2026-12-rich-chat-media-and-artifacts` |
| **Design Decision** | `DD-043` — Rich Chat Rendering (Markdown + Inline Image Thumbnails), Audio/Video Media & Voice Notes, and Downloadable Thread Artifacts |
| **Status** | `CLOSED` 2026-12-13 — Phases 1–3 implemented and folded into `specs/` |
| **Date** | 2026-12-13 |
| **Author** | Ernesto Crespo (Tech Lead) · assisted draft |
| **Target Specs** | `specs/prd/umbral-f2.md` (§6.27), `specs/technical/umbral-architecture.md` (`DD-043`), `specs/api/umbral-daemon-api-v1.md` (v1.84 §2, §4, §5.20, §5.23, §5.66, §6), `specs/data-model/umbral-schema.md` (v1.37, Migration `0023_thread_artifacts.sql`), `specs/tasks/umbral-hardening-tasks.md` (`T-RCM-01` … `T-RCM-10`) |

---

## 1. Problem Statement & Technical Feasibility

### Observed UX & Capability Gaps
1. **Plain-text chat transcripts without visual attachments:**
   - Although `umbral-desktop` already previews pasted/attached images as `56×40` thumbnails in the composer (`context_composer.go`) and `thread.get` already returns `Message.Attachments` (`internal/api/threads.go`), sent messages in `ThreadsView` drop `attachments` and render only plain text. Users cannot see the image thumbnails inside the chat history, inspect them at full size, or save them.
   - Assistant replies render through `widget.NewLabel`, displaying raw Markdown tokens (`###`, `**bold**`, fenced code blocks, lists, links) instead of formatted rich text.
2. **No audio or video support in chat (attachments, playback, or voice notes):**
   - `internal/context/domain/attachment.go` accepts only `KindImage` (`png`, `jpeg`, `webp`, `gif`) and `internal/llmgw/domain/stream.go` models only `ImagePart`.
   - Meanwhile, Umbral's underlying gateway library (`charm.land/fantasy` v0.48.4) already translates `fantasy.FilePart` for multimodal `audio/*`, `video/*`, and `application/pdf` across supporting providers (Gemini natively accepts `image/*`, `audio/*`, `video/*`; OpenAI and OpenRouter natively accept `audio/wav` and `audio/mpeg`).
   - Users cannot attach audio/video files, record a voice message (`🎙`) directly in the chat composer, play audio inline inside the chat, or preview/play video attachments.
3. **No first-class downloadable artifacts produced by agents:**
   - When an agent generates a deliverable for the user (such as an HTML/Reveal presentation, a `.pptx`/`.pdf` deck, a Markdown/PDF report, a diagram `.svg`/`.png`, a spreadsheet `.csv`/`.xlsx`, or a generated audio/video clip), it only prints a filesystem path inside text. There is no persistent artifact list on the thread, no inline deliverable card in chat, and no one-click **Open** or **Download / Save as…** flow.

### Technical Feasibility Assessment (**HIGH — Zero New CGo Dependencies**)

| Area | Current State in Repo | Gap to Close | Risk |
|---|---|---|---|
| Chat history thumbnails & Markdown | `thread.get` already returns `Message.Attachments` (`kind`, `ref`, `bytes`); `savePastedImage` persists pasted images in `$XDG_CACHE_HOME/umbral/pasted/`; Fyne v2.8.4 ships `widget.NewRichTextFromMarkdown` + `canvas.Image` + `dialog.NewFileSave`. | Map `attachments` onto `ThreadMessage`; render `96×72` thumbnail strip + lightbox modal + Save As; render assistant/system_note messages with `widget.NewRichTextFromMarkdown` while keeping `Copy` on raw Markdown. | **Low** |
| Multimodal Audio/Video in daemon & gateway | `fantasyconv.go` already converts `Message.Images` into `[]fantasy.FilePart{Filename, Data, MediaType}`. | Generalize to `MediaPart` (preserving `Images` compatibility), add `KindAudio` & `KindVideo` with magic-byte sniffing and size/count caps in `internal/context`, `internal/api`, `internal/agents`, and `internal/llmgw`; surface clear capability error when active provider/model does not support audio/video. | **Low** |
| Voice-note recording & inline audio/video playback | Pure-Go Fyne desktop builds run across Linux amd64/arm64, macOS Intel/ARM64, and Windows amd64/arm64 without extra CGo audio headers. | Use runtime-detected OS-native backends (zero new CGo): Linux `pw-record`/`arecord`/`ffmpeg` for 16 kHz mono WAV recording, `pw-play`/`paplay`/`aplay`/`ffplay -nodisp` for inline background audio playback, macOS `afplay`/`ffmpeg`, Windows `ffmpeg`/WinMM; `ffmpeg` cached first-frame poster thumbnail for video cards + `▶ Play` opening `ffplay` / OS default player (hardware-accelerated, full seek/fullscreen controls). | **Low–Medium** |
| Downloadable Thread Artifacts | `internal/store/migrations` is at `0022_thread_panes.sql`; `internal/tools/adapters/builtin` registers confined built-in tools; `internal/agents` emits thread notifications over the bus. | Add forward-only migration `0023_thread_artifacts.sql` (`thread_artifacts`), built-in tool `publish_artifact` (copies validated deliverable under `$XDG_DATA_HOME/umbral/artifacts/<thread_id>/`), `thread.artifacts.list` + `thread.get` `artifacts` + `thread.artifact_created`, prompt guidance in `system.tmpl`, and Desktop inline/tray artifact cards with **Open** and **Save as…**. | **Low** |

**Zero new CGo dependencies** are introduced, keeping `task desktop`, Linux ARM64, macOS `.dmg`, Windows `.exe`, Flatpak, Snap, and AppImage builds unchanged. `scripts/desktop_imports.sh` (Art. 3 thin-client boundary) remains intact.

---

## 2. Architecture Overview (`DD-043`)

```mermaid
flowchart LR
  subgraph Desktop["umbral-desktop (Fyne v2 Thin Client)"]
    MD["Rich Chat Renderer (Markdown + Image Thumbs + Lightbox)"]
    VR["Voice Recorder (WAV 16kHz mono via pw-record/arecord/ffmpeg)"]
    MP["Media Cards (Inline Audio Player + Video Poster -> ffplay/OS)"]
    AR["Artifact Cards & Collapsible Tray (Open + Save As)"]
    BR["internal/desktop.Bridge (Typed RPCs)"]
  end
  subgraph Daemon["umbrald (JSON-RPC v1.84)"]
    CTX["context/domain (SniffImage/Audio/Video + Size/Count Caps)"]
    AG["agents.Runtime (Media Attachments + thread_artifacts + Events)"]
    GW["llmgw/fantasyconv (MediaPart -> fantasy.FilePart)"]
    TL["builtin.publish_artifact (Confined Snapshot + MIME + Bounds)"]
    DB[("SQLite WAL: messages + 0023 thread_artifacts")]
    FS[("XDG_DATA_HOME/umbral/artifacts/thread_id/")]
  end

  MD --> BR
  VR --> BR
  MP --> BR
  AR --> BR
  BR --> AG
  AG --> CTX
  AG --> GW
  AG --> DB
  TL --> AG
  TL --> FS
```

### Core Design Decisions

1. **Markdown Rendering & Safe Copy (`REQ-DSK-022`):**
   - `assistant` and `system_note` messages render via `widget.NewRichTextFromMarkdown(m.Text)` with `Wrapping = fyne.TextWrapWord`.
   - Every message row keeps its **Copy** button bound to the exact unmodified raw Markdown source (`rawText`), never lossy flattened text.
   - During live streaming (`text_delta`), the active streaming row updates cleanly without thrashing layout; once finalized (or on throttled ticks), full Markdown renders.
   - `user` messages render text plus a wrapped `flowWrapLayout` strip of `96×72` `canvas.Image` thumbnails for all `kind == "image"` attachments whose local path is readable (falling back gracefully to a labeled chip if the file was removed). Clicking a thumbnail opens a modal lightbox showing the full-resolution preview, file metadata, and a **Save as…** button.

2. **Validated Audio & Video Attachments (`REQ-CTX-010`, `REQ-LLM-012`):**
   - Supported audio formats (magic-byte sniffed): `audio/wav` (`RIFF....WAVE`), `audio/mpeg` (`ID3` / MPEG frame sync), `audio/ogg` (`OggS`), `audio/flac` (`fLaC`), `audio/mp4` / `audio/m4a` (`ftyp`), `audio/webm` (`\x1a\x45\xdf\xa3`).
   - Supported video formats (magic-byte sniffed): `video/mp4` (`ftyp`), `video/webm` (`\x1a\x45\xdf\xa3`), `video/quicktime` (`ftypqt`).
   - Strict resource bounds (Constitution Art. 4 & 5 — prevent OOM / RPC abuse):
     - Audio: `MaxAudioBytes = 20 MiB` per file, `MaxTurnAudio = 2` per turn.
     - Video: `MaxVideoBytes = 32 MiB` per file, `MaxTurnVideo = 1` per turn.
     - Combined binary media payload per turn capped at `MaxTurnMediaTotalBytes = 40 MiB` (image-only turns continue honoring existing `REQ-CTX-007` limits `10 MiB / 4 / 16 MiB`).
     - Agent-terminal peers (`REQ-SEC-031`) remain bounded to `maxAgentAttachments = 8` and confined to the thread's workspace/CWD roots for file-referenced media.
   - `llmgw/domain.Message` gains `Media []MediaPart` (`Kind`, `Filename`, `MediaType`, `Data`) alongside `Images []ImagePart` for backward compatibility; `fantasyconv.go` forwards both as `fantasy.FilePart`.
   - **Provider Capability Disclosure (`REQ-LLM-012`):** Each model/provider adapter declares whether it supports `audio` and `video` input (`Capabilities.AudioInput`, `Capabilities.VideoInput`, defaulting true for Gemini `google` for audio+video and OpenAI/OpenRouter for `audio/wav` & `audio/mpeg`, false for text-only/Anthropic/Ollama unless explicitly enabled in `models.toml`). When a user sends audio or video to a model lacking that capability, the daemon refuses cleanly with a clear, actionable `UNSUPPORTED_MEDIA` / `VALIDATION_ERROR` message telling the user which configured provider/model supports audio/video (no silent data drop, no cryptic HTTP 400).

3. **Desktop Voice-Note Recording & Audio/Video Playback (`REQ-DSK-023`):**
   - **Voice Recorder (`🎙` button in composer):**
     - Click `🎙` to start recording 16 kHz mono 16-bit PCM WAV into `$XDG_CACHE_HOME/umbral/recordings/voice-HHMMSS-mmm.wav` (mode `0600`).
     - While recording, composer shows a live timer (`● Recording 00:08`), **Stop** (attaches the clip to `pendingAttachments` as `kind: "audio"`), and **Cancel** (stops and removes the partial file).
     - Automatic runtime backend probe (no extra CGo):
       - Linux: `pw-record --format s16 --rate 16000 --channels 1 <out>` → fallback `arecord -f S16_LE -r 16000 -c 1 <out>` → fallback `ffmpeg -y -f pulse|alsa ...`.
       - macOS: `ffmpeg -y -f avfoundation -i :0 -ar 16000 -ac 1 <out>`.
       - Windows: `ffmpeg -y -f dshow -i audio=default -ar 16000 -ac 1 <out>`.
     - If no recorder binary is installed on the host, the UI shows a non-blocking status/toast explaining what to install (`pipewire-utils` / `alsa-utils` / `ffmpeg`) while still allowing attaching existing audio files.
   - **Inline Audio Player in Chat & Composer:**
     - Audio attachments and audio artifacts render a compact card with **▶ Play / ⏹ Stop**, filename/label, duration (parsed directly from WAV RIFF header in pure Go or `ffprobe` for MP3/OGG/M4A), elapsed progress bar, and **Save as…**.
     - Playback runs via a single managed `AudioPlayer` controller in `fyneapp` (at most one clip playing at once; starting a new clip stops the previous one; closing the window cleanly kills the child process with no orphan leak).
     - Backends: Linux `pw-play` → `paplay` → `aplay` (for WAV) → `ffplay -nodisp -autoexit -loglevel quiet`; macOS `afplay`; Windows `ffplay -nodisp -autoexit -loglevel quiet` → PowerShell `Media.SoundPlayer` (for WAV).
   - **Video Poster Thumbnail Card in Chat (Option A — approved by Tech Lead):**
     - Video attachments and video artifacts generate a cached poster frame (`160×96` PNG under `$XDG_CACHE_HOME/umbral/thumbs/<sha256>.png`) via `ffmpeg -ss 00:00:01 -i <src> -vframes 1` (falling back to frame `0` for <1s clips, or a clean styled video placeholder if `ffmpeg` is absent).
     - Clicking **▶ Play** (or the poster) launches `ffplay -autoexit -window_title <name> <path>` if available, falling back to the OS native player (`xdg-open` / `open` / `cmd /c start`), providing hardware-accelerated playback with full seek/volume/fullscreen controls and zero Fyne UI lag.
     - Card also includes duration badge and **Save as…**.

4. **Persistent Downloadable Thread Artifacts (`REQ-AGT-020`, `REQ-DSK-024`, `REQ-CLI-014`):**
   - **SQLite Migration `0023_thread_artifacts.sql`:**
     - Stores immutable metadata per artifact (`id` with `art_` ULID prefix per Constitution Art. 6, `thread_id`, `message_id`, `title`, `kind`, `mime_type`, `filename`, `storage_path`, `source_path`, `bytes`, `sha256`, `created_at` UTC epoch ms).
     - Foreign key `ON DELETE CASCADE` to `threads(id)` plus cleanup of the artifact directory on thread delete.
   - **Built-in Tool `publish_artifact` (`RiskReadOnly` on source + daemon-owned immutable copy):**
     - Parameters: `{path: string, title?: string, kind?: "presentation"|"document"|"diagram"|"spreadsheet"|"audio"|"video"|"image"|"file", description?: string}`.
     - Security & confinement (Art. 4 & Art. 5):
       - Resolves `path` strictly within the thread's allowed workspace roots (`CWD`, active worktree, or attached `workspace_context` folders); rejects `..` escapes, symlinks pointing outside allowed roots, and protected paths (`$HOME/.ssh`, `$HOME/.gnupg`, Umbral config/data dir) with `PERMISSION_DENIED`.
       - Enforces size cap (`MaxArtifactBytes = 64 MiB` per artifact, `MaxThreadArtifacts = 50` per thread) and sanitizes `filename` and `title` (`REQ-SEC-035`).
       - Copies the validated file into `$XDG_DATA_HOME/umbral/artifacts/<thread_id>/<art_id>-<safe_filename>` (mode `0600`) and records its SHA-256 digest so the downloadable deliverable remains intact even if the user switches git branches or removes a disposable worktree.
     - Emits `thread.artifact_created` over the daemon bus.
   - **System Prompt Guidance (`internal/context/domain/templates/system.tmpl`):**
     - Instructs the agent that whenever the user requests a deliverable file (such as a presentation/slide deck, standalone HTML/Reveal.js deck, PPTX/PDF report, SVG/PNG diagram, CSV/XLSX dataset, or generated audio/video), the agent creates the file cleanly and calls `publish_artifact` so the user gets an interactive **Open** / **Download** card directly in the chat.
   - **Desktop Artifact Cards & Collapsible Tray (`REQ-DSK-024`):**
     - Renders an inline artifact card inside the chat transcript when `publish_artifact` succeeds (showing kind badge/icon — e.g. `Presentation`, `Document`, `Diagram`, `Audio`, `Video`, `File` — title, filename, MIME/format, formatted byte size, **Open** button, and **Download / Save as…** button).
     - For `image`, `audio`, and `video` artifacts, also surfaces inline preview/playback directly on the card (thumbnail/lightbox, inline audio player, or video poster).
     - Adds a compact collapsible **`Artifacts (N)`** header row in `ThreadsView` (next to `Plan (X/Y)`) so users can access and download every deliverable produced across a long conversation without scrolling back.
     - **Download / Save as…** uses Fyne's native `dialog.NewFileSave` pre-populated with the sanitized artifact filename and copies bytes safely from `storage_path`.
     - **Open** opens `storage_path` with the OS default handler (only for files residing inside `$XDG_DATA_HOME/umbral/artifacts/`, validated before launching).

---

## 3. New Requirements (EARS) — `specs/prd/umbral-f2.md` §6.27

- **REQ-DSK-022** · MUST · event — WHEN **Umbral Desktop** (`umbral-desktop`) renders a thread transcript in `ThreadsView`, THE SYSTEM SHALL render every `assistant` and `system_note` message as formatted Markdown (`widget.NewRichTextFromMarkdown` with word wrapping: headings, bold/italic, lists, inline/fenced code, blockquotes, and clickable links) while keeping its **Copy** button bound to the exact raw Markdown source; AND SHALL render a wrapped strip of `canvas.Image` thumbnails (`96×72`) below every `user` message carrying `kind == "image"` attachments (both on optimistic send and on `thread.get` reload, with graceful filename fallback if the file is missing), where clicking a thumbnail opens a modal preview lightbox with a **Save as…** action.
- **REQ-CTX-010** · MUST · event — WHEN a client submits `kind: "audio"` or `kind: "video"` attachments via `thread.send` (either by `ref` file path or `data_b64`), THE SYSTEM SHALL validate raw bytes via magic-byte inspection (`audio/wav`, `audio/mpeg`, `audio/ogg`, `audio/flac`, `audio/mp4`, `audio/webm`; `video/mp4`, `video/webm`, `video/quicktime`), SHALL reject spoofed/unsupported MIME types and oversized payloads (`<= 20 MiB` audio, `<= 2` audio per turn; `<= 32 MiB` video, `<= 1` video per turn; `<= 40 MiB` combined binary media per turn) with `VALIDATION_ERROR`, SHALL enforce workspace path confinement for agent-terminal peers (`REQ-SEC-031`), and SHALL persist attachment metadata (`kind`, `ref`, `bytes`) in `messages.attachments_json`.
- **REQ-LLM-012** · MUST · event — WHEN a thread turn carries validated audio or video `MediaPart` attachments, THE SYSTEM SHALL forward them as `fantasy.FilePart` (`Filename`, `MediaType`, `Data`) to providers whose model capabilities support that media kind (including Gemini for `audio/*` and `video/*`, and OpenAI/OpenRouter for `audio/wav` and `audio/mpeg`), AND SHALL fail fast before invoking the provider with a clear, actionable `UNSUPPORTED_MEDIA` error disclosing compatible configured models when the active provider/model does not support the attached media kind.
- **REQ-DSK-023** · MUST · event — WHEN the user attaches or records audio or video in **Umbral Desktop**, THE SYSTEM SHALL support adding `audio` and `video` files via `+ Add Context`, Drag & Drop, or clipboard file-URI paste; SHALL provide a **🎙 Record** voice-note control in the chat composer that captures 16 kHz mono WAV audio into `$XDG_CACHE_HOME/umbral/recordings/` (`0600`) using runtime-detected OS-native tools without extra CGo, showing a live timer with **Stop** and **Cancel**; SHALL render inline audio cards in both composer and chat history with **▶ Play / ⏹ Stop**, duration, elapsed progress, and **Save as…** (ensuring at most one clip plays at a time and no playback subprocess leaks on close); AND SHALL render video cards with a cached `ffmpeg` poster thumbnail, duration badge, **▶ Play** launching `ffplay` or the OS default media player, and **Save as…**.
- **REQ-AGT-020** · MUST · event — WHEN an agent calls the built-in `publish_artifact` tool on a deliverable file within the thread's confined workspace/worktree roots, THE SYSTEM SHALL validate path confinement (rejecting escapes, out-of-root symlinks, and protected directories with `PERMISSION_DENIED`), enforce size and per-thread count bounds (`<= 64 MiB`, `<= 50` artifacts/thread), copy the file into `$XDG_DATA_HOME/umbral/artifacts/<thread_id>/` (`0600`), persist its metadata and SHA-256 digest in `thread_artifacts` (migration `0023_thread_artifacts.sql`, `art_` ULID per Art. 6), expose artifacts via `thread.artifacts.list` and `thread.get` (`artifacts`), emit `thread.artifact_created`, cascade-delete artifact rows and stored files on `thread.delete`, and instruct agents in `system.tmpl` to publish user deliverables (presentations, reports, diagrams, datasets, media) through `publish_artifact`.
- **REQ-DSK-024** · MUST · event — WHEN a thread contains one or more published artifacts (loaded via `thread.get` or received live via `thread.artifact_created`), **Umbral Desktop** SHALL display an inline artifact card in the chat transcript and a collapsible **Artifacts (N)** tray showing each artifact's kind badge, sanitized title, filename, format, and size, with **Open** (confined to `$XDG_DATA_HOME/umbral/artifacts/`) and **Download / Save as…** (`dialog.NewFileSave`) actions, plus inline image/audio/video preview when the artifact is media.
- **REQ-CLI-014** · MUST · event — WHEN the user runs `umb thread artifacts list <thread_id>` or `umb thread artifacts export <thread_id> <artifact_id> --out <path>`, or attaches `--audio <path>` / `--video <path>` in `umb ai` / `umb thread send`, THE SYSTEM SHALL invoke the corresponding v1.84 RPCs with `--json` support and `REQ-SEC-035` sanitized terminal output.

---

## 4. Data Model & API Specification Delta

### Migration `0023_thread_artifacts.sql` (`specs/data-model/umbral-schema.md` v1.37)

```sql
-- migration 0023 (T-RCM-07): persistent downloadable deliverables published by agent threads
-- (DD-043, REQ-AGT-020).
CREATE TABLE thread_artifacts (
  id           TEXT PRIMARY KEY,
  thread_id    TEXT NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
  message_id   TEXT,
  title        TEXT NOT NULL,
  kind         TEXT NOT NULL DEFAULT 'file'
               CHECK (kind IN ('presentation', 'document', 'diagram', 'spreadsheet', 'image', 'audio', 'video', 'file')),
  mime_type    TEXT NOT NULL,
  filename     TEXT NOT NULL,
  storage_path TEXT NOT NULL,
  source_path  TEXT NOT NULL DEFAULT '',
  bytes        INTEGER NOT NULL CHECK (bytes >= 0),
  sha256       TEXT NOT NULL,
  created_at   INTEGER NOT NULL
);
CREATE INDEX idx_thread_artifacts_thread ON thread_artifacts(thread_id, created_at ASC);
```

### JSON-RPC API v1.84 (`specs/api/umbral-daemon-api-v1.md`)
- **§2 Client kinds (`cli`):** allow `thread.artifacts.list`.
- **§4 Domain Types:**
  - `AttachmentRef` / `MessageAttachment`: extend `kind` enum to `"block" | "file" | "directory" | "stdin" | "image" | "audio" | "video"`.
  - Add `ThreadArtifact`: `{id, thread_id, message_id?, title, kind, mime_type, filename, storage_path, source_path?, bytes, sha256, created_at}`.
- **§5.20 `thread.send` (`REQ-CTX-010`, `REQ-LLM-012`):**
  - Accepts `attachments` with `kind: "audio"` (`ref` or `data_b64`, `<= 20 MiB`, max 2/turn) and `kind: "video"` (`ref` or `data_b64`, `<= 32 MiB`, max 1/turn), subject to `40 MiB` combined binary media cap.
  - Returns structured `UNSUPPORTED_MEDIA` (`-32018` or `VALIDATION_ERROR` with `issue: "unsupported_media"` — keeping error codes strictly within v1 schema) when the thread's active provider/model does not support audio or video input.
- **§5.23 `thread.get` (`REQ-AGT-020`):**
  - Includes `artifacts?: [ThreadArtifact]` in the response alongside `messages` and `plan`.
- **§5.66 `thread.artifacts.list` (`REQ-AGT-020`, `REQ-CLI-014`):**
  - Params: `{thread_id: string}`.
  - Result: `{thread_id: string, artifacts: [ThreadArtifact]}`.
  - Callable by `cli`, `tui`, and `desktop`.
  - Errors: `NOT_FOUND`, `VALIDATION_ERROR`.
- **§6 Notifications:**
  - Add `thread.artifact_created`: `{thread_id: string, artifact: ThreadArtifact}`.

---

## 5. Security, Privacy & Hygiene Invariants

- **Art. 4 (Local-first & Privacy):**
  - Voice recordings stay strictly local under `$XDG_CACHE_HOME/umbral/recordings/` (`0600`) until the user explicitly sends the message.
  - Every outbound request carrying audio/video bytes still records metadata in `egress_log` (without logging raw binary payloads or secrets).
  - Video poster generation (`ffmpeg`) and audio playback (`pw-play`/`afplay`/`ffplay`) run strictly locally with zero network access (`-protocol_whitelist file,pipe` for `ffmpeg`/`ffplay`).
- **Art. 5 (Agent Safety & Path Confinement):**
  - `publish_artifact` rejects path traversal (`..`), out-of-root symlinks (`filepath.EvalSymlinks`), device nodes/FIFOs (must be regular file), and protected directories (`$HOME/.ssh`, `$HOME/.gnupg`, `$XDG_CONFIG_HOME/umbral`, `$XDG_DATA_HOME/umbral`).
  - Desktop **Open** verifies `storage_path` resolves strictly inside `$XDG_DATA_HOME/umbral/artifacts/` before invoking the OS opener, preventing arbitrary executable/URI launching from crafted paths.
- **Process Hygiene (`AGENTS.md`):**
  - Voice recording and audio playback subprocesses are owned by context-bound controllers and terminated cleanly on `Stop`, clip switch, or app shutdown; unit tests use mockable runner interfaces and leak zero OS processes or temp files.
