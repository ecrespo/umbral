package fyneapp

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"

	"github.com/ecrespo/umbral/internal/desktop"
)

const (
	themeUmbralDark    = "Umbral Dark"
	themeUmbralLight   = "Umbral Light"
	themeHighContrast  = "High Contrast"
	themeNord          = "Nord"
	themeSolarizedDark = "Solarized Dark"
	themeDracula       = "Dracula"
)

// Default Umbral brand colors used by custom canvas widgets (terminal cells, chat bubbles).
var (
	colorDarkBg    = color.NRGBA{R: 0x10, G: 0x0d, B: 0x2e, A: 0xff}
	colorDarkText  = color.NRGBA{R: 0xe8, G: 0xe6, B: 0xff, A: 0xff}
	colorAccent    = color.NRGBA{R: 0xff, G: 0xb4, B: 0x43, A: 0xff}
	colorSelection = color.NRGBA{R: 0xff, G: 0xb4, B: 0x43, A: 0x40}
)

type themePalette struct {
	name      string
	variant   fyne.ThemeVariant
	bg        color.NRGBA
	panel     color.NRGBA
	line      color.NRGBA
	hover     color.NRGBA
	text      color.NRGBA
	muted     color.NRGBA
	accent    color.NRGBA
	danger    color.NRGBA
	ok        color.NRGBA
	onPrimary color.NRGBA
}

var themePalettes = map[string]themePalette{
	themeUmbralDark: {
		name:      themeUmbralDark,
		variant:   theme.VariantDark,
		bg:        color.NRGBA{R: 0x10, G: 0x0d, B: 0x2e, A: 0xff},
		panel:     color.NRGBA{R: 0x16, G: 0x12, B: 0x3d, A: 0xff},
		line:      color.NRGBA{R: 0x2b, G: 0x26, B: 0x70, A: 0xff},
		hover:     color.NRGBA{R: 0x38, G: 0x31, B: 0x8a, A: 0xff},
		text:      color.NRGBA{R: 0xe8, G: 0xe6, B: 0xff, A: 0xff},
		muted:     color.NRGBA{R: 0x9a, G: 0x95, B: 0xd8, A: 0xff},
		accent:    color.NRGBA{R: 0xff, G: 0xb4, B: 0x43, A: 0xff},
		danger:    color.NRGBA{R: 0xee, G: 0x5a, B: 0x5a, A: 0xff},
		ok:        color.NRGBA{R: 0x5a, G: 0xd1, B: 0x9a, A: 0xff},
		onPrimary: color.NRGBA{R: 0x10, G: 0x0d, B: 0x2e, A: 0xff},
	},
	themeUmbralLight: {
		name:      themeUmbralLight,
		variant:   theme.VariantLight,
		bg:        color.NRGBA{R: 0xf7, G: 0xf6, B: 0xff, A: 0xff},
		panel:     color.NRGBA{R: 0xed, G: 0xeb, B: 0xfc, A: 0xff},
		line:      color.NRGBA{R: 0xc9, G: 0xc4, B: 0xeb, A: 0xff},
		hover:     color.NRGBA{R: 0xdd, G: 0xd8, B: 0xf7, A: 0xff},
		text:      color.NRGBA{R: 0x16, G: 0x12, B: 0x3d, A: 0xff},
		muted:     color.NRGBA{R: 0x5a, G: 0x54, B: 0x8c, A: 0xff},
		accent:    color.NRGBA{R: 0xc4, G: 0x76, B: 0x00, A: 0xff},
		danger:    color.NRGBA{R: 0xd6, G: 0x36, B: 0x36, A: 0xff},
		ok:        color.NRGBA{R: 0x1f, G: 0x8a, B: 0x5b, A: 0xff},
		onPrimary: color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff},
	},
	themeHighContrast: {
		name:      themeHighContrast,
		variant:   theme.VariantDark,
		bg:        color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xff},
		panel:     color.NRGBA{R: 0x0d, G: 0x0d, B: 0x0d, A: 0xff},
		line:      color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff},
		hover:     color.NRGBA{R: 0x26, G: 0x26, B: 0x26, A: 0xff},
		text:      color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff},
		muted:     color.NRGBA{R: 0xd4, G: 0xd4, B: 0xd4, A: 0xff},
		accent:    color.NRGBA{R: 0xff, G: 0xd7, B: 0x00, A: 0xff},
		danger:    color.NRGBA{R: 0xff, G: 0x55, B: 0x55, A: 0xff},
		ok:        color.NRGBA{R: 0x44, G: 0xff, B: 0x88, A: 0xff},
		onPrimary: color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xff},
	},
	themeNord: {
		name:      themeNord,
		variant:   theme.VariantDark,
		bg:        color.NRGBA{R: 0x2e, G: 0x34, B: 0x40, A: 0xff},
		panel:     color.NRGBA{R: 0x3b, G: 0x42, B: 0x52, A: 0xff},
		line:      color.NRGBA{R: 0x4c, G: 0x56, B: 0x6a, A: 0xff},
		hover:     color.NRGBA{R: 0x43, G: 0x4c, B: 0x5e, A: 0xff},
		text:      color.NRGBA{R: 0xec, G: 0xef, B: 0xf4, A: 0xff},
		muted:     color.NRGBA{R: 0xd8, G: 0xde, B: 0xe9, A: 0xff},
		accent:    color.NRGBA{R: 0x88, G: 0xc0, B: 0xd0, A: 0xff},
		danger:    color.NRGBA{R: 0xbf, G: 0x61, B: 0x6a, A: 0xff},
		ok:        color.NRGBA{R: 0xa3, G: 0xbe, B: 0x8c, A: 0xff},
		onPrimary: color.NRGBA{R: 0x2e, G: 0x34, B: 0x40, A: 0xff},
	},
	themeSolarizedDark: {
		name:      themeSolarizedDark,
		variant:   theme.VariantDark,
		bg:        color.NRGBA{R: 0x00, G: 0x2b, B: 0x36, A: 0xff},
		panel:     color.NRGBA{R: 0x07, G: 0x36, B: 0x42, A: 0xff},
		line:      color.NRGBA{R: 0x58, G: 0x6e, B: 0x75, A: 0xff},
		hover:     color.NRGBA{R: 0x0f, G: 0x46, B: 0x54, A: 0xff},
		text:      color.NRGBA{R: 0x93, G: 0xa1, B: 0xa1, A: 0xff},
		muted:     color.NRGBA{R: 0x65, G: 0x7b, B: 0x83, A: 0xff},
		accent:    color.NRGBA{R: 0x26, G: 0x8b, B: 0xd2, A: 0xff},
		danger:    color.NRGBA{R: 0xdc, G: 0x32, B: 0x2f, A: 0xff},
		ok:        color.NRGBA{R: 0x85, G: 0x99, B: 0x00, A: 0xff},
		onPrimary: color.NRGBA{R: 0xfd, G: 0xf6, B: 0xe3, A: 0xff},
	},
	themeDracula: {
		name:      themeDracula,
		variant:   theme.VariantDark,
		bg:        color.NRGBA{R: 0x28, G: 0x2a, B: 0x36, A: 0xff},
		panel:     color.NRGBA{R: 0x34, G: 0x37, B: 0x46, A: 0xff},
		line:      color.NRGBA{R: 0x44, G: 0x47, B: 0x5a, A: 0xff},
		hover:     color.NRGBA{R: 0x4f, G: 0x52, B: 0x68, A: 0xff},
		text:      color.NRGBA{R: 0xf8, G: 0xf8, B: 0xf2, A: 0xff},
		muted:     color.NRGBA{R: 0x62, G: 0x72, B: 0xa4, A: 0xff},
		accent:    color.NRGBA{R: 0xbd, G: 0x93, B: 0xf9, A: 0xff},
		danger:    color.NRGBA{R: 0xff, G: 0x55, B: 0x55, A: 0xff},
		ok:        color.NRGBA{R: 0x50, G: 0xfa, B: 0x7b, A: 0xff},
		onPrimary: color.NRGBA{R: 0x28, G: 0x2a, B: 0x36, A: 0xff},
	},
}

