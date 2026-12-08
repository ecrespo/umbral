package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	recdomain "github.com/ecrespo/umbral/internal/recordings/domain"
	recports "github.com/ecrespo/umbral/internal/recordings/ports"
)

const fieldRecordingID = "recording_id"

// Recording is API Spec §5.56's wire representation of a session recording (DD-031).
type Recording struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	SessionID      string `json:"session_id,omitempty" api:"optional"`
	ThreadID       string `json:"thread_id,omitempty" api:"optional"`
	WorkspaceID    string `json:"workspace_id,omitempty" api:"optional"`
	Title          string `json:"title,omitempty" api:"optional"`
	State          string `json:"state"`
	CastPath       string `json:"cast_path,omitempty" api:"optional"`
	AgentPath      string `json:"agent_path,omitempty" api:"optional"`
	Cols           int    `json:"cols"`
	Rows           int    `json:"rows"`
	CaptureInput   bool   `json:"capture_input"`
	StartedAt      int64  `json:"started_at"`
	EndedAt        *int64 `json:"ended_at,omitempty" api:"optional"`
	DurationMS     int64  `json:"duration_ms"`
	BytesWritten   int64  `json:"bytes_written"`
	EventCount     int64  `json:"event_count"`
	RedactionCount int64  `json:"redaction_count"`
}

func toWireRecording(r recdomain.Recording) Recording {
	return Recording{
		ID:             r.ID,
		Kind:           string(r.Kind),
		SessionID:      r.SessionID,
		ThreadID:       r.ThreadID,
		WorkspaceID:    r.WorkspaceID,
		Title:          r.Title,
		State:          string(r.State),
		CastPath:       r.CastPath,
		AgentPath:      r.AgentPath,
		Cols:           r.Cols,
		Rows:           r.Rows,
		CaptureInput:   r.CaptureInput,
		StartedAt:      r.StartedAt,
		EndedAt:        r.EndedAt,
		DurationMS:     r.DurationMS,
		BytesWritten:   r.BytesWritten,
		EventCount:     r.EventCount,
		RedactionCount: r.RedactionCount,
	}
}

type recordingStateChangedPayload struct {
	RecordingID  string `json:"recording_id"`
	State        string `json:"state"`
	Kind         string `json:"kind"`
	SessionID    string `json:"session_id,omitempty" api:"optional"`
	ThreadID     string `json:"thread_id,omitempty" api:"optional"`
	DurationMS   int64  `json:"duration_ms"`
	BytesWritten int64  `json:"bytes_written"`
	Deleted      bool   `json:"deleted,omitempty" api:"optional"`
}

func hasRecordings(cfg Config) bool { return cfg.Recordings != nil }

func recordingService(c *conn) (recports.Service, error) {
	if c.server.cfg.Recordings == nil {
		return nil, fmt.Errorf("%w: session recording is not wired in", ErrNotImplemented)
	}
	return c.server.cfg.Recordings, nil
}

// recordingMethods registers §5.56 (`recording.*`). Mutating and export methods are `userOnly`
// so an agent inside a terminal session cannot start, stop, exfiltrate, or delete recordings
// (REQ-REC-002, REQ-ORC-004).
func recordingMethods() map[string]method {
	return map[string]method{
		"recording.start":  {handle: handleRecordingStart, userOnly: true, kinds: treeClients, params: recordingStartParams{}, result: recordingResult{}},
		"recording.stop":   {handle: handleRecordingStop, userOnly: true, kinds: treeClients, params: recordingIDParams{}, result: recordingResult{}},
		"recording.pause":  {handle: handleRecordingPause, userOnly: true, kinds: treeClients, params: recordingIDParams{}, result: recordingResult{}},
		"recording.resume": {handle: handleRecordingResume, userOnly: true, kinds: treeClients, params: recordingIDParams{}, result: recordingResult{}},
		"recording.list":   {handle: handleRecordingList, kinds: treeClients, params: recordingListParams{}, result: recordingListResult{}},
		"recording.get":    {handle: handleRecordingGet, kinds: treeClients, params: recordingIDParams{}, result: recordingResult{}},
		"recording.export": {handle: handleRecordingExport, userOnly: true, kinds: treeClients, params: recordingExportParams{}, result: recordingExportResult{}},
		"recording.delete": {handle: handleRecordingDelete, userOnly: true, kinds: treeClients, params: recordingIDParams{}, result: recordingDeleteResult{}},
	}
}

