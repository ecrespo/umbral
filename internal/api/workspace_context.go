package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	methodWorkspaceContextChanged = "workspace.context_changed"

	wctxKindFolder       = "folder"
	wctxKindFile         = "file"
	wctxKindImage        = "image"
	wctxFieldWorkspaceID = "workspace_id"
	wctxFieldKind        = "kind"
)

// WorkspaceContextService manages persistent multi-root folders, files, and images attached
// to a workspace (API Spec §5.55, REQ-WS-009, REQ-WS-010).
type WorkspaceContextService interface {
	List(ctx context.Context, workspaceID string) ([]WorkspaceContextItem, error)
	Add(ctx context.Context, req WorkspaceContextAddParams) (WorkspaceContextItem, error)
	Remove(ctx context.Context, workspaceID, id string) (bool, error)
	Clear(ctx context.Context, workspaceID, kind string) (int, error)
	SetWriteApproved(ctx context.Context, workspaceID, id string, approved bool) (WorkspaceContextItem, error)
}

// WorkspaceContextItem is the wire representation of one persisted workspace context item.
type WorkspaceContextItem struct {
	ID            string `json:"id"`
	WorkspaceID   string `json:"workspace_id"`
	Kind          string `json:"kind"`
	Path          string `json:"path"`
	Label         string `json:"label"`
	MimeType      string `json:"mime_type,omitempty" api:"optional"`
	SizeBytes     int64  `json:"size_bytes"`
	WriteApproved bool   `json:"write_approved"`
	CreatedAt     int64  `json:"created_at"`
}

type workspaceContextListParams struct {
	WorkspaceID string `json:"workspace_id"`
}

type workspaceContextListResult struct {
	Items []WorkspaceContextItem `json:"items"`
}

// WorkspaceContextAddParams are `workspace.context.add`'s parameters.
type WorkspaceContextAddParams struct {
	WorkspaceID   string `json:"workspace_id"`
	Kind          string `json:"kind"`
	Path          string `json:"path"`
	Label         string `json:"label,omitempty" api:"optional"`
	WriteApproved bool   `json:"write_approved,omitempty" api:"optional"`
}

type workspaceContextItemResult struct {
	Item WorkspaceContextItem `json:"item"`
}

type workspaceContextRemoveParams struct {
	WorkspaceID string `json:"workspace_id"`
	ID          string `json:"id"`
}

type workspaceContextRemoveResult struct {
	Removed bool `json:"removed"`
}

type workspaceContextClearParams struct {
	WorkspaceID string `json:"workspace_id"`
	Kind        string `json:"kind,omitempty" api:"optional"`
}

type workspaceContextClearResult struct {
	RemovedCount int `json:"removed_count"`
}

type workspaceContextSetWriteApprovedParams struct {
	WorkspaceID   string `json:"workspace_id"`
	ID            string `json:"id"`
	WriteApproved bool   `json:"write_approved"`
}

type workspaceContextChangedPayload struct {
	WorkspaceID  string                `json:"workspace_id"`
	Action       string                `json:"action"`
	Item         *WorkspaceContextItem `json:"item,omitempty" api:"optional"`
	ID           string                `json:"id,omitempty" api:"optional"`
	RemovedCount int                   `json:"removed_count,omitempty" api:"optional"`
}

func hasWorkspaceContext(cfg Config) bool { return cfg.WorkspaceContext != nil }

func workspaceContextMethods() map[string]method {
	return map[string]method{
		"workspace.context.list": {
			handle: handleWorkspaceContextList, kinds: treeClients,
			params: workspaceContextListParams{}, result: workspaceContextListResult{},
		},
		"workspace.context.add": {
			handle: handleWorkspaceContextAdd, userOnly: true, kinds: treeClients,
			params: WorkspaceContextAddParams{}, result: workspaceContextItemResult{},
		},
		"workspace.context.remove": {
			handle: handleWorkspaceContextRemove, userOnly: true, kinds: treeClients,
			params: workspaceContextRemoveParams{}, result: workspaceContextRemoveResult{},
		},
		"workspace.context.clear": {
			handle: handleWorkspaceContextClear, userOnly: true, kinds: treeClients,
			params: workspaceContextClearParams{}, result: workspaceContextClearResult{},
		},
		"workspace.context.set_write_approved": {
			handle: handleWorkspaceContextSetWriteApproved, userOnly: true, kinds: treeClients,
			params: workspaceContextSetWriteApprovedParams{}, result: workspaceContextItemResult{},
		},
	}
}

func validContextKind(kind string) bool {
	switch kind {
	case wctxKindFolder, wctxKindFile, wctxKindImage:
		return true
	default:
		return false
	}
}

func handleWorkspaceContextList(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc := c.server.cfg.WorkspaceContext
	if svc == nil {
		return nil, fmt.Errorf("%w: workspace.context.list", ErrNotImplemented)
	}
	var params workspaceContextListParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, ValidationError("workspace.context.list parameters are not an object")
	}
	params.WorkspaceID = strings.TrimSpace(params.WorkspaceID)
	if params.WorkspaceID == "" {
		return nil, ValidationError("workspace_id is required", ErrorField{Field: wctxFieldWorkspaceID, Issue: requiredTag})
	}
	items, err := svc.List(ctx, params.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []WorkspaceContextItem{}
	}
	return workspaceContextListResult{Items: items}, nil
}

