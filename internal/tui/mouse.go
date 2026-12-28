package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

// textSelection tracks an in-app left-drag text selection over the active body viewport
// (SHELL or AGENT) so users get both mouse wheel scrolling AND drag-to-copy (REQ-TUI-014).
type textSelection struct {
	active   bool
	dragging bool
	startX   int
	startY   int
	endX     int
	endY     int
}

func (s textSelection) hasRange() bool {
	return s.active && (s.startX != s.endX || s.startY != s.endY)
}

func (s textSelection) normalized() (x0, y0, x1, y1 int) {
	x0, y0, x1, y1 = s.startX, s.startY, s.endX, s.endY
	if y0 > y1 || (y0 == y1 && x0 > x1) {
		x0, y0, x1, y1 = x1, y1, x0, y0
	}
	return x0, y0, x1, y1
}

func (m *Model) clearSelection() {
	m.sel = textSelection{}
}

// clickTarget describes a clickable region in the fixed top header.
type clickKind int

const (
	clickNone clickKind = iota
	clickModeShell
	clickModeAgent
	clickModeSetup
	clickShellTab
)

type clickRegion struct {
	row   int
	x0    int
	x1    int // exclusive
	kind  clickKind
	index int
}

// handleMouseClick routes left/right/middle mouse clicks across the fixed header,
// SETUP sub-tab bar, and SHELL/AGENT body (REQ-TUI-014).
func (m *Model) handleMouseClick(mouse tea.Mouse) tea.Cmd {
	hdrRows := m.headerHeight()
	topRows := hdrRows + m.welcomeHeight()

	// 1. Clicks in the persistent top header: switch modes (SHELL/AGENT/SETUP) or shell tabs.
	if mouse.Y < hdrRows {
		if mouse.Button == tea.MouseLeft {
			for _, reg := range m.headerClickRegions() {
				if reg.row == mouse.Y && mouse.X >= reg.x0 && mouse.X < reg.x1 {
					switch reg.kind {
					case clickModeShell:
						return m.enterShellMode()
					case clickModeAgent:
						return m.enterAgentMode()
					case clickModeSetup:
						return m.enterSetupMode(m.lastSetupTab)
					case clickShellTab:
						if reg.index >= 0 && reg.index < len(m.tabs) {
							m.current = reg.index
							return tea.Batch(m.enterShellMode(), m.loadBlocksForFocus())
						}
					}
				}
			}
		}
		return nil
	}

	// Ignore clicks on the startup welcome card or bottom status bar.
	if mouse.Y < topRows || mouse.Y >= m.height-1 {
		return nil
	}

	bodyY := mouse.Y - topRows

	// 2. Clicks on the SETUP sub-tab bar (first row of body when in SETUP mode).
	if m.isSetupMode() && bodyY == 0 && mouse.Button == tea.MouseLeft {
		if tab, ok := m.setupTabHitAt(mouse.X); ok {
			return m.openSetupTabCmd(tab)
		}
		return nil
	}

	// 3. Right-click or middle-click inside body pastes from the OS clipboard.
	if mouse.Button == tea.MouseRight || mouse.Button == tea.MouseMiddle {
		m.clearSelection()
		return m.pasteFromClipboard(mouse.Button == tea.MouseMiddle)
	}

	// 4. Left-click inside body: clicking a thread/subagent row in AGENT mode jumps directly
	// to its live transcript; otherwise focus split pane in SHELL and anchor text selection.
	if mouse.Button == tea.MouseLeft {
		if tid, ok := m.threadRowHitAt(bodyY); ok {
			m.clearSelection()
			return m.switchTo(tid)
		}
		if m.ActiveMode() == modeNameShell && m.held == nil {
			m.focusPaneAtX(mouse.X)
		}
		m.sel = textSelection{
			active:   true,
			dragging: true,
			startX:   clamp(mouse.X, 0, max(m.width-1, 0)),
			startY:   clamp(bodyY, 0, max(m.bodyHeight()-1, 0)),
			endX:     clamp(mouse.X, 0, max(m.width-1, 0)),
			endY:     clamp(bodyY, 0, max(m.bodyHeight()-1, 0)),
		}
	}
	return nil
}

// handleMouseMotion extends an active left-drag text selection.
func (m *Model) handleMouseMotion(mouse tea.Mouse) {
	if !m.sel.dragging {
		return
	}
	bodyY := mouse.Y - (m.headerHeight() + m.welcomeHeight())
	m.sel.endX = clamp(mouse.X, 0, max(m.width-1, 0))
	m.sel.endY = clamp(bodyY, 0, max(m.bodyHeight()-1, 0))
}

