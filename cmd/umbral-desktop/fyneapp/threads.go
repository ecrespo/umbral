package fyneapp

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	fynedesktop "fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

const (
	threadPageLimit          = 1000
	ulidAlphabet             = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	stateConfined            = "confined"
	stateIdle                = "idle"
	stateAwaitingApproval    = "awaiting_approval"
	paramThreadID            = "thread_id"
	planStatusDone           = "done"
	providerAll              = "all"
	defaultMode              = "normal"
	modeAsk                  = "ask"
	modeAutoEdit             = "auto-edit"
	modeFullAuto             = "full-auto"
	roleStatus               = "status"
	roleSystemNote           = "system_note"
	roleUser                 = "user"
	roleAssistant            = "assistant"
	paramText                = "text"
	paramClientMsgID         = "client_msg_id"
	proactiveContextWarnPct  = int64(70)
	maxAutoForkDepth         = 3
	autoForkContinuationMsg  = "Continue seamlessly from the compacted context summary above. Do NOT repeat steps already listed under COMPLETED; execute NEXT ACTION directly."
	maxStepsContinuePrompt   = "Continue seamlessly from where you left off. Do NOT repeat already completed steps; finish any remaining work and summarize the final result."
	stopReasonEndTurn        = "end_turn"
	stopReasonMaxSteps       = "max_steps"
	stopReasonBudget         = "budget"
	autoForkContinuationNote = "✦ Auto-continuing from compacted summary…"
	labelToggleShow          = "▾ Show"
	labelToggleHide          = "▴ Hide"
)

// ThreadDetail holds the metadata returned by `thread.get` (API §5.23).
type ThreadDetail struct {
	ID               string             `json:"id"`
	Title            string             `json:"title"`
	State            string             `json:"state"`
	AttentionState   string             `json:"attention_state"`
	Mode             string             `json:"mode"`
	Model            string             `json:"model"`
	CWD              string             `json:"cwd"`
	Agent            string             `json:"agent"`
	Sandbox          string             `json:"sandbox"`
	EgressVisibility string             `json:"egress_visibility"`
	WorktreeID       *string            `json:"worktree_id"`
	ParentThreadID   *string            `json:"parent_thread_id"`
	BudgetTokens     int64              `json:"budget_tokens"`
	TokensUsed       int64              `json:"tokens_used"`
	Plan             []desktop.PlanStep `json:"plan"`
	ExecutionTarget  string             `json:"execution_target,omitempty"`
	Pinned           bool               `json:"pinned,omitempty"`
	BoundPaneIDs     []string           `json:"bound_pane_ids,omitempty"`
	AgentSessionID   string             `json:"agent_session_id,omitempty"`
}

// MessageAttachment holds normalized attachment metadata carried on a chat message
// (API §4 MessageAttachment, DD-043).
type MessageAttachment struct {
	Kind  string `json:"kind"`
	Ref   string `json:"ref"`
	Bytes int64  `json:"bytes"`
}

// ThreadMessage is one normalized transcript message displayed in the thread view.
type ThreadMessage struct {
	ID          string
	Role        string
	Text        string
	ToolPreview string
	Attachments []MessageAttachment
}

type rawThreadMessage struct {
	Role        string              `json:"role"`
	Content     json.RawMessage     `json:"content"`
	Text        string              `json:"text"`
	Attachments []MessageAttachment `json:"attachments"`
}

type threadGetResponse struct {
	ThreadDetail
	Messages   []rawThreadMessage           `json:"messages"`
	NextCursor *string                      `json:"next_cursor"`
	Artifacts  []desktop.ThreadArtifactView `json:"artifacts,omitempty"`
}

type threadDeltaPayload struct {
	ThreadID string `json:"thread_id"`
	Kind     string `json:"kind"`
	Text     string `json:"text"`
}

type threadPlanUpdatedPayload struct {
	ThreadID string             `json:"thread_id"`
	Steps    []desktop.PlanStep `json:"steps"`
}

type threadToolCallPayload struct {
	ID            string          `json:"id"`
	ThreadID      string          `json:"thread_id"`
	Tool          string          `json:"tool"`
	Status        string          `json:"status"`
	Args          json.RawMessage `json:"args"`
	ResultSummary *string         `json:"result_summary"`
}

type threadTurnFinishedPayload struct {
	ThreadID   string `json:"thread_id"`
	StopReason string `json:"stop_reason"`
}

type queuedPrompt struct {
	Text        string
	Attachments []PendingAttachment
}

// ThreadsView renders workspace-scoped threads (REQ-ORC-003), thread transcripts, prompt input,
// cancellation, and sandbox confinement disclosure (REQ-SBX-003, REQ-SBX-006).
type ThreadsView struct {
	bridge BridgeClient
	status *StatusBar

	renderMu             sync.Mutex
	mu                   sync.RWMutex
	workspaceID          string
	rows                 []desktop.ThreadRow
	activeThreadID       string
	activeDetail         ThreadDetail
	activePlan           []desktop.PlanStep
	planExpanded         bool
	activeArtifacts      []desktop.ThreadArtifactView
	artifactsExpanded    bool
	artifactsRoot        string
	messages             []ThreadMessage
	confinement          string
	compacting           bool
	autoForkOnBudget     bool
	daemonAutoContinue   bool
	autoForking          bool
	autoForkFinishing    bool
	autoForkDepth        int
	contextWarnDismissed map[string]bool
	maxStepsHit          map[string]bool
	queuedPrompts        map[string][]queuedPrompt
	steerPending         map[string]bool
	cwdProvider          func() string
	homeDir              string

	// Provider → Model picker & thread creation defaults (DD-024).
	models           []desktop.ModelView
	selectedProvider string
	activeModel      string
	activeMode       string

	// Prompt history navigation (parity with TUI ↑/↓).
	promptHistory []string
	histIdx       int
	histActive    bool
	histDraft     string

	// Per-thread unsent chat drafts persisted locally so closing umbral-desktop never loses
	// an unsent prompt.
	drafts         map[string]string
	draftsLoaded   bool
	loadingDraft   bool
	draftSaveTimer *time.Timer

	// Pending approvals belonging to the open thread, rendered inline above the composer,
	// alongside per-hunk pickers (REQ-DSK-002) and approvals waiting in other threads.
	pendingApprovals       []approvalItem
	otherApprovals         []approvalItem
	otherApprovalsExpanded bool
	approvalPickers        map[string]*HunkPicker
	onApprovalChange       func()
	onApprovalsCount       func(count int)

	// Multi-root workspace context & Antigravity-style `+ Add Context` composer (REQ-DSK-009).
	win                fyne.Window
	i18n               *Translator
	workspaceContext   []desktop.WorkspaceContextItemView
	pendingAttachments []PendingAttachment
	clipboardReader    func() (ClipboardAttachment, bool)
	chipsBox           *fyne.Container
	addContextBtn      *widget.Button
	voiceRec           *VoiceRecorder
	audioPlayer        *AudioPlayer
	voiceBtn           *widget.Button
	voiceCancelBtn     *widget.Button
	// Execution target selector (`This Computer` vs `SSH Host`, DD-032, REQ-DSK-011).
	executionTarget string
	sshHosts        []desktop.SSHHostView
	sshDiscovered   []desktop.SSHHostView
	targetBtn       *widget.Button

	// Smart auto-follow scroll: stays glued to the bottom unless the user scrolls up.
	chatFollowBottom bool

	// Navigation callbacks for `/agents`, `/hooks`, `/index`, `/settings`, `/onboarding`, and subagent worktree inspection (REQ-DSK-017, REQ-IDX-006, REQ-CFG-006, REQ-ONB-001).
	onOpenAgents     func()
	onOpenHooks      func()
	onOpenIndex      func()
	onOpenSettings   func()
	onOpenOnboarding func()
	onJumpWorktree   func(worktreeID string)

	// 1:N Thread <-> Terminal bindings, scope filter, chronological grouping & live Agent PTY (DD-042, REQ-DSK-020, REQ-DSK-021).
	scopeFilter          string
	autoBindFocusedPane  bool
	createWithWorktree   bool
	boundPanes           []desktop.BoundPaneView
	focusedTabProvider   func() string
	focusedPaneProvider  func() string
	listAllPanesProvider func() []PaneOption
	onJumpPane           func(tabID, paneID string)
	onBindingsChanged    func()
	onAgentTerminalReady func(threadID, title, sessionID string, activate bool)
	onAgentTerminalClear func()
	onAgentTakenOver     func(taken bool)
	onAgentTitleChanged  func(threadID, title string)
	agentTermVisible     bool
	agentTermDismissed   bool
	agentTermTakenOver   bool
	agentTermSessionID   string
	agentTerm            *Terminal

	root         *fyne.Container
	content      *fyne.Container
	scroll       *container.Scroll
	detailTop    *fyne.Container
	chatHost     *fyne.Container
	chatBox      *fyne.Container
	chatScroll   *container.Scroll
	approvalBox  *fyne.Container
	approvalArea fyne.CanvasObject
	detailBottom *fyne.Container
	promptEntry  *promptEntry
	detailView   *fyne.Container
}

// promptEntry is a multi-line chat entry that submits on Ctrl+Enter (or Cmd+Enter on macOS)
// and intercepts Ctrl+V / Cmd+V when the clipboard holds an image or file URI list while
// keeping plain Enter for newlines and normal text paste untouched.
type promptEntry struct {
	widget.Entry
	onSubmit func()
	onSteer  func()
	onPaste  func() bool
}

func newPromptEntry(onSubmit, onSteer func(), onPaste func() bool) *promptEntry {
	e := &promptEntry{onSubmit: onSubmit, onSteer: onSteer, onPaste: onPaste}
	e.MultiLine = true
	e.Wrapping = fyne.TextWrapWord
	e.ExtendBaseWidget(e)
	return e
}

func (e *promptEntry) TypedShortcut(s fyne.Shortcut) {
	if _, ok := s.(*fyne.ShortcutPaste); ok {
		if e.onPaste != nil && e.onPaste() {
			return
		}
	}
	if cs, ok := s.(*fynedesktop.CustomShortcut); ok {
		isEnter := cs.KeyName == fyne.KeyReturn || cs.KeyName == fyne.KeyEnter
		hasMod := cs.Modifier&(fyne.KeyModifierControl|fyne.KeyModifierSuper) != 0
		if isEnter && hasMod {
			if cs.Modifier&fyne.KeyModifierShift != 0 && e.onSteer != nil {
				e.onSteer()
				return
			}
			if e.onSubmit != nil {
				e.onSubmit()
			}
			return
		}
	}
	e.Entry.TypedShortcut(s)
}

// boundedScrollLayout wraps a VScroll so its MinSize tracks its content height up to maxHeight
// (instead of Fyne's 32px scroll default or unbounded growth that can push fixed composer
// controls off-screen).
type boundedScrollLayout struct {
	content   fyne.CanvasObject
	maxHeight float32
}

func (l boundedScrollLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	var minW float32
	for _, o := range objects {
		if !o.Visible() {
			continue
		}
		if w := o.MinSize().Width; w > minW {
			minW = w
		}
	}
	if l.content == nil || !l.content.Visible() {
		return fyne.NewSize(minW, 0)
	}
	cm := l.content.MinSize()
	if cm.Width > minW {
		minW = cm.Width
	}
	h := cm.Height
	if l.maxHeight > 0 && h > l.maxHeight {
		h = l.maxHeight
	}
	return fyne.NewSize(minW, h)
}

func (l boundedScrollLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objects {
		if !o.Visible() {
			continue
		}
		o.Move(fyne.NewPos(0, 0))
		o.Resize(size)
	}
}

func newBoundedVScroll(content fyne.CanvasObject, maxHeight float32) *fyne.Container {
	sc := container.NewVScroll(content)
	return container.New(boundedScrollLayout{content: content, maxHeight: maxHeight}, sc)
}

// flowWrapLayout arranges variable-width chips left-to-right and wraps cleanly onto additional
// rows using each chip's natural MinSize so labels never collide or bleed across neighbors.
type flowWrapLayout struct {
	pad       float32
	lastWidth float32
}

func (l *flowWrapLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if size.Width > 0 {
		l.lastWidth = size.Width
	}
	var x, y, rowH float32
	for _, o := range objects {
		if !o.Visible() {
			continue
		}
		m := o.MinSize()
		w := m.Width
		if size.Width > 0 && w > size.Width {
			w = size.Width
		}
		if x > 0 && size.Width > 0 && x+w > size.Width {
			x = 0
			y += rowH + l.pad
			rowH = 0
		}
		o.Move(fyne.NewPos(x, y))
		o.Resize(fyne.NewSize(w, m.Height))
		x += w + l.pad
		if m.Height > rowH {
			rowH = m.Height
		}
	}
}

func (l *flowWrapLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	width := l.lastWidth
	var x, y, rowH, maxW float32
	for _, o := range objects {
		if !o.Visible() {
			continue
		}
		m := o.MinSize()
		w := m.Width
		if width > 0 && w > width {
			w = width
		}
		if x > 0 && width > 0 && x+w > width {
			x = 0
			y += rowH + l.pad
			rowH = 0
		}
		if x+w > maxW {
			maxW = x + w
		}
		x += w + l.pad
		if m.Height > rowH {
			rowH = m.Height
		}
	}
	if maxW > 200 {
		maxW = 200
	}
	return fyne.NewSize(maxW, y+rowH)
}

// NewThreadsView constructs the Threads side-panel view over bridge.
func NewThreadsView(bridge BridgeClient, status *StatusBar) *ThreadsView {
	content := container.NewVBox(widget.NewLabel("No workspace is focused."))
	scroll := container.NewVScroll(content)
	detailTop := container.NewVBox()
	chatBox := container.NewVBox()
	chatScroll := container.NewVScroll(chatBox)
	chatHost := container.NewStack(chatScroll)
	approvalBox := container.NewVBox()
	approvalArea := newBoundedVScroll(approvalBox, 340)
	approvalArea.Hide()

	v := &ThreadsView{
		bridge:              bridge,
		status:              status,
		scopeFilter:         scopeWorkspace,
		autoBindFocusedPane: true,
		autoForkOnBudget:    true,
		content:             content,
		scroll:              scroll,
		detailTop:           detailTop,
		chatHost:            chatHost,
		chatBox:             chatBox,
		chatScroll:          chatScroll,
		approvalBox:         approvalBox,
		approvalArea:        approvalArea,
		chatFollowBottom:    true,
		voiceRec:            NewVoiceRecorder(),
		audioPlayer:         NewAudioPlayer(),
	}
	v.chatScroll.OnScrolled = func(pos fyne.Position) {
		v.updateScrollFollow(pos)
	}

	v.promptEntry = newPromptEntry(func() {
		v.submitComposer()
	}, func() {
		v.steerComposer()
	}, func() bool {
		return v.TryPasteAttachment()
	})
	v.promptEntry.SetPlaceHolder("Message the agent (Ctrl+Enter to send)")
	v.promptEntry.SetMinRowsVisible(2)
	v.promptEntry.OnChanged = func(text string) {
		v.onPromptChanged(text)
	}
	v.chipsBox = container.New(&flowWrapLayout{pad: 4})
	v.chipsBox.Hide()
	v.executionTarget = executionTargetLocal
	v.targetBtn = widget.NewButton("This Computer ▾", func() {
		v.showTargetSelectorDialog()
	})
	v.addContextBtn = widget.NewButton("+ Add Context", func() {
		v.showAddContextMenu()
	})
	v.voiceBtn = widget.NewButtonWithIcon("", micIconResource(), func() {
		_ = v.ToggleVoiceRecording()
	})
	v.voiceBtn.Importance = widget.MediumImportance
	v.voiceCancelBtn = widget.NewButtonWithIcon("", theme.CancelIcon(), func() {
		v.CancelVoiceRecording()
	})
	v.voiceCancelBtn.Importance = widget.LowImportance
	v.voiceCancelBtn.Hide()
	prevBtn := widget.NewButton("↑ Prev", func() {
		v.promptEntry.SetText(v.HistoryPrev(v.promptEntry.Text))
	})
	nextBtn := widget.NewButton("↓ Next", func() {
		v.promptEntry.SetText(v.HistoryNext(v.promptEntry.Text))
	})
	sendBtn := widget.NewButton("Send", func() {
		v.submitComposer()
	})
	sendBtn.Importance = widget.HighImportance
	cancelBtn := widget.NewButton("Cancel", func() {
		_ = v.Cancel()
	})
	micCol := container.NewVBox(v.voiceBtn, v.voiceCancelBtn)
	actionCol := container.NewVBox(sendBtn, cancelBtn)
	promptRow := container.NewBorder(nil, nil, nil, container.NewHBox(micCol, actionCol), v.promptEntry)
	bottomBar := container.NewBorder(
		nil, nil,
		container.NewHBox(v.targetBtn, v.addContextBtn),
		container.NewHBox(prevBtn, nextBtn),
		nil,
	)
	composerBg := canvas.NewRectangle(colorDarkBg)
	composerBody := container.NewVBox(
		widget.NewSeparator(),
		v.chipsBox,
		promptRow,
		bottomBar,
	)
	v.detailBottom = container.NewStack(composerBg, composerBody)
	centerArea := container.NewBorder(nil, v.approvalArea, nil, nil, v.chatHost)
	v.detailView = container.NewBorder(v.detailTop, v.detailBottom, nil, nil, centerArea)
	v.root = container.NewStack(v.scroll)
	return v
}

