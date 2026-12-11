package worktrees

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestWorktreeIncludeSafetyAndRejection_REQ_WT_010 verifies REQ-WT-010:
//  1. Valid regular files listed in `.worktreeinclude` are copied relative to repo root.
//  2. Path traversal (`..`), absolute paths, escaping symlinks, `.git` control files,
//     protected directories (`.ssh`, `.config/umbral`), >10 MiB files, and >50 MiB total
//     cumulative payloads are skipped with warnings and NEVER copied.
func TestWorktreeIncludeSafetyAndRejection_REQ_WT_010(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	wt := filepath.Join(base, "wt")
	outside := filepath.Join(base, "outside.txt")
	if err := os.MkdirAll(filepath.Join(repo, "config"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".git", "hooks"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".ssh"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".config", "umbral"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wt, 0o750); err != nil {
		t.Fatal(err)
	}

	writeFile := func(p string, data []byte) {
		t.Helper()
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Valid files
	writeFile(filepath.Join(repo, ".env.local"), []byte("APP_ENV=dev\n"))
	writeFile(filepath.Join(repo, "config", "local.json"), []byte(`{"debug":true}`))
	// Unsafe / secret targets
	writeFile(outside, []byte("secret-outside"))
	writeFile(filepath.Join(repo, ".git", "config"), []byte("[core]\n"))
	writeFile(filepath.Join(repo, ".git", "hooks", "pre-commit"), []byte("#!/bin/sh\n"))
	writeFile(filepath.Join(repo, ".ssh", "id_rsa"), []byte("PRIVATE KEY"))
	writeFile(filepath.Join(repo, ".config", "umbral", "config.toml"), []byte("offline=true"))
	// Oversized single file (>10 MiB)
	writeFile(filepath.Join(repo, "huge.bin"), bytes.Repeat([]byte("A"), MaxWorktreeIncludeFileBytes+1))

	// Escaping symlink (skip creation on platforms where symlinks need privilege)
	escapeLink := filepath.Join(repo, "escape.txt")
	hasSymlink := true
	if err := os.Symlink(outside, escapeLink); err != nil {
		if runtime.GOOS == "windows" {
			hasSymlink = false
		} else {
			t.Fatalf("symlink: %v", err)
		}
	}

	// Cumulative >50 MiB test: six 9 MiB files -> first five (45 MiB) fit, 6th (54 MiB) MUST be skipped.
	chunk9MiB := bytes.Repeat([]byte("B"), 9<<20)
	var includeLines []string
	includeLines = append(includeLines,
		"# comment line",
		".env.local",
		"config/local.json",
		"../outside.txt",
		"/etc/passwd",
		".git/config",
		".git/hooks/pre-commit",
		".ssh/id_rsa",
		".config/umbral/config.toml",
		"huge.bin",
	)
	if hasSymlink {
		includeLines = append(includeLines, "escape.txt")
	}
	for i := 1; i <= 6; i++ {
		name := filepath.Join("chunks", "c"+string(rune('0'+i))+".bin")
		if err := os.MkdirAll(filepath.Join(repo, "chunks"), 0o750); err != nil {
			t.Fatal(err)
		}
		writeFile(filepath.Join(repo, name), chunk9MiB)
		includeLines = append(includeLines, filepath.ToSlash(name))
	}
	writeFile(filepath.Join(repo, WorktreeIncludeFile), []byte(strings.Join(includeLines, "\n")+"\n"))

	copied, warnings, err := ApplyWorktreeInclude(repo, wt)
	if err != nil {
		t.Fatalf("ApplyWorktreeInclude: %v", err)
	}

	// Valid files must exist with exact content.
	gotEnv, err := os.ReadFile(filepath.Join(wt, ".env.local"))
	if err != nil || string(gotEnv) != "APP_ENV=dev\n" {
		t.Fatalf(".env.local not copied cleanly: %q err=%v", gotEnv, err)
	}
	gotCfg, err := os.ReadFile(filepath.Join(wt, "config", "local.json"))
	if err != nil || string(gotCfg) != `{"debug":true}` {
		t.Fatalf("config/local.json not copied cleanly: %q err=%v", gotCfg, err)
	}

	// Rejected entries must NEVER exist in worktree.
	forbidden := []string{
		filepath.Join(wt, ".git", "config"),
		filepath.Join(wt, ".git", "hooks", "pre-commit"),
		filepath.Join(wt, ".ssh", "id_rsa"),
		filepath.Join(wt, ".config", "umbral", "config.toml"),
		filepath.Join(wt, "huge.bin"),
		filepath.Join(wt, "escape.txt"),
		filepath.Join(wt, "chunks", "c6.bin"),
	}
	for _, p := range forbidden {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Fatalf("forbidden path %s was materialized into worktree!", p)
		}
	}

	// 2 valid small files + 5 chunks of 9 MiB = 7 copied files.
	if len(copied) != 7 {
		t.Fatalf("expected 7 copied files, got %d: %v", len(copied), copied)
	}
	// Every unsafe entry should have emitted a warning.
	minWarnings := 7
	if hasSymlink {
		minWarnings = 8
	}
	if len(warnings) < minWarnings {
		t.Fatalf("expected at least %d warnings, got %d: %v", minWarnings, len(warnings), warnings)
	}
}