// handleMouseRelease completes a left-drag selection and copies selected text to the OS
// clipboard + OSC 52 when a non-empty range was dragged (REQ-TUI-014).
func (m *Model) handleMouseRelease(mouse tea.Mouse) tea.Cmd {
	if !m.sel.dragging {
		return nil
	}
	bodyY := mouse.Y - (m.headerHeight() + m.welcomeHeight())
	m.sel.endX = clamp(mouse.X, 0, max(m.width-1, 0))
	m.sel.endY = clamp(bodyY, 0, max(m.bodyHeight()-1, 0))
	m.sel.dragging = false

	if !m.sel.hasRange() {
		m.clearSelection()
		return nil
	}
	text := m.extractSelectedText()
	if text == "" {
		m.clearSelection()
		return nil
	}
	writer := m.clipboardWrite
	if writer == nil {
		writer = writeSystemClipboard
	}
	if err := writer(text); err != nil {
		// Fall back to OSC 52 even if no OS clipboard utility is installed.
		m.status = fmt.Sprintf("copied %d chars (OSC 52)", len([]rune(text)))
		return tea.SetClipboard(text)
	}
	m.status = fmt.Sprintf("copied %d chars to clipboard", len([]rune(text)))
	return tea.SetClipboard(text)
}

func (m *Model) focusPaneAtX(x int) {
	t := m.focusedTab()
	if t == nil || len(t.panes) < 2 {
		return
	}
	col := 0
	for i, p := range t.panes {
		w := int(p.size.Cols)
		if x >= col && x < col+w {
			t.focused = i
			return
		}
		col += w + 1
	}
}

