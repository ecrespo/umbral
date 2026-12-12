// Package tomlconfig reads and atomically writes `.umbral/hooks.toml` and
// `$XDG_CONFIG_HOME/umbral/hooks.toml`, resolves referenced local script bytes for SHA-256
// trust digests, and imports read-only hooks from `.claude/settings.json` and
// `.gemini/settings.json` (DD-039, REQ-HOK-001, REQ-HOK-004).
package tomlconfig

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/ecrespo/umbral/internal/hooks/domain"
	"github.com/ecrespo/umbral/internal/hooks/ports"
)

const maxScriptDigestBytes = 1 << 20 // 1 MiB cap when hashing referenced local script

// Loader implements ports.ConfigLoader.
type Loader struct{}

var _ ports.ConfigLoader = (*Loader)(nil)

// New returns a filesystem TOML/JSON hook configuration loader.
func New() *Loader { return &Loader{} }

type tomlFile struct {
	Hooks []tomlHook `toml:"hooks"`
}

type tomlHook struct {
	Name           string `toml:"name"`
	Event          string `toml:"event"`
	Matcher        string `toml:"matcher,omitempty"`
	HandlerType    string `toml:"type"`
	Command        string `toml:"command,omitempty"`
	PromptTemplate string `toml:"prompt,omitempty"`
	Model          string `toml:"model,omitempty"`
	ModelClass     string `toml:"model_class,omitempty"`
	LocalOnly      bool   `toml:"local_only,omitempty"`
	WasmPlugin     string `toml:"wasm_plugin,omitempty"`
	TimeoutMs      int    `toml:"timeout_ms,omitempty"`
	FailMode       string `toml:"fail_mode,omitempty"`
	Enabled        *bool  `toml:"enabled,omitempty"`
}

func configPathFor(scope domain.Scope, rootDir string) string {
	switch scope {
	case domain.ScopeProject:
		return filepath.Join(rootDir, ".umbral", "hooks.toml")
	default:
		return filepath.Join(rootDir, "hooks.toml")
	}
}

// LoadScope reads all declarative hooks from the scope's `hooks.toml` file.
// Missing files return an empty slice with nil error.
func (l *Loader) LoadScope(scope domain.Scope, rootDir string) ([]domain.Hook, error) {
	if strings.TrimSpace(rootDir) == "" {
		return nil, nil
	}
	fp := configPathFor(scope, rootDir)
	raw, err := os.ReadFile(fp) //nolint:gosec // G304: fp is constructed from configured rootDir + fixed hooks.toml
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("tomlconfig: read %s: %w", fp, err)
	}
	var doc tomlFile
	if err := toml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("tomlconfig: parse %s: %w", fp, err)
	}
	out := make([]domain.Hook, 0, len(doc.Hooks))
	for _, th := range doc.Hooks {
		enabled := true
		if th.Enabled != nil {
			enabled = *th.Enabled
		}
		h := domain.Hook{
			Name:           th.Name,
			Scope:          scope,
			FilePath:       fp,
			Event:          domain.Event(strings.TrimSpace(th.Event)),
			Matcher:        th.Matcher,
			HandlerType:    domain.HandlerType(strings.ToLower(strings.TrimSpace(th.HandlerType))),
			Command:        th.Command,
			PromptTemplate: th.PromptTemplate,
			Model:          th.Model,
			ModelClass:     th.ModelClass,
			LocalOnly:      th.LocalOnly,
			WasmPlugin:     th.WasmPlugin,
			TimeoutMs:      th.TimeoutMs,
			FailMode:       domain.FailMode(strings.ToLower(strings.TrimSpace(th.FailMode))),
			Enabled:        enabled,
		}
		if scope == domain.ScopeProject {
			h.RepoRoot = filepath.Clean(rootDir)
		}
		h.Normalize()
		var scriptBytes []byte
		if h.HandlerType == domain.HandlerCommand {
			scriptBytes = l.ReadReferencedScript(h.RepoRoot, h.Command)
		}
		h.SHA256 = domain.CanonicalDigest(h, scriptBytes)
		out = append(out, h)
	}
	return out, nil
}

