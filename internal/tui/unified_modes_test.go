package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

type scrollableFakeScreen struct {
	fakeScreen
	offset int
}

func (s *scrollableFakeScreen) ScrollViewport(delta int) {
	if delta < 0 {
		s.offset += -delta
	} else if delta >= s.offset {
		s.offset = 0
	} else {
		s.offset -= delta
	}
}

func (s *scrollableFakeScreen) ScrollBottom()     { s.offset = 0 }
func (s *scrollableFakeScreen) ScrollOffset() int { return s.offset }

type cwdRecordingDaemon struct {
	*fakeDaemon
	createdCWDs []string
}

func (d *cwdRecordingDaemon) CreateSessionInCWD(ctx context.Context, size sessdomain.Size, cwd string) (sessdomain.Session, error) {
	d.mu.Lock()
	d.createdCWDs = append(d.createdCWDs, cwd)
	d.mu.Unlock()
	sess, err := d.CreateSession(ctx, size)
	if err != nil {
		return sess, err
	}
	if cwd != "" {
		sess.CWD = cwd
	}
	return sess, nil
}

// TestUmbralCodeUnifiedModesCWDHeaderScrollAndMouseCopyPaste_REQ_TUI_014 verifies DD-044:
//  1. Launch CWD is passed through SessionCWDCreator into session.create and inherited by tabs.
//  2. SHELL, AGENT, and SETUP render full-width in the same terminal without side-by-side split.
//  3. Persistent 2-line top header remains visible and clamped to m.width x m.height across modes.
//  4. Shell scrollback works via mouse wheel and Shift+PgUp/PgDn and snaps back on input/Esc.
//  5. Left-drag selection copies plain text to clipboard, right/middle-click pastes, and header
//     clicks switch between SHELL, AGENT, and SETUP directly.
func TestUmbralCodeUnifiedModesCWDHeaderScrollAndMouseCopyPaste_REQ_TUI_014(t *testing.T) {
	t.Parallel()

	d := &cwdRecordingDaemon{fakeDaemon: newFakeDaemon()}
	var screens []*scrollableFakeScreen
	m := New(d, func(size sessdomain.Size) (ports.Screen, error) {
		sc := &scrollableFakeScreen{fakeScreen: fakeScreen{size: size}}
		screens = append(screens, sc)
		return sc, nil
	})
	m.SetRichChrome(true)
	m.SetStartCWD("/home/ernesto/PycharmProjects/vigia-eew")

	var copied string
	m.clipboardWrite = func(s string) error {
		copied = s
		return nil
	}
	m.clipboardRead = func() (string, error) {
		return "echo pasted-cmd", nil
	}

	drain := func(cmd tea.Cmd) {
		var walk func(c tea.Cmd, depth int)
		walk = func(c tea.Cmd, depth int) {
			if c == nil || depth > 8 {
				return
			}
			msg := c()
			if msg == nil {
				return
			}
			if batch, ok := msg.(tea.BatchMsg); ok {
				for _, sub := range batch {
					walk(sub, depth+1)
				}
				return
			}
			_, next := m.Update(msg)
			walk(next, depth+1)
		}
		walk(cmd, 0)
	}
	step := func(msg tea.Msg) {
		_, cmd := m.Update(msg)
		drain(cmd)
	}

	step(tea.WindowSizeMsg{Width: 100, Height: 26})
	drain(m.openTabCmd())

	// 1. Launch CWD inherited by session.create and shown in the persistent fixed header.
	d.mu.Lock()
	cwds := append([]string(nil), d.createdCWDs...)
	d.mu.Unlock()
	if len(cwds) != 1 || cwds[0] != "/home/ernesto/PycharmProjects/vigia-eew" {
		t.Fatalf("createdCWDs = %v, want [/home/ernesto/PycharmProjects/vigia-eew]", cwds)
	}
	if len(screens) != 1 {
		t.Fatalf("expected 1 screen, got %d", len(screens))
	}
	_, _ = screens[0].Write([]byte("hello umbral scrollback line\n"))

	shellView := m.View()
	shellPlain := ansi.Strip(shellView.Content)
	for _, want := range []string{"Umbral Code", "SHELL", "AGENT", "SETUP", "vigia-eew", "▀▀▀▀", "model:"} {
		if !strings.Contains(shellPlain, want) {
			t.Fatalf("startup header + welcome logo card missing %q:\n%s", want, shellPlain)
		}
	}
	shellRows := strings.Split(strings.TrimSuffix(shellView.Content, "\n"), "\n")
	if len(shellRows) != 26 {
		t.Fatalf("shell frame height = %d, want 26", len(shellRows))
	}
	for i, r := range shellRows {
		if w := ansi.StringWidth(r); w > 100 {
			t.Errorf("shell row %d width = %d > 100: %q", i, w, r)
		}
	}

	// 2. Full-screen SHELL <-> AGENT <-> SETUP switching without shrinking the shell pane.
	colsBefore := screens[0].size.Cols
	step(ctrlSpace())
	if m.ActiveMode() != modeNameAgent {
		t.Fatalf("ActiveMode after ctrl+space = %q, want agent", m.ActiveMode())
	}
	if screens[0].size.Cols != colsBefore {
		t.Fatalf("shell pane shrank from %d to %d cols in agent mode", colsBefore, screens[0].size.Cols)
	}
	if m.agentPanelWidth() != 100 {
		t.Fatalf("agentPanelWidth = %d, want full width 100", m.agentPanelWidth())
	}

	// Open SETUP mode via F3 and switch sections with Alt+2 (Providers) and header clicks.
	step(tea.KeyPressMsg{Code: tea.KeyF3})
	if m.ActiveMode() != modeNameSetup {
		t.Fatalf("ActiveMode after F3 = %q, want setup", m.ActiveMode())
	}
	setupPlain := ansi.Strip(m.View().Content)
	for _, want := range []string{"[1] Settings", "[2] Providers", "[3] Models", "Umbral Code"} {
		if !strings.Contains(setupPlain, want) {
			t.Fatalf("SETUP view missing %q:\n%s", want, setupPlain)
		}
	}
	step(tea.KeyPressMsg{Code: '2', Mod: tea.ModAlt})
	if !m.ProvidersViewOpen() {
		t.Fatal("Alt+2 in SETUP mode did not switch to Providers tab")
	}

	// Click [SHELL] pill in Row 0 of the fixed header to return to SHELL.
	var shellBtnX int
	for _, reg := range m.headerClickRegions() {
		if reg.kind == clickModeShell {
			shellBtnX = reg.x0 + 1
			break
		}
	}
	step(tea.MouseClickMsg{X: shellBtnX, Y: 0, Button: tea.MouseLeft})
	if m.ActiveMode() != modeNameShell {
		t.Fatalf("clicking [SHELL] pill gave ActiveMode = %q, want shell", m.ActiveMode())
	}

	// 3. Shell scrollback via mouse wheel and Shift+PgUp, snapping back on Esc.
	step(tea.MouseWheelMsg{X: 10, Y: 5, Button: tea.MouseWheelUp})
	if screens[0].ScrollOffset() == 0 {
		t.Fatal("MouseWheelUp in SHELL did not scroll shell scrollback")
	}
	step(keyPress(t, "esc"))
	if screens[0].ScrollOffset() != 0 {
		t.Fatalf("Esc while scrolled up in SHELL left offset = %d, want 0", screens[0].ScrollOffset())
	}
	step(tea.KeyPressMsg{Code: tea.KeyPgUp, Mod: tea.ModShift})
	if screens[0].ScrollOffset() == 0 {
		t.Fatal("Shift+PgUp in SHELL did not scroll shell scrollback")
	}
	step(tea.KeyPressMsg{Code: tea.KeyPgDown, Mod: tea.ModShift})
	if screens[0].ScrollOffset() != 0 {
		t.Fatalf("Shift+PgDown did not return shell scrollback to bottom: %d", screens[0].ScrollOffset())
	}

	// 4. Left-drag selection copies text to clipboard, right-click pastes into shell PTY.
	bodyRow := m.headerHeight() // first line of body contains "hello umbral scrollback line"
	step(tea.MouseClickMsg{X: 0, Y: bodyRow, Button: tea.MouseLeft})
	step(tea.MouseMotionMsg{X: 11, Y: bodyRow, Button: tea.MouseLeft})
	step(tea.MouseReleaseMsg{X: 11, Y: bodyRow, Button: tea.MouseLeft})
	if copied != "hello umbral" {
		t.Fatalf("drag-selected copied text = %q, want %q", copied, "hello umbral")
	}

	beforeInputs := len(d.inputs())
	step(tea.MouseClickMsg{X: 5, Y: bodyRow, Button: tea.MouseRight})
	inputs := d.inputs()
	if len(inputs) <= beforeInputs || !strings.Contains(string(inputs[len(inputs)-1]), "echo pasted-cmd") {
		t.Fatalf("right-click paste did not send clipboard text to shell: %q", inputs)
	}

	// 5. Right-click paste also works in AGENT mode (into agent input).
	step(ctrlSpace())
	step(tea.MouseClickMsg{X: 5, Y: bodyRow, Button: tea.MouseRight})
	if got := m.AgentInput(); got != "echo pasted-cmd" {
		t.Fatalf("right-click paste in AGENT mode gave input %q, want %q", got, "echo pasted-cmd")
	}
}

