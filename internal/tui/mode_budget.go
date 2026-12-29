package tui

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

const (
	modeNormal   = "normal"
	modeAutoEdit = "auto-edit"
	modeAsk      = "ask"
	keyAltO      = "alt+o"
	stateOn      = "on"
	stateOff     = "off"

	defaultThreadBudgetTokens int64 = 400_000
	defaultBudgetStepTokens   int64 = 200_000
)

type (
	threadModeUpdatedMsg struct {
		threadID string
		mode     string
		err      error
	}
	threadBudgetUpdatedMsg struct {
		threadID     string
		budgetTokens int64
		err          error
	}
	threadForkedMsg struct {
		parentID string
		childID  string
		followUp string
		err      error
	}
	autoContinueUpdatedMsg struct {
		enabled  bool
		maxHops  int
		readOnly bool
		err      error
	}
)

// NormalizeThreadMode validates a user-supplied permission mode name ("ask", "normal",
// "auto-edit", or the convenience alias "auto" -> "auto-edit").
func NormalizeThreadMode(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case modeNormal:
		return modeNormal, true
	case modeAutoEdit, "auto":
		return modeAutoEdit, true
	case modeAsk:
		return modeAsk, true
	default:
		return "", false
	}
}

// SelectedMode returns the active permission mode for the current or next thread
// (defaulting to auto-edit so in-repo edits flow smoothly while Exec/Network still ask).
func (m *Model) SelectedMode() string {
	if m.selectedMode == "" {
		return modeAutoEdit
	}
	return m.selectedMode
}

// SetDefaultMode configures the initial permission mode (used by cmd/umbral-code -mode).
func (m *Model) SetDefaultMode(mode string) {
	if norm, ok := NormalizeThreadMode(mode); ok {
		m.selectedMode = norm
	}
}

func nextPermissionMode(cur string) string {
	switch cur {
	case modeNormal:
		return modeAutoEdit
	case modeAutoEdit, "":
		return modeAsk
	default:
		return modeNormal
	}
}

func (m *Model) cyclePermissionMode() tea.Cmd {
	return m.setPermissionMode(nextPermissionMode(m.SelectedMode()))
}

func (m *Model) setPermissionMode(mode string) tea.Cmd {
	norm, ok := NormalizeThreadMode(mode)
	if !ok {
		m.status = "unknown mode: use normal, auto-edit (auto), or ask"
		return nil
	}
	m.selectedMode = norm
	m.status = "permission mode: " + norm
	if m.agent.threadID == "" {
		return nil
	}
	return m.setThreadModeCmd(m.agent.threadID, norm)
}

func (m *Model) handleModeSlash(arg string) tea.Cmd {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return m.cyclePermissionMode()
	}
	return m.setPermissionMode(arg)
}

func (m *Model) setThreadModeCmd(threadID, mode string) tea.Cmd {
	ctrl, ok := m.daemon.(ports.ThreadModeController)
	if !ok {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := ctrl.SetThreadMode(ctx, threadID, mode)
		return threadModeUpdatedMsg{threadID: threadID, mode: mode, err: err}
	}
}

func (m *Model) threadModeUpdated(msg threadModeUpdatedMsg) tea.Cmd {
	if msg.err != nil {
		m.status = "mode update failed: " + msg.err.Error()
		return nil
	}
	if msg.threadID == m.agent.threadID {
		m.selectedMode = msg.mode
		m.agent.entries = append(m.agent.entries, entry{
			kind: entryNote,
			text: "permission mode: " + msg.mode,
		})
	}
	return m.loadThreadsCmd()
}

func parseBudgetArg(arg string, currentBudget int64) (int64, error) {
	if currentBudget <= 0 {
		currentBudget = defaultThreadBudgetTokens
	}
	s := strings.ToLower(strings.TrimSpace(arg))
	if s == "" {
		return currentBudget + defaultBudgetStepTokens, nil
	}
	relative := false
	if strings.HasPrefix(s, "+") {
		relative = true
		s = strings.TrimPrefix(s, "+")
	}
	var mult int64 = 1
	switch {
	case strings.HasSuffix(s, "k"):
		mult = 1_000
		s = strings.TrimSuffix(s, "k")
	case strings.HasSuffix(s, "m"):
		mult = 1_000_000
		s = strings.TrimSuffix(s, "m")
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid budget %q (examples: +200k, 500k, 600000)", arg)
	}
	val := n * mult
	if relative {
		return currentBudget + val, nil
	}
	return val, nil
}

