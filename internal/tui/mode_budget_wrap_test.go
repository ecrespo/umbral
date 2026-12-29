package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

func (f *fakeDaemon) CreateThreadWithOptions(ctx context.Context, cwd, workspaceID, model, mode string) (string, error) {
	f.mu.Lock()
	f.createdModes = append(f.createdModes, mode)
	f.mu.Unlock()
	return f.CreateThreadWithModel(ctx, cwd, workspaceID, model)
}

func (f *fakeDaemon) SetThreadMode(_ context.Context, threadID, mode string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updatedModes = append(f.updatedModes, threadID+":"+mode)
	return nil
}

func (f *fakeDaemon) SetThreadBudget(_ context.Context, threadID string, budgetTokens int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updatedBudgets = append(f.updatedBudgets, budgetUpdate{threadID: threadID, tokens: budgetTokens})
	return nil
}

func (f *fakeDaemon) ForkThread(_ context.Context, threadID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forkedFrom = append(f.forkedFrom, threadID)
	return "thr_forked_1", nil
}

// TestMultilineApprovalSummaryStaysInsideAgentColumn_REQ_TUI_001 verifies that multiline
// approval summaries (such as multi-line python3 -c commands) are split into wrapped rows
// without embedded newlines so they never bleed into the left shell pane.
func TestMultilineApprovalSummaryStaysInsideAgentColumn_REQ_TUI_001(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.openSession()

	h.event(ports.Event{
		Kind:     ports.EventApprovalRequested,
		ThreadID: "thr_fake",
		Approval: ports.Approval{
			ID:       "apr_ml",
			ThreadID: "thr_fake",
			Tool:     "run_command",
			Risk:     "Exec",
			Summary:  "python3 -c \"import pathlib\nfor d in ['src', 'tests']:\n    print(d)\"",
		},
	})

	rows := h.m.renderAgentPanel(24)
	for i, row := range rows {
		if strings.ContainsAny(row, "\r\n") {
			t.Fatalf("agent panel row %d contains embedded newline (causes left-pane column bleed): %q", i, row)
		}
	}

	view := h.m.View().Content
	lines := strings.Split(strings.TrimSuffix(view, "\n"), "\n")
	if len(lines) != h.m.height {
		t.Fatalf("rendered frame height = %d, want %d (multiline approval broke column layout)", len(lines), h.m.height)
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w > h.m.width {
			t.Errorf("line %d visual width = %d > %d: %q", i, w, h.m.width, ansi.Strip(line))
		}
	}
}

