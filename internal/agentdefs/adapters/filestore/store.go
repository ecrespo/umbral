// Package filestore reads and atomically writes canonical Markdown+YAML agent profile files
// under `.umbral/agents/<name>.md` and `$XDG_CONFIG_HOME/umbral/agents/<name>.md`, and scans
// foreign `.claude/agents`, `.gemini/agents`, and `.opencode/agents` directories read-only
// for import (DD-038, REQ-AGP-001, REQ-AGP-003).
package filestore

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ecrespo/umbral/internal/agentdefs/domain"
	"github.com/ecrespo/umbral/internal/agentdefs/ports"
)

const maxProfileFileBytes = 256 << 10

// Store implements ports.FileStore over the local filesystem.
type Store struct{}

var _ ports.FileStore = (*Store)(nil)

// New creates a filesystem profile store.
func New() *Store { return &Store{} }

// AgentsDir returns the canonical agents directory for scope and rootDir.
func AgentsDir(scope domain.Scope, rootDir string) string {
	rootDir = filepath.Clean(strings.TrimSpace(rootDir))
	if rootDir == "" || rootDir == "." {
		return ""
	}
	switch scope {
	case domain.ScopeProject:
		return filepath.Join(rootDir, ".umbral", "agents")
	case domain.ScopeUser:
		return filepath.Join(rootDir, "agents")
	default:
		return ""
	}
}

// ScanScope reads all valid `.md` agent profiles from the canonical directory for scope/rootDir.
// Missing directories return an empty slice without error; symlinks escaping rootDir are skipped.
func (s *Store) ScanScope(scope domain.Scope, rootDir string) ([]domain.Profile, error) {
	dir := AgentsDir(scope, rootDir)
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("agentdefs filestore readdir %s: %w", dir, err)
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		realDir = dir
	}

	var out []domain.Profile
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			continue
		}
		full := filepath.Join(dir, entry.Name())
		target, err := filepath.EvalSymlinks(full)
		if err != nil || !withinDir(realDir, target) {
			continue
		}
		raw, err := readBoundedFile(target)
		if err != nil {
			continue
		}
		prof, _, err := domain.ParseMarkdown(string(raw), entry.Name())
		if err != nil {
			continue
		}
		prof.Scope = scope
		if scope == domain.ScopeProject {
			prof.RepoRoot = filepath.Clean(rootDir)
		}
		prof.FilePath = full
		prof.Enabled = true
		if err := prof.Validate(); err != nil {
			continue
		}
		out = append(out, prof)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// WriteProfile atomically writes a canonical Markdown+YAML profile to disk (`0600`).
func (s *Store) WriteProfile(scope domain.Scope, rootDir string, p domain.Profile) (string, error) {
	if err := domain.ValidName(p.Name); err != nil {
		return "", err
	}
	dir := AgentsDir(scope, rootDir)
	if dir == "" {
		return "", fmt.Errorf("%w: cannot resolve agents directory for scope %q", domain.ErrValidation, scope)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("agentdefs filestore mkdir %s: %w", dir, err)
	}
	dst := filepath.Join(dir, p.Name+".md")
	content := []byte(domain.RenderMarkdown(p))
	tmp, err := os.CreateTemp(dir, ".umbral-agent-*.tmp")
	if err != nil {
		return "", fmt.Errorf("agentdefs filestore temp: %w", err)
	}
	tmpPath := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("agentdefs filestore rename: %w", err)
	}
	return dst, nil
}

// DeleteProfile removes a profile file from disk if present.
func (s *Store) DeleteProfile(filePath string) error {
	if strings.TrimSpace(filePath) == "" {
		return nil
	}
	if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("agentdefs filestore delete %s: %w", filePath, err)
	}
	return nil
}

// ScanForeignPath reads a single `.md` agent file or a directory (e.g., `.claude/agents`,
// `.gemini/agents`, `.opencode/agents`) strictly read-only without mutating foreign files
// (REQ-AGP-001).
func (s *Store) ScanForeignPath(sourcePath string) ([]domain.Profile, []string, error) {
	sourcePath = filepath.Clean(strings.TrimSpace(sourcePath))
	if sourcePath == "" {
		return nil, nil, fmt.Errorf("%w: source_path is required", domain.ErrValidation)
	}
	info, err := os.Stat(sourcePath)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: source_path %q: %w", domain.ErrValidation, sourcePath, err)
	}
	var paths []string
	if info.IsDir() {
		entries, err := os.ReadDir(sourcePath)
		if err != nil {
			return nil, nil, err
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
				paths = append(paths, filepath.Join(sourcePath, e.Name()))
			}
		}
		sort.Strings(paths)
	} else {
		paths = []string{sourcePath}
	}

	var (
		profiles []domain.Profile
		warnings []string
	)
	for _, p := range paths {
		raw, err := readBoundedFile(p)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("skipped %s: %v", p, err))
			continue
		}
		prof, pWarn, err := domain.ParseMarkdown(string(raw), filepath.Base(p))
		for _, w := range pWarn {
			warnings = append(warnings, fmt.Sprintf("%s: %s", filepath.Base(p), w))
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("skipped %s: %v", filepath.Base(p), err))
			continue
		}
		profiles = append(profiles, prof)
	}
	return profiles, warnings, nil
}

func readBoundedFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if info.Size() > maxProfileFileBytes {
		return nil, fmt.Errorf("%s exceeds %d bytes", path, maxProfileFileBytes)
	}
	return os.ReadFile(path) //nolint:gosec // bounded regular file verified above
}

func withinDir(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
