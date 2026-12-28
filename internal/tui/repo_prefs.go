package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// repoModelPrefs maps canonical repository root (or working directory outside git) to the
// user's last selected provider/model in Umbral Code (REQ-TUI-014). Stored outside the
// repository under $XDG_STATE_HOME/umbral/tui_repo_models.json (0600) so git status stays clean.
type repoModelPrefs struct {
	Models map[string]string `json:"models"`
}

// SetRepoPrefsPath configures the JSON file used to persist per-repository model selections
// across Umbral Code restarts. Empty disables disk I/O (default in unit tests for hermeticity).
func (m *Model) SetRepoPrefsPath(path string) {
	m.repoPrefsPath = strings.TrimSpace(path)
	m.restoreRepoModel(m.sessionStartCWD())
}

// restoreRepoModel loads any saved model for cwd's repository root when m.selectedModel is unset.
func (m *Model) restoreRepoModel(cwd string) {
	if m.repoPrefsPath == "" || m.selectedModel != "" || strings.TrimSpace(cwd) == "" {
		return
	}
	key := repoPrefKey(cwd)
	if key == "" {
		return
	}
	prefs := readRepoModelPrefs(m.repoPrefsPath)
	if saved := strings.TrimSpace(prefs.Models[key]); saved != "" {
		m.selectedModel = saved
	}
}

// saveRepoModel persists model for cwd's repository root when repoPrefsPath is configured.
func (m *Model) saveRepoModel(cwd, model string) {
	if m.repoPrefsPath == "" || strings.TrimSpace(model) == "" || strings.TrimSpace(cwd) == "" {
		return
	}
	key := repoPrefKey(cwd)
	if key == "" {
		return
	}
	prefs := readRepoModelPrefs(m.repoPrefsPath)
	if prefs.Models == nil {
		prefs.Models = map[string]string{}
	}
	prefs.Models[key] = strings.TrimSpace(model)
	_ = writeRepoModelPrefs(m.repoPrefsPath, prefs)
}

// repoPrefKey resolves cwd to its nearest enclosing git repository root (or canonical cwd
// when outside a git repo) so subdirectories of one repository share one model preference.
func repoPrefKey(cwd string) string {
	abs, err := filepath.Abs(strings.TrimSpace(cwd))
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	cur := filepath.Clean(abs)
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs)
		}
		cur = parent
	}
}

func readRepoModelPrefs(path string) repoModelPrefs {
	raw, err := os.ReadFile(path) // #nosec G304 -- path is the user's own XDG state file
	if err != nil {
		return repoModelPrefs{Models: map[string]string{}}
	}
	var prefs repoModelPrefs
	if err := json.Unmarshal(raw, &prefs); err != nil || prefs.Models == nil {
		return repoModelPrefs{Models: map[string]string{}}
	}
	return prefs
}

func writeRepoModelPrefs(path string, prefs repoModelPrefs) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(dir, ".tui_repo_models-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}
