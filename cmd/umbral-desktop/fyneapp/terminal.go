package fyneapp

import (
	"image/color"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"

	deskports "github.com/ecrespo/umbral/internal/desktop/ports"
)

const (
	termFontSize       float32 = 13
	termLineFactor     float32 = 1.25
	termMinCols                = 2
	termMinRows                = 1
	termPadding        float32 = 4
	termDefaultCell    float32 = 8
	termScrollStepRows         = 3
)

type sessionScroller interface {
	Scroll(sessionID string, delta int) error
}

// TerminalConfig wires a Terminal widget to daemon callbacks without coupling it to RPC details.
type TerminalConfig struct {
	SessionID  string
	OnInput    func(sessionID, data string)
	OnResize   func(sessionID string, cols, rows int)
	OnScroll   func(sessionID string, delta int)
	OnTakeOver func(sessionID string)
	OnFocus    func()
	OnShortcut func(fyne.Shortcut)
	Clipboard  func() fyne.Clipboard
}

type keyChord struct {
	name fyne.KeyName
	mods fyne.KeyModifier
}

type termCell struct {
	row int
	col int
}

var (
	primarySelMu       sync.RWMutex
	primarySelection   string
	colorTermSelection = color.NRGBA{R: 0xff, G: 0xb4, B: 0x43, A: 0x66}
)

func setPrimarySelection(text string) {
	if text == "" {
		return
	}
	primarySelMu.Lock()
	primarySelection = text
	primarySelMu.Unlock()
}

func getPrimarySelection() string {
	primarySelMu.RLock()
	defer primarySelMu.RUnlock()
	return primarySelection
}

// ResetPrimarySelectionForTest clears the shared in-app primary selection (used by tests).
func ResetPrimarySelectionForTest() {
	primarySelMu.Lock()
	primarySelection = ""
	primarySelMu.Unlock()
}

// Terminal is a native Fyne VT terminal widget that paints internal/desktop/ports.Frame rows
// (styled runs, RGB/256 colors, and cursor) with zero WebView dependency (REQ-DSK-004).
type Terminal struct {
	widget.BaseWidget

	cfg TerminalConfig

	mu                 sync.RWMutex
	frame              deskports.Frame
	plain              string
	mods               fyne.KeyModifier
	lastKeyDownHandled keyChord
	focused            bool
	lastCols           int
	lastRows           int
	selAnchor          termCell
	selActive          termCell
	hasSelection       bool
	dragging           bool
	refreshPending     atomic.Bool
	forwardingShortcut atomic.Bool
	refreshMu          sync.Mutex
}

var (
	_ fyne.Focusable      = (*Terminal)(nil)
	_ fyne.Tabbable       = (*Terminal)(nil)
	_ fyne.Tappable       = (*Terminal)(nil)
	_ fyne.DoubleTappable = (*Terminal)(nil)
	_ fyne.Draggable      = (*Terminal)(nil)
	_ fyne.Scrollable     = (*Terminal)(nil)
	_ fyne.Shortcutable   = (*Terminal)(nil)
	_ desktop.Keyable     = (*Terminal)(nil)
	_ desktop.Mouseable   = (*Terminal)(nil)
)

// NewTerminal creates a Fyne terminal widget configured with cfg.
func NewTerminal(cfg TerminalConfig) *Terminal {
	t := &Terminal{cfg: cfg}
	t.ExtendBaseWidget(t)
	return t
}

// SessionID returns the PTY session ID attached to this terminal widget.
func (t *Terminal) SessionID() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.cfg.SessionID
}

// SetFrame replaces the terminal's visible screen frame and schedules a thread-safe repaint
// via fyne.Do (REQ-DSK-004). Safe to call from any goroutine.
func (t *Terminal) SetFrame(f deskports.Frame) {
	plain := framePlainText(f)
	t.mu.Lock()
	t.frame = f
	t.plain = plain
	t.mu.Unlock()

	if !t.refreshPending.CompareAndSwap(false, true) {
		return
	}
	fyne.Do(func() {
		t.refreshMu.Lock()
		defer t.refreshMu.Unlock()
		t.refreshPending.Store(false)
		t.Refresh()
	})
}

