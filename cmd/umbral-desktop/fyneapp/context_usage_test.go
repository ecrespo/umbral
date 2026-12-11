package fyneapp_test

import (
	"encoding/json"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestDesktopContextUsageModal_REQ_CTX_008(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	win := app.NewWindow("test")

	var inspectedID string
	var sendCalled bool
	sample := desktop.ContextUsageView{
		ThreadID:           "thr_ctx",
		Model:              "google/gemini-2.5-pro",
		WindowTokens:       1_000_000,
		UsedTokens:         60_500,
		FreeTokens:         939_500,
		UsedPercent:        6.1,
		AutoCompactTokens:  64_000,
		AutoCompactPercent: 6.4,
		Categories: []desktop.ContextCategoryView{
			{Key: "user_messages", Label: "User messages", Tokens: 483, Percent: 0.0},
			{Key: "agent_responses", Label: "Agent responses", Tokens: 13_000, Percent: 1.3},
			{Key: "tool_calls", Label: "Tool calls", Tokens: 11_800, Percent: 1.2},
			{Key: "skills", Label: "Skills", Tokens: 19_200, Percent: 1.9},
			{Key: "free_space", Label: "Free space", Tokens: 939_500, Percent: 94.0},
		},
		SkillFiles: []desktop.ContextFileEntryView{
			{Kind: "skill", Name: "umbral-core-guide", Path: "builtin:umbral/umbral-core-guide/SKILL.md", Tokens: 22},
		},
		SystemFiles: []desktop.ContextFileEntryView{
			{Kind: "rules", Name: "AGENTS.md", Path: "/repo/AGENTS.md", Detail: "1-23 lines", Tokens: 420, Lines: 23},
		},
	}

	b := &fakeBridge{
		handlers: map[string]func(json.RawMessage) (json.RawMessage, error){
			"thread.get": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{"id":"thr_ctx","workspace_id":"w1","title":"ctx","state":"idle","attention_state":"idle","mode":"normal","cwd":"/repo","messages":[]}`), nil
			},
			"thread.focus": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			},
			"thread.send": func(json.RawMessage) (json.RawMessage, error) {
				sendCalled = true
				return json.RawMessage(`{}`), nil
			},
		},
		threadContextFn: func(threadID string) (desktop.ContextUsageView, error) {
			inspectedID = threadID
			return sample, nil
		},
	}

	tv := fyneapp.NewThreadsView(b, fyneapp.NewStatusBar("test"))
	tv.SetWindow(win)
	if err := tv.OpenThread("thr_ctx"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	// 1. `/context` intercepts slash command and calls ThreadContext without thread.send.
	if err := tv.SendPrompt("/context"); err != nil {
		t.Fatalf("SendPrompt(/context): %v", err)
	}
	if sendCalled {
		t.Fatal("thread.send must not be called for /context")
	}
	if inspectedID != "thr_ctx" {
		t.Fatalf("ThreadContext got %q, want thr_ctx", inspectedID)
	}

	// 2. Verify proportional dot grid cells include used categories and free_space squares.
	cells := fyneapp.ComputeContextGridCells(sample.Categories, sample.WindowTokens, 300)
	if len(cells) != 300 {
		t.Fatalf("grid cells = %d, want 300", len(cells))
	}
	counts := map[string]int{}
	for _, k := range cells {
		counts[k]++
	}
	for _, key := range []string{"user_messages", "agent_responses", "tool_calls", "skills", "free_space"} {
		if counts[key] == 0 {
			t.Fatalf("expected >=1 cell for %q, got counts %+v", key, counts)
		}
	}

	// 3. Build visual widget content and verify summary renders cleanly without panicking.
	content := fyneapp.BuildContextUsageContent(sample, func() {}, func() {})
	if content == nil {
		t.Fatal("BuildContextUsageContent returned nil")
	}
	summary := fyneapp.FormatContextUsageSummary(sample)
	if !strings.Contains(summary, "google/gemini-2.5-pro") || !strings.Contains(summary, "User messages") {
		t.Fatalf("unexpected summary:\n%s", summary)
	}
}
