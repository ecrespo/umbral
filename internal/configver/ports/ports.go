// Package ports defines the local-only Git storage port for Umbral configuration versioning
// (REQ-CFG-001, DD-027). No remote, push, fetch, or network operation exists on this port.
package ports

import (
	"context"

	"github.com/ecrespo/umbral/internal/configver/domain"
)

// Repo persists and queries strictly local Git commits for Umbral's configuration directory.
type Repo interface {
	// EnsureInit opens or initializes the local Git repository and verifies zero remotes exist.
	EnsureInit(ctx context.Context) error
	// HasRemotes reports whether any Git remote is configured (must always be false).
	HasRemotes(ctx context.Context) (bool, error)
	// Commit stages only the provided allowlisted relative file paths (and removes allowlisted
	// tracked paths absent from files) and records a local commit when changes exist.
	Commit(ctx context.Context, files []string, message, author string) (domain.SnapshotResult, error)
	// History returns up to limit local commits in reverse chronological order.
	History(ctx context.Context, limit int) ([]domain.Revision, error)
	// Diff computes a unified diff between from and to (or HEAD vs working tree when empty).
	Diff(ctx context.Context, from, to string) (domain.DiffResult, error)
	// ReadFilesAt returns the allowlisted files stored at revision without modifying disk.
	ReadFilesAt(ctx context.Context, revision string) (map[string][]byte, error)
}
