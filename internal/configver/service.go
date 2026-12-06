// Package configver orchestrates strictly local Git versioning of Umbral's configuration
// directory with allowlist filtering, zero-secret redactor enforcement, atomic rollback,
// and zero remote/network capability (Art. 4, REQ-CFG-001, REQ-CFG-002, DD-027).
package configver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/ecrespo/umbral/internal/configver/domain"
	"github.com/ecrespo/umbral/internal/configver/ports"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

const (
	maxConfigScanBytes = 1 << 20
	configFileMode     = fs.FileMode(0o600)
	configDirMode      = fs.FileMode(0o700)
	gitIgnoreFile      = ".gitignore"
)

// Validator validates a candidate set of allowlisted configuration files before Rollback writes
// them to disk. Returning a non-nil error aborts the rollback cleanly with zero disk mutations.
type Validator func(files map[string][]byte) error

// Config configures a local config versioning Service.
type Config struct {
	Dir      string
	Repo     ports.Repo
	Redactor func() secdomain.Redactor
	Validate Validator
}

// Service manages strictly local snapshots, history, diffs, and validated rollbacks for Dir.
type Service struct {
	mu       sync.Mutex
	dir      string
	repo     ports.Repo
	redactor func() secdomain.Redactor
	validate Validator
}

// New constructs a Service from cfg.
func New(cfg Config) *Service {
	red := cfg.Redactor
	if red == nil {
		red = func() secdomain.Redactor { return secdomain.Redactor{} }
	}
	return &Service{
		dir:      filepath.Clean(cfg.Dir),
		repo:     cfg.Repo,
		redactor: red,
		validate: cfg.Validate,
	}
}

// Dir returns the root local configuration directory managed by this service.
func (s *Service) Dir() string { return s.dir }

// Init initializes the strictly local Git repository (verifying zero remotes exist).
func (s *Service) Init(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.repo == nil {
		return errors.New("configver: repository adapter not configured")
	}
	return s.repo.EnsureInit(ctx)
}

// HasRemotes reports whether any Git remote exists (must always be false).
func (s *Service) HasRemotes(ctx context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.repo == nil {
		return false, errors.New("configver: repository adapter not configured")
	}
	return s.repo.HasRemotes(ctx)
}

// Snapshot scans allowlisted config files in Dir, checks every file against Umbral's active
// redactor (refusing any secret match), and commits changes locally.
func (s *Service) Snapshot(ctx context.Context, message, author string) (domain.SnapshotResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked(ctx, message, author)
}

// History returns up to limit local config revisions in reverse chronological order.
func (s *Service) History(ctx context.Context, limit int) ([]domain.Revision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.repo == nil {
		return nil, errors.New("configver: repository adapter not configured")
	}
	return s.repo.History(ctx, limit)
}

// Diff returns the unified diff between from and to (or HEAD vs working tree when to is empty).
func (s *Service) Diff(ctx context.Context, from, to string) (domain.DiffResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.repo == nil {
		return domain.DiffResult{}, errors.New("configver: repository adapter not configured")
	}
	return s.repo.Diff(ctx, from, to)
}

// Rollback reads allowlisted config files from revision, runs the redactor zero-secret check
// and optional TOML validator, writes the restored files atomically with `0o600` permissions,
// and records a local rollback commit.
func (s *Service) Rollback(ctx context.Context, revision, author string) (domain.SnapshotResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.repo == nil {
		return domain.SnapshotResult{}, errors.New("configver: repository adapter not configured")
	}
	files, err := s.repo.ReadFilesAt(ctx, revision)
	if err != nil {
		return domain.SnapshotResult{}, err
	}
	red := s.redactor()
	for rel, content := range files {
		if !domain.IsAllowlisted(rel) {
			return domain.SnapshotResult{}, fmt.Errorf("%w: %s", domain.ErrNotAllowlisted, rel)
		}
		if err := domain.CheckNoSecrets(rel, string(content), red); err != nil {
			return domain.SnapshotResult{}, err
		}
	}
	if s.validate != nil {
		if err := s.validate(files); err != nil {
			return domain.SnapshotResult{}, err
		}
	}

	// Remove allowlisted config files that did not exist at the target revision (never touch .gitignore).
	current, err := s.scanAllowlisted()
	if err != nil {
		return domain.SnapshotResult{}, err
	}
	for _, rel := range current {
		if rel == gitIgnoreFile {
			continue
		}
		if _, existsAtRev := files[rel]; !existsAtRev {
			full := filepath.Join(s.dir, filepath.FromSlash(rel))
			if rerr := os.Remove(full); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
				return domain.SnapshotResult{}, fmt.Errorf("configver: remove %s: %w", rel, rerr)
			}
		}
	}

	// Atomically restore each allowlisted file from revision.
	for rel, content := range files {
		full := filepath.Join(s.dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), configDirMode); err != nil {
			return domain.SnapshotResult{}, fmt.Errorf("configver: mkdir for %s: %w", rel, err)
		}
		if err := writeFileAtomically(full, content, configFileMode); err != nil {
			return domain.SnapshotResult{}, err
		}
	}

	short := strings.TrimSpace(revision)
	if len(short) > 8 {
		short = short[:8]
	}
	return s.snapshotLocked(ctx, fmt.Sprintf("rollback: restore %s", short), author)
}

