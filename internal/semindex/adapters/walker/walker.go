// Package walker enumerates workspace files while enforcing .gitignore and security exclusions (REQ-IDX-001).
package walker

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/ecrespo/umbral/internal/semindex/ports"
)

// FS implements ports.Walker over the local filesystem honoring `.gitignore`, binary
// detection, symlink jailing, size caps, secret filenames, and protected dirs (REQ-IDX-001).
type FS struct{}

// New returns a filesystem Walker.
func New() *FS { return &FS{} }

type ignoreRule struct {
	baseRel string
	pattern string
	dirOnly bool
	negate  bool
}

// Walk enumerates all safe, indexable UTF-8 files under rootPath.
func (w *FS) Walk(ctx context.Context, rootPath string, maxFileBytes int, protectedDirs []string) ([]ports.WalkedFile, error) {
	realRoot, err := filepath.EvalSymlinks(rootPath)
	if err != nil {
		return nil, err
	}
	realRoot = filepath.Clean(realRoot)

	cleanProtected := make([]string, 0, len(protectedDirs))
	for _, d := range protectedDirs {
		if d == "" {
			continue
		}
		if resolved, rErr := filepath.EvalSymlinks(d); rErr == nil {
			cleanProtected = append(cleanProtected, filepath.Clean(resolved))
		} else {
			cleanProtected = append(cleanProtected, filepath.Clean(d))
		}
	}

	var rules []ignoreRule
	if r := loadGitignore(realRoot, ""); len(r) > 0 {
		rules = append(rules, r...)
	}

	var out []ports.WalkedFile
	err = filepath.WalkDir(realRoot, func(full string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			// Skip unreadable entries rather than aborting the whole workspace walk.
			return nil //nolint:nilerr // unreadable entry is intentionally skipped
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, ok := relSlash(realRoot, full)
		if !ok {
			return nil
		}
		name := d.Name()

		if isProtected(full, cleanProtected) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		// Never follow symlinks escaping the root (or symlinks to directories).
		if d.Type()&os.ModeSymlink != 0 && !isSafeSymlinkFile(realRoot, full) {
			return nil
		}

		if d.IsDir() {
			if isAlwaysSkippedDir(name) || isIgnored(rel, true, rules) {
				return filepath.SkipDir
			}
			if sub := loadGitignore(full, rel); len(sub) > 0 {
				rules = append(rules, sub...)
			}
			return nil
		}

		if !d.Type().IsRegular() && d.Type()&os.ModeSymlink == 0 {
			return nil
		}
		if isSecretFileName(name) || isIgnored(rel, false, rules) {
			return nil
		}

		if wf, ok := readIndexableFile(full, rel, d, maxFileBytes); ok {
			out = append(out, wf)
		}
		return nil
	})
	return out, err
}

func relSlash(root, full string) (string, bool) {
	relOS, err := filepath.Rel(root, full)
	if err != nil || relOS == "." {
		return "", false
	}
	return filepath.ToSlash(relOS), true
}

func isSafeSymlinkFile(realRoot, full string) bool {
	target, err := filepath.EvalSymlinks(full)
	if err != nil || !withinRoot(realRoot, target) {
		return false
	}
	info, err := os.Stat(target)
	return err == nil && !info.IsDir()
}

func readIndexableFile(full, rel string, d fs.DirEntry, maxFileBytes int) (ports.WalkedFile, bool) {
	info, err := d.Info()
	if err != nil || info.Size() <= 0 || (maxFileBytes > 0 && info.Size() > int64(maxFileBytes)) {
		return ports.WalkedFile{}, false
	}
	data, err := os.ReadFile(full) //nolint:gosec // root-jailed regular file inside walked workspace
	if err != nil || isBinary(data) {
		return ports.WalkedFile{}, false
	}
	sum := sha256.Sum256(data)
	return ports.WalkedFile{
		RelPath: rel,
		SHA256:  hex.EncodeToString(sum[:]),
		Content: data,
	}, true
}

func isAlwaysSkippedDir(name string) bool {
	switch name {
	case ".git", ".hg", ".svn", "node_modules", "vendor", ".umbral-worktrees", "__pycache__", ".venv", "venv", "dist", "build", "target":
		return true
	}
	return false
}

func isSecretFileName(name string) bool {
	low := strings.ToLower(name)
	if low == ".env" || (strings.HasPrefix(low, ".env.") && !strings.HasSuffix(low, ".example") && !strings.HasSuffix(low, ".sample") && !strings.HasSuffix(low, ".template")) {
		return true
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".jks", ".kdbx"} {
		if strings.HasSuffix(low, ext) {
			return true
		}
	}
	for _, tok := range []string{"id_rsa", "id_ed25519", "id_ecdsa", ".htpasswd", "credentials.json"} {
		if low == tok || strings.HasPrefix(low, tok+".") {
			return true
		}
	}
	return false
}

func isBinary(b []byte) bool {
	sample := b
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	if bytes.IndexByte(sample, 0) >= 0 {
		return true
	}
	return !utf8.Valid(sample)
}

func withinRoot(root, target string) bool {
	rel, err := filepath.Rel(root, filepath.Clean(target))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func isProtected(target string, protected []string) bool {
	clean := filepath.Clean(target)
	for _, p := range protected {
		if clean == p || withinRoot(p, clean) {
			return true
		}
	}
	return false
}

func loadGitignore(dir, relBase string) []ignoreRule {
	f, err := os.Open(filepath.Join(dir, ".gitignore")) //nolint:gosec // root-jailed .gitignore
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var rules []ignoreRule
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		neg := false
		if strings.HasPrefix(line, "!") {
			neg = true
			line = strings.TrimPrefix(line, "!")
		}
		dirOnly := strings.HasSuffix(line, "/")
		line = strings.TrimSuffix(line, "/")
		line = strings.TrimPrefix(line, "/")
		if line == "" {
			continue
		}
		rules = append(rules, ignoreRule{
			baseRel: relBase,
			pattern: line,
			dirOnly: dirOnly,
			negate:  neg,
		})
	}
	return rules
}

func isIgnored(rel string, isDir bool, rules []ignoreRule) bool {
	ignored := false
	for _, r := range rules {
		if r.dirOnly && !isDir {
			continue
		}
		sub := rel
		if r.baseRel != "" {
			prefix := r.baseRel + "/"
			if !strings.HasPrefix(rel, prefix) {
				continue
			}
			sub = strings.TrimPrefix(rel, prefix)
		}
		if matchGitignorePattern(r.pattern, sub) {
			ignored = !r.negate
		}
	}
	return ignored
}

func matchGitignorePattern(pattern, rel string) bool {
	if !strings.Contains(pattern, "/") {
		base := path.Base(rel)
		if ok, _ := path.Match(pattern, base); ok {
			return true
		}
	}
	if ok, _ := path.Match(pattern, rel); ok {
		return true
	}
	// Prefix directory match for patterns like "build/out"
	if strings.HasPrefix(rel, pattern+"/") {
		return true
	}
	return false
}
