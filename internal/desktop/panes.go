package desktop

import (
	"context"
	"strings"
)

const paramLabel = "label"

// BoundPaneView is one user terminal pane explicitly linked to an agent thread (DD-042, REQ-ORC-006).
type BoundPaneView struct {
	PaneID         string `json:"pane_id"`
	TabID          string `json:"tab_id"`
	WorkspaceID    string `json:"workspace_id"`
	SessionID      string `json:"session_id"`
	Label          string `json:"label"`
	CWD            string `json:"cwd"`
	Role           string `json:"role"`
	AttentionState string `json:"attention_state"`
	CreatedAt      int64  `json:"created_at"`
}

// ResizePane persists the split divider ratio (0.1..0.9) for paneID (REQ-WS-012).
func (b *Bridge) ResizePane(paneID string, ratio float64) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.stream.Call(ctx, "pane.resize", map[string]any{
		"pane_id": paneID,
		"ratio":   ratio,
	}, nil)
}

// CreateTab creates a new terminal tab in workspaceID and returns its tab ID (REQ-DSK-018).
func (b *Bridge) CreateTab(workspaceID, label string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{paramWorkspaceID: workspaceID}
	if strings.TrimSpace(label) != "" {
		params[paramLabel] = strings.TrimSpace(label)
	}
	var out struct {
		Tab struct {
			ID string `json:"id"`
		} `json:"tab"`
	}
	if err := b.stream.Call(ctx, "tab.create", params, &out); err != nil {
		return "", err
	}
	return out.Tab.ID, nil
}

// RenameTab updates the human label of tabID (REQ-DSK-018).
func (b *Bridge) RenameTab(tabID, label string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.stream.Call(ctx, "tab.rename", map[string]any{
		"tab_id":   tabID,
		paramLabel: label,
	}, nil)
}

// CloseTab closes tabID and all of its panes (REQ-DSK-018).
func (b *Bridge) CloseTab(tabID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.stream.Call(ctx, "tab.close", map[string]any{"tab_id": tabID}, nil)
}

// RenameWorkspace updates the human label of workspaceID (REQ-DSK-018).
func (b *Bridge) RenameWorkspace(workspaceID, label string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.stream.Call(ctx, "workspace.rename", map[string]any{
		paramWorkspaceID: workspaceID,
		paramLabel:       label,
	}, nil)
}

// CloseWorkspace closes workspaceID and all of its tabs and panes (REQ-DSK-018).
func (b *Bridge) CloseWorkspace(workspaceID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.stream.Call(ctx, "workspace.close", map[string]any{paramWorkspaceID: workspaceID}, nil)
}

// ThreadPanesList returns the open user terminal panes bound to threadID (REQ-ORC-006).
func (b *Bridge) ThreadPanesList(threadID string) ([]BoundPaneView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Panes []BoundPaneView `json:"panes"`
	}
	if err := b.stream.Call(ctx, "thread.panes.list", map[string]any{paramThreadID: threadID}, &out); err != nil {
		return nil, err
	}
	return out.Panes, nil
}

// ThreadPanesAttach links paneIDs to threadID (optionally marking primaryPaneID as primary) (REQ-ORC-006).
func (b *Bridge) ThreadPanesAttach(threadID string, paneIDs []string, primaryPaneID string) ([]BoundPaneView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{
		paramThreadID: threadID,
		"pane_ids":    paneIDs,
	}
	if strings.TrimSpace(primaryPaneID) != "" {
		params["primary_pane_id"] = strings.TrimSpace(primaryPaneID)
	}
	var out struct {
		Panes []BoundPaneView `json:"panes"`
	}
	if err := b.stream.Call(ctx, "thread.panes.attach", params, &out); err != nil {
		return nil, err
	}
	return out.Panes, nil
}

// ThreadPanesDetach unlinks paneIDs from threadID (REQ-ORC-006).
func (b *Bridge) ThreadPanesDetach(threadID string, paneIDs []string) ([]BoundPaneView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Panes []BoundPaneView `json:"panes"`
	}
	if err := b.stream.Call(ctx, "thread.panes.detach", map[string]any{
		paramThreadID: threadID,
		"pane_ids":    paneIDs,
	}, &out); err != nil {
		return nil, err
	}
	return out.Panes, nil
}