// ProposeChange validates content against allowlist, active redactor (zero secrets), and the
// TOML Validator, records a "before" local snapshot if needed, writes the file atomically
// (`0o600`), and records an "after" local snapshot (REQ-CFG-003).
func (s *Service) ProposeChange(ctx context.Context, relPath, content, message, author string) (beforeRev, afterRev string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.repo == nil {
		return "", "", errors.New("configver: repository adapter not configured")
	}
	if !domain.IsAllowlisted(relPath) || relPath == gitIgnoreFile {
		return "", "", fmt.Errorf("%w: %s", domain.ErrNotAllowlisted, relPath)
	}
	if len(content) > maxConfigScanBytes {
		return "", "", fmt.Errorf("configver: %s exceeds %d bytes", relPath, maxConfigScanBytes)
	}
	if err := domain.CheckNoSecrets(relPath, content, s.redactor()); err != nil {
		return "", "", err
	}
	if s.validate != nil {
		if err := s.validate(map[string][]byte{relPath: []byte(content)}); err != nil {
			return "", "", err
		}
	}

	// Capture a "before" local snapshot so the user can always roll back to pre-change state.
	beforeSnap, err := s.snapshotLocked(ctx, "pre-change: before "+relPath, author)
	if err != nil {
		return "", "", err
	}
	beforeRev = beforeSnap.Revision.ShortHash

	full := filepath.Join(s.dir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(full), configDirMode); err != nil {
		return "", "", fmt.Errorf("configver: mkdir for %s: %w", relPath, err)
	}
	if err := writeFileAtomically(full, []byte(content), configFileMode); err != nil {
		return "", "", err
	}

	commitMsg := strings.TrimSpace(message)
	if commitMsg == "" {
		commitMsg = "agent: update " + relPath
	}
	afterSnap, err := s.snapshotLocked(ctx, commitMsg, author)
	if err != nil {
		return "", "", err
	}
	return beforeRev, afterSnap.Revision.ShortHash, nil
}

func (s *Service) snapshotLocked(ctx context.Context, message, author string) (domain.SnapshotResult, error) {
	if s.repo == nil {
		return domain.SnapshotResult{}, errors.New("configver: repository adapter not configured")
	}
	if err := s.repo.EnsureInit(ctx); err != nil {
		return domain.SnapshotResult{}, err
	}
	files, err := s.scanAllowlisted()
	if err != nil {
		return domain.SnapshotResult{}, err
	}
	red := s.redactor()
	for _, rel := range files {
		full := filepath.Join(s.dir, filepath.FromSlash(rel))
		info, serr := os.Lstat(full)
		if serr != nil {
			return domain.SnapshotResult{}, fmt.Errorf("configver: stat %s: %w", rel, serr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			// Skip symlinks rather than following potentially external targets.
			continue
		}
		if info.Size() > maxConfigScanBytes {
			return domain.SnapshotResult{}, fmt.Errorf("configver: %s exceeds %d bytes", rel, maxConfigScanBytes)
		}
		data, rerr := os.ReadFile(full) // #nosec G304 -- allowlisted config file under config root
		if rerr != nil {
			return domain.SnapshotResult{}, fmt.Errorf("configver: read %s: %w", rel, rerr)
		}
		if err := domain.CheckNoSecrets(rel, string(data), red); err != nil {
			return domain.SnapshotResult{}, err
		}
	}
	return s.repo.Commit(ctx, files, message, author)
}

func (s *Service) scanAllowlisted() ([]string, error) {
	var out []string
	for _, top := range []string{gitIgnoreFile, "config.toml", "models.toml"} {
		full := filepath.Join(s.dir, top)
		info, err := os.Lstat(full)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("configver: stat %s: %w", top, err)
		}
		if info.Mode().IsRegular() {
			out = append(out, top)
		}
	}
	for _, sub := range []string{"rules", "agents"} {
		entries, err := os.ReadDir(filepath.Join(s.dir, sub))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("configver: readdir %s: %w", sub, err)
		}
		for _, e := range entries {
			if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
				continue
			}
			rel := sub + "/" + e.Name()
			if domain.IsAllowlisted(rel) {
				out = append(out, rel)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

func writeFileAtomically(path string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return fmt.Errorf("configver: create temp for %s: %w", path, err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("configver: write %s: %w", path, err)
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("configver: chmod %s: %w", path, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("configver: sync %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("configver: close %s: %w", path, err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("configver: rename %s: %w", path, err)
	}
	return nil
}
