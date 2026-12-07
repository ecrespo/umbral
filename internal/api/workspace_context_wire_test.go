package api

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

type fakeWorkspaceContextService struct {
	mu          sync.Mutex
	items       []WorkspaceContextItem
	nextID      int
	rejectPaths map[string]string
}

func newFakeWorkspaceContextService() *fakeWorkspaceContextService {
	return &fakeWorkspaceContextService{
		rejectPaths: map[string]string{
			"/":                "filesystem root cannot be attached",
			"/home/u/.ssh":     "protected directory cannot be attached",
			"/does/not/exist":  "path does not exist",
			"/etc/umbral/conf": "protected Umbral config directory",
		},
	}
}

func (f *fakeWorkspaceContextService) List(_ context.Context, workspaceID string) ([]WorkspaceContextItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]WorkspaceContextItem, 0, len(f.items))
	for _, it := range f.items {
		if it.WorkspaceID == workspaceID {
			out = append(out, it)
		}
	}
	return out, nil
}

func (f *fakeWorkspaceContextService) Add(_ context.Context, req WorkspaceContextAddParams) (WorkspaceContextItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if reason, bad := f.rejectPaths[req.Path]; bad {
		return WorkspaceContextItem{}, ValidationError(reason, ErrorField{Field: "path", Issue: reason})
	}
	f.nextID++
	it := WorkspaceContextItem{
		ID:            "wctx_01J9Z3K8T2QH6W4V5X7Y8Z9A0" + string(rune('A'+f.nextID)),
		WorkspaceID:   req.WorkspaceID,
		Kind:          req.Kind,
		Path:          req.Path,
		Label:         req.Label,
		WriteApproved: req.Kind == "folder" && req.WriteApproved,
		CreatedAt:     1757592000000 + int64(f.nextID),
	}
	f.items = append(f.items, it)
	return it, nil
}

