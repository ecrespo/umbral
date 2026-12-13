package fyneapp

import (
	"fmt"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	fynedesktop "fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

const (
	statusLogoSize       float32 = 22
	sidebarCollapseGlyph         = "«"
	sidebarExpandGlyph           = "»"
)

// brandTrigger wraps the Umbral logo and brand label in a clickable widget so
// clicking the logo opens the About dialog (REQ-DSK-010).
type brandTrigger struct {
	widget.BaseWidget
	content  fyne.CanvasObject
	onTapped func()
}

func newBrandTrigger(logo *canvas.Image, brand *widget.Label) *brandTrigger {
	b := &brandTrigger{
		content: container.NewHBox(logo, brand),
	}
	b.ExtendBaseWidget(b)
	return b
}

func (b *brandTrigger) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(b.content)
}

func (b *brandTrigger) Tapped(*fyne.PointEvent) {
	if b.onTapped != nil {
		b.onTapped()
	}
}

func (b *brandTrigger) Cursor() fynedesktop.Cursor {
	return fynedesktop.PointerCursor
}

// runOnUI marshals widget mutations onto Fyne's main UI thread whenever an active Fyne app
// exists (REQ-DSK-004), and executes inline in pure unit tests with no initialized app.
func runOnUI(fn func()) {
	if fn == nil {
		return
	}
	if fyne.CurrentApp() != nil {
		fyne.Do(fn)
		return
	}
	fn()
}

// StatusBar renders the top chrome bar (sidebar toggle, clickable brand logo, live status/notice/reconnect
// line, and version).
type StatusBar struct {
	mu           sync.Mutex
	currentText  string
	lastNormal   string
	showingError bool

	sidebarBtn   *widget.Button
	logo         *canvas.Image
	brand        *widget.Label
	brandTrigger *brandTrigger
	status       *widget.Label
	recBtn       *widget.Button
	recListBtn   *widget.Button
	version      *widget.Label
	root         fyne.CanvasObject
}

// NewStatusBar builds the top bar displaying the clickable Umbral logo, version, and connection status.
func NewStatusBar(version string) *StatusBar {
	sidebarBtn := widget.NewButton(sidebarCollapseGlyph, nil)
	sidebarBtn.Importance = widget.LowImportance
	sidebarBtn.Hide()

	logo := canvas.NewImageFromResource(AppIcon())
	logo.FillMode = canvas.ImageFillContain
	logo.SetMinSize(fyne.NewSize(statusLogoSize, statusLogoSize))

	brand := widget.NewLabelWithStyle("Umbral", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	trigger := newBrandTrigger(logo, brand)
	status := widget.NewLabel("connecting…")

	recBtn := widget.NewButton("● REC", nil)
	recBtn.Importance = widget.LowImportance
	recBtn.Hide()
	recListBtn := widget.NewButton("Recordings", nil)
	recListBtn.Importance = widget.LowImportance
	recListBtn.Hide()

	ver := widget.NewLabel(version)
	row := container.NewHBox(sidebarBtn, trigger, widget.NewSeparator(), status, layout.NewSpacer(), recBtn, recListBtn, ver)
	root := container.NewVBox(row, widget.NewSeparator())
	return &StatusBar{
		currentText:  "connecting…",
		sidebarBtn:   sidebarBtn,
		logo:         logo,
		brand:        brand,
		brandTrigger: trigger,
		status:       status,
		recBtn:       recBtn,
		recListBtn:   recListBtn,
		version:      ver,
		root:         root,
	}
}

// BindRecording wires the top-bar recording toggle and manager buttons (REQ-REC-004).
func (s *StatusBar) BindRecording(onToggle, onList func()) {
	if s.recBtn != nil {
		s.recBtn.OnTapped = onToggle
		s.recBtn.Show()
	}
	if s.recListBtn != nil {
		s.recListBtn.OnTapped = onList
		s.recListBtn.Show()
	}
}

// RecordingButton returns the top-bar REC/Stop button (REQ-REC-004).
func (s *StatusBar) RecordingButton() *widget.Button { return s.recBtn }

// RecordingsListButton returns the top-bar Recordings manager button (REQ-REC-004).
func (s *StatusBar) RecordingsListButton() *widget.Button { return s.recListBtn }

// SetRecordingState updates the top-bar recording indicator label and visual emphasis.
// Safe to call from any goroutine.
func (s *StatusBar) SetRecordingState(active bool, label, listLabel string) {
	runOnUI(func() {
		if s.recBtn != nil {
			s.recBtn.SetText(label)
			if active {
				s.recBtn.Importance = widget.DangerImportance
			} else {
				s.recBtn.Importance = widget.LowImportance
			}
			s.recBtn.Refresh()
		}
		if s.recListBtn != nil && listLabel != "" {
			s.recListBtn.SetText(listLabel)
		}
	})
}

// BindAbout wires the click handler for the top-bar brand logo (REQ-DSK-010).
func (s *StatusBar) BindAbout(onAbout func()) {
	if s.brandTrigger != nil {
		s.brandTrigger.onTapped = onAbout
	}
}

// BrandTrigger returns the clickable brand logo widget in the top bar (REQ-DSK-010).
func (s *StatusBar) BrandTrigger() fyne.Tappable { return s.brandTrigger }

// SidebarButton returns the left-rail collapse/expand button in the top bar (REQ-DSK-008).
func (s *StatusBar) SidebarButton() *widget.Button { return s.sidebarBtn }

// BindSidebarToggle wires the collapse/expand button callback and makes the button visible.
func (s *StatusBar) BindSidebarToggle(onToggle func()) {
	s.sidebarBtn.OnTapped = onToggle
	s.sidebarBtn.Show()
}

// SetSidebarCollapsed updates the toggle button glyph (`«` when expanded, `»` when collapsed).
// Safe to call from any goroutine.
func (s *StatusBar) SetSidebarCollapsed(collapsed bool) {
	glyph := sidebarCollapseGlyph
	if collapsed {
		glyph = sidebarExpandGlyph
	}
	runOnUI(func() {
		s.sidebarBtn.SetText(glyph)
	})
}

// Logo returns the embedded Umbral brand image shown in the top-left header.
func (s *StatusBar) Logo() *canvas.Image { return s.logo }

// Object returns the top-level canvas object for layout placement.
func (s *StatusBar) Object() fyne.CanvasObject { return s.root }

// VersionText returns the version label text.
func (s *StatusBar) VersionText() string { return s.version.Text }

// StatusText returns the current status text. Safe to call from any goroutine.
func (s *StatusBar) StatusText() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentText
}

