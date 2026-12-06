package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestConfigReloadEnforcesSizePermissionsAndAtomicRollback_REQ_SEC_037 verifies that config
// loading and reloading reject escaping symlinks, oversized files, and group/world-writable
// files on Unix, and preserve the last known-good configuration atomically on reload failure.
func TestConfigReloadEnforcesSizePermissionsAndAtomicRollback_REQ_SEC_037(t *testing.T) {
	t.Parallel()

	cfgDir := t.TempDir()
	outsideDir := t.TempDir()

	settingsPath := filepath.Join(cfgDir, "config.toml")
	modelsPath := filepath.Join(cfgDir, "models.toml")

	// 1. Valid initial files load cleanly and populate atomic snapshot.
	if err := os.WriteFile(settingsPath, []byte("[agents]\nmax_concurrent_turns = 7\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(modelsPath, []byte("[router]\npolicy = \"local-first\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	snap, err := LoadSnapshot(nil, settingsPath, modelsPath)
	if err != nil {
		t.Fatalf("initial LoadSnapshot: %v", err)
	}
	if snap.Settings.MaxConcurrentTurns != 7 {
		t.Fatalf("initial MaxConcurrentTurns = %d, want 7", snap.Settings.MaxConcurrentTurns)
	}

	// 2. Symlink escaping config dir is rejected on both LoadSettings and LoadModels.
	outsideFile := filepath.Join(outsideDir, "evil.toml")
	if err := os.WriteFile(outsideFile, []byte("[agents]\nmax_concurrent_turns = 12\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	escapeSettings := filepath.Join(cfgDir, "escape.toml")
	if err := os.Symlink(outsideFile, escapeSettings); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := LoadSettings(nil, escapeSettings); !errors.Is(err, ErrSettingsInvalid) {
		t.Errorf("escaping symlink LoadSettings: err = %v, want ErrSettingsInvalid", err)
	}
	if _, err := LoadModels(escapeSettings); !errors.Is(err, ErrSettingsInvalid) {
		t.Errorf("escaping symlink LoadModels: err = %v, want ErrSettingsInvalid", err)
	}

	// 3. Oversized file (> DefaultMaxConfigBytes) is rejected.
	hugePath := filepath.Join(cfgDir, "huge.toml")
	huge := "# " + strings.Repeat("a", int(DefaultMaxConfigBytes)+16) + "\n"
	if err := os.WriteFile(hugePath, []byte(huge), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSettings(nil, hugePath); !errors.Is(err, ErrSettingsInvalid) {
		t.Errorf("oversized LoadSettings: err = %v, want ErrSettingsInvalid", err)
	}

	// 4. Group/world-writable file rejected on Unix.
	if runtime.GOOS != "windows" {
		worldPath := filepath.Join(cfgDir, "world.toml")
		if err := os.WriteFile(worldPath, []byte("[agents]\nmax_concurrent_turns = 5\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(worldPath, 0o666); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadSettings(nil, worldPath); !errors.Is(err, ErrSettingsInvalid) {
			t.Errorf("0666 LoadSettings: err = %v, want ErrSettingsInvalid", err)
		}
	}

	// 5. Atomic rollback: corrupting models.toml preserves last known-good Settings & Models.
	if err := os.WriteFile(settingsPath, []byte("[agents]\nmax_concurrent_turns = 9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(modelsPath, []byte("[router\nbroken toml"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := snap.Reload(nil, settingsPath, modelsPath); err == nil {
		t.Fatal("Reload with broken models.toml succeeded, want error")
	}
	if snap.Settings.MaxConcurrentTurns != 7 {
		t.Fatalf("after failed Reload, MaxConcurrentTurns = %d, want preserved 7", snap.Settings.MaxConcurrentTurns)
	}

	// 6. Fixing models.toml lets Reload commit atomically.
	if err := os.WriteFile(modelsPath, []byte("[router]\npolicy = \"local-first\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := snap.Reload(nil, settingsPath, modelsPath); err != nil {
		t.Fatalf("Reload after fix: %v", err)
	}
	if snap.Settings.MaxConcurrentTurns != 9 {
		t.Fatalf("after valid Reload, MaxConcurrentTurns = %d, want 9", snap.Settings.MaxConcurrentTurns)
	}
}
