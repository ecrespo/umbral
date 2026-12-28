package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

const (
	keyCtrlA = "ctrl+a"

	ctxPickKindFolder = "folder"
	ctxPickKindFile   = "file"
	ctxPickKindImage  = "image"
	ctxPickKindBlock  = "block"
)

type contextPickerStep int

const (
	ctxStepList contextPickerStep = iota
	ctxStepInputPath
	ctxStepConfirmWrite
)

// contextPickerView is the interactive Add Context overlay inside the agent panel
// (`ctrl+a`, REQ-TUI-006): manages persistent workspace folders (with 1-by-1 explicit
// write approval), files, images, and per-message attachments.
type contextPickerView struct {
	step      contextPickerStep
	inputKind string // folder, file, image, block
	inputBuf  []rune
	selected  int
	loading   bool
	note      string

	// pendingApprove holds a newly added workspace folder awaiting 1-by-1 [y/N] write confirmation.
	pendingApprove *ports.WorkspaceContextItem
}

type wsContextLoadedMsg struct {
	workspaceID string
	items       []ports.WorkspaceContextItem
	err         error
}

type wsContextAddedMsg struct {
	item ports.WorkspaceContextItem
	err  error
}

type wsContextMutatedMsg struct {
	note string
	err  error
}

// ContextPickerOpen reports whether the `ctrl+a` Add Context overlay is currently open.
func (m *Model) ContextPickerOpen() bool { return m.agent.contextPicker != nil }

func (m *Model) openContextPicker() tea.Cmd {
	m.agent.trust = nil
	m.agent.providers = nil
	m.agent.traces = nil
	m.agent.models = nil
	m.agent.extensions = nil
	m.agent.usage = nil
	m.agent.about = nil
	m.agent.contextPicker = &contextPickerView{loading: true}
	return m.loadWorkspaceContextCmd()
}

func (m *Model) loadWorkspaceContextCmd() tea.Cmd {
	mgr, ok := m.daemon.(ports.WorkspaceContextManager)
	wsID := m.agent.workspace
	if !ok || wsID == "" {
		return func() tea.Msg {
			return wsContextLoadedMsg{workspaceID: wsID}
		}
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		items, err := mgr.WorkspaceContextList(ctx, wsID)
		return wsContextLoadedMsg{workspaceID: wsID, items: items, err: err}
	}
}

func (m *Model) wsContextLoaded(msg wsContextLoadedMsg) {
	if msg.workspaceID == "" || msg.workspaceID == m.agent.workspace {
		if msg.err == nil {
			m.agent.workspaceContext = msg.items
		}
	}
	cp := m.agent.contextPicker
	if cp == nil {
		return
	}
	cp.loading = false
	if msg.err != nil {
		cp.note = oneLine(msg.err.Error())
		return
	}
	cp.clampSelection(len(m.agent.workspaceContext) + len(m.agent.pendingAttachments))
}

func (m *Model) wsContextAdded(msg wsContextAddedMsg) tea.Cmd {
	cp := m.agent.contextPicker
	if msg.err != nil {
		if cp != nil {
			cp.note = oneLine(msg.err.Error())
			cp.step = ctxStepList
		}
		return nil
	}
	if cp != nil && msg.item.Kind == ctxPickKindFolder {
		it := msg.item
		cp.pendingApprove = &it
		cp.step = ctxStepConfirmWrite
		cp.note = ""
	}
	return m.loadWorkspaceContextCmd()
}

func (m *Model) wsContextMutated(msg wsContextMutatedMsg) tea.Cmd {
	if cp := m.agent.contextPicker; cp != nil {
		if msg.err != nil {
			cp.note = oneLine(msg.err.Error())
		} else if msg.note != "" {
			cp.note = msg.note
		}
	}
	return m.loadWorkspaceContextCmd()
}

func (cp *contextPickerView) clampSelection(total int) {
	if total <= 0 {
		cp.selected = 0
		return
	}
	if cp.selected >= total {
		cp.selected = total - 1
	}
	if cp.selected < 0 {
		cp.selected = 0
	}
}