func (f *fakeWorkspaceContextService) Remove(_ context.Context, workspaceID, id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, it := range f.items {
		if it.WorkspaceID == workspaceID && it.ID == id {
			f.items = append(f.items[:i], f.items[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeWorkspaceContextService) Clear(_ context.Context, workspaceID, kind string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	kept := make([]WorkspaceContextItem, 0, len(f.items))
	removed := 0
	for _, it := range f.items {
		if it.WorkspaceID == workspaceID && (kind == "" || it.Kind == kind) {
			removed++
			continue
		}
		kept = append(kept, it)
	}
	f.items = kept
	return removed, nil
}

func (f *fakeWorkspaceContextService) SetWriteApproved(_ context.Context, workspaceID, id string, approved bool) (WorkspaceContextItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, it := range f.items {
		if it.WorkspaceID == workspaceID && it.ID == id {
			if it.Kind != "folder" {
				return WorkspaceContextItem{}, ValidationError("write approval only applies to folders")
			}
			f.items[i].WriteApproved = approved
			return f.items[i], nil
		}
	}
	return WorkspaceContextItem{}, errors.New("not found")
}

// TestWorkspaceContextRejectsProtectedAndAgentPeers_REQ_WS_010 verifies the wire contract
// for workspace.context.list|add|remove|clear|set_write_approved, workspace.context_changed
// notifications, VALIDATION_ERROR on protected/non-existent paths, and PERMISSION_DENIED for
// agent-terminal peers on all four mutating methods (T-MW-02, REQ-WS-009, REQ-WS-010).
func TestWorkspaceContextRejectsProtectedAndAgentPeers_REQ_WS_010(t *testing.T) {
	t.Parallel()

	svc := newFakeWorkspaceContextService()
	var fromAgent atomic.Bool
	s := testServerWithConfig(t, Config{
		WorkspaceContext: svc,
		AgentPeer:        func(int) bool { return fromAgent.Load() },
	})

	user := dial(t, s)
	user.hello(s.Token(), ClientDesktop)
	callSync := func(id int, method string, params any) response {
		t.Helper()
		resp := user.call(id, method, params)
		for resp.ID == nil {
			resp = user.read()
		}
		return resp
	}

	observer := dial(t, s)
	observer.hello(s.Token(), ClientTUI)

	// 1. Add folder defaults to write_approved=false.
	addResp := callSync(1, "workspace.context.add", map[string]any{
		"workspace_id": "w1",
		"kind":         "folder",
		"path":         "/repos/api",
		"label":        "api",
	})
	if addResp.Error != nil {
		t.Fatalf("workspace.context.add: %+v", addResp.Error)
	}
	var added workspaceContextItemResult
	decodeResult(t, addResp, &added)
	if added.Item.WriteApproved {
		t.Fatalf("new folder WriteApproved = true, want false")
	}

	// Observer receives workspace.context_changed notification.
	evMethod, _, _ := observer.readNotification(t)
	if evMethod != methodWorkspaceContextChanged {
		t.Fatalf("notification method = %q, want %q", evMethod, methodWorkspaceContextChanged)
	}

	// 2. Protected & non-existent paths return VALIDATION_ERROR.
	for i, badPath := range []string{"/", "/home/u/.ssh", "/does/not/exist", "/etc/umbral/conf"} {
		resp := callSync(10+i, "workspace.context.add", map[string]any{
			"workspace_id": "w1",
			"kind":         "folder",
			"path":         badPath,
		})
		if resp.Error == nil || resp.Error.Code != codeValidationError {
			t.Errorf("add %q: err = %+v, want VALIDATION_ERROR", badPath, resp.Error)
		}
	}

	// 3. Invalid kind is rejected by handler validation.
	if resp := callSync(20, "workspace.context.add", map[string]any{
		"workspace_id": "w1",
		"kind":         "socket",
		"path":         "/tmp/x",
	}); resp.Error == nil || resp.Error.Code != codeValidationError {
		t.Fatalf("invalid kind: err = %+v, want VALIDATION_ERROR", resp.Error)
	}

	// 4. Approve 1-by-1 write permission for the folder.
	approveResp := callSync(21, "workspace.context.set_write_approved", map[string]any{
		"workspace_id":   "w1",
		"id":             added.Item.ID,
		"write_approved": true,
	})
	if approveResp.Error != nil {
		t.Fatalf("workspace.context.set_write_approved: %+v", approveResp.Error)
	}
	var approved workspaceContextItemResult
	decodeResult(t, approveResp, &approved)
	if !approved.Item.WriteApproved {
		t.Fatalf("approved folder WriteApproved = false, want true")
	}
	if ev2, _, _ := observer.readNotification(t); ev2 != methodWorkspaceContextChanged {
		t.Fatalf("approve notification = %q, want %q", ev2, methodWorkspaceContextChanged)
	}

	// 5. Agent-terminal peer can list, but is refused all 4 mutating methods with PERMISSION_DENIED.
	fromAgent.Store(true)
	agentConn := dial(t, s)
	agentConn.hello(s.Token(), ClientCLI)

	if listResp := agentConn.call(30, "workspace.context.list", map[string]any{"workspace_id": "w1"}); listResp.Error != nil {
		t.Fatalf("agent workspace.context.list: %+v, want readable", listResp.Error)
	}
	for i, method := range []string{
		"workspace.context.add",
		"workspace.context.remove",
		"workspace.context.clear",
		"workspace.context.set_write_approved",
	} {
		resp := agentConn.call(31+i, method, map[string]any{"workspace_id": "w1"})
		if resp.Error == nil || resp.Error.Code != codePermissionDenied {
			t.Errorf("agent %s: err = %+v, want PERMISSION_DENIED", method, resp.Error)
		}
	}

	// 6. User can remove and clear items.
	fromAgent.Store(false)
	rmResp := callSync(40, "workspace.context.remove", map[string]any{
		"workspace_id": "w1",
		"id":           added.Item.ID,
	})
	if rmResp.Error != nil {
		t.Fatalf("workspace.context.remove: %+v", rmResp.Error)
	}
	clrResp := callSync(41, "workspace.context.clear", map[string]any{"workspace_id": "w1"})
	if clrResp.Error != nil {
		t.Fatalf("workspace.context.clear: %+v", clrResp.Error)
	}
}