// ThemePresetNames returns the supported built-in desktop theme presets (REQ-DSK-006).
func ThemePresetNames() []string {
	return desktop.ThemePresets()
}

// ParseHexColor parses a 6-digit hex color string (`#RRGGBB` or `RRGGBB`) into color.NRGBA.
func ParseHexColor(raw string) (color.NRGBA, error) {
	norm, err := desktop.NormalizeHexAccent(raw)
	if err != nil {
		return color.NRGBA{}, err
	}
	if norm == "" {
		return color.NRGBA{}, fmt.Errorf("empty hex color")
	}
	r, err := strconv.ParseUint(norm[1:3], 16, 8)
	if err != nil {
		return color.NRGBA{}, err
	}
	g, err := strconv.ParseUint(norm[3:5], 16, 8)
	if err != nil {
		return color.NRGBA{}, err
	}
	b, err := strconv.ParseUint(norm[5:7], 16, 8)
	if err != nil {
		return color.NRGBA{}, err
	}
	return color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 0xff}, nil
}

// UmbralTheme implements fyne.Theme with 6 curated presets and an optional custom accent color
// override (REQ-DSK-006).
type UmbralTheme struct {
	mu           sync.RWMutex
	preset       themePalette
	customAccent *color.NRGBA
	accentHex    string
	base         fyne.Theme
}

