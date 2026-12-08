package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	ctxdomain "github.com/ecrespo/umbral/internal/context/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

type fakeWorkspaceContextReader struct {
	items []ports.WorkspaceContextItem
}

func (f fakeWorkspaceContextReader) ListWorkspaceContext(_ context.Context, _ string) ([]ports.WorkspaceContextItem, error) {
	return f.items, nil
}

type fakeMultiRootGatherer struct {
	gitByDir map[string]*ctxdomain.GitContext
}

func (f fakeMultiRootGatherer) Rules(_ context.Context, _ string) ([]ctxdomain.RulesFile, error) {
	return nil, nil
}

func (f fakeMultiRootGatherer) Git(_ context.Context, cwd string) (*ctxdomain.GitContext, error) {
	return f.gitByDir[cwd], nil
}

func (f fakeMultiRootGatherer) Attach(_ context.Context, _ string, ref ctxdomain.Ref) (ctxdomain.Attachment, error) {
	data, err := os.ReadFile(ref.Ref)
	if err != nil {
		return ctxdomain.Attachment{}, err
	}
	return ctxdomain.NewAttachment(ref.Kind, ref.Ref, data, int64(len(data))), nil
}

// TestWorkspaceRootsContextManifestGathering_REQ_CTX_006 verifies that a turn belonging to
// a multi-root workspace gathers <workspace_roots> (write-approved vs read-only, detected
// ecosystems, git state) and bounded workspace-attached files into the system prompt, while
// putting ONLY write_approved folders into WriteRoots (T-MW-04, REQ-CTX-006, REQ-WS-011).
func TestWorkspaceRootsContextManifestGathering_REQ_CTX_006(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	repoGo := filepath.Join(tmp, "svc-go")
	repoNode := filepath.Join(tmp, "web-node")
	if err := os.MkdirAll(repoGo, 0o750); err != nil {
		t.Fatalf("mkdir repoGo: %v", err)
	}
	if err := os.MkdirAll(repoNode, 0o750); err != nil {
		t.Fatalf("mkdir repoNode: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoGo, "go.mod"), []byte("module example.com/svc\n\ngo 1.25\n"), 0o600); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoNode, "package.json"), []byte(`{"name":"web-node"}`), 0o600); err != nil {
		t.Fatalf("write package.json: %v", err)
	}
	notesPath := filepath.Join(tmp, "checklist.md")
	if err := os.WriteFile(notesPath, []byte("update dependencies and run tests\n"), 0o600); err != nil {
		t.Fatalf("write checklist.md: %v", err)
	}

	rt := &Runtime{
		cfg: Config{
			Context: fakeMultiRootGatherer{
				gitByDir: map[string]*ctxdomain.GitContext{
					repoGo:   {Root: repoGo, Branch: "main", Status: " M go.mod"},
					repoNode: {Root: repoNode, Branch: "develop", Status: ""},
				},
			},
			WorkspaceContext: fakeWorkspaceContextReader{
				items: []ports.WorkspaceContextItem{
					{ID: "wctx_1", Kind: wsCtxKindFolder, Path: repoGo, Label: "svc-go", WriteApproved: true},
					{ID: "wctx_2", Kind: wsCtxKindFolder, Path: repoNode, Label: "web-node", WriteApproved: false},
					{ID: "wctx_3", Kind: wsCtxKindFile, Path: notesPath, Label: "checklist.md"},
				},
			},
		},
	}

	tr := &turnRun{
		r: rt,
		thread: domain.Thread{
			ID:          "thr_1",
			WorkspaceID: "w1",
			Cwd:         repoGo,
			Mode:        secdomain.ModeAutoEdit,
		},
		cwd:       repoGo,
		writeRoot: repoGo,
		mode:      secdomain.ModeAutoEdit,
	}

	if err := tr.loadWorkspaceContext(t.Context()); err != nil {
		t.Fatalf("loadWorkspaceContext: %v", err)
	}
	// Only write_approved folder (repoGo) enters writeRoots; repoNode remains read-only.
	if len(tr.writeRoots) != 1 || !strings.HasSuffix(tr.writeRoots[0], "svc-go") {
		t.Fatalf("tr.writeRoots = %v, want only svc-go", tr.writeRoots)
	}

	in := ctxdomain.SystemInput{Cwd: tr.cwd, Mode: string(tr.mode)}
	tr.gatherWorkspacePromptContext(t.Context(), &in)

	if len(in.WorkspaceRoots) != 2 {
		t.Fatalf("len(in.WorkspaceRoots) = %d, want 2", len(in.WorkspaceRoots))
	}
	if !in.WorkspaceRoots[0].WriteApproved || in.WorkspaceRoots[0].Branch != "main" || !in.WorkspaceRoots[0].Dirty || len(in.WorkspaceRoots[0].Ecosystems) != 1 || in.WorkspaceRoots[0].Ecosystems[0] != "go" {
		t.Fatalf("root[0] = %+v, want write-approved main dirty go", in.WorkspaceRoots[0])
	}
	if in.WorkspaceRoots[1].WriteApproved || in.WorkspaceRoots[1].Branch != "develop" || in.WorkspaceRoots[1].Dirty || len(in.WorkspaceRoots[1].Ecosystems) != 1 || in.WorkspaceRoots[1].Ecosystems[0] != "node" {
		t.Fatalf("root[1] = %+v, want read-only develop clean node", in.WorkspaceRoots[1])
	}
	if len(in.WorkspaceFiles) != 1 || !strings.Contains(in.WorkspaceFiles[0].Content, "update dependencies") {
		t.Fatalf("in.WorkspaceFiles = %+v, want checklist.md content", in.WorkspaceFiles)
	}

	rendered, err := ctxdomain.RenderSystem(in)
	if err != nil {
		t.Fatalf("RenderSystem: %v", err)
	}
	if !strings.Contains(rendered, "<workspace_roots>") || !strings.Contains(rendered, "svc-go (write-approved)") || !strings.Contains(rendered, "web-node (read-only)") {
		t.Fatalf("rendered system prompt missing workspace_roots manifest:\n%s", rendered)
	}
}