// PlainText returns the current visible terminal lines joined by newlines.
func (t *Terminal) PlainText() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.plain
}

// CreateRenderer creates the custom Fyne widget renderer for the terminal screen.
func (t *Terminal) CreateRenderer() fyne.WidgetRenderer {
	bg := canvas.NewRectangle(colorDarkBg)
	cursor := canvas.NewRectangle(colorSelection)
	cursor.StrokeColor = colorAccent
	cursor.StrokeWidth = 1
	cursor.Hide()

	r := &terminalRenderer{
		term:    t,
		bg:      bg,
		cursor:  cursor,
		objects: []fyne.CanvasObject{bg, cursor},
	}
	r.Refresh()
	return r
}

// Tapped focuses the terminal widget when clicked and clears any active text selection.
func (t *Terminal) Tapped(*fyne.PointEvent) {
	t.focusSelf()
	t.ClearSelection()
}

func (t *Terminal) focusSelf() {
	if app := fyne.CurrentApp(); app != nil {
		if c := app.Driver().CanvasForObject(t); c != nil {
			c.Focus(t)
		}
	}
	if t.cfg.OnFocus != nil {
		t.cfg.OnFocus()
	}
}

// CellSize returns the monospace cell (width, height) in Fyne logical pixels.
func (t *Terminal) CellSize() (float32, float32) {
	return measureTermCell()
}

func measureTermCell() (float32, float32) {
	m := fyne.MeasureText("MMMMMMMMMM", termFontSize, fyne.TextStyle{Monospace: true})
	cw := m.Width / 10
	if cw <= 0 {
		cw = termDefaultCell
	}
	ch := m.Height * termLineFactor
	if ch <= 0 {
		ch = termFontSize * termLineFactor
	}
	return cw, ch
}

func (t *Terminal) posToCell(pos fyne.Position) termCell {
	cw, ch := measureTermCell()
	t.mu.RLock()
	rows := len(t.frame.Rows)
	cols := int(t.frame.Cols)
	t.mu.RUnlock()

	row := int(math.Floor(float64((pos.Y - termPadding) / ch)))
	col := int(math.Floor(float64((pos.X - termPadding) / cw)))
	if row < 0 {
		row = 0
	}
	if rows > 0 && row >= rows {
		row = rows - 1
	}
	if col < 0 {
		col = 0
	}
	if cols > 0 && col >= cols {
		col = cols - 1
	}
	return termCell{row: row, col: col}
}

// MouseDown implements desktop.Mouseable: left-click starts a drag selection, and middle-click
// (scroll wheel button) pastes the active/primary selection (falling back to the OS clipboard).
func (t *Terminal) MouseDown(ev *desktop.MouseEvent) {
	if ev == nil {
		return
	}
	switch ev.Button {
	case desktop.MouseButtonPrimary:
		t.focusSelf()
		cell := t.posToCell(ev.Position)
		t.mu.Lock()
		t.dragging = true
		t.selAnchor = cell
		t.selActive = cell
		t.hasSelection = false
		t.mu.Unlock()
		t.Refresh()
	case desktop.MouseButtonTertiary:
		t.focusSelf()
		t.PastePrimarySelection()
	}
}

// MouseUp implements desktop.Mouseable, finalizing any left-click drag selection into primary selection.
func (t *Terminal) MouseUp(ev *desktop.MouseEvent) {
	if ev != nil && ev.Button != desktop.MouseButtonPrimary {
		return
	}
	t.mu.Lock()
	t.dragging = false
	t.mu.Unlock()
	if sel := t.SelectedText(); sel != "" {
		setPrimarySelection(sel)
	}
}

