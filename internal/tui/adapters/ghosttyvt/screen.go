// Package ghosttyvt renders a session's byte stream for the TUI, using the same
// libghostty the daemon uses.
//
// It is a second libghostty call site, and deliberately so: DD-001 sends the client bytes
// rather than cells, so somebody on this side has to parse them, and parsing them with a
// different emulator than the daemon's would let the screen drift from the block history
// the daemon recorded from the same stream. The VT conformance suite of T-F0-07 covers
// this implementation for free; it would cover nothing of a second one.
//
// The price is that `umbral-code` links cgo and needs `task deps:ghostty`, which is
// recorded in `changes/2026-09-tui-renderer/`.
package ghosttyvt

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"go.mitchellh.com/libghostty"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

// scrollbackLines is what the client keeps of a session's history.
//
// It matches the daemon's cap, because `session.subscribe` may deliver a snapshot holding
// exactly that much and a client that kept less would throw away what it had just been
// sent. The byte budget has to be set with it: libghostty prunes on whichever budget
// binds first, and its default byte budget is small enough that a terminal asked for
// 10,000 lines keeps 588 — the silent failure the Q-01 spike found.
const (
	scrollbackLines = sessdomain.MaxScrollbackLines
	scrollbackBytes = 64 << 20
)

// Screen is one pane's view of a session.
//
// libghostty's terminal is not safe for concurrent use. In the TUI everything happens on
// Bubble Tea's update goroutine, so the mutex is not strictly needed today; it is here
// because the type is exported and because the day someone renders from a second
// goroutine, the failure would be memory corruption rather than a test failure.
type Screen struct {
	mu           sync.Mutex
	term         *libghostty.Terminal
	state        *libghostty.RenderState
	rows         *libghostty.RenderStateRowIterator
	cells        *libghostty.RenderStateRowCells
	size         sessdomain.Size
	scrollOffset int
}

// New builds a screen of the given size. It satisfies ports.ScreenFactory.
func New(size sessdomain.Size) (ports.Screen, error) {
	if err := size.Validate(); err != nil {
		return nil, err
	}
	s := &Screen{size: size}
	var err error
	if s.term, err = newTerminal(size); err != nil {
		return nil, err
	}
	if s.state, err = libghostty.NewRenderState(); err == nil {
		if s.rows, err = libghostty.NewRenderStateRowIterator(); err == nil {
			s.cells, err = libghostty.NewRenderStateRowCells()
		}
	}
	if err != nil {
		s.release()
		return nil, fmt.Errorf("ghosttyvt: create render state: %w", err)
	}
	return s, nil
}

func newTerminal(size sessdomain.Size) (*libghostty.Terminal, error) {
	term, err := libghostty.NewTerminal(
		libghostty.WithSize(size.Cols, size.Rows),
		libghostty.WithMaxScrollbackLines(scrollbackLines),
		libghostty.WithMaxScrollbackBytes(scrollbackBytes),
	)
	if err != nil {
		return nil, fmt.Errorf("ghosttyvt: create a %dx%d screen: %w", size.Cols, size.Rows, err)
	}
	return term, nil
}

// Write feeds it snapshot or live bytes.
//
// Device queries are deliberately unanswered: the daemon's emulator is the one talking to
// the program, and a client that replied would be a second terminal answering the same
// question, with the answer going nowhere.
func (s *Screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.term == nil {
		return 0, fmt.Errorf("ghosttyvt: write to a closed screen")
	}
	s.term.VTWrite(p)
	return len(p), nil
}

// ScrollViewport moves the viewport through libghostty scrollback history (negative scrolls
// up into history, positive scrolls down toward the live bottom) (REQ-TUI-014).
func (s *Screen) ScrollViewport(delta int) {
	if delta == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.term == nil {
		return
	}
	if delta < 0 {
		s.scrollOffset += -delta
		if s.scrollOffset > scrollbackLines {
			s.scrollOffset = scrollbackLines
		}
		s.term.ScrollViewportDelta(delta)
		return
	}
	if delta >= s.scrollOffset {
		s.scrollOffset = 0
		s.term.ScrollViewportBottom()
		return
	}
	s.scrollOffset -= delta
	s.term.ScrollViewportDelta(delta)
}

