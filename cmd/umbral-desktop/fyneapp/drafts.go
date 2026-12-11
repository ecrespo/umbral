package fyneapp

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	draftsFileName     = "desktop-drafts.json"
	draftSaveDebounce  = 250 * time.Millisecond
	maxDraftFileBytes  = 1 << 20 // 1 MiB ceiling on disk load
	maxDraftRunes      = 100_000 // matches API §5.20 thread.send text limit
	maxPersistedDrafts = 200
)

// draftsFilePath returns the private per-user path for persisted unsent thread drafts.
// When homeDir matches the real OS home directory and XDG_STATE_HOME is set, it honors
// $XDG_STATE_HOME/umbral/desktop-drafts.json; otherwise it stays strictly inside homeDir
// so tests using t.TempDir() remain hermetic.
func draftsFilePath(homeDir string) string {
	homeDir = strings.TrimSpace(homeDir)
	if homeDir == "" {
		return ""
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); xdg != "" {
		if realHome, err := os.UserHomeDir(); err == nil && filepath.Clean(homeDir) == filepath.Clean(realHome) {
			return filepath.Join(xdg, "umbral", draftsFileName)
		}
	}
	return filepath.Join(homeDir, ".local", "state", "umbral", draftsFileName)
}

func loadDraftsFile(path string) map[string]string {
	out := make(map[string]string)
	if path == "" {
		return out
	}
	//nolint:gosec // path is derived from the user's own home / XDG_STATE_HOME directory
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer func() { _ = f.Close() }()

	raw, err := io.ReadAll(io.LimitReader(f, maxDraftFileBytes))
	if err != nil || len(raw) == 0 {
		return out
	}
	var loaded map[string]string
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return out
	}
	for k, val := range loaded {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(val) != "" {
			out[k] = val
		}
	}
	return out
}

func saveDraftsFile(path string, drafts map[string]string) error {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	cleaned := make(map[string]string, len(drafts))
	for k, val := range drafts {
		if strings.TrimSpace(k) == "" || strings.TrimSpace(val) == "" {
			continue
		}
		if len(cleaned) >= maxPersistedDrafts {
			break
		}
		runes := []rune(val)
		if len(runes) > maxDraftRunes {
			val = string(runes[:maxDraftRunes])
		}
		cleaned[k] = val
	}

	raw, err := json.Marshal(cleaned)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".desktop-drafts-*.tmp")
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

// DraftFor returns the currently persisted unsent draft for threadID, or "".
func (v *ThreadsView) DraftFor(threadID string) string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.drafts == nil {
		return ""
	}
	return v.drafts[threadID]
}

// PromptText returns the current text inside the composer entry.
func (v *ThreadsView) PromptText() string {
	if v.promptEntry == nil {
		return ""
	}
	return v.promptEntry.Text
}

// SetPromptText sets the composer entry text as if the user typed it, recording a draft for
// the active thread.
func (v *ThreadsView) SetPromptText(text string) {
	if v.promptEntry == nil {
		return
	}
	v.promptEntry.SetText(text)
}

func (v *ThreadsView) initDraftsFromDiskLocked() {
	if v.draftsLoaded {
		return
	}
	v.drafts = loadDraftsFile(draftsFilePath(v.homeDir))
	v.draftsLoaded = true
}

func (v *ThreadsView) onPromptChanged(text string) {
	v.mu.Lock()
	if v.loadingDraft || v.activeThreadID == "" {
		v.mu.Unlock()
		return
	}
	v.initDraftsFromDiskLocked()
	tid := v.activeThreadID
	if strings.TrimSpace(text) == "" {
		delete(v.drafts, tid)
	} else {
		v.drafts[tid] = text
	}
	if v.draftSaveTimer != nil {
		v.draftSaveTimer.Stop()
	}
	v.draftSaveTimer = time.AfterFunc(draftSaveDebounce, func() {
		v.FlushDrafts()
	})
	v.mu.Unlock()
}

func (v *ThreadsView) restorePromptDraft(text string) {
	if v.promptEntry == nil {
		return
	}
	v.mu.Lock()
	v.loadingDraft = true
	v.mu.Unlock()
	v.promptEntry.SetText(text)
	v.mu.Lock()
	v.loadingDraft = false
	v.mu.Unlock()
}

// FlushDrafts immediately persists all unsent thread drafts to disk (safe to call on exit).
func (v *ThreadsView) FlushDrafts() {
	v.mu.Lock()
	if v.draftSaveTimer != nil {
		v.draftSaveTimer.Stop()
		v.draftSaveTimer = nil
	}
	if !v.draftsLoaded || v.homeDir == "" {
		v.mu.Unlock()
		return
	}
	path := draftsFilePath(v.homeDir)
	snapshot := make(map[string]string, len(v.drafts))
	for k, val := range v.drafts {
		snapshot[k] = val
	}
	v.mu.Unlock()

	_ = saveDraftsFile(path, snapshot)
}