// Dragged implements fyne.Draggable so dragging with the left mouse button highlights terminal text.
func (t *Terminal) Dragged(ev *fyne.DragEvent) {
	if ev == nil {
		return
	}
	cell := t.posToCell(ev.Position)
	startCell := t.posToCell(fyne.NewPos(ev.Position.X-ev.Dragged.DX, ev.Position.Y-ev.Dragged.DY))
	t.mu.Lock()
	if !t.dragging {
		t.dragging = true
		t.selAnchor = startCell
	}
	t.selActive = cell
	t.hasSelection = true
	t.mu.Unlock()
	t.Refresh()
}

// DragEnd implements fyne.Draggable, storing the highlighted text as primary selection for middle-click paste.
func (t *Terminal) DragEnd() {
	t.mu.Lock()
	t.dragging = false
	t.mu.Unlock()
	if sel := t.SelectedText(); sel != "" {
		setPrimarySelection(sel)
	}
}

// PastePrimarySelection pastes the current terminal selection, shared in-app primary selection,
// or OS clipboard text into the PTY (standard Linux middle-click terminal paste).
func (t *Terminal) PastePrimarySelection() {
	if t.cfg.OnInput == nil {
		return
	}
	text := t.SelectedText()
	if text == "" {
		text = getPrimarySelection()
	}
	if text == "" {
		if cb := t.clipboard(); cb != nil {
			text = cb.Content()
		}
	}
	if text != "" {
		t.cfg.OnInput(t.SessionID(), text)
	}
}

// DoubleTapped implements fyne.DoubleTappable to select the contiguous word under the pointer.
func (t *Terminal) DoubleTapped(ev *fyne.PointEvent) {
	if ev == nil {
		return
	}
	t.focusSelf()
	cell := t.posToCell(ev.Position)
	t.mu.Lock()
	if cell.row < 0 || cell.row >= len(t.frame.Rows) {
		t.hasSelection = false
		t.mu.Unlock()
		t.Refresh()
		return
	}
	runes := []rune(rowPlainText(t.frame.Rows[cell.row]))
	if len(runes) == 0 || cell.col >= len(runes) {
		t.hasSelection = false
		t.mu.Unlock()
		t.Refresh()
		return
	}
	isSpace := func(r rune) bool { return r == ' ' || r == '\t' }
	if isSpace(runes[cell.col]) {
		t.hasSelection = false
		t.mu.Unlock()
		t.Refresh()
		return
	}
	start, end := cell.col, cell.col
	for start > 0 && !isSpace(runes[start-1]) {
		start--
	}
	for end+1 < len(runes) && !isSpace(runes[end+1]) {
		end++
	}
	t.selAnchor = termCell{row: cell.row, col: start}
	t.selActive = termCell{row: cell.row, col: end}
	t.hasSelection = true
	t.mu.Unlock()
	if sel := t.SelectedText(); sel != "" {
		setPrimarySelection(sel)
	}
	t.Refresh()
}

// ClearSelection removes any highlighted selection in the terminal.
func (t *Terminal) ClearSelection() {
	t.mu.Lock()
	had := t.hasSelection
	t.hasSelection = false
	t.mu.Unlock()
	if had {
		t.Refresh()
	}
}

func (t *Terminal) normalizedSelectionLocked() (termCell, termCell, bool) {
	if !t.hasSelection {
		return termCell{}, termCell{}, false
	}
	a, b := t.selAnchor, t.selActive
	if a.row > b.row || (a.row == b.row && a.col > b.col) {
		a, b = b, a
	}
	return a, b, true
}

