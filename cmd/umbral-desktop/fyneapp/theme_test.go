package fyneapp_test

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2/theme"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

func TestUmbralThemeDefaultsToDarkPalette_REQ_DSK_001(t *testing.T) {
	t.Parallel()

	th := fyneapp.NewUmbralTheme()
	if th.Variant() != theme.VariantDark {
		t.Fatalf("default Variant() = %v, want VariantDark", th.Variant())
	}

	cases := []struct {
		name string
		c    color.Color
		want color.NRGBA
	}{
		{"background", th.Color(theme.ColorNameBackground, theme.VariantDark), color.NRGBA{R: 0x10, G: 0x0d, B: 0x2e, A: 0xff}},
		{"input/panel", th.Color(theme.ColorNameInputBackground, theme.VariantDark), color.NRGBA{R: 0x16, G: 0x12, B: 0x3d, A: 0xff}},
		{"primary accent", th.Color(theme.ColorNamePrimary, theme.VariantDark), color.NRGBA{R: 0xff, G: 0xb4, B: 0x43, A: 0xff}},
		{"foreground", th.Color(theme.ColorNameForeground, theme.VariantDark), color.NRGBA{R: 0xe8, G: 0xe6, B: 0xff, A: 0xff}},
		{"error", th.Color(theme.ColorNameError, theme.VariantDark), color.NRGBA{R: 0xee, G: 0x5a, B: 0x5a, A: 0xff}},
		{"success", th.Color(theme.ColorNameSuccess, theme.VariantDark), color.NRGBA{R: 0x5a, G: 0xd1, B: 0x9a, A: 0xff}},
	}
	for _, tc := range cases {
		got := color.NRGBAModel.Convert(tc.c).(color.NRGBA)
		if got != tc.want {
			t.Errorf("%s color = %#v, want %#v", tc.name, got, tc.want)
		}
	}

	// Dark theme enforces dark palette even if the OS asks for VariantLight, unless explicitly toggled.
	darkBg := color.NRGBAModel.Convert(th.Color(theme.ColorNameBackground, theme.VariantLight)).(color.NRGBA)
	if darkBg != (color.NRGBA{R: 0x10, G: 0x0d, B: 0x2e, A: 0xff}) {
		t.Fatalf("dark-default theme leaked light background %#v", darkBg)
	}

	// Toggling to light switches cleanly to a light background with dark foreground.
	th.SetVariant(theme.VariantLight)
	if th.Variant() != theme.VariantLight {
		t.Fatalf("after SetVariant(VariantLight), Variant() = %v", th.Variant())
	}
	lightBg := color.NRGBAModel.Convert(th.Color(theme.ColorNameBackground, theme.VariantDark)).(color.NRGBA)
	if lightBg.R < 0xe0 || lightBg.G < 0xe0 || lightBg.B < 0xe0 {
		t.Fatalf("light variant background should be bright, got %#v", lightBg)
	}
}