// SetClipboardAttachmentReader overrides the OS clipboard attachment reader (used by tests).
func (v *ThreadsView) SetClipboardAttachmentReader(fn func() (ClipboardAttachment, bool)) {
	v.mu.Lock()
	v.clipboardReader = fn
	v.mu.Unlock()
}

// TryPasteAttachment inspects the OS clipboard for an image or file/folder URI list and attaches
// it as a pending context chip, returning true if handled so normal text paste is skipped
// (REQ-CTX-007, REQ-DSK-009).
func (v *ThreadsView) TryPasteAttachment() bool {
	v.mu.RLock()
	reader := v.clipboardReader
	v.mu.RUnlock()
	if reader == nil {
		reader = readSystemClipboardAttachment
	}
	att, ok := reader()
	if !ok {
		return false
	}
	attached := 0
	for _, p := range att.Paths {
		kind, valid := classifyPathAttachmentKind(p)
		if !valid {
			continue
		}
		if err := v.AddPendingAttachment(kind, p); err == nil {
			attached++
		}
	}
	if attached > 0 {
		if v.status != nil {
			if attached == 1 {
				v.status.SetStatus("Attached from clipboard: " + SanitizeLine(filepath.Base(att.Paths[0]), 60))
			} else {
				v.status.SetStatus(fmt.Sprintf("Attached %d items from clipboard", attached))
			}
		}
		return true
	}
	if len(att.ImageBytes) > 0 {
		saved, err := savePastedImage(att.ImageMIME, att.ImageBytes)
		if err != nil {
			if v.status != nil {
				v.status.ShowError(err)
			}
			return true
		}
		if err := v.AddPendingAttachment(ctxKindImage, saved); err == nil {
			if v.status != nil {
				v.status.SetStatus("Image pasted & attached")
			}
			return true
		}
	}
	return false
}

func (v *ThreadsView) copyChatText(text string) {
	if text == "" {
		return
	}
	if app := fyne.CurrentApp(); app != nil && app.Clipboard() != nil {
		app.Clipboard().SetContent(text)
	}
	if v.status != nil {
		v.status.SetStatus("Copied to clipboard")
	}
}

func chatRoleTitle(role string) string {
	switch role {
	case roleUser:
		return "You"
	case roleAssistant:
		return "Assistant"
	case roleSystemNote:
		return "System"
	default:
		return role
	}
}

// SetOnApprovalChange registers a callback invoked after an inline approval is answered.
func (v *ThreadsView) SetOnApprovalChange(fn func()) {
	v.mu.Lock()
	v.onApprovalChange = fn
	v.mu.Unlock()
}

// SetOnOpenAgents registers a callback invoked when the user runs `/agents` in chat (REQ-DSK-017).
func (v *ThreadsView) SetOnOpenAgents(fn func()) {
	v.mu.Lock()
	v.onOpenAgents = fn
	v.mu.Unlock()
}

// SetOnOpenHooks registers a callback invoked when the user runs `/hooks` in chat (REQ-DSK-017).
func (v *ThreadsView) SetOnOpenHooks(fn func()) {
	v.mu.Lock()
	v.onOpenHooks = fn
	v.mu.Unlock()
}

// SetOnOpenIndex registers a callback invoked when the user runs `/index` in chat (REQ-IDX-006).
func (v *ThreadsView) SetOnOpenIndex(fn func()) {
	v.mu.Lock()
	v.onOpenIndex = fn
	v.mu.Unlock()
}

// SetOnOpenSettings registers a callback invoked when the user runs `/settings` in chat (REQ-CFG-006).
func (v *ThreadsView) SetOnOpenSettings(fn func()) {
	v.mu.Lock()
	v.onOpenSettings = fn
	v.mu.Unlock()
}

// SetOnOpenOnboarding registers a callback invoked when the user runs `/onboarding` in chat (REQ-ONB-001).
func (v *ThreadsView) SetOnOpenOnboarding(fn func()) {
	v.mu.Lock()
	v.onOpenOnboarding = fn
	v.mu.Unlock()
}

// SetOnJumpWorktree registers a callback invoked from `/context` subagent worktree jump buttons (REQ-AGP-006).
func (v *ThreadsView) SetOnJumpWorktree(fn func(worktreeID string)) {
	v.mu.Lock()
	v.onJumpWorktree = fn
	v.mu.Unlock()
}

// SetCWDProvider registers a callback providing the default directory for NewThread.
func (v *ThreadsView) SetCWDProvider(fn func() string) {
	v.mu.Lock()
	v.cwdProvider = fn
	v.mu.Unlock()
}

// SetHomeDir records the user's home directory and loads persisted per-thread drafts.
func (v *ThreadsView) SetHomeDir(dir string) {
	v.mu.Lock()
	v.homeDir = dir
	v.draftsLoaded = false
	v.initDraftsFromDiskLocked()
	v.mu.Unlock()
}

// SetOnApprovalsCount registers a callback notified whenever total pending approvals across
// all threads changes (driving the `Threads (⚠ N)` tab badge).
func (v *ThreadsView) SetOnApprovalsCount(fn func(count int)) {
	v.mu.Lock()
	v.onApprovalsCount = fn
	v.mu.Unlock()
}

// PromptEntry returns the composer entry as fyne.Shortcutable for shortcut testing.
func (v *ThreadsView) PromptEntry() fyne.Shortcutable { return v.promptEntry }

const (
	syntheticMediaPromptText = "See attached media."
	syntheticVoicePromptText = "Listen to the attached voice note and respond to the user's request."
)

func isSyntheticMediaPrompt(s string) bool {
	t := strings.TrimSpace(s)
	return t == syntheticMediaPromptText || t == syntheticVoicePromptText
}

func displayThreadTitle(raw, fallbackID string, maxLen int) string {
	clean := SanitizeLine(raw, maxLen)
	switch {
	case strings.HasPrefix(clean, "Listen to the attached voice note"):
		return "Voice note"
	case clean == syntheticMediaPromptText:
		return "Media attachment"
	case clean == "":
		return fallbackID
	default:
		return clean
	}
}

func syntheticPromptForAttachments(atts []PendingAttachment) string {
	if len(atts) > 0 {
		allAudio := true
		for _, a := range atts {
			if a.Kind != ctxKindAudio {
				allAudio = false
				break
			}
		}
		if allAudio {
			return syntheticVoicePromptText
		}
	}
	return syntheticMediaPromptText
}

func (v *ThreadsView) submitComposer() {
	v.mu.RLock()
	recording := v.voiceRec != nil && v.voiceRec.IsRecording()
	v.mu.RUnlock()
	if recording {
		if err := v.ToggleVoiceRecording(); err != nil {
			return
		}
	}

	raw := v.promptEntry.Text
	trimmed := strings.TrimSpace(raw)
	v.mu.RLock()
	hasPending := len(v.pendingAttachments) > 0
	v.mu.RUnlock()
	if trimmed == "" && !hasPending {
		return
	}
	if trimmed == cmdCompact || strings.HasPrefix(trimmed, cmdCompact+" ") {
		v.promptEntry.SetText("")
		go func() {
			_ = v.SendPrompt(trimmed)
		}()
		return
	}
	if err := v.SendPrompt(raw); err == nil {
		v.promptEntry.SetText("")
	}
}

func (v *ThreadsView) steerComposer() {
	raw := v.promptEntry.Text
	if err := v.SteerNow(raw); err == nil && strings.TrimSpace(raw) != "" {
		v.promptEntry.SetText("")
	}
}

// QueuedPrompts returns the follow-up prompts currently queued for the active thread.
func (v *ThreadsView) QueuedPrompts() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	q := v.queuedPrompts[v.activeThreadID]
	out := make([]string, len(q))
	for i, item := range q {
		out[i] = item.Text
	}
	return out
}

// ClearQueuedPrompts removes all queued follow-up prompts for the active thread.
func (v *ThreadsView) ClearQueuedPrompts() {
	v.mu.Lock()
	tid := v.activeThreadID
	if tid != "" {
		delete(v.queuedPrompts, tid)
		delete(v.steerPending, tid)
	}
	v.mu.Unlock()
	if tid != "" {
		v.renderDetail()
	}
}

// SteerNow interrupts the currently running turn on the active thread and immediately dispatches
// text (plus any already-queued follow-up prompts) as soon as the daemon settles to idle.
func (v *ThreadsView) SteerNow(text string) error {
	tid := v.ActiveThreadID()
	if tid == "" || v.bridge == nil {
		return nil
	}
	text = strings.TrimSpace(text)
	v.mu.Lock()
	if text != "" {
		pending := append([]PendingAttachment(nil), v.pendingAttachments...)
		v.pendingAttachments = nil
		v.enqueuePromptLocked(tid, text, pending)
		v.recordPromptLocked(text)
		if v.drafts != nil {
			delete(v.drafts, tid)
		}
		if v.maxStepsHit != nil {
			delete(v.maxStepsHit, tid)
		}
	}
	hasQueued := len(v.queuedPrompts[tid]) > 0
	isRunning := v.activeThreadID == tid && (v.activeDetail.State == stateRunning || v.activeDetail.State == stateAwaitingApproval || len(v.pendingApprovals) > 0)
	if hasQueued && isRunning {
		if v.steerPending == nil {
			v.steerPending = make(map[string]bool)
		}
		v.steerPending[tid] = true
	}
	v.mu.Unlock()

	if !hasQueued {
		return nil
	}
	v.FlushDrafts()
	v.renderContextChips()

	if !isRunning {
		v.mu.Lock()
		joined, atts := v.popQueuedPromptsLocked(tid)
		v.mu.Unlock()
		if joined != "" {
			go v.dispatchQueuedPrompt(tid, joined, atts)
		}
		v.renderDetail()
		return nil
	}

	if v.status != nil {
		v.status.SetStatus("Interrupting current turn to send your message…")
	}
	v.clearApprovalsForThread(tid)
	if err := callJSON(v.bridge, "thread.cancel", map[string]string{paramThreadID: tid}, nil); err != nil {
		// If the turn already finished before cancel arrived, dispatch immediately.
		v.mu.Lock()
		joined, atts := v.popQueuedPromptsLocked(tid)
		delete(v.steerPending, tid)
		v.mu.Unlock()
		if joined != "" {
			go v.dispatchQueuedPrompt(tid, joined, atts)
		}
	}
	v.renderDetail()
	return nil
}

func (v *ThreadsView) enqueuePromptLocked(threadID, text string, atts []PendingAttachment) {
	if v.queuedPrompts == nil {
		v.queuedPrompts = make(map[string][]queuedPrompt)
	}
	v.queuedPrompts[threadID] = append(v.queuedPrompts[threadID], queuedPrompt{
		Text:        text,
		Attachments: atts,
	})
}

func (v *ThreadsView) popQueuedPromptsLocked(threadID string) (string, []PendingAttachment) {
	items := v.queuedPrompts[threadID]
	if len(items) == 0 {
		return "", nil
	}
	delete(v.queuedPrompts, threadID)
	parts := make([]string, 0, len(items))
	var atts []PendingAttachment
	for _, it := range items {
		if t := strings.TrimSpace(it.Text); t != "" {
			parts = append(parts, t)
		}
		atts = append(atts, it.Attachments...)
	}
	return strings.Join(parts, "\n\n"), atts
}

func (v *ThreadsView) dispatchQueuedPrompt(threadID, text string, atts []PendingAttachment) {
	if threadID == "" || strings.TrimSpace(text) == "" || v.bridge == nil {
		return
	}
	params := map[string]any{
		paramThreadID:    threadID,
		paramText:        text,
		paramClientMsgID: newClientMsgID(),
	}
	if len(atts) > 0 {
		wireAtts := make([]map[string]any, 0, len(atts))
		for _, a := range atts {
			wireAtts = append(wireAtts, map[string]any{"kind": a.Kind, "ref": a.Ref})
		}
		params["attachments"] = wireAtts
	}

	var sendErr error
	for attempt := range 10 {
		sendErr = callJSON(v.bridge, "thread.send", params, nil)
		if sendErr == nil {
			break
		}
		if !strings.Contains(sendErr.Error(), "CONFLICT") && !strings.Contains(sendErr.Error(), "a turn is running") {
			break
		}
		if attempt < 9 {
			time.Sleep(150 * time.Millisecond)
		}
	}
	if sendErr != nil {
		// Restore back to the queue on transient failure so the user's message is never lost.
		v.mu.Lock()
		v.enqueuePromptLocked(threadID, text, atts)
		v.mu.Unlock()
		if v.status != nil {
			v.status.ShowError(sendErr)
		}
		runOnUI(v.renderDetail)
		return
	}

	v.mu.Lock()
	v.autoForkDepth = 0
	if v.activeThreadID == threadID {
		v.activeDetail.State = stateRunning
		v.chatFollowBottom = true
		v.messages = append(v.messages, ThreadMessage{
			Role:        roleUser,
			Text:        SanitizeMultiline(text),
			Attachments: pendingToMessageAttachments(atts),
		})
	}
	v.mu.Unlock()
	if v.status != nil {
		v.status.ClearError()
		v.status.SetStatus("Sent queued message")
	}
	runOnUI(v.renderDetail)
}

// Object returns the top-level Threads widget.
func (v *ThreadsView) Object() fyne.CanvasObject { return v.root }

// DetailLayout returns the Border container used for the open thread view (fixed header,
// scrollable chat, and fixed bottom composer).
func (v *ThreadsView) DetailLayout() fyne.CanvasObject { return v.detailView }

// InlineApprovalIDs returns the IDs of approvals currently displayed inline inside the open chat.
func (v *ThreadsView) InlineApprovalIDs() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]string, 0, len(v.pendingApprovals))
	for _, a := range v.pendingApprovals {
		out = append(out, a.ID)
	}
	return out
}

// Rows returns the last fetched workspace-scoped thread rows.
func (v *ThreadsView) Rows() []desktop.ThreadRow {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]desktop.ThreadRow, len(v.rows))
	copy(out, v.rows)
	return out
}

// ActiveThreadID returns the currently opened thread ID, or "" when showing the list.
func (v *ThreadsView) ActiveThreadID() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.activeThreadID
}

// IsThreadRunning reports whether threadID is currently executing a turn (REQ-DSK-014).
func (v *ThreadsView) IsThreadRunning(threadID string) bool {
	if threadID == "" {
		return false
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.activeThreadID == threadID && (v.activeDetail.State == stateRunning || v.activeDetail.AttentionState == stateWorking) {
		return true
	}
	for _, r := range v.rows {
		if r.ID == threadID && (r.State == stateRunning || r.Attention == stateWorking) {
			return true
		}
	}
	return false
}

// AttachBlockMention queues `@block:<id>` as a pending attachment and preloads the mention
// into the thread composer (REQ-DSK-013).
func (v *ThreadsView) AttachBlockMention(blockID, label string) {
	blockID = strings.TrimSpace(blockID)
	if blockID == "" {
		return
	}
	display := SanitizeLine(label, 36)
	if display == "" {
		display = blockID
	}
	v.mu.Lock()
	exists := false
	for _, existing := range v.pendingAttachments {
		if existing.Kind == "block" && existing.Ref == blockID {
			exists = true
			break
		}
	}
	if !exists {
		v.pendingAttachments = append(v.pendingAttachments, PendingAttachment{
			Kind:  "block",
			Ref:   blockID,
			Label: "@block:" + display,
		})
	}
	entry := v.promptEntry
	v.mu.Unlock()

	if entry != nil {
		mention := "@block:" + blockID
		cur := entry.Text
		if !strings.Contains(cur, mention) {
			if cur != "" && !strings.HasSuffix(cur, " ") && !strings.HasSuffix(cur, "\n") {
				cur += " "
			}
			entry.SetText(cur + mention + " ")
		}
	}
	v.renderContextChips()
}

// Messages returns the loaded messages for the currently opened thread.
func (v *ThreadsView) Messages() []ThreadMessage {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]ThreadMessage, len(v.messages))
	copy(out, v.messages)
	return out
}

// Plan returns the live structured plan steps for the currently opened thread (REQ-HRN-006).
func (v *ThreadsView) Plan() []desktop.PlanStep {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]desktop.PlanStep, len(v.activePlan))
	copy(out, v.activePlan)
	return out
}

// ConfinementNotice returns the active thread's sandbox/egress disclosure text.
func (v *ThreadsView) ConfinementNotice() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.confinement
}

// ActiveModel returns the currently selected model ID (used for new threads and model switching).
func (v *ThreadsView) ActiveModel() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.activeModel
}

// ActiveMode returns the currently selected permission mode (defaulting to "auto-edit" so
// in-repo edits flow smoothly while Exec/Network still ask).
func (v *ThreadsView) ActiveMode() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.activeMode == "" {
		return modeAutoEdit
	}
	return v.activeMode
}

