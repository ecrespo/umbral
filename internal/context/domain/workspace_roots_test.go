package domain

import (
	"slices"
	"strings"
	"testing"
)

func TestWorkspaceRootsRenderAndEcosystemDetection_REQ_CTX_006(t *testing.T) {
	t.Parallel()

	eco := DetectEcosystems([]string{"go.mod", "package.json", "pyproject.toml", "Cargo.toml", "README.md"})
	wantEco := []string{"go", "node", "python", "rust"}
	if !slices.Equal(eco, wantEco) {
		t.Fatalf("DetectEcosystems = %v, want %v", eco, wantEco)
	}

	out, err := RenderSystem(SystemInput{
		Cwd:  "/repos/main",
		Mode: "auto-edit",
		WorkspaceRoots: []WorkspaceRoot{
			{Label: "api-go", Path: "/repos/api-go", WriteApproved: true, Branch: "main", Dirty: true, Ecosystems: []string{"go"}},
			{Label: "web-ts", Path: "/repos/web-ts", WriteApproved: false, Branch: "develop", Dirty: false, Ecosystems: []string{"node"}},
		},
		WorkspaceFiles: []Attachment{
			NewAttachment(KindFile, "/notes/upgrade.md", []byte("upgrade all deps\n"), 17),
		},
	})
	if err != nil {
		t.Fatalf("RenderSystem: %v", err)
	}
	for _, want := range []string{
		"<workspace_roots>",
		"api-go (write-approved) path=/repos/api-go branch=main dirty=true ecosystems=go",
		"web-ts (read-only) path=/repos/web-ts branch=develop ecosystems=node",
		"</workspace_roots>",
		"upgrade all deps",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("system prompt missing %q\nprompt:\n%s", want, out)
		}
	}
}