// TestLiveSubagentVisibilityActivityClickAndApprovals_REQ_TUI_014 verifies that spawned
// subagents trigger an immediate thread-list refresh, show arg summaries on delegate_subagent
// calls, group child rows directly under their parent with live tool activity and approval
// badges, and allow clicking any child subagent row to inspect its live transcript.
func TestLiveSubagentVisibilityActivityClickAndApprovals_REQ_TUI_014(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.openSession()
	h.step(ctrlSpace())

	h.daemon.setThreads(ports.ThreadList{
		WorkspaceID: "w1",
		Threads: []ports.Thread{
			{ID: "thr_parent", WorkspaceID: "w1", Attention: "working", State: "running", Title: "Audit repo"},
			{ID: "thr_older", WorkspaceID: "w1", Attention: "done", State: "idle", Title: "Old task"},
			{ID: "thr_sub1", WorkspaceID: "w1", ParentThreadID: "thr_parent", Attention: "working", State: "running", Title: "@explorer: commits"},
			{ID: "thr_sub2", WorkspaceID: "w1", ParentThreadID: "thr_parent", Attention: "blocked", State: "awaiting_approval", Title: "@security: deps"},
		},
	})

	// Parent spawns delegate_subagent -> triggers immediate thread relist and renders ArgSummary.
	h.step(h.m.switchTo("thr_parent"))
	h.event(ports.Event{
		Kind:       ports.EventToolCall,
		ThreadID:   "thr_parent",
		ToolCallID: "tc_1",
		Tool:       "delegate_subagent",
		Status:     "running",
		ArgSummary: "@explorer: Analiza commits y estructura",
	})
	// Subagent 1 runs a read_file tool; Subagent 2 requests an approval.
	h.event(ports.Event{
		Kind:       ports.EventToolCall,
		ThreadID:   "thr_sub1",
		ToolCallID: "tc_sub1",
		Tool:       "read_file",
		Status:     "running",
		ArgSummary: "pyproject.toml",
	})
	h.event(ports.Event{
		Kind:     ports.EventApprovalRequested,
		ThreadID: "thr_sub2",
		Approval: ports.Approval{
			ID:       "apr_sub2",
			ThreadID: "thr_sub2",
			Tool:     "run_command",
			Risk:     "Exec",
			Summary:  "uv pip list --outdated",
		},
	})

	// Children must be grouped directly underneath thr_parent (before thr_older).
	shown := h.m.shownThreads()
	if len(shown) < 3 || shown[0].ID != "thr_parent" || shown[1].ID != "thr_sub1" || shown[2].ID != "thr_sub2" {
		t.Fatalf("unexpected grouped thread order: %+v", shown)
	}

	view := ansi.Strip(h.m.View().Content)
	for _, want := range []string{
		"delegate_subagent (@explorer: Analiza commits y estructura): running",
		"↳ thr_sub1",
		"read_file (pyproject.toml)",
		"↳ thr_sub2",
		"⚠ 1 approval",
		"approve run_command (Exec): uv pip list --outdated · thr_sub2",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("AGENT view missing %q:\n%s", want, view)
		}
	}

	// Clicking the thr_sub1 child row switches directly into thr_sub1's live transcript.
	startRow := h.m.headerHeight() + h.m.welcomeHeight() + 1 + len(h.m.extensionLines(h.m.agentPanelWidth()))
	sub1RowY := startRow + 1 // row 0 is thr_parent, row 1 is thr_sub1
	h.step(tea.MouseClickMsg{X: 5, Y: sub1RowY, Button: tea.MouseLeft})
	if h.m.agent.threadID != "thr_sub1" {
		t.Fatalf("clicking child subagent row selected %q, want thr_sub1", h.m.agent.threadID)
	}
	subView := ansi.Strip(h.m.View().Content)
	if !strings.Contains(subView, "read_file (pyproject.toml): running") {
		t.Fatalf("child subagent transcript missing live tool call:\n%s", subView)
	}
}

