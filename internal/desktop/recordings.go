package desktop

import "context"

const paramRecordingID = "recording_id"

// RecordingView is a desktop-safe view of a session recording (`recording.*`, DD-031, REQ-REC-004).
type RecordingView struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	SessionID      string `json:"session_id,omitempty"`
	ThreadID       string `json:"thread_id,omitempty"`
	WorkspaceID    string `json:"workspace_id,omitempty"`
	Title          string `json:"title,omitempty"`
	State          string `json:"state"`
	StartedAt      int64  `json:"started_at"`
	DurationMS     int64  `json:"duration_ms"`
	BytesWritten   int64  `json:"bytes_written"`
	EventCount     int64  `json:"event_count"`
	RedactionCount int64  `json:"redaction_count"`
}

// RecordingExportView is what `recording.export` returns to Desktop.
type RecordingExportView struct {
	RecordingID string `json:"recording_id"`
	Format      string `json:"format"`
	OutputPath  string `json:"output_path,omitempty"`
	Content     string `json:"content,omitempty"`
	Bytes       int64  `json:"bytes"`
	SHA256      string `json:"sha256"`
}

// RecordingStart begins a terminal/agent/combined recording (`recording.start`).
func (b *Bridge) RecordingStart(sessionID, threadID, workspaceID, title string) (RecordingView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{}
	if sessionID != "" {
		params["session_id"] = sessionID
	}
	if threadID != "" {
		params["thread_id"] = threadID
	}
	if workspaceID != "" {
		params["workspace_id"] = workspaceID
	}
	if title != "" {
		params["title"] = title
	}
	var out struct {
		Recording RecordingView `json:"recording"`
	}
	if err := b.current().Call(ctx, "recording.start", params, &out); err != nil {
		return RecordingView{}, err
	}
	return out.Recording, nil
}

// RecordingStop finalizes an active recording (`recording.stop`).
func (b *Bridge) RecordingStop(recordingID string) (RecordingView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Recording RecordingView `json:"recording"`
	}
	if err := b.current().Call(ctx, "recording.stop", map[string]any{paramRecordingID: recordingID}, &out); err != nil {
		return RecordingView{}, err
	}
	return out.Recording, nil
}

// RecordingPause suspends an active recording (`recording.pause`).
func (b *Bridge) RecordingPause(recordingID string) (RecordingView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Recording RecordingView `json:"recording"`
	}
	if err := b.current().Call(ctx, "recording.pause", map[string]any{paramRecordingID: recordingID}, &out); err != nil {
		return RecordingView{}, err
	}
	return out.Recording, nil
}

// RecordingResume resumes a paused recording (`recording.resume`).
func (b *Bridge) RecordingResume(recordingID string) (RecordingView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Recording RecordingView `json:"recording"`
	}
	if err := b.current().Call(ctx, "recording.resume", map[string]any{paramRecordingID: recordingID}, &out); err != nil {
		return RecordingView{}, err
	}
	return out.Recording, nil
}

// RecordingList lists stored and active recordings (`recording.list`).
func (b *Bridge) RecordingList() ([]RecordingView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Items []RecordingView `json:"items"`
	}
	if err := b.current().Call(ctx, "recording.list", map[string]any{}, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// RecordingExport exports a recording in `cast`, `markdown`, `jsonl`, or `bundle` format.
func (b *Bridge) RecordingExport(recordingID, format, outputPath string) (RecordingExportView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{paramRecordingID: recordingID, "format": format}
	if outputPath != "" {
		params["output_path"] = outputPath
	}
	var out RecordingExportView
	if err := b.current().Call(ctx, "recording.export", params, &out); err != nil {
		return RecordingExportView{}, err
	}
	return out, nil
}

// RecordingDelete deletes a recording row and its on-disk files (`recording.delete`).
func (b *Bridge) RecordingDelete(recordingID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Deleted bool `json:"deleted"`
	}
	return b.current().Call(ctx, "recording.delete", map[string]any{paramRecordingID: recordingID}, &out)
}
