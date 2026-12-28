package tui

import (
	"bytes"
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

func (f *fakeDaemon) Models(_ context.Context, _ bool) ([]ports.ModelInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ports.ModelInfo(nil), f.modelsList...), nil
}

func (f *fakeDaemon) DefaultModel(_ context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.defaultModel, nil
}

func (f *fakeDaemon) CreateThreadWithModel(ctx context.Context, cwd, workspaceID, model string) (string, error) {
	f.mu.Lock()
	f.createdModels = append(f.createdModels, model)
	f.mu.Unlock()
	return f.CreateThread(ctx, cwd, workspaceID)
}

func (f *fakeDaemon) SetThreadModel(_ context.Context, _, model string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updatedModels = append(f.updatedModels, model)
	return nil
}

// TestWelcomeBannerRendersUmbralLogoAndDismissesOnFirstCommand_REQ_TUI_001 verifies under
// DD-044 (REQ-TUI-014) that umbral-code renders both the permanent 2-line fixed top header
// and the startup 6-line Umbral Code logo card (host OS, cwd, model, shortcuts), and that
// pressing Enter dismisses the startup card to reclaim rows while keeping the fixed 2-line
// header permanently anchored.
func TestWelcomeBannerRendersUmbralLogoAndDismissesOnFirstCommand_REQ_TUI_001(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.openSession()

	v := h.m.View()
	plain := ansi.Strip(v.Content)
	for _, want := range []string{"Umbral Code", ">_", "SHELL", "AGENT", "SETUP", "cwd:", "model:", "▀▀▀▀"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("expected %q in startup header + welcome logo card:\n%s", want, plain)
		}
	}
	rows := strings.Split(strings.TrimSuffix(v.Content, "\n"), "\n")
	if len(rows) != h.m.height {
		t.Fatalf("frame height = %d, want %d", len(rows), h.m.height)
	}
	for i, r := range rows {
		if w := ansi.StringWidth(r); w > h.m.width {
			t.Errorf("row %d visual width = %d > %d: %q", i, w, h.m.width, r)
		}
	}

	rowsBefore := h.screen.size.Rows
	// Pressing Enter in shell dismisses the 6-line welcome card while keeping the fixed header.
	h.step(keyPress(t, "enter"))
	if h.m.showWelcome {
		t.Fatal("welcome logo card stayed open after pressing enter in shell")
	}
	if h.screen.size.Rows <= rowsBefore {
		t.Fatalf("expected pane rows to grow after welcome card dismissed: before=%d after=%d", rowsBefore, h.screen.size.Rows)
	}
	afterPlain := ansi.Strip(h.m.View().Content)
	if !strings.Contains(afterPlain, "Umbral Code") || !strings.Contains(afterPlain, "SHELL") {
		t.Fatalf("persistent fixed header disappeared after enter:\n%s", afterPlain)
	}
}

// TestUmbralCodeBranding_REQ_TUI_009 verifies that the interactive terminal client brands its
// window title, welcome banner, and /about overlay as "Umbral Code" (DD-034).
func TestUmbralCodeBranding_REQ_TUI_009(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.openSession()

	v := h.m.View()
	if !strings.HasPrefix(v.WindowTitle, "Umbral Code") {
		t.Fatalf("WindowTitle = %q, want prefix \"Umbral Code\"", v.WindowTitle)
	}
	if plain := ansi.Strip(v.Content); !strings.Contains(plain, "Umbral Code") {
		t.Fatalf("welcome banner missing Umbral Code branding:\n%s", plain)
	}

	// Open /about overlay and verify heading carries Umbral Code.
	h.step(ctrlSpace())
	h.m.openAboutView()
	aboutView := ansi.Strip(h.m.View().Content)
	if !strings.Contains(aboutView, "About Umbral Code") {
		t.Fatalf("About overlay missing Umbral Code heading:\n%s", aboutView)
	}
}

