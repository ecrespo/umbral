package fyneapp_test

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain isolates desktop UI tests from the developer's real XDG directories so user
// language/theme settings in config.toml never leak into headless Fyne tests.
func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "umbral-fyneapp-test-*")
	if err != nil {
		os.Exit(1)
	}
	_ = os.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	_ = os.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))
	_ = os.Setenv("XDG_RUNTIME_DIR", filepath.Join(tmp, "run"))
	code := m.Run()
	_ = os.RemoveAll(tmp)
	os.Exit(code)
}