// SelectedText returns the currently highlighted text in the terminal, or "" if none.
func (t *Terminal) SelectedText() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	start, end, ok := t.normalizedSelectionLocked()
	if !ok || len(t.frame.Rows) == 0 {
		return ""
	}
	if start.row < 0 {
		start.row = 0
	}
	if end.row >= len(t.frame.Rows) {
		end.row = len(t.frame.Rows) - 1
	}
	if start.row > end.row {
		return ""
	}
	lines := make([]string, 0, end.row-start.row+1)
	for r := start.row; r <= end.row; r++ {
		runes := []rune(rowPlainText(t.frame.Rows[r]))
		c0 := 0
		if r == start.row {
			c0 = start.col
		}
		c1 := len(runes) - 1
		if r == end.row {
			c1 = end.col
		}
		if c0 < 0 {
			c0 = 0
		}
		if c1 >= len(runes) {
			c1 = len(runes) - 1
		}
		if len(runes) == 0 || c0 > c1 || c0 >= len(runes) {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, strings.TrimRight(string(runes[c0:c1+1]), " "))
	}
	return strings.Join(lines, "\n")
}

// Scrolled implements fyne.Scrollable so mouse wheel / trackpad gestures scroll through VT scrollback.
func (t *Terminal) Scrolled(ev *fyne.ScrollEvent) {
	if ev == nil || ev.Scrolled.DY == 0 || t.cfg.OnScroll == nil {
		return
	}
	t.ClearSelection()
	lines := termScrollStepRows
	if mag := int(math.Round(math.Abs(float64(ev.Scrolled.DY)) / 10.0)); mag > lines {
		lines = mag
	}
	delta := -lines // DY > 0 scrolls up into scrollback (negative viewport delta).
	if ev.Scrolled.DY < 0 {
		delta = lines // DY < 0 scrolls down toward the live bottom.
	}
	t.cfg.OnScroll(t.SessionID(), delta)
}

// TappedSecondary implements fyne.SecondaryTappable so right-clicking inside a terminal pane
// focuses it and opens a Paste / Copy / Clear context menu (REQ-DSK-004).
func (t *Terminal) TappedSecondary(ev *fyne.PointEvent) {
	t.focusSelf()
	app := fyne.CurrentApp()
	if app == nil {
		return
	}
	c := app.Driver().CanvasForObject(t)
	if c == nil {
		return
	}
	var pos fyne.Position
	if ev != nil {
		pos = ev.AbsolutePosition
	}
	widget.ShowPopUpMenuAtPosition(fyne.NewMenu("", t.ContextMenuItems()...), c, pos)
}

// ContextMenuItems returns the right-click context menu entries for this terminal pane.
func (t *Terminal) ContextMenuItems() []*fyne.MenuItem {
	return []*fyne.MenuItem{
		fyne.NewMenuItem("Paste", t.PasteFromClipboard),
		fyne.NewMenuItem("Copy", t.CopyVisibleText),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("Clear", func() {
			if t.cfg.OnInput != nil {
				t.cfg.OnInput(t.SessionID(), "\x0c")
			}
		}),
	}
}

func (t *Terminal) clipboard() fyne.Clipboard {
	if t.cfg.Clipboard != nil {
		if cb := t.cfg.Clipboard(); cb != nil {
			return cb
		}
	}
	if app := fyne.CurrentApp(); app != nil {
		return app.Clipboard()
	}
	return nil
}

// PasteFromClipboard writes the current OS clipboard text to the terminal PTY.
func (t *Terminal) PasteFromClipboard() {
	if t.cfg.OnInput == nil {
		return
	}
	if cb := t.clipboard(); cb != nil {
		if content := cb.Content(); content != "" {
			t.cfg.OnInput(t.SessionID(), content)
		}
	}
}

// CopyVisibleText copies the highlighted terminal selection to the OS clipboard when text is
// selected, or falls back to copying the visible screen plain text.
func (t *Terminal) CopyVisibleText() {
	if cb := t.clipboard(); cb != nil {
		if sel := t.SelectedText(); sel != "" {
			cb.SetContent(sel)
			return
		}
		cb.SetContent(t.PlainText())
	}
}

// AcceptsTab implements fyne.Tabbable so Fyne delivers Tab/Shift+Tab to the PTY for shell
// autocompletion instead of shifting widget focus away from the terminal (REQ-DSK-004).
func (t *Terminal) AcceptsTab() bool { return true }

