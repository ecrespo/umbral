package fyneapp

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

const (
	statusLogoSize       float32 = 22
	sidebarCollapseGlyph         = "«"
	sidebarExpandGlyph           = "»"
)

// StatusBar renders the top chrome bar (sidebar toggle, brand logo, live status/notice/reconnect
// line, and version).
type StatusBar struct {
	sidebarBtn *widget.Button
	logo       *canvas.Image
	brand      *widget.Label
	status     *widget.Label
	version    *widget.Label
	root       fyne.CanvasObject
}

// NewStatusBar builds the top bar displaying the Umbral logo, version, and connection status.
func NewStatusBar(version string) *StatusBar {
	sidebarBtn := widget.NewButton(sidebarCollapseGlyph, nil)
	sidebarBtn.Importance = widget.LowImportance
	sidebarBtn.Hide()

	logo := canvas.NewImageFromResource(AppIcon())
	logo.FillMode = canvas.ImageFillContain
	logo.SetMinSize(fyne.NewSize(statusLogoSize, statusLogoSize))

	brand := widget.NewLabelWithStyle("Umbral", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	status := widget.NewLabel("connecting…")
	ver := widget.NewLabel(version)
	row := container.NewHBox(sidebarBtn, logo, brand, widget.NewSeparator(), status, layout.NewSpacer(), ver)
	root := container.NewVBox(row, widget.NewSeparator())
	return &StatusBar{
		sidebarBtn: sidebarBtn,
		logo:       logo,
		brand:      brand,
		status:     status,
		version:    ver,
		root:       root,
	}
}

// SidebarButton returns the left-rail collapse/expand button in the top bar (REQ-DSK-008).
func (s *StatusBar) SidebarButton() *widget.Button { return s.sidebarBtn }

// BindSidebarToggle wires the collapse/expand button callback and makes the button visible.
func (s *StatusBar) BindSidebarToggle(onToggle func()) {
	s.sidebarBtn.OnTapped = onToggle
	s.sidebarBtn.Show()
}

// SetSidebarCollapsed updates the toggle button glyph (`«` when expanded, `»` when collapsed).
func (s *StatusBar) SetSidebarCollapsed(collapsed bool) {
	if collapsed {
		s.sidebarBtn.SetText(sidebarExpandGlyph)
	} else {
		s.sidebarBtn.SetText(sidebarCollapseGlyph)
	}
}

// Logo returns the embedded Umbral brand image shown in the top-left header.
func (s *StatusBar) Logo() *canvas.Image { return s.logo }

// Object returns the top-level canvas object for layout placement.
func (s *StatusBar) Object() fyne.CanvasObject { return s.root }

// VersionText returns the version label text.
func (s *StatusBar) VersionText() string { return s.version.Text }

// StatusText returns the current status text.
func (s *StatusBar) StatusText() string { return s.status.Text }

// SetStatus sets sanitized status text.
func (s *StatusBar) SetStatus(msg string) {
	s.status.SetText(SanitizeLine(msg, 240))
}

// ShowError displays an error message in the status bar.
func (s *StatusBar) ShowError(err error) {
	if err == nil {
		return
	}
	s.SetStatus("error: " + err.Error())
}

// ShowNotice displays a foreground notification.posted event (REQ-NTF-001).
func (s *StatusBar) ShowNotice(title, body string) {
	parts := make([]string, 0, 2)
	if t := SanitizeLine(title, 120); t != "" {
		parts = append(parts, t)
	}
	if b := SanitizeLine(body, 200); b != "" {
		parts = append(parts, b)
	}
	if len(parts) == 0 {
		return
	}
	s.status.SetText(strings.Join(parts, ": "))
}

// ShowReconnecting displays the live-handoff reconnect state (REQ-HND-001).
func (s *StatusBar) ShowReconnecting() {
	s.status.SetText("reconnecting…")
}

// ShowReconnected displays completion of live-handoff reconnection (REQ-HND-001).
func (s *StatusBar) ShowReconnected(lost []string) {
	if len(lost) == 0 {
		s.status.SetText("connected")
		return
	}
	s.status.SetText(fmt.Sprintf("reconnected (%d session(s) lost)", len(lost)))
}

// ShowDisconnected displays daemon disconnection.
func (s *StatusBar) ShowDisconnected() {
	s.status.SetText("disconnected from umbrald")
}
