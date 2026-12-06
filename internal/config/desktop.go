package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	desktopSection      = "desktop"
	desktopThemeKey     = "theme"
	desktopAccentKey    = "accent"
	desktopLanguageKey  = "language"
	desktopSidebarKey   = "sidebar_collapsed"
	defaultDesktopTheme = "Umbral Dark"
	defaultDesktopLang  = "en"
	desktopLangSpanish  = "es"
	hexColorDigitsLen   = 6
	hexColorPrefixedLen = 7
	desktopFileMode     = fs.FileMode(0o600)
)

var desktopThemePresets = []string{
	"Umbral Dark",
	"Umbral Light",
	"High Contrast",
	"Nord",
	"Solarized Dark",
	"Dracula",
}

// DesktopPrefs holds `[desktop]` settings in `config.toml` (REQ-DSK-006, REQ-DSK-007, REQ-DSK-008).
type DesktopPrefs struct {
	Theme            string
	Accent           string
	Language         string
	SidebarCollapsed bool
}

// DefaultDesktopPrefs returns Umbral Desktop's default theme, accent, language, and sidebar state.
func DefaultDesktopPrefs() DesktopPrefs {
	return DesktopPrefs{
		Theme:            defaultDesktopTheme,
		Accent:           "",
		Language:         defaultDesktopLang,
		SidebarCollapsed: false,
	}
}

// DesktopThemePresets returns a copy of the built-in desktop theme preset names in display order.
func DesktopThemePresets() []string {
	out := make([]string, len(desktopThemePresets))
	copy(out, desktopThemePresets)
	return out
}

// ValidThemeName reports whether name is one of the built-in desktop theme presets.
func ValidThemeName(name string) bool {
	for _, p := range desktopThemePresets {
		if p == name {
			return true
		}
	}
	return false
}

// NormalizeHexAccent validates an optional 6-digit RGB hex color (`#RRGGBB` or `RRGGBB`) and
// returns its lowercase `#rrggbb` canonical form, or `""` when raw is empty.
func NormalizeHexAccent(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if len(s) == hexColorDigitsLen && !strings.HasPrefix(s, "#") {
		s = "#" + s
	}
	if len(s) != hexColorPrefixedLen || s[0] != '#' {
		return "", fmt.Errorf("accent %q must be a #RRGGBB hex color", raw)
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return "", fmt.Errorf("accent %q must be a #RRGGBB hex color", raw)
		}
	}
	return strings.ToLower(s), nil
}

// NormalizeLanguage validates and canonicalizes a desktop UI language code (`en` or `es`).
func NormalizeLanguage(code string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(code))
	switch s {
	case "", defaultDesktopLang:
		return defaultDesktopLang, nil
	case desktopLangSpanish:
		return desktopLangSpanish, nil
	default:
		return "", fmt.Errorf("language %q is unsupported; want en or es", code)
	}
}

// ValidateDesktopPrefs applies defaults for blank fields and validates every `[desktop]` value.
func ValidateDesktopPrefs(p DesktopPrefs) (DesktopPrefs, error) {
	if strings.TrimSpace(p.Theme) == "" {
		p.Theme = defaultDesktopTheme
	}
	if !ValidThemeName(p.Theme) {
		return DesktopPrefs{}, fmt.Errorf("unknown desktop theme %q", p.Theme)
	}
	accent, err := NormalizeHexAccent(p.Accent)
	if err != nil {
		return DesktopPrefs{}, err
	}
	p.Accent = accent
	lang, err := NormalizeLanguage(p.Language)
	if err != nil {
		return DesktopPrefs{}, err
	}
	p.Language = lang
	return p, nil
}

// LoadDesktopPrefs reads `[desktop]` preferences from path, returning defaults if path does not exist.
func LoadDesktopPrefs(path string) (DesktopPrefs, error) {
	s, err := LoadSettings(nil, path)
	if err != nil {
		return DefaultDesktopPrefs(), err
	}
	return s.Desktop, nil
}

