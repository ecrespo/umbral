package ghosttyvt

import (
	"fmt"
	"strings"
	"testing"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

func newScreen(t *testing.T, cols, rows uint16) *Screen {
	t.Helper()
	s, err := New(sessdomain.Size{Cols: cols, Rows: rows})
	if err != nil {
		t.Fatalf("New(%dx%d): %v", cols, rows, err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s.(*Screen)
}

// TestLinesAlwaysReportsTheWholeScreen is the contract a pane is placed on: exactly
// size.Rows entries, whatever is on screen. A renderer that returned only the non-empty
// rows would make every pane the height of its content, and two panes in a split would
// overlap the moment one of them scrolled.
func TestLinesAlwaysReportsTheWholeScreen(t *testing.T) {
	t.Parallel()

	s := newScreen(t, 40, 10)
	if _, err := s.Write([]byte("one\r\ntwo\r\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}

	lines, err := s.Lines()
	if err != nil {
		t.Fatalf("Lines: %v", err)
	}
	if len(lines) != 10 {
		t.Fatalf("Lines returned %d rows, want 10 whatever is on screen", len(lines))
	}
	if strings.TrimSpace(lines[0]) != "one" || strings.TrimSpace(lines[1]) != "two" {
		t.Errorf("the first two rows are %q and %q, want one and two", lines[0], lines[1])
	}
	for i, l := range lines[2:] {
		if strings.TrimSpace(l) != "" {
			t.Errorf("row %d should be blank, got %q", i+2, l)
		}
	}
}

// TestLinesShowsTheScreenAndNotTheScrollback covers the other half: once more has been
// written than fits, a pane shows the bottom. Returning the scrollback too would make
// Lines grow without bound and place a pane's first row somewhere in the session's past.
func TestLinesShowsTheScreenAndNotTheScrollback(t *testing.T) {
	t.Parallel()

	s := newScreen(t, 40, 5)
	var b strings.Builder
	for i := 1; i <= 20; i++ {
		b.WriteString("line")
		b.WriteString(string(rune('0' + i%10)))
		b.WriteString("\r\n")
	}
	if _, err := s.Write([]byte(b.String())); err != nil {
		t.Fatalf("Write: %v", err)
	}

	lines, err := s.Lines()
	if err != nil {
		t.Fatalf("Lines: %v", err)
	}
	if len(lines) != 5 {
		t.Fatalf("Lines returned %d rows, want 5", len(lines))
	}
	// The 20th line was written last, so it is the one above the final blank row.
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "line0") {
		t.Errorf("the visible screen does not hold the last line written: %q", joined)
	}
	if strings.Contains(joined, "line1\n") && strings.Contains(joined, "line2\n") {
		t.Errorf("the visible screen still holds scrolled-off lines: %q", joined)
	}
}

// TestSnapshotBytesReproduceTheScreen_REQ_TERM_004 is the property the whole subscribe
// flow depends on: what `session.subscribe` returns is replayable VT, and this renderer
// is what replays it. If the client could not reproduce the daemon's screen from those
// bytes, reconnecting would show something other than what is running.
func TestSnapshotBytesReproduceTheScreen_REQ_TERM_004(t *testing.T) {
	t.Parallel()

	// The bytes a daemon snapshot is made of: positioning, styles, text.
	const snapshot = "\x1b[H\x1b[2J\x1b[1;31mred bold\x1b[0m\r\nplain\r\n\x1b[3;7H"

	first := newScreen(t, 40, 8)
	if _, err := first.Write([]byte(snapshot)); err != nil {
		t.Fatalf("Write: %v", err)
	}
	want, err := first.Lines()
	if err != nil {
		t.Fatalf("Lines: %v", err)
	}
	wantX, wantY, err := first.Cursor()
	if err != nil {
		t.Fatalf("Cursor: %v", err)
	}

	second := newScreen(t, 40, 8)
	if _, err := second.Write([]byte(snapshot)); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got, err := second.Lines()
	if err != nil {
		t.Fatalf("Lines: %v", err)
	}
	gotX, gotY, err := second.Cursor()
	if err != nil {
		t.Fatalf("Cursor: %v", err)
	}

	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("replaying the same bytes produced a different screen:\n%q\nvs\n%q", got, want)
	}
	if gotX != wantX || gotY != wantY {
		t.Errorf("cursor = (%d,%d), want (%d,%d): a client would place it wrong after reconnecting",
			gotX, gotY, wantX, wantY)
	}
	// The cursor was put at row 3, column 7 by the snapshot, one-based on the wire and
	// zero-based in the cell coordinates the API reports.
	if wantX != 6 || wantY != 2 {
		t.Errorf("cursor = (%d,%d), want (6,2) for `CSI 3;7H`", wantX, wantY)
	}
}

// TestResizeReflowsRatherThanTruncating checks the case a split makes routine: a pane
// changes width when its neighbour appears. The screen has to follow, or the client draws
// a pane at one size while holding text laid out for another.
func TestResizeReflowsRatherThanTruncating(t *testing.T) {
	t.Parallel()

	s := newScreen(t, 40, 6)
	if _, err := s.Write([]byte("abcdefghij\r\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := s.Resize(sessdomain.Size{Cols: 20, Rows: 5}); err != nil {
		t.Fatalf("Resize: %v", err)
	}

	lines, err := s.Lines()
	if err != nil {
		t.Fatalf("Lines: %v", err)
	}
	if len(lines) != 5 {
		t.Errorf("Lines returned %d rows after resizing to 5, want 5", len(lines))
	}
	for i, l := range lines {
		if len([]rune(l)) > 20 {
			t.Errorf("row %d is %d cells wide after resizing to 20: %q", i, len([]rune(l)), l)
		}
	}
}

// TestAClosedScreenFailsRatherThanCrashing: the TUI closes a screen when its pane goes
// away, and a stray render afterwards must be an error, not a use-after-free in cgo.
func TestAClosedScreenFailsRatherThanCrashing(t *testing.T) {
	t.Parallel()

	s, err := New(sessdomain.Size{Cols: 20, Rows: 5})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Errorf("closing twice is an error: %v", err)
	}

	if _, err := s.Write([]byte("x")); err == nil {
		t.Error("writing to a closed screen was accepted")
	}
	if _, err := s.Lines(); err == nil {
		t.Error("rendering a closed screen was accepted")
	}
	if _, _, err := s.Cursor(); err == nil {
		t.Error("reading the cursor of a closed screen was accepted")
	}
	// A valid size, so the error can only come from the screen being closed. An invalid
	// one would be rejected by Size.Validate before the closed check ever ran, and the
	// assertion would pass without proving anything.
	if err := s.Resize(sessdomain.Size{Cols: 20, Rows: 5}); err == nil {
		t.Error("resizing a closed screen was accepted")
	}
}

// TestAtPromptFollowsTheShellsMarkers_REQ_PLG_002: a plugin key types only at a prompt, and
// the prompt is what the shell's OSC 133 markers say. Before any marker, while a command runs
// and on the alternate screen the answer is no (delta `2026-10-plugins`, decision 8).
func TestAtPromptFollowsTheShellsMarkers_REQ_PLG_002(t *testing.T) {
	t.Parallel()
	s := newScreen(t, 40, 10)
	at := func() bool {
		t.Helper()
		got, err := s.AtPrompt()
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if _, _ = s.Write([]byte("no markers yet ")); at() {
		t.Error("a screen with no OSC 133 marker reported a prompt")
	}
	if _, _ = s.Write([]byte("\r\n\x1b]133;A\x07$ \x1b]133;B\x07")); !at() {
		t.Error("the cursor after a prompt marker is not at a prompt")
	}
	if _, _ = s.Write([]byte("\x1b[?1049h")); at() {
		t.Error("the alternate screen reported a prompt")
	}
	if _, _ = s.Write([]byte("\x1b[?1049l\r\n\x1b]133;C\x07running\r\n")); at() {
		t.Error("a running command's output reported a prompt")
	}
}

// TestLinesPreservesANSIColorsAndWideChars_REQ_TUI_001 verifies that the TUI VT screen
// preserves truecolor/SGR styles per cell, resets styles at line end so color never bleeds
// into adjacent panes, keeps plain lines free of unnecessary escapes, and skips wide-char
// spacer cells.
func TestLinesPreservesANSIColorsAndWideChars_REQ_TUI_001(t *testing.T) {
	t.Parallel()
	s := newScreen(t, 40, 6)
	if _, err := s.Write([]byte("\x1b[1;38;2;255;198;90;48;2;30;26;82mhi 🐍\x1b[0m\r\nplain\r\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	lines, err := s.Lines()
	if err != nil {
		t.Fatalf("Lines: %v", err)
	}
	if !strings.Contains(lines[0], "\x1b[") || !strings.Contains(lines[0], "38;2;255;198;90") || !strings.Contains(lines[0], "48;2;30;26;82") {
		t.Fatalf("row 0 lost ANSI truecolor styles: %q", lines[0])
	}
	if !strings.Contains(lines[0], "hi 🐍") {
		t.Fatalf("row 0 lost wide grapheme: %q", lines[0])
	}
	if !strings.HasSuffix(lines[0], "\x1b[0m") {
		t.Fatalf("styled row 0 did not reset SGR at end: %q", lines[0])
	}
	if lines[1] != "plain" {
		t.Fatalf("plain row 1 = %q, want %q with no stray escapes", lines[1], "plain")
	}
}

// TestScreenScrollViewportShowsHistoryAndSnapsToBottom_REQ_TUI_014 verifies that
// ghosttyvt.Screen exposes real libghostty scrollback history via ScrollViewport and
// returns cleanly to the live bottom via ScrollBottom.
func TestScreenScrollViewportShowsHistoryAndSnapsToBottom_REQ_TUI_014(t *testing.T) {
	t.Parallel()
	s := newScreen(t, 40, 5)
	for i := 1; i <= 20; i++ {
		if _, err := fmt.Fprintf(s, "hist-line-%02d\r\n", i); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}
	var sc ports.ScrollableScreen = s
	sc.ScrollViewport(-10)
	if sc.ScrollOffset() != 10 {
		t.Fatalf("ScrollOffset = %d, want 10", sc.ScrollOffset())
	}
	scrolled, err := s.Lines()
	if err != nil {
		t.Fatalf("Lines(scrolled): %v", err)
	}
	joined := strings.Join(scrolled, "\n")
	if !strings.Contains(joined, "hist-line-07") && !strings.Contains(joined, "hist-line-08") {
		t.Fatalf("scrolled viewport did not reveal earlier history:\n%s", joined)
	}
	sc.ScrollBottom()
	if sc.ScrollOffset() != 0 {
		t.Fatalf("ScrollOffset after ScrollBottom = %d, want 0", sc.ScrollOffset())
	}
	bottom, err := s.Lines()
	if err != nil {
		t.Fatalf("Lines(bottom): %v", err)
	}
	if !strings.Contains(strings.Join(bottom, "\n"), "hist-line-20") {
		t.Fatalf("bottom viewport did not return to live tail:\n%s", strings.Join(bottom, "\n"))
	}
}
