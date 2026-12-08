package fyneapp

import (
	"fmt"
	"net/url"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

const aboutLogoSize float32 = 64

// AboutDialogOpen reports whether the About modal dialog is currently visible (REQ-DSK-010).
func (s *Shell) AboutDialogOpen() bool { return s.aboutOpen }

// AboutDialogContent returns the canvas object currently displayed in the About dialog, if any.
func (s *Shell) AboutDialogContent() fyne.CanvasObject { return s.aboutContent }

// CloseAboutDialog dismisses the About dialog if it is open.
func (s *Shell) CloseAboutDialog() {
	if s.aboutDialog != nil {
		d := s.aboutDialog
		s.aboutDialog = nil
		s.aboutContent = nil
		s.aboutOpen = false
		d.Hide()
	}
}

// CopyAboutDiagnostics copies the canonical version/runtime diagnostic block to the clipboard.
func (s *Shell) CopyAboutDiagnostics() {
	if s.app == nil {
		return
	}
	info := desktop.CurrentAboutInfo(s.aboutVersion)
	s.app.Clipboard().SetContent(info.DiagnosticsText())
}

// ShowAboutDialog opens the localized About Umbral dialog when the user clicks the top-bar logo
// (REQ-DSK-010).
func (s *Shell) ShowAboutDialog() {
	if s.window == nil {
		return
	}
	if s.aboutOpen {
		s.CloseAboutDialog()
	}

	tr := s.i18n
	if tr == nil {
		tr = NewTranslator(langEN)
	}
	info := desktop.CurrentAboutInfo(s.aboutVersion)

	iconImg := canvas.NewImageFromResource(AppIcon())
	iconImg.FillMode = canvas.ImageFillContain
	iconImg.SetMinSize(fyne.NewSize(aboutLogoSize, aboutLogoSize))

	titleLbl := widget.NewLabelWithStyle(info.Name, fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	taglineLbl := widget.NewLabelWithStyle(tr.T("about.tagline"), fyne.TextAlignCenter, fyne.TextStyle{Italic: true})
	header := container.NewVBox(
		container.NewCenter(iconImg),
		titleLbl,
		taglineLbl,
		widget.NewSeparator(),
	)

	versionVal := info.Version
	if info.Commit != "" && versionVal != "" && !containsSubstring(versionVal, info.Commit) {
		versionVal = fmt.Sprintf("%s (%s)", versionVal, info.Commit)
	}

	licenseObj := linkOrLabel(info.License+" — "+info.LicenseName, info.LicenseURL)
	contactObj := linkOrLabel(info.ContactEmail, "mailto:"+info.ContactEmail)
	repoObj := linkOrLabel(info.RepositoryURL, info.RepositoryURL)
	issuesObj := linkOrLabel(info.IssuesURL, info.IssuesURL)

	form := container.New(layout.NewFormLayout(),
		boldLabel(tr.T("about.version")), widget.NewLabel(versionVal),
		boldLabel(tr.T("about.copyright")), widget.NewLabel(info.Copyright),
		boldLabel(tr.T("about.license")), licenseObj,
		boldLabel(tr.T("about.developer")), widget.NewLabel(info.Developer),
		boldLabel(tr.T("about.contact")), contactObj,
		boldLabel(tr.T("about.repository")), repoObj,
		boldLabel(tr.T("about.issues")), issuesObj,
		boldLabel(tr.T("about.runtime")), widget.NewLabel(fmt.Sprintf("%s (%s/%s)", info.GoVersion, info.OS, info.Arch)),
	)

	copiedNote := widget.NewLabel("")
	copyBtn := widget.NewButton(tr.T("about.copy"), func() {
		s.CopyAboutDiagnostics()
		copiedNote.SetText(tr.T("about.copied"))
	})

	content := container.NewVBox(
		header,
		form,
		widget.NewSeparator(),
		container.NewHBox(copyBtn, copiedNote),
	)

	d := dialog.NewCustom(tr.T("about.title"), tr.T("about.close"), content, s.window)
	d.SetOnClosed(func() {
		s.aboutOpen = false
		s.aboutDialog = nil
		s.aboutContent = nil
	})
	s.aboutDialog = d
	s.aboutContent = content
	s.aboutOpen = true
	d.Show()
}

func boldLabel(text string) *widget.Label {
	return widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
}

func linkOrLabel(text, rawURL string) fyne.CanvasObject {
	if u, err := url.Parse(rawURL); err == nil && u.Scheme != "" {
		return widget.NewHyperlink(text, u)
	}
	return widget.NewLabel(text)
}

func containsSubstring(s, sub string) bool {
	if sub == "" {
		return true
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
