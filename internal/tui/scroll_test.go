package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

// TestAgentPanelTranscriptScrollingKeyboardAndWheel_REQ_TUI_001 verifies that long agent
// responses in umbral-code can be scrolled up and down via Ctrl+U/Ctrl+D, PgUp/PgDn,
// Shift+Up/Down, and mouse/trackpad wheel events, with Esc snapping back to the live bottom
// before closing the panel.
func TestAgentPanelTranscriptScrollingKeyboardAndWheel_REQ_TUI_001(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.m.SetMacKeymap(true)
	h.openSession()

	// Default MouseMode must be None so native terminal click-and-drag text selection and
	// Cmd+C / Ctrl+Shift+C copy always work out of the box; /mouse opts into wheel capture.
	if got := h.m.View().MouseMode; got != tea.MouseModeNone {
		t.Fatalf("default View().MouseMode = %v, want MouseModeNone for native text selection", got)
	}

	h.step(ctrlKey('f'))
	h.typeText("/mouse")
	h.step(keyPress(t, "enter"))
	if got := h.m.View().MouseMode; got != tea.MouseModeCellMotion {
		t.Fatalf("after /mouse ON View().MouseMode = %v, want MouseModeCellMotion", got)
	}
	h.typeText("/mouse")
	h.step(keyPress(t, "enter"))
	if got := h.m.View().MouseMode; got != tea.MouseModeNone {
		t.Fatalf("after /mouse OFF View().MouseMode = %v, want MouseModeNone", got)
	}
	h.typeText("explain gatekeeper")
	h.step(keyPress(t, "enter"))

	var longReply strings.Builder
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&longReply, "LINE-%02d: detailed Gatekeeper explanation item %d\n", i, i)
	}
	h.event(ports.Event{Kind: ports.EventThreadDelta, ThreadID: "thr_fake", Text: longReply.String()})
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", TurnID: "trn_1", StopReason: "end_turn"})

	// 1. Default view stays pinned to the bottom (LINE-60 visible, LINE-01 clipped above).
	bottomView := ansi.Strip(h.m.View().Content)
	if !strings.Contains(bottomView, "LINE-60") {
		t.Fatalf("expected bottom tail LINE-60 visible by default:\n%s", bottomView)
	}
	if strings.Contains(bottomView, "LINE-01") {
		t.Fatalf("expected LINE-01 to be above viewport before scrolling:\n%s", bottomView)
	}

	// 2. Ctrl+U / PgUp scrolls up to reveal earlier lines and displays scroll indicator.
	for range 12 {
		h.step(ctrlKey('u'))
	}
	topView := ansi.Strip(h.m.View().Content)
	if !strings.Contains(topView, "LINE-01") {
		t.Fatalf("expected LINE-01 visible after scrolling up with ctrl+u:\n%s", topView)
	}
	if !strings.Contains(topView, "scrolled up") {
		t.Fatalf("expected scroll-up indicator banner when scrolled above bottom:\n%s", topView)
	}

	// 3. Ctrl+D scrolls back down toward the bottom.
	h.step(ctrlKey('d'))
	if h.m.agent.scrollOffset == 0 {
		t.Fatal("single ctrl+d jumped all the way to bottom instead of stepping down")
	}

	// 4. First Esc while scrolled up snaps back to live bottom without closing the panel.
	h.step(keyPress(t, "esc"))
	if !h.m.agent.open || !h.m.agent.mode {
		t.Fatal("first esc while scrolled up should snap to bottom, not close agent panel")
	}
	if h.m.agent.scrollOffset != 0 {
		t.Fatalf("scrollOffset after esc = %d, want 0", h.m.agent.scrollOffset)
	}

	// 5. Mouse/trackpad wheel up over the agent panel scrolls up; wheel down returns to bottom.
	agentX := h.m.width - 2
	h.step(tea.MouseWheelMsg{Button: tea.MouseWheelUp, X: agentX, Y: 10})
	if h.m.agent.scrollOffset == 0 {
		t.Fatal("MouseWheelUp over agent panel did not scroll up")
	}
	h.step(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: agentX, Y: 10})
	if h.m.agent.scrollOffset != 0 {
		t.Fatalf("MouseWheelDown did not return scrollOffset to 0, got %d", h.m.agent.scrollOffset)
	}

	// 6. PgUp scrolls up and sending a new message resets scroll back to live bottom.
	h.step(tea.KeyPressMsg{Code: tea.KeyPgUp})
	if h.m.agent.scrollOffset == 0 {
		t.Fatal("PgUp did not scroll agent transcript up")
	}
	h.typeText("follow up")
	h.step(keyPress(t, "enter"))
	if h.m.agent.scrollOffset != 0 {
		t.Fatalf("sending a prompt left scrollOffset = %d, want 0", h.m.agent.scrollOffset)
	}

	// 7. Markdown bullets ("- item") and CLI flags ("--wait") are NOT styled red like diff removals.
	styled := styleAgentRows([]string{"- **Commit**: abc", "--wait", "-removedLine"}, 40)
	if strings.Contains(styled[0], fgRed) {
		t.Fatalf("markdown bullet should not be styled red: %q", styled[0])
	}
	if strings.Contains(styled[1], fgRed) {
		t.Fatalf("CLI flag line should not be styled red: %q", styled[1])
	}
	if !strings.Contains(styled[2], fgRed) {
		t.Fatalf("unified diff removal should still be styled red: %q", styled[2])
	}
}
