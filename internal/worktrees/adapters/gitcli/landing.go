package gitcli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/ecrespo/umbral/internal/worktrees/domain"
)

// LandingConfig implements ports.Git: it reads the repository's `core.hooksPath` and
// `core.fsmonitor` configuration (across all git config levels, as `git commit` does) and
// resolves any target that lies inside repoRoot into clean slash-separated repo-relative paths.
func (c *CLI) LandingConfig(ctx context.Context, repoRoot string) (domain.LandingConfig, error) {
	rootReal := filepath.Clean(repoRoot)
	if resolved, err := filepath.EvalSymlinks(rootReal); err == nil {
		rootReal = resolved
	}
	var cfg domain.LandingConfig

	if raw, ok, err := c.configValue(ctx, repoRoot, "core.hooksPath", false); err != nil {
		return domain.LandingConfig{}, err
	} else if ok && raw != "" {
		expanded := raw
		if strings.HasPrefix(raw, "~") {
			if p, ok2, err2 := c.configValue(ctx, repoRoot, "core.hooksPath", true); err2 == nil && ok2 && p != "" {
				expanded = p
			}
		}
		cfg.HooksPathRaw = raw
		cfg.HooksPaths = repoRelPaths(rootReal, expanded)
	}

	if raw, ok, err := c.configValue(ctx, repoRoot, "core.fsmonitor", false); err != nil {
		return domain.LandingConfig{}, err
	} else if ok && raw != "" && !isGitBool(raw) {
		cfg.FSMonitorRaw = raw
		cfg.FSMonitorPaths = c.fsmonitorPaths(ctx, repoRoot, rootReal, raw)
	}

	return cfg, nil
}

func (c *CLI) configValue(ctx context.Context, repoRoot, key string, asPath bool) (string, bool, error) {
	args := []string{"config", "--null"}
	if asPath {
		args = append(args, "--type=path")
	}
	args = append(args, "--get", key)
	r := c.run(ctx, call{dir: repoRoot, args: args})
	if r.err != nil {
		if r.exitCode() == 1 {
			return "", false, nil
		}
		return "", false, r.failure("config " + key)
	}
	return strings.TrimSuffix(r.stdout, "\x00"), true, nil
}

// fsmonitorPaths extracts every repo-relative target path referenced by core.fsmonitor. Git
// executes a non-boolean core.fsmonitor through the shell with the working tree as cwd, so both
// a direct path (`tools/fsmon`, `./fsmon`, `~/repo/tools/fsmon`) and a shell command naming a
// relative or repo-local script (`sh ./tools/fsmon --v2`) are checked. Bare words without a
// path separator (such as `watchman` or `sh`) are resolved from PATH, not repoRoot, and ignored.
func (c *CLI) fsmonitorPaths(ctx context.Context, repoRoot, rootReal, raw string) []string {
	var out []string
	add := func(candidate string) {
		if !hasPathSepOrAbs(candidate) {
			return
		}
		for _, rel := range repoRelPaths(rootReal, candidate) {
			if !slices.Contains(out, rel) {
				out = append(out, rel)
			}
		}
	}

	if strings.HasPrefix(raw, "~") {
		if p, ok, err := c.configValue(ctx, repoRoot, "core.fsmonitor", true); err == nil && ok && p != "" {
			add(p)
		}
	}
	add(raw)
	for _, word := range shellWords(raw) {
		add(expandTilde(word))
	}
	return out
}

func isGitBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "true", "false", "yes", "no", "on", "off", "1", "0":
		return true
	}
	return false
}

func hasPathSepOrAbs(s string) bool {
	if s == "" {
		return false
	}
	if filepath.IsAbs(s) || strings.ContainsRune(s, '/') {
		return true
	}
	return runtime.GOOS == goosWindows && strings.ContainsRune(s, '\\')
}

func expandTilde(word string) string {
	if word != "~" && !strings.HasPrefix(word, "~/") && !strings.HasPrefix(word, `~\`) {
		return word
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return word
	}
	if word == "~" {
		return home
	}
	return filepath.Join(home, word[2:])
}

// repoRelPaths resolves raw against repoRoot (both literally and after resolving symlinks along
// any existing prefix) and returns each unique clean slash-separated path that lies inside
// repoRoot (or "." for repoRoot itself).
func repoRelPaths(repoRoot, raw string) []string {
	if raw == "" {
		return nil
	}
	abs := filepath.FromSlash(raw)
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(repoRoot, abs)
	}
	abs = filepath.Clean(abs)

	var out []string
	if rel, ok := relInside(repoRoot, abs); ok {
		out = append(out, rel)
	}
	resolved := evalExistingPrefix(abs)
	if rel, ok := relInside(repoRoot, resolved); ok && !slices.Contains(out, rel) {
		out = append(out, rel)
	}
	return out
}

func relInside(root, target string) (string, bool) {
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// evalExistingPrefix resolves symlinks along the longest existing prefix of abs and re-appends
// any non-existent tail components, so a symlink inside repoRoot (or macOS /var -> /private/var)
// is followed even before the target file has been landed.
func evalExistingPrefix(abs string) string {
	cur := filepath.Clean(abs)
	var tail []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return filepath.Clean(resolved)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

// shellWords splits a command line into words respecting single quotes, double quotes, and
// (on Unix) backslash escapes, so `core.fsmonitor = "sh ./tools/fsmon --v2"` yields each token.
func shellWords(s string) []string {
	var words []string
	var cur strings.Builder
	inWord := false
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
				continue
			}
			if quote == '"' && c == '\\' && runtime.GOOS != goosWindows && i+1 < len(s) {
				next := s[i+1]
				if next == '"' || next == '\\' || next == '$' || next == '`' {
					i++
					cur.WriteByte(next)
					continue
				}
			}
			cur.WriteByte(c)
			continue
		}
		switch c {
		case ' ', '\t', '\n', '\r':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		case '\'', '"':
			quote = c
			inWord = true
		case '\\':
			if runtime.GOOS != goosWindows && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
				inWord = true
			} else {
				cur.WriteByte(c)
				inWord = true
			}
		default:
			cur.WriteByte(c)
			inWord = true
		}
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words
}