type blockOutputDaemon struct {
	*fakeDaemon
	outputs map[string]string
}

func (d *blockOutputDaemon) BlockOutput(_ context.Context, blockID string) (string, error) {
	return d.outputs[blockID], nil
}

// TestTokenBudgetPercentageCommandOutputAndScopedApprovals_REQ_TUI_014 verifies:
// 1. Live token/budget percentage appears in the AGENT header, top header, and proactive >=75% banner.
// 2. run_command displays running watch hint, inline ResultSummary, and /output via BlockGetter.
// 3. Approving an approval for another thread appends the note to that thread, not the selected idle one.
// 4. threadHistoryLoaded deduplicates an optimistic user prompt already echoed by /fork.
func TestTokenBudgetPercentageCommandOutputAndScopedApprovals_REQ_TUI_014(t *testing.T) {
	t.Parallel()

	d := &blockOutputDaemon{
		fakeDaemon: newFakeDaemon(),
		outputs:    map[string]string{"blk_pytest": "tests/test_a.py ......\n556 passed, 28 deselected in 4.21s\n"},
	}
	d.setThreads(ports.ThreadList{
		WorkspaceID: "w1",
		Threads: []ports.Thread{
			{ID: "thr_main", WorkspaceID: "w1", Attention: "working", State: "running", TokensUsed: 156_000, BudgetTokens: 200_000, Title: "Main"},
			{ID: "thr_idle", WorkspaceID: "w1", Attention: "idle", State: "idle", TokensUsed: 10_000, BudgetTokens: 200_000, Title: "Idle"},
		},
	})
	m := New(d, func(size sessdomain.Size) (ports.Screen, error) {
		return &fakeScreen{size: size}, nil
	})
	m.SetRichChrome(true)
	drain := func(cmd tea.Cmd) {
		var walk func(c tea.Cmd, depth int)
		walk = func(c tea.Cmd, depth int) {
			if c == nil || depth > 8 {
				return
			}
			msg := c()
			if msg == nil {
				return
			}
			if batch, ok := msg.(tea.BatchMsg); ok {
				for _, sub := range batch {
					walk(sub, depth+1)
				}
				return
			}
			_, next := m.Update(msg)
			walk(next, depth+1)
		}
		walk(cmd, 0)
	}
	step := func(msg tea.Msg) {
		_, cmd := m.Update(msg)
		drain(cmd)
	}
	step(tea.WindowSizeMsg{Width: 120, Height: 30})
	drain(m.openTabCmd())
	drain(m.loadThreadsCmd())
	step(ctrlSpace())
	drain(m.switchTo("thr_main"))

	// 1. Token usage & proactive >=75% compact banner visible in AGENT mode.
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"156k / 200k tok (78%)", "78% tok", "⚠ Budget at 78%", "/compact"} {
		if !strings.Contains(view, want) {
			t.Fatalf("AGENT view missing token/budget indicator %q:\n%s", want, view)
		}
	}

	// 2. run_command running watch hint -> ok ResultSummary -> /output block inspection.
	drain(m.applyAgentEvent(ports.Event{
		Kind: ports.EventToolCall, ThreadID: "thr_main", ToolCallID: "tc_1",
		Tool: "run_command", Status: "pending", ArgSummary: "uv run pytest -q",
	}))
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "running… (ctrl+] watch live)") {
		t.Fatalf("pending run_command missing live watch hint:\n%s", v)
	}
	drain(m.applyAgentEvent(ports.Event{
		Kind: ports.EventToolCall, ThreadID: "thr_main", ToolCallID: "tc_1",
		Tool: "run_command", Status: "ok", ArgSummary: "uv run pytest -q",
		ResultSummary: "exit 0 · 556 passed, 28 deselected in 4.21s", BlockID: "blk_pytest",
	}))
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "exit 0 · 556 passed, 28 deselected in 4.21s") {
		t.Fatalf("completed run_command missing inline ResultSummary:\n%s", v)
	}
	for _, r := range "/output" {
		step(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	step(keyPress(t, "enter"))
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "output (blk_pytest):") || !strings.Contains(v, "tests/test_a.py") {
		t.Fatalf("/output did not render block output:\n%s", v)
	}

	// 3. Approving an approval for thr_main while viewing thr_idle appends the note to thr_main, not thr_idle.
	drain(m.switchTo("thr_idle"))
	drain(m.applyAgentEvent(ports.Event{
		Kind: ports.EventApprovalRequested, ThreadID: "thr_main",
		Approval: ports.Approval{ID: "apr_m", ThreadID: "thr_main", Tool: "run_command", Summary: "git status"},
	}))
	step(ctrlKey('y'))
	if v := ansi.Strip(m.View().Content); strings.Contains(v, "approved run_command git status") {
		t.Fatalf("approval for thr_main polluted unrelated thr_idle transcript:\n%s", v)
	}
	drain(m.switchTo("thr_main"))
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "approved run_command git status") {
		t.Fatalf("approval note missing from owning thr_main transcript:\n%s", v)
	}

	// 4. threadHistoryLoaded deduplicates overlapping optimistic user prompt on forked thread.
	m.agent.threadView = threadView{entries: []entry{{kind: entryUser, text: "haz commit y push"}}}
	m.threadHistoryLoaded(threadHistoryLoadedMsg{
		threadID: "thr_main",
		messages: []ports.ThreadMessage{{Role: "user", Content: "haz commit y push"}},
	})
	count := 0
	for _, e := range m.agent.entries {
		if e.kind == entryUser && e.text == "haz commit y push" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("duplicate user prompt count = %d, want 1", count)
	}
}