// FocusGained marks the terminal focused.
func (t *Terminal) FocusGained() {
	t.mu.Lock()
	t.focused = true
	t.mu.Unlock()
	if t.cfg.OnFocus != nil {
		t.cfg.OnFocus()
	}
	t.Refresh()
}

// FocusLost clears focus and any latched modifier keys.
func (t *Terminal) FocusLost() {
	t.mu.Lock()
	t.focused = false
	t.mods = 0
	t.lastKeyDownHandled = keyChord{}
	t.mu.Unlock()
	t.Refresh()
}

// effectiveModifiers returns live modifier flags from Fyne's desktop driver when available
// (preventing latched modifiers after OS-intercepted shortcuts like Cmd+Tab or Spotlight),
// falling back to KeyDown/KeyUp tracking in headless tests.
func (t *Terminal) effectiveModifiers() fyne.KeyModifier {
	if app := fyne.CurrentApp(); app != nil {
		if dd, ok := app.Driver().(desktop.Driver); ok {
			return dd.CurrentKeyModifiers()
		}
	}
	t.mu.RLock()
	mods := t.mods
	t.mu.RUnlock()
	return mods
}

// TypedRune forwards ordinary printable UTF-8 runes to the PTY.
func (t *Terminal) TypedRune(r rune) {
	mods := t.effectiveModifiers()
	sid := t.SessionID()

	if mods&(fyne.KeyModifierControl|fyne.KeyModifierAlt|fyne.KeyModifierSuper) != 0 {
		return
	}
	if t.cfg.OnInput != nil {
		t.cfg.OnInput(sid, string(r))
	}
}

// TypedKey forwards unmodified (and Shift-modified, e.g. Shift+Tab) special keys
// (Enter, Tab, arrows, Backspace, Escape, F1-F12, etc.), respecting DECCKM cursor mode.
func (t *Terminal) TypedKey(ev *fyne.KeyEvent) {
	if ev == nil {
		return
	}
	mods := t.effectiveModifiers()
	t.mu.RLock()
	sid := t.cfg.SessionID
	appCursor := t.frame.AppCursorKeys
	t.mu.RUnlock()

	if mods&(fyne.KeyModifierControl|fyne.KeyModifierAlt|fyne.KeyModifierSuper) != 0 {
		return
	}
	if mods&fyne.KeyModifierShift != 0 && t.cfg.OnScroll != nil {
		if ev.Name == fyne.KeyPageUp || ev.Name == fyne.KeyPageDown {
			t.mu.RLock()
			page := t.lastRows - 1
			t.mu.RUnlock()
			if page < termScrollStepRows {
				page = termScrollStepRows
			}
			t.ClearSelection()
			if ev.Name == fyne.KeyPageUp {
				t.cfg.OnScroll(sid, -page)
			} else {
				t.cfg.OnScroll(sid, page)
			}
			return
		}
	}
	if data, action := EncodeKeyWithMode(ev.Name, mods&fyne.KeyModifierShift, appCursor); action == KeyActionNone && data != "" && t.cfg.OnInput != nil {
		t.cfg.OnInput(sid, data)
	}
}

// KeyDown tracks modifier key state and dispatches Control/Alt/Cmd+L chords (including Ctrl+] take-over).
func (t *Terminal) KeyDown(ev *fyne.KeyEvent) {
	if ev == nil {
		return
	}
	if mod, ok := modifierKeyBit(ev.Name); ok {
		t.mu.Lock()
		t.mods |= mod
		t.mu.Unlock()
		return
	}

	mods := t.effectiveModifiers()
	t.mu.RLock()
	sid := t.cfg.SessionID
	appCursor := t.frame.AppCursorKeys
	t.mu.RUnlock()

	if mods&(fyne.KeyModifierControl|fyne.KeyModifierAlt|fyne.KeyModifierSuper) == 0 {
		return
	}
	if isAppCanvasShortcut(ev.Name, mods) {
		return
	}
	data, action := EncodeKeyWithMode(ev.Name, mods, appCursor)
	if data == "" && action == KeyActionNone {
		return
	}
	t.mu.Lock()
	t.lastKeyDownHandled = keyChord{name: ev.Name, mods: mods}
	t.mu.Unlock()
	t.dispatchAction(sid, data, action)
}