// NewUmbralTheme returns Umbral's theme initialized to Umbral Dark.
func NewUmbralTheme() *UmbralTheme {
	return &UmbralTheme{
		preset: themePalettes[themeUmbralDark],
		base:   theme.DefaultTheme(),
	}
}

// Variant returns the currently active theme variant (Dark or Light).
func (t *UmbralTheme) Variant() fyne.ThemeVariant {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.preset.variant
}

// SetVariant switches between Umbral Dark and Umbral Light variants.
func (t *UmbralTheme) SetVariant(v fyne.ThemeVariant) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if v == theme.VariantLight {
		t.preset = themePalettes[themeUmbralLight]
	} else {
		t.preset = themePalettes[themeUmbralDark]
	}
}

// PresetName returns the active preset name.
func (t *UmbralTheme) PresetName() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.preset.name
}

// SetPreset switches the active theme preset by name.
func (t *UmbralTheme) SetPreset(name string) error {
	pal, ok := themePalettes[name]
	if !ok {
		return fmt.Errorf("unknown theme preset %q", name)
	}
	t.mu.Lock()
	t.preset = pal
	t.mu.Unlock()
	return nil
}

// AccentHex returns the active custom accent hex string (`#rrggbb`), or `""` if using the preset default.
func (t *UmbralTheme) AccentHex() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.accentHex
}

// SetAccentHex applies a custom accent override (`#RRGGBB`), or clears it when hex is empty.
func (t *UmbralTheme) SetAccentHex(hex string) error {
	trimmed := strings.TrimSpace(hex)
	if trimmed == "" {
		t.mu.Lock()
		t.customAccent = nil
		t.accentHex = ""
		t.mu.Unlock()
		return nil
	}
	norm, err := desktop.NormalizeHexAccent(trimmed)
	if err != nil {
		return err
	}
	c, err := ParseHexColor(norm)
	if err != nil {
		return err
	}
	t.mu.Lock()
	t.customAccent = &c
	t.accentHex = norm
	t.mu.Unlock()
	return nil
}

// ApplyPrefs updates both preset and custom accent from a persisted desktop.Prefs value.
func (t *UmbralTheme) ApplyPrefs(p desktop.Prefs) error {
	if p.Theme != "" {
		if err := t.SetPreset(p.Theme); err != nil {
			return err
		}
	}
	return t.SetAccentHex(p.Accent)
}

// Color returns the active preset's color (with custom accent override applied when set).
func (t *UmbralTheme) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	t.mu.RLock()
	pal := t.preset
	custom := t.customAccent
	t.mu.RUnlock()

	accent := pal.accent
	onPrimary := pal.onPrimary
	if custom != nil {
		accent = *custom
		// Pick legible dark or light text on the custom primary accent using BT.601 luma.
		luma := (299*int(accent.R) + 587*int(accent.G) + 114*int(accent.B)) / 1000
		if luma >= 145 {
			onPrimary = color.NRGBA{R: 0x10, G: 0x0d, B: 0x2e, A: 0xff}
		} else {
			onPrimary = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
		}
	}

	switch name {
	case theme.ColorNameBackground, theme.ColorNameOverlayBackground:
		return pal.bg
	case theme.ColorNameInputBackground, theme.ColorNameMenuBackground, theme.ColorNameHeaderBackground:
		return pal.panel
	case theme.ColorNameButton, theme.ColorNameSeparator, theme.ColorNameInputBorder, theme.ColorNameScrollBarBackground:
		return pal.line
	case theme.ColorNameHover, theme.ColorNamePressed:
		return pal.hover
	case theme.ColorNameForeground:
		return pal.text
	case theme.ColorNameForegroundOnPrimary:
		return onPrimary
	case theme.ColorNamePlaceHolder, theme.ColorNameDisabled, theme.ColorNameScrollBar:
		return pal.muted
	case theme.ColorNamePrimary, theme.ColorNameFocus, theme.ColorNameHyperlink, theme.ColorNameWarning:
		return accent
	case theme.ColorNameSelection:
		return color.NRGBA{R: accent.R, G: accent.G, B: accent.B, A: 0x40}
	case theme.ColorNameError:
		return pal.danger
	case theme.ColorNameSuccess:
		return pal.ok
	default:
		return t.base.Color(name, pal.variant)
	}
}

// Font delegates typography to Fyne's default font set.
func (t *UmbralTheme) Font(style fyne.TextStyle) fyne.Resource {
	return t.base.Font(style)
}

// Icon delegates standard UI icons to Fyne's default icon set.
func (t *UmbralTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return t.base.Icon(name)
}

// Size returns compact desktop dimensions aligned with a developer terminal UI.
func (t *UmbralTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNameText:
		return 13
	case theme.SizeNamePadding:
		return 4
	case theme.SizeNameInnerPadding:
		return 6
	default:
		return t.base.Size(name)
	}
}