// TestPerRepositoryModelPreferencePersistsAcrossRestarts_REQ_TUI_014 verifies that
// selecting a model in one repository persists in the local XDG state file (without
// writing inside the repo), restores automatically on restart (including from a nested
// subdirectory), and stays isolated per repository.
func TestPerRepositoryModelPreferencePersistsAcrossRestarts_REQ_TUI_014(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	prefsPath := filepath.Join(tmp, "state", "tui_repo_models.json")
	repoA := filepath.Join(tmp, "repo-a")
	repoASub := filepath.Join(repoA, "src", "pkg")
	repoB := filepath.Join(tmp, "repo-b")
	for _, dir := range []string{filepath.Join(repoA, ".git"), repoASub, filepath.Join(repoB, ".git")} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}

	// First run in repo-a selects gemini/gemini-4-hydrogen via Enter in Alt+M with NO active thread yet.
	d1 := newFakeDaemon()
	m1 := New(d1, func(size sessdomain.Size) (ports.Screen, error) {
		return &fakeScreen{size: size}, nil
	})
	m1.SetStartCWD(repoA)
	m1.SetRepoPrefsPath(prefsPath)
	m1.agent.models = &modelsView{
		providers: []string{providerFilterAll},
		items:     []ports.ModelInfo{{ID: "gemini/gemini-4-hydrogen", Provider: "gemini"}},
	}
	_ = m1.handleModelsKey(keyPress(t, "enter"))

	// Second run launched from a nested subdirectory of repo-a restores gemini/gemini-4-hydrogen
	// and ignores the daemon's global defaultModelLoaded fallback.
	m2 := New(newFakeDaemon(), func(size sessdomain.Size) (ports.Screen, error) {
		return &fakeScreen{size: size}, nil
	})
	m2.SetStartCWD(repoASub)
	m2.SetRepoPrefsPath(prefsPath)
	m2.defaultModelLoaded(defaultModelLoadedMsg{model: "openrouter/anthropic/claude-sonnet-4.5"})
	if got := m2.SelectedModel(); got != "gemini/gemini-4-hydrogen" {
		t.Fatalf("restored model in repo-a subdir = %q, want gemini/gemini-4-hydrogen", got)
	}

	// Third run in repo-b (no saved preference yet) still falls back to global default.
	m3 := New(newFakeDaemon(), func(size sessdomain.Size) (ports.Screen, error) {
		return &fakeScreen{size: size}, nil
	})
	m3.SetStartCWD(repoB)
	m3.SetRepoPrefsPath(prefsPath)
	m3.defaultModelLoaded(defaultModelLoadedMsg{model: "openrouter/anthropic/claude-sonnet-4.5"})
	if got := m3.SelectedModel(); got != "openrouter/anthropic/claude-sonnet-4.5" {
		t.Fatalf("model in repo-b = %q, want global default openrouter/anthropic/claude-sonnet-4.5", got)
	}
}

// TestScreenshotAttachmentClipboardDragAndLatest_REQ_TUI_014 verifies all 3 quick screenshot
// attachment flows in Umbral Code: Alt+V clipboard PNG paste, drag-and-drop image path paste,
// and /screenshot picking the newest saved screenshot.
func TestScreenshotAttachmentClipboardDragAndLatest_REQ_TUI_014(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	cacheDir := filepath.Join(tmp, "cache")
	shotsDir := filepath.Join(tmp, "Screenshots")
	if err := os.MkdirAll(shotsDir, 0o750); err != nil {
		t.Fatal(err)
	}
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 1}
	dragImg := filepath.Join(tmp, "drag shot.png")
	latestImg := filepath.Join(shotsDir, "Screenshot 2026-12-27.png")
	if err := os.WriteFile(dragImg, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(latestImg, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t)
	h.m.screenshotCache = cacheDir
	h.m.screenshotDirs = []string{shotsDir}
	h.m.clipboardRead = func() (string, error) {
		return "", nil
	}
	h.m.clipboardImageRead = func() ([]byte, string, error) {
		return pngBytes, ".png", nil
	}
	h.openSession()
	h.step(ctrlSpace())

	// 1. Ctrl+V (when clipboard holds an image and trust view is closed) attaches screenshot.
	h.step(keyPress(t, "ctrl+v"))
	if len(h.m.agent.pendingAttachments) != 1 || h.m.agent.pendingAttachments[0].Kind != ctxPickKindImage {
		t.Fatalf("Ctrl+V pendingAttachments = %+v, want 1 image", h.m.agent.pendingAttachments)
	}
	if !strings.HasPrefix(h.m.agent.pendingAttachments[0].Ref, cacheDir) {
		t.Fatalf("clipboard screenshot saved to %q, want under %q", h.m.agent.pendingAttachments[0].Ref, cacheDir)
	}

	// 2. Dragging/pasting a quoted image path auto-attaches it without polluting prompt text.
	h.step(tea.PasteMsg{Content: "'" + dragImg + "'"})
	if h.m.AgentInput() != "" {
		t.Fatalf("dragged image path polluted agent input: %q", h.m.AgentInput())
	}
	if len(h.m.agent.pendingAttachments) != 2 || h.m.agent.pendingAttachments[1].Ref != dragImg {
		t.Fatalf("drag-drop pendingAttachments = %+v, want %q second", h.m.agent.pendingAttachments, dragImg)
	}

	// 3. /screenshot attaches the newest saved screenshot from screenshotDirs.
	h.typeText("/screenshot")
	h.step(keyPress(t, "enter"))
	if len(h.m.agent.pendingAttachments) != 3 || h.m.agent.pendingAttachments[2].Ref != latestImg {
		t.Fatalf("/screenshot pendingAttachments = %+v, want %q third", h.m.agent.pendingAttachments, latestImg)
	}

	// 4. Even if a clipboard/terminal paste delivers raw binary PNG bytes, paste() attaches
	// them as an image chip instead of dumping garbage bytes into the prompt input.
	h.step(tea.PasteMsg{Content: string(pngBytes)})
	if h.m.AgentInput() != "" {
		t.Fatalf("raw PNG bytes leaked into agent input: %q", h.m.AgentInput())
	}
	if len(h.m.agent.pendingAttachments) != 4 {
		t.Fatalf("expected raw PNG paste to queue 4th image attachment, got %+v", h.m.agent.pendingAttachments)
	}

	// 5. Backspace on empty input and Alt+Backspace pop the last pending attachment;
	// /unattach clears all remaining pending attachments in one command.
	h.step(keyPress(t, "backspace"))
	if len(h.m.agent.pendingAttachments) != 3 {
		t.Fatalf("backspace on empty input left %d attachments, want 3", len(h.m.agent.pendingAttachments))
	}
	h.step(tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModAlt})
	if len(h.m.agent.pendingAttachments) != 2 {
		t.Fatalf("alt+backspace left %d attachments, want 2", len(h.m.agent.pendingAttachments))
	}
	h.typeText("/unattach")
	h.step(keyPress(t, "enter"))
	if len(h.m.agent.pendingAttachments) != 0 {
		t.Fatalf("/unattach left %d attachments, want 0", len(h.m.agent.pendingAttachments))
	}
}

type fakePatternResponder struct {
	*fakeDaemon
	lastApprovalID string
	lastDecision   string
	lastScope      string
	lastPattern    string
	forkedTo       string
}

func (f *fakePatternResponder) RespondWithPattern(_ context.Context, approvalID, decision, scope, pattern string) error {
	f.lastApprovalID, f.lastDecision, f.lastScope, f.lastPattern = approvalID, decision, scope, pattern
	return nil
}

