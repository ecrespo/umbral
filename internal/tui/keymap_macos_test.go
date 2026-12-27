package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

func (f *fakeDaemon) allInputs() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var b strings.Builder
	for _, chunk := range f.input {
		b.Write(chunk)
	}
	return b.String()
}

// TestMacOSKeymapToggleAndLeaderChords_REQ_TUI_002 verifies that macOS-only keybindings avoid
// Mac hardware/OS conflicts (F2 brightness, Ctrl+Space input source, missing Alt / Option dead
// keys) by binding Ctrl+F to toggle Agent/Shell and Ctrl+K as a leader prefix for every
// overlay/action chord, while preserving legacy fallbacks.
func TestMacOSKeymapToggleAndLeaderChords_REQ_TUI_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.m.SetMacKeymap(true)
	h.openSession()

	// 1. Welcome banner and status bar advertise macOS-safe shortcuts (not f2 / alt+m).
	welcome := ansi.Strip(h.m.View().Content)
	if !strings.Contains(welcome, "ctrl+f") || !strings.Contains(welcome, "ctrl+k m") || !strings.Contains(welcome, "ctrl+k p") {
		t.Fatalf("expected macOS shortcuts (ctrl+f, ctrl+k m/p) in welcome banner/status:\n%s", welcome)
	}
	if strings.Contains(welcome, "f2/ctrl+space") || strings.Contains(welcome, "alt+m") {
		t.Fatalf("macOS chrome should not advertise conflicting f2/ctrl+space or alt+m:\n%s", welcome)
	}

	// 2. Ctrl+F toggles Shell -> Agent and Agent -> Shell cleanly.
	h.step(ctrlKey('f'))
	if !h.m.agent.mode || !h.m.agent.open {
		t.Fatal("ctrl+f did not switch into agent mode on macOS")
	}
	agentView := ansi.Strip(h.m.View().Content)
	if !strings.Contains(agentView, "ctrl+f shell") || !strings.Contains(agentView, "ctrl+k ↑/↓ thread") {
		t.Fatalf("expected macOS agent status hints:\n%s", agentView)
	}

	h.step(ctrlKey('f'))
	if h.m.agent.mode {
		t.Fatal("second ctrl+f did not switch back to shell mode on macOS")
	}

	// 3. Ctrl+K enters leader mode with visible CTRL+K badge and cancels cleanly on Esc.
	h.step(ctrlKey('k'))
	if !h.m.macLeader {
		t.Fatal("ctrl+k did not activate macOS leader mode")
	}
	leaderView := ansi.Strip(h.m.View().Content)
	if !strings.Contains(leaderView, "CTRL+K") || !strings.Contains(leaderView, "m models") {
		t.Fatalf("expected visible CTRL+K leader bar:\n%s", leaderView)
	}
	h.step(keyPress(t, "esc"))
	if h.m.macLeader {
		t.Fatal("esc did not cancel macOS leader mode")
	}

	// 4. Every Ctrl+K <letter> chord opens the corresponding overlay from shell mode, and Esc closes it.
	chords := []struct {
		key   tea.KeyPressMsg
		name  string
		check func() bool
	}{
		{tea.KeyPressMsg{Code: 'm', Text: "m"}, "models", func() bool { return h.m.agent.models != nil }},
		{tea.KeyPressMsg{Code: 'p', Text: "p"}, "providers", func() bool { return h.m.agent.providers != nil }},
		{tea.KeyPressMsg{Code: 'e', Text: "e"}, "extensions", func() bool { return h.m.agent.extensions != nil }},
		{tea.KeyPressMsg{Code: 't', Text: "t"}, "traces", func() bool { return h.m.agent.traces != nil }},
		{tea.KeyPressMsg{Code: 'u', Text: "u"}, "usage", func() bool { return h.m.agent.usage != nil }},
		{tea.KeyPressMsg{Code: 'i', Text: "i"}, "about", func() bool { return h.m.agent.about != nil }},
		{tea.KeyPressMsg{Code: 'w', Text: "w"}, "activity", func() bool { return h.m.agent.activity != nil }},
		{tea.KeyPressMsg{Code: 'c', Text: "c"}, "context", func() bool { return h.m.agent.contextUsage != nil }},
		{tea.KeyPressMsg{Code: 'g', Text: "g"}, "agents", func() bool { return h.m.agent.agentsMgr != nil }},
		{tea.KeyPressMsg{Code: 'h', Text: "h"}, "target", func() bool { return h.m.agent.sshTarget != nil }},
		{tea.KeyPressMsg{Code: 'k', Text: "k"}, "palette", func() bool { return h.m.agent.palette != nil }},
	}
	for _, tc := range chords {
		// Return to shell mode before testing each chord.
		if h.m.agent.mode {
			h.step(ctrlKey('f'))
		}
		h.step(ctrlKey('k'))
		h.step(tc.key)
		if !tc.check() {
			t.Fatalf("ctrl+k %s did not open %s overlay on macOS", tc.key.String(), tc.name)
		}
		// Command Palette must also display macOS shortcut labels.
		if tc.name == "palette" {
			h.step(tea.WindowSizeMsg{Width: 160, Height: 40})
			palView := ansi.Strip(h.m.View().Content)
			if !strings.Contains(palView, "ctrl+f") || !strings.Contains(palView, "ctrl+k m") {
				t.Fatalf("command palette did not render macOS shortcut labels:\n%s", palView)
			}
		}
		h.step(keyPress(t, "esc"))
		if tc.check() {
			t.Fatalf("esc did not close %s overlay", tc.name)
		}
	}

	// 5. Ctrl+K Up/Down switches threads in agent mode.
	h.daemon.setThreads(ports.ThreadList{
		WorkspaceID: "w1",
		Threads: []ports.Thread{
			{ID: "thr_1", WorkspaceID: "w1", Title: "first"},
			{ID: "thr_2", WorkspaceID: "w1", Title: "second"},
		},
	})
	if !h.m.agent.mode {
		h.step(ctrlKey('f'))
	}
	h.drain(h.m.loadThreadsCmd(), 0)
	h.step(ctrlKey('k'))
	h.step(keyPress(t, "down"))
	if h.m.agent.threadID != "thr_1" {
		t.Fatalf("after 1st ctrl+k down threadID = %q, want thr_1", h.m.agent.threadID)
	}
	h.step(ctrlKey('k'))
	h.step(keyPress(t, "down"))
	if h.m.agent.threadID != "thr_2" {
		t.Fatalf("after 2nd ctrl+k down threadID = %q, want thr_2", h.m.agent.threadID)
	}
	h.step(ctrlKey('k'))
	h.step(keyPress(t, "up"))
	if h.m.agent.threadID != "thr_1" {
		t.Fatalf("after ctrl+k up threadID = %q, want thr_1", h.m.agent.threadID)
	}

	// 6. Legacy fallbacks (ctrl+space, f2, alt+m) continue to work on macOS.
	h.step(ctrlSpace())
	if h.m.agent.mode {
		t.Fatal("ctrl+space fallback stopped working on macOS")
	}
	h.step(altKey('m'))
	if h.m.agent.models == nil {
		t.Fatal("alt+m fallback stopped working on macOS")
	}
}

