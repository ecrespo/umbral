package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

func TestUmbralCodeActivitySwitcher_REQ_TUI_012(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()

	// Seed threads and pane statuses across urgency tiers.
	h.m.agent.threads = []ports.Thread{
		{ID: "thr_done", Title: "Finished refactor", Attention: "done"},
		{ID: "thr_work", Title: "Running tests", Attention: "working"},
		{ID: "thr_blk", Title: "Needs approval", Attention: "blocked"},
		{ID: "thr_idle", Title: "Quiet thread", Attention: "idle"},
	}
	p := h.m.focusedPane()
	p.attentionState = "blocked"
	p.stateSource = "osc:7501"

	// 1. Open Activity Switcher from shell mode via alt+w.
	h.step(tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt})
	if !h.m.ActivityViewOpen() {
		t.Fatal("alt+w did not open Activity Switcher")
	}

	items := h.m.agent.activity.items
	// Expected order: blocked (thr_blk, tab:0:pane:0) -> working (thr_work) -> done (thr_done). Idle omitted.
	if len(items) != 4 {
		t.Fatalf("activity items = %+v, want 4", items)
	}
	if items[0].id != "thr_blk" || items[1].kind != "Pane" || items[2].id != "thr_work" || items[3].id != "thr_done" {
		t.Fatalf("unexpected urgency order: %+v", items)
	}

	rendered := strings.Join(h.m.renderActivityLines(90, 20), "\n")
	if !strings.Contains(rendered, "Activity Switcher") || !strings.Contains(rendered, "⚠ [Thread] Needs approval") {
		t.Fatalf("unexpected activity render:\n%s", rendered)
	}

	// 2. Move down to the Pane entry and press Enter -> jumps to shell mode on that pane & closes overlay.
	h.step(tea.KeyPressMsg{Code: tea.KeyDown})
	h.step(tea.KeyPressMsg{Code: tea.KeyEnter})
	if h.m.ActivityViewOpen() {
		t.Fatal("Enter did not close Activity Switcher")
	}
	if h.m.agent.mode {
		t.Fatal("selecting a Pane from Activity Switcher should return focus to shell mode")
	}

	// 3. Also opens via alt+w and /activity slash command.
	h.step(tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt})
	if !h.m.ActivityViewOpen() {
		t.Fatal("alt+w did not open Activity Switcher")
	}
	h.step(tea.KeyPressMsg{Code: tea.KeyEscape})
	if h.m.ActivityViewOpen() {
		t.Fatal("Esc did not close Activity Switcher")
	}
	h.m.agent.mode = true
	h.m.agent.setInput("/activity")
	h.step(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !h.m.ActivityViewOpen() {
		t.Fatal("/activity did not open Activity Switcher")
	}
}
