package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

const (
	defaultSemanticTopK = 8
	maxSemanticTopK     = 20
)

type semanticSearchTool struct {
	idx ports.SemanticSearcher
}

type semanticSearchInput struct {
	Query string `json:"query"`
	Path  string `json:"path"`
	TopK  int    `json:"top_k"`
	Kind  string `json:"kind"`
}

func (semanticSearchTool) Spec() domain.Spec {
	return domain.Spec{
		Name: "semantic_search",
		Description: "Search the local hybrid semantic + lexical code index for concepts, architecture, or symbols " +
			"within the thread's workspace or approved attached folders. Returns compact path:start-end (symbol) snippets.",
		Risk: secdomain.RiskReadOnly,
		InputSchema: object([]string{"query"}, map[string]any{
			"query": nonEmpty("Natural-language concept or code query."),
			fPath:   str("Repository or subdirectory inside the workspace to search; defaults to the workspace root."),
			"top_k": map[string]any{
				kType:        tInteger,
				kDescription: "Maximum ranked chunks to return (1-20, default 8).",
				kMinimum:     1,
				kMaximum:     maxSemanticTopK,
			},
			"kind": map[string]any{
				kType:        tString,
				kDescription: "Optional chunk kind filter.",
				kEnum:        []string{"func", "method", "type", "section", "block", "text"},
			},
		}),
	}
}

func (semanticSearchTool) Action(env domain.Env, input json.RawMessage) (secdomain.Action, error) {
	var in semanticSearchInput
	if err := decode(input, &in); err != nil {
		return secdomain.Action{}, err
	}
	return readOnlyAction(env, "semantic_search", in.Path), nil
}

func (semanticSearchTool) Summary(input json.RawMessage) string {
	var in semanticSearchInput
	_ = json.Unmarshal(input, &in)
	return "semantic_search " + in.Query
}

func (s semanticSearchTool) Run(ctx context.Context, env domain.Env, input json.RawMessage) (domain.Result, error) {
	if s.idx == nil {
		return domain.Result{}, errors.New("semantic_search: local semantic index is not configured")
	}
	if env.IsRemote() {
		return domain.Result{}, errors.New("semantic_search: only available for local workspaces (use grep/glob on remote SSH targets)")
	}
	var in semanticSearchInput
	if err := decode(input, &in); err != nil {
		return domain.Result{}, err
	}
	query := strings.TrimSpace(in.Query)
	if query == "" {
		return domain.Result{}, fmt.Errorf("%w: query is required", domain.ErrInvalidInput)
	}
	topK := in.TopK
	if topK <= 0 {
		topK = defaultSemanticTopK
	}
	if topK > maxSemanticTopK {
		topK = maxSemanticTopK
	}

	resolvedTarget := target(env, in.Path)
	allowedRoot, pathPrefix, ok := confineSemanticPath(env, resolvedTarget)
	if !ok {
		return domain.Result{}, fmt.Errorf("semantic_search: path %q is outside allowed workspace roots", in.Path)
	}

	res, err := s.idx.Search(ctx, ports.SemanticSearchOptions{
		RootPath:   allowedRoot,
		Query:      query,
		TopK:       topK,
		PathPrefix: pathPrefix,
		Kind:       in.Kind,
	})
	if err != nil {
		return domain.Result{}, err
	}
	// If the caller asked for a subdirectory that was indexed directly as its own root, try it.
	if len(res.Hits) == 0 && pathPrefix != "" && resolvedTarget != allowedRoot {
		if subRes, subErr := s.idx.Search(ctx, ports.SemanticSearchOptions{
			RootPath: resolvedTarget,
			Query:    query,
			TopK:     topK,
			Kind:     in.Kind,
		}); subErr == nil && len(subRes.Hits) > 0 {
			res = subRes
		}
	}

	summary := fmt.Sprintf("semantic_search %q: %d hits (%s)", query, len(res.Hits), res.Mode)
	if len(res.Hits) == 0 {
		return domain.Result{
			Summary: summary,
			Text:    fmt.Sprintf("No indexed chunks matched %q under %s (mode=%s). Run `umb index build` or `/index` if this workspace has not been indexed yet.", query, allowedRoot, res.Mode),
		}, nil
	}

	var b strings.Builder
	fmt.Fprintf(&b, "semantic_search (%s", res.Mode)
	if res.EmbedModel != "" {
		fmt.Fprintf(&b, ", model=%s", res.EmbedModel)
	}
	fmt.Fprintf(&b, ", %d hits):\n", len(res.Hits))
	for i, h := range res.Hits {
		loc := fmt.Sprintf("%s:%d-%d", h.Path, h.StartLine, h.EndLine)
		meta := h.Kind
		if h.Symbol != "" {
			meta = h.Symbol + ", " + h.Kind
		}
		fmt.Fprintf(&b, "\n[%d] %s (%s) score=%.4f\n", i+1, loc, meta, h.Score)
		b.WriteString(secdomain.Redact(strings.TrimSpace(h.Snippet)).Text)
		b.WriteByte('\n')
	}
	return domain.Result{
		Summary: summary,
		Text:    b.String(),
	}, nil
}

// confineSemanticPath verifies that resolvedTarget (with symlinks resolved) lies inside
// the thread's workspace/worktree root or one of its explicitly attached roots (REQ-IDX-004).
func confineSemanticPath(env domain.Env, resolvedTarget string) (rootPath, pathPrefix string, ok bool) {
	candidates := allowedSemanticRoots(env)
	for _, root := range candidates {
		rel, err := filepath.Rel(root, resolvedTarget)
		if err != nil {
			continue
		}
		if rel == "." {
			return root, "", true
		}
		if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return root, filepath.ToSlash(rel), true
		}
	}
	return "", "", false
}

func allowedSemanticRoots(env domain.Env) []string {
	var raw []string
	if strings.TrimSpace(env.WriteRoot) != "" {
		raw = append(raw, env.WriteRoot)
	}
	if strings.TrimSpace(env.Cwd) != "" {
		raw = append(raw, env.Cwd)
	}
	raw = append(raw, env.WriteRoots...)

	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		rp := realPath(r)
		if !seen[rp] {
			seen[rp] = true
			out = append(out, rp)
		}
	}
	return out
}
