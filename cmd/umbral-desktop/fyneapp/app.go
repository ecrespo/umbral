package fyneapp

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// AppID is the desktop application's reverse-DNS identifier matching the `.desktop` file,
// Wayland `app_id`, and X11 `WM_CLASS` (REQ-PKG-004).
const AppID = "io.github.ecrespo.Umbral"

const (
	defaultWindowWidth  float32 = 1280
	defaultWindowHeight float32 = 800
)

// DefaultWindowSize returns the initial size of the main Umbral window.
func DefaultWindowSize() fyne.Size {
	return fyne.NewSize(defaultWindowWidth, defaultWindowHeight)
}

// ConfigureApp installs Umbral's dark theme and verified branding kit icon on a Fyne app.
func ConfigureApp(a fyne.App) *UmbralTheme {
	th := NewUmbralTheme()
	a.Settings().SetTheme(th)
	a.SetIcon(AppIcon())
	return th
}

// Shell holds the top-level chrome widgets of the Umbral desktop window.
type Shell struct {
	brand   *widget.Label
	status  *widget.Label
	version *widget.Label
	root    fyne.CanvasObject
}

// VersionText returns the version text displayed in the top bar.
func (s *Shell) VersionText() string { return s.version.Text }

// StatusText returns the status message displayed in the top bar.
func (s *Shell) StatusText() string { return s.status.Text }

// SetStatus updates the top bar status message. Must be called on Fyne's UI thread.
func (s *Shell) SetStatus(msg string) {
	s.status.SetText(msg)
}

// NewShellWindow constructs the main Umbral window and its chrome without starting the event loop.
func NewShellWindow(a fyne.App, version string) (fyne.Window, *Shell) {
	w := a.NewWindow("Umbral")
	w.SetIcon(AppIcon())
	w.Resize(DefaultWindowSize())

	brand := widget.NewLabelWithStyle("Umbral", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	status := widget.NewLabel("connecting…")
	ver := widget.NewLabel(version)

	topBar := container.NewHBox(brand, widget.NewSeparator(), status, layout.NewSpacer(), ver)
	body := container.NewCenter(widget.NewLabel("Umbral Fyne shell (T-FYN-01)"))
	root := container.NewBorder(container.NewVBox(topBar, widget.NewSeparator()), nil, nil, nil, body)

	w.SetContent(root)
	return w, &Shell{
		brand:   brand,
		status:  status,
		version: ver,
		root:    root,
	}
}