// extractSelectedText slices the currently rendered body's plain text over m.sel.
func (m *Model) extractSelectedText() string {
	if !m.sel.hasRange() {
		return ""
	}
	lines := m.bodyPlainLines()
	x0, y0, x1, y1 := m.sel.normalized()
	if y0 < 0 {
		y0 = 0
	}
	if y1 >= len(lines) {
		y1 = len(lines) - 1
	}
	if y0 > y1 || len(lines) == 0 {
		return ""
	}

	var out []string
	for row := y0; row <= y1; row++ {
		rs := []rune(lines[row])
		lo := 0
		hi := len(rs)
		if row == y0 {
			lo = clamp(x0, 0, len(rs))
		}
		if row == y1 {
			hi = clamp(x1+1, 0, len(rs))
		}
		if lo > hi {
			lo = hi
		}
		chunk := strings.TrimRight(string(rs[lo:hi]), " ")
		out = append(out, chunk)
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

// bodyPlainLines returns the stripped plain-text lines of the current body viewport.
func (m *Model) bodyPlainLines() []string {
	raw := m.renderBodyRaw()
	plain := make([]string, len(raw))
	for i, line := range raw {
		plain[i] = ansi.Strip(line)
	}
	return plain
}

// applySelectionHighlight highlights the dragged cell span on rendered body rows so the
// user gets immediate visual feedback while selecting text.
func (m *Model) applySelectionHighlight(rows []string) []string {
	if !m.sel.hasRange() {
		return rows
	}
	x0, y0, x1, y1 := m.sel.normalized()
	out := make([]string, len(rows))
	copy(out, rows)
	for row := y0; row <= y1 && row < len(out); row++ {
		if row < 0 {
			continue
		}
		rs := []rune(ansi.Strip(out[row]))
		if len(rs) == 0 {
			continue
		}
		lo := 0
		hi := len(rs)
		if row == y0 {
			lo = clamp(x0, 0, len(rs))
		}
		if row == y1 {
			hi = clamp(x1+1, 0, len(rs))
		}
		if lo >= hi {
			continue
		}
		before := string(rs[:lo])
		mid := string(rs[lo:hi])
		after := string(rs[hi:])
		out[row] = before + bgTabAct + fgWhite + mid + sgrReset + after
	}
	return out
}

// pasteFromClipboard reads the OS clipboard (or Linux primary selection on middle-click)
// and pastes into the focused AGENT input or SHELL PTY. In AGENT mode, if text clipboard
// is empty/unavailable, automatically falls back to attaching a clipboard screenshot (REQ-TUI-014).
func (m *Model) pasteFromClipboard(preferPrimary bool) tea.Cmd {
	reader := m.clipboardRead
	if reader == nil {
		reader = func() (string, error) { return readSystemClipboard(preferPrimary) }
	}
	text, err := reader()
	if (err != nil || strings.TrimSpace(text) == "") && m.agent.mode && m.agent.open && !m.isSetupMode() {
		if m.attachClipboardImage() {
			return nil
		}
		if err != nil {
			m.status = "paste failed: " + err.Error()
		}
		return nil
	}
	if err != nil {
		m.status = "paste failed: " + err.Error()
		return nil
	}
	if text == "" {
		return nil
	}
	if m.agent.mode && m.agent.open && !m.isSetupMode() {
		if m.agent.extensions != nil {
			m.pasteExtensions(text)
			return nil
		}
		m.paste(text)
		return nil
	}
	if m.isSetupMode() {
		return nil
	}
	pasted := []byte("\x1b[200~" + text + "\x1b[201~")
	if m.held != nil {
		return m.inputCmd(m.held.sessionID, pasted)
	}
	if p := m.focusedPane(); p != nil && !p.exited {
		m.scrollPaneToBottom(p)
		return m.inputCmd(p.sessionID, pasted)
	}
	return nil
}

func readSystemClipboard(preferPrimary bool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	const (
		binWlPaste    = "wl-paste"
		binXclip      = "xclip"
		binXsel       = "xsel"
		flagNoNewline = "--no-newline"
		flagSelection = "-selection"
		flagOutput    = "--output"
		flagPrimary   = "--primary"
		flagType      = "--type"
		mimeTextUTF8  = "text/plain;charset=utf-8"
		mimeTextPlain = "text/plain"
	)

	var attempts [][]string
	switch runtime.GOOS {
	case goosDarwin:
		attempts = [][]string{{"pbpaste"}}
	case goosWindows:
		attempts = [][]string{{"powershell", "-NoProfile", "-Command", "Get-Clipboard"}}
	default:
		// Always ask wl-paste explicitly for text/plain so a clipboard holding a PNG/JPEG
		// screenshot never dumps raw binary image bytes into the text paste path.
		if os.Getenv("WAYLAND_DISPLAY") != "" && commandExists(binWlPaste) {
			if preferPrimary {
				attempts = append(attempts,
					[]string{binWlPaste, flagPrimary, flagType, mimeTextUTF8, flagNoNewline},
					[]string{binWlPaste, flagPrimary, flagType, mimeTextPlain, flagNoNewline},
				)
			}
			attempts = append(attempts,
				[]string{binWlPaste, flagType, mimeTextUTF8, flagNoNewline},
				[]string{binWlPaste, flagType, mimeTextPlain, flagNoNewline},
			)
		} else {
			if preferPrimary {
				attempts = append(attempts,
					[]string{binWlPaste, flagPrimary, flagType, mimeTextUTF8, flagNoNewline},
					[]string{binXclip, "-o", flagSelection, "primary"},
					[]string{binXsel, flagPrimary, flagOutput},
				)
			}
			attempts = append(attempts,
				[]string{binWlPaste, flagType, mimeTextUTF8, flagNoNewline},
				[]string{binXclip, "-o", flagSelection, clipSelection},
				[]string{binXsel, "--clipboard", flagOutput},
			)
		}
	}

	var lastErr error
	foundTool := false
	for _, argv := range attempts {
		if !commandExists(argv[0]) {
			continue
		}
		foundTool = true
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) // #nosec G204 -- hardcoded OS clipboard utilities
		out, err := cmd.Output()
		if err == nil && len(out) > 0 {
			return string(out), nil
		}
		if err != nil {
			lastErr = err
		}
	}
	if !foundTool {
		return "", errors.New("no clipboard tool found (install wl-paste, xclip, or xsel)")
	}
	if lastErr != nil {
		return "", lastErr
	}
	return "", nil
}

// scrollFocusedShell scrolls the focused shell pane through its libghostty scrollback
// buffer (negative delta scrolls UP into history, positive delta scrolls DOWN).
func (m *Model) scrollFocusedShell(delta int) bool {
	p := m.focusedPane()
	if p == nil || p.screen == nil {
		return false
	}
	sc, ok := p.screen.(ports.ScrollableScreen)
	if !ok {
		return false
	}
	sc.ScrollViewport(delta)
	return true
}

func (m *Model) scrollPaneToBottom(p *pane) {
	if p == nil || p.screen == nil {
		return
	}
	if sc, ok := p.screen.(ports.ScrollableScreen); ok && sc.ScrollOffset() > 0 {
		sc.ScrollBottom()
	}
}

func (m *Model) focusedShellScrollOffset() int {
	p := m.focusedPane()
	if p == nil || p.screen == nil {
		return 0
	}
	if sc, ok := p.screen.(ports.ScrollableScreen); ok {
		return sc.ScrollOffset()
	}
	return 0
}