// SaveDesktopPrefs persists `[desktop]` preferences to path atomically, preserving all other
// sections and comments in `config.toml` and writing owner-only `0o600` permissions.
func SaveDesktopPrefs(path string, prefs DesktopPrefs) error {
	clean, err := ValidateDesktopPrefs(prefs)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSettingsInvalid, err)
	}
	target, err := resolveLink(path)
	if err != nil {
		return err
	}

	raw, err := os.ReadFile(target) // #nosec G304 -- user settings file
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return fmt.Errorf("config: create %s: %w", filepath.Dir(target), err)
		}
		return writeAtomically(target, renderDesktopSection(clean, "\n"), desktopFileMode)
	case err != nil:
		return fmt.Errorf("config: read %s: %w", target, err)
	}

	rest, _ := splitACP(string(raw))
	if _, err := parseTOMLSubset(rest); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrSettingsInvalid, target, err)
	}

	updated := upsertDesktopSection(string(raw), clean)
	mode := desktopFileMode
	if info, serr := os.Stat(target); serr == nil {
		mode = info.Mode().Perm() & desktopFileMode
		if mode == 0 {
			mode = desktopFileMode
		}
	}
	return writeAtomically(target, updated, mode)
}

func renderDesktopSection(p DesktopPrefs, eol string) string {
	var b strings.Builder
	b.WriteString("[" + desktopSection + "]" + eol)
	fmt.Fprintf(&b, "%s = %q%s", desktopThemeKey, p.Theme, eol)
	if p.Accent != "" {
		fmt.Fprintf(&b, "%s = %q%s", desktopAccentKey, p.Accent, eol)
	}
	fmt.Fprintf(&b, "%s = %q%s", desktopLanguageKey, p.Language, eol)
	fmt.Fprintf(&b, "%s = %s%s", desktopSidebarKey, strconv.FormatBool(p.SidebarCollapsed), eol)
	return b.String()
}

// upsertDesktopSection replaces an existing `[desktop]` section in text or appends one cleanly,
// keeping all other lines byte-for-byte intact.
func upsertDesktopSection(text string, p DesktopPrefs) string {
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	cr := strings.TrimSuffix(eol, "\n")

	lines := strings.Split(text, "\n")
	start, end := -1, -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			sec := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			if start >= 0 {
				end = i
				break
			}
			if sec == desktopSection {
				start = i
			}
		}
	}
	if start >= 0 && end < 0 {
		end = len(lines)
	}

	sectionLines := []string{
		"[" + desktopSection + "]" + cr,
		fmt.Sprintf("%s = %q%s", desktopThemeKey, p.Theme, cr),
	}
	if p.Accent != "" {
		sectionLines = append(sectionLines, fmt.Sprintf("%s = %q%s", desktopAccentKey, p.Accent, cr))
	}
	sectionLines = append(sectionLines,
		fmt.Sprintf("%s = %q%s", desktopLanguageKey, p.Language, cr),
		fmt.Sprintf("%s = %s%s", desktopSidebarKey, strconv.FormatBool(p.SidebarCollapsed), cr),
	)

	if start >= 0 {
		// Preserve trailing blank line separating the next section, if any.
		if end < len(lines) {
			sectionLines = append(sectionLines, cr)
		} else {
			// Ensure trailing newline at EOF.
			sectionLines = append(sectionLines, "")
		}
		out := make([]string, 0, len(lines)-(end-start)+len(sectionLines))
		out = append(out, lines[:start]...)
		out = append(out, sectionLines...)
		out = append(out, lines[end:]...)
		return strings.Join(out, "\n")
	}

	if text != "" && !strings.HasSuffix(text, "\n") {
		text += eol
	}
	if strings.TrimSpace(text) != "" {
		text += eol
	}
	return text + renderDesktopSection(p, eol)
}