// ThreadsFiltered queries `thread.list` with optional workspace, tab, or pane scope filters
// and merges pending approval counts (REQ-ORC-006, REQ-ORC-007).
func (b *Bridge) ThreadsFiltered(workspaceID, tabID, paneID string) ([]ThreadRow, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{}
	if strings.TrimSpace(workspaceID) != "" {
		params[paramWorkspaceID] = strings.TrimSpace(workspaceID)
	}
	if strings.TrimSpace(tabID) != "" {
		params["tab_id"] = strings.TrimSpace(tabID)
	}
	if strings.TrimSpace(paneID) != "" {
		params["pane_id"] = strings.TrimSpace(paneID)
	}
	var listRes struct {
		Items []snapshotThread `json:"items"`
	}
	if err := b.stream.Call(ctx, "thread.list", params, &listRes); err != nil {
		return nil, err
	}
	var approvals struct {
		Items []pendingApproval `json:"items"`
	}
	_ = b.stream.Call(ctx, "approval.list", map[string]any{}, &approvals)
	if workspaceID != "" {
		return threadRows(listRes.Items, approvals.Items, workspaceID), nil
	}
	pending := map[string]int{}
	for _, a := range approvals.Items {
		pending[a.ThreadID]++
	}
	rows := make([]ThreadRow, 0, len(listRes.Items))
	for _, t := range listRes.Items {
		rows = append(rows, ThreadRow{
			ID: t.ID, Title: t.Title, State: t.State, Attention: t.Attention, Mode: t.Mode,
			Agent: deref(t.Agent), WorktreeID: deref(t.WorktreeID), ParentThreadID: deref(t.ParentThreadID),
			Plan: append([]PlanStep(nil), t.Plan...), Queued: t.Queued, Pending: pending[t.ID],
			ExecutionTarget: t.ExecutionTarget, Pinned: t.Pinned,
			BoundPaneIDs:   append([]string(nil), t.BoundPaneIDs...),
			AgentSessionID: deref(t.AgentSessionID), CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
		})
	}
	return rows, nil
}

// CreateThreadWithPanes creates a new thread and immediately binds paneIDs when non-empty (REQ-ORC-006).
func (b *Bridge) CreateThreadWithPanes(workspaceID, cwd, mode, model, title string, paneIDs []string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{}
	if strings.TrimSpace(workspaceID) != "" {
		params["workspace"] = strings.TrimSpace(workspaceID)
	}
	if strings.TrimSpace(cwd) != "" {
		params["cwd"] = strings.TrimSpace(cwd)
	}
	if strings.TrimSpace(mode) != "" {
		params["mode"] = strings.TrimSpace(mode)
	}
	if strings.TrimSpace(model) != "" {
		params["model"] = strings.TrimSpace(model)
	}
	if strings.TrimSpace(title) != "" {
		params["title"] = strings.TrimSpace(title)
	}
	if len(paneIDs) > 0 {
		params["pane_ids"] = paneIDs
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := b.stream.Call(ctx, "thread.create", params, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// RenameThread updates a thread's title via `thread.update` (REQ-ORC-007).
func (b *Bridge) RenameThread(threadID, title string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.stream.Call(ctx, "thread.update", map[string]any{
		paramThreadID: threadID,
		"title":       title,
	}, nil)
}

// SetThreadPinned pins or unpins a thread via `thread.update` (REQ-ORC-007).
func (b *Bridge) SetThreadPinned(threadID string, pinned bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.stream.Call(ctx, "thread.update", map[string]any{
		paramThreadID: threadID,
		"pinned":      pinned,
	}, nil)
}

// DeleteThread permanently deletes a non-running thread via `thread.delete` (REQ-ORC-007).
func (b *Bridge) DeleteThread(threadID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.stream.Call(ctx, "thread.delete", map[string]any{paramThreadID: threadID}, nil)
}

// TakeOverThread transfers interactive input control of the thread's agent PTY to the user (REQ-FTU-002).
func (b *Bridge) TakeOverThread(threadID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return takeOverThread(ctx, b.current(), threadID)
}

func takeOverThread(ctx context.Context, d caller, threadID string) error {
	return d.Call(ctx, "thread.take_over", map[string]any{paramThreadID: threadID}, nil)
}

// HandBackThread returns control of the thread's agent PTY back to the agent (REQ-FTU-002).
func (b *Bridge) HandBackThread(threadID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return handBackThread(ctx, b.current(), threadID)
}

func handBackThread(ctx context.Context, d caller, threadID string) error {
	return d.Call(ctx, "thread.hand_back", map[string]any{paramThreadID: threadID}, nil)
}