// KeyUp clears released modifier keys and key-down dedup state.
func (t *Terminal) KeyUp(ev *fyne.KeyEvent) {
	if ev == nil {
		return
	}
	if mod, ok := modifierKeyBit(ev.Name); ok {
		t.mu.Lock()
		t.mods &^= mod
		t.mu.Unlock()
		return
	}
	t.mu.Lock()
	if t.lastKeyDownHandled.name == ev.Name {
		t.lastKeyDownHandled = keyChord{}
	}
	t.mu.Unlock()
}

// TypedShortcut handles copy/paste, terminal chords (including Ctrl+L / Cmd+L and repeats),
// and forwards window-level shortcuts (Cmd+K, Cmd+B, splits, tabs) to the Canvas.
func (t *Terminal) TypedShortcut(s fyne.Shortcut) {
	sid := t.SessionID()
	switch sc := s.(type) {
	case *fyne.ShortcutCopy:
		// On Linux/Windows Fyne maps Ctrl+C to ShortcutCopy after KeyDown already sent \x03.
		t.mu.Lock()
		alreadyCtrlC := t.lastKeyDownHandled.name == fyne.KeyC && t.lastKeyDownHandled.mods&fyne.KeyModifierControl != 0
		if alreadyCtrlC {
			t.lastKeyDownHandled = keyChord{}
		}
		t.mu.Unlock()
		if alreadyCtrlC {
			return
		}
		cb := sc.Clipboard
		if cb == nil {
			cb = t.clipboard()
		}
		if cb != nil {
			if sel := t.SelectedText(); sel != "" {
				cb.SetContent(sel)
			} else {
				cb.SetContent(t.PlainText())
			}
		}
	case *fyne.ShortcutPaste:
		cb := sc.Clipboard
		if cb == nil {
			cb = t.clipboard()
		}
		if cb != nil && t.cfg.OnInput != nil {
			if content := cb.Content(); content != "" {
				t.cfg.OnInput(sid, content)
			}
		}
	case *desktop.CustomShortcut:
		t.mu.Lock()
		if t.lastKeyDownHandled.name == sc.KeyName && t.lastKeyDownHandled.mods == sc.Modifier {
			t.lastKeyDownHandled = keyChord{}
			t.mu.Unlock()
			return
		}
		appCursor := t.frame.AppCursorKeys
		t.mu.Unlock()

		if isAppCanvasShortcut(sc.KeyName, sc.Modifier) {
			t.forwardShortcutToCanvas(s)
			return
		}
		data, action := EncodeKeyWithMode(sc.KeyName, sc.Modifier, appCursor)
		if data != "" || action != KeyActionNone {
			t.dispatchAction(sid, data, action)
			return
		}
		t.forwardShortcutToCanvas(s)
	default:
		t.forwardShortcutToCanvas(s)
	}
}

func (t *Terminal) forwardShortcutToCanvas(s fyne.Shortcut) {
	if !t.forwardingShortcut.CompareAndSwap(false, true) {
		return
	}
	defer t.forwardingShortcut.Store(false)
	if t.cfg.OnShortcut != nil {
		t.cfg.OnShortcut(s)
		return
	}
	if app := fyne.CurrentApp(); app != nil {
		if c := app.Driver().CanvasForObject(t); c != nil {
			if sc, ok := c.(fyne.Shortcutable); ok {
				sc.TypedShortcut(s)
			}
		}
	}
}

