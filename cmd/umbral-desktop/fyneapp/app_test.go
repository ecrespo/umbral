package fyneapp_test

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

type recordingApp struct {
	fyne.App
	icon fyne.Resource
}

func (r *recordingApp) SetIcon(res fyne.Resource) {
	r.icon = res
	r.App.SetIcon(res)
}

func TestFyneAppShellIdentityAndMetadata_REQ_PKG_004(t *testing.T) {
	if fyneapp.AppID != "io.github.ecrespo.Umbral" {
		t.Fatalf("AppID = %q, want %q", fyneapp.AppID, "io.github.ecrespo.Umbral")
	}

	base := test.NewApp()
	defer base.Quit()
	rec := &recordingApp{App: base}

	th := fyneapp.ConfigureApp(rec)
	if th == nil || th.Variant() != theme.VariantDark {
		t.Fatalf("ConfigureApp should install dark Umbral theme, got %v", th)
	}
	if rec.icon == nil || rec.icon.Name() != "io.github.ecrespo.Umbral.png" {
		t.Fatalf("ConfigureApp should call SetIcon with kit icon, got %v", rec.icon)
	}

	w, shell := fyneapp.NewShellWindow(base, "0.1.0-test")
	if w.Title() != "Umbral" {
		t.Fatalf("window title = %q, want %q", w.Title(), "Umbral")
	}
	if shell == nil {
		t.Fatal("NewShellWindow returned nil shell")
	}
	if got := shell.VersionText(); got != "0.1.0-test" {
		t.Fatalf("VersionText() = %q, want %q", got, "0.1.0-test")
	}

	shell.SetStatus("connected")
	if got := shell.StatusText(); got != "connected" {
		t.Fatalf("StatusText() = %q, want %q", got, "connected")
	}

	// Default window size matches the desktop layout contract (1280x800).
	sz := fyneapp.DefaultWindowSize()
	if sz != fyne.NewSize(1280, 800) {
		t.Fatalf("DefaultWindowSize() = %v, want 1280x800", sz)
	}
}