func (m *Model) currentThreadBudget() int64 {
	if t, ok := m.listed(m.agent.threadID); ok && t.BudgetTokens > 0 {
		return t.BudgetTokens
	}
	return defaultThreadBudgetTokens
}

func (m *Model) handleBudgetSlash(arg string) tea.Cmd {
	if m.agent.threadID == "" {
		m.status = "no active thread to extend budget"
		return nil
	}
	ctrl, ok := m.daemon.(ports.ThreadBudgetController)
	if !ok {
		m.status = "daemon client does not support thread budget updates"
		return nil
	}
	target, err := parseBudgetArg(arg, m.currentThreadBudget())
	if err != nil {
		m.status = err.Error()
		return nil
	}
	threadID := m.agent.threadID
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := ctrl.SetThreadBudget(ctx, threadID, target)
		return threadBudgetUpdatedMsg{threadID: threadID, budgetTokens: target, err: err}
	}
}

func (m *Model) threadBudgetUpdated(msg threadBudgetUpdatedMsg) tea.Cmd {
	if msg.err != nil {
		m.status = "budget update failed: " + msg.err.Error()
		return nil
	}
	note := fmt.Sprintf("thread budget set to %d tokens · send a message to continue", msg.budgetTokens)
	m.status = note
	if msg.threadID == m.agent.threadID {
		m.agent.entries = append(m.agent.entries, entry{kind: entryNote, text: note})
	}
	return m.loadThreadsCmd()
}

func (m *Model) handleForkSlash(followUp string) tea.Cmd {
	if m.agent.threadID == "" {
		m.status = "no active thread to fork"
		return nil
	}
	ctrl, ok := m.daemon.(ports.ThreadBudgetController)
	if !ok {
		m.status = "daemon client does not support thread.fork"
		return nil
	}
	parentID := m.agent.threadID
	prompt := strings.TrimSpace(followUp)
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		childID, err := ctrl.ForkThread(ctx, parentID)
		return threadForkedMsg{parentID: parentID, childID: childID, followUp: prompt, err: err}
	}
}

func (m *Model) threadForked(msg threadForkedMsg) tea.Cmd {
	if msg.err != nil {
		m.status = "fork failed: " + msg.err.Error()
		return nil
	}
	if msg.childID == "" {
		return nil
	}
	focusCmd := m.switchTo(msg.childID)
	note := fmt.Sprintf("forked from %s into %s (fresh budget)", msg.parentID, msg.childID)
	if msg.followUp == "" {
		note += " · send a message to continue"
	}
	m.agent.entries = append(m.agent.entries, entry{kind: entryNote, text: note})
	m.status = "forked to " + msg.childID
	cmds := []tea.Cmd{focusCmd, m.loadThreadsCmd()}
	if msg.followUp != "" {
		atts := parseAttachments(msg.followUp)
		var queued []ports.Attachment
		if len(m.agent.pendingAttachments) > 0 {
			queued = append(queued, m.agent.pendingAttachments...)
			atts = append(atts, m.agent.pendingAttachments...)
			m.agent.pendingAttachments = nil
		}
		out := outgoing{text: msg.followUp, attachments: atts}
		m.agent.entries = append(m.agent.entries, entry{kind: entryUser, text: formatUserTranscript(msg.followUp, queued)})
		m.agent.running = true
		m.agent.scrollOffset = 0
		cmds = append(cmds, m.sendCmd(msg.childID, out))
	}
	return tea.Batch(cmds...)
}

