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
	termFontSize    float32 = 13
	termLineFactor  float32 = 1.25
	termMinCols             = 2
	termMinRows             = 1
	termPadding     float32 = 4
	termDefaultCell float32 = 8
)

// TerminalConfig wires a Terminal widget to daemon callbacks without coupling it to RPC details.
type TerminalConfig struct {
	SessionID  string
	OnInput    func(sessionID, data string)
	OnResize   func(sessionID string, cols, rows int)
	OnTakeOver func(sessionID string)
	OnFocus    func()
	Clipboard  func() fyne.Clipboard
}

// Terminal is a native Fyne VT terminal widget that paints internal/desktop/ports.Frame rows
// (styled runs, RGB/256 colors, and cursor) with zero WebView dependency (REQ-DSK-004).
type Terminal struct {
	widget.BaseWidget

	cfg TerminalConfig

	mu             sync.RWMutex
	frame          deskports.Frame
	plain          string
	mods           fyne.KeyModifier
	focused        bool
	lastCols       int
	lastRows       int
	refreshPending atomic.Bool
	refreshMu      sync.Mutex
}

var (
	_ fyne.Focusable    = (*Terminal)(nil)
	_ fyne.Tappable     = (*Terminal)(nil)
	_ fyne.Shortcutable = (*Terminal)(nil)
	_ desktop.Keyable   = (*Terminal)(nil)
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

// Tapped focuses the terminal widget when clicked.
func (t *Terminal) Tapped(*fyne.PointEvent) {
	if c := fyne.CurrentApp().Driver().CanvasForObject(t); c != nil {
		c.Focus(t)
	}
	if t.cfg.OnFocus != nil {
		t.cfg.OnFocus()
	}
}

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
	t.mu.Unlock()
	t.Refresh()
}

// TypedRune forwards ordinary printable UTF-8 runes to the PTY.
func (t *Terminal) TypedRune(r rune) {
	t.mu.RLock()
	mods := t.mods
	sid := t.cfg.SessionID
	t.mu.RUnlock()

	if mods&(fyne.KeyModifierControl|fyne.KeyModifierAlt|fyne.KeyModifierSuper) != 0 {
		return
	}
	if t.cfg.OnInput != nil {
		t.cfg.OnInput(sid, string(r))
	}
}

// TypedKey forwards unmodified special keys (Enter, arrows, Backspace, Escape, F1-F12, etc.).
func (t *Terminal) TypedKey(ev *fyne.KeyEvent) {
	if ev == nil {
		return
	}
	t.mu.RLock()
	mods := t.mods
	sid := t.cfg.SessionID
	t.mu.RUnlock()

	if mods&(fyne.KeyModifierControl|fyne.KeyModifierAlt|fyne.KeyModifierSuper) != 0 {
		return
	}
	if data, action := EncodeKey(ev.Name, 0); action == KeyActionNone && data != "" && t.cfg.OnInput != nil {
		t.cfg.OnInput(sid, data)
	}
}

// KeyDown tracks modifier key state and dispatches Control/Alt chords (including Ctrl+] take-over).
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

	t.mu.RLock()
	mods := t.mods
	sid := t.cfg.SessionID
	t.mu.RUnlock()

	if mods&(fyne.KeyModifierControl|fyne.KeyModifierAlt) == 0 {
		return
	}
	data, action := EncodeKey(ev.Name, mods)
	t.dispatchAction(sid, data, action)
}

// KeyUp clears released modifier keys.
func (t *Terminal) KeyUp(ev *fyne.KeyEvent) {
	if ev == nil {
		return
	}
	if mod, ok := modifierKeyBit(ev.Name); ok {
		t.mu.Lock()
		t.mods &^= mod
		t.mu.Unlock()
	}
}

// TypedShortcut handles standard copy and paste shortcuts cleanly.
func (t *Terminal) TypedShortcut(s fyne.Shortcut) {
	sid := t.SessionID()
	switch sc := s.(type) {
	case *fyne.ShortcutCopy:
		cb := sc.Clipboard
		if cb == nil && t.cfg.Clipboard != nil {
			cb = t.cfg.Clipboard()
		}
		if cb != nil {
			cb.SetContent(t.PlainText())
		}
	case *fyne.ShortcutPaste:
		cb := sc.Clipboard
		if cb == nil && t.cfg.Clipboard != nil {
			cb = t.cfg.Clipboard()
		}
		if cb != nil && t.cfg.OnInput != nil {
			if content := cb.Content(); content != "" {
				t.cfg.OnInput(sid, content)
			}
		}
	}
}

func (t *Terminal) dispatchAction(sid, data string, action KeyAction) {
	switch action {
	case KeyActionCopy:
		if t.cfg.Clipboard != nil {
			if cb := t.cfg.Clipboard(); cb != nil {
				cb.SetContent(t.PlainText())
			}
		}
	case KeyActionPaste:
		if t.cfg.Clipboard != nil && t.cfg.OnInput != nil {
			if cb := t.cfg.Clipboard(); cb != nil {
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
	r.term.mu.RUnlock()

	defaultBg := parseHexColor(f.Bg, colorDarkBg)
	defaultFg := parseHexColor(f.Fg, colorDarkText)
	r.bg.FillColor = defaultBg
	r.bg.Refresh()

	objs := make([]fyne.CanvasObject, 0, 2+len(f.Rows)*2)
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

func framePlainText(f deskports.Frame) string {
	lines := make([]string, len(f.Rows))
	var b strings.Builder
	for i, runs := range f.Rows {
		b.Reset()
		for _, run := range runs {
			b.WriteString(run.Text)
		}
		lines[i] = b.String()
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
