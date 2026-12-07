package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	ctxdomain "github.com/ecrespo/umbral/internal/context/domain"
)

const (
	wsCtxKindFolder = "folder"
	wsCtxKindFile   = "file"
	wsCtxKindImage  = "image"

	maxPromptWorkspaceFolders = 16
	maxPromptWorkspaceFiles   = 8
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

// gatherWorkspacePromptContext populates bounded <workspace_roots> manifest entries
// (git branch/dirty state + detected ecosystems) and workspace-level attached files
// into the turn's system prompt input (REQ-CTX-006).
func (t *turnRun) gatherWorkspacePromptContext(ctx context.Context, in *ctxdomain.SystemInput) {
	if len(t.workspaceItems) == 0 {
		return
	}
	for _, it := range t.workspaceItems {
		switch it.Kind {
		case wsCtxKindFolder:
			if len(in.WorkspaceRoots) >= maxPromptWorkspaceFolders {
				continue
			}
			label := it.Label
			if label == "" {
				label = filepath.Base(it.Path)
			}
			root := ctxdomain.WorkspaceRoot{
				Label:         label,
				Path:          it.Path,
				WriteApproved: it.WriteApproved,
				Ecosystems:    detectDirEcosystems(it.Path),
			}
			if t.r.cfg.Context != nil {
				if g, err := t.r.cfg.Context.Git(ctx, it.Path); err == nil && g != nil && g.Unavailable == "" {
					root.Branch = g.Branch
					root.Dirty = strings.TrimSpace(g.Status) != ""
				}
			}
			in.WorkspaceRoots = append(in.WorkspaceRoots, root)
		case wsCtxKindFile:
			if len(in.WorkspaceFiles) >= maxPromptWorkspaceFiles || t.r.cfg.Context == nil {
				continue
			}
			att, err := t.r.cfg.Context.Attach(ctx, filepath.Dir(it.Path), ctxdomain.Ref{
				Kind: ctxdomain.KindFile,
				Ref:  it.Path,
			})
			if err == nil {
				in.WorkspaceFiles = append(in.WorkspaceFiles, att)
			}
		}
	}
}

func detectDirEcosystems(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return ctxdomain.DetectEcosystems(names)
}
