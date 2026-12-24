package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	ctxdomain "github.com/ecrespo/umbral/internal/context/domain"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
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
// (git branch/dirty state + detected ecosystems), workspace-level attached files (REQ-CTX-006),
// and bound user terminal panes (<bound_terminals>, REQ-AGT-019) into the turn's system prompt input.
func (t *turnRun) gatherWorkspacePromptContext(ctx context.Context, in *ctxdomain.SystemInput) {
	if bound, err := t.r.ListBoundPanes(ctx, t.thread.ID); err == nil && len(bound) > 0 {
		for _, bp := range bound {
			if len(in.BoundTerminals) >= maxPromptWorkspaceFolders {
				break
			}
			in.BoundTerminals = append(in.BoundTerminals, ctxdomain.BoundTerminal{
				PaneID: bp.PaneID,
				TabID:  bp.TabID,
				Title:  bp.Label,
				Cwd:    bp.CWD,
				Role:   bp.Role,
			})
		}
	}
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

// attachTurnImages merges per-message images and persistent workspace-level images (bounded
// to MaxTurnImages and MaxTurnImageTotalBytes), attaches them to the current turn's user
// message in t.history, and sets t.vision = true so llmgw routes to a vision-capable model
// (REQ-CTX-007, REQ-LLM-011).
func (t *turnRun) attachTurnImages(ctx context.Context) {
	imgs := make([]llm.ImagePart, 0, len(t.turnImages))
	var totalBytes int64
	for _, img := range t.turnImages {
		if len(imgs) >= ctxdomain.MaxTurnImages {
			break
		}
		if totalBytes+int64(len(img.Data)) > ctxdomain.MaxTurnImageTotalBytes {
			break
		}
		imgs = append(imgs, img)
		totalBytes += int64(len(img.Data))
	}
	if t.r.cfg.Context != nil {
		for _, it := range t.workspaceItems {
			if it.Kind != wsCtxKindImage || len(imgs) >= ctxdomain.MaxTurnImages {
				continue
			}
			att, err := t.r.cfg.Context.Attach(ctx, filepath.Dir(it.Path), ctxdomain.Ref{
				Kind: ctxdomain.KindImage,
				Ref:  it.Path,
			})
			if err != nil || len(att.ImageData) == 0 {
				continue
			}
			if totalBytes+int64(len(att.ImageData)) > ctxdomain.MaxTurnImageTotalBytes {
				break
			}
			label := it.Label
			if label == "" {
				label = filepath.Base(it.Path)
			}
			imgs = append(imgs, llm.ImagePart{
				Filename:  label,
				MediaType: att.MimeType,
				Data:      att.ImageData,
			})
			totalBytes += int64(len(att.ImageData))
		}
	}
	if len(imgs) == 0 {
		return
	}
	for i := len(t.history) - 1; i >= 0; i-- {
		if t.history[i].Role == llm.RoleUser {
			t.history[i].Images = imgs
			t.vision = true
			return
		}
	}
}

// attachTurnMedia attaches validated audio/video MediaPart slices to the current turn's user
// message in history so multimodal providers receive them via fantasy.FilePart (REQ-LLM-012).
func (t *turnRun) attachTurnMedia() {
	if len(t.turnMedia) == 0 {
		return
	}
	for i := len(t.history) - 1; i >= 0; i-- {
		if t.history[i].Role == llm.RoleUser {
			t.history[i].Media = append([]llm.MediaPart(nil), t.turnMedia...)
			return
		}
	}
}