func (m *Model) handleContextPickerKey(msg tea.KeyPressMsg) tea.Cmd {
	cp := m.agent.contextPicker
	if cp == nil {
		return nil
	}

	switch cp.step {
	case ctxStepConfirmWrite:
		return m.handleContextConfirmWriteKey(msg)
	case ctxStepInputPath:
		return m.handleContextInputKey(msg)
	}

	total := len(m.agent.workspaceContext) + len(m.agent.pendingAttachments)
	switch msg.String() {
	case keyEsc, keyCtrlA:
		m.agent.contextPicker = nil
		return nil
	case keyUp, "k":
		if cp.selected > 0 {
			cp.selected--
		}
		return nil
	case keyDown, "j":
		if cp.selected+1 < total {
			cp.selected++
		}
		return nil
	case "f":
		cp.step = ctxStepInputPath
		cp.inputKind = ctxPickKindFolder
		cp.inputBuf = nil
		cp.note = ""
		return nil
	case "a":
		cp.step = ctxStepInputPath
		cp.inputKind = ctxPickKindFile
		cp.inputBuf = nil
		cp.note = ""
		return nil
	case "i":
		cp.step = ctxStepInputPath
		cp.inputKind = ctxPickKindImage
		cp.inputBuf = nil
		cp.note = ""
		return nil
	case "p":
		m.attachClipboardImage()
		cp.note = m.status
		return nil
	case "s":
		m.attachLatestScreenshot()
		cp.note = m.status
		return nil
	case "b":
		cp.step = ctxStepInputPath
		cp.inputKind = ctxPickKindBlock
		cp.inputBuf = nil
		cp.note = ""
		return nil
	case "w":
		if cp.selected >= 0 && cp.selected < len(m.agent.workspaceContext) {
			it := m.agent.workspaceContext[cp.selected]
			if it.Kind != ctxPickKindFolder {
				cp.note = "write approval applies only to folders"
				return nil
			}
			return m.setWorkspaceFolderApprovedCmd(it.ID, !it.WriteApproved)
		}
		return nil
	case "d", "x":
		if cp.selected >= 0 && cp.selected < len(m.agent.workspaceContext) {
			it := m.agent.workspaceContext[cp.selected]
			return m.removeWorkspaceContextCmd(it.ID)
		}
		pIdx := cp.selected - len(m.agent.workspaceContext)
		if pIdx >= 0 && pIdx < len(m.agent.pendingAttachments) {
			m.agent.pendingAttachments = append(m.agent.pendingAttachments[:pIdx], m.agent.pendingAttachments[pIdx+1:]...)
			cp.clampSelection(len(m.agent.workspaceContext) + len(m.agent.pendingAttachments))
			cp.note = "removed pending attachment"
		}
		return nil
	case "c":
		m.agent.pendingAttachments = nil
		cp.clampSelection(len(m.agent.workspaceContext))
		cp.note = "cleared pending message attachments"
		return nil
	}
	return nil
}

func (m *Model) handleContextConfirmWriteKey(msg tea.KeyPressMsg) tea.Cmd {
	cp := m.agent.contextPicker
	if cp == nil || cp.pendingApprove == nil {
		if cp != nil {
			cp.step = ctxStepList
		}
		return nil
	}
	it := *cp.pendingApprove
	switch strings.ToLower(msg.String()) {
	case "y":
		cp.pendingApprove = nil
		cp.step = ctxStepList
		return m.setWorkspaceFolderApprovedCmd(it.ID, true)
	case "n", keyEsc, keyEnter:
		cp.pendingApprove = nil
		cp.step = ctxStepList
		cp.note = fmt.Sprintf("kept %s read-only [RO]", oneLine(it.Label))
		return nil
	}
	return nil
}

func (m *Model) handleContextInputKey(msg tea.KeyPressMsg) tea.Cmd {
	cp := m.agent.contextPicker
	if cp == nil {
		return nil
	}
	switch msg.String() {
	case keyEsc:
		cp.step = ctxStepList
		cp.inputBuf = nil
		return nil
	case keyBackspace:
		if len(cp.inputBuf) > 0 {
			cp.inputBuf = cp.inputBuf[:len(cp.inputBuf)-1]
		}
		return nil
	case keyEnter:
		val := strings.TrimSpace(string(cp.inputBuf))
		cp.inputBuf = nil
		cp.step = ctxStepList
		if val == "" {
			return nil
		}
		if cp.inputKind == ctxPickKindFolder {
			return m.addWorkspaceFolderCmd(val)
		}
		m.agent.pendingAttachments = append(m.agent.pendingAttachments, ports.Attachment{
			Kind: cp.inputKind,
			Ref:  val,
		})
		cp.note = fmt.Sprintf("attached %s: %s", cp.inputKind, oneLine(filepath.Base(val)))
		return nil
	case keySpace:
		cp.inputBuf = append(cp.inputBuf, ' ')
		return nil
	}
	if text := tea.Key(msg).Text; text != "" {
		cp.inputBuf = append(cp.inputBuf, []rune(text)...)
	}
	return nil
}

func (m *Model) addWorkspaceFolderCmd(path string) tea.Cmd {
	mgr, ok := m.daemon.(ports.WorkspaceContextManager)
	wsID := m.agent.workspace
	if !ok {
		return func() tea.Msg {
			return wsContextAddedMsg{err: fmt.Errorf("workspace context is not supported by this daemon")}
		}
	}
	if wsID == "" {
		return func() tea.Msg {
			return wsContextAddedMsg{err: fmt.Errorf("no workspace is focused")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		// Attach read-only first; 1-by-1 confirmation follows via ctxStepConfirmWrite.
		it, err := mgr.WorkspaceContextAdd(ctx, wsID, ctxPickKindFolder, path, filepath.Base(path), false)
		return wsContextAddedMsg{item: it, err: err}
	}
}

func (m *Model) setWorkspaceFolderApprovedCmd(id string, approved bool) tea.Cmd {
	mgr, ok := m.daemon.(ports.WorkspaceContextManager)
	wsID := m.agent.workspace
	if !ok || wsID == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		it, err := mgr.WorkspaceContextSetWriteApproved(ctx, wsID, id, approved)
		if err != nil {
			return wsContextMutatedMsg{err: err}
		}
		badge := "[RO]"
		if it.WriteApproved {
			badge = "[RW]"
		}
		return wsContextMutatedMsg{note: fmt.Sprintf("%s is now %s", oneLine(it.Label), badge)}
	}
}

func (m *Model) removeWorkspaceContextCmd(id string) tea.Cmd {
	mgr, ok := m.daemon.(ports.WorkspaceContextManager)
	wsID := m.agent.workspace
	if !ok || wsID == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		_, err := mgr.WorkspaceContextRemove(ctx, wsID, id)
		return wsContextMutatedMsg{note: "removed context item", err: err}
	}
}