func (f *fakePatternResponder) SetThreadBudget(_ context.Context, _ string, _ int64) error {
	return nil
}

func (f *fakePatternResponder) ForkThread(_ context.Context, _ string) (string, error) {
	if f.forkedTo != "" {
		return f.forkedTo, nil
	}
	return "thr_forked_att", nil
}

// TestForkForwardsPendingAttachmentsLiveThreadUpdatedAndApprovalUX_REQ_TUI_014 verifies:
//  1. /fork <prompt> forwards queued pendingAttachments (e.g. clipboard screenshot), clears them,
//     and displays the attachment badge in the user transcript entry.
//  2. EventThreadUpdated updates live TokensUsed/BudgetTokens mid-turn in the header.
//  3. Approval banner displays reason (tainted), safe prefix hint on ctrl+r, and honest scope
//     wording for non-rememberable compound commands.
func TestForkForwardsPendingAttachmentsLiveThreadUpdatedAndApprovalUX_REQ_TUI_014(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	fd := &fakePatternResponder{fakeDaemon: h.daemon, forkedTo: "thr_forked_att"}
	h.m.daemon = fd
	h.daemon.setThreads(ports.ThreadList{
		Seq:         1,
		WorkspaceID: "w1",
		Threads: []ports.Thread{
			{ID: "thr_parent", WorkspaceID: "w1", Attention: "idle", State: "idle", BudgetTokens: 400_000, TokensUsed: 0, Title: "Parent"},
			{ID: "thr_forked_att", WorkspaceID: "w1", Attention: "working", State: "running", BudgetTokens: 400_000, TokensUsed: 0, Title: "Fork"},
		},
	})
	h.openSession()
	h.step(ctrlSpace())
	h.m.agent.threadID = "thr_parent"

	// 1. Queue a screenshot attachment and run /fork <prompt>.
	shot := "/tmp/clip-20261227-shot.png"
	h.m.agent.pendingAttachments = []ports.Attachment{{Kind: ctxPickKindImage, Ref: shot}}
	h.typeText("/fork inspect lines 126-209")
	h.step(keyPress(t, "enter"))

	if len(h.m.agent.pendingAttachments) != 0 {
		t.Fatalf("/fork did not clear pendingAttachments: %+v", h.m.agent.pendingAttachments)
	}
	if len(h.daemon.sent) == 0 {
		t.Fatal("/fork did not send follow-up prompt")
	}
	lastSent := h.daemon.sent[len(h.daemon.sent)-1]
	if lastSent.threadID != "thr_forked_att" || len(lastSent.attachments) != 1 || lastSent.attachments[0].Ref != shot {
		t.Fatalf("/fork sent %+v, want thread=thr_forked_att with attachment %q", lastSent, shot)
	}
	if v := h.m.View().Content; !strings.Contains(v, "clip-20261227-shot.png") {
		t.Fatalf("transcript did not echo attached screenshot filename:\n%s", v)
	}

	// 2. Live mid-turn thread.updated updates token counter and triggers >=75% banner.
	h.drain(h.m.applyAgentEvent(ports.Event{
		Kind:     ports.EventThreadUpdated,
		ThreadID: "thr_forked_att",
		Thread: &ports.Thread{
			ID: "thr_forked_att", WorkspaceID: "w1", Attention: "working", State: "running",
			BudgetTokens: 400_000, TokensUsed: 320_000, Title: "Fork",
		},
	}), 0)
	vLive := h.m.View().Content
	if !strings.Contains(vLive, "320k / 400k tok (80%)") || !strings.Contains(vLive, "Budget at 80%") {
		t.Fatalf("EventThreadUpdated did not update live token readout/banner:\n%s", vLive)
	}

	// 3. Tainted approval shows reason and clean-thread guidance.
	h.drain(h.m.applyAgentEvent(ports.Event{
		Kind:     ports.EventApprovalRequested,
		ThreadID: "thr_forked_att",
		Approval: ports.Approval{
			ID: "apr_taint", ThreadID: "thr_forked_att", Tool: "run_command", Risk: "Exec",
			Reason: "tainted", Summary: "uv run pytest -q",
		},
	}), 0)
	vTaint := h.m.View().Content
	if !strings.Contains(vTaint, "approve run_command (Exec · tainted)") || !strings.Contains(vTaint, "ctrl+n starts a clean thread") {
		t.Fatalf("tainted approval banner missing reason/hint:\n%s", vTaint)
	}

	// 4. Clean single Exec approval offers safe prefix on ctrl+r and forwards pattern.
	h.m.agent.approvals = []ports.Approval{{
		ID: "apr_clean", ThreadID: "thr_forked_att", Tool: "run_command", Risk: "Exec",
		Reason: "policy", Summary: "uv run pytest -q",
	}}
	vClean := h.m.View().Content
	if !strings.Contains(vClean, "ctrl+r thread (uv *)") {
		t.Fatalf("clean Exec approval missing safe prefix hint:\n%s", vClean)
	}
	h.drain(h.m.answer("approve", "thread"), 0)
	if fd.lastPattern != "uv *" || fd.lastScope != "thread" || fd.lastApprovalID != "apr_clean" {
		t.Fatalf("ctrl+r did not forward safe prefix pattern: id=%q scope=%q pattern=%q", fd.lastApprovalID, fd.lastScope, fd.lastPattern)
	}

	// 5. Compound shell command with pipe shows honest once wording instead of "approved always".
	h.m.agent.approvals = []ports.Approval{{
		ID: "apr_pipe", ThreadID: "thr_forked_att", Tool: "run_command", Risk: "Exec",
		Reason: "policy", Summary: "nl -ba foo.py | head -n 50",
	}}
	h.drain(h.m.answer("approve", "always"), 0)
	var foundHonest bool
	for _, e := range h.m.agent.entries {
		if strings.Contains(e.text, "approved once (cannot be remembered)") && strings.Contains(e.text, "nl -ba foo.py | head -n 50") {
			foundHonest = true
			break
		}
	}
	if !foundHonest {
		t.Fatalf("compound command approval did not display honest once note: %+v", h.m.agent.entries)
	}
}

