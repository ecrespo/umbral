package store

import (
	"errors"
	"strings"
	"testing"
)

func insertWorkspace(t *testing.T, s *Store, id, label, cwd string) string {
	t.Helper()
	_, err := s.DB().ExecContext(t.Context(),
		`INSERT INTO workspaces(id, label, cwd, order_index, created_at)
		 VALUES (?, ?, ?, 0, 1757592000000)`, id, label, cwd)
	if err != nil {
		t.Fatalf("insert workspace %s: %v", id, err)
	}
	return id
}

// TestWorkspaceContextCRUDAndCascade_REQ_WS_009 verifies multi-root workspace_context
// persistence, explicit 1-by-1 write_approved default/toggle, uniqueness, kind filtering,
// and ON DELETE CASCADE when the workspace is removed (T-MW-01, REQ-WS-009).
func TestWorkspaceContextCRUDAndCascade_REQ_WS_009(t *testing.T) {
	t.Parallel()

	s := openTestStore(t)
	ctx := t.Context()
	wsID := insertWorkspace(t, s, "w1", "main", "/tmp/w1")

	// Add folder defaults to write_approved=false.
	repoA, err := s.AddWorkspaceContext(ctx, WorkspaceContextItem{
		WorkspaceID: wsID,
		Kind:        WorkspaceContextKindFolder,
		Path:        "/tmp/repo-a",
		Label:       "repo-a",
	})
	if err != nil {
		t.Fatalf("AddWorkspaceContext repo-a: %v", err)
	}
	if !strings.HasPrefix(repoA.ID, PrefixWorkspaceContext+"_") {
		t.Fatalf("id = %q, want prefix %q", repoA.ID, PrefixWorkspaceContext+"_")
	}
	if repoA.WriteApproved {
		t.Fatalf("new folder WriteApproved = true, want false by default")
	}

	// Add second folder, file, and image.
	repoB, err := s.AddWorkspaceContext(ctx, WorkspaceContextItem{
		WorkspaceID: wsID,
		Kind:        WorkspaceContextKindFolder,
		Path:        "/tmp/repo-b",
		Label:       "repo-b",
	})
	if err != nil {
		t.Fatalf("AddWorkspaceContext repo-b: %v", err)
	}
	fileItem, err := s.AddWorkspaceContext(ctx, WorkspaceContextItem{
		WorkspaceID: wsID,
		Kind:        WorkspaceContextKindFile,
		Path:        "/tmp/notes.md",
		Label:       "notes.md",
		MimeType:    "text/markdown",
		Bytes:       128,
	})
	if err != nil {
		t.Fatalf("AddWorkspaceContext file: %v", err)
	}
	imgItem, err := s.AddWorkspaceContext(ctx, WorkspaceContextItem{
		WorkspaceID: wsID,
		Kind:        WorkspaceContextKindImage,
		Path:        "/tmp/arch.png",
		Label:       "arch.png",
		MimeType:    "image/png",
		Bytes:       2048,
	})
	if err != nil {
		t.Fatalf("AddWorkspaceContext image: %v", err)
	}

	// Duplicate (workspace_id, kind, path) is rejected.
	if _, err := s.AddWorkspaceContext(ctx, WorkspaceContextItem{
		WorkspaceID: wsID,
		Kind:        WorkspaceContextKindFolder,
		Path:        "/tmp/repo-a",
	}); !errors.Is(err, ErrWorkspaceContextDuplicate) {
		t.Fatalf("duplicate add err = %v, want ErrWorkspaceContextDuplicate", err)
	}

	// List returns all 4 items in insertion order.
	items, err := s.ListWorkspaceContext(ctx, wsID)
	if err != nil {
		t.Fatalf("ListWorkspaceContext: %v", err)
	}
	if len(items) != 4 {
		t.Fatalf("len(items) = %d, want 4", len(items))
	}

	// Initially no folder is write-approved.
	approved, err := s.ListApprovedWorkspaceFolders(ctx, wsID)
	if err != nil {
		t.Fatalf("ListApprovedWorkspaceFolders: %v", err)
	}
	if len(approved) != 0 {
		t.Fatalf("approved folders before approval = %v, want empty", approved)
	}

	// Approving write permission on a non-folder fails.
	if _, err := s.SetWorkspaceContextWriteApproved(ctx, wsID, fileItem.ID, true); !errors.Is(err, ErrWorkspaceContextNotFolder) {
		t.Fatalf("SetWorkspaceContextWriteApproved(file) err = %v, want ErrWorkspaceContextNotFolder", err)
	}

	// Approve repo-a only (1-by-1).
	updatedA, err := s.SetWorkspaceContextWriteApproved(ctx, wsID, repoA.ID, true)
	if err != nil {
		t.Fatalf("SetWorkspaceContextWriteApproved(repo-a): %v", err)
	}
	if !updatedA.WriteApproved {
		t.Fatalf("updatedA.WriteApproved = false, want true")
	}

	approved, err = s.ListApprovedWorkspaceFolders(ctx, wsID)
	if err != nil {
		t.Fatalf("ListApprovedWorkspaceFolders after approve: %v", err)
	}
	if len(approved) != 1 || approved[0] != "/tmp/repo-a" {
		t.Fatalf("approved folders = %v, want [/tmp/repo-a]", approved)
	}

	// Revoke write approval on repo-a.
	revokedA, err := s.SetWorkspaceContextWriteApproved(ctx, wsID, repoA.ID, false)
	if err != nil {
		t.Fatalf("revoke write approval: %v", err)
	}
	if revokedA.WriteApproved {
		t.Fatalf("revokedA.WriteApproved = true, want false")
	}

	// Remove single item (image).
	removed, err := s.RemoveWorkspaceContext(ctx, wsID, imgItem.ID)
	if err != nil || !removed {
		t.Fatalf("RemoveWorkspaceContext = (%v, %v), want (true, nil)", removed, err)
	}
	removedAgain, err := s.RemoveWorkspaceContext(ctx, wsID, imgItem.ID)
	if err != nil || removedAgain {
		t.Fatalf("second RemoveWorkspaceContext = (%v, %v), want (false, nil)", removedAgain, err)
	}

	// Clear only files.
	clearedFiles, err := s.ClearWorkspaceContext(ctx, wsID, WorkspaceContextKindFile)
	if err != nil || clearedFiles != 1 {
		t.Fatalf("ClearWorkspaceContext(file) = (%d, %v), want (1, nil)", clearedFiles, err)
	}

	// Remaining items: repo-a and repo-b.
	items, err = s.ListWorkspaceContext(ctx, wsID)
	if err != nil {
		t.Fatalf("ListWorkspaceContext after clear: %v", err)
	}
	if len(items) != 2 || items[0].ID != repoA.ID || items[1].ID != repoB.ID {
		t.Fatalf("remaining items = %+v, want [repo-a, repo-b]", items)
	}

	// Deleting parent workspace cascades and deletes all workspace_context rows.
	if _, err := s.DB().ExecContext(ctx, `DELETE FROM workspaces WHERE id = ?`, wsID); err != nil {
		t.Fatalf("delete workspace: %v", err)
	}
	var count int
	if err := s.DB().QueryRowContext(ctx, `SELECT count(*) FROM workspace_context WHERE workspace_id = ?`, wsID).Scan(&count); err != nil {
		t.Fatalf("count workspace_context after cascade: %v", err)
	}
	if count != 0 {
		t.Fatalf("workspace_context rows after workspace delete = %d, want 0", count)
	}
}