func (m *Model) renderContextPickerLines(width, room int) []string {
	cp := m.agent.contextPicker
	if cp == nil {
		return nil
	}
	lines := []string{
		truncate("Add Context (ctrl+a) · f folder · a file · i image · p paste img · s last shot · b block · d rm · esc", width),
	}
	if cp.note != "" {
		lines = append(lines, truncate("info: "+cp.note, width))
	}
	if cp.step == ctxStepConfirmWrite && cp.pendingApprove != nil {
		lines = append(lines,
			"",
			truncate("Approve write permission for folder?", width),
			truncate("  "+oneLine(cp.pendingApprove.Path), width),
			truncate("  [y] Approve Write (RW) · [n] Keep Read-Only (RO)", width),
		)
		return lines
	}
	if cp.step == ctxStepInputPath {
		lines = append(lines,
			"",
			truncate(fmt.Sprintf("Attach %s path (Enter to confirm, Esc to cancel):", cp.inputKind), width),
			truncate("> "+string(cp.inputBuf)+"█", width),
		)
		return lines
	}
	if cp.loading {
		lines = append(lines, truncate("loading workspace context…", width))
		return lines
	}
	lines = append(lines, truncate("Workspace roots & files:", width))
	idx := 0
	if len(m.agent.workspaceContext) == 0 {
		lines = append(lines, truncate("  (none — press f to add a repository folder)", width))
	} else {
		for _, it := range m.agent.workspaceContext {
			mark := "  "
			if idx == cp.selected {
				mark = "> "
			}
			badge := "[RO]"
			if it.Kind == ctxPickKindFolder && it.WriteApproved {
				badge = "[RW]"
			} else if it.Kind != ctxPickKindFolder {
				badge = "[" + it.Kind + "]"
			}
			label := it.Label
			if label == "" {
				label = filepath.Base(it.Path)
			}
			lines = append(lines, truncate(fmt.Sprintf("%s%s %s — %s", mark, badge, oneLine(label), oneLine(it.Path)), width))
			idx++
		}
	}
	lines = append(lines, "", truncate("Queued for next message:", width))
	if len(m.agent.pendingAttachments) == 0 {
		lines = append(lines, truncate("  (none — press a file, i image, or b block)", width))
	} else {
		for _, att := range m.agent.pendingAttachments {
			mark := "  "
			if idx == cp.selected {
				mark = "> "
			}
			lines = append(lines, truncate(fmt.Sprintf("%s[%s] %s", mark, att.Kind, oneLine(att.Ref)), width))
			idx++
		}
	}
	if room > 0 && len(lines) > room {
		lines = lines[:room]
	}
	return lines
}

// contextChipLines renders the visible chip strip above the composer prompt input
// showing attached workspace folders ([RO]/[RW]) and queued message attachments (REQ-TUI-006).
func (m *Model) contextChipLines(width int) []string {
	a := &m.agent
	if len(a.workspaceContext) == 0 && len(a.pendingAttachments) == 0 {
		return nil
	}
	parts := make([]string, 0, len(a.workspaceContext)+len(a.pendingAttachments))
	for _, it := range a.workspaceContext {
		label := it.Label
		if label == "" {
			label = filepath.Base(it.Path)
		}
		switch it.Kind {
		case ctxPickKindFolder:
			badge := "RO"
			if it.WriteApproved {
				badge = "RW"
			}
			parts = append(parts, fmt.Sprintf("[📁 %s %s]", oneLine(label), badge))
		case ctxPickKindImage:
			parts = append(parts, fmt.Sprintf("[🖼 %s]", oneLine(label)))
		default:
			parts = append(parts, fmt.Sprintf("[📄 %s]", oneLine(label)))
		}
	}
	for _, att := range a.pendingAttachments {
		icon := "📎"
		switch att.Kind {
		case ctxPickKindImage:
			icon = "🖼"
		case ctxPickKindBlock:
			icon = "#"
		}
		parts = append(parts, fmt.Sprintf("[%s %s]", icon, oneLine(filepath.Base(att.Ref))))
	}
	hint := " (ctrl+a)"
	if len(a.pendingAttachments) > 0 {
		hint = " (ctrl+a · bksp pop · /unattach)"
	}
	return wrap("ctx: "+strings.Join(parts, " ")+hint, width)
}
