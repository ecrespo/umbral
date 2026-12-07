package agents

import (
	"context"
	"path/filepath"
	"strings"
)

const (
	wsCtxKindFolder = "folder"
	wsCtxKindFile   = "file"
	wsCtxKindImage  = "image"
)

// loadWorkspaceContext loads persistent workspace context items for the thread's workspace
// and extracts ONLY folders with explicit 1-by-1 WriteApproved=true into t.writeRoots
// (REQ-WS-011). Unapproved folders remain read-only.
func (t *turnRun) loadWorkspaceContext(ctx context.Context) error {
	if t.thread.WorkspaceID == "" || t.r.cfg.WorkspaceContext == nil {
		return nil
	}
	items, err := t.r.cfg.WorkspaceContext.ListWorkspaceContext(ctx, t.thread.WorkspaceID)
	if err != nil {
		return err
	}
	t.workspaceItems = items
	var roots []string
	seen := make(map[string]struct{}, len(items))
	for _, it := range items {
		if it.Kind != wsCtxKindFolder || !it.WriteApproved {
			continue
		}
		p := strings.TrimSpace(it.Path)
		if p == "" {
			continue
		}
		if res, err := filepath.EvalSymlinks(p); err == nil {
			p = res
		}
		p = filepath.Clean(p)
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		roots = append(roots, p)
	}
	t.writeRoots = roots
	return nil
}
