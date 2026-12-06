package config

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDesktopPrefsRoundTripAndPreserveOtherSections_REQ_DSK_006(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, SettingsFileName)

	// Absent file returns defaults.
	got, err := LoadDesktopPrefs(path)
	if err != nil {
		t.Fatalf("LoadDesktopPrefs(absent): %v", err)
	}
	if got != DefaultDesktopPrefs() {
		t.Fatalf("default prefs = %+v, want %+v", got, DefaultDesktopPrefs())
	}

	// Seed config.toml with comments, other sections, and an [acp] block.
	initial := strings.Join([]string{
		"# user settings",
		"[experimental]",
		"pane_history = true",
		"",
		"[sandbox]",
		"mode = \"enforce\"",
		"",
	}, "\n")
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatalf("write initial: %v", err)
	}

	want := DesktopPrefs{
		Theme:            "Nord",
		Accent:           "#88c0d0",
		Language:         "es",
		SidebarCollapsed: true,
	}
	if err := SaveDesktopPrefs(path, want); err != nil {
		t.Fatalf("SaveDesktopPrefs: %v", err)
	}

	// Verify file permissions on Unix.
	if runtime.GOOS != osWindows {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat: %v", err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("mode = %o, want owner-only 0600", info.Mode().Perm())
		}
	}

	// Load via LoadSettings and confirm zero unknown-key warnings and full preservation.
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))
	settings, err := LoadSettings(logger, path)
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if strings.Contains(logBuf.String(), "unknown setting ignored") {
		t.Fatalf("unexpected unknown setting warning: %s", logBuf.String())
	}
	if !settings.PaneHistory {
		t.Fatalf("PaneHistory was lost after SaveDesktopPrefs")
	}
	if settings.Desktop != want {
		t.Fatalf("settings.Desktop = %+v, want %+v", settings.Desktop, want)
	}

	// Updating again with empty Accent removes the accent line without breaking parseTOMLSubset.
	want2 := DesktopPrefs{
		Theme:            "Dracula",
		Accent:           "",
		Language:         "en",
		SidebarCollapsed: false,
	}
	if err := SaveDesktopPrefs(path, want2); err != nil {
		t.Fatalf("SaveDesktopPrefs(update): %v", err)
	}
	got2, err := LoadDesktopPrefs(path)
	if err != nil {
		t.Fatalf("LoadDesktopPrefs(update): %v", err)
	}
	if got2 != want2 {
		t.Fatalf("got2 = %+v, want %+v", got2, want2)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if !strings.Contains(string(raw), "# user settings") || !strings.Contains(string(raw), "pane_history = true") {
		t.Fatalf("existing content not preserved:\n%s", string(raw))
	}
}

func TestDesktopPrefsValidation_REQ_DSK_006(t *testing.T) {
	for _, preset := range DesktopThemePresets() {
		p, err := ValidateDesktopPrefs(DesktopPrefs{Theme: preset, Accent: "#FF8800", Language: "EN"})
		if err != nil {
			t.Fatalf("preset %q rejected: %v", preset, err)
		}
		if p.Accent != "#ff8800" || p.Language != "en" {
			t.Fatalf("normalization failed: %+v", p)
		}
	}
	if _, err := ValidateDesktopPrefs(DesktopPrefs{Theme: "UnknownTheme"}); err == nil {
		t.Fatal("expected error for unknown theme")
	}
	if _, err := ValidateDesktopPrefs(DesktopPrefs{Theme: "Nord", Accent: "not-a-color"}); err == nil {
		t.Fatal("expected error for invalid accent hex")
	}
	if _, err := ValidateDesktopPrefs(DesktopPrefs{Theme: "Nord", Language: "fr"}); err == nil {
		t.Fatal("expected error for unsupported language")
	}
}