// SaveScope atomically writes all hooks of scope to its canonical `hooks.toml` file.
func (l *Loader) SaveScope(scope domain.Scope, rootDir string, hooks []domain.Hook) (string, error) {
	if strings.TrimSpace(rootDir) == "" {
		return "", fmt.Errorf("%w: root directory is required to write hooks.toml", domain.ErrValidation)
	}
	fp := configPathFor(scope, rootDir)
	if err := os.MkdirAll(filepath.Dir(fp), 0o750); err != nil {
		return "", fmt.Errorf("tomlconfig: mkdir %s: %w", filepath.Dir(fp), err)
	}
	doc := tomlFile{Hooks: make([]tomlHook, 0, len(hooks))}
	for _, h := range hooks {
		en := h.Enabled
		doc.Hooks = append(doc.Hooks, tomlHook{
			Name:           h.Name,
			Event:          string(h.Event),
			Matcher:        h.Matcher,
			HandlerType:    string(h.HandlerType),
			Command:        h.Command,
			PromptTemplate: h.PromptTemplate,
			Model:          h.Model,
			ModelClass:     h.ModelClass,
			LocalOnly:      h.LocalOnly,
			WasmPlugin:     h.WasmPlugin,
			TimeoutMs:      h.TimeoutMs,
			FailMode:       string(h.FailMode),
			Enabled:        &en,
		})
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(doc); err != nil {
		return "", fmt.Errorf("tomlconfig: encode hooks.toml: %w", err)
	}
	tmp := fp + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return "", fmt.Errorf("tomlconfig: write temp %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, fp); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("tomlconfig: rename %s: %w", fp, err)
	}
	return fp, nil
}

// ReadReferencedScript inspects command tokens for a local script file under repoRoot and
// returns its bytes (up to 1 MiB) so modifying the script invalidates the SHA-256 trust pin
// (REQ-HOK-004).
func (l *Loader) ReadReferencedScript(repoRoot, command string) []byte {
	if strings.TrimSpace(repoRoot) == "" || strings.TrimSpace(command) == "" {
		return nil
	}
	realRoot, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		realRoot = filepath.Clean(repoRoot)
	}
	var combined bytes.Buffer
	for _, tok := range strings.Fields(command) {
		tok = strings.Trim(tok, `"'`)
		if tok == "" || strings.HasPrefix(tok, "-") {
			continue
		}
		var cand string
		switch {
		case filepath.IsAbs(tok):
			cand = filepath.Clean(tok)
		case strings.Contains(tok, "/") || strings.Contains(tok, "\\") || strings.HasSuffix(tok, ".sh") || strings.HasSuffix(tok, ".py") || strings.HasSuffix(tok, ".mjs"):
			cand = filepath.Join(realRoot, filepath.FromSlash(tok))
		default:
			continue
		}
		realCand, evalErr := filepath.EvalSymlinks(cand)
		if evalErr != nil {
			continue
		}
		rel, relErr := filepath.Rel(realRoot, realCand)
		if relErr != nil || !filepath.IsLocal(rel) {
			continue
		}
		info, stErr := os.Stat(realCand)
		if stErr != nil || !info.Mode().IsRegular() || info.Size() > maxScriptDigestBytes {
			continue
		}
		data, rErr := os.ReadFile(realCand)
		if rErr != nil {
			continue
		}
		combined.WriteString(filepath.ToSlash(rel))
		combined.WriteByte(0)
		combined.Write(data)
		combined.WriteByte(0)
	}
	if combined.Len() == 0 {
		return nil
	}
	return combined.Bytes()
}

var nonSlugRe = regexp.MustCompile(`[^a-z0-9_-]+`)

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-_")
	if s == "" {
		return "imported-hook"
	}
	if len(s) > 48 {
		s = s[:48]
	}
	return s
}