// TestViewExposesRealCursorAndWindowTitle_REQ_TUI_001 verifies that View() sets a hardware
// cursor at the focused pane's cell (offset by tab bar + welcome banner) and sets WindowTitle.
func TestViewExposesRealCursorAndWindowTitle_REQ_TUI_001(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.openSession()

	v := h.m.View()
	if v.Cursor == nil {
		t.Fatal("expected non-nil View().Cursor in shell mode")
	}
	wantY := h.m.headerHeight() + h.m.welcomeHeight()
	if v.Cursor.Y != wantY {
		t.Fatalf("cursor Y = %d, want %d (persistent header + startup welcome card)", v.Cursor.Y, wantY)
	}
	if !strings.Contains(v.WindowTitle, "Umbral") || !strings.Contains(v.WindowTitle, "/work") {
		t.Fatalf("unexpected WindowTitle = %q", v.WindowTitle)
	}

	// Switching to full-screen AGENT mode places the cursor right after "> " at column 2.
	h.step(ctrlSpace())
	va := h.m.View()
	if va.Cursor == nil {
		t.Fatal("expected non-nil View().Cursor in agent mode")
	}
	if va.Cursor.X != 2 {
		t.Fatalf("agent mode cursor X = %d, want 2 (after \"> \" prompt in full-screen agent mode)", va.Cursor.X)
	}
}

// TestShellPasteForwardsBracketedPasteToFocusedPane_REQ_TUI_001 verifies that pasting in shell
// mode forwards bracketed paste bytes to the focused pane's PTY instead of dropping them.
func TestShellPasteForwardsBracketedPasteToFocusedPane_REQ_TUI_001(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()

	h.step(tea.PasteMsg{Content: "mkdir -p /tmp/qa-f1-tui && cd /tmp/qa-f1-tui"})
	ins := h.daemon.inputs()
	if len(ins) == 0 {
		t.Fatal("shell paste forwarded nothing to the daemon")
	}
	want := []byte("\x1b[200~mkdir -p /tmp/qa-f1-tui && cd /tmp/qa-f1-tui\x1b[201~")
	if !bytes.Equal(ins[len(ins)-1], want) {
		t.Fatalf("pasted bytes = %q, want %q", ins[len(ins)-1], want)
	}
}

// TestJoinColumnsAlignsWideEmojisAndANSIWithDivider_REQ_TUI_001 verifies visual-width column
// alignment with wide emojis and ANSI SGR sequences, separated by a crisp vertical divider.
func TestJoinColumnsAlignsWideEmojisAndANSIWithDivider_REQ_TUI_001(t *testing.T) {
	t.Parallel()
	col1 := []string{"\x1b[38;2;255;198;90m🐍 base\x1b[0m", "plain"}
	col2 := []string{"right-1", "right-2"}
	out := joinStyledColumns([][]string{col1, col2}, []int{12, 10}, 2, -1)
	rows := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	for i, r := range rows {
		if !strings.Contains(r, "│") {
			t.Errorf("row %d missing vertical divider │: %q", i, r)
		}
		if w := ansi.StringWidth(r); w > 23 {
			t.Errorf("row %d visual width = %d > 23: %q", i, w, r)
		}
	}
}

