package daemon

import (
	"context"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

const paramRecordingID = "recording_id"

type wireRecording struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	SessionID      string `json:"session_id"`
	ThreadID       string `json:"thread_id"`
	Title          string `json:"title"`
	State          string `json:"state"`
	DurationMS     int64  `json:"duration_ms"`
	BytesWritten   int64  `json:"bytes_written"`
	RedactionCount int64  `json:"redaction_count"`
}

func toPortRecording(r wireRecording) ports.Recording {
	return ports.Recording{
		ID:             r.ID,
		Kind:           r.Kind,
		SessionID:      r.SessionID,
		ThreadID:       r.ThreadID,
		Title:          r.Title,
		State:          r.State,
		DurationMS:     r.DurationMS,
		BytesWritten:   r.BytesWritten,
		RedactionCount: r.RedactionCount,
	}
}

// RecordingStart starts a session recording (`recording.start`, REQ-REC-004).
func (d *Daemon) RecordingStart(ctx context.Context, sessionID, threadID, workspaceID, title string) (ports.Recording, error) {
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
		Recording wireRecording `json:"recording"`
	}
	if err := d.current().Call(ctx, "recording.start", params, &out); err != nil {
		return ports.Recording{}, err
	}
	return toPortRecording(out.Recording), nil
}

// RecordingStop stops an active recording (`recording.stop`).
func (d *Daemon) RecordingStop(ctx context.Context, recordingID string) (ports.Recording, error) {
	var out struct {
		Recording wireRecording `json:"recording"`
	}
	if err := d.current().Call(ctx, "recording.stop", map[string]any{paramRecordingID: recordingID}, &out); err != nil {
		return ports.Recording{}, err
	}
	return toPortRecording(out.Recording), nil
}

// RecordingPause pauses an active recording (`recording.pause`).
func (d *Daemon) RecordingPause(ctx context.Context, recordingID string) (ports.Recording, error) {
	var out struct {
		Recording wireRecording `json:"recording"`
	}
	if err := d.current().Call(ctx, "recording.pause", map[string]any{paramRecordingID: recordingID}, &out); err != nil {
		return ports.Recording{}, err
	}
	return toPortRecording(out.Recording), nil
}

// RecordingResume resumes a paused recording (`recording.resume`).
func (d *Daemon) RecordingResume(ctx context.Context, recordingID string) (ports.Recording, error) {
	var out struct {
		Recording wireRecording `json:"recording"`
	}
	if err := d.current().Call(ctx, "recording.resume", map[string]any{paramRecordingID: recordingID}, &out); err != nil {
		return ports.Recording{}, err
	}
	return toPortRecording(out.Recording), nil
}

// RecordingList lists session recordings (`recording.list`).
func (d *Daemon) RecordingList(ctx context.Context) ([]ports.Recording, error) {
	var out struct {
		Items []wireRecording `json:"items"`
	}
	if err := d.current().Call(ctx, "recording.list", map[string]any{}, &out); err != nil {
		return nil, notImplementedIsEmpty(err)
	}
	res := make([]ports.Recording, 0, len(out.Items))
	for _, r := range out.Items {
		res = append(res, toPortRecording(r))
	}
	return res, nil
}