func handleWorkspaceContextAdd(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc := c.server.cfg.WorkspaceContext
	if svc == nil {
		return nil, fmt.Errorf("%w: workspace.context.add", ErrNotImplemented)
	}
	var params WorkspaceContextAddParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, ValidationError("workspace.context.add parameters are not an object")
	}
	params.WorkspaceID = strings.TrimSpace(params.WorkspaceID)
	params.Kind = strings.TrimSpace(params.Kind)
	params.Path = strings.TrimSpace(params.Path)
	if params.WorkspaceID == "" {
		return nil, ValidationError("workspace_id is required", ErrorField{Field: wctxFieldWorkspaceID, Issue: requiredTag})
	}
	if !validContextKind(params.Kind) {
		return nil, ValidationError("kind must be folder, file, or image", ErrorField{Field: wctxFieldKind, Issue: "must be folder, file, or image"})
	}
	if params.Path == "" {
		return nil, ValidationError("path is required", ErrorField{Field: "path", Issue: requiredTag})
	}
	item, err := svc.Add(ctx, params)
	if err != nil {
		return nil, err
	}
	itCopy := item
	c.server.broadcast(methodWorkspaceContextChanged, workspaceContextChangedPayload{
		WorkspaceID: params.WorkspaceID,
		Action:      "added",
		Item:        &itCopy,
		ID:          item.ID,
	}, c.server.nextSeq())
	return workspaceContextItemResult{Item: item}, nil
}

func handleWorkspaceContextRemove(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc := c.server.cfg.WorkspaceContext
	if svc == nil {
		return nil, fmt.Errorf("%w: workspace.context.remove", ErrNotImplemented)
	}
	var params workspaceContextRemoveParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, ValidationError("workspace.context.remove parameters are not an object")
	}
	params.WorkspaceID = strings.TrimSpace(params.WorkspaceID)
	params.ID = strings.TrimSpace(params.ID)
	if params.WorkspaceID == "" {
		return nil, ValidationError("workspace_id is required", ErrorField{Field: wctxFieldWorkspaceID, Issue: requiredTag})
	}
	if params.ID == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	removed, err := svc.Remove(ctx, params.WorkspaceID, params.ID)
	if err != nil {
		return nil, err
	}
	if removed {
		c.server.broadcast(methodWorkspaceContextChanged, workspaceContextChangedPayload{
			WorkspaceID: params.WorkspaceID,
			Action:      "removed",
			ID:          params.ID,
		}, c.server.nextSeq())
	}
	return workspaceContextRemoveResult{Removed: removed}, nil
}

func handleWorkspaceContextClear(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc := c.server.cfg.WorkspaceContext
	if svc == nil {
		return nil, fmt.Errorf("%w: workspace.context.clear", ErrNotImplemented)
	}
	var params workspaceContextClearParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, ValidationError("workspace.context.clear parameters are not an object")
	}
	params.WorkspaceID = strings.TrimSpace(params.WorkspaceID)
	params.Kind = strings.TrimSpace(params.Kind)
	if params.WorkspaceID == "" {
		return nil, ValidationError("workspace_id is required", ErrorField{Field: wctxFieldWorkspaceID, Issue: requiredTag})
	}
	if params.Kind != "" && !validContextKind(params.Kind) {
		return nil, ValidationError("kind must be folder, file, or image", ErrorField{Field: wctxFieldKind, Issue: "must be folder, file, or image"})
	}
	count, err := svc.Clear(ctx, params.WorkspaceID, params.Kind)
	if err != nil {
		return nil, err
	}
	if count > 0 {
		c.server.broadcast(methodWorkspaceContextChanged, workspaceContextChangedPayload{
			WorkspaceID:  params.WorkspaceID,
			Action:       "cleared",
			RemovedCount: count,
		}, c.server.nextSeq())
	}
	return workspaceContextClearResult{RemovedCount: count}, nil
}

func handleWorkspaceContextSetWriteApproved(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc := c.server.cfg.WorkspaceContext
	if svc == nil {
		return nil, fmt.Errorf("%w: workspace.context.set_write_approved", ErrNotImplemented)
	}
	var params workspaceContextSetWriteApprovedParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, ValidationError("workspace.context.set_write_approved parameters are not an object")
	}
	params.WorkspaceID = strings.TrimSpace(params.WorkspaceID)
	params.ID = strings.TrimSpace(params.ID)
	if params.WorkspaceID == "" {
		return nil, ValidationError("workspace_id is required", ErrorField{Field: wctxFieldWorkspaceID, Issue: requiredTag})
	}
	if params.ID == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	item, err := svc.SetWriteApproved(ctx, params.WorkspaceID, params.ID, params.WriteApproved)
	if err != nil {
		return nil, err
	}
	itCopy := item
	c.server.broadcast(methodWorkspaceContextChanged, workspaceContextChangedPayload{
		WorkspaceID: params.WorkspaceID,
		Action:      "updated",
		Item:        &itCopy,
		ID:          item.ID,
	}, c.server.nextSeq())
	return workspaceContextItemResult{Item: item}, nil
}
