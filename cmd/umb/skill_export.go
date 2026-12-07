package main

import (
	"os"
	"path/filepath"
	"strings"

	builtinskills "github.com/ecrespo/umbral/assets/skills"
	"github.com/ecrespo/umbral/internal/context/adapters/skills"
)

// exportBuiltinSkills writes every embedded first-party Umbral base skill bundle
// into destDir/<skill-name>/ so external Agent Skills clients (Antigravity, Claude Code,
// Codex, OpenCode) can load them directly, offline without a daemon (REQ-SKL-009).
func exportBuiltinSkills(destDir string, force, asJSON bool, stdout, stderr *printer) int {
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		stderr.printf("umb skill export-builtins: resolve destination: %v\n", err)
		return exitFailure
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil { // #nosec G301 G703 -- destination explicitly chosen by CLI user
		stderr.printf("umb skill export-builtins: create %s: %v\n", absDest, err)
		return exitFailure
	}
	root, err := os.OpenRoot(absDest)
	if err != nil {
		stderr.printf("umb skill export-builtins: open %s: %v\n", absDest, err)
		return exitFailure
	}
	defer func() { _ = root.Close() }()

	// Pre-flight overwrite check anchored inside root so a failed export never leaves partial copies.
	if !force {
		for _, name := range builtinskills.Names {
			if _, statErr := root.Stat(name); statErr == nil {
				stderr.printf("umb skill export-builtins: %s already exists (pass --force to overwrite)\n", filepath.Join(absDest, name))
				return exitFailure
			}
		}
	}

	exported := make([]string, 0, len(builtinskills.Names))
	for _, name := range builtinskills.Names {
		b, err := skills.ReadBundleFS(builtinskills.FS, name)
		if err != nil {
			stderr.printf("umb skill export-builtins: validate %s: %v\n", name, err)
			return exitFailure
		}
		if force {
			if err := root.RemoveAll(name); err != nil {
				stderr.printf("umb skill export-builtins: clean %s: %v\n", name, err)
				return exitFailure
			}
		}
		for rel, data := range b.Contents {
			relPath := filepath.Join(name, filepath.FromSlash(rel))
			if dir := filepath.Dir(relPath); dir != "." && dir != "" {
				if err := mkdirAllInRoot(root, dir); err != nil {
					stderr.printf("umb skill export-builtins: mkdir %s: %v\n", dir, err)
					return exitFailure
				}
			}
			f, err := root.OpenFile(relPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				stderr.printf("umb skill export-builtins: create %s: %v\n", relPath, err)
				return exitFailure
			}
			_, werr := f.Write(data)
			cerr := f.Close()
			if werr != nil {
				stderr.printf("umb skill export-builtins: write %s: %v\n", relPath, werr)
				return exitFailure
			}
			if cerr != nil {
				stderr.printf("umb skill export-builtins: close %s: %v\n", relPath, cerr)
				return exitFailure
			}
		}
		exported = append(exported, name)
	}

	if asJSON {
		return printJSON(stdout, stderr, map[string]any{
			"destination": destDir,
			"skills":      exported,
		})
	}
	stdout.printf("exported %d Umbral base skills to %s:\n", len(exported), destDir)
	for _, name := range exported {
		stdout.printf("  - %s\n", name)
	}
	return exitOK
}

func mkdirAllInRoot(root *os.Root, relDir string) error {
	parts := strings.Split(filepath.ToSlash(filepath.Clean(relDir)), "/")
	cur := ""
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = cur + "/" + part
		}
		if err := root.Mkdir(cur, 0o755); err != nil && !os.IsExist(err) {
			return err
		}
	}
	return nil
}