// TestModelPickerSwitchesProviderAndModel_REQ_AGT_010 verifies that `alt+m` opens the
// Provider → Model picker directly from shell mode, filters models by provider with
// left/right arrows, selects a new provider/model with Enter, updates the top chrome and
// status, and applies the chosen model to newly created or active threads.
func TestModelPickerSwitchesProviderAndModel_REQ_AGT_010(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.daemon.defaultModel = "ollama/gpt-oss:20b"
	h.daemon.modelsList = []ports.ModelInfo{
		{ID: "ollama/gpt-oss:20b", Provider: "ollama", Local: true, Health: "ok", ContextWindow: 131072},
		{ID: "gemini/gemini-2.5-flash", Provider: "gemini", Local: false, Health: "ok", ContextWindow: 1048576},
		{ID: "gemini/gemini-2.5-pro", Provider: "gemini", Local: false, Health: "ok", ContextWindow: 1048576},
	}
	h.openSession()

	// Welcome banner shows OS info and the routed default provider/model.
	h.step(h.m.loadDefaultModelCmd()())
	welcomePlain := ansi.Strip(h.m.View().Content)
	if !strings.Contains(welcomePlain, "ollama") || !strings.Contains(welcomePlain, "gpt-oss:20b") {
		t.Fatalf("expected default provider/model in welcome banner:\n%s", welcomePlain)
	}

	// Open model picker directly from shell mode via alt+m.
	h.step(altKey('m'))
	if !h.m.ModelsViewOpen() {
		t.Fatal("alt+m did not open models picker")
	}
	pickerPlain := ansi.Strip(h.m.View().Content)
	if !strings.Contains(pickerPlain, "[all]") || !strings.Contains(pickerPlain, "gemini") || !strings.Contains(pickerPlain, "ollama") {
		t.Fatalf("expected provider tabs in models picker:\n%s", pickerPlain)
	}

	// Switch provider tab right -> [gemini], move down to gemini-2.5-pro, press Enter.
	h.step(keyPress(t, "right"))
	h.step(keyPress(t, "down"))
	h.step(keyPress(t, "enter"))
	if h.m.ModelsViewOpen() {
		t.Fatal("enter did not close models picker")
	}
	if got := h.m.SelectedModel(); got != "gemini/gemini-2.5-pro" {
		t.Fatalf("SelectedModel = %q, want gemini/gemini-2.5-pro", got)
	}
	if !strings.Contains(ansi.Strip(h.m.View().Content), "gemini/gemini-2.5-pro") {
		t.Fatalf("expected selected model in top chrome:\n%s", ansi.Strip(h.m.View().Content))
	}

	// Switch to AGENT mode and send a prompt -> creates the thread with gemini/gemini-2.5-pro!
	h.step(ctrlSpace())
	h.typeText("hello gemini")
	h.step(keyPress(t, "enter"))
	h.daemon.mu.Lock()
	created := append([]string(nil), h.daemon.createdModels...)
	h.daemon.mu.Unlock()
	if len(created) != 1 || created[0] != "gemini/gemini-2.5-pro" {
		t.Fatalf("createdModels = %v, want [gemini/gemini-2.5-pro]", created)
	}

	// Switching models while a thread already exists updates the thread via thread.update!
	h.step(altKey('m'))
	h.step(keyPress(t, "right")) // [gemini] (cursor starts on active gemini-2.5-pro)
	h.step(keyPress(t, "up"))    // move up to gemini/gemini-2.5-flash
	h.step(keyPress(t, "enter")) // select gemini/gemini-2.5-flash
	h.daemon.mu.Lock()
	updated := append([]string(nil), h.daemon.updatedModels...)
	h.daemon.mu.Unlock()
	if len(updated) != 1 || updated[0] != "gemini/gemini-2.5-flash" {
		t.Fatalf("updatedModels = %v, want [gemini/gemini-2.5-flash]", updated)
	}
}

// TestF2AndCtrlAtToggleAgentMode_REQ_TUI_002 verifies that f2 and ctrl+@ reliably toggle
// between shell mode and agent mode both when opening the panel and when the panel is already
// open on screen (fallback for terminals/input-methods that swallow ctrl+space).
func TestF2AndCtrlAtToggleAgentMode_REQ_TUI_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()

	f2 := tea.KeyPressMsg{Code: tea.KeyF2}
	ctrlAt := tea.KeyPressMsg{Code: '@', Mod: tea.ModCtrl}

	h.step(f2)
	if !h.m.AgentMode() || !h.m.AgentPanelOpen() {
		t.Fatal("f2 did not open agent mode from shell")
	}
	h.step(f2)
	if h.m.AgentMode() || h.m.AgentPanelOpen() {
		t.Fatal("f2 did not return cleanly to full-screen shell mode")
	}
	h.step(f2)
	if !h.m.AgentMode() || !h.m.AgentPanelOpen() {
		t.Fatal("f2 did not return from shell back into full-screen agent mode")
	}
	h.step(ctrlAt)
	if h.m.AgentMode() {
		t.Fatal("ctrl+@ did not toggle back to shell mode")
	}
}

