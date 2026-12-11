package worktrees

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Safety limits for `.worktreeinclude` materialization (REQ-WT-010).
const (
	WorktreeIncludeFile          = ".worktreeinclude"
	MaxWorktreeIncludeFileBytes  = 10 << 20 // 10 MiB per file
	MaxWorktreeIncludeTotalBytes = 50 << 20 // 50 MiB total per worktree
)

var protectedIncludeSegments = map[string]bool{
	".git":   true,
	".ssh":   true,
	".gnupg": true,
	".aws":   true,
	".kube":  true,
}

// ApplyWorktreeInclude copies listed regular files from repoRoot into worktreePath according to
// `<repoRoot>/.worktreeinclude` (REQ-WT-010). Any entry attempting path traversal (`..`),
// escaping via symlink, targeting `.git` control files (REQ-SEC-027) or protected directories
// (REQ-SEC-025), or exceeding per-file (10 MiB) or total (50 MiB) size caps is skipped with a
// recorded warning and never copied.
func ApplyWorktreeInclude(repoRoot, worktreePath string) (copied, warnings []string, err error) {
	realRepo, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return nil, nil, fmt.Errorf("worktreeinclude: resolve repo root: %w", err)
	}
	realWT, err := filepath.EvalSymlinks(worktreePath)
	if err != nil {
		return nil, nil, fmt.Errorf("worktreeinclude: resolve worktree path: %w", err)
	}

	includePath := filepath.Join(realRepo, WorktreeIncludeFile)
	info, statErr := os.Lstat(includePath)
	if os.IsNotExist(statErr) {
		return nil, nil, nil
	}
	if statErr != nil {
		return nil, nil, fmt.Errorf("worktreeinclude: stat %s: %w", WorktreeIncludeFile, statErr)
	}
	if !info.Mode().IsRegular() {
		return nil, []string{fmt.Sprintf("skipped %s: not a regular file", WorktreeIncludeFile)}, nil
	}

	f, err := os.Open(includePath)
	if err != nil {
		return nil, nil, fmt.Errorf("worktreeinclude: open %s: %w", WorktreeIncludeFile, err)
	}
	defer func() { _ = f.Close() }()

	var totalBytes int64
	seen := map[string]bool{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" || strings.HasPrefix(raw, "#") {
			continue
		}
		if reason := validateIncludeEntry(raw); reason != "" {
			warnings = append(warnings, fmt.Sprintf("skipped %q: %s", raw, reason))
			continue
		}
		rel := filepath.Clean(filepath.FromSlash(raw))
		if seen[rel] {
			continue
		}
		seen[rel] = true

		src := filepath.Join(realRepo, rel)
		srcInfo, lErr := os.Lstat(src)
		if os.IsNotExist(lErr) {
			warnings = append(warnings, fmt.Sprintf("skipped %q: source file does not exist", raw))
			continue
		}
		if lErr != nil {
			warnings = append(warnings, fmt.Sprintf("skipped %q: %v", raw, lErr))
			continue
		}
		// Reject symlinks escaping the repository root or non-regular targets.
		resolvedSrc, evalErr := filepath.EvalSymlinks(src)
		if evalErr != nil {
			warnings = append(warnings, fmt.Sprintf("skipped %q: cannot resolve path (%v)", raw, evalErr))
			continue
		}
		if !pathWithinRoot(realRepo, resolvedSrc) {
			warnings = append(warnings, fmt.Sprintf("skipped %q: symlink escapes repository root", raw))
			continue
		}
		// Reject symlinks pointing to .git or protected directories even inside repo.
		if resolvedRel, rErr := filepath.Rel(realRepo, resolvedSrc); rErr != nil || hasProtectedSegment(resolvedRel) {
			warnings = append(warnings, fmt.Sprintf("skipped %q: resolved path targets protected directory", raw))
			continue
		}
		targetInfo := srcInfo
		if srcInfo.Mode()&os.ModeSymlink != 0 {
			st, stErr := os.Stat(resolvedSrc)
			if stErr != nil {
				warnings = append(warnings, fmt.Sprintf("skipped %q: %v", raw, stErr))
				continue
			}
			targetInfo = st
		}
		if !targetInfo.Mode().IsRegular() {
			warnings = append(warnings, fmt.Sprintf("skipped %q: not a regular file", raw))
			continue
		}
		if targetInfo.Size() > MaxWorktreeIncludeFileBytes {
			warnings = append(warnings, fmt.Sprintf("skipped %q: file size %d exceeds %d-byte limit", raw, targetInfo.Size(), MaxWorktreeIncludeFileBytes))
			continue
		}
		if totalBytes+targetInfo.Size() > MaxWorktreeIncludeTotalBytes {
			warnings = append(warnings, fmt.Sprintf("skipped %q: cumulative size exceeds %d-byte total limit", raw, MaxWorktreeIncludeTotalBytes))
			continue
		}

		dst := filepath.Join(realWT, rel)
		if !pathWithinRoot(realWT, dst) {
			warnings = append(warnings, fmt.Sprintf("skipped %q: destination escapes worktree root", raw))
			continue
		}
		if err := copyRegularFileBounded(resolvedSrc, dst, targetInfo.Mode().Perm(), MaxWorktreeIncludeFileBytes); err != nil {
			warnings = append(warnings, fmt.Sprintf("skipped %q: copy failed: %v", raw, err))
			continue
		}
		totalBytes += targetInfo.Size()
		copied = append(copied, filepath.ToSlash(rel))
	}
	if err := scanner.Err(); err != nil {
		return copied, warnings, fmt.Errorf("worktreeinclude: read %s: %w", WorktreeIncludeFile, err)
	}
	return copied, warnings, nil
}

func validateIncludeEntry(raw string) string {
	norm := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(norm, "/") || filepath.IsAbs(raw) {
		return "absolute paths are forbidden"
	}
	// Reject Windows drive letters like C:...
	if len(norm) >= 2 && norm[1] == ':' {
		return "absolute drive paths are forbidden"
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return "path traversal ('..') is forbidden"
		}
	}
	clean := filepath.Clean(filepath.FromSlash(norm))
	if clean == "." || !filepath.IsLocal(clean) {
		return "path must stay strictly within repository root"
	}
	if hasProtectedSegment(clean) {
		return "targets .git control files or protected directory"
	}
	return ""
}

func hasProtectedSegment(rel string) bool {
	norm := strings.ReplaceAll(filepath.Clean(rel), "\\", "/")
	parts := strings.Split(norm, "/")
	for i, seg := range parts {
		lower := strings.ToLower(seg)
		if protectedIncludeSegments[lower] {
			return true
		}
		// Reject `.config/umbral` or similar protected config paths.
		if lower == ".config" && i+1 < len(parts) && strings.ToLower(parts[i+1]) == "umbral" {
			return true
		}
	}
	return false
}

func pathWithinRoot(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

func copyRegularFileBounded(src, dst string, perm os.FileMode, limit int64) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}
	in, err := os.Open(src) //nolint:gosec // G304: src is symlink-resolved and verified strictly inside repoRoot
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	// Preserve safe non-setuid/setgid permissions.
	safePerm := perm & 0o755
	if safePerm == 0 {
		safePerm = 0o600
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, safePerm) //nolint:gosec // G304: dst is verified strictly inside worktreePath
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(out, io.LimitReader(in, limit+1))
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dst)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return closeErr
	}
	if n > limit {
		_ = os.Remove(dst)
		return fmt.Errorf("file grew past %d-byte limit during copy", limit)
	}
	return nil
}