func isExistingDir(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// ActiveCWD returns the active thread's CWD, or the automatically resolved base CWD for new
// threads: first existing attached workspace folder > existing focused pane CWD > homeDir > "/".
func (v *ThreadsView) ActiveCWD() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.activeThreadID != "" && v.activeDetail.CWD != "" {
		return v.activeDetail.CWD
	}
	for _, it := range v.workspaceContext {
		if it.Kind == ctxKindFolder && isExistingDir(it.Path) {
			return it.Path
		}
	}
	if v.cwdProvider != nil {
		if c := v.cwdProvider(); isExistingDir(c) {
			return c
		}
	}
	if v.homeDir != "" {
		return v.homeDir
	}
	return "/"
}

// SelectMode selects the permission mode ("ask", "normal", "auto-edit", or "full-auto" inside
// an active worktree) for new threads and, if a thread is currently open, updates its mode via
// `thread.update` (DD-024, REQ-ORC-004).
func (v *ThreadsView) SelectMode(mode string) error {
	mode = strings.TrimSpace(mode)
	switch mode {
	case modeAsk, defaultMode, modeAutoEdit, modeFullAuto:
	default:
		return fmt.Errorf("unsupported thread mode %q", mode)
	}
	v.mu.Lock()
	tid := v.activeThreadID
	v.mu.Unlock()

	if tid != "" && v.bridge != nil {
		if err := v.bridge.SetThreadMode(tid, mode); err != nil {
			if v.status != nil {
				v.status.SetStatus("switch mode failed: " + SanitizeLine(err.Error(), 120))
			}
			return err
		}
	}

	v.mu.Lock()
	v.activeMode = mode
	if v.activeThreadID == tid && tid != "" {
		v.activeDetail.Mode = mode
	}
	v.mu.Unlock()

	if v.status != nil {
		v.status.SetStatus("mode: " + mode)
	}
	if tid != "" {
		v.renderDetail()
	} else {
		v.renderList()
	}
	return nil
}

// SetCreateWithWorktree toggles whether new threads created from the Threads panel request
// an isolated git worktree (`worktree: true` on `thread.create`, REQ-WT-001).
func (v *ThreadsView) SetCreateWithWorktree(enabled bool) {
	v.mu.Lock()
	v.createWithWorktree = enabled
	v.mu.Unlock()
}

// CreateWithWorktree reports whether new threads will request a git worktree.
func (v *ThreadsView) CreateWithWorktree() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.createWithWorktree
}

// CreateThread creates a new thread using an explicit optional CWD (expanding "~/") or
// automatically resolved CWD (ActiveCWD / SSH remote CWD) and mode, then opens it immediately
// (DD-024, DD-028, REQ-DSK-009).
func (v *ThreadsView) CreateThread(cwd, mode string) error {
	if v.bridge == nil {
		return nil
	}
	v.mu.Lock()
	wsID := v.workspaceID
	homeDir := v.homeDir
	wantWorktree := v.createWithWorktree
	if mode != "" {
		v.activeMode = mode
	}
	v.mu.Unlock()

	dir := expandHomePath(cwd, homeDir)
	if dir == "" {
		dir = v.ActiveCWD()
	}
	chosenMode := mode
	if chosenMode == "" {
		chosenMode = v.ActiveMode()
	}

	target := v.ExecutionTarget()
	if strings.HasPrefix(target, "ssh:") {
		dir = v.remoteCWDForTarget(target)
	}
	params := map[string]any{
		paramCWD:           dir,
		"mode":             chosenMode,
		"execution_target": target,
	}
	if wantWorktree && !strings.HasPrefix(target, "ssh:") {
		params["worktree"] = true
	}
	if wsID != "" {
		params["workspace"] = wsID
	}
	if m := v.ActiveModel(); m != "" {
		params["model"] = m
	}
	v.mu.RLock()
	autoBind := v.autoBindFocusedPane
	paneProv := v.focusedPaneProvider
	v.mu.RUnlock()
	if autoBind && paneProv != nil {
		if pid := strings.TrimSpace(paneProv()); pid != "" {
			params["pane_ids"] = []string{pid}
		}
	}
	var created struct {
		ID              string  `json:"id"`
		WorktreeID      *string `json:"worktree_id"`
		WorktreeRefused *struct {
			Reason  string `json:"reason"`
			Message string `json:"message"`
		} `json:"worktree_refused"`
	}
	if err := callJSON(v.bridge, "thread.create", params, &created); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	if created.WorktreeRefused != nil && v.status != nil {
		v.status.SetStatus("Worktree skipped: " + SanitizeLine(created.WorktreeRefused.Message, 120))
	} else if created.WorktreeID != nil && *created.WorktreeID != "" && v.status != nil {
		v.status.SetStatus("Worktree created: " + SanitizeLine(*created.WorktreeID, 48))
	}
	if created.ID != "" {
		if pids, ok := params["pane_ids"].([]string); ok && len(pids) > 0 {
			_, _ = v.bridge.ThreadPanesAttach(created.ID, pids, pids[0])
		}
		return v.OpenThread(created.ID)
	}
	return nil
}

// Providers returns the sorted provider IDs available in the loaded model catalog ("all" first).
func (v *ThreadsView) Providers() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	seen := make(map[string]struct{})
	out := make([]string, 0, 4)
	for _, m := range v.models {
		if m.Provider == "" {
			continue
		}
		if _, ok := seen[m.Provider]; !ok {
			seen[m.Provider] = struct{}{}
			out = append(out, m.Provider)
		}
	}
	sort.Strings(out)
	return append([]string{providerAll}, out...)
}

// FilteredModels returns models matching the active provider filter (or all models when "all"/empty).
func (v *ThreadsView) FilteredModels() []desktop.ModelView {
	v.mu.RLock()
	defer v.mu.RUnlock()
	prov := v.selectedProvider
	out := make([]desktop.ModelView, 0, len(v.models))
	for _, m := range v.models {
		if prov == "" || prov == providerAll || m.Provider == prov {
			out = append(out, m)
		}
	}
	return out
}

// RefreshModels loads the daemon's model catalog and default model route.
func (v *ThreadsView) RefreshModels(refresh bool) error {
	if v.bridge == nil {
		return nil
	}
	models, err := v.bridge.Models(refresh)
	if err != nil {
		if v.status != nil {
			v.status.SetStatus("models list failed: " + SanitizeLine(err.Error(), 120))
		}
		return err
	}
	def, _ := v.bridge.DefaultModel()

	v.mu.Lock()
	v.models = models
	if v.selectedProvider == "" {
		v.selectedProvider = providerAll
	}
	if v.activeModel == "" && def != "" {
		v.activeModel = def
	}
	active := v.activeThreadID
	v.mu.Unlock()

	if active != "" {
		runOnUI(v.renderDetail)
	} else {
		runOnUI(v.renderList)
	}
	return nil
}

// SelectProvider filters the model selector to a specific provider ("all" shows every provider).
// SelectProvider filters the model picker to provider ("all" shows every provider) and
// automatically selects the first available model of that provider when the active model
// belongs to a different provider.
func (v *ThreadsView) SelectProvider(provider string) {
	if provider == "" {
		provider = providerAll
	}
	v.mu.Lock()
	v.selectedProvider = provider
	curModel := v.activeModel
	active := v.activeThreadID
	v.mu.Unlock()

	filtered := v.FilteredModels()
	if len(filtered) > 0 {
		found := false
		for _, m := range filtered {
			if m.ID == curModel {
				found = true
				break
			}
		}
		if !found {
			if err := v.SelectModel(filtered[0].ID); err == nil {
				return
			}
		}
	}
	if active != "" {
		v.renderDetail()
	} else {
		v.renderList()
	}
}

// SelectModel selects modelID for new threads and, if a thread is currently open, updates its
// active model via `thread.set_model`.
func (v *ThreadsView) SelectModel(modelID string) error {
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return errors.New("model id is required")
	}
	v.mu.Lock()
	tid := v.activeThreadID
	v.mu.Unlock()

	if tid != "" && v.bridge != nil {
		if err := v.bridge.SetThreadModel(tid, modelID); err != nil {
			if v.status != nil {
				v.status.SetStatus("switch model failed: " + SanitizeLine(err.Error(), 120))
			}
			return err
		}
	}

	v.mu.Lock()
	v.activeModel = modelID
	if v.activeThreadID == tid && tid != "" {
		v.activeDetail.Model = modelID
	}
	v.mu.Unlock()

	if v.status != nil {
		v.status.SetStatus("model: " + SanitizeLine(modelID, 80))
	}
	if tid != "" {
		v.renderDetail()
	} else {
		v.renderList()
	}
	return nil
}

// PromptHistory returns a copy of the recorded prompt history for the current session/thread.
func (v *ThreadsView) PromptHistory() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]string, len(v.promptHistory))
	copy(out, v.promptHistory)
	return out
}

// HistoryPrev steps backward through prompt history, preserving the unsent draft on the first step.
func (v *ThreadsView) HistoryPrev(current string) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.promptHistory) == 0 {
		return current
	}
	if !v.histActive {
		v.histDraft = current
		v.histIdx = len(v.promptHistory) - 1
		v.histActive = true
	} else if v.histIdx > 0 {
		v.histIdx--
	}
	return v.promptHistory[v.histIdx]
}

// HistoryNext steps forward through prompt history, restoring the draft past the newest entry.
func (v *ThreadsView) HistoryNext(current string) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.histActive {
		return current
	}
	if v.histIdx < len(v.promptHistory)-1 {
		v.histIdx++
		return v.promptHistory[v.histIdx]
	}
	v.histActive = false
	v.histIdx = len(v.promptHistory)
	return v.histDraft
}

func (v *ThreadsView) seedPromptHistoryLocked(msgs []ThreadMessage) {
	seen := make(map[string]struct{}, len(v.promptHistory))
	for _, existing := range v.promptHistory {
		seen[existing] = struct{}{}
	}
	for _, m := range msgs {
		if m.Role != roleUser {
			continue
		}
		text := strings.TrimSpace(m.Text)
		if text == "" {
			continue
		}
		if _, ok := seen[text]; ok {
			continue
		}
		seen[text] = struct{}{}
		v.promptHistory = append(v.promptHistory, text)
	}
	v.histActive = false
	v.histIdx = len(v.promptHistory)
	v.histDraft = ""
}

func (v *ThreadsView) recordPromptLocked(text string) {
	if text == "" {
		return
	}
	if n := len(v.promptHistory); n == 0 || v.promptHistory[n-1] != text {
		v.promptHistory = append(v.promptHistory, text)
	}
	v.histActive = false
	v.histIdx = len(v.promptHistory)
	v.histDraft = ""
}

// Refresh fetches workspace-scoped threads via Bridge.Threads (REQ-ORC-003) and renders the list.
func (v *ThreadsView) Refresh(workspaceID string) error {
	v.mu.Lock()
	v.workspaceID = workspaceID
	active := v.activeThreadID
	v.mu.Unlock()

	_ = v.refreshWorkspaceContext(workspaceID)

	if active != "" {
		return v.OpenThread(active)
	}
	if workspaceID == "" {
		v.mu.Lock()
		v.rows = nil
		v.mu.Unlock()
		v.renderList()
		return nil
	}
	if v.bridge == nil {
		return nil
	}

	v.mu.RLock()
	scope := v.scopeFilter
	tabProv := v.focusedTabProvider
	paneProv := v.focusedPaneProvider
	v.mu.RUnlock()

	var (
		rows []desktop.ThreadRow
		err  error
	)
	switch scope {
	case scopeTab:
		tabID := ""
		if tabProv != nil {
			tabID = tabProv()
		}
		rows, err = v.bridge.ThreadsFiltered(workspaceID, tabID, "")
	case scopePane:
		paneID := ""
		if paneProv != nil {
			paneID = paneProv()
		}
		rows, err = v.bridge.ThreadsFiltered(workspaceID, "", paneID)
	default:
		rows, err = v.bridge.Threads(workspaceID)
	}
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.mu.Lock()
	v.rows = rows
	v.mu.Unlock()

	v.renderList()
	return nil
}

// OpenThread paginates thread.get, focuses the thread via thread.focus, and renders the transcript
// with its sandbox confinement notice (REQ-SBX-003, REQ-SBX-006).
func (v *ThreadsView) OpenThread(threadID string) error {
	return v.openThread(threadID, false)
}

// openThread loads and opens threadID. When marshalUI is true (background goroutines such as
// auto-fork), all Fyne widget updates are marshaled onto the UI thread via runOnUI.
func (v *ThreadsView) openThread(threadID string, marshalUI bool) error {
	if v.bridge == nil || threadID == "" {
		return nil
	}
	var detail ThreadDetail
	msgs := make([]ThreadMessage, 0)
	var artifacts []desktop.ThreadArtifactView
	cursor := ""
	for {
		params := map[string]any{
			paramThreadID: threadID,
			paramIncMsgs:  true,
			paramLimit:    threadPageLimit,
		}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var resp threadGetResponse
		if err := callJSON(v.bridge, "thread.get", params, &resp); err != nil {
			if v.status != nil {
				v.status.ShowError(err)
			}
			return err
		}
		detail = resp.ThreadDetail
		if len(resp.Artifacts) > 0 {
			artifacts = resp.Artifacts
		}
		for _, m := range resp.Messages {
			role := SanitizeLine(m.Role, 24)
			text := SanitizeMultiline(extractMessageText(m))
			atts := append([]MessageAttachment(nil), m.Attachments...)
			if role == roleUser && len(atts) > 0 {
				text = StripInlineMediaAttachmentTags(text, atts)
				if isSyntheticMediaPrompt(text) {
					text = ""
				}
			}
			// Skip empty assistant turns (tool-call-only placeholders) so the chat never fills
			// with blank "assistant:" rows, while preserving media-only user turns.
			if strings.TrimSpace(text) == "" && len(atts) == 0 {
				continue
			}
			if role == roleSystemNote {
				msgs = append(msgs, ThreadMessage{
					Role: roleSystemNote,
					Text: "✦ Compacted context summary:\n\n" + text,
				})
				continue
			}
			if role == roleUser && strings.TrimSpace(text) == autoForkContinuationMsg {
				msgs = append(msgs, ThreadMessage{
					Role: roleStatus,
					Text: autoForkContinuationNote,
				})
				continue
			}
			msgs = append(msgs, ThreadMessage{
				Role:        role,
				Text:        text,
				Attachments: atts,
			})
		}
		if resp.NextCursor == nil || *resp.NextCursor == "" {
			break
		}
		cursor = *resp.NextCursor
	}

	notice := BuildConfinementNotice(detail)
	v.mu.Lock()
	v.initDraftsFromDiskLocked()
	prev := v.activeThreadID
	v.activeThreadID = threadID
	v.activeDetail = detail
	v.chatFollowBottom = true
	v.activePlan = append([]desktop.PlanStep(nil), detail.Plan...)
	v.activeArtifacts = append([]desktop.ThreadArtifactView(nil), artifacts...)
	v.messages = msgs
	v.confinement = notice
	if detail.Model != "" {
		v.activeModel = detail.Model
	}
	if detail.Mode != "" {
		v.activeMode = detail.Mode
	}
	if strings.TrimSpace(detail.ExecutionTarget) != "" {
		v.executionTarget = strings.TrimSpace(detail.ExecutionTarget)
	} else {
		v.executionTarget = executionTargetLocal
	}
	v.seedPromptHistoryLocked(msgs)
	restoredDraft := v.drafts[threadID]
	v.mu.Unlock()
	v.refreshTargetButton()

	if prev != threadID {
		v.detachAgentTerminal()
		v.mu.Lock()
		v.agentTermVisible = false
		v.agentTermDismissed = false
		v.mu.Unlock()
		v.FlushDrafts()
		_ = callJSON(v.bridge, "thread.focus", map[string]any{paramThreadID: threadID}, nil)
	}
	v.loadApprovalsForThread(threadID)
	v.loadBoundPanesForThread(threadID)
	v.mu.RLock()
	onReady := v.onAgentTerminalReady
	onClear := v.onAgentTerminalClear
	v.mu.RUnlock()

	applyUI := func() {
		if prev != threadID {
			v.restorePromptDraft(restoredDraft)
		}
		if detail.AgentSessionID != "" {
			if onReady != nil {
				onReady(threadID, detail.Title, detail.AgentSessionID, false)
			}
		} else if onClear != nil {
			onClear()
		}
		v.renderDetail()
	}
	if marshalUI {
		runOnUI(applyUI)
	} else {
		applyUI()
	}
	return nil
}

// LeaveThread unfocuses the currently viewed thread so its turns stop ending idle on this client.
func (v *ThreadsView) LeaveThread() {
	v.FlushDrafts()
	v.detachAgentTerminal()
	v.mu.Lock()
	had := v.activeThreadID
	v.activeThreadID = ""
	v.activePlan = nil
	v.messages = nil
	v.pendingApprovals = nil
	v.boundPanes = nil
	v.agentTermVisible = false
	v.agentTermDismissed = false
	v.confinement = ""
	wsID := v.workspaceID
	cb := v.onBindingsChanged
	onClear := v.onAgentTerminalClear
	v.mu.Unlock()

	if onClear != nil {
		onClear()
	}
	v.restorePromptDraft("")

	if had != "" && v.bridge != nil {
		_ = callJSON(v.bridge, "thread.focus", map[string]any{paramThreadID: nil}, nil)
	}
	if cb != nil {
		cb()
	}
	if wsID != "" {
		_ = v.Refresh(wsID)
	} else {
		v.renderList()
	}
}