func TestAutoContinueEventAndSlashAndForkDedup_REQ_HRN_009(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	sd := &fakeSettingsDaemon{
		fakeDaemon: h.daemon,
		cfg: ports.FullConfigView{
			Settings: ports.FullSettingsView{
				DefaultBudgetTokens:    400_000,
				CompactThresholdTokens: 160_000,
				AutoContinue:           false,
				AutoContinueMaxHops:    3,
			},
		},
	}
	h.m.daemon = sd
	h.m.agent.mode = true
	h.m.agent.threadID = "thr_parent_ac"
	h.m.agent.threads = []ports.Thread{{
		ID: "thr_parent_ac", WorkspaceID: "w1", Attention: "working", State: "running",
		BudgetTokens: 200_000, TokensUsed: 200_000, Title: "CI work",
	}}

	// 1. `/autocontinue 5` updates live settings via SettingsClient.
	h.drain(h.m.handleAutoContinueSlash("5"), 0)
	if !sd.cfg.Settings.AutoContinue || sd.cfg.Settings.AutoContinueMaxHops != 5 {
		t.Fatalf("expected live update auto_continue=true max_hops=5, got %+v", sd.cfg.Settings)
	}

	// 2. `EventThreadAutoContinued` auto-switches from parent to child and appends divider.
	h.drain(h.m.applyAgentEvent(ports.Event{
		Kind:           ports.EventThreadAutoContinued,
		ThreadID:       "thr_child_ac",
		ParentThreadID: "thr_parent_ac",
		ChildThreadID:  "thr_child_ac",
		RootThreadID:   "thr_parent_ac",
		Hop:            1,
		MaxHops:        5,
		Reason:         "budget",
	}), 0)
	if h.m.agent.threadID != "thr_child_ac" {
		t.Fatalf("expected active thread to auto-switch to thr_child_ac, got %q", h.m.agent.threadID)
	}
	if !h.m.agent.running {
		t.Fatalf("expected child thread to be marked running after auto-continue")
	}
	var sawDivider bool
	for _, e := range h.m.agent.entries {
		if strings.Contains(e.text, "auto-continued (hop 1/5") && strings.Contains(e.text, "thr_child_ac") {
			sawDivider = true
			break
		}
	}
	if !sawDivider {
		t.Fatalf("expected auto-continued divider in child transcript, got %+v", h.m.agent.entries)
	}

	// 3. `/fork` history load deduplicates a user prompt whose persisted text has appended
	// `<attachment ...>` blocks while the local transcript recorded `prompt [🖼 clip.png]`.
	h.m.agent.entries = []entry{
		{kind: entryNote, text: "forked from thr_parent_ac into thr_child_ac (fresh budget)"},
		{kind: entryUser, text: "inicia con el paso 1 [🖼 clip.png]"},
	}
	h.m.threadHistoryLoaded(threadHistoryLoadedMsg{
		threadID: "thr_child_ac",
		messages: []ports.ThreadMessage{
			{Role: "system_note", Content: "Checkpoint summary"},
			{Role: "user", Content: "inicia con el paso 1\n\n<attachment kind=\"image\" ref=\"/tmp/clip.png\" bytes=\"1234\" mime=\"image/png\">\n[image attached]\n</attachment>"},
		},
	})
	userCount := 0
	for _, e := range h.m.agent.entries {
		if e.kind == entryUser {
			userCount++
		}
	}
	if userCount != 1 {
		t.Fatalf("expected 1 deduplicated user entry after history load, got %d: %+v", userCount, h.m.agent.entries)
	}
}

func TestDay4SoakFixesLiveTokensHonestBannerAnchoredThreadsAndForkOrder_REQ_TUI_014(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.m.agent.mode = true
	h.m.agent.open = true
	h.m.agent.workspace = "w1"
	h.m.width, h.m.height = 120, 40

	// 1. Live TokensUsed is never overwritten back to 0 by a stale thread.list while running.
	h.m.agent.threadID = "thr_live_tok"
	h.m.agent.threads = []ports.Thread{{
		ID: "thr_live_tok", WorkspaceID: "w1", State: "running", Attention: "working",
		BudgetTokens: 200_000, TokensUsed: 24_000,
	}}
	_ = h.m.threadsLoaded(threadsLoadedMsg{
		conn: h.m.agent.conn,
		list: ports.ThreadList{
			Seq:         1,
			WorkspaceID: "w1",
			Threads: []ports.Thread{{
				ID: "thr_live_tok", WorkspaceID: "w1", State: "running", Attention: "working",
				BudgetTokens: 200_000, TokensUsed: 0,
			}},
		},
	})
	if got, ok := h.m.listed("thr_live_tok"); !ok || got.TokensUsed != 24_000 {
		t.Fatalf("threadsLoaded overwrote live TokensUsed on running thread: %+v", got)
	}

	// 2. Non-rememberable destructive approval hides ctrl+r / ctrl+l from the banner and
	// truncates huge command summaries in the transcript note.
	longCmd := "(gh release create v0.1.2 " + strings.Repeat("--asset /tmp/very-long-artifact-name.whl ", 6) + ") > /tmp/out.txt 2>&1"
	h.m.agent.approvals = []ports.Approval{{
		ID: "apr_dest", ThreadID: "thr_live_tok", Tool: "run_command", Risk: "Exec",
		Reason: "destructive", Summary: longCmd,
	}}
	viewDest := h.m.View().Content
	if !strings.Contains(viewDest, "ctrl+y approve once · ctrl+x deny") {
		t.Fatalf("destructive approval banner should display honest approve-once hint:\n%s", viewDest)
	}
	if strings.Contains(viewDest, "ctrl+r") || strings.Contains(viewDest, "ctrl+l") {
		t.Fatalf("destructive approval banner must not advertise ctrl+r/ctrl+l:\n%s", viewDest)
	}
	h.drain(h.m.answer("approve", "once"), 0)
	lastNote := h.m.agent.entries[len(h.m.agent.entries)-1].text
	if len([]rune(lastNote)) > 160 {
		t.Fatalf("approval confirmation note was not truncated (%d runes): %q", len([]rune(lastNote)), lastNote)
	}

	// 3. Anchored thread window keeps the 8th forked active thread visible and clickable.
	many := make([]ports.Thread, 0, 9)
	for i := range 9 {
		id := fmt.Sprintf("thr_fork_%02d", i)
		parent := ""
		if i > 0 {
			parent = "thr_fork_00"
		}
		many = append(many, ports.Thread{
			ID: id, ParentThreadID: parent, WorkspaceID: "w1", Attention: "idle", Title: "fork " + id,
		})
	}
	h.m.agent.threads = many
	h.m.agent.threadID = "thr_fork_07"
	rows := h.m.threadLines(120)
	joined := strings.Join(rows, "\n")
	if !strings.Contains(joined, "> ↳ thr_fork_07") {
		t.Fatalf("anchored thread list hid active deep fork thr_fork_07:\n%s", joined)
	}
	if !strings.Contains(joined, "earlier") || !strings.Contains(joined, "more") {
		t.Fatalf("expected earlier/more indicator in anchored thread list:\n%s", joined)
	}
	win, _, _ := h.m.visibleThreads()
	if win[len(win)-1].ID != "thr_fork_07" {
		t.Fatalf("expected thr_fork_07 at bottom of anchored window, got %+v", win)
	}

	// 4. Fork lineage divider stays BEFORE the child thread's first user prompt after history loads.
	h.m.agent.threadID = "thr_child_order"
	h.m.agent.historyLoaded = false
	h.m.agent.entries = []entry{
		{kind: entryNote, text: "forked from thr_parent into thr_child_order (fresh budget)"},
		{kind: entryUser, text: "continua con la publicacion"},
	}
	h.m.threadHistoryLoaded(threadHistoryLoadedMsg{
		threadID: "thr_child_order",
		messages: []ports.ThreadMessage{
			{Role: "system_note", Content: "Checkpoint handoff"},
			{Role: "user", Content: "continua con la publicacion"},
		},
	})
	if len(h.m.agent.entries) != 3 {
		t.Fatalf("expected 3 ordered entries, got %d: %+v", len(h.m.agent.entries), h.m.agent.entries)
	}
	if !strings.Contains(h.m.agent.entries[1].text, "forked from thr_parent") || h.m.agent.entries[2].kind != entryUser {
		t.Fatalf("expected fork divider before user prompt, got: %+v", h.m.agent.entries)
	}
}

