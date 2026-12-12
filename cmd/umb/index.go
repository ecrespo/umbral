package main

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	indexBuildTimeout  = 5 * time.Minute
	indexFieldRootPath = "root_path"
)

type indexRootWire struct {
	ID         string `json:"id"`
	RootPath   string `json:"root_path"`
	State      string `json:"state"`
	Mode       string `json:"mode"`
	EmbedModel string `json:"embed_model,omitempty"`
	EmbedDims  int    `json:"embed_dims,omitempty"`
	FileCount  int    `json:"file_count"`
	ChunkCount int    `json:"chunk_count"`
	LastError  string `json:"last_error,omitempty"`
}

type indexHitWire struct {
	Path      string  `json:"path"`
	Symbol    string  `json:"symbol,omitempty"`
	Kind      string  `json:"kind"`
	StartLine int     `json:"start_line"`
	EndLine   int     `json:"end_line"`
	Score     float64 `json:"score"`
	Snippet   string  `json:"snippet"`
}

// cmdIndex implements `umb index status|build|search|clear` (DD-040, REQ-IDX-006).
func cmdIndex(ctx context.Context, args []string, stdout, stderr *printer) int {
	const usageText = "umb index: status [--repo DIR] | build [--repo DIR] [--force] | search QUERY [--repo DIR] [--top-k N] [--path-prefix P] [--kind K] | clear [--repo DIR]"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	switch args[0] {
	case subAuthStatus:
		return cmdIndexStatus(ctx, args[1:], stdout, stderr)
	case "build":
		return cmdIndexBuild(ctx, args[1:], stdout, stderr)
	case "search":
		return cmdIndexSearch(ctx, args[1:], stdout, stderr)
	case "clear":
		return cmdIndexClear(ctx, args[1:], stdout, stderr)
	default:
		stderr.println(usageText)
		return exitFailure
	}
}

func resolveIndexRepo(raw string) (string, error) {
	if strings.TrimSpace(raw) != "" {
		return filepath.Abs(strings.TrimSpace(raw))
	}
	return os.Getwd()
}