// handleAutoContinueSlash toggles or configures autonomous context continuation (DD-046,
// REQ-HRN-009) live via `config.settings.update`.
// Usage: `/autocontinue`, `/autocontinue on`, `/autocontinue off`, `/autocontinue <1..10>`.
func (m *Model) handleAutoContinueSlash(raw string) tea.Cmd {
	client, ok := m.daemon.(ports.SettingsClient)
	if !ok {
		m.status = "daemon client does not support config.settings.update"
		return nil
	}
	arg := strings.ToLower(strings.TrimSpace(raw))
	if arg == "" || arg == "status" {
		return func() tea.Msg {
			ctx, cancel := withTimeout()
			defer cancel()
			cfg, err := client.SettingsGet(ctx)
			if err != nil {
				return autoContinueUpdatedMsg{readOnly: true, err: err}
			}
			return autoContinueUpdatedMsg{
				enabled:  cfg.Settings.AutoContinue,
				maxHops:  cfg.Settings.AutoContinueMaxHops,
				readOnly: true,
			}
		}
	}
	patch := &ports.SettingsPatch{}
	switch arg {
	case stateOn, "true", "enable", "enabled":
		v := true
		patch.AutoContinue = &v
	case stateOff, "false", "disable", "disabled":
		v := false
		patch.AutoContinue = &v
	default:
		n, err := strconv.Atoi(arg)
		if err != nil || n < 1 || n > 10 {
			m.status = "usage: /autocontinue [on|off|1..10]"
			return nil
		}
		v := true
		patch.AutoContinue = &v
		patch.AutoContinueMaxHops = &n
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		res, err := client.SettingsUpdate(ctx, patch, nil, "umbral-code: /autocontinue "+arg)
		if err != nil {
			return autoContinueUpdatedMsg{err: err}
		}
		return autoContinueUpdatedMsg{
			enabled: res.Settings.AutoContinue,
			maxHops: res.Settings.AutoContinueMaxHops,
		}
	}
}

func (m *Model) autoContinueUpdated(msg autoContinueUpdatedMsg) {
	if msg.err != nil {
		m.status = "auto-continue failed: " + msg.err.Error()
		return
	}
	state := stateOff
	if msg.enabled {
		state = stateOn
	}
	hops := msg.maxHops
	if hops <= 0 {
		hops = 3
	}
	var note string
	if msg.readOnly {
		note = fmt.Sprintf("auto-continue: %s (max_hops=%d) · use /autocontinue on|off|1..10", state, hops)
	} else {
		note = fmt.Sprintf("auto-continue set to %s (max_hops=%d, live)", state, hops)
	}
	m.status = note
	m.agent.entries = append(m.agent.entries, entry{kind: entryNote, text: note})
}

// handleBangCommand runs `!<cmd>` typed in the agent chat prompt directly inside the focused
// shell pane without starting an LLM turn.
func (m *Model) handleBangCommand(raw string) tea.Cmd {
	cmd := strings.TrimSpace(raw)
	if cmd == "" {
		m.status = "usage: !<command> (runs directly in the focused shell pane)"
		return nil
	}
	p := m.focusedPane()
	if p == nil || p.exited {
		m.status = "no active shell pane to run command"
		return nil
	}
	histLine := "!" + cmd
	if len(m.agent.promptHistory) == 0 || m.agent.promptHistory[len(m.agent.promptHistory)-1] != histLine {
		m.agent.promptHistory = append(m.agent.promptHistory, histLine)
	}
	m.agent.entries = append(m.agent.entries, entry{kind: entryNote, text: "! " + cmd})
	m.status = "ran in shell: " + truncate(oneLine(cmd), 64)
	return m.inputCmd(p.sessionID, []byte(cmd+"\r"))
}

// handleCopySlash copies the last assistant response (`/copy`) or the last fenced command/code
// block (`/copy cmd`) to the OS clipboard.
func (m *Model) handleCopySlash(arg string) tea.Cmd {
	var lastReply string
	for i := len(m.agent.entries) - 1; i >= 0; i-- {
		if m.agent.entries[i].kind == entryAgent && strings.TrimSpace(m.agent.entries[i].text) != "" {
			lastReply = m.agent.entries[i].text
			break
		}
	}
	if lastReply == "" {
		m.status = "nothing to copy yet"
		return nil
	}
	wantCmd := strings.ToLower(strings.TrimSpace(arg))
	payload := lastReply
	label := "response"
	if wantCmd == "cmd" || wantCmd == "code" {
		if block := extractLastCodeBlock(lastReply); block != "" {
			payload = block
			label = "command"
		} else {
			m.status = "no code/command block in last response (use /copy for full text)"
			return nil
		}
	}
	writer := m.clipboardWrite
	if writer == nil {
		writer = writeSystemClipboard
	}
	if err := writer(payload); err != nil {
		m.status = "copy failed: " + err.Error()
		return nil
	}
	m.status = fmt.Sprintf("copied %s to clipboard (%d chars)", label, len([]rune(payload)))
	return nil
}

