package builtin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

type stubSemanticSearcher struct {
	calls []ports.SemanticSearchOptions
	res   ports.SemanticSearchResult
}

func (s *stubSemanticSearcher) Search(_ context.Context, opts ports.SemanticSearchOptions) (ports.SemanticSearchResult, error) {
	s.calls = append(s.calls, opts)
	return s.res, nil
}

func TestSemanticSearchToolConfinementAndRedaction_REQ_IDX_004(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	workspace := t.TempDir()
	sub := filepath.Join(workspace, "internal", "trust")
	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}
	attached := t.TempDir()
	outside := t.TempDir()
	escapeLink := filepath.Join(workspace, "escape_link")
	_ = os.Symlink(outside, escapeLink)

	stub := &stubSemanticSearcher{
		res: ports.SemanticSearchResult{
			Mode:       "hybrid",
			EmbedModel: "ollama/nomic-embed-text",
			Hits: []ports.SemanticSearchHit{
				{
					Path:      "internal/trust/pin.go",
					Symbol:    "VerifyPin",
					Kind:      "func",
					StartLine: 10,
					EndLine:   22,
					Score:     0.0328,
					Snippet:   "func VerifyPin() { /* leak sk-ant-api03-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA */ }",
				},
			},
		},
	}

	tool := semanticSearchTool{idx: stub}
	if tool.Spec().Risk != secdomain.RiskReadOnly {
		t.Fatalf("Risk = %v, want RiskReadOnly", tool.Spec().Risk)
	}

	env := domain.Env{
		ThreadID:   "thr_1",
		Cwd:        workspace,
		WriteRoot:  workspace,
		WriteRoots: []string{attached},
	}

	// 1. Escaping paths (.. traversal, absolute outside path, and symlink escape) MUST be refused.
	for _, bad := range []string{"../outside", outside, "escape_link"} {
		raw, _ := json.Marshal(map[string]any{"query": "pin", "path": bad})
		if _, err := tool.Run(ctx, env, raw); err == nil {
			t.Fatalf("expected confinement error for path %q, got nil", bad)
		}
	}
	if len(stub.calls) != 0 {
		t.Fatalf("searcher should NOT have been called on refused paths, got %+v", stub.calls)
	}

	// 2. Subdirectory inside workspace succeeds with PathPrefix and redacts secrets.
	rawSub, _ := json.Marshal(map[string]any{"query": "pin verification", "path": "internal/trust", "top_k": 5})
	res, err := tool.Run(ctx, env, rawSub)
	if err != nil {
		t.Fatalf("Run subdir: %v", err)
	}
	if len(stub.calls) != 1 || stub.calls[0].PathPrefix != "internal/trust" || stub.calls[0].TopK != 5 {
		t.Fatalf("unexpected search call: %+v", stub.calls)
	}
	if !strings.Contains(res.Text, "internal/trust/pin.go:10-22 (VerifyPin, func)") {
		t.Fatalf("missing compact header in output: %q", res.Text)
	}
	if strings.Contains(res.Text, "sk-ant-api03-") {
		t.Fatalf("unredacted secret in tool output: %q", res.Text)
	}

	// 3. Explicitly attached root is permitted.
	rawAtt, _ := json.Marshal(map[string]any{"query": "docs", "path": attached})
	if _, err := tool.Run(ctx, env, rawAtt); err != nil {
		t.Fatalf("Run attached root: %v", err)
	}
}