// TestAgentPromptHistoryUpDownAndThreadSwitch_REQ_TUI_002 verifies readline-style prompt
// history navigation with up/down arrows (preserving unsent drafts and allowing re-send)
// while keeping alt+up/alt+down for thread switching.
func TestAgentPromptHistoryUpDownAndThreadSwitch_REQ_TUI_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.daemon.setThreads(ports.ThreadList{WorkspaceID: "w1", Threads: []ports.Thread{
		{ID: "thr_fake", WorkspaceID: "w1", Attention: "idle", State: "idle"},
		{ID: "thr_other", WorkspaceID: "w1", Attention: "idle", State: "idle"},
	}})
	h.openSession()
	h.step(ctrlSpace())

	h.typeText("first question")
	h.step(keyPress(t, "enter"))
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", StopReason: "end_turn"})

	h.typeText("second question")
	h.step(keyPress(t, "enter"))
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", StopReason: "end_turn"})

	// Type an unsent draft, then walk back through prompt history with up/down.
	h.typeText("wip draft")
	h.step(keyPress(t, "up"))
	if got := h.m.AgentInput(); got != "second question" {
		t.Fatalf("after 1st up: input = %q, want %q", got, "second question")
	}
	h.step(keyPress(t, "up"))
	if got := h.m.AgentInput(); got != "first question" {
		t.Fatalf("after 2nd up: input = %q, want %q", got, "first question")
	}
	h.step(keyPress(t, "down"))
	if got := h.m.AgentInput(); got != "second question" {
		t.Fatalf("after 1st down: input = %q, want %q", got, "second question")
	}
	h.step(keyPress(t, "down"))
	if got := h.m.AgentInput(); got != "wip draft" {
		t.Fatalf("after 2nd down: input = %q, want restored draft %q", got, "wip draft")
	}

	// Recall and re-send the previous question.
	h.step(keyPress(t, "up"))
	h.step(keyPress(t, "enter"))
	_, sent, _, _ := h.daemon.agentCalls()
	if len(sent) != 3 || sent[2].text != "second question" {
		t.Fatalf("sent = %+v, want 3rd message to re-send %q", sent, "second question")
	}
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", StopReason: "end_turn"})

	// alt+down switches threads even when prompt history exists.
	h.step(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModAlt})
	if got := h.m.agent.threadID; got != "thr_other" {
		t.Fatalf("alt+down threadID = %q, want thr_other", got)
	}
}

// TestAgentInputCursorEditLeftRightHomeEndDelete_REQ_TUI_002 verifies inline prompt editing
// in agent mode with left/right arrows, home/end, backspace, delete, and mid-line insertion.
func TestAgentInputCursorEditLeftRightHomeEndDelete_REQ_TUI_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.openSession()
	h.step(ctrlSpace())

	h.typeText("helo world")
	// Move left 6 positions (between 'e' and 'l' -> actually after "hel", before "o world" = 7? "helo world" len=10; 10-7=3 -> after "hel").
	for range 7 {
		h.step(keyPress(t, "left"))
	}
	h.typeText("l") // "hello world"
	if got := h.m.AgentInput(); got != "hello world" {
		t.Fatalf("after mid-line insert: input = %q, want %q", got, "hello world")
	}

	// Home + delete removes 'h', then type 'H'.
	h.step(tea.KeyPressMsg{Code: tea.KeyHome})
	h.step(tea.KeyPressMsg{Code: tea.KeyDelete})
	h.typeText("H")
	if got := h.m.AgentInput(); got != "Hello world" {
		t.Fatalf("after home+delete+H: input = %q, want %q", got, "Hello world")
	}

	// End + type '!' appends at the end.
	h.step(tea.KeyPressMsg{Code: tea.KeyEnd})
	h.typeText("!")
	if got := h.m.AgentInput(); got != "Hello world!" {
		t.Fatalf("after end+!: input = %q, want %q", got, "Hello world!")
	}

	// Left + backspace deletes 'd' before '!'.
	h.step(keyPress(t, "left"))
	h.step(keyPress(t, "backspace"))
	if got := h.m.AgentInput(); got != "Hello worl!" {
		t.Fatalf("after left+backspace: input = %q, want %q", got, "Hello worl!")
	}

	// Verify hardware cursor tracks the mid-line cursor position (not stuck at end).
	vMid := h.m.View()
	h.step(keyPress(t, "right"))
	vEnd := h.m.View()
	if vMid.Cursor == nil || vEnd.Cursor == nil || vEnd.Cursor.X != vMid.Cursor.X+1 {
		t.Fatalf("hardware cursor did not advance with right arrow: mid=%+v end=%+v", vMid.Cursor, vEnd.Cursor)
	}
}