// SendPrompt submits text to the currently opened thread with a fresh ULID client_msg_id.
func (v *ThreadsView) SendPrompt(text string) error {
	userText := strings.TrimSpace(text)
	v.mu.RLock()
	hasPendingAtts := len(v.pendingAttachments) > 0
	pendingSnapshot := make([]PendingAttachment, len(v.pendingAttachments))
	copy(pendingSnapshot, v.pendingAttachments)
	v.mu.RUnlock()
	if userText == "" && !hasPendingAtts {
		return errors.New("prompt cannot be empty")
	}
	text = userText
	if text == "" && hasPendingAtts {
		text = syntheticPromptForAttachments(pendingSnapshot)
	}
	threadID := v.ActiveThreadID()
	if threadID == "" {
		return errors.New("no thread is open")
	}
	if v.bridge == nil {
		return nil
	}
	if text == cmdCompact || strings.HasPrefix(text, cmdCompact+" ") {
		focus := strings.TrimSpace(strings.TrimPrefix(text, cmdCompact))
		v.mu.Lock()
		v.recordPromptLocked(text)
		if v.drafts != nil {
			delete(v.drafts, threadID)
		}
		v.mu.Unlock()
		v.FlushDrafts()
		_, err := v.CompactActiveThread(focus)
		return err
	}
	if text == cmdContext {
		v.mu.Lock()
		v.recordPromptLocked(text)
		if v.drafts != nil {
			delete(v.drafts, threadID)
		}
		v.mu.Unlock()
		v.FlushDrafts()
		_, err := v.InspectActiveThreadContext(true)
		return err
	}
	if text == cmdAgents {
		v.mu.RLock()
		cb := v.onOpenAgents
		v.mu.RUnlock()
		if cb != nil {
			cb()
		}
		return nil
	}
	if text == cmdHooks {
		v.mu.RLock()
		cb := v.onOpenHooks
		v.mu.RUnlock()
		if cb != nil {
			cb()
		}
		return nil
	}
	if text == cmdTerminals {
		v.showLinkTerminalsDialog()
		return nil
	}
	if text == cmdIndex {
		v.mu.RLock()
		cb := v.onOpenIndex
		v.mu.RUnlock()
		if cb != nil {
			cb()
		}
		return nil
	}
	if text == cmdSettings {
		v.mu.RLock()
		cb := v.onOpenSettings
		v.mu.RUnlock()
		if cb != nil {
			cb()
		}
		return nil
	}
	if text == cmdOnboarding {
		v.mu.RLock()
		cb := v.onOpenOnboarding
		v.mu.RUnlock()
		if cb != nil {
			cb()
		}
		return nil
	}
	if text == "/agent" || strings.HasPrefix(text, "/agent ") {
		name := strings.TrimSpace(strings.TrimPrefix(text, "/agent"))
		if name == "" {
			v.mu.RLock()
			cb := v.onOpenAgents
			v.mu.RUnlock()
			if cb != nil {
				cb()
			}
			return nil
		}
		if err := v.bridge.SetThreadAgentProfile(threadID, name); err != nil {
			if v.status != nil {
				v.status.ShowError(err)
			}
			return err
		}
		if v.status != nil {
			v.status.SetStatus("Active thread agent profile: " + name)
		}
		return nil
	}
	if rest, ok := strings.CutPrefix(text, "@agent:"); ok {
		parts := strings.SplitN(strings.TrimSpace(rest), " ", 2)
		if len(parts) > 0 && parts[0] != "" {
			if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
				text = fmt.Sprintf("Delegate to subagent profile `%s` via `delegate_subagent` with goal: %s", parts[0], strings.TrimSpace(parts[1]))
			} else {
				text = fmt.Sprintf("Delegate to subagent profile `%s` via `delegate_subagent`.", parts[0])
			}
		}
	}
	v.mu.RLock()
	pending := make([]PendingAttachment, len(v.pendingAttachments))
	copy(pending, v.pendingAttachments)
	v.mu.RUnlock()

	params := map[string]any{
		paramThreadID:    threadID,
		paramText:        text,
		paramClientMsgID: newClientMsgID(),
	}
	if len(pending) > 0 {
		atts := make([]map[string]any, 0, len(pending))
		for _, a := range pending {
			atts = append(atts, map[string]any{"kind": a.Kind, "ref": a.Ref})
		}
		params["attachments"] = atts
	}
	if err := callJSON(v.bridge, "thread.send", params, nil); err != nil {
		if strings.Contains(err.Error(), "CONFLICT") || strings.Contains(err.Error(), "a turn is running") {
			v.mu.Lock()
			v.pendingAttachments = nil
			v.enqueuePromptLocked(threadID, text, pending)
			v.recordPromptLocked(text)
			if v.drafts != nil {
				delete(v.drafts, threadID)
			}
			if v.activeThreadID == threadID {
				v.activeDetail.State = stateRunning
			}
			v.mu.Unlock()
			if v.status != nil {
				v.status.ClearError()
				v.status.SetStatus("Queued — sends when turn ends, or click ⚡ Send now")
			}
			v.FlushDrafts()
			v.renderContextChips()
			v.renderDetail()
			return nil
		}
		if v.status != nil {
			v.status.ShowError(err)
		}
		if strings.Contains(err.Error(), "BUDGET_EXCEEDED") {
			v.refreshBudgetStats(threadID)
		}
		return err
	}
	v.mu.Lock()
	v.pendingAttachments = nil
	v.autoForkDepth = 0
	v.recordPromptLocked(text)
	if v.drafts != nil {
		delete(v.drafts, threadID)
	}
	if v.maxStepsHit != nil {
		delete(v.maxStepsHit, threadID)
	}
	if v.activeThreadID == threadID {
		v.activeDetail.State = stateRunning
		v.chatFollowBottom = true
		v.messages = append(v.messages, ThreadMessage{
			Role:        roleUser,
			Text:        SanitizeMultiline(userText),
			Attachments: pendingToMessageAttachments(pending),
		})
	}
	v.mu.Unlock()
	if v.status != nil {
		v.status.ClearError()
	}
	v.FlushDrafts()
	v.clearApprovalsForThread(threadID)
	v.renderContextChips()
	v.renderDetail()
	return nil
}

// Cancel sends thread.cancel for the currently opened thread.
func (v *ThreadsView) Cancel() error {
	threadID := v.ActiveThreadID()
	if threadID == "" || v.bridge == nil {
		return nil
	}
	v.mu.Lock()
	v.autoForkDepth = 0
	v.mu.Unlock()
	if err := callJSON(v.bridge, "thread.cancel", map[string]string{paramThreadID: threadID}, nil); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.clearApprovalsForThread(threadID)
	return nil
}

// HandleDelta appends a live text delta if it belongs to the currently opened thread.
func (v *ThreadsView) HandleDelta(raw json.RawMessage) {
	var p threadDeltaPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.Kind != paramText || p.Text == "" {
		return
	}
	v.mu.Lock()
	if p.ThreadID != v.activeThreadID {
		v.mu.Unlock()
		return
	}
	clean := SanitizeMultiline(p.Text)
	if n := len(v.messages); n > 0 && v.messages[n-1].Role == roleAssistant {
		v.messages[n-1].Text += clean
	} else {
		v.messages = append(v.messages, ThreadMessage{Role: roleAssistant, Text: clean})
	}
	v.mu.Unlock()
	v.renderDetail()
}

// HandleToolCall updates or appends a live tool-call progress row inside the open thread chat.
func (v *ThreadsView) HandleToolCall(raw json.RawMessage) {
	var p threadToolCallPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.Tool == "" {
		return
	}
	v.mu.Lock()
	if p.ThreadID != v.activeThreadID {
		v.mu.Unlock()
		return
	}
	preview := extractToolArgPreview(p.Tool, p.Args)
	updated := false
	if p.ID != "" {
		for i := range v.messages {
			if v.messages[i].ID == p.ID {
				if preview == "" {
					preview = v.messages[i].ToolPreview
				} else {
					v.messages[i].ToolPreview = preview
				}
				v.messages[i].Text = formatToolCallSummary(p, preview)
				updated = true
				break
			}
		}
	}
	if !updated {
		v.messages = append(v.messages, ThreadMessage{
			ID:          p.ID,
			Role:        "tool",
			Text:        formatToolCallSummary(p, preview),
			ToolPreview: preview,
		})
	}
	v.mu.Unlock()
	if p.Tool == "run_command" {
		v.refreshAgentSessionForActiveThread()
	}
	v.renderDetail()
}

// SetAutoForkOnBudget enables or disables automatic compact-and-fork continuation when a
// thread hits its token budget (`stop_reason == "budget"`).
func (v *ThreadsView) SetAutoForkOnBudget(enabled bool) {
	v.mu.Lock()
	v.autoForkOnBudget = enabled
	hasActive := v.activeThreadID != ""
	v.mu.Unlock()
	if hasActive {
		runOnUI(v.renderDetail)
	}
}

// AutoForkOnBudget reports whether automatic compact-and-fork on budget is enabled.
func (v *ThreadsView) AutoForkOnBudget() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.autoForkOnBudget
}

// IsAutoForking reports whether an auto-fork or compact-and-fork flow is currently in flight.
func (v *ThreadsView) IsAutoForking() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.autoForking || v.autoForkFinishing
}

// HandleTurnFinished updates thread state when a turn completes in the currently open thread,
// and clears any expired approvals belonging to the finished thread (including background subagents).
func (v *ThreadsView) HandleTurnFinished(raw json.RawMessage) {
	var p threadTurnFinishedPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.ThreadID == "" {
		return
	}
	v.clearApprovalsForThread(p.ThreadID)
	v.mu.Lock()
	if p.ThreadID != v.activeThreadID {
		v.mu.Unlock()
		return
	}
	v.activeDetail.State = stateIdle
	if v.maxStepsHit == nil {
		v.maxStepsHit = make(map[string]bool)
	}
	if p.StopReason == stopReasonMaxSteps {
		v.maxStepsHit[p.ThreadID] = true
	} else {
		delete(v.maxStepsHit, p.ThreadID)
	}
	if p.StopReason == stopReasonEndTurn {
		v.activeDetail.AttentionState = stateIdle
		v.autoForkDepth = 0
	}
	if p.StopReason != "" && p.StopReason != stopReasonEndTurn {
		v.messages = append(v.messages, ThreadMessage{
			Role: roleStatus,
			Text: "turn ended: " + SanitizeLine(p.StopReason, 64),
		})
	}
	shouldAutoFork := p.StopReason == stopReasonBudget &&
		v.activeDetail.Agent == "" &&
		v.autoForkOnBudget &&
		!v.daemonAutoContinue &&
		!v.autoForking &&
		!v.compacting &&
		v.autoForkDepth < maxAutoForkDepth
	nextDepth := v.autoForkDepth + 1
	var (
		queuedText string
		queuedAtts []PendingAttachment
	)
	wasSteer := v.steerPending[p.ThreadID]
	delete(v.steerPending, p.ThreadID)
	if shouldAutoFork {
		v.autoForking = true
		queuedText, _ = v.popQueuedPromptsLocked(p.ThreadID)
	} else if p.StopReason != "cancelled" || wasSteer {
		queuedText, queuedAtts = v.popQueuedPromptsLocked(p.ThreadID)
	}
	v.mu.Unlock()
	if v.status != nil && !shouldAutoFork {
		switch p.StopReason {
		case stopReasonEndTurn, "":
			v.status.SetStatus("Turn completed")
		case stopReasonMaxSteps:
			v.status.SetStatus("Turn paused: step limit reached")
		case "cancelled":
			v.status.SetStatus("Turn stopped")
		case stopReasonBudget:
			v.status.SetStatus("Turn paused: token budget reached")
		default:
			v.status.SetStatus("Turn ended: " + SanitizeLine(p.StopReason, 64))
		}
	}
	v.refreshBudgetStats(p.ThreadID)
	v.renderDetail()
	if shouldAutoFork {
		extra := queuedText
		go func() {
			_, _ = v.runCompactAndFork(p.ThreadID, true, nextDepth, extra)
		}()
	} else if queuedText != "" {
		go v.dispatchQueuedPrompt(p.ThreadID, queuedText, queuedAtts)
	}
}

// ContinueAfterMaxSteps dismisses the step-limit banner on the active thread and dispatches
// a concise continuation prompt so the agent finishes any remaining work without repeating steps.
func (v *ThreadsView) ContinueAfterMaxSteps() error {
	tid := v.ActiveThreadID()
	if tid == "" {
		return nil
	}
	v.mu.Lock()
	if v.maxStepsHit != nil {
		delete(v.maxStepsHit, tid)
	}
	v.mu.Unlock()
	return v.SendPrompt(maxStepsContinuePrompt)
}

// defaultBudgetExtensionStep is the token increment offered by the inline "+400k tokens" button.
const defaultBudgetExtensionStep int64 = 400_000

// ExtendBudget raises the active thread's token budget by delta above max(tokens_used, budget_tokens)
// via `thread.update` (API §5.22, REQ-AGT-008) so a thread that hit BUDGET_EXCEEDED can continue.
func (v *ThreadsView) ExtendBudget(delta int64) error {
	if delta <= 0 {
		delta = defaultBudgetExtensionStep
	}
	v.mu.RLock()
	tid := v.activeThreadID
	base := v.activeDetail.BudgetTokens
	if v.activeDetail.TokensUsed > base {
		base = v.activeDetail.TokensUsed
	}
	v.mu.RUnlock()
	if tid == "" || v.bridge == nil {
		return nil
	}
	nextBudget := base + delta
	if err := v.bridge.SetThreadBudget(tid, nextBudget); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.mu.Lock()
	if v.activeThreadID == tid {
		v.activeDetail.BudgetTokens = nextBudget
	}
	v.mu.Unlock()
	if v.status != nil {
		v.status.SetStatus("budget updated: " + formatTokenCount(nextBudget) + " tokens")
	}
	v.renderDetail()
	return nil
}

// ForkActiveThread forks the currently open thread with a fresh token budget and opens the
// newly created child thread (`thread.fork`, REQ-HRN-008).
func (v *ThreadsView) ForkActiveThread() error {
	tid := v.ActiveThreadID()
	if tid == "" || v.bridge == nil {
		return nil
	}
	forkedID, err := v.bridge.ForkThread(tid)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	if forkedID != "" {
		return v.OpenThread(forkedID)
	}
	return nil
}

// CompactAndForkActiveThread compacts the active thread into a fresh summary checkpoint (when
// idle) and forks it into a child thread with a fresh token budget (`thread.compact` +
// `thread.fork`). Safe to call from a background goroutine.
func (v *ThreadsView) CompactAndForkActiveThread(autoContinue bool) (string, error) {
	v.mu.Lock()
	tid := v.activeThreadID
	if tid == "" || v.bridge == nil || v.autoForking || v.compacting {
		v.mu.Unlock()
		return "", nil
	}
	v.autoForking = true
	nextDepth := 0
	if autoContinue {
		nextDepth = v.autoForkDepth + 1
	}
	v.mu.Unlock()
	return v.runCompactAndFork(tid, autoContinue, nextDepth, "")
}

func (v *ThreadsView) forkActiveThreadAsync() {
	tid := v.ActiveThreadID()
	if tid == "" || v.bridge == nil {
		return
	}
	forkedID, err := v.bridge.ForkThread(tid)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return
	}
	if forkedID != "" {
		_ = v.openThread(forkedID, true)
	}
}