// TestThreadPermissionModeSwitchingAndAutoEdit_REQ_TUI_002 verifies that umbral-code supports
// switching permission mode (normal / auto-edit / ask) via SetDefaultMode, /auto, /mode,
// Shift+Tab, and Ctrl+K o (macOS) / Alt+O, shows the active mode in the agent header, and
// persists it on new and existing threads via thread.create / thread.update.
func TestThreadPermissionModeSwitchingAndAutoEdit_REQ_TUI_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.m.SetMacKeymap(true)
	h.openSession()

	// 1. Default interactive mode starts as "auto-edit" (in-repo WriteFS allowed, Exec/Network still ask).
	if got := h.m.SelectedMode(); got != "auto-edit" {
		t.Fatalf("initial mode = %q, want auto-edit", got)
	}

	// 2. /mode normal switches to normal and /auto switches back to auto-edit without sending to the model.
	h.step(ctrlKey('f'))
	h.typeText("/mode normal")
	h.step(keyPress(t, "enter"))
	if got := h.m.SelectedMode(); got != "normal" {
		t.Fatalf("after /mode normal mode = %q, want normal", got)
	}
	h.typeText("/auto")
	h.step(keyPress(t, "enter"))
	if got := h.m.SelectedMode(); got != "auto-edit" {
		t.Fatalf("after /auto mode = %q, want auto-edit", got)
	}
	if view := ansi.Strip(h.m.View().Content); !strings.Contains(view, "auto-edit") {
		t.Fatalf("expected auto-edit badge in agent panel header:\n%s", view)
	}

	// 3. Sending a first message creates the thread with mode="auto-edit".
	h.typeText("inspect repo")
	h.step(keyPress(t, "enter"))
	h.daemon.mu.Lock()
	createdModes := append([]string(nil), h.daemon.createdModes...)
	h.daemon.mu.Unlock()
	if len(createdModes) != 1 || createdModes[0] != "auto-edit" {
		t.Fatalf("createdModes = %v, want [auto-edit]", createdModes)
	}

	// 4. Shift+Tab cycles mode on the active thread (auto-edit -> ask -> normal -> auto-edit)
	// and calls SetThreadMode on the daemon.
	h.step(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if got := h.m.SelectedMode(); got != "ask" {
		t.Fatalf("after 1st shift+tab mode = %q, want ask", got)
	}
	h.step(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if got := h.m.SelectedMode(); got != "normal" {
		t.Fatalf("after 2nd shift+tab mode = %q, want normal", got)
	}
	// Ctrl+K o on macOS cycles mode too (normal -> auto-edit).
	h.step(ctrlKey('k'))
	h.step(tea.KeyPressMsg{Code: 'o', Text: "o"})
	if got := h.m.SelectedMode(); got != "auto-edit" {
		t.Fatalf("after ctrl+k o mode = %q, want auto-edit", got)
	}

	h.daemon.mu.Lock()
	updatedModes := append([]string(nil), h.daemon.updatedModes...)
	h.daemon.mu.Unlock()
	wantUpdates := []string{"thr_fake:ask", "thr_fake:normal", "thr_fake:auto-edit"}
	if strings.Join(updatedModes, ",") != strings.Join(wantUpdates, ",") {
		t.Fatalf("updatedModes = %v, want %v", updatedModes, wantUpdates)
	}
}

// TestBudgetExhaustionHintAndSlashBudgetFork_REQ_TUI_002 verifies that when a turn stops with
// stop_reason="budget", umbral-code explains clearly that the token budget was reached before
// the final answer and lets the user extend the budget (/budget +200k) or fork (/fork).
func TestBudgetExhaustionHintAndSlashBudgetFork_REQ_TUI_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.openSession()

	h.daemon.setThreads(ports.ThreadList{
		WorkspaceID: "w1",
		Threads: []ports.Thread{
			{ID: "thr_fake", WorkspaceID: "w1", Mode: "auto-edit", BudgetTokens: 200000, TokensUsed: 205000},
		},
	})
	h.step(ctrlSpace())
	h.drain(h.m.loadThreadsCmd(), 0)
	h.typeText("analyze everything")
	h.step(keyPress(t, "enter"))

	// Turn hits budget before writing final answer.
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", TurnID: "trn_b1", StopReason: "budget"})
	plain := ansi.Strip(h.m.View().Content)
	if !strings.Contains(plain, "/budget") || !strings.Contains(plain, "/fork") {
		t.Fatalf("expected actionable /budget and /fork guidance after budget stop:\n%s", plain)
	}

	// /budget +200k raises thread budget from 200000 to 400000 via SetThreadBudget.
	h.typeText("/budget +200k")
	h.step(keyPress(t, "enter"))
	h.daemon.mu.Lock()
	budgets := append([]budgetUpdate(nil), h.daemon.updatedBudgets...)
	h.daemon.mu.Unlock()
	if len(budgets) != 1 || budgets[0].threadID != "thr_fake" || budgets[0].tokens != 400000 {
		t.Fatalf("updatedBudgets = %+v, want [{thr_fake 400000}]", budgets)
	}

	// /fork forks thr_fake and switches to the fresh child thread.
	h.typeText("/fork")
	h.step(keyPress(t, "enter"))
	if h.m.agent.threadID != "thr_forked_1" {
		t.Fatalf("after /fork threadID = %q, want thr_forked_1", h.m.agent.threadID)
	}
}