func extractLastCodeBlock(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var (
		inFence bool
		cur     []string
		last    string
	)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if inFence {
				if block := strings.TrimSpace(strings.Join(cur, "\n")); block != "" {
					last = block
				}
				cur = nil
				inFence = false
			} else {
				inFence = true
				cur = nil
			}
			continue
		}
		if inFence {
			cur = append(cur, line)
		}
	}
	return last
}

func writeSystemClipboard(text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case goosDarwin:
		cmd = exec.CommandContext(ctx, "pbcopy") // #nosec G204 -- hardcoded macOS clipboard utility
	case goosWindows:
		cmd = exec.CommandContext(ctx, "cmd", "/c", "clip") // #nosec G204 -- hardcoded Windows clipboard utility
	default:
		switch {
		case commandExists("wl-copy"):
			cmd = exec.CommandContext(ctx, "wl-copy") // #nosec G204 -- hardcoded Wayland clipboard utility
		case commandExists("xclip"):
			cmd = exec.CommandContext(ctx, "xclip", "-selection", clipSelection) // #nosec G204 -- hardcoded X11 clipboard utility
		case commandExists("xsel"):
			cmd = exec.CommandContext(ctx, "xsel", "--clipboard", "--input") // #nosec G204 -- hardcoded X11 clipboard utility
		default:
			return errors.New("no clipboard tool found (install wl-copy, xclip, or xsel)")
		}
	}
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

func commandExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// activeThreadTokenSummary returns the selected thread's tokens used, token budget, and
// usage percentage (0..100+) for live display in the AGENT header, top bar, and budget banner.
func (m *Model) activeThreadTokenSummary() (used, budget int64, pct int, ok bool) {
	if m.agent.threadID == "" {
		return 0, 0, 0, false
	}
	t, found := m.listed(m.agent.threadID)
	if !found {
		return 0, 0, 0, false
	}
	budget = t.BudgetTokens
	if budget <= 0 {
		budget = defaultThreadBudgetTokens
	}
	used = max(t.TokensUsed, 0)
	pct = int((used * 100) / budget)
	return used, budget, pct, true
}

func formatCompactTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%dk", n/1_000)
	default:
		return strconv.FormatInt(n, 10)
	}
}

// handleOutputSlash fetches and displays the tail plain output of the most recently
// executed run_command block in the active thread via `block.get` (/output or Alt+L).
func (m *Model) handleOutputSlash() tea.Cmd {
	blockID := m.agent.lastBlockID
	if blockID == "" {
		m.status = "no recorded command output yet in this thread (press ctrl+] while a command runs to watch live)"
		return nil
	}
	getter, ok := m.daemon.(ports.BlockGetter)
	if !ok {
		m.status = "daemon client does not support block.get output inspection"
		return nil
	}
	threadID := m.agent.threadID
	m.status = "loading output for " + blockID + "…"
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		out, err := getter.BlockOutput(ctx, blockID)
		return blockOutputLoadedMsg{threadID: threadID, blockID: blockID, output: out, err: err}
	}
}

func (m *Model) blockOutputLoaded(msg blockOutputLoadedMsg) {
	if msg.err != nil {
		m.status = "output load failed: " + msg.err.Error()
		return
	}
	lines := strings.Split(strings.ReplaceAll(strings.TrimRight(msg.output, "\r\n"), "\r\n", "\n"), "\n")
	const maxPreviewLines = 20
	prefix := fmt.Sprintf("output (%s):", msg.blockID)
	if len(lines) > maxPreviewLines {
		prefix = fmt.Sprintf("output (%s, last %d of %d lines):", msg.blockID, maxPreviewLines, len(lines))
		lines = lines[len(lines)-maxPreviewLines:]
	}
	body := strings.TrimSpace(strings.Join(lines, "\n"))
	if body == "" {
		body = "(empty output)"
	}
	note := entry{kind: entryNote, text: prefix + "\n" + body}
	if msg.threadID == m.agent.threadID {
		m.agent.entries = append(m.agent.entries, note)
		m.agent.scrollOffset = 0
		m.status = "loaded output for " + msg.blockID
		return
	}
	v := m.viewOf(msg.threadID)
	v.entries = append(v.entries, note)
}