// Map foreign Claude Code / Gemini CLI event names to Umbral canonical lifecycle events.
func mapForeignEvent(raw string) (domain.Event, bool) {
	switch strings.TrimSpace(raw) {
	case "PreToolUse", "BeforeTool":
		return domain.EventPreToolUse, true
	case "PostToolUse", "AfterTool":
		return domain.EventPostToolUse, true
	case "PostToolUseFailure":
		return domain.EventPostToolUseFailure, true
	case "UserPromptSubmit":
		return domain.EventUserPromptSubmit, true
	case "BeforeAgent", "BeforeTurn":
		return domain.EventBeforeTurn, true
	case "AfterAgent", "Stop":
		return domain.EventStop, true
	case "SessionStart":
		return domain.EventSessionStart, true
	case "PreCompact":
		return domain.EventPreCompact, true
	case "SubagentStart":
		return domain.EventSubagentStart, true
	case "SubagentStop":
		return domain.EventSubagentStop, true
	case "WorktreeCreate":
		return domain.EventWorktreeCreate, true
	case "WorktreeRemove":
		return domain.EventWorktreeRemove, true
	case "Notification":
		return domain.EventNotification, true
	default:
		return "", false
	}
}

// ImportForeign parses `.claude/settings.json` or `.gemini/settings.json` read-only into
// Umbral project-scoped hooks (always untrusted/held until SHA-256 pinned, REQ-HOK-001/004).
func (l *Loader) ImportForeign(sourcePath, repoRoot string) ([]domain.Hook, []string, error) {
	raw, err := os.ReadFile(sourcePath) //nolint:gosec // G304: user-provided explicit import path
	if err != nil {
		return nil, nil, fmt.Errorf("tomlconfig: read %s: %w", sourcePath, err)
	}
	type foreignAction struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Prompt  string `json:"prompt"`
		Timeout int    `json:"timeout"`
	}
	type foreignRule struct {
		Matcher string          `json:"matcher"`
		Hooks   []foreignAction `json:"hooks"`
	}
	var doc struct {
		Hooks map[string][]foreignRule `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, nil, fmt.Errorf("tomlconfig: parse foreign settings JSON %s: %w", sourcePath, err)
	}
	var imported []domain.Hook
	var warnings []string
	idx := 0
	for evName, rules := range doc.Hooks {
		ev, ok := mapForeignEvent(evName)
		if !ok {
			warnings = append(warnings, fmt.Sprintf("skipped unsupported foreign event %q", evName))
			continue
		}
		for _, rule := range rules {
			matcher := strings.TrimSpace(rule.Matcher)
			if matcher == "" {
				matcher = "*"
			}
			for _, act := range rule.Hooks {
				idx++
				ht := domain.HandlerCommand
				if strings.EqualFold(strings.TrimSpace(act.Type), "prompt") {
					ht = domain.HandlerPrompt
				}
				timeoutMs := act.Timeout
				if timeoutMs > 0 && timeoutMs < 100 {
					// Claude/Gemini often express timeout in seconds.
					timeoutMs *= 1000
				}
				h := domain.Hook{
					Name:           fmt.Sprintf("import-%s-%d", slugify(evName), idx),
					Scope:          domain.ScopeProject,
					RepoRoot:       filepath.Clean(repoRoot),
					FilePath:       sourcePath,
					Event:          ev,
					Matcher:        matcher,
					HandlerType:    ht,
					Command:        strings.TrimSpace(act.Command),
					PromptTemplate: strings.TrimSpace(act.Prompt),
					TimeoutMs:      timeoutMs,
					Enabled:        true,
				}
				h.Normalize()
				if err := h.Validate(); err != nil {
					warnings = append(warnings, fmt.Sprintf("skipped invalid hook %s: %v", h.Name, err))
					continue
				}
				var scriptBytes []byte
				if h.HandlerType == domain.HandlerCommand {
					scriptBytes = l.ReadReferencedScript(h.RepoRoot, h.Command)
				}
				h.SHA256 = domain.CanonicalDigest(h, scriptBytes)
				imported = append(imported, h)
			}
		}
	}
	return imported, warnings, nil
}
