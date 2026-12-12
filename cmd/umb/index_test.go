package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestUmbIndexCLICommands_REQ_IDX_006(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	rootObj := map[string]any{
		"id":          "idx_01",
		"root_path":   repo,
		"state":       "ready",
		"mode":        "hybrid",
		"embed_model": "ollama/nomic-embed-text",
		"embed_dims":  768,
		"file_count":  12,
		"chunk_count": 48,
	}
	socket := serveFakeDaemon(t, map[string]any{
		"index.status": map[string]any{"roots": []any{rootObj}},
		"index.build": map[string]any{
			"root":           rootObj,
			"files_added":    12,
			"files_updated":  0,
			"files_removed":  0,
			"files_skipped":  0,
			"chunks_indexed": 48,
			"duration_ms":    85,
		},
		"index.search": map[string]any{
			"mode":        "hybrid",
			"embed_model": "ollama/nomic-embed-text",
			"hits": []any{
				map[string]any{
					"path":       "internal/trust.go",
					"symbol":     "VerifyPin\x1b[31m",
					"kind":       "func",
					"start_line": 10,
					"end_line":   20,
					"score":      0.0328,
					"snippet":    "func VerifyPin() { /* \x1b[2Jclean */ }",
				},
			},
		},
		"index.clear": map[string]any{"deleted": true},
	})

	runCLI := func(args ...string) string {
		t.Helper()
		var out, errBuf bytes.Buffer
		full := append(args, "--socket", socket, "--no-autostart")
		if code := run(full, &out, &errBuf); code != exitOK {
			t.Fatalf("umb %v exit=%d stderr=%q", args, code, errBuf.String())
		}
		return out.String()
	}

	if got := runCLI("index", "status"); !strings.Contains(got, "hybrid") || !strings.Contains(got, "chunks=48") {
		t.Fatalf("status: %q", got)
	}
	if got := runCLI("index", "build", "--repo", repo, "--force"); !strings.Contains(got, "indexed ") || !strings.Contains(got, "+12") {
		t.Fatalf("build: %q", got)
	}
	// Verify search output sanitizes ANSI escapes (REQ-SEC-035).
	gotSearch := runCLI("index", "search", "digest pinning", "--repo", repo, "--top-k", "5")
	if !strings.Contains(gotSearch, "internal/trust.go:10-20") || strings.Contains(gotSearch, "\x1b") {
		t.Fatalf("search output not sanitized or missing hit: %q", gotSearch)
	}
	if gotJSON := runCLI("index", "search", "digest", "--repo", repo, "--json"); !strings.Contains(gotJSON, `"hybrid"`) {
		t.Fatalf("search --json: %q", gotJSON)
	}
	if got := runCLI("index", "clear", "--repo", repo); !strings.Contains(got, "cleared ") || !strings.Contains(got, "true") {
		t.Fatalf("clear: %q", got)
	}
}