func (v *ThreadsView) runCompactAndFork(parentID string, autoContinue bool, nextDepth int, extraInstruction string) (string, error) {
	progressText := "⏳ Summarizing context & forking thread…"
	statusText := "Summarizing context & forking thread…"
	if autoContinue {
		progressText = fmt.Sprintf("⏳ Budget reached — summarizing context & auto-forking (%d/%d)…", nextDepth, maxAutoForkDepth)
		statusText = fmt.Sprintf("Budget reached — summarizing & auto-forking (%d/%d)…", nextDepth, maxAutoForkDepth)
	}
	v.mu.Lock()
	if v.activeThreadID == parentID {
		v.chatFollowBottom = true
		v.messages = append(v.messages, ThreadMessage{
			ID:   "status:autofork",
			Role: roleStatus,
			Text: progressText,
		})
	}
	v.mu.Unlock()
	if v.status != nil {
		v.status.SetStatus(statusText)
	}
	runOnUI(v.renderDetail)

	defer func() {
		v.mu.Lock()
		v.autoForking = false
		v.autoForkFinishing = true
		v.mu.Unlock()
		runOnUI(v.renderDetail)
		v.mu.Lock()
		v.autoForkFinishing = false
		v.mu.Unlock()
	}()

	res, err := v.bridge.CompactThread(parentID, "")
	if err != nil {
		// On manual fork, allow falling back to direct fork if the turn became active;
		// on auto-fork, stop cleanly on compaction error so we don't spin against a broken model.
		if autoContinue || (!strings.Contains(err.Error(), "CONFLICT") && !strings.Contains(err.Error(), "turn is currently active")) {
			v.mu.Lock()
			if v.activeThreadID == parentID {
				v.removeMessageByIDLocked("status:autofork")
				v.messages = append(v.messages, ThreadMessage{
					Role: roleStatus,
					Text: "⚠ Auto-fork paused: compaction failed (" + SanitizeLine(err.Error(), 120) + "). Use +400k tokens or Fork thread.",
				})
			}
			v.mu.Unlock()
			if v.status != nil {
				v.status.ShowError(err)
			}
			return "", err
		}
	} else if res.Compacted {
		v.mu.Lock()
		if v.activeThreadID == parentID {
			v.removeMessageByIDLocked("status:autofork")
			v.appendCompactionNoteLocked(fmt.Sprintf("✦ Context compacted: %s → %s tokens", formatTokenCount(res.BeforeTokens), formatTokenCount(res.AfterTokens)))
			v.messages = append(v.messages, ThreadMessage{
				ID:   "status:autofork",
				Role: roleStatus,
				Text: "⏳ Creating forked thread with compacted context…",
			})
		}
		v.mu.Unlock()
		runOnUI(v.renderDetail)
	}

	if v.ActiveThreadID() != parentID {
		return "", nil
	}
	forkedID, err := v.bridge.ForkThread(parentID)
	if err != nil {
		v.mu.Lock()
		if v.activeThreadID == parentID {
			v.removeMessageByIDLocked("status:autofork")
		}
		v.mu.Unlock()
		if v.status != nil {
			v.status.ShowError(err)
		}
		return "", err
	}
	if forkedID == "" || v.ActiveThreadID() != parentID {
		return forkedID, nil
	}

	if err := v.openThread(forkedID, true); err != nil {
		return forkedID, err
	}

	note := "✦ Forked with compacted context (fresh budget)"
	if autoContinue {
		note = fmt.Sprintf("✦ Auto-forked with compacted context (fresh budget · continuation %d/%d)", nextDepth, maxAutoForkDepth)
	}
	v.mu.Lock()
	if autoContinue {
		v.autoForkDepth = nextDepth
	} else {
		v.autoForkDepth = 0
	}
	if v.activeThreadID == forkedID {
		v.appendCompactionNoteLocked(note)
	}
	v.mu.Unlock()

	if !autoContinue {
		if v.status != nil {
			v.status.SetStatus("Forked with compacted context (fresh budget)")
		}
		return forkedID, nil
	}

	// Automatically continue the task from the persisted checkpoint summary in the child thread.
	contPrompt := autoForkContinuationMsg
	if extra := strings.TrimSpace(extraInstruction); extra != "" {
		contPrompt += "\n\nAdditional user instruction:\n" + extra
	}
	sendParams := map[string]any{
		paramThreadID:    forkedID,
		paramText:        contPrompt,
		paramClientMsgID: newClientMsgID(),
	}
	if err := callJSON(v.bridge, "thread.send", sendParams, nil); err != nil {
		v.mu.Lock()
		if v.activeThreadID == forkedID {
			v.messages = append(v.messages, ThreadMessage{
				Role: roleStatus,
				Text: "⚠ Auto-fork continuation could not start: " + SanitizeLine(err.Error(), 120),
			})
		}
		v.mu.Unlock()
		if v.status != nil {
			v.status.ShowError(err)
		}
		return forkedID, err
	}
	v.mu.Lock()
	if v.activeThreadID == forkedID {
		v.activeDetail.State = stateRunning
		v.chatFollowBottom = true
		v.messages = append(v.messages, ThreadMessage{
			Role: roleStatus,
			Text: autoForkContinuationNote,
		})
	}
	v.mu.Unlock()
	if v.status != nil {
		v.status.SetStatus(fmt.Sprintf("Auto-forked (%d/%d) — continuing with fresh budget", nextDepth, maxAutoForkDepth))
	}
	return forkedID, nil
}

// CompactActiveThread invokes `thread.compact` (API §5.58) on the currently open thread,
// optionally guided by focus, and appends a status note to the chat transcript.
// Safe to call from a background goroutine: UI updates are marshaled via fyne.Do.
func (v *ThreadsView) CompactActiveThread(focus string) (desktop.CompactResultView, error) {
	v.mu.Lock()
	tid := v.activeThreadID
	if tid == "" || v.bridge == nil || v.compacting {
		v.mu.Unlock()
		return desktop.CompactResultView{}, nil
	}
	v.compacting = true
	if v.activeThreadID == tid {
		v.chatFollowBottom = true
		v.messages = append(v.messages, ThreadMessage{
			ID:   "status:compacting",
			Role: roleStatus,
			Text: "⏳ Compacting context…",
		})
	}
	v.mu.Unlock()
	runOnUI(v.renderDetail)
	defer func() {
		v.mu.Lock()
		v.compacting = false
		v.mu.Unlock()
		runOnUI(v.renderDetail)
	}()

	if v.status != nil {
		v.status.SetStatus("Compacting context…")
	}
	res, err := v.bridge.CompactThread(tid, focus)
	if err != nil {
		v.mu.Lock()
		if v.activeThreadID == tid {
			v.removeMessageByIDLocked("status:compacting")
		}
		v.mu.Unlock()
		if v.status != nil {
			if strings.Contains(err.Error(), "CONFLICT") || strings.Contains(err.Error(), "turn is currently active") {
				v.status.SetStatus("Turn still active — wait for it to finish (or Cancel) to compact, or click Fork thread")
			} else {
				v.status.ShowError(err)
			}
		}
		return desktop.CompactResultView{}, err
	}
	var note string
	if res.Compacted {
		note = fmt.Sprintf("✦ Context compacted: %s → %s tokens", formatTokenCount(res.BeforeTokens), formatTokenCount(res.AfterTokens))
		if v.status != nil {
			v.status.SetStatus(note)
		}
	} else {
		note = fmt.Sprintf("✦ Context already compact (< 4 messages, %s tokens)", formatTokenCount(res.BeforeTokens))
		if v.status != nil {
			v.status.SetStatus(note)
		}
	}
	v.mu.Lock()
	if v.activeThreadID == tid {
		v.removeMessageByIDLocked("status:compacting")
		v.appendCompactionNoteLocked(note)
		if res.Compacted && v.contextWarnDismissed != nil {
			delete(v.contextWarnDismissed, tid)
		}
	}
	v.mu.Unlock()
	return res, nil
}

// SetDaemonAutoContinue records whether daemon-side `[agents] auto_continue` (DD-046,
// REQ-HRN-009) is enabled so Desktop relies on `thread.auto_continued` instead of double-forking.
func (v *ThreadsView) SetDaemonAutoContinue(enabled bool) {
	v.mu.Lock()
	v.daemonAutoContinue = enabled
	v.mu.Unlock()
}