func cmdIndexStatus(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb index status", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	repo := fs.String("repo", "", "repository root to inspect (default: all indexed roots)")
	if _, _, err := parseInterleaved(fs, args); err != nil {
		return exitFailure
	}
	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	params := map[string]any{}
	if strings.TrimSpace(*repo) != "" {
		abs, err := filepath.Abs(strings.TrimSpace(*repo))
		if err != nil {
			stderr.printf("umb index status: %v\n", err)
			return exitFailure
		}
		params[indexFieldRootPath] = abs
	}
	var raw json.RawMessage
	if err := c.Call(callCtx, "index.status", params, &raw); err != nil {
		return callFailed(stderr, "umb index status: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res struct {
		Roots []indexRootWire `json:"roots"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb index status: invalid response: %v\n", err)
		return exitFailure
	}
	if len(res.Roots) == 0 {
		stdout.println("no indexed repositories")
		return exitOK
	}
	for _, r := range res.Roots {
		model := r.EmbedModel
		if model == "" {
			model = "-"
		}
		stdout.printf("%-10s %-12s files=%-5d chunks=%-6d model=%-24s %s\n",
			printable(r.State), printable(r.Mode), r.FileCount, r.ChunkCount, printable(model), printable(r.RootPath))
		if r.LastError != "" {
			stdout.printf("  error: %s\n", printable(r.LastError))
		}
	}
	return exitOK
}

func cmdIndexBuild(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb index build", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	repo := fs.String("repo", "", "repository root to index (default: current directory)")
	force := fs.Bool("force", false, "re-chunk and re-embed every file even when unchanged")
	if _, _, err := parseInterleaved(fs, args); err != nil {
		return exitFailure
	}
	rootPath, err := resolveIndexRepo(*repo)
	if err != nil {
		stderr.printf("umb index build: %v\n", err)
		return exitFailure
	}
	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, indexBuildTimeout)
	defer cancel()

	var raw json.RawMessage
	if err := c.Call(callCtx, "index.build", map[string]any{
		indexFieldRootPath: rootPath,
		"force":            *force,
	}, &raw); err != nil {
		return callFailed(stderr, "umb index build: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res struct {
		Root          indexRootWire `json:"root"`
		FilesAdded    int           `json:"files_added"`
		FilesUpdated  int           `json:"files_updated"`
		FilesRemoved  int           `json:"files_removed"`
		FilesSkipped  int           `json:"files_skipped"`
		ChunksIndexed int           `json:"chunks_indexed"`
		DurationMs    int64         `json:"duration_ms"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb index build: invalid response: %v\n", err)
		return exitFailure
	}
	stdout.printf("indexed %s (%s, files=%d, chunks=%d, +%d ~%d -%d skip=%d, %dms)\n",
		printable(res.Root.RootPath), printable(res.Root.Mode),
		res.Root.FileCount, res.Root.ChunkCount,
		res.FilesAdded, res.FilesUpdated, res.FilesRemoved, res.FilesSkipped, res.DurationMs)
	return exitOK
}

func cmdIndexSearch(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb index search", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	repo := fs.String("repo", "", "repository root to search (default: current directory)")
	topK := fs.Int("top-k", 10, "maximum ranked hits to return")
	pathPrefix := fs.String("path-prefix", "", "filter results to relative path prefix")
	kind := fs.String("kind", "", "filter by chunk kind (func|method|type|section|block|text)")
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	query := strings.TrimSpace(strings.Join(pos, " "))
	if query == "" {
		stderr.println("umb index search: query is required")
		return exitFailure
	}
	rootPath, err := resolveIndexRepo(*repo)
	if err != nil {
		stderr.printf("umb index search: %v\n", err)
		return exitFailure
	}
	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	params := map[string]any{
		indexFieldRootPath: rootPath,
		"query":            query,
		"top_k":            *topK,
	}
	if *pathPrefix != "" {
		params["path_prefix"] = *pathPrefix
	}
	if *kind != "" {
		params["kind"] = *kind
	}
	var raw json.RawMessage
	if err := c.Call(callCtx, "index.search", params, &raw); err != nil {
		return callFailed(stderr, "umb index search: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res struct {
		Mode       string         `json:"mode"`
		EmbedModel string         `json:"embed_model,omitempty"`
		Hits       []indexHitWire `json:"hits"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb index search: invalid response: %v\n", err)
		return exitFailure
	}
	if len(res.Hits) == 0 {
		stdout.printf("no hits (%s)\n", printable(res.Mode))
		return exitOK
	}
	stdout.printf("mode=%s hits=%d\n", printable(res.Mode), len(res.Hits))
	for i, h := range res.Hits {
		meta := printable(h.Kind)
		if h.Symbol != "" {
			meta = printable(h.Symbol) + ", " + meta
		}
		stdout.printf("[%d] %s:%d-%d (%s) score=%.4f\n",
			i+1, printable(h.Path), h.StartLine, h.EndLine, meta, h.Score)
		firstLine := strings.TrimSpace(h.Snippet)
		if idx := strings.IndexByte(firstLine, '\n'); idx >= 0 {
			firstLine = firstLine[:idx]
		}
		if firstLine != "" {
			stdout.printf("    %s\n", printable(firstLine))
		}
	}
	return exitOK
}

func cmdIndexClear(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb index clear", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	repo := fs.String("repo", "", "repository root to clear (default: current directory)")
	if _, _, err := parseInterleaved(fs, args); err != nil {
		return exitFailure
	}
	rootPath, err := resolveIndexRepo(*repo)
	if err != nil {
		stderr.printf("umb index clear: %v\n", err)
		return exitFailure
	}
	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var raw json.RawMessage
	if err := c.Call(callCtx, "index.clear", map[string]any{indexFieldRootPath: rootPath}, &raw); err != nil {
		return callFailed(stderr, "umb index clear: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res struct {
		Deleted bool `json:"deleted"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb index clear: invalid response: %v\n", err)
		return exitFailure
	}
	stdout.printf("cleared %s: %v\n", printable(rootPath), res.Deleted)
	return exitOK
}