func (s *StatusBar) applyStatusText() {
	runOnUI(func() {
		s.mu.Lock()
		txt := s.currentText
		s.mu.Unlock()
		s.status.SetText(txt)
	})
}

// SetStatus sets sanitized status text and clears any displayed error state.
// Safe to call from any goroutine.
func (s *StatusBar) SetStatus(msg string) {
	clean := SanitizeLine(msg, 240)
	s.mu.Lock()
	s.currentText = clean
	s.lastNormal = clean
	s.showingError = false
	s.mu.Unlock()
	s.applyStatusText()
}

// ShowError displays an error message in the status bar while remembering the previous
// normal status so ClearError can restore it on the next successful action.
// Safe to call from any goroutine.
func (s *StatusBar) ShowError(err error) {
	if err == nil {
		return
	}
	clean := SanitizeLine("error: "+err.Error(), 240)
	s.mu.Lock()
	s.currentText = clean
	s.showingError = true
	s.mu.Unlock()
	s.applyStatusText()
}

// ClearError restores the previous non-error status if an error is currently displayed.
// Safe to call from any goroutine.
func (s *StatusBar) ClearError() {
	s.mu.Lock()
	if !s.showingError {
		s.mu.Unlock()
		return
	}
	restore := s.lastNormal
	if restore == "" {
		restore = "connected"
	}
	s.currentText = restore
	s.showingError = false
	s.mu.Unlock()
	s.applyStatusText()
}

// ShowNotice displays a foreground notification.posted event (REQ-NTF-001).
// Safe to call from any goroutine.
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
	s.mu.Lock()
	s.currentText = strings.Join(parts, ": ")
	s.mu.Unlock()
	s.applyStatusText()
}

// ShowReconnecting displays the live-handoff reconnect state (REQ-HND-001).
// Safe to call from any goroutine.
func (s *StatusBar) ShowReconnecting() {
	s.mu.Lock()
	s.currentText = "reconnecting…"
	s.mu.Unlock()
	s.applyStatusText()
}

// ShowReconnected displays completion of live-handoff reconnection (REQ-HND-001).
func (s *StatusBar) ShowReconnected(lost []string) {
	if len(lost) == 0 {
		s.SetStatus("connected")
		return
	}
	s.SetStatus(fmt.Sprintf("reconnected (%d session(s) lost)", len(lost)))
}

// ShowDisconnected displays daemon disconnection.
// Safe to call from any goroutine.
func (s *StatusBar) ShowDisconnected() {
	s.mu.Lock()
	s.currentText = "disconnected from umbrald"
	s.mu.Unlock()
	s.applyStatusText()
}