// TestNonMacOSKeymapLeavesCtrlFAndCtrlKForShell_REQ_TUI_002 proves that the macOS keymap
// adjustment is strictly macOS-only: on Linux/Windows, ctrl+f and ctrl+k pass straight through
// to the shell PTY and the original f2/ctrl+space and alt+* chrome strings remain unchanged.
func TestNonMacOSKeymapLeavesCtrlFAndCtrlKForShell_REQ_TUI_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.m.SetMacKeymap(false)
	h.openSession()

	welcome := ansi.Strip(h.m.View().Content)
	if !strings.Contains(welcome, "f2/ctrl+space") || !strings.Contains(welcome, "alt+m") || !strings.Contains(welcome, "alt+p") {
		t.Fatalf("expected Linux/Windows shortcuts in welcome banner/status:\n%s", welcome)
	}

	// Ctrl+F and Ctrl+K must reach the PTY untouched (0x06 and 0x0b), not toggle agent or leader.
	h.step(ctrlKey('f'))
	if h.m.agent.mode {
		t.Fatal("ctrl+f must NOT toggle agent mode on Linux/Windows")
	}
	h.step(ctrlKey('k'))
	if h.m.macLeader {
		t.Fatal("ctrl+k must NOT enter macOS leader mode on Linux/Windows")
	}

	got := h.daemon.allInputs()
	if !strings.Contains(got, "\x06") || !strings.Contains(got, "\x0b") {
		t.Fatalf("expected ctrl+f (0x06) and ctrl+k (0x0b) forwarded to shell PTY on non-macOS, got %q", got)
	}
	if n := len([]rune(h.m.agentStatusHint())); n > 100 {
		t.Fatalf("non-macOS agentStatusHint is %d runes (>100): %q", n, h.m.agentStatusHint())
	}
}

// TestOverlaySlashCommandsInAgentChat_REQ_TUI_002 verifies that typing /models, /providers,
// /auth, /mcp, /skills, /traces, or /usage in the agent prompt opens the matching overlay
// instead of sending a prompt to the model.
func TestOverlaySlashCommandsInAgentChat_REQ_TUI_002(t *testing.T) {
	t.Parallel()
	cases := []struct {
		slash string
		check func(*Model) bool
	}{
		{"/models", func(m *Model) bool { return m.agent.models != nil }},
		{"/providers", func(m *Model) bool { return m.agent.providers != nil }},
		{"/auth", func(m *Model) bool { return m.agent.providers != nil }},
		{"/mcp", func(m *Model) bool { return m.agent.extensions != nil }},
		{"/skills", func(m *Model) bool { return m.agent.extensions != nil }},
		{"/extensions", func(m *Model) bool { return m.agent.extensions != nil }},
		{"/traces", func(m *Model) bool { return m.agent.traces != nil }},
		{"/usage", func(m *Model) bool { return m.agent.usage != nil }},
	}
	for _, tc := range cases {
		h := newHarness(t)
		h.openSession()
		h.step(ctrlSpace())
		h.typeText(tc.slash)
		h.step(keyPress(t, "enter"))
		if !tc.check(h.m) {
			t.Fatalf("typing %q in agent chat did not open its overlay", tc.slash)
		}
		_, sent, _, _ := h.daemon.agentCalls()
		if len(sent) != 0 {
			t.Fatalf("typing %q sent %d prompt(s) to daemon, want 0", tc.slash, len(sent))
		}
	}
}