func TestProjectThreadScopingAndSetupNumberKeys_REQ_TUI_014(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	h.m.startCWD = "/work/reflex-app"
	h.m.agent.open = true
	h.m.agent.mode = true
	h.m.agent.workspace = "w1"
	h.m.agent.threads = []ports.Thread{
		{ID: "thr_framedown", WorkspaceID: "w1", CWD: "/work/framedown", Title: "Old framedown CI"},
		{ID: "thr_home", WorkspaceID: "w1", CWD: "/work", Title: "Parent dir thread"},
		{ID: "thr_reflex", WorkspaceID: "w1", CWD: "/work/reflex-app", Title: "Reflex task"},
		{ID: "thr_reflex_sub", WorkspaceID: "w1", CWD: "/work/reflex-app/web", Title: "Reflex subpkg"},
		{ID: "thr_reflex_kid", WorkspaceID: "w1", ParentThreadID: "thr_reflex", CWD: "/tmp/wt_1", Title: "Subagent"},
	}

	// 1. Default project scoping shows only current project's threads + their subagents.
	shown := h.m.shownThreads()
	if len(shown) != 3 {
		t.Fatalf("expected 3 project-scoped threads, got %d: %+v", len(shown), shown)
	}
	for _, th := range shown {
		if th.ID == "thr_framedown" || th.ID == "thr_home" {
			t.Fatalf("foreign project thread leaked into project-scoped list: %+v", th)
		}
	}

	// 2. `/threads all` reveals all workspace threads; `/threads project` re-scopes.
	h.m.handleThreadsSlash("all")
	if got := len(h.m.shownThreads()); got != 5 {
		t.Fatalf("expected 5 threads after /threads all, got %d", got)
	}
	h.m.handleThreadsSlash("project")
	if got := len(h.m.shownThreads()); got != 3 {
		t.Fatalf("expected 3 threads after /threads project, got %d", got)
	}

	// 3. Bare 1..8 and `[`/`]` switch SETUP tabs when not editing text.
	h.drain(h.m.enterSetupMode(setupTabSettings), 0)
	if tab, ok := h.m.activeSetupTab(); !ok || tab != setupTabSettings {
		t.Fatalf("expected Settings tab active, got (%v, %v)", tab, ok)
	}
	cmd, handled := h.m.handleSetupTabSwitch("2")
	if !handled {
		t.Fatal("expected bare '2' to switch to Providers tab")
	}
	h.drain(cmd, 0)
	if tab, _ := h.m.activeSetupTab(); tab != setupTabProviders {
		t.Fatalf("expected Providers tab after '2', got %v", tab)
	}
	cmd, handled = h.m.handleSetupTabSwitch("]")
	if !handled {
		t.Fatal("expected ']' to advance SETUP tab")
	}
	h.drain(cmd, 0)
	if tab, _ := h.m.activeSetupTab(); tab != setupTabModels {
		t.Fatalf("expected Models tab after ']', got %v", tab)
	}
	cmd, handled = h.m.handleSetupTabSwitch("[")
	if !handled {
		t.Fatal("expected '[' to go to previous SETUP tab")
	}
	h.drain(cmd, 0)
	if tab, _ := h.m.activeSetupTab(); tab != setupTabProviders {
		t.Fatalf("expected Providers tab after '[', got %v", tab)
	}

	// 4. While editing text inside Settings, bare '2' must NOT steal input from the editor.
	h.drain(h.m.openSetupTabCmd(setupTabSettings), 0)
	h.m.agent.settingsView.editing = true
	if _, handled := h.m.handleSetupTabSwitch("2"); handled {
		t.Fatal("bare '2' must not switch SETUP tabs while editing a text field")
	}
	if _, handled := h.m.handleSetupTabSwitch("["); handled {
		t.Fatal("bare '[' must not switch SETUP tabs while editing a text field")
	}

	// 5. Deep fork chains (>4 levels) remain visible in shownThreads (no depth>=4 drop).
	h.m.closeAllAgentOverlays()
	h.m.agent.threads = []ports.Thread{
		{ID: "thr_d0", WorkspaceID: "w1", CWD: "/work/reflex-app", Title: "root"},
		{ID: "thr_d1", WorkspaceID: "w1", ParentThreadID: "thr_d0", CWD: "/work/reflex-app", Title: "fork 1"},
		{ID: "thr_d2", WorkspaceID: "w1", ParentThreadID: "thr_d1", CWD: "/work/reflex-app", Title: "hop 1/3"},
		{ID: "thr_d3", WorkspaceID: "w1", ParentThreadID: "thr_d2", CWD: "/work/reflex-app", Title: "hop 2/3"},
		{ID: "thr_d4", WorkspaceID: "w1", ParentThreadID: "thr_d3", CWD: "/work/reflex-app", Title: "hop 3/3"},
		{ID: "thr_d5", WorkspaceID: "w1", ParentThreadID: "thr_d4", CWD: "/work/reflex-app", Title: "manual fork depth 5"},
	}
	h.m.agent.threadID = "thr_d5"
	deepShown := h.m.shownThreads()
	if len(deepShown) != 6 || deepShown[5].ID != "thr_d5" {
		t.Fatalf("deep fork at depth 5 disappeared from shownThreads: %+v", deepShown)
	}

	// 6. `/help` works even while a turn is running.
	h.m.agent.running = true
	h.m.agent.setInput("/help")
	_ = h.m.sendInput()
	if len(h.m.agent.entries) == 0 || !strings.Contains(h.m.agent.entries[len(h.m.agent.entries)-1].text, "/autocontinue") {
		t.Fatalf("/help did not print command reference while running: %+v", h.m.agent.entries)
	}

	// 7. Compound Exec approval displays why `always` is omitted.
	h.m.width, h.m.height = 120, 40
	h.m.agent.approvals = []ports.Approval{{
		ID: "apr_compound", ThreadID: "thr_d5", Tool: "run_command", Risk: "Exec",
		Reason: "policy", Summary: "uv lock --dry-run 2>&1 | head -n 40",
	}}
	vComp := h.m.View().Content
	if !strings.Contains(vComp, "compound command (&& / |): cannot be saved as always") {
		t.Fatalf("compound approval missing transparent explanation:\n%s", vComp)
	}
}

