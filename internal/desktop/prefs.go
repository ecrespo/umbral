package desktop

import (
	"github.com/ecrespo/umbral/internal/config"
)

// Prefs holds the desktop client's user-configurable preferences stored under `[desktop]` in
// `config.toml` (REQ-DSK-006, REQ-DSK-007, REQ-DSK-008). Exposing this façade keeps
// `cmd/umbral-desktop` within `scripts/desktop_imports.sh`'s strict import boundary.
type Prefs struct {
	Theme            string
	Accent           string
	Language         string
	SidebarCollapsed bool
}

// DefaultPrefs returns Umbral Desktop's default theme, accent, language, and sidebar state.
func DefaultPrefs() Prefs {
	return fromConfigPrefs(config.DefaultDesktopPrefs())
}

// ThemePresets returns the built-in desktop theme preset names in display order.
func ThemePresets() []string {
	return config.DesktopThemePresets()
}

// NormalizeHexAccent validates and normalizes an optional `#RRGGBB` accent color string.
func NormalizeHexAccent(raw string) (string, error) {
	return config.NormalizeHexAccent(raw)
}

// LoadPrefs loads `[desktop]` preferences from the default `config.toml` path.
func LoadPrefs() (Prefs, error) {
	path, err := config.SettingsPath()
	if err != nil {
		return DefaultPrefs(), err
	}
	return LoadPrefsFrom(path)
}

// SavePrefs persists `[desktop]` preferences to the default `config.toml` path.
func SavePrefs(p Prefs) error {
	path, err := config.SettingsPath()
	if err != nil {
		return err
	}
	return SavePrefsTo(path, p)
}

// LoadPrefsFrom loads `[desktop]` preferences from a specific `config.toml` path.
func LoadPrefsFrom(path string) (Prefs, error) {
	dp, err := config.LoadDesktopPrefs(path)
	if err != nil {
		return DefaultPrefs(), err
	}
	return fromConfigPrefs(dp), nil
}

// SavePrefsTo persists `[desktop]` preferences to a specific `config.toml` path.
func SavePrefsTo(path string, p Prefs) error {
	return config.SaveDesktopPrefs(path, toConfigPrefs(p))
}

func fromConfigPrefs(dp config.DesktopPrefs) Prefs {
	return Prefs{
		Theme:            dp.Theme,
		Accent:           dp.Accent,
		Language:         dp.Language,
		SidebarCollapsed: dp.SidebarCollapsed,
	}
}

func toConfigPrefs(p Prefs) config.DesktopPrefs {
	return config.DesktopPrefs{
		Theme:            p.Theme,
		Accent:           p.Accent,
		Language:         p.Language,
		SidebarCollapsed: p.SidebarCollapsed,
	}
}
