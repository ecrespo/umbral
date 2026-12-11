package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

func TestUmbralCodeCommandPalette_REQ_TUI_010(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()
	h.m.agent.skills = []ports.Skill{{Name: "go-audit", Enabled: true}}
	h.m.agent.threads = []ports.Thread{{ID: "thr_1", Title: "Fix OSC parser", Attention: "working"}}

	// 1. Open palette from shell mode with alt+k.
	h.step(tea.KeyPressMsg{Code: 'k', Mod: tea.ModAlt})
	if !h.m.PaletteOpen() {
		t.Fatal("alt+k did not open Command Palette")
	}

	rendered := strings.Join(h.m.renderPaletteLines(80, 30), "\n")
	if !strings.Contains(rendered, "Command Palette") || !strings.Contains(rendered, "/compact") || !strings.Contains(rendered, "/skill go-audit") {
		t.Fatalf("palette render missing expected items:\n%s", rendered)
	}

	// 2. Fuzzy filter to "/about" and press Enter to open About overlay.
	for _, r := range "about" {
		h.step(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if len(h.m.agent.palette.filtered) == 0 || !strings.Contains(h.m.agent.palette.filtered[0].title, "/about") {
		t.Fatalf("filtered palette = %+v, want /about first", h.m.agent.palette.filtered)
	}
	h.step(tea.KeyPressMsg{Code: tea.KeyEnter})
	if h.m.PaletteOpen() {
		t.Fatal("palette should close after executing item")
	}
	if !h.m.AboutViewOpen() {
		t.Fatal("executing /about from palette did not open About overlay")
	}

	// Close About overlay, then open palette via /palette slash command.
	h.step(tea.KeyPressMsg{Code: tea.KeyEscape})
	h.m.agent.setInput("/palette")
	h.step(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !h.m.PaletteOpen() {
		t.Fatal("/palette did not open Command Palette")
	}
	h.step(tea.KeyPressMsg{Code: tea.KeyEscape})
	if h.m.PaletteOpen() {
		t.Fatal("Esc did not close Command Palette")
	}
}

func TestUmbralCodeBlockAttachAndOSCBadges_REQ_TUI_011(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.openSession()
	h.m.width = 100

	p := h.m.focusedPane()
	if p == nil {
		t.Fatal("expected focused pane")
	}
	exitOK := 0
	exitFail := 1
	p.blocks = []sessdomain.Block{
		{ID: "blk_ok", Command: "git status", ExitCode: &exitOK},
		{ID: "blk_fail", Command: "go test ./...", ExitCode: &exitFail},
	}

	// 1. Pressing alt+f attaches the latest failed block (@block:blk_fail) into agent composer.
	h.step(tea.KeyPressMsg{Code: 'f', Mod: tea.ModAlt})
	if !h.m.agent.open || !h.m.agent.mode {
		t.Fatal("alt+f must open agent panel in agent mode")
	}
	if got := string(h.m.agent.input); got != "@block:blk_fail " {
		t.Fatalf("agent input = %q, want %q", got, "@block:blk_fail ")
	}

	// 2. Receiving pane.updated with OSC 7501 attention state & OSC 9;4 progress renders badges in top tab strip.
	h.m.applyPaneStatus(ports.Event{
		Kind:            ports.EventPaneUpdated,
		PaneID:          "w1:p1",
		SessionID:       p.sessionID,
		AttentionState:  "working",
		StateSource:     "osc:7501",
		ProgressState:   "normal",
		ProgressPercent: 73,
	})
	bar := h.m.renderStyledTabBar()
	if !strings.Contains(bar, "●") || !strings.Contains(bar, "73%") {
		t.Fatalf("tab bar missing OSC 7501/9;4 badges: %q", bar)
	}

	// 3. Receiving pane.state_changed with blocked updates the icon to ⚠.
	h.m.applyPaneStatus(ports.Event{
		Kind:           ports.EventPaneStateChanged,
		PaneID:         "w1:p1",
		AttentionState: "blocked",
		StateSource:    "osc:7501",
	})
	bar2 := h.m.renderStyledTabBar()
	if !strings.Contains(bar2, "⚠") {
		t.Fatalf("tab bar missing blocked icon ⚠: %q", bar2)
	}
}