// ScrollBottom snaps the viewport back to the active bottom of the terminal (REQ-TUI-014).
func (s *Screen) ScrollBottom() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.term == nil {
		return
	}
	s.scrollOffset = 0
	s.term.ScrollViewportBottom()
}

// ScrollOffset reports the number of lines currently scrolled up from live bottom (0 = live).
func (s *Screen) ScrollOffset() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scrollOffset
}

// Resize changes what the client draws. Telling the daemon is the caller's job.
func (s *Screen) Resize(size sessdomain.Size) error {
	if err := size.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.term == nil {
		return fmt.Errorf("ghosttyvt: resize a closed screen")
	}
	// Zero pixel dimensions, as the daemon passes: a client's font metrics are not the
	// daemon's business, and a made-up cell size would make a program's size report wrong
	// rather than absent.
	if err := s.term.Resize(size.Cols, size.Rows, 0, 0); err != nil {
		return fmt.Errorf("ghosttyvt: resize to %dx%d: %w", size.Cols, size.Rows, err)
	}
	s.size = size
	return nil
}

// Lines renders the visible screen, one entry per row, preserving ANSI SGR colors and
// text attributes via libghostty's RenderState while keeping plain unstyled rows free of
// escape codes. Every styled row ends with SGR reset (`\x1b[0m`) so color never bleeds
// into adjacent TUI columns.
//
// It returns exactly size.Rows entries, padding with empty strings, so the caller can
// place a pane without counting.
func (s *Screen) Lines() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.term == nil {
		return nil, fmt.Errorf("ghosttyvt: read a closed screen")
	}
	if err := s.state.Update(s.term); err != nil {
		return nil, fmt.Errorf("ghosttyvt: update render state: %w", err)
	}
	if err := s.state.RowIterator(s.rows); err != nil {
		return nil, fmt.Errorf("ghosttyvt: iterate rows: %w", err)
	}

	rows := int(s.size.Rows)
	lines := make([]string, 0, rows)
	for s.rows.Next() {
		line, err := s.renderRow()
		if err != nil {
			return nil, err
		}
		lines = append(lines, line)
	}
	if err := s.state.Clean(); err != nil {
		return nil, fmt.Errorf("ghosttyvt: clean render state: %w", err)
	}

	if len(lines) > rows {
		lines = lines[len(lines)-rows:]
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	return lines, nil
}

type cellStyle struct {
	fg, bg       libghostty.ColorRGB
	hasFg, hasBg bool
	bold         bool
	faint        bool
	italic       bool
	underline    bool
	inverse      bool
	strike       bool
}

func (c cellStyle) isZero() bool { return c == (cellStyle{}) }

func (c cellStyle) sgr() string {
	if c.isZero() {
		return "\x1b[0m"
	}
	var b strings.Builder
	b.WriteString("\x1b[0")
	if c.bold {
		b.WriteString(";1")
	}
	if c.faint {
		b.WriteString(";2")
	}
	if c.italic {
		b.WriteString(";3")
	}
	if c.underline {
		b.WriteString(";4")
	}
	if c.inverse {
		b.WriteString(";7")
	}
	if c.strike {
		b.WriteString(";9")
	}
	if c.hasFg {
		b.WriteString(";38;2;")
		b.WriteString(strconv.Itoa(int(c.fg.R)))
		b.WriteByte(';')
		b.WriteString(strconv.Itoa(int(c.fg.G)))
		b.WriteByte(';')
		b.WriteString(strconv.Itoa(int(c.fg.B)))
	}
	if c.hasBg {
		b.WriteString(";48;2;")
		b.WriteString(strconv.Itoa(int(c.bg.R)))
		b.WriteByte(';')
		b.WriteString(strconv.Itoa(int(c.bg.G)))
		b.WriteByte(';')
		b.WriteString(strconv.Itoa(int(c.bg.B)))
	}
	b.WriteByte('m')
	return b.String()
}

type styledRun struct {
	style cellStyle
	text  string
}