type recordingStartParams struct {
	Kind         string `json:"kind,omitempty" api:"optional"`
	SessionID    string `json:"session_id,omitempty" api:"optional"`
	ThreadID     string `json:"thread_id,omitempty" api:"optional"`
	WorkspaceID  string `json:"workspace_id,omitempty" api:"optional"`
	Title        string `json:"title,omitempty" api:"optional"`
	Cols         int    `json:"cols,omitempty" api:"optional"`
	Rows         int    `json:"rows,omitempty" api:"optional"`
	CaptureInput bool   `json:"capture_input,omitempty" api:"optional"`
}

type recordingIDParams struct {
	RecordingID string `json:"recording_id"`
}

type recordingListParams struct {
	State     string `json:"state,omitempty" api:"optional"`
	SessionID string `json:"session_id,omitempty" api:"optional"`
	ThreadID  string `json:"thread_id,omitempty" api:"optional"`
	Limit     int    `json:"limit,omitempty" api:"optional"`
}

type recordingExportParams struct {
	RecordingID string `json:"recording_id"`
	Format      string `json:"format"`
	OutputPath  string `json:"output_path,omitempty" api:"optional"`
}

type recordingResult struct {
	Recording Recording `json:"recording"`
}

type recordingListResult struct {
	Items []Recording `json:"items"`
}

type recordingExportResult struct {
	RecordingID string `json:"recording_id"`
	Format      string `json:"format"`
	OutputPath  string `json:"output_path,omitempty" api:"optional"`
	Content     string `json:"content,omitempty" api:"optional"`
	Bytes       int64  `json:"bytes"`
	SHA256      string `json:"sha256"`
}

type recordingDeleteResult struct {
	Deleted bool `json:"deleted"`
}

func handleRecordingStart(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := recordingService(c)
	if err != nil {
		return nil, err
	}
	var p recordingStartParams
	if err := decode(raw, &p, "recording.start"); err != nil {
		return nil, err
	}
	rec, err := svc.Start(ctx, recdomain.StartParams{
		Kind:         recdomain.Kind(p.Kind),
		SessionID:    p.SessionID,
		ThreadID:     p.ThreadID,
		WorkspaceID:  p.WorkspaceID,
		Title:        p.Title,
		Cols:         p.Cols,
		Rows:         p.Rows,
		CaptureInput: p.CaptureInput,
	})
	if err != nil {
		return nil, mapRecordingError(err)
	}
	return recordingResult{Recording: toWireRecording(rec)}, nil
}

func handleRecordingStop(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := recordingService(c)
	if err != nil {
		return nil, err
	}
	var p recordingIDParams
	if err := decode(raw, &p, "recording.stop"); err != nil {
		return nil, err
	}
	if p.RecordingID == "" {
		return nil, ValidationError("recording_id is required", ErrorField{Field: fieldRecordingID, Issue: requiredTag})
	}
	rec, err := svc.Stop(ctx, p.RecordingID)
	if err != nil {
		return nil, mapRecordingError(err)
	}
	return recordingResult{Recording: toWireRecording(rec)}, nil
}

func handleRecordingPause(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := recordingService(c)
	if err != nil {
		return nil, err
	}
	var p recordingIDParams
	if err := decode(raw, &p, "recording.pause"); err != nil {
		return nil, err
	}
	if p.RecordingID == "" {
		return nil, ValidationError("recording_id is required", ErrorField{Field: fieldRecordingID, Issue: requiredTag})
	}
	rec, err := svc.Pause(ctx, p.RecordingID)
	if err != nil {
		return nil, mapRecordingError(err)
	}
	return recordingResult{Recording: toWireRecording(rec)}, nil
}

