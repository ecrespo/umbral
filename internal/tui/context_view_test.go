package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

type fakeContextInspectorDaemon struct {
	*fakeDaemon
	res    ports.ContextUsage
	called int
}

func (f *fakeContextInspectorDaemon) InspectThreadContext(_ context.Context, threadID string) (ports.ContextUsage, error) {
	f.called++
	out := f.res
	if out.ThreadID == "" {
		out.ThreadID = threadID
	}
	return out, nil
}

func TestUmbralCodeContextUsageOverlay_REQ_CTX_008(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()

	fd := &fakeContextInspectorDaemon{
		fakeDaemon: h.daemon,
		res: ports.ContextUsage{
			ThreadID:           "thr_ctx",
			Model:              "google/gemini-2.5-pro",
			WindowTokens:       1_000_000,
			UsedTokens:         60_500,
			FreeTokens:         939_500,
			UsedPercent:        6.1,
			AutoCompactTokens:  64_000,
			AutoCompactPercent: 6.4,
			Categories: []ports.ContextCategory{
				{Key: "user_messages", Label: "User messages", Tokens: 483, Percent: 0.0},
				{Key: "agent_responses", Label: "Agent responses", Tokens: 13_000, Percent: 1.3},
				{Key: "tool_calls", Label: "Tool calls", Tokens: 11_800, Percent: 1.2},
				{Key: "system_prompt", Label: "System prompt", Tokens: 4_200, Percent: 0.4},
				{Key: "skills", Label: "Skills", Tokens: 19_200, Percent: 1.9},
				{Key: "mcp_tools", Label: "MCP tools", Tokens: 252, Percent: 0.0},
				{Key: "free_space", Label: "Free space", Tokens: 939_500, Percent: 94.0},
			},
			SkillFiles: []ports.ContextFileEntry{
				{Kind: "skill", Name: "umbral-core-guide", Path: "builtin:umbral/umbral-core-guide/SKILL.md", Tokens: 22},
			},
			SystemFiles: []ports.ContextFileEntry{
				{Kind: "rules", Name: "AGENTS.md", Path: "/repo/AGENTS.md", Detail: "1-23 lines", Tokens: 420, Lines: 23},
			},
			WorkspaceFiles: []ports.ContextFileEntry{
				{Kind: "folder", Name: "books", Path: "/home/ernesto/books", Detail: "RW", Tokens: 48},
			},
		},
	}
	h.m.daemon = fd
	h.m.agent.threadID = "thr_ctx"
	h.m.agent.mode = true
	h.m.agent.open = true

	// 1. Trigger via `/context` slash command.
	h.m.agent.input = []rune("/context")
	h.m.agent.cursor = len(h.m.agent.input)
	cmd := h.m.sendInput()
	if !h.m.ContextUsageOpen() {
		t.Fatal("/context did not open Context Usage overlay")
	}
	if cmd == nil {
		t.Fatal("expected async inspectContextCmd")
	}
	h.step(cmd())
	if fd.called != 1 {
		t.Fatalf("InspectThreadContext calls = %d, want 1", fd.called)
	}

	// 2. Render wide view and verify visual grid, categories, auto-compact, and file lists.
	rendered := strings.Join(h.m.renderContextUsageLines(120, 30), "\n")
	for _, want := range []string{
		"Context Usage",
		"●",
		"□",
		"google/gemini-2.5-pro",
		"60.5k/1.0M tokens (6.1%)",
		"Token usage by category",
		"User messages: 483 tokens",
		"Agent responses: 13.0k tokens",
		"Tool calls: 11.8k tokens",
		"Skill files · /skill",
		"builtin:umbral/umbral-core-guide/SKILL.md: 22 tokens",
		"System files · auto-loaded",
		"/repo/AGENTS.md: 420 tokens (1-23 lines)",
		"Workspace files · attached",
		"/home/ernesto/books [RW]: 48 tokens",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered Context Usage missing %q:\n%s", want, rendered)
		}
	}

	// 3. Esc closes overlay, Alt+C reopens it.
	h.step(tea.KeyPressMsg{Code: tea.KeyEscape})
	if h.m.ContextUsageOpen() {
		t.Fatal("Esc did not close Context Usage overlay")
	}
	h.step(tea.KeyPressMsg{Code: 'c', Mod: tea.ModAlt})
	if !h.m.ContextUsageOpen() {
		t.Fatal("Alt+C did not open Context Usage overlay")
	}
}