func (t *Terminal) dispatchAction(sid, data string, action KeyAction) {
	switch action {
	case KeyActionCopy:
		t.CopyVisibleText()
	case KeyActionPaste:
		if t.cfg.OnInput != nil {
			if cb := t.clipboard(); cb != nil {
				if content := cb.Content(); content != "" {
					t.cfg.OnInput(sid, content)
				}
			}
		}
	case KeyActionTakeOver:
		if t.cfg.OnTakeOver != nil {
			t.cfg.OnTakeOver(sid)
		}
	case KeyActionNone:
		if data != "" && t.cfg.OnInput != nil {
			t.cfg.OnInput(sid, data)
		}
	}
}

func modifierKeyBit(name fyne.KeyName) (fyne.KeyModifier, bool) {
	switch name {
	case desktop.KeyControlLeft, desktop.KeyControlRight:
		return fyne.KeyModifierControl, true
	case desktop.KeyShiftLeft, desktop.KeyShiftRight:
		return fyne.KeyModifierShift, true
	case desktop.KeyAltLeft, desktop.KeyAltRight:
		return fyne.KeyModifierAlt, true
	case desktop.KeySuperLeft, desktop.KeySuperRight:
		return fyne.KeyModifierSuper, true
	default:
		return 0, false
	}
}

// CalcGridSize returns the terminal (cols, rows) fitting inside pixel size given monospace cell
// width and height.
func CalcGridSize(size fyne.Size, cellW, cellH float32) (int, int) {
	usableW := size.Width - 2*termPadding
	usableH := size.Height - 2*termPadding
	if cellW <= 0 {
		cellW = termDefaultCell
	}
	if cellH <= 0 {
		cellH = termFontSize * termLineFactor
	}
	cols := int(math.Floor(float64(usableW / cellW)))
	rows := int(math.Floor(float64(usableH / cellH)))
	if cols < termMinCols {
		cols = termMinCols
	}
	if rows < termMinRows {
		rows = termMinRows
	}
	return cols, rows
}

type terminalRenderer struct {
	term    *Terminal
	bg      *canvas.Rectangle
	cursor  *canvas.Rectangle
	objects []fyne.CanvasObject
}

func (r *terminalRenderer) measureCell() (float32, float32) {
	return measureTermCell()
}

func (r *terminalRenderer) Layout(size fyne.Size) {
	r.bg.Move(fyne.NewPos(0, 0))
	r.bg.Resize(size)

	cw, ch := r.measureCell()
	cols, rows := CalcGridSize(size, cw, ch)

	r.term.mu.Lock()
	changed := cols != r.term.lastCols || rows != r.term.lastRows
	if changed {
		r.term.lastCols = cols
		r.term.lastRows = rows
	}
	sid := r.term.cfg.SessionID
	r.term.mu.Unlock()

	if changed && r.term.cfg.OnResize != nil {
		r.term.cfg.OnResize(sid, cols, rows)
	}
}

func (r *terminalRenderer) MinSize() fyne.Size {
	cw, ch := r.measureCell()
	return fyne.NewSize(cw*float32(termMinCols)+2*termPadding, ch*float32(termMinRows)+2*termPadding)
}