func (s *Screen) renderRow() (string, error) {
	if err := s.rows.Cells(s.cells); err != nil {
		return "", fmt.Errorf("ghosttyvt: read cells: %w", err)
	}
	var (
		runs []styledRun
		text []byte
		cur  cellStyle
		st   libghostty.RenderCellStyle
	)
	flush := func() {
		if len(text) > 0 {
			runs = append(runs, styledRun{style: cur, text: string(text)})
			text = text[:0]
		}
	}
	for s.cells.Next() {
		if raw, err := s.cells.Raw(); err == nil {
			if w, err := raw.Wide(); err == nil && (w == libghostty.CellWideSpacerTail || w == libghostty.CellWideSpacerHead) {
				continue
			}
		}
		if err := s.cells.StyleInto(&st); err != nil {
			return "", fmt.Errorf("ghosttyvt: cell style: %w", err)
		}
		next := cellStyle{
			fg:        st.Foreground,
			bg:        st.Background,
			hasFg:     st.HasForeground,
			hasBg:     st.HasBackground,
			bold:      st.Bold,
			faint:     st.Faint,
			italic:    st.Italic,
			underline: st.Underline,
			inverse:   st.Inverse,
			strike:    st.Strikethrough,
		}
		if next != cur {
			flush()
			cur = next
		}
		n := len(text)
		var err error
		if text, err = s.cells.AppendGraphemes(text); err != nil {
			return "", fmt.Errorf("ghosttyvt: cell text: %w", err)
		}
		if len(text) == n {
			text = append(text, ' ')
		}
	}
	flush()

	// Trim trailing unstyled spaces while preserving styled background fills.
	for len(runs) > 0 {
		last := &runs[len(runs)-1]
		if !last.style.isZero() {
			break
		}
		last.text = strings.TrimRight(last.text, " ")
		if last.text == "" {
			runs = runs[:len(runs)-1]
		} else {
			break
		}
	}
	if len(runs) == 0 {
		return "", nil
	}

	var b strings.Builder
	active := cellStyle{}
	for _, r := range runs {
		if r.style != active {
			b.WriteString(r.style.sgr())
			active = r.style
		}
		b.WriteString(r.text)
	}
	if !active.isZero() {
		b.WriteString("\x1b[0m")
	}
	return b.String(), nil
}

// Reset empties the screen and its scrollback by building a fresh terminal of the same
// size and dropping the old one. libghostty has no clear-everything call, and a
// `CSI 2J CSI 3J` would clear the screen while leaving the terminal's modes, scrolling
// region and tabstops as the previous session left them — a snapshot replayed into that
// is not replayed into an empty emulator.
func (s *Screen) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.term == nil {
		return fmt.Errorf("ghosttyvt: reset a closed screen")
	}

	fresh, err := newTerminal(s.size)
	if err != nil {
		return err
	}
	s.term.Close()
	s.term = fresh
	s.scrollOffset = 0
	return nil
}

// Cursor reports the cursor's cell.
func (s *Screen) Cursor() (x, y uint16, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.term == nil {
		return 0, 0, fmt.Errorf("ghosttyvt: read a closed screen")
	}
	x, err = s.term.CursorX()
	if err != nil {
		return 0, 0, fmt.Errorf("ghosttyvt: cursor x: %w", err)
	}
	y, err = s.term.CursorY()
	if err != nil {
		return 0, 0, fmt.Errorf("ghosttyvt: cursor y: %w", err)
	}
	return x, y, nil
}

// AtPrompt reports whether the cursor is at a semantic prompt or its input (OSC 133). It is
// false on the alternate screen and before any marker, so a caller that types only when it is
// true never types into a program.
func (s *Screen) AtPrompt() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.term == nil {
		return false, fmt.Errorf("ghosttyvt: read a closed screen")
	}
	at, err := s.term.CursorAtPrompt()
	if err != nil {
		return false, fmt.Errorf("ghosttyvt: cursor at prompt: %w", err)
	}
	return at, nil
}

// Close releases the terminal and its render state. Calling it twice is not an error.
func (s *Screen) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.release()
	return nil
}

func (s *Screen) release() {
	if s.cells != nil {
		s.cells.Close()
		s.cells = nil
	}
	if s.rows != nil {
		s.rows.Close()
		s.rows = nil
	}
	if s.state != nil {
		s.state.Close()
		s.state = nil
	}
	if s.term != nil {
		s.term.Close()
		s.term = nil
	}
}