type fakeProjectModelsDaemon struct {
	*fakeDaemon
	view    ports.ProjectModelsView
	lastReq ports.ProjectModelsUpdate
}

func (f *fakeProjectModelsDaemon) ProjectModelsGet(_ context.Context, cwd string) (ports.ProjectModelsView, error) {
	v := f.view
	if v.Root == "" {
		v.Root = cwd
	}
	return v, nil
}

func (f *fakeProjectModelsDaemon) ProjectModelsUpdate(_ context.Context, req ports.ProjectModelsUpdate) (ports.ProjectModelsView, error) {
	f.lastReq = req
	if req.Reset {
		f.view = ports.ProjectModelsView{Root: req.CWD, HasOverride: false}
		return f.view, nil
	}
	f.view = ports.ProjectModelsView{
		Root:           req.CWD,
		SourcePath:     filepath.Join(req.CWD, ".umbral", "models.local.toml"),
		HasOverride:    true,
		Classes:        req.Classes,
		EffectiveModel: *req.DefaultModel,
	}
	return f.view, nil
}

// TestProjectModelsSlashAndStartupOverride_REQ_CFG_008 verifies that launching Umbral Code
// inside a project with `.umbral/models(.local).toml` activates the project's EffectiveModel
// and that `/project show|init|reset` inspect and mutate project routing cleanly.
func TestProjectModelsSlashAndStartupOverride_REQ_CFG_008(t *testing.T) {
	t.Parallel()

	fd := &fakeProjectModelsDaemon{
		fakeDaemon: newFakeDaemon(),
		view: ports.ProjectModelsView{
			Root:           "/work/chatbot",
			SourcePath:     "/work/chatbot/.umbral/models.local.toml",
			HasOverride:    true,
			Policy:         "quality",
			EffectiveModel: "openrouter/moonshotai/kimi-k3.1-pro",
			Classes: map[string][]string{
				"plan": {"openrouter/moonshotai/kimi-k3.1-pro"},
				"code": {"openrouter/xiaomi/mimo-v2.6-pro"},
			},
		},
	}
	m := New(fd, func(size sessdomain.Size) (ports.Screen, error) {
		return &fakeScreen{size: size}, nil
	})
	m.SetStartCWD("/work/chatbot")
	m.defaultModelLoaded(defaultModelLoadedMsg{model: "gemini/gemini-4-neon"})

	// Startup project override supersedes the global default.
	msg := m.loadProjectModelsCmd(false)()
	m.projectModelsLoaded(msg.(projectModelsLoadedMsg))
	if got := m.SelectedModel(); got != "openrouter/moonshotai/kimi-k3.1-pro" {
		t.Fatalf("selected model = %q, want openrouter/moonshotai/kimi-k3.1-pro", got)
	}

	// `/project show` prints the active project override into the transcript.
	m.agent.open, m.agent.mode = true, true
	m.agent.setInput("/project show")
	cmd := m.sendInput()
	if cmd == nil {
		t.Fatal("expected /project show to return a cmd")
	}
	m.projectModelsLoaded(cmd().(projectModelsLoadedMsg))
	if len(m.agent.entries) == 0 || !strings.Contains(m.agent.entries[len(m.agent.entries)-1].text, "models.local.toml") {
		t.Fatalf("/project show output missing source file: %+v", m.agent.entries)
	}

	// `/project reset` removes the override.
	m.agent.setInput("/project reset")
	cmd = m.sendInput()
	m.projectModelsLoaded(cmd().(projectModelsLoadedMsg))
	if !fd.lastReq.Reset || m.projectModels.HasOverride {
		t.Fatalf("expected reset to clear override, req=%+v view=%+v", fd.lastReq, m.projectModels)
	}

	// `/project init` saves a new project model override.
	m.agent.setInput("/project init ollama/qwen4:35b-a3b")
	cmd = m.sendInput()
	m.projectModelsLoaded(cmd().(projectModelsLoadedMsg))
	if !m.projectModels.HasOverride || m.SelectedModel() != "ollama/qwen4:35b-a3b" {
		t.Fatalf("expected init to apply ollama/qwen4:35b-a3b, got model=%q view=%+v", m.SelectedModel(), m.projectModels)
	}

	// Unknown bare `/slash` typo is caught locally with a suggestion (never sent to the LLM).
	m.agent.setInput("/autoontinue 6")
	if cmd := m.sendInput(); cmd != nil {
		t.Fatalf("expected unknown slash typo to stay local (nil cmd), got non-nil cmd")
	}
	if len(m.agent.entries) == 0 || !strings.Contains(m.agent.entries[len(m.agent.entries)-1].text, "/autocontinue") {
		t.Fatalf("expected /autocontinue suggestion in note: %+v", m.agent.entries)
	}
	// Normal absolute filesystem paths starting with `/` are NOT intercepted as slash typos.
	if _, blocked := unknownSlashCommand("/home/ernesto/app.py review this"); blocked {
		t.Fatal("absolute path must not be treated as an unknown slash command")
	}

	// `/new` detaches from a spent thread into a fresh blank thread ready for a new prompt.
	m.agent.threadID = "thr_spent"
	m.agent.entries = []entry{{kind: entryNote, text: "old spent transcript"}}
	m.agent.setInput("/new")
	_ = m.sendInput()
	if m.agent.threadID != "" || len(m.agent.entries) != 0 {
		t.Fatalf("/new did not reset to a fresh thread: threadID=%q entries=%d", m.agent.threadID, len(m.agent.entries))
	}
}