func (r *terminalRenderer) Refresh() {
	cw, ch := r.measureCell()

	r.term.mu.RLock()
	f := r.term.frame
	selStart, selEnd, hasSel := r.term.normalizedSelectionLocked()
	r.term.mu.RUnlock()

	defaultBg := parseHexColor(f.Bg, colorDarkBg)
	defaultFg := parseHexColor(f.Fg, colorDarkText)
	r.bg.FillColor = defaultBg
	r.bg.Refresh()

	objs := make([]fyne.CanvasObject, 0, 2+len(f.Rows)*3)
	objs = append(objs, r.bg)

	for rowIdx, runs := range f.Rows {
		y := termPadding + float32(rowIdx)*ch
		col := 0
		for _, run := range runs {
			runCols := utf8.RuneCountInString(run.Text)
			if runCols == 0 {
				continue
			}
			x := termPadding + float32(col)*cw
			runW := float32(runCols) * cw

			if run.Bg != "" {
				hl := canvas.NewRectangle(parseHexColor(run.Bg, defaultBg))
				hl.Move(fyne.NewPos(x, y))
				hl.Resize(fyne.NewSize(runW, ch))
				objs = append(objs, hl)
			}

			fg := parseHexColor(run.Fg, defaultFg)
			if run.Faint {
				fg = dimColor(fg)
			}
			txt := canvas.NewText(run.Text, fg)
			txt.TextSize = termFontSize
			txt.TextStyle = fyne.TextStyle{
				Monospace: true,
				Bold:      run.Bold,
				Italic:    run.Italic,
			}
			txt.Move(fyne.NewPos(x, y))
			objs = append(objs, txt)

			if run.Underline {
				ul := canvas.NewLine(fg)
				ul.StrokeWidth = 1
				ul.Position1 = fyne.NewPos(x, y+ch-1)
				ul.Position2 = fyne.NewPos(x+runW, y+ch-1)
				objs = append(objs, ul)
			}
			if run.Strike {
				st := canvas.NewLine(fg)
				st.StrokeWidth = 1
				st.Position1 = fyne.NewPos(x, y+ch/2)
				st.Position2 = fyne.NewPos(x+runW, y+ch/2)
				objs = append(objs, st)
			}

			col += runCols
		}

		if hasSel && rowIdx >= selStart.row && rowIdx <= selEnd.row {
			rowCols := col
			if int(f.Cols) > rowCols {
				rowCols = int(f.Cols)
			}
			c0 := 0
			if rowIdx == selStart.row {
				c0 = selStart.col
			}
			c1 := rowCols - 1
			if rowIdx == selEnd.row {
				c1 = selEnd.col
			}
			if c0 < 0 {
				c0 = 0
			}
			if c1 >= rowCols {
				c1 = rowCols - 1
			}
			if c0 <= c1 {
				selRect := canvas.NewRectangle(colorTermSelection)
				selRect.Move(fyne.NewPos(termPadding+float32(c0)*cw, y))
				selRect.Resize(fyne.NewSize(float32(c1-c0+1)*cw, ch))
				objs = append(objs, selRect)
			}
		}
	}

	if f.Cursor.Visible {
		cx := termPadding + float32(f.Cursor.X)*cw
		cy := termPadding + float32(f.Cursor.Y)*ch
		r.cursor.Move(fyne.NewPos(cx, cy))
		r.cursor.Resize(fyne.NewSize(cw, ch))
		r.cursor.Show()
	} else {
		r.cursor.Hide()
	}
	objs = append(objs, r.cursor)
	r.objects = objs
	canvas.Refresh(r.term)
}

func (r *terminalRenderer) Objects() []fyne.CanvasObject {
	return r.objects
}

func (r *terminalRenderer) Destroy() {}

func rowPlainText(runs []deskports.Run) string {
	var b strings.Builder
	for _, run := range runs {
		b.WriteString(run.Text)
	}
	return b.String()
}

func framePlainText(f deskports.Frame) string {
	lines := make([]string, len(f.Rows))
	for i, runs := range f.Rows {
		lines[i] = rowPlainText(runs)
	}
	return strings.Join(lines, "\n")
}

func parseHexColor(hex string, fallback color.NRGBA) color.NRGBA {
	if len(hex) != 7 || hex[0] != '#' {
		return fallback
	}
	v, err := strconv.ParseUint(hex[1:], 16, 32)
	if err != nil {
		return fallback
	}
	return color.NRGBA{
		R: uint8((v >> 16) & 0xff),
		G: uint8((v >> 8) & 0xff),
		B: uint8(v & 0xff),
		A: 0xff,
	}
}

func dimColor(c color.NRGBA) color.NRGBA {
	c.A = uint8(float32(c.A) * 0.6)
	return c
}