func handleRecordingResume(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := recordingService(c)
	if err != nil {
		return nil, err
	}
	var p recordingIDParams
	if err := decode(raw, &p, "recording.resume"); err != nil {
		return nil, err
	}
	if p.RecordingID == "" {
		return nil, ValidationError("recording_id is required", ErrorField{Field: fieldRecordingID, Issue: requiredTag})
	}
	rec, err := svc.Resume(ctx, p.RecordingID)
	if err != nil {
		return nil, mapRecordingError(err)
	}
	return recordingResult{Recording: toWireRecording(rec)}, nil
}

func handleRecordingList(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := recordingService(c)
	if err != nil {
		return nil, err
	}
	var p recordingListParams
	if len(raw) > 0 && string(raw) != "null" {
		if err := decode(raw, &p, "recording.list"); err != nil {
			return nil, err
		}
	}
	items, err := svc.List(ctx, recdomain.ListFilter{
		State:     recdomain.State(p.State),
		SessionID: p.SessionID,
		ThreadID:  p.ThreadID,
		Limit:     p.Limit,
	})
	if err != nil {
		return nil, mapRecordingError(err)
	}
	out := make([]Recording, 0, len(items))
	for _, it := range items {
		out = append(out, toWireRecording(it))
	}
	return recordingListResult{Items: out}, nil
}

func handleRecordingGet(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := recordingService(c)
	if err != nil {
		return nil, err
	}
	var p recordingIDParams
	if err := decode(raw, &p, "recording.get"); err != nil {
		return nil, err
	}
	if p.RecordingID == "" {
		return nil, ValidationError("recording_id is required", ErrorField{Field: fieldRecordingID, Issue: requiredTag})
	}
	rec, err := svc.Get(ctx, p.RecordingID)
	if err != nil {
		return nil, mapRecordingError(err)
	}
	return recordingResult{Recording: toWireRecording(rec)}, nil
}

func handleRecordingExport(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := recordingService(c)
	if err != nil {
		return nil, err
	}
	var p recordingExportParams
	if err := decode(raw, &p, "recording.export"); err != nil {
		return nil, err
	}
	if p.RecordingID == "" {
		return nil, ValidationError("recording_id is required", ErrorField{Field: fieldRecordingID, Issue: requiredTag})
	}
	if p.Format == "" {
		return nil, ValidationError("format is required", ErrorField{Field: "format", Issue: requiredTag})
	}
	res, err := svc.Export(ctx, recdomain.ExportParams{
		RecordingID: p.RecordingID,
		Format:      recdomain.ExportFormat(p.Format),
		OutputPath:  p.OutputPath,
	})
	if err != nil {
		return nil, mapRecordingError(err)
	}
	return recordingExportResult{
		RecordingID: res.RecordingID,
		Format:      string(res.Format),
		OutputPath:  res.OutputPath,
		Content:     res.Content,
		Bytes:       res.Bytes,
		SHA256:      res.SHA256,
	}, nil
}

func handleRecordingDelete(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := recordingService(c)
	if err != nil {
		return nil, err
	}
	var p recordingIDParams
	if err := decode(raw, &p, "recording.delete"); err != nil {
		return nil, err
	}
	if p.RecordingID == "" {
		return nil, ValidationError("recording_id is required", ErrorField{Field: fieldRecordingID, Issue: requiredTag})
	}
	if err := svc.Delete(ctx, p.RecordingID); err != nil {
		return nil, mapRecordingError(err)
	}
	return recordingDeleteResult{Deleted: true}, nil
}

func mapRecordingError(err error) error {
	switch {
	case errors.Is(err, recdomain.ErrValidation):
		return ValidationError(err.Error())
	case errors.Is(err, recdomain.ErrConflict):
		return &apiError{err: ErrConflict, message: err.Error()}
	case errors.Is(err, recdomain.ErrNotFound):
		return fmt.Errorf("%w: %s", ErrNotFound, err.Error())
	default:
		return err
	}
}
