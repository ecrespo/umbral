package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveStartCWD_REQ_TUI_014(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	// 1. Explicit -cwd flag wins.
	got, err := resolveStartCWD(tmp, nil)
	if err != nil {
		t.Fatalf("resolveStartCWD(flag): %v", err)
	}
	if got != tmp {
		t.Fatalf("resolveStartCWD(flag) = %q, want %q", got, tmp)
	}

	// 2. Non-existent -cwd returns error.
	if _, err := resolveStartCWD(filepath.Join(tmp, "missing-dir"), nil); err == nil {
		t.Fatal("expected error for missing -cwd directory")
	}

	// 3. Positional directory argument is accepted when -cwd is empty.
	got, err = resolveStartCWD("", []string{tmp})
	if err != nil {
		t.Fatalf("resolveStartCWD(posArg): %v", err)
	}
	if got != tmp {
		t.Fatalf("resolveStartCWD(posArg) = %q, want %q", got, tmp)
	}

	// 4. Default falls back to os.Getwd().
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	got, err = resolveStartCWD("", nil)
	if err != nil {
		t.Fatalf("resolveStartCWD(default): %v", err)
	}
	if got != wd {
		t.Fatalf("resolveStartCWD(default) = %q, want %q", got, wd)
	}
}
