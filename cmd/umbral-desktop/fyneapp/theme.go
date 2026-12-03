package fyneapp

import (
	"image/color"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// Umbral brand dark palette (matching cmd/umbral-desktop's original palette and umbral-tui).
var (
	colorDarkBg      = color.NRGBA{R: 0x10, G: 0x0d, B: 0x2e, A: 0xff}
	colorDarkPanel   = color.NRGBA{R: 0x16, G: 0x12, B: 0x3d, A: 0xff}
	colorDarkLine    = color.NRGBA{R: 0x2b, G: 0x26, B: 0x70, A: 0xff}
	colorDarkHover   = color.NRGBA{R: 0x38, G: 0x31, B: 0x8a, A: 0xff}
	colorDarkText    = color.NRGBA{R: 0xe8, G: 0xe6, B: 0xff, A: 0xff}
	colorDarkMuted   = color.NRGBA{R: 0x9a, G: 0x95, B: 0xd8, A: 0xff}
	colorAccent      = color.NRGBA{R: 0xff, G: 0xb4, B: 0x43, A: 0xff}
	colorDanger      = color.NRGBA{R: 0xee, G: 0x5a, B: 0x5a, A: 0xff}
	colorOK          = color.NRGBA{R: 0x5a, G: 0xd1, B: 0x9a, A: 0xff}
	colorSelection   = color.NRGBA{R: 0xff, G: 0xb4, B: 0x43, A: 0x40}
	colorLightBg     = color.NRGBA{R: 0xf7, G: 0xf6, B: 0xff, A: 0xff}
	colorLightPanel  = color.NRGBA{R: 0xed, G: 0xeb, B: 0xfc, A: 0xff}
	colorLightLine   = color.NRGBA{R: 0xc9, G: 0xc4, B: 0xeb, A: 0xff}
	colorLightText   = color.NRGBA{R: 0x16, G: 0x12, B: 0x3d, A: 0xff}
	colorLightMuted  = color.NRGBA{R: 0x5a, G: 0x54, B: 0x8c, A: 0xff}
	colorLightAccent = color.NRGBA{R: 0xc4, G: 0x76, B: 0x00, A: 0xff}
)

// UmbralTheme implements fyne.Theme with Umbral's dark palette as default and an optional
// light variant toggle.
type UmbralTheme struct {
	mu      sync.RWMutex
	variant fyne.ThemeVariant
	base    fyne.Theme
}

// NewUmbralTheme returns Umbral's theme initialized to VariantDark.
func NewUmbralTheme() *UmbralTheme {
	return &UmbralTheme{
		variant: theme.VariantDark,
		base:    theme.DefaultTheme(),
	}
}

// Variant returns the currently active theme variant.
func (t *UmbralTheme) Variant() fyne.ThemeVariant {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.variant
}

// SetVariant switches between dark and light variants.
func (t *UmbralTheme) SetVariant(v fyne.ThemeVariant) {
	t.mu.Lock()
	t.variant = v
	t.mu.Unlock()
}

// Color returns Umbral's palette color for name using the theme's active variant.
func (t *UmbralTheme) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	v := t.Variant()
	if v == theme.VariantLight {
		return t.lightColor(name)
	}
	return t.darkColor(name)
}

func (t *UmbralTheme) darkColor(name fyne.ThemeColorName) color.Color {
	switch name {
	case theme.ColorNameBackground, theme.ColorNameOverlayBackground:
		return colorDarkBg
	case theme.ColorNameInputBackground, theme.ColorNameMenuBackground, theme.ColorNameHeaderBackground:
		return colorDarkPanel
	case theme.ColorNameButton, theme.ColorNameSeparator, theme.ColorNameInputBorder, theme.ColorNameScrollBarBackground:
		return colorDarkLine
	case theme.ColorNameHover, theme.ColorNamePressed:
		return colorDarkHover
	case theme.ColorNameForeground:
		return colorDarkText
	case theme.ColorNameForegroundOnPrimary:
		return colorDarkBg
	case theme.ColorNamePlaceHolder, theme.ColorNameDisabled, theme.ColorNameScrollBar:
		return colorDarkMuted
	case theme.ColorNamePrimary, theme.ColorNameFocus, theme.ColorNameHyperlink, theme.ColorNameWarning:
		return colorAccent
	case theme.ColorNameSelection:
		return colorSelection
	case theme.ColorNameError:
		return colorDanger
	case theme.ColorNameSuccess:
		return colorOK
	default:
		return t.base.Color(name, theme.VariantDark)
	}
}

func (t *UmbralTheme) lightColor(name fyne.ThemeColorName) color.Color {
	switch name {
	case theme.ColorNameBackground, theme.ColorNameOverlayBackground:
		return colorLightBg
	case theme.ColorNameInputBackground, theme.ColorNameMenuBackground, theme.ColorNameHeaderBackground:
		return colorLightPanel
	case theme.ColorNameButton, theme.ColorNameSeparator, theme.ColorNameInputBorder:
		return colorLightLine
	case theme.ColorNameForeground:
		return colorLightText
	case theme.ColorNamePlaceHolder, theme.ColorNameDisabled:
		return colorLightMuted
	case theme.ColorNamePrimary, theme.ColorNameFocus, theme.ColorNameHyperlink:
		return colorLightAccent
	case theme.ColorNameError:
		return colorDanger
	case theme.ColorNameSuccess:
		return colorOK
	default:
		return t.base.Color(name, theme.VariantLight)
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
