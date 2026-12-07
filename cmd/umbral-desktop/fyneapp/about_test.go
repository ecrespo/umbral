package fyneapp_test

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

func collectCanvasText(obj fyne.CanvasObject, out *[]string) {
	if obj == nil {
		return
	}
	switch v := obj.(type) {
	case *widget.Label:
		*out = append(*out, v.Text)
	case *widget.Hyperlink:
		*out = append(*out, v.Text)
		if v.URL != nil {
			*out = append(*out, v.URL.String())
		}
	case *widget.Button:
		*out = append(*out, v.Text)
	case *widget.RichText:
		*out = append(*out, v.String())
	case *fyne.Container:
		for _, child := range v.Objects {
			collectCanvasText(child, out)
		}
	}
}

// TestDesktopAboutDialogOnLogoClick_REQ_DSK_010 verifies that clicking the Umbral logo in
// StatusBar opens the localized About dialog containing canonical version, copyright,
// Apache-2.0 license, developer, and contact information, and supports diagnostics copy.
func TestDesktopAboutDialogOnLogoClick_REQ_DSK_010(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	if shell.StatusBar().Logo() == nil {
		t.Fatal("StatusBar().Logo() returned nil")
	}
	trigger := shell.StatusBar().BrandTrigger()
	if trigger == nil {
		t.Fatal("StatusBar().BrandTrigger() returned nil")
	}

	// Click the brand logo to open the About dialog.
	test.Tap(trigger)
	if !shell.AboutDialogOpen() {
		t.Fatal("clicking the brand logo did not open the About dialog")
	}

	content := shell.AboutDialogContent()
	var texts []string
	collectCanvasText(content, &texts)
	joined := strings.Join(texts, "\n")
	for _, want := range []string{
		"Umbral",
		"0.1.0-test",
		"Copyright © 2026 Ernesto Crespo",
		"Apache-2.0",
		"Ernesto Crespo",
		"ecrespo@gmail.com",
		"https://github.com/ecrespo/umbral",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("About dialog (en) missing %q:\n%s", want, joined)
		}
	}

	// Verify copy diagnostics populates the app clipboard.
	shell.CopyAboutDiagnostics()
	clip := a.Clipboard().Content()
	if !strings.Contains(clip, "Umbral 0.1.0-test") || !strings.Contains(clip, "Apache-2.0") {
		t.Fatalf("clipboard diagnostics missing expected details: %q", clip)
	}

	shell.CloseAboutDialog()
	if shell.AboutDialogOpen() {
		t.Fatal("CloseAboutDialog did not close the About dialog")
	}

	// Switch to Spanish and re-open via logo tap.
	if err := shell.Translator().SetLanguage("es"); err != nil {
		t.Fatalf("SetLanguage(es): %v", err)
	}
	test.Tap(trigger)
	if !shell.AboutDialogOpen() {
		t.Fatal("logo tap after language change did not open About dialog")
	}
	texts = nil
	collectCanvasText(shell.AboutDialogContent(), &texts)
	joinedES := strings.Join(texts, "\n")
	for _, want := range []string{"Licencia", "Desarrollador", "Contacto", "Copiar diagnóstico"} {
		if !strings.Contains(joinedES, want) {
			t.Errorf("About dialog (es) missing %q:\n%s", want, joinedES)
		}
	}
	if w.Canvas().Overlays().Top() == nil {
		t.Fatal("expected About dialog overlay mounted on window canvas")
	}
	shell.CloseAboutDialog()
}
