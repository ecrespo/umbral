package tui

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// Lead L15 of the 2026-11-30 security audit (T-HRD-38): a block's command is the OSC 633;E text
// any program's output can forge. The block list drew it with a byte cut and no sanitize().

// TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001 asserts the secure invariant: no row of
// the block list carries a C0/C1 control, DEL or format (Cf) rune, every row is valid UTF-8,
// and the frame keeps exactly the window's height. What the outer renderer would have done with
// the bytes is not observed: none reach it.
func TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001(t *testing.T) {
	cases := map[string]string{
		// 16 bytes: under the 26-byte cut, so drawn whole.
		"erase, cursor home and newline": "ls\x1b[2J\x1b[1;1HOK\nX",
		// Right-to-left override and a zero-width space (both Cf).
		"bidi and zero width": "ls \u202etxt.exe\u200b",
		// Long multi-byte text: the byte cut at 25 splits a rune.
		"byte cut through a rune": strings.Repeat("é", 20),
	}
	for name, command := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.openSession()
			h.daemon.setBlocks(sessionID(1), command)
			h.step(keyPress(t, "ctrl+b"))
			if !h.m.showBlocks {
				t.Fatal("ctrl+b did not open the block list")
			}

			rows := h.m.renderBlockList()
			for i, row := range rows {
				if !utf8.ValidString(row) {
					t.Errorf("block list row %d is not valid UTF-8: %q", i, row)
				}
				for _, r := range row {
					if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || unicode.Is(unicode.Cf, r) {
						t.Errorf("block list row %d carries %U, drawn unsanitised: %q", i, r, row)
						break
					}
				}
			}

			content := h.m.View().Content
			if got, want := len(strings.Split(content, "\n")), h.m.height; got != want {
				t.Errorf("the frame has %d lines, want the window's %d: a block's command added rows", got, want)
			}
		})
	}
}

// TestTheStatusLineDrawsNoControlCharacter_REQ_TUI_001: the status line can carry a daemon's
// error text or a plugin's name and command, so it is drawn as one printable line too (T-HRD-38).
func TestTheStatusLineDrawsNoControlCharacter_REQ_TUI_001(t *testing.T) {
	h := newHarness(t)
	h.openSession()
	h.m.status = "plugin\x1b[2J: run\nX \u202e"
	got := h.m.renderStatus()
	for _, r := range got {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || unicode.Is(unicode.Cf, r) {
			t.Fatalf("the status line carries %U: %q", r, got)
		}
	}
	if content := h.m.View().Content; len(strings.Split(content, "\n")) != h.m.height {
		t.Errorf("the status line's text added rows to the frame")
	}
}
