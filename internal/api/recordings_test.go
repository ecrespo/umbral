package api

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ecrespo/umbral/internal/bus"
	recdomain "github.com/ecrespo/umbral/internal/recordings/domain"
	recports "github.com/ecrespo/umbral/internal/recordings/ports"
)

type fakeRecordingService struct {
	mu   sync.Mutex
	recs map[string]recdomain.Recording
}

func newFakeRecordingService() *fakeRecordingService {
	return &fakeRecordingService{recs: map[string]recdomain.Recording{}}
}

func (f *fakeRecordingService) Start(_ context.Context, p recdomain.StartParams) (recdomain.Recording, error) {
	norm, err := p.Normalize()
	if err != nil {
		return recdomain.Recording{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	r := recdomain.Recording{
		ID:        "rec_01TEST00000000000000000001",
		Kind:      norm.Kind,
		SessionID: norm.SessionID,
		ThreadID:  norm.ThreadID,
		Title:     norm.Title,
		State:     recdomain.StateRecording,
		Cols:      norm.Cols,
		Rows:      norm.Rows,
		StartedAt: 1000,
	}
	f.recs[r.ID] = r
	return r, nil
}

func (f *fakeRecordingService) Stop(_ context.Context, id string) (recdomain.Recording, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.recs[id]
	if !ok {
		return recdomain.Recording{}, recdomain.ErrNotFound
	}
	r.State = recdomain.StateStopped
	f.recs[id] = r
	return r, nil
}

func (f *fakeRecordingService) Pause(_ context.Context, id string) (recdomain.Recording, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.recs[id]
	if !ok {
		return recdomain.Recording{}, recdomain.ErrNotFound
	}
	r.State = recdomain.StatePaused
	f.recs[id] = r
	return r, nil
}

func (f *fakeRecordingService) Resume(_ context.Context, id string) (recdomain.Recording, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.recs[id]
	if !ok {
		return recdomain.Recording{}, recdomain.ErrNotFound
	}
	r.State = recdomain.StateRecording
	f.recs[id] = r
	return r, nil
}

func (f *fakeRecordingService) List(_ context.Context, _ recdomain.ListFilter) ([]recdomain.Recording, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]recdomain.Recording, 0, len(f.recs))
	for _, r := range f.recs {
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeRecordingService) Get(_ context.Context, id string) (recdomain.Recording, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.recs[id]
	if !ok {
		return recdomain.Recording{}, recdomain.ErrNotFound
	}
	return r, nil
}

func (f *fakeRecordingService) Export(_ context.Context, p recdomain.ExportParams) (recdomain.ExportResult, error) {
	if err := p.Validate(); err != nil {
		return recdomain.ExportResult{}, err
	}
	return recdomain.ExportResult{
		RecordingID: p.RecordingID,
		Format:      p.Format,
		Content:     "# exported\n",
		Bytes:       11,
		SHA256:      "abc123",
	}, nil
}

func (f *fakeRecordingService) Delete(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.recs[id]; !ok {
		return recdomain.ErrNotFound
	}
	delete(f.recs, id)
	return nil
}

// TestRecordingRPCUserOnlyAndCLI_REQ_REC_003 verifies recording.* JSON-RPC lifecycle,
// recording.state_changed notifications, and strict userOnly refusal from agent-terminal peers.
func TestRecordingRPCUserOnlyAndCLI_REQ_REC_003(t *testing.T) {
	t.Parallel()
	b := bus.New()
	svc := newFakeRecordingService()
	var fromAgent atomic.Bool
	s := testServerWithConfig(t, Config{
		Recordings: svc,
		Bus:        b,
		AgentPeer:  func(int) bool { return fromAgent.Load() },
	})
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go s.Notify(ctx)

	c := dial(t, s)
	c.hello(s.Token(), ClientDesktop)

	resp := c.call(1, "recording.start", map[string]any{"session_id": "ses_1", "title": "wire test"})
	if resp.Error != nil {
		t.Fatalf("recording.start error: %+v", resp.Error)
	}
	rawRes, _ := json.Marshal(resp.Result)
	if !strings.Contains(string(rawRes), "rec_01TEST") {
		t.Fatalf("unexpected start result: %s", rawRes)
	}

	if r := c.call(2, "recording.pause", map[string]any{"recording_id": "rec_01TEST00000000000000000001"}); r.Error != nil {
		t.Fatalf("recording.pause: %+v", r.Error)
	}
	if r := c.call(3, "recording.resume", map[string]any{"recording_id": "rec_01TEST00000000000000000001"}); r.Error != nil {
		t.Fatalf("recording.resume: %+v", r.Error)
	}
	if r := c.call(4, "recording.export", map[string]any{"recording_id": "rec_01TEST00000000000000000001", "format": "markdown"}); r.Error != nil {
		t.Fatalf("recording.export: %+v", r.Error)
	}
	if r := c.call(5, "recording.stop", map[string]any{"recording_id": "rec_01TEST00000000000000000001"}); r.Error != nil {
		t.Fatalf("recording.stop: %+v", r.Error)
	}
	if r := c.call(6, "recording.list", map[string]any{}); r.Error != nil {
		t.Fatalf("recording.list: %+v", r.Error)
	}
	if r := c.call(7, "recording.get", map[string]any{"recording_id": "rec_01TEST00000000000000000001"}); r.Error != nil {
		t.Fatalf("recording.get: %+v", r.Error)
	}

	// Bus notification fans out as recording.state_changed.
	b.Publish(recports.StateChanged{
		RecordingID: "rec_01TEST00000000000000000001",
		State:       recdomain.StateStopped,
		Kind:        recdomain.KindTerminal,
		SessionID:   "ses_1",
	})
	method, _, payload := c.readNotification(t)
	if method != "recording.state_changed" || !strings.Contains(string(payload), "rec_01TEST") {
		t.Fatalf("unexpected notification: %s %s", method, payload)
	}

	// Agent-terminal peer is refused all 6 userOnly mutating/export methods.
	fromAgent.Store(true)
	agentConn := dial(t, s)
	agentConn.hello(s.Token(), ClientCLI)
	for i, tc := range []struct {
		method string
		params map[string]any
	}{
		{"recording.start", map[string]any{"session_id": "ses_1"}},
		{"recording.stop", map[string]any{"recording_id": "rec_01TEST00000000000000000001"}},
		{"recording.pause", map[string]any{"recording_id": "rec_01TEST00000000000000000001"}},
		{"recording.resume", map[string]any{"recording_id": "rec_01TEST00000000000000000001"}},
		{"recording.export", map[string]any{"recording_id": "rec_01TEST00000000000000000001", "format": "markdown"}},
		{"recording.delete", map[string]any{"recording_id": "rec_01TEST00000000000000000001"}},
	} {
		r := agentConn.call(100+i, tc.method, tc.params)
		if r.Error == nil || r.Error.Code != codePermissionDenied {
			t.Errorf("agent peer %s = %+v, want PERMISSION_DENIED", tc.method, r.Error)
		}
	}
}