// HandleAutoContinued follows a daemon-initiated autonomous continuation hop (`thread.auto_continued`,
// DD-046, REQ-HRN-009) whenever the user is viewing the parent or root thread.
func (v *ThreadsView) HandleAutoContinued(raw json.RawMessage) {
	var p struct {
		ParentThreadID string `json:"parent_thread_id"`
		ChildThreadID  string `json:"child_thread_id"`
		RootThreadID   string `json:"root_thread_id"`
		Hop            int    `json:"hop"`
		MaxHops        int    `json:"max_hops"`
		Reason         string `json:"reason"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.ChildThreadID == "" {
		return
	}
	v.mu.Lock()
	v.daemonAutoContinue = true
	v.autoForking = false
	follow := v.activeThreadID == p.ParentThreadID || (p.RootThreadID != "" && v.activeThreadID == p.RootThreadID)
	wsID := v.workspaceID
	v.mu.Unlock()

	reason := p.Reason
	if reason == "" {
		reason = stopReasonBudget
	}
	notice := fmt.Sprintf("⟳ Auto-continued (hop %d/%d · %s) → %s", p.Hop, p.MaxHops, SanitizeLine(reason, 32), SanitizeLine(p.ChildThreadID, 40))
	if follow {
		if v.status != nil {
			v.status.SetStatus(notice)
		}
		go func() {
			_ = v.Refresh(wsID)
			_ = v.OpenThread(p.ChildThreadID)
		}()
		return
	}
	go func() {
		_ = v.Refresh(wsID)
	}()
}

// HandleContextCompacted appends a live status note when the daemon emits `context.compacted`
// (either automatically mid-turn or via `thread.compact`, API §6).
func (v *ThreadsView) HandleContextCompacted(raw json.RawMessage) {
	var p struct {
		ThreadID     string `json:"thread_id"`
		BeforeTokens int64  `json:"before_tokens"`
		AfterTokens  int64  `json:"after_tokens"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.ThreadID == "" {
		return
	}
	note := fmt.Sprintf("✦ Context compacted: %s → %s tokens", formatTokenCount(p.BeforeTokens), formatTokenCount(p.AfterTokens))
	v.mu.Lock()
	if p.ThreadID != v.activeThreadID {
		v.mu.Unlock()
		return
	}
	v.appendCompactionNoteLocked(note)
	v.mu.Unlock()
	v.renderDetail()
}

func (v *ThreadsView) appendCompactionNoteLocked(note string) {
	if n := len(v.messages); n > 0 && v.messages[n-1].Role == roleStatus && v.messages[n-1].Text == note {
		return
	}
	v.chatFollowBottom = true
	v.messages = append(v.messages, ThreadMessage{Role: roleStatus, Text: note})
}

func (v *ThreadsView) removeMessageByIDLocked(id string) {
	for i := len(v.messages) - 1; i >= 0; i-- {
		if v.messages[i].ID == id {
			v.messages = append(v.messages[:i], v.messages[i+1:]...)
			return
		}
	}
}

// refreshBudgetStats refreshes only tokens_used and budget_tokens for the open thread so live
// token counters and the inline BUDGET_EXCEEDED action banner stay accurate without wiping
// streamed messages.
func (v *ThreadsView) refreshBudgetStats(threadID string) {
	if threadID == "" || v.bridge == nil {
		return
	}
	var detail ThreadDetail
	if err := callJSON(v.bridge, "thread.get", map[string]any{
		paramThreadID:      threadID,
		"include_messages": false,
	}, &detail); err != nil || detail.BudgetTokens <= 0 {
		return
	}
	v.mu.Lock()
	changed := false
	if v.activeThreadID == threadID {
		if v.activeDetail.TokensUsed != detail.TokensUsed || v.activeDetail.BudgetTokens != detail.BudgetTokens {
			v.activeDetail.TokensUsed = detail.TokensUsed
			v.activeDetail.BudgetTokens = detail.BudgetTokens
			changed = true
		}
		if detail.AttentionState != "" && v.activeDetail.AttentionState != detail.AttentionState {
			v.activeDetail.AttentionState = detail.AttentionState
			changed = true
		}
		if detail.State != "" && v.activeDetail.State != detail.State {
			v.activeDetail.State = detail.State
			changed = true
		}
	}
	v.mu.Unlock()
	if changed {
		v.renderDetail()
	}
}

func formatTokenCount(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%dk", n/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// HandleApprovalRequested displays an incoming approval inline in the chat when it belongs to
// the currently open thread, or records it in the contextual other-thread approval strip.
func (v *ThreadsView) HandleApprovalRequested(raw json.RawMessage) {
	var item approvalItem
	if err := json.Unmarshal(raw, &item); err != nil || item.ID == "" {
		return
	}
	v.mu.Lock()
	if v.approvalPickers == nil {
		v.approvalPickers = make(map[string]*HunkPicker)
	}
	if v.activeThreadID != "" && (item.ThreadID == "" || item.ThreadID == v.activeThreadID) {
		upsertApprovalItem(&v.pendingApprovals, item)
		if item.HunksSelectable && len(item.Hunks) > 0 {
			v.approvalPickers[item.ID] = NewHunkPicker(item.Hunks, nil)
		}
	} else {
		upsertApprovalItem(&v.otherApprovals, item)
	}
	total := len(v.pendingApprovals) + len(v.otherApprovals)
	hasActive := v.activeThreadID != ""
	onCount := v.onApprovalsCount
	v.mu.Unlock()

	if onCount != nil {
		onCount(total)
	}
	if hasActive {
		v.renderDetail()
	} else {
		v.renderList()
	}
}

func upsertApprovalItem(list *[]approvalItem, item approvalItem) {
	for i := range *list {
		if (*list)[i].ID == item.ID {
			(*list)[i] = item
			return
		}
	}
	*list = append(*list, item)
}

// SetInlineHunkChecked toggles a single hunk checkbox on an inline chat approval (REQ-DSK-002).
func (v *ThreadsView) SetInlineHunkChecked(approvalID, hunkID string, checked bool) error {
	v.mu.RLock()
	picker := v.approvalPickers[approvalID]
	v.mu.RUnlock()
	if picker == nil {
		return fmt.Errorf("approval %q has no selectable hunks", approvalID)
	}
	return picker.SetChecked(hunkID, checked)
}

// OtherPendingApprovals returns the thread IDs of other threads currently awaiting approval.
func (v *ThreadsView) OtherPendingApprovals() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	seen := make(map[string]bool, len(v.otherApprovals))
	out := make([]string, 0, len(v.otherApprovals))
	for _, a := range v.otherApprovals {
		if a.ThreadID != "" && !seen[a.ThreadID] {
			seen[a.ThreadID] = true
			out = append(out, a.ThreadID)
		}
	}
	return out
}

// TogglePlanExpanded expands or collapses the structured Plan checklist above the chat.
func (v *ThreadsView) TogglePlanExpanded() {
	v.mu.Lock()
	v.planExpanded = !v.planExpanded
	hasActive := v.activeThreadID != ""
	v.mu.Unlock()
	if hasActive {
		v.renderDetail()
	}
}

// ToggleOtherApprovalsExpanded expands or collapses the multi-thread approval banner above chat.
func (v *ThreadsView) ToggleOtherApprovalsExpanded() {
	v.mu.Lock()
	v.otherApprovalsExpanded = !v.otherApprovalsExpanded
	hasActive := v.activeThreadID != ""
	v.mu.Unlock()
	if hasActive {
		v.renderDetail()
	}
}

// HandleAttentionChanged reconciles stale approvals when a thread leaves the `blocked`
// attention state (e.g. turn resumed `working`, finished `done`, or cancelled `idle`).
func (v *ThreadsView) HandleAttentionChanged(raw json.RawMessage) {
	var p struct {
		ThreadID       string `json:"thread_id"`
		AttentionState string `json:"attention_state"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.ThreadID == "" {
		return
	}
	v.mu.Lock()
	isActive := v.activeThreadID == p.ThreadID
	hasActive := v.activeThreadID != ""
	if isActive && p.AttentionState != "" {
		v.activeDetail.AttentionState = p.AttentionState
	}
	if p.AttentionState != "" {
		for i := range v.rows {
			if v.rows[i].ID == p.ThreadID {
				v.rows[i].Attention = p.AttentionState
				if p.AttentionState != activityBlocked {
					v.rows[i].Pending = 0
					if v.rows[i].State == stateAwaitingApproval {
						v.rows[i].State = p.AttentionState
					}
				}
				break
			}
		}
	}
	v.mu.Unlock()
	if p.AttentionState != "" && p.AttentionState != activityBlocked {
		v.clearApprovalsForThread(p.ThreadID)
		if !hasActive {
			v.renderList()
		}
	} else if isActive {
		v.renderDetail()
	} else if !hasActive {
		v.renderList()
	}
}

func isStaleApprovalError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "is already expired") ||
		strings.Contains(msg, "is already approved") ||
		strings.Contains(msg, "is already denied") ||
		strings.Contains(msg, "not_found") ||
		strings.Contains(msg, "not found")
}

func (v *ThreadsView) clearApprovalsForThread(threadID string) {
	if threadID == "" {
		return
	}
	v.mu.Lock()
	removed := false
	nextMine := v.pendingApprovals[:0]
	for _, a := range v.pendingApprovals {
		if a.ThreadID == threadID {
			delete(v.approvalPickers, a.ID)
			removed = true
			continue
		}
		nextMine = append(nextMine, a)
	}
	v.pendingApprovals = nextMine

	nextOthers := v.otherApprovals[:0]
	for _, a := range v.otherApprovals {
		if a.ThreadID == threadID {
			delete(v.approvalPickers, a.ID)
			removed = true
			continue
		}
		nextOthers = append(nextOthers, a)
	}
	v.otherApprovals = nextOthers

	total := len(v.pendingApprovals) + len(v.otherApprovals)
	hasActive := v.activeThreadID != ""
	cb := v.onApprovalChange
	onCount := v.onApprovalsCount
	v.mu.Unlock()

	if !removed {
		return
	}
	if onCount != nil {
		onCount(total)
	}
	if cb != nil {
		cb()
	}
	if hasActive {
		v.renderDetail()
	} else {
		v.renderList()
	}
}

func (v *ThreadsView) removeApprovalByID(approvalID string) {
	v.mu.Lock()
	nextMine := v.pendingApprovals[:0]
	for _, a := range v.pendingApprovals {
		if a.ID != approvalID {
			nextMine = append(nextMine, a)
		}
	}
	v.pendingApprovals = nextMine

	nextOthers := v.otherApprovals[:0]
	for _, a := range v.otherApprovals {
		if a.ID != approvalID {
			nextOthers = append(nextOthers, a)
		}
	}
	v.otherApprovals = nextOthers

	delete(v.approvalPickers, approvalID)
	total := len(v.pendingApprovals) + len(v.otherApprovals)
	cb := v.onApprovalChange
	onCount := v.onApprovalsCount
	v.mu.Unlock()

	if onCount != nil {
		onCount(total)
	}
	if cb != nil {
		cb()
	}
	v.renderDetail()
}

// DismissApproval closes an inline approval card safely: if the daemon no longer lists the
// approval as pending (expired or resolved elsewhere), it is removed immediately with zero
// error; if still genuinely pending, it is safely denied so the thread does not deadlock (Art. 5).
func (v *ThreadsView) DismissApproval(approvalID string) error {
	if approvalID == "" {
		return nil
	}
	if v.bridge != nil {
		var resp approvalListResponse
		if err := callJSON(v.bridge, "approval.list", nil, &resp); err == nil {
			stillPending := false
			for _, it := range resp.Items {
				if it.ID == approvalID {
					stillPending = true
					break
				}
			}
			if stillPending {
				return v.RespondApproval(approvalID, "deny", "once")
			}
		}
	}
	v.removeApprovalByID(approvalID)
	if v.status != nil {
		v.status.ClearError()
		v.status.SetStatus("Expired approval dismissed")
	}
	return nil
}

// RespondApproval answers an inline chat approval via `approval.respond`, honoring per-hunk
// selection (REQ-DSK-002), removes it from the chat, and updates the global Approvals badge.
func (v *ThreadsView) RespondApproval(approvalID, decision, scope string) error {
	return v.RespondApprovalWithPattern(approvalID, decision, scope, "")
}

// RespondApprovalWithPattern answers an inline chat approval via `approval.respond`, optionally
// passing a validated `<binary> *` thread prefix pattern for non-delete Exec commands (API §5.25).
func (v *ThreadsView) RespondApprovalWithPattern(approvalID, decision, scope, pattern string) error {
	if v.bridge == nil || approvalID == "" {
		return nil
	}
	params := map[string]any{
		"approval_id": approvalID,
		"decision":    decision,
		"scope":       scope,
	}
	if p := strings.TrimSpace(pattern); p != "" {
		params["pattern"] = p
	}
	v.mu.RLock()
	picker := v.approvalPickers[approvalID]
	v.mu.RUnlock()
	if decision == "approve" && picker != nil {
		chosen := picker.CheckedIDs()
		switch scope {
		case "once":
			if len(chosen) == 0 {
				err := errors.New("no hunk is checked: deny the call instead")
				if v.status != nil {
					v.status.ShowError(err)
				}
				return err
			}
			if len(chosen) < picker.Total() {
				params["hunks"] = chosen
			}
		case kindThread:
			if len(chosen) < picker.Total() {
				err := errors.New("approve for thread applies to whole calls only: check every hunk or use Approve once")
				if v.status != nil {
					v.status.ShowError(err)
				}
				return err
			}
		}
	}
	if err := callJSON(v.bridge, "approval.respond", params, nil); err != nil {
		if isStaleApprovalError(err) {
			v.removeApprovalByID(approvalID)
			v.RefreshApprovals()
			if v.status != nil {
				v.status.ClearError()
				v.status.SetStatus("Approval already expired or resolved — dismissed")
			}
			return nil
		}
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	if v.status != nil {
		v.status.ClearError()
	}
	v.removeApprovalByID(approvalID)
	return nil
}

// RefreshApprovals reloads pending inline approvals for the currently open thread (and tracks
// approvals waiting in other threads) without discarding live streamed messages.
func (v *ThreadsView) RefreshApprovals() {
	tid := v.ActiveThreadID()
	v.loadApprovalsForThread(tid)
	if tid != "" {
		v.renderDetail()
	}
}

func (v *ThreadsView) loadApprovalsForThread(threadID string) {
	if v.bridge == nil {
		return
	}
	var resp approvalListResponse
	if err := callJSON(v.bridge, "approval.list", nil, &resp); err != nil {
		return
	}
	mine := make([]approvalItem, 0, len(resp.Items))
	others := make([]approvalItem, 0, len(resp.Items))
	for _, it := range resp.Items {
		if threadID != "" && (it.ThreadID == "" || it.ThreadID == threadID) {
			mine = append(mine, it)
		} else {
			others = append(others, it)
		}
	}
	v.mu.Lock()
	if v.approvalPickers == nil {
		v.approvalPickers = make(map[string]*HunkPicker)
	}
	if v.activeThreadID == threadID {
		v.pendingApprovals = mine
		v.otherApprovals = others
		activeIDs := make(map[string]bool, len(mine))
		for _, it := range mine {
			activeIDs[it.ID] = true
			if it.HunksSelectable && len(it.Hunks) > 0 {
				if _, exists := v.approvalPickers[it.ID]; !exists {
					v.approvalPickers[it.ID] = NewHunkPicker(it.Hunks, nil)
				}
			}
		}
		for id := range v.approvalPickers {
			if !activeIDs[id] {
				delete(v.approvalPickers, id)
			}
		}
	}
	total := len(mine) + len(others)
	onCount := v.onApprovalsCount
	v.mu.Unlock()
	if onCount != nil {
		runOnUI(func() { onCount(total) })
	}
}

func (v *ThreadsView) buildOtherApprovalsStrip(others []approvalItem, rows []desktop.ThreadRow, expanded bool) fyne.CanvasObject {
	if len(others) == 0 {
		return nil
	}
	titles := make(map[string]string, len(rows))
	for _, r := range rows {
		if t := SanitizeLine(r.Title, 40); t != "" {
			titles[r.ID] = t
		}
	}
	type waitingThread struct {
		threadID string
		title    string
		tool     string
	}
	seen := make(map[string]bool, len(others))
	waiting := make([]waitingThread, 0, len(others))
	for _, a := range others {
		if a.ThreadID == "" || seen[a.ThreadID] {
			continue
		}
		seen[a.ThreadID] = true
		label := titles[a.ThreadID]
		if label == "" {
			label = SanitizeLine(a.ThreadID, 24)
		}
		waiting = append(waiting, waitingThread{
			threadID: a.ThreadID,
			title:    label,
			tool:     SanitizeLine(a.Tool, 32),
		})
	}
	if len(waiting) == 0 {
		return nil
	}
	if len(waiting) == 1 {
		wt := waiting[0]
		lbl := widget.NewLabelWithStyle(
			fmt.Sprintf("⚠ Approval in %q (%s)", wt.title, wt.tool),
			fyne.TextAlignLeading, fyne.TextStyle{Bold: true},
		)
		lbl.Truncation = fyne.TextTruncateEllipsis
		openBtn := widget.NewButton("Open →", func() { _ = v.OpenThread(wt.threadID) })
		openBtn.Importance = widget.HighImportance
		return container.NewBorder(nil, nil, nil, openBtn, lbl)
	}
	toggleText := "▾ Show"
	if expanded {
		toggleText = "▴ Hide"
	}
	toggleBtn := widget.NewButton(toggleText, func() { v.ToggleOtherApprovalsExpanded() })
	hdr := widget.NewLabelWithStyle(
		fmt.Sprintf("⚠ %d other threads need approval", len(waiting)),
		fyne.TextAlignLeading, fyne.TextStyle{Bold: true},
	)
	hdr.Truncation = fyne.TextTruncateEllipsis
	box := container.NewVBox(container.NewBorder(nil, nil, nil, toggleBtn, hdr))
	if expanded {
		for _, wt := range waiting {
			tid := wt.threadID
			rowLbl := widget.NewLabel(fmt.Sprintf("• %s (%s)", wt.title, wt.tool))
			rowLbl.Truncation = fyne.TextTruncateEllipsis
			openBtn := widget.NewButton("Open →", func() { _ = v.OpenThread(tid) })
			openBtn.Importance = widget.HighImportance
			box.Add(container.NewBorder(nil, nil, nil, openBtn, rowLbl))
		}
	}
	return box
}

func extractToolArgPreview(tool string, raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "{}" || trimmed == "null" {
		return ""
	}
	var args struct {
		Command  string `json:"command"`
		Path     string `json:"path"`
		FilePath string `json:"file_path"`
		Pattern  string `json:"pattern"`
		Query    string `json:"query"`
		URL      string `json:"url"`
		PaneID   string `json:"pane_id"`
	}
	if err := json.Unmarshal(raw, &args); err == nil {
		candidates := []string{args.Path, args.FilePath, args.Command, args.Pattern, args.Query, args.URL, args.PaneID}
		if tool == "run_command" {
			candidates = []string{args.Command, args.Path, args.FilePath, args.Pattern, args.Query, args.URL, args.PaneID}
		}
		for _, s := range candidates {
			if strings.TrimSpace(s) != "" {
				return SanitizeLine(s, 88)
			}
		}
	}
	return SanitizeLine(trimmed, 88)
}

func formatToolCallSummary(p threadToolCallPayload, preview string) string {
	tool := SanitizeLine(p.Tool, 64)
	status := SanitizeLine(p.Status, 32)
	if status == "" {
		status = "running"
	}
	line := fmt.Sprintf("⚙ %s [%s]", tool, status)
	if p.ResultSummary != nil && strings.TrimSpace(*p.ResultSummary) != "" {
		line += " — " + SanitizeLine(*p.ResultSummary, 160)
		if preview != "" {
			line += " · " + preview
		}
	} else if preview != "" {
		line += " · " + preview
	}
	return line
}

// HandlePlanUpdated updates the live plan checklist for thread.plan_updated notifications (REQ-HRN-006).
func (v *ThreadsView) HandlePlanUpdated(raw json.RawMessage) {
	var p threadPlanUpdatedPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.ThreadID == "" {
		return
	}
	v.mu.Lock()
	for i := range v.rows {
		if v.rows[i].ID == p.ThreadID {
			v.rows[i].Plan = append([]desktop.PlanStep(nil), p.Steps...)
		}
	}
	activeMatch := p.ThreadID == v.activeThreadID
	if activeMatch {
		v.activePlan = append([]desktop.PlanStep(nil), p.Steps...)
	}
	v.mu.Unlock()
	if activeMatch {
		v.renderDetail()
	} else {
		v.renderList()
	}
}

func (v *ThreadsView) renderList() {
	v.mu.RLock()
	wsID := v.workspaceID
	rows := make([]desktop.ThreadRow, len(v.rows))
	copy(rows, v.rows)
	curMode := v.activeMode
	if curMode == "" {
		curMode = defaultMode
	}
	curScope := v.scopeFilter
	if curScope == "" {
		curScope = scopeWorkspace
	}
	wantWT := v.createWithWorktree
	tr := v.i18n
	drafts := make(map[string]string, len(v.drafts))
	for k, d := range v.drafts {
		if trimmed := strings.TrimSpace(d); trimmed != "" {
			drafts[k] = trimmed
		}
	}
	livePending := make(map[string]int, len(v.pendingApprovals)+len(v.otherApprovals))
	for _, a := range v.pendingApprovals {
		if a.ThreadID != "" {
			livePending[a.ThreadID]++
		}
	}
	for _, a := range v.otherApprovals {
		if a.ThreadID != "" {
			livePending[a.ThreadID]++
		}
	}
	v.mu.RUnlock()

	objs := make([]fyne.CanvasObject, 0, len(rows)*3+6)
	modeSelect := widget.NewSelect([]string{defaultMode, modeAutoEdit, modeAsk}, nil)
	modeSelect.SetSelected(curMode)
	modeSelect.OnChanged = func(chosen string) {
		v.mu.Lock()
		v.activeMode = chosen
		v.mu.Unlock()
	}
	wtCheck := widget.NewCheck("Worktree", func(checked bool) {
		v.SetCreateWithWorktree(checked)
	})
	wtCheck.SetChecked(wantWT)
	newBtn := widget.NewButton("New thread", func() {
		_ = v.CreateThread("", modeSelect.Selected)
	})
	objs = append(objs,
		container.NewBorder(nil, nil, widget.NewLabel("Mode:"), container.NewHBox(wtCheck, newBtn), modeSelect),
	)
	if picker := v.buildModelPicker(); picker != nil {
		objs = append(objs, picker)
	}

	// Thread scope filter: All Workspace / Current Tab / Focused Terminal (REQ-DSK-020).
	lblWS := v.trThread("threads.filter_workspace")
	lblTab := v.trThread("threads.filter_tab")
	lblPane := v.trThread("threads.filter_pane")
	scopeSelect := widget.NewSelect([]string{lblWS, lblTab, lblPane}, nil)
	switch curScope {
	case scopeTab:
		scopeSelect.SetSelected(lblTab)
	case scopePane:
		scopeSelect.SetSelected(lblPane)
	default:
		scopeSelect.SetSelected(lblWS)
	}
	scopeSelect.OnChanged = func(chosen string) {
		next := scopeWorkspace
		switch chosen {
		case lblTab:
			next = scopeTab
		case lblPane:
			next = scopePane
		}
		if next != curScope {
			_ = v.SetScopeFilter(next)
		}
	}
	objs = append(objs, container.NewBorder(nil, nil, widget.NewLabel("Scope:"), nil, scopeSelect))

	if wsID == "" {
		objs = append(objs, widget.NewLabel("No workspace is focused."))
	} else if len(rows) == 0 {
		if curScope != scopeWorkspace {
			objs = append(objs, widget.NewLabel("No threads bound to this scope."))
		} else {
			objs = append(objs, widget.NewLabel("No threads in this workspace."))
		}
	}

	draftLabel := "Draft"
	if tr != nil {
		if localized := tr.T(i18nThreadsDraft); localized != "" && localized != i18nThreadsDraft {
			draftLabel = localized
		}
	}
	groups := GroupThreadsForDisplay(rows, time.Now(), tr)
	for _, g := range groups {
		hdr := widget.NewLabelWithStyle(g.Label, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		objs = append(objs, hdr)
		for _, r := range g.Rows {
			row := r
			pending := row.Pending
			if live := livePending[row.ID]; live > pending {
				pending = live
			}
			needsApproval := pending > 0 || row.Attention == activityBlocked || row.State == stateAwaitingApproval
			draft := drafts[row.ID]

			title := displayThreadTitle(row.Title, row.ID, 64)
			if strings.TrimSpace(row.Title) == "" && draft != "" {
				title = SanitizeLine(draft, 64)
			}
			prefix := ""
			if row.Pinned {
				prefix += "📌 "
			}
			if needsApproval {
				if pending > 1 {
					prefix += fmt.Sprintf("⚠ (%d) ", pending)
				} else {
					prefix += "⚠ "
				}
			}
			if draft != "" {
				prefix += fmt.Sprintf("✎ [%s] ", draftLabel)
			}
			if row.ParentThreadID != "" {
				prefix += "↳ "
			}
			tid := row.ID
			btn := widget.NewButton(prefix+title, func() {
				_ = v.OpenThread(tid)
			})
			btn.Alignment = widget.ButtonAlignLeading
			if needsApproval {
				btn.Importance = widget.WarningImportance
			}

			var menuBtn *widget.Button
			menuBtn = widget.NewButton("⋮", func() {
				v.showThreadRowMenu(row, menuBtn)
			})
			menuBtn.Importance = widget.LowImportance

			rowForMeta := row
			if pending > rowForMeta.Pending {
				rowForMeta.Pending = pending
			}
			metaText := shortThreadID(row.ID) + " · " + FormatThreadMeta(rowForMeta)
			if draft != "" {
				metaText += " · " + strings.ToLower(draftLabel)
			}
			meta := widget.NewLabel(metaText)
			meta.Wrapping = fyne.TextWrapWord
			objs = append(objs, container.NewBorder(nil, nil, nil, menuBtn, btn), meta)
		}
	}

	v.content.Objects = objs
	v.content.Refresh()
	if len(v.root.Objects) != 1 || v.root.Objects[0] != v.scroll {
		v.root.Objects = []fyne.CanvasObject{v.scroll}
		v.root.Refresh()
	}
}

func (v *ThreadsView) renderDetail() {
	v.renderMu.Lock()
	defer v.renderMu.Unlock()

	v.mu.RLock()
	d := v.activeDetail
	plan := append([]desktop.PlanStep(nil), v.activePlan...)
	planExpanded := v.planExpanded
	artifacts := append([]desktop.ThreadArtifactView(nil), v.activeArtifacts...)
	artifactsExpanded := v.artifactsExpanded
	artifactsRoot := v.artifactsRoot
	win := v.win
	player := v.audioPlayer
	notice := v.confinement
	msgs := make([]ThreadMessage, len(v.messages))
	copy(msgs, v.messages)
	rows := append([]desktop.ThreadRow(nil), v.rows...)
	approvals := append([]approvalItem(nil), v.pendingApprovals...)
	others := append([]approvalItem(nil), v.otherApprovals...)
	othersExpanded := v.otherApprovalsExpanded
	pickers := make(map[string]*HunkPicker, len(v.approvalPickers))
	for k, p := range v.approvalPickers {
		pickers[k] = p
	}
	warnDismissed := v.contextWarnDismissed[d.ID]
	hitMaxSteps := v.maxStepsHit[d.ID]
	isCompacting := v.compacting
	isAutoForking := v.autoForking
	autoForkEnabled := v.autoForkOnBudget
	autoForkDepth := v.autoForkDepth
	queuedItems := append([]queuedPrompt(nil), v.queuedPrompts[d.ID]...)
	boundPanes := append([]desktop.BoundPaneView(nil), v.boundPanes...)
	v.mu.RUnlock()

	topObjs := make([]fyne.CanvasObject, 0, len(plan)+8)
	title := displayThreadTitle(d.Title, d.ID, 100)
	titleLbl := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	titleLbl.Truncation = fyne.TextTruncateEllipsis
	contextBtn := widget.NewButton("Context", func() {
		_, _ = v.InspectActiveThreadContext(true)
	})
	topObjs = append(topObjs, container.NewBorder(
		nil, nil,
		widget.NewButton("← threads", func() { v.LeaveThread() }),
		contextBtn,
		titleLbl,
	))
	if banner := v.buildOtherApprovalsStrip(others, rows, othersExpanded); banner != nil {
		topObjs = append(topObjs, banner)
	}

	metaParts := make([]string, 0, 6)
	if host, ok := strings.CutPrefix(strings.TrimSpace(d.ExecutionTarget), "ssh:"); ok && host != "" {
		metaParts = append(metaParts, "[SSH: "+host+"]")
	}
	metaParts = append(metaParts, nonEmpty(d.State, d.AttentionState, d.Mode, d.CWD)...)
	if d.BudgetTokens > 0 {
		pct := (d.TokensUsed * 100) / d.BudgetTokens
		metaParts = append(metaParts, fmt.Sprintf("%s / %s tok (%d%%)", formatTokenCount(d.TokensUsed), formatTokenCount(d.BudgetTokens), pct))
	}
	if d.ParentThreadID != nil && *d.ParentThreadID != "" {
		metaParts = append(metaParts, parentRelationLabel(d.Title)+SanitizeLine(*d.ParentThreadID, 40))
	}
	metaLbl := widget.NewLabel(SanitizeLine(strings.Join(metaParts, " · "), 180))
	metaLbl.Truncation = fyne.TextTruncateEllipsis
	topObjs = append(topObjs, metaLbl)

	curMode := d.Mode
	if curMode == "" {
		curMode = defaultMode
	}
	var modeBox fyne.CanvasObject
	if curMode == modeAsk || curMode == defaultMode || curMode == modeAutoEdit || curMode == modeFullAuto {
		modeOpts := []string{defaultMode, modeAutoEdit, modeAsk}
		if (d.WorktreeID != nil && *d.WorktreeID != "") || curMode == modeFullAuto {
			modeOpts = append(modeOpts, modeFullAuto)
		}
		modeSelect := widget.NewSelect(modeOpts, nil)
		modeSelect.SetSelected(curMode)
		modeSelect.OnChanged = func(chosen string) {
			if chosen != "" && chosen != curMode {
				_ = v.SelectMode(chosen)
			}
		}
		modeBox = container.NewBorder(nil, nil, widget.NewLabel("Mode:"), nil, modeSelect)
	}
	if picker := v.buildCompactDetailControls(modeBox); picker != nil {
		topObjs = append(topObjs, picker)
	} else if modeBox != nil {
		topObjs = append(topObjs, modeBox)
	}

	// Bound terminals strip (1:N bindings) + Link Terminal + live Agent Terminal toggle (REQ-DSK-020).
	paneChips := make([]fyne.CanvasObject, 0, len(boundPanes)+2)
	for _, bp := range boundPanes {
		lbl := bp.PaneID
		if bp.Role == "primary" {
			lbl += " ★"
		}
		chip := widget.NewButton(lbl, func() { v.showLinkTerminalsDialog() })
		chip.Importance = widget.LowImportance
		paneChips = append(paneChips, chip)
	}
	linkBtn := widget.NewButton(v.trThread("threads.link_terminal"), func() {
		v.showLinkTerminalsDialog()
	})
	linkBtn.Importance = widget.LowImportance
	paneChips = append(paneChips, linkBtn)
	if strings.TrimSpace(d.AgentSessionID) != "" {
		agentTermBtn := widget.NewButton(v.trThread("threads.agent_terminal"), func() {
			v.ToggleAgentTerminal()
		})
		agentTermBtn.Importance = widget.LowImportance
		paneChips = append(paneChips, agentTermBtn)
	}
	topObjs = append(topObjs, container.New(&flowWrapLayout{pad: 4}, paneChips...))

	// Subagent and fork child links (REQ-HRN-007, REQ-HRN-008).
	for _, r := range rows {
		if r.ParentThreadID == d.ID {
			cid := r.ID
			label := SanitizeLine(r.Title, 64)
			if label == "" {
				label = cid
			}
			prefix := "↳ Subagent: "
			if isForkTitle(r.Title) {
				prefix = "↳ Fork: "
			}
			topObjs = append(topObjs, widget.NewButton(prefix+label, func() {
				_ = v.OpenThread(cid)
			}))
		}
	}

	// Live structured plan checklist strip (REQ-HRN-006), collapsible so multi-step plans never
	// squeeze the chat transcript off-screen.
	if len(plan) > 0 {
		doneCount := 0
		activeStep := ""
		for _, st := range plan {
			if st.Status == planStatusDone {
				doneCount++
			} else if activeStep == "" && st.Status == "in_progress" {
				activeStep = SanitizeLine(st.Title, 64)
			}
		}
		summary := fmt.Sprintf("Plan (%d/%d)", doneCount, len(plan))
		if !planExpanded && activeStep != "" {
			summary += " · [~] " + activeStep
		}
		hdrLbl := widget.NewLabelWithStyle(summary, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		hdrLbl.Truncation = fyne.TextTruncateEllipsis
		toggleLabel := labelToggleShow
		if planExpanded {
			toggleLabel = labelToggleHide
		}
		toggleBtn := widget.NewButton(toggleLabel, func() {
			v.TogglePlanExpanded()
		})
		toggleBtn.Importance = widget.LowImportance
		topObjs = append(topObjs, container.NewBorder(nil, nil, nil, toggleBtn, hdrLbl))
		if planExpanded {
			planBox := container.NewVBox()
			for _, st := range plan {
				icon := planStepIcon(st.Status)
				line := fmt.Sprintf("%s %s", icon, SanitizeLine(st.Title, 100))
				if st.Notes != "" {
					line += " — " + SanitizeLine(st.Notes, 80)
				}
				pl := widget.NewLabel(line)
				pl.Wrapping = fyne.TextWrapWord
				planBox.Add(pl)
			}
			topObjs = append(topObjs, newBoundedVScroll(planBox, 160))
		}
	}

	// Collapsible published deliverables tray (DD-043, REQ-DSK-024).
	if len(artifacts) > 0 {
		artHdr := widget.NewLabelWithStyle(fmt.Sprintf("Artifacts (%d)", len(artifacts)), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		artToggleLabel := labelToggleShow
		if artifactsExpanded {
			artToggleLabel = labelToggleHide
		}
		artToggleBtn := widget.NewButton(artToggleLabel, func() {
			v.ToggleArtifactsExpanded()
		})
		artToggleBtn.Importance = widget.LowImportance
		topObjs = append(topObjs, container.NewBorder(nil, nil, nil, artToggleBtn, artHdr))
		if artifactsExpanded {
			artTray := container.NewVBox()
			for _, art := range artifacts {
				artTray.Add(BuildArtifactCard(art, win, player, v.status, artifactsRoot))
				artTray.Add(widget.NewSeparator())
			}
			topObjs = append(topObjs, newBoundedVScroll(artTray, 180))
		}
	}

	if notice != "" {
		nl := widget.NewLabel(notice)
		nl.Wrapping = fyne.TextWrapWord
		topObjs = append(topObjs, nl)
	}
	topObjs = append(topObjs, widget.NewSeparator())

	chatObjs := make([]fyne.CanvasObject, 0, len(msgs)*2)
	for i, m := range msgs {
		rawText := m.Text
		copyBtn := widget.NewButton("Copy", func() {
			v.copyChatText(rawText)
		})
		copyBtn.Importance = widget.LowImportance

		if m.Role == "tool" || m.Role == roleStatus {
			line := widget.NewLabelWithStyle(m.Text, fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
			line.Wrapping = fyne.TextWrapWord
			if strings.Contains(m.Text, "\n") {
				hdr := container.NewBorder(nil, nil, nil, copyBtn, widget.NewLabelWithStyle("System", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
				chatObjs = append(chatObjs, container.NewVBox(hdr, line))
			} else {
				chatObjs = append(chatObjs, container.NewBorder(nil, nil, nil, copyBtn, line))
			}
			continue
		}

		if i > 0 {
			chatObjs = append(chatObjs, widget.NewSeparator())
		}
		roleLbl := widget.NewLabelWithStyle(chatRoleTitle(m.Role), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		hdr := container.NewBorder(nil, nil, roleLbl, copyBtn, nil)
		rowItems := []fyne.CanvasObject{hdr}
		if strings.TrimSpace(m.Text) != "" {
			if m.Role == roleAssistant || m.Role == roleSystemNote {
				rt := widget.NewRichTextFromMarkdown(m.Text)
				rt.Wrapping = fyne.TextWrapWord
				rowItems = append(rowItems, rt)
			} else {
				body := widget.NewLabel(m.Text)
				body.Wrapping = fyne.TextWrapWord
				rowItems = append(rowItems, body)
			}
		}
		if mediaRow := v.renderMessageAttachments(m.Attachments); mediaRow != nil {
			rowItems = append(rowItems, mediaRow)
		}
		chatObjs = append(chatObjs, container.NewVBox(rowItems...))
	}
	for _, art := range artifacts {
		chatObjs = append(chatObjs,
			widget.NewSeparator(),
			BuildArtifactCard(art, win, player, v.status, artifactsRoot),
		)
	}

	// Pin pending approval cards (and inline budget-exhausted / proactive 60% context recovery
	// actions) in a bounded area above the fixed composer so action buttons and the bottom
	// composer toolbar are ALWAYS visible on screen.
	approvalObjs := make([]fyne.CanvasObject, 0, len(approvals)+2)
	if len(queuedItems) > 0 {
		preview := SanitizeLine(queuedItems[len(queuedItems)-1].Text, 120)
		label := fmt.Sprintf("⏳ Queued follow-up: %q", preview)
		if len(queuedItems) > 1 {
			label = fmt.Sprintf("⏳ Queued follow-ups (%d): %q", len(queuedItems), preview)
		}
		qLbl := widget.NewLabelWithStyle(label, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		qLbl.Wrapping = fyne.TextWrapWord
		steerBtn := widget.NewButton("⚡ Send now", func() {
			_ = v.SteerNow("")
		})
		steerBtn.Importance = widget.HighImportance
		dropBtn := widget.NewButton("×", func() {
			v.ClearQueuedPrompts()
		})
		dropBtn.Importance = widget.LowImportance
		approvalObjs = append(approvalObjs, container.NewVBox(
			widget.NewSeparator(),
			container.NewBorder(nil, nil, nil, container.NewHBox(steerBtn, dropBtn), qLbl),
		))
	}
	makeCompactBtn := func(high bool) *widget.Button {
		label := "Compact"
		if isCompacting {
			label = "Compacting…"
		}
		btn := widget.NewButton(label, func() {
			go func() {
				_, _ = v.CompactActiveThread("")
			}()
		})
		if high && !isCompacting {
			btn.Importance = widget.HighImportance
		}
		if isCompacting {
			btn.Disable()
		}
		return btn
	}
	makeAutoForkCheck := func() *widget.Check {
		chk := widget.NewCheck("Auto-fork at 100%", func(checked bool) {
			v.mu.Lock()
			v.autoForkOnBudget = checked
			v.mu.Unlock()
		})
		chk.Checked = autoForkEnabled
		return chk
	}
	switch {
	case d.BudgetTokens > 0 && d.TokensUsed >= d.BudgetTokens:
		extendBtn := widget.NewButton("+400k tokens", func() {
			_ = v.ExtendBudget(defaultBudgetExtensionStep)
		})
		extendBtn.Importance = widget.HighImportance
		compactBtn := makeCompactBtn(false)
		forkLabel := "Fork thread"
		if isAutoForking {
			forkLabel = "Auto-forking…"
		}
		forkBtn := widget.NewButton(forkLabel, func() {
			go func() {
				_, _ = v.CompactAndForkActiveThread(false)
			}()
		})
		if isAutoForking {
			forkBtn.Disable()
			compactBtn.Disable()
		}
		hdr := fmt.Sprintf("⚠ Token budget reached (%s / %s tok)", formatTokenCount(d.TokensUsed), formatTokenCount(d.BudgetTokens))
		if autoForkDepth >= maxAutoForkDepth {
			hdr += fmt.Sprintf(" · auto-fork cap (%d/%d) reached", autoForkDepth, maxAutoForkDepth)
		}
		hdrLbl := widget.NewLabelWithStyle(hdr, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		hdrLbl.Wrapping = fyne.TextWrapWord
		budgetCard := container.NewVBox(
			widget.NewSeparator(),
			hdrLbl,
			container.NewHBox(extendBtn, compactBtn, forkBtn, makeAutoForkCheck()),
		)
		approvalObjs = append(approvalObjs, budgetCard)
	case d.BudgetTokens > 0 && d.TokensUsed*100 >= d.BudgetTokens*proactiveContextWarnPct && !warnDismissed:
		pct := (d.TokensUsed * 100) / d.BudgetTokens
		turnRunning := d.State == stateRunning
		var compactBtn *widget.Button
		if turnRunning && !isCompacting {
			compactBtn = widget.NewButton("Compact (when idle)", nil)
			compactBtn.Disable()
		} else {
			compactBtn = makeCompactBtn(!turnRunning)
		}
		forkBtn := widget.NewButton("Fork thread", func() {
			if turnRunning {
				go v.forkActiveThreadAsync()
			} else {
				go func() {
					_, _ = v.CompactAndForkActiveThread(false)
				}()
			}
		})
		if turnRunning {
			forkBtn.Importance = widget.HighImportance
		}
		if isAutoForking {
			forkBtn.Disable()
		}
		tidForDismiss := d.ID
		dismissBtn := widget.NewButton("×", func() {
			v.mu.Lock()
			if v.contextWarnDismissed == nil {
				v.contextWarnDismissed = make(map[string]bool)
			}
			v.contextWarnDismissed[tidForDismiss] = true
			v.mu.Unlock()
			v.renderDetail()
		})
		dismissBtn.Importance = widget.LowImportance
		warnText := fmt.Sprintf("⚠ Budget at %d%% (%s / %s tok) — compact future context or fork for fresh budget", pct, formatTokenCount(d.TokensUsed), formatTokenCount(d.BudgetTokens))
		if turnRunning {
			if autoForkEnabled {
				warnText = fmt.Sprintf("⚠ Budget at %d%% (%s / %s tok) — auto-forking with summary at 100%% · or fork now", pct, formatTokenCount(d.TokensUsed), formatTokenCount(d.BudgetTokens))
			} else {
				warnText = fmt.Sprintf("⚠ Budget at %d%% (%s / %s tok) — auto-compacting at 70%% · fork now for fresh budget", pct, formatTokenCount(d.TokensUsed), formatTokenCount(d.BudgetTokens))
			}
		}
		warnLbl := widget.NewLabelWithStyle(warnText, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		warnLbl.Wrapping = fyne.TextWrapWord
		warnCard := container.NewVBox(
			widget.NewSeparator(),
			container.NewBorder(nil, nil, nil, dismissBtn, warnLbl),
			container.NewHBox(compactBtn, forkBtn, makeAutoForkCheck()),
		)
		approvalObjs = append(approvalObjs, warnCard)
	}
	if hitMaxSteps && d.State != stateRunning {
		tidForMaxSteps := d.ID
		contBtn := widget.NewButton("Continue", func() { _ = v.ContinueAfterMaxSteps() })
		contBtn.Importance = widget.HighImportance
		dismissStepBtn := widget.NewButton("×", func() {
			v.mu.Lock()
			if v.maxStepsHit != nil {
				delete(v.maxStepsHit, tidForMaxSteps)
			}
			v.mu.Unlock()
			v.renderDetail()
		})
		dismissStepBtn.Importance = widget.LowImportance
		stepLbl := widget.NewLabel("⚠ Step limit reached for this turn — review the summary above or continue.")
		stepLbl.Wrapping = fyne.TextWrapWord
		stepCard := container.NewVBox(
			widget.NewSeparator(),
			container.NewBorder(nil, nil, nil, dismissStepBtn, stepLbl),
			container.NewHBox(contBtn),
		)
		approvalObjs = append(approvalObjs, stepCard)
	}
	for _, ap := range approvals {
		aprID := ap.ID
		titleLbl := widget.NewLabelWithStyle(
			fmt.Sprintf("⚠ Approval required: %s · %s", SanitizeLine(ap.Tool, 64), SanitizeLine(ap.Risk, 32)),
			fyne.TextAlignLeading, fyne.TextStyle{Bold: true},
		)
		dismissBtn := widget.NewButton("×", func() { _ = v.DismissApproval(aprID) })
		dismissBtn.Importance = widget.LowImportance
		header := container.NewVBox(
			widget.NewSeparator(),
			container.NewBorder(nil, nil, nil, dismissBtn, titleLbl),
		)
		if ap.Reason != "" {
			r := widget.NewLabel(SanitizeLine(ap.Reason, 200))
			r.Wrapping = fyne.TextWrapWord
			header.Add(r)
		}
		preview := container.NewVBox()
		if ap.Summary != "" {
			s := widget.NewLabelWithStyle(SanitizeMultiline(ap.Summary), fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
			s.Wrapping = fyne.TextWrapWord
			preview.Add(s)
		}
		if picker := pickers[aprID]; picker != nil {
			preview.Add(picker.Object())
		} else if ap.Diff != "" {
			df := widget.NewLabelWithStyle(SanitizeMultiline(ap.Diff), fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
			df.Wrapping = fyne.TextWrapWord
			preview.Add(df)
		}
		onceBtn := widget.NewButton("Approve once", func() { _ = v.RespondApproval(aprID, "approve", "once") })
		onceBtn.Importance = widget.HighImportance
		denyBtn := widget.NewButton("Deny", func() { _ = v.RespondApproval(aprID, "deny", "once") })
		actionBtns := []fyne.CanvasObject{onceBtn}
		if ap.Risk == "Exec" {
			if ap.Reason != "destructive" && !strings.HasPrefix(ap.Reason, "[SSH:") && !strings.HasPrefix(ap.Summary, "[SSH:") && !desktop.IsDeleteExecCommand(ap.Summary) {
				if prefix := desktop.SafeExecApprovalPrefix(ap.Summary); prefix != "" {
					p := prefix
					actionBtns = append(actionBtns, widget.NewButton(fmt.Sprintf("Approve %q for thread", p), func() {
						_ = v.RespondApprovalWithPattern(aprID, "approve", "thread", p)
					}))
				} else {
					actionBtns = append(actionBtns, widget.NewButton("Approve for thread", func() {
						_ = v.RespondApproval(aprID, "approve", "thread")
					}))
				}
			}
		} else {
			actionBtns = append(actionBtns, widget.NewButton("Approve for thread", func() {
				_ = v.RespondApproval(aprID, "approve", "thread")
			}))
		}
		actionBtns = append(actionBtns, denyBtn)
		actions := container.NewHBox(actionBtns...)

		var card fyne.CanvasObject
		if len(preview.Objects) > 0 {
			maxPreviewH := float32(110)
			if pickers[aprID] != nil {
				maxPreviewH = 150
			}
			card = container.NewBorder(header, actions, nil, nil, newBoundedVScroll(preview, maxPreviewH))
		} else {
			card = container.NewVBox(header, actions)
		}
		approvalObjs = append(approvalObjs, card)
	}

	v.detailTop.Objects = topObjs
	v.detailTop.Refresh()
	v.approvalBox.Objects = approvalObjs
	v.approvalBox.Refresh()
	if len(approvalObjs) > 0 {
		v.approvalArea.Show()
	} else {
		v.approvalArea.Hide()
	}
	v.approvalArea.Refresh()
	v.detailBottom.Refresh()
	v.chatBox.Objects = chatObjs
	v.chatBox.Refresh()
	v.chatScroll.Refresh()
	if len(v.chatHost.Objects) != 1 || v.chatHost.Objects[0] != v.chatScroll {
		v.chatHost.Objects = []fyne.CanvasObject{v.chatScroll}
		v.chatHost.Refresh()
	}
	if len(v.root.Objects) != 1 || v.root.Objects[0] != v.detailView {
		v.root.Objects = []fyne.CanvasObject{v.detailView}
		v.root.Refresh()
	}
	v.detailView.Refresh()
	v.mu.RLock()
	follow := v.chatFollowBottom
	v.mu.RUnlock()
	if follow {
		v.chatScroll.ScrollToBottom()
	}
}

func (v *ThreadsView) updateScrollFollow(pos fyne.Position) {
	contentH := v.chatBox.MinSize().Height
	viewH := v.chatScroll.Size().Height
	if viewH <= 0 || contentH <= viewH {
		v.mu.Lock()
		v.chatFollowBottom = true
		v.mu.Unlock()
		return
	}
	atBottom := pos.Y+viewH >= contentH-24
	v.mu.Lock()
	v.chatFollowBottom = atBottom
	v.mu.Unlock()
}

func (v *ThreadsView) buildModelPicker() fyne.CanvasObject {
	return v.buildCompactDetailControls(nil)
}

func (v *ThreadsView) buildCompactDetailControls(modeBox fyne.CanvasObject) fyne.CanvasObject {
	providers := v.Providers()
	filtered := v.FilteredModels()
	v.mu.RLock()
	selProv := v.selectedProvider
	activeModel := v.activeModel
	v.mu.RUnlock()
	if len(filtered) == 0 && len(providers) <= 1 && activeModel == "" {
		return nil
	}

	provSelect := widget.NewSelect(providers, nil)
	if selProv == "" {
		selProv = providerAll
	}
	provSelect.SetSelected(selProv)
	provSelect.OnChanged = func(chosen string) {
		if chosen != selProv {
			v.SelectProvider(chosen)
		}
	}

	modelOpts := make([]string, 0, len(filtered)+1)
	seenActive := false
	for _, m := range filtered {
		modelOpts = append(modelOpts, m.ID)
		if m.ID == activeModel {
			seenActive = true
		}
	}
	if activeModel != "" && !seenActive {
		modelOpts = append([]string{activeModel}, modelOpts...)
	}

	modelSelect := widget.NewSelect(modelOpts, nil)
	if activeModel != "" {
		modelSelect.SetSelected(activeModel)
	}
	modelSelect.OnChanged = func(chosen string) {
		if chosen != "" && chosen != activeModel {
			_ = v.SelectModel(chosen)
		}
	}

	refreshBtn := widget.NewButton("↻", func() {
		_ = v.RefreshModels(true)
	})
	provRow := container.NewBorder(nil, nil, widget.NewLabel("Provider:"), refreshBtn, provSelect)
	topRow := provRow
	if modeBox != nil {
		topRow = container.NewGridWithColumns(2, modeBox, provRow)
	}
	return container.NewVBox(
		topRow,
		container.NewBorder(nil, nil, widget.NewLabel("Model:"), nil, modelSelect),
	)
}

// FormatThreadMeta formats one workspace thread row with REQ-ORC-003 fields: attention state,
// queued marker, worktree, pending approvals, state, mode, and agent.
func FormatThreadMeta(r desktop.ThreadRow) string {
	parts := make([]string, 0, 8)
	if host, ok := strings.CutPrefix(strings.TrimSpace(r.ExecutionTarget), "ssh:"); ok && host != "" {
		parts = append(parts, "[SSH: "+host+"]")
	}
	if r.Attention != "" {
		parts = append(parts, SanitizeLine(r.Attention, 24))
	}
	if r.Queued {
		parts = append(parts, "queued")
	}
	if r.WorktreeID != "" {
		parts = append(parts, SanitizeLine(r.WorktreeID, 40))
	} else {
		parts = append(parts, "no worktree")
	}
	if r.Pending == 1 {
		parts = append(parts, "1 approval")
	} else if r.Pending > 1 {
		parts = append(parts, fmt.Sprintf("%d approvals", r.Pending))
	}
	if r.ParentThreadID != "" {
		parts = append(parts, parentRelationLabel(r.Title)+SanitizeLine(r.ParentThreadID, 32))
	}
	if len(r.Plan) > 0 {
		done := 0
		for _, s := range r.Plan {
			if s.Status == planStatusDone {
				done++
			}
		}
		parts = append(parts, fmt.Sprintf("plan %d/%d", done, len(r.Plan)))
	}
	parts = append(parts, nonEmpty(r.State, r.Mode, r.Agent)...)
	return SanitizeLine(strings.Join(parts, " · "), 200)
}

func isForkTitle(title string) bool {
	return strings.HasPrefix(title, "fork:") || strings.HasPrefix(title, "fork (")
}

func parentRelationLabel(title string) string {
	if isForkTitle(title) {
		return "forked from "
	}
	return "subagent of "
}

func planStepIcon(status string) string {
	switch status {
	case planStatusDone:
		return "[x]"
	case "in_progress":
		return "[~]"
	case "blocked":
		return "[!]"
	default:
		return "[ ]"
	}
}

// BuildConfinementNotice returns the exact sandbox and egress disclosure text required by
// REQ-SBX-003, REQ-SBX-005, REQ-SBX-006, and REQ-ACP-007.
func BuildConfinementNotice(d ThreadDetail) string {
	switch d.EgressVisibility {
	case stateConfined:
		return "This agent runs behind Umbral's relay: its model calls go through Umbral and are recorded when they leave the machine, and it reaches nothing else over the network but its relay's port and its own port — and a terminal it opens unasked in full-auto has no network. Umbral does not record its file reads. The kernel confines the agent: it can write this thread's directory only, so it cannot commit, and cannot read Umbral's data or any other thread's worktree; it can still read the repository's main copy."
	case "unobserved":
		base := "This agent's own traffic and file reads are not recorded by Umbral. "
		switch d.Sandbox {
		case stateConfined:
			return base + "The kernel confines the agent: it can write this thread's directory only, so it cannot commit, and cannot read Umbral's data or any other thread's worktree; it can still read the repository's main copy and reach the network."
		case "unconfined":
			return base + "The agent can read the repository's main copy and every other thread's worktree, and runs unconfined: nothing but its own asking keeps it from other files."
		default:
			return base + "The agent can read the repository's main copy and every other thread's worktree."
		}
	}
	if d.Agent == "" && d.Sandbox != "" {
		if d.Sandbox == stateConfined {
			return "full-auto: this thread's commands run without asking. The kernel confines its shell: it can write this thread's worktree only, so it cannot commit, and cannot read Umbral's data; it can still read the rest of your files and reach the network."
		}
		return "full-auto: this thread's commands run without asking, and its shell runs unconfined: a command can write outside the worktree."
	}
	return ""
}

func pendingToMessageAttachments(pending []PendingAttachment) []MessageAttachment {
	if len(pending) == 0 {
		return nil
	}
	out := make([]MessageAttachment, 0, len(pending))
	for _, a := range pending {
		var sz int64
		if info, err := os.Stat(a.Ref); err == nil && !info.IsDir() {
			sz = info.Size()
		}
		out = append(out, MessageAttachment{
			Kind:  a.Kind,
			Ref:   a.Ref,
			Bytes: sz,
		})
	}
	return out
}

func (v *ThreadsView) renderMessageAttachments(atts []MessageAttachment) fyne.CanvasObject {
	if len(atts) == 0 {
		return nil
	}
	v.mu.RLock()
	win := v.win
	player := v.audioPlayer
	v.mu.RUnlock()

	items := make([]fyne.CanvasObject, 0, len(atts))
	for _, att := range atts {
		ref := att.Ref
		label := SanitizeLine(filepath.Base(ref), 32)
		switch att.Kind {
		case ctxKindImage:
			items = append(items, BuildChatImageThumbnail(ref, label, func() {
				ShowImageLightbox(win, ref, label, v.status)
			}))
		case ctxKindAudio:
			items = append(items, BuildChatAudioCard(ref, label, player, win, v.status))
		case ctxKindVideo:
			items = append(items, BuildChatVideoCard(ref, label, win, v.status))
		}
	}
	if len(items) == 0 {
		return nil
	}
	return container.New(&flowWrapLayout{pad: 8}, items...)
}

// VoiceButton returns the composer's microphone recording toggle button (REQ-DSK-023).
func (v *ThreadsView) VoiceButton() *widget.Button {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.voiceBtn
}

// VoiceCancelButton returns the cancel button shown while a voice note is recording (REQ-DSK-023).
func (v *ThreadsView) VoiceCancelButton() *widget.Button {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.voiceCancelBtn
}

// SetMediaControllers injects custom VoiceRecorder and AudioPlayer controllers for testing.
func (v *ThreadsView) SetMediaControllers(rec *VoiceRecorder, player *AudioPlayer) {
	v.mu.Lock()
	if rec != nil {
		v.voiceRec = rec
	}
	if player != nil {
		v.audioPlayer = player
	}
	v.mu.Unlock()
}

// StopMedia terminates any active audio playback or voice recording subprocess cleanly.
func (v *ThreadsView) StopMedia() {
	v.mu.RLock()
	rec := v.voiceRec
	player := v.audioPlayer
	v.mu.RUnlock()
	if rec != nil {
		rec.Cancel()
	}
	if player != nil {
		player.Stop()
	}
	v.resetVoiceButtons()
}

// ToggleVoiceRecording starts recording a WAV voice note if idle, or stops recording and
// attaches the WAV clip to pendingAttachments when active (DD-043, REQ-DSK-023).
func (v *ThreadsView) ToggleVoiceRecording() error {
	v.mu.RLock()
	rec := v.voiceRec
	btn := v.voiceBtn
	cancelBtn := v.voiceCancelBtn
	v.mu.RUnlock()
	if rec == nil {
		return errors.New("voice recorder is unavailable")
	}
	if rec.IsRecording() {
		path, err := rec.Stop()
		v.resetVoiceButtons()
		if err != nil {
			if v.status != nil {
				v.status.ShowError(err)
			}
			return err
		}
		if err := v.AddPendingAttachment(ctxKindAudio, path); err != nil {
			if v.status != nil {
				v.status.ShowError(err)
			}
			return err
		}
		if v.status != nil {
			v.status.SetStatus("Voice note attached")
		}
		return nil
	}
	if _, err := rec.Start(func(elapsed time.Duration) {
		if btn == nil {
			return
		}
		fyne.Do(func() {
			btn.SetText(FormatMediaDuration(elapsed))
		})
	}); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	fyne.Do(func() {
		if btn != nil {
			btn.SetIcon(theme.MediaStopIcon())
			btn.SetText("00:00")
			btn.Importance = widget.DangerImportance
			btn.Refresh()
		}
		if cancelBtn != nil {
			cancelBtn.Show()
		}
	})
	if v.status != nil {
		v.status.SetStatus("Recording voice note…")
	}
	return nil
}

// CancelVoiceRecording aborts an in-progress voice recording and discards its file.
func (v *ThreadsView) CancelVoiceRecording() {
	v.mu.RLock()
	rec := v.voiceRec
	v.mu.RUnlock()
	if rec != nil {
		rec.Cancel()
	}
	v.resetVoiceButtons()
	if v.status != nil {
		v.status.SetStatus("Voice recording cancelled")
	}
}

func (v *ThreadsView) resetVoiceButtons() {
	v.mu.RLock()
	btn := v.voiceBtn
	cancelBtn := v.voiceCancelBtn
	v.mu.RUnlock()
	fyne.Do(func() {
		if btn != nil {
			btn.SetIcon(micIconResource())
			btn.SetText("")
			btn.Importance = widget.MediumImportance
			btn.Refresh()
		}
		if cancelBtn != nil {
			cancelBtn.Hide()
		}
	})
}

func (v *ThreadsView) toggleInlineAudioPreview(path string, btn *widget.Button, baseLabel string) {
	v.mu.RLock()
	player := v.audioPlayer
	v.mu.RUnlock()
	if player == nil {
		return
	}
	if player.IsPlaying(path) {
		player.Stop()
		return
	}
	if err := player.Play(path, func(playing bool, elapsed time.Duration) {
		fyne.Do(func() {
			if playing {
				btn.SetIcon(theme.MediaStopIcon())
				btn.SetText(FormatMediaDuration(elapsed) + " · " + baseLabel)
				btn.Importance = widget.DangerImportance
			} else {
				btn.SetIcon(theme.MediaPlayIcon())
				btn.SetText(baseLabel)
				btn.Importance = widget.MediumImportance
			}
			btn.Refresh()
		})
	}); err != nil && v.status != nil {
		v.status.ShowError(err)
	}
}

func extractMessageText(m rawThreadMessage) string {
	if len(m.Content) > 0 {
		var s string
		if err := json.Unmarshal(m.Content, &s); err == nil {
			return s
		}
		var parts []struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(m.Content, &parts); err == nil {
			var b strings.Builder
			for _, p := range parts {
				b.WriteString(p.Text)
			}
			return b.String()
		}
	}
	return m.Text
}

func nonEmpty(vals ...string) []string {
	out := make([]string, 0, len(vals))
	for _, s := range vals {
		if s != "" {
			out = append(out, SanitizeLine(s, 64))
		}
	}
	return out
}

// newClientMsgID returns a 26-character Crockford base32 ULID for thread.send idempotency.
func newClientMsgID() string {
	var out [26]byte
	ms := uint64(time.Now().UnixMilli())
	for i := 9; i >= 0; i-- {
		out[i] = ulidAlphabet[ms%32]
		ms /= 32
	}
	var rnd [16]byte
	_, _ = rand.Read(rnd[:])
	for i := range 16 {
		out[10+i] = ulidAlphabet[rnd[i]%32]
	}
	return string(out[:])
}
