// Package domain holds the pure domain model and security invariants for Umbral's strictly
// local Git configuration versioning (REQ-CFG-001, DD-027).
package domain

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// Domain errors returned by local config versioning.
var (
	ErrSecretDetected   = errors.New("configver: secret pattern detected; refusing to commit to local config history")
	ErrNotAllowlisted   = errors.New("configver: path is not in the config versioning allowlist")
	ErrRemoteForbidden  = errors.New("configver: git remotes are forbidden in Umbral's strictly local config repository")
	ErrRevisionNotFound = errors.New("configver: revision not found")
	ErrInvalidRevision  = errors.New("configver: invalid revision hash")
)

// DefaultGitIgnore ensures that even if an external git binary inspects the local config
// directory, non-allowlisted files (tokens, caches, databases, unknown artifacts) remain ignored.
const DefaultGitIgnore = `# Managed by Umbral (strictly local config versioning — no remotes, no secrets)
*
!config.toml
!models.toml
!.gitignore
!rules/
!rules/*.toml
!agents/
!agents/*.toml
`

// Revision describes a single local configuration commit.
type Revision struct {
	Hash        string   `json:"hash"`
	ShortHash   string   `json:"short_hash"`
	Message     string   `json:"message"`
	Author      string   `json:"author"`
	TimestampMs int64    `json:"timestamp_ms"`
	Files       []string `json:"files"`
}

// SnapshotResult reports the outcome of a Snapshot call.
type SnapshotResult struct {
	Revision Revision `json:"revision"`
	Created  bool     `json:"created"`
}

// DiffResult holds a unified diff between two revisions (or a revision and the working tree).
type DiffResult struct {
	From string `json:"from"`
	To   string `json:"to"`
	Diff string `json:"diff"`
}

// IsAllowlisted reports whether relPath (slash-separated, relative to the Umbral config root)
// is eligible to be staged and committed into the local config repository (REQ-CFG-001).
//
// Only `config.toml`, `models.toml`, `.gitignore`, `rules/*.toml`, and `agents/*.toml` are
// permitted. Path traversal, subdirectories deeper than 1 level, hidden files, `.git/*`,
// databases, tokens, and arbitrary files are strictly rejected.
func IsAllowlisted(relPath string) bool {
	if relPath == "" || strings.Contains(relPath, "\\") || strings.Contains(relPath, "\x00") {
		return false
	}
	if strings.HasPrefix(relPath, "/") {
		return false
	}
	clean := path.Clean(relPath)
	if clean != relPath || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}
	switch clean {
	case "config.toml", "models.toml", ".gitignore":
		return true
	}
	dir, file := path.Split(clean)
	if dir != "rules/" && dir != "agents/" {
		return false
	}
	if file == "" || strings.HasPrefix(file, ".") || !strings.HasSuffix(file, ".toml") {
		return false
	}
	return !strings.Contains(file, "/")
}

// CheckNoSecrets runs Umbral's active redactor over content and refuses any match without
// disclosing the matched secret text (Art. 4, REQ-CFG-001).
func CheckNoSecrets(relPath, content string, redactor secdomain.Redactor) error {
	var res secdomain.Redaction
	if len(redactor.Rules) == 0 && !redactor.Entropy {
		res = secdomain.Redact(content)
	} else {
		res = redactor.Redact(content)
	}
	if len(res.Counts) == 0 && res.Text == content {
		return nil
	}
	names := make([]string, 0, len(res.Counts))
	for name := range res.Counts {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) == 0 {
		return fmt.Errorf("%w in %s", ErrSecretDetected, relPath)
	}
	return fmt.Errorf("%w in %s (%s)", ErrSecretDetected, relPath, strings.Join(names, ", "))
}

// ValidateRevisionHash verifies that hash is a clean 7..40 character hex commit identifier.
func ValidateRevisionHash(hash string) error {
	h := strings.TrimSpace(hash)
	if len(h) < 7 || len(h) > 40 {
		return fmt.Errorf("%w: %q", ErrInvalidRevision, hash)
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return fmt.Errorf("%w: %q", ErrInvalidRevision, hash)
		}
	}
	return nil
}
