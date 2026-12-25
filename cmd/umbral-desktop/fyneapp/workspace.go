package fyneapp

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"math"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
	deskports "github.com/ecrespo/umbral/internal/desktop/ports"
)

const (
	defaultSplitRatio     = 0.5
	minSplitRatio         = 0.1
	maxSplitRatio         = 0.9
	defaultResizeDebounce = 250 * time.Millisecond
	defaultAttachCols     = 80
	defaultAttachRows     = 24
	paramPaneID           = "pane_id"
	paramCWD              = "cwd"
	paramSessionID        = "session_id"
	paramLimit            = "limit"
	paramWorkspaceID      = "workspace_id"
	stateRunning          = "running"
	stateWorking          = "working"
	progressIndeterminate = "indeterminate"
	progressPaused        = "paused"
	cmdCompact            = "/compact"
	cmdContext            = "/context"
	catTerminal           = "Terminal"
	catView               = "View"
	kindThread            = "thread"
	stateUnknown          = "unknown"
	recStartLabel         = "● REC"
	dirRight              = "right"
	dirDown               = "down"
	nodeTypeSplit         = "split"
)

// Snapshot mirrors the `session.snapshot` payload returned by umbrald (API §5.3).
type Snapshot struct {
	Seq        uint64          `json:"seq"`
	Focused    FocusState      `json:"focused"`
	Workspaces []WorkspaceInfo `json:"workspaces"`
	Tabs       []TabInfo       `json:"tabs"`
	Panes      []PaneInfo      `json:"panes"`
	Layouts    []LayoutInfo    `json:"layouts"`
}

// FocusState records the daemon's currently focused workspace, tab, and pane.
type FocusState struct {
	WorkspaceID string `json:"workspace_id"`
	TabID       string `json:"tab_id"`
	PaneID      string `json:"pane_id"`
}

// WorkspaceInfo is one workspace in session.snapshot.
type WorkspaceInfo struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	AttentionState string `json:"attention_state"`
	ClosedAt       *int64 `json:"closed_at"`
}

// TabInfo is one tab in session.snapshot.
type TabInfo struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Label       string `json:"label"`
	ClosedAt    *int64 `json:"closed_at"`
}

// DetectedAgent identifies a third-party agent detected inside a pane.
type DetectedAgent struct {
	Name string `json:"name"`
}

// PaneInfo is one pane in session.snapshot.
type PaneInfo struct {
	ID              string         `json:"id"`
	TabID           string         `json:"tab_id"`
	SessionID       string         `json:"session_id"`
	ThreadID        string         `json:"thread_id,omitempty"`
	Label           string         `json:"label"`
	CWD             string         `json:"cwd"`
	AttentionState  string         `json:"attention_state"`
	StateSource     string         `json:"state_source,omitempty"`
	DetectedAgent   *DetectedAgent `json:"detected_agent"`
	ProgressState   string         `json:"progress_state,omitempty"`
	ProgressPercent *int           `json:"progress_percent,omitempty"`
	ListeningPorts  []int          `json:"listening_ports,omitempty"`
}

// LayoutInfo holds one tab's split layout tree.
type LayoutInfo struct {
	TabID         string      `json:"tab_id"`
	FocusedPaneID string      `json:"focused_pane_id"`
	Root          *LayoutNode `json:"root"`
}

// LayoutNode is a recursive split or leaf pane in a tab layout.
type LayoutNode struct {
	Type      string      `json:"type"`
	Direction string      `json:"direction,omitempty"`
	Ratio     float64     `json:"ratio,omitempty"`
	PaneID    string      `json:"pane_id,omitempty"`
	First     *LayoutNode `json:"first,omitempty"`
	Second    *LayoutNode `json:"second,omitempty"`
}

type notificationPayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// WorkspaceView manages the sidebar tree, recursive split panes, terminal attachment,
// notifications, and live-handoff reconnect state (REQ-DSK-001, REQ-HND-001).
type WorkspaceView struct {
	bridge  BridgeClient
	status  *StatusBar
	homeDir string

	mu                 sync.RWMutex
	snap               Snapshot
	focusedWorkspaceID string
	focusedTabID       string
	focusedPaneID      string
	terminals          map[string]*Terminal
	attached           map[string]bool
	workspaceSummaries []string
	panesRoot          fyne.CanvasObject
	onWorkspaceFocus   func(workspaceID string)
	onPaneFocus        func(paneID, sessionID string)
	onTabsChanged      func()
	onDaemonNotify     func(method string, params []byte)
	window             fyne.Window
	i18n               *Translator
	confirmClose       func(title, body string, onConfirm func())
	isThreadRunning    func(threadID string) bool
	onOpenURL          func(rawURL string)
	sshHostProvider    func() string
	paneLinkProvider   func(paneID string) (active, linked bool, toggle func())
	extraFrameHandler  func(sessionID string, frame deskports.Frame) bool
	agentViewThreadID  string
	agentViewTitle     string
	agentViewSessionID string
	agentViewTakenOver bool
	agentViewActive    bool
	agentViewTerm      *Terminal
	onAgentTakeOver    func(threadID string) error
	onAgentHandBack    func(threadID string) error
	trackedSplits      []trackedSplit
	paneFocusBars      map[string]*canvas.Rectangle
	resizeDebounce     time.Duration
	resizeTimer        *time.Timer
	resizePendingPane  string
	resizePendingRatio float64

	treeBox    *fyne.Container
	treeScroll *container.Scroll
	panesHost  *fyne.Container
}

type trackedSplit struct {
	split      *container.Split
	paneID     string
	lastOffset float64
}

// NewWorkspaceView builds the workspace tree and split-pane container over bridge.
func NewWorkspaceView(bridge BridgeClient, status *StatusBar, homeDir string) *WorkspaceView {
	treeBox := container.NewVBox()
	panesHost := container.NewStack(container.NewCenter(widget.NewLabel("No tab. Create a workspace.")))
	return &WorkspaceView{
		bridge:         bridge,
		status:         status,
		homeDir:        homeDir,
		terminals:      make(map[string]*Terminal),
		attached:       make(map[string]bool),
		paneFocusBars:  make(map[string]*canvas.Rectangle),
		resizeDebounce: defaultResizeDebounce,
		treeBox:        treeBox,
		treeScroll:     container.NewVScroll(treeBox),
		panesHost:      panesHost,
	}
}

// SetOnWorkspaceFocus registers a callback invoked whenever the focused workspace changes.
func (v *WorkspaceView) SetOnWorkspaceFocus(fn func(workspaceID string)) {
	v.mu.Lock()
	v.onWorkspaceFocus = fn
	v.mu.Unlock()
}

// SetOnPaneFocus registers a callback invoked whenever the focused pane changes.
func (v *WorkspaceView) SetOnPaneFocus(fn func(paneID, sessionID string)) {
	v.mu.Lock()
	v.onPaneFocus = fn
	v.mu.Unlock()
}

// SetOnTabsChanged registers a callback invoked whenever tabs or workspace state change (REQ-DSK-018).
func (v *WorkspaceView) SetOnTabsChanged(fn func()) {
	v.mu.Lock()
	v.onTabsChanged = fn
	v.mu.Unlock()
}

// SetTranslator configures localized strings for the Workspaces rail and dialogs.
func (v *WorkspaceView) SetTranslator(tr *Translator) {
	v.mu.Lock()
	v.i18n = tr
	v.mu.Unlock()
	v.rebuildTree()
}

func (v *WorkspaceView) tr(key string) string {
	v.mu.RLock()
	tr := v.i18n
	v.mu.RUnlock()
	if tr == nil {
		return NewTranslator(langEN).T(key)
	}
	return tr.T(key)
}

// SetOnDaemonNotification registers a listener for daemon notifications (threads, approvals, MCP).
func (v *WorkspaceView) SetOnDaemonNotification(fn func(method string, params []byte)) {
	v.mu.Lock()
	v.onDaemonNotify = fn
	v.mu.Unlock()
}

// SetWindow attaches the host window used for safe-close confirmation dialogs (REQ-DSK-014).
func (v *WorkspaceView) SetWindow(w fyne.Window) {
	v.mu.Lock()
	v.window = w
	v.mu.Unlock()
}

// SetConfirmClose overrides the safe-close confirmation callback (primarily for headless tests).
func (v *WorkspaceView) SetConfirmClose(fn func(title, body string, onConfirm func())) {
	v.mu.Lock()
	v.confirmClose = fn
	v.mu.Unlock()
}

// SetThreadRunningChecker wires a predicate reporting whether threadID is actively running (REQ-DSK-014).
func (v *WorkspaceView) SetThreadRunningChecker(fn func(threadID string) bool) {
	v.mu.Lock()
	v.isThreadRunning = fn
	v.mu.Unlock()
}

// SetOnOpenURL overrides the browser-open handler invoked when clicking a local port badge (REQ-RMT-010/011).
func (v *WorkspaceView) SetOnOpenURL(fn func(rawURL string)) {
	v.mu.Lock()
	v.onOpenURL = fn
	v.mu.Unlock()
}

// SetSSHHostProvider supplies the active SSH host alias (or "" for local) for 1-click port forwarding (REQ-RMT-011).
func (v *WorkspaceView) SetSSHHostProvider(fn func() string) {
	v.mu.Lock()
	v.sshHostProvider = fn
	v.mu.Unlock()
}

// SetPaneLinkProvider wires a 1-click thread-pane link toggle button on each terminal pane header (REQ-DSK-020).
func (v *WorkspaceView) SetPaneLinkProvider(fn func(paneID string) (active, linked bool, toggle func())) {
	v.mu.Lock()
	v.paneLinkProvider = fn
	v.mu.Unlock()
}

// SetExtraFrameHandler routes VT frames for sessions not owned by a workspace pane (e.g. a thread's
// live Agent Terminal split viewer, DD-042).
func (v *WorkspaceView) SetExtraFrameHandler(fn func(sessionID string, frame deskports.Frame) bool) {
	v.mu.Lock()
	v.extraFrameHandler = fn
	v.mu.Unlock()
}

// SetAgentControlHandlers registers callbacks for Take Over and Hand Back buttons on the main-area
// Agent Terminal tab (REQ-FTU-002, DD-042).
func (v *WorkspaceView) SetAgentControlHandlers(takeOver, handBack func(threadID string) error) {
	v.mu.Lock()
	v.onAgentTakeOver = takeOver
	v.onAgentHandBack = handBack
	v.mu.Unlock()
}

// AgentTerminalState reports the current main-area Agent Terminal tab state.
func (v *WorkspaceView) AgentTerminalState() (active bool, threadID, title, sessionID string, takenOver bool) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.agentViewActive, v.agentViewThreadID, v.agentViewTitle, v.agentViewSessionID, v.agentViewTakenOver
}

// SetAgentTerminal attaches a thread's live Agent PTY to the main center terminal area as a dedicated
// tab alongside normal user tabs (keeping the chat panel clean and preserving Art. 5 isolation).
func (v *WorkspaceView) SetAgentTerminal(threadID, title, sessionID string, activate bool) {
	if sessionID == "" {
		return
	}
	v.mu.Lock()
	prevSID := v.agentViewSessionID
	needAttach := prevSID != sessionID || v.agentViewTerm == nil
	v.agentViewThreadID = threadID
	v.agentViewTitle = title
	v.agentViewSessionID = sessionID
	if prevSID != sessionID {
		v.agentViewTakenOver = false
	}
	if activate {
		v.agentViewActive = true
	}
	if needAttach {
		sid := sessionID
		v.agentViewTerm = NewTerminal(TerminalConfig{
			SessionID: sid,
			OnInput: func(s, data string) {
				v.mu.RLock()
				taken := v.agentViewTakenOver
				v.mu.RUnlock()
				if !taken || v.bridge == nil {
					return
				}
				_ = v.bridge.Input(s, data)
			},
			OnResize: func(s string, cols, rows int) {
				if v.bridge != nil {
					_ = v.bridge.Resize(s, cols, rows)
				}
			},
			OnScroll: func(s string, delta int) {
				if sc, ok := v.bridge.(sessionScroller); ok {
					_ = sc.Scroll(s, delta)
				}
			},
		})
	}
	showNow := v.agentViewActive
	tabsCB := v.onTabsChanged
	v.mu.Unlock()

	if prevSID != "" && prevSID != sessionID && v.bridge != nil {
		_ = v.bridge.Detach(prevSID)
	}
	if needAttach && v.bridge != nil {
		_ = v.bridge.Attach(sessionID, defaultAttachCols, defaultAttachRows)
	}
	if showNow {
		v.rebuildPanes(false)
	}
	if tabsCB != nil {
		tabsCB()
	}
}

// FocusAgentTerminal switches the main center terminal area to the active thread's Agent Terminal.
func (v *WorkspaceView) FocusAgentTerminal() {
	v.mu.Lock()
	if v.agentViewSessionID == "" {
		v.mu.Unlock()
		return
	}
	v.agentViewActive = true
	tabsCB := v.onTabsChanged
	v.mu.Unlock()

	v.rebuildPanes(false)
	if tabsCB != nil {
		tabsCB()
	}
}

// HideAgentTerminal returns the main center terminal area to the active user terminal tab while
// keeping the Agent Terminal tab available in the horizontal tab bar.
func (v *WorkspaceView) HideAgentTerminal() {
	v.mu.Lock()
	wasActive := v.agentViewActive
	v.agentViewActive = false
	tabsCB := v.onTabsChanged
	v.mu.Unlock()

	if wasActive {
		v.rebuildPanes(false)
	}
	if tabsCB != nil {
		tabsCB()
	}
}

// ClearAgentTerminal detaches any attached Agent PTY and removes the Agent Terminal tab from the bar.
func (v *WorkspaceView) ClearAgentTerminal() {
	v.mu.Lock()
	oldSID := v.agentViewSessionID
	wasActive := v.agentViewActive
	v.agentViewThreadID = ""
	v.agentViewTitle = ""
	v.agentViewSessionID = ""
	v.agentViewTakenOver = false
	v.agentViewActive = false
	v.agentViewTerm = nil
	tabsCB := v.onTabsChanged
	v.mu.Unlock()

	if oldSID != "" && v.bridge != nil {
		_ = v.bridge.Detach(oldSID)
	}
	if wasActive {
		v.rebuildPanes(false)
	}
	if tabsCB != nil {
		tabsCB()
	}
}

// SetAgentTakenOver updates whether the main-area Agent Terminal currently forwards user keystrokes.
func (v *WorkspaceView) SetAgentTakenOver(taken bool) {
	v.mu.Lock()
	v.agentViewTakenOver = taken
	active := v.agentViewActive
	term := v.agentViewTerm
	win := v.window
	v.mu.Unlock()
	if active {
		v.rebuildPanes(false)
		if taken && win != nil && term != nil {
			runOnUI(func() {
				if c := win.Canvas(); c != nil {
					c.Focus(term)
				}
			})
		}
	}
}

// UpdateAgentTerminalTitle updates the title displayed on the Agent Terminal tab and header.
func (v *WorkspaceView) UpdateAgentTerminalTitle(threadID, title string) {
	v.mu.Lock()
	if v.agentViewThreadID != threadID {
		v.mu.Unlock()
		return
	}
	v.agentViewTitle = title
	active := v.agentViewActive
	tabsCB := v.onTabsChanged
	v.mu.Unlock()
	if active {
		v.rebuildPanes(false)
	}
	if tabsCB != nil {
		tabsCB()
	}
}

// RefreshPaneHeaders re-renders the active tab's pane layout (e.g. when thread pane link state changes).
func (v *WorkspaceView) RefreshPaneHeaders() {
	v.rebuildPanes(false)
}

// WorkspacePaneOptions lists all open panes across all tabs of the active workspace (REQ-DSK-020).
func (v *WorkspaceView) WorkspacePaneOptions() []PaneOption {
	v.mu.RLock()
	snap := v.snap
	wsID := v.focusedWorkspaceID
	v.mu.RUnlock()

	tabsByID := make(map[string]TabInfo, len(snap.Tabs))
	for _, t := range snap.Tabs {
		if t.ClosedAt == nil && (wsID == "" || t.WorkspaceID == wsID) {
			tabsByID[t.ID] = t
		}
	}
	var out []PaneOption
	for _, p := range snap.Panes {
		tab, ok := tabsByID[p.TabID]
		if !ok {
			continue
		}
		tLbl := SanitizeLine(tab.Label, 24)
		if tLbl == "" {
			tLbl = tab.ID
		}
		out = append(out, PaneOption{
			PaneID:   p.ID,
			TabID:    p.TabID,
			TabLabel: tLbl,
			Label:    p.Label,
			CWD:      p.CWD,
		})
	}
	return out
}

// HandlePortBadgeClick opens http://127.0.0.1:<port> for local panes, or establishes a
// localhost-only SSH TCP forward (`ssh.forward.add`) when targeting an SSH host (REQ-RMT-011).
func (v *WorkspaceView) HandlePortBadgeClick(_ string, port int) (string, error) {
	if port < 1 || port > 65535 {
		return "", fmt.Errorf("invalid port %d", port)
	}
	v.mu.RLock()
	sshProvider := v.sshHostProvider
	openFn := v.onOpenURL
	v.mu.RUnlock()

	targetURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	if sshProvider != nil {
		if host := strings.TrimSpace(sshProvider()); host != "" && v.bridge != nil {
			fwd, err := v.bridge.SSHForwardAdd(host, port, "127.0.0.1", 0)
			if err != nil {
				if v.status != nil {
					v.status.ShowError(err)
				}
				return "", err
			}
			targetURL = "http://" + fwd.LocalAddr
			if v.status != nil {
				v.status.SetStatus(fmt.Sprintf("Forwarding %s -> %s:%d", fwd.LocalAddr, host, port))
			}
		}
	}

	if openFn != nil {
		openFn(targetURL)
	} else if app := fyne.CurrentApp(); app != nil {
		if u, err := url.Parse(targetURL); err == nil {
			_ = app.OpenURL(u)
		}
	}
	if v.status != nil && (sshProvider == nil || strings.TrimSpace(sshProvider()) == "") {
		v.status.SetStatus("Opened " + targetURL)
	}
	return targetURL, nil
}

// Snapshot returns a copy of the latest daemon workspace snapshot for Command Palette and Activity views.
func (v *WorkspaceView) Snapshot() Snapshot {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.snap
}

// FocusedTerminalPlainText returns the visible plain text of the currently focused terminal pane.
func (v *WorkspaceView) FocusedTerminalPlainText() string {
	sid := v.FocusedSessionID()
	if sid == "" {
		return ""
	}
	if term := v.Terminal(sid); term != nil {
		return term.PlainText()
	}
	return ""
}

// TreeObject returns the sidebar widget showing workspaces and tabs.
func (v *WorkspaceView) TreeObject() fyne.CanvasObject { return v.treeScroll }

// PanesObject returns the center container hosting the focused tab's split panes.
func (v *WorkspaceView) PanesObject() fyne.CanvasObject { return v.panesHost }

// PanesRoot returns the root canvas object rendered inside the panes host (e.g. *container.Split).
func (v *WorkspaceView) PanesRoot() fyne.CanvasObject {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.panesRoot
}

// FocusedWorkspaceID returns the active workspace identifier.
func (v *WorkspaceView) FocusedWorkspaceID() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.focusedWorkspaceID
}

// FocusedTabID returns the active tab identifier.
func (v *WorkspaceView) FocusedTabID() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.focusedTabID
}

// FocusedPaneID returns the active pane identifier.
func (v *WorkspaceView) FocusedPaneID() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.focusedPaneID
}

// FocusedSessionID returns the PTY session ID of the currently focused pane, if any.
func (v *WorkspaceView) FocusedSessionID() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	for _, p := range v.snap.Panes {
		if p.ID == v.focusedPaneID {
			return p.SessionID
		}
	}
	return ""
}

// Terminal returns the live Terminal widget attached to sessionID, or nil.
func (v *WorkspaceView) Terminal(sessionID string) *Terminal {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.terminals[sessionID]
}

// WorkspaceSummaries returns the formatted sidebar labels of open workspaces.
func (v *WorkspaceView) WorkspaceSummaries() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]string, len(v.workspaceSummaries))
	copy(out, v.workspaceSummaries)
	return out
}

// Refresh fetches a fresh session.snapshot from the daemon and rebuilds the tree and panes.
func (v *WorkspaceView) Refresh() error {
	if v.bridge == nil {
		return nil
	}
	var snap Snapshot
	if err := callJSON(v.bridge, "session.snapshot", nil, &snap); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.ApplySnapshot(snap)
	return nil
}

// EnsureInitialWorkspace refreshes the snapshot and creates a starter workspace in the user's
// home directory when the daemon currently has no open workspaces (REQ-DSK-001).
func (v *WorkspaceView) EnsureInitialWorkspace() error {
	if err := v.Refresh(); err != nil {
		return err
	}
	v.mu.RLock()
	hasOpen := false
	for _, ws := range v.snap.Workspaces {
		if ws.ClosedAt == nil {
			hasOpen = true
			break
		}
	}
	v.mu.RUnlock()
	if hasOpen || v.bridge == nil {
		return nil
	}
	if err := callJSON(v.bridge, "workspace.create", map[string]string{paramCWD: v.focusedCWD()}, nil); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	return v.Refresh()
}

// ApplySnapshot updates the sidebar and active tab split tree from snap.
func (v *WorkspaceView) ApplySnapshot(snap Snapshot) {
	v.mu.Lock()
	prevWS := v.focusedWorkspaceID
	v.snap = snap
	openTabs := make([]TabInfo, 0, len(snap.Tabs))
	for _, t := range snap.Tabs {
		if t.ClosedAt == nil {
			openTabs = append(openTabs, t)
		}
	}
	if !hasTab(openTabs, v.focusedTabID) {
		if snap.Focused.TabID != "" && hasTab(openTabs, snap.Focused.TabID) {
			v.focusedTabID = snap.Focused.TabID
		} else if snap.Focused.WorkspaceID != "" {
			v.focusedTabID = ""
			for _, t := range openTabs {
				if t.WorkspaceID == snap.Focused.WorkspaceID {
					v.focusedTabID = t.ID
					break
				}
			}
			if v.focusedTabID == "" && len(openTabs) > 0 {
				v.focusedTabID = openTabs[0].ID
			}
		} else if len(openTabs) > 0 {
			v.focusedTabID = openTabs[0].ID
		} else {
			v.focusedTabID = ""
		}
	}
	if v.focusedWorkspaceID == "" || !hasWorkspace(snap.Workspaces, v.focusedWorkspaceID) {
		v.focusedWorkspaceID = snap.Focused.WorkspaceID
	}
	for _, t := range openTabs {
		if t.ID == v.focusedTabID {
			v.focusedWorkspaceID = t.WorkspaceID
			break
		}
	}
	v.syncFocusedPaneLocked()
	curWS := v.focusedWorkspaceID
	wsCB := v.onWorkspaceFocus
	tabsCB := v.onTabsChanged
	v.mu.Unlock()

	v.rebuildTree()
	v.rebuildPanes(false)
	if tabsCB != nil {
		tabsCB()
	}
	if wsCB != nil && curWS != "" && curWS != prevWS {
		wsCB(curWS)
	}
}

// syncFocusedPaneLocked ensures v.focusedPaneID always belongs to v.focusedTabID so
// callers such as ThreadsView.CreateThread never receive a stale pane ID from another
// workspace or tab.
func (v *WorkspaceView) syncFocusedPaneLocked() {
	if v.focusedTabID == "" {
		v.focusedPaneID = ""
		return
	}
	for _, p := range v.snap.Panes {
		if p.ID == v.focusedPaneID && p.TabID == v.focusedTabID {
			return
		}
	}
	if v.snap.Focused.PaneID != "" {
		for _, p := range v.snap.Panes {
			if p.ID == v.snap.Focused.PaneID && p.TabID == v.focusedTabID {
				v.focusedPaneID = p.ID
				return
			}
		}
	}
	for _, l := range v.snap.Layouts {
		if l.TabID == v.focusedTabID && l.FocusedPaneID != "" {
			for _, p := range v.snap.Panes {
				if p.ID == l.FocusedPaneID && p.TabID == v.focusedTabID {
					v.focusedPaneID = p.ID
					return
				}
			}
		}
	}
	for _, p := range v.snap.Panes {
		if p.TabID == v.focusedTabID {
			v.focusedPaneID = p.ID
			return
		}
	}
	v.focusedPaneID = ""
}

// FocusWorkspace switches the active workspace via `workspace.focus`, updates the visible
// tab/panes to the target workspace, and notifies listeners such as ThreadsView (REQ-DSK-018).
func (v *WorkspaceView) FocusWorkspace(wsID string) error {
	wsID = strings.TrimSpace(wsID)
	if wsID == "" {
		return nil
	}
	if v.bridge != nil {
		if err := callJSON(v.bridge, "workspace.focus", map[string]string{paramWorkspaceID: wsID}, nil); err != nil {
			if v.status != nil {
				v.status.ShowError(err)
			}
			return err
		}
		v.mu.Lock()
		v.agentViewActive = false
		v.focusedTabID = ""
		v.focusedPaneID = ""
		v.mu.Unlock()
		return v.Refresh()
	}

	v.mu.Lock()
	prevWS := v.focusedWorkspaceID
	v.agentViewActive = false
	v.focusedWorkspaceID = wsID
	v.focusedTabID = ""
	v.focusedPaneID = ""
	for _, t := range v.snap.Tabs {
		if t.ClosedAt == nil && t.WorkspaceID == wsID {
			v.focusedTabID = t.ID
			break
		}
	}
	v.syncFocusedPaneLocked()
	wsCB := v.onWorkspaceFocus
	tabsCB := v.onTabsChanged
	v.mu.Unlock()

	v.rebuildTree()
	v.rebuildPanes(false)
	v.focusActiveTerminal()
	if tabsCB != nil {
		tabsCB()
	}
	if wsCB != nil && wsID != prevWS {
		wsCB(wsID)
	}
	return nil
}

// FocusTab switches the visible tab, notifies the daemon, and detaches sessions left behind.
func (v *WorkspaceView) FocusTab(tabID string) {
	v.mu.Lock()
	prevWS := v.focusedWorkspaceID
	v.agentViewActive = false
	v.focusedTabID = tabID
	for _, t := range v.snap.Tabs {
		if t.ID == tabID {
			v.focusedWorkspaceID = t.WorkspaceID
			break
		}
	}
	v.syncFocusedPaneLocked()
	curWS := v.focusedWorkspaceID
	wsCB := v.onWorkspaceFocus
	tabsCB := v.onTabsChanged
	v.mu.Unlock()

	v.rebuildTree()
	v.rebuildPanes(false)
	v.focusActiveTerminal()
	if tabsCB != nil {
		tabsCB()
	}
	if v.bridge != nil {
		if err := callJSON(v.bridge, "tab.focus", map[string]string{"tab_id": tabID}, nil); err != nil && v.status != nil {
			v.status.ShowError(err)
		}
	}
	if wsCB != nil && curWS != "" && curWS != prevWS {
		wsCB(curWS)
	}
}

func (v *WorkspaceView) focusActiveTerminal() {
	v.mu.RLock()
	win := v.window
	var term *Terminal
	if v.agentViewActive && v.agentViewTerm != nil {
		term = v.agentViewTerm
	} else {
		for _, p := range v.snap.Panes {
			if p.ID == v.focusedPaneID {
				term = v.terminals[p.SessionID]
				break
			}
		}
	}
	v.mu.RUnlock()
	if win != nil && term != nil && win.Canvas() != nil && win.Canvas().Focused() != term {
		win.Canvas().Focus(term)
	}
}

// FocusPane records focus on paneID and notifies the daemon.
func (v *WorkspaceView) FocusPane(paneID string) {
	var sessionID string
	v.mu.Lock()
	v.focusedPaneID = paneID
	for _, p := range v.snap.Panes {
		if p.ID == paneID {
			sessionID = p.SessionID
			break
		}
	}
	bars := make(map[string]*canvas.Rectangle, len(v.paneFocusBars))
	for id, rect := range v.paneFocusBars {
		bars[id] = rect
	}
	cb := v.onPaneFocus
	v.mu.Unlock()

	for id, rect := range bars {
		if id == paneID {
			rect.FillColor = colorAccent
		} else {
			rect.FillColor = color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0x60}
		}
		rect.Refresh()
	}
	v.focusActiveTerminal()

	if v.bridge != nil {
		_ = callJSON(v.bridge, "pane.focus", map[string]string{paramPaneID: paneID}, nil)
	}
	if cb != nil {
		cb(paneID, sessionID)
	}
}

// SetResizeDebounce overrides the debounce interval used before persisting split divider drags (for tests).
func (v *WorkspaceView) SetResizeDebounce(d time.Duration) {
	v.mu.Lock()
	if d <= 0 {
		d = defaultResizeDebounce
	}
	v.resizeDebounce = d
	v.mu.Unlock()
}

// SchedulePaneResize debounces and persists a split ratio change via `pane.resize` (REQ-WS-012, REQ-DSK-019).
func (v *WorkspaceView) SchedulePaneResize(paneID string, ratio float64) {
	if paneID == "" || v.bridge == nil {
		return
	}
	clamped := clampRatio(ratio)
	v.mu.Lock()
	delay := v.resizeDebounce
	if delay <= 0 {
		delay = defaultResizeDebounce
	}
	v.resizePendingPane = paneID
	v.resizePendingRatio = clamped
	if v.resizeTimer != nil {
		v.resizeTimer.Stop()
	}
	v.resizeTimer = time.AfterFunc(delay, func() {
		v.flushPendingResize()
	})
	v.mu.Unlock()
}

func (v *WorkspaceView) flushPendingResize() {
	v.mu.Lock()
	pid := v.resizePendingPane
	ratio := v.resizePendingRatio
	v.resizePendingPane = ""
	v.mu.Unlock()
	if pid == "" || v.bridge == nil {
		return
	}
	if err := v.bridge.ResizePane(pid, ratio); err != nil && v.status != nil {
		v.status.ShowError(err)
	}
}

// StartSplitObserver polls mounted split containers on Fyne's UI thread while ctx is active
// and persists dragged divider ratios via debounced `pane.resize` calls (REQ-DSK-019).
func (v *WorkspaceView) StartSplitObserver(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(400 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				v.mu.RLock()
				hasSplits := len(v.trackedSplits) > 0
				v.mu.RUnlock()
				if !hasSplits {
					continue
				}
				fyne.Do(v.SyncSplitOffsets)
			}
		}
	}()
}

// SyncSplitOffsets inspects all mounted split containers on the UI thread and schedules a
// debounced `pane.resize` RPC whenever a divider offset moved (REQ-DSK-019).
func (v *WorkspaceView) SyncSplitOffsets() {
	v.mu.Lock()
	type changed struct {
		paneID string
		ratio  float64
	}
	var updates []changed
	for i := range v.trackedSplits {
		ts := &v.trackedSplits[i]
		if ts.split == nil || ts.paneID == "" {
			continue
		}
		cur := clampRatio(ts.split.Offset)
		if math.Abs(cur-ts.lastOffset) >= 0.01 {
			ts.lastOffset = cur
			updates = append(updates, changed{paneID: ts.paneID, ratio: cur})
		}
	}
	v.mu.Unlock()
	for _, u := range updates {
		v.SchedulePaneResize(u.paneID, u.ratio)
	}
}

type paneRect struct {
	paneID         string
	x0, y0, x1, y1 float64
}

func collectPaneRects(node *LayoutNode, x0, y0, x1, y1 float64, out *[]paneRect) {
	if node == nil {
		return
	}
	if node.Type == nodeTypeSplit {
		r := clampRatio(node.Ratio)
		if node.Direction == dirDown {
			mid := y0 + (y1-y0)*r
			collectPaneRects(node.First, x0, y0, x1, mid, out)
			collectPaneRects(node.Second, x0, mid, x1, y1, out)
		} else {
			mid := x0 + (x1-x0)*r
			collectPaneRects(node.First, x0, y0, mid, y1, out)
			collectPaneRects(node.Second, mid, y0, x1, y1, out)
		}
		return
	}
	if node.PaneID != "" {
		*out = append(*out, paneRect{paneID: node.PaneID, x0: x0, y0: y0, x1: x1, y1: y1})
	}
}

// FocusAdjacentPane moves focus spatially to the nearest split pane in direction
// ("left", "right", "up", or "down") within the active tab (REQ-DSK-019).
func (v *WorkspaceView) FocusAdjacentPane(direction string) string {
	v.mu.RLock()
	focusedTab := v.focusedTabID
	focusedPane := v.focusedPaneID
	var root *LayoutNode
	for i := range v.snap.Layouts {
		if v.snap.Layouts[i].TabID == focusedTab {
			root = v.snap.Layouts[i].Root
			break
		}
	}
	v.mu.RUnlock()

	if root == nil {
		return ""
	}
	var rects []paneRect
	collectPaneRects(root, 0, 0, 1, 1, &rects)
	if len(rects) <= 1 {
		return ""
	}
	var cur *paneRect
	for i := range rects {
		if rects[i].paneID == focusedPane {
			cur = &rects[i]
			break
		}
	}
	if cur == nil {
		v.FocusPane(rects[0].paneID)
		return rects[0].paneID
	}

	const eps = 1e-6
	bestID := ""
	bestDist := math.MaxFloat64
	bestOverlap := -1.0
	for _, cand := range rects {
		if cand.paneID == cur.paneID {
			continue
		}
		var dist, overlap float64
		switch direction {
		case dirRight:
			if cand.x0 < cur.x1-eps {
				continue
			}
			dist = cand.x0 - cur.x1
			overlap = math.Min(cur.y1, cand.y1) - math.Max(cur.y0, cand.y0)
		case "left":
			if cand.x1 > cur.x0+eps {
				continue
			}
			dist = cur.x0 - cand.x1
			overlap = math.Min(cur.y1, cand.y1) - math.Max(cur.y0, cand.y0)
		case dirDown:
			if cand.y0 < cur.y1-eps {
				continue
			}
			dist = cand.y0 - cur.y1
			overlap = math.Min(cur.x1, cand.x1) - math.Max(cur.x0, cand.x0)
		case "up":
			if cand.y1 > cur.y0+eps {
				continue
			}
			dist = cur.y0 - cand.y1
			overlap = math.Min(cur.x1, cand.x1) - math.Max(cur.x0, cand.x0)
		default:
			continue
		}
		if overlap <= 0 {
			continue
		}
		if dist < bestDist-eps || (math.Abs(dist-bestDist) <= eps && overlap > bestOverlap) {
			bestDist = dist
			bestOverlap = overlap
			bestID = cand.paneID
		}
	}
	if bestID != "" {
		v.FocusPane(bestID)
	}
	return bestID
}

// HandleEvent processes a dispatched desktop.Bridge event on Fyne's UI thread.
func (v *WorkspaceView) HandleEvent(ev Event) {
	switch ev.Name {
	case desktop.EventFrame:
		v.handleFrameEvent(ev.Data)
	case desktop.EventDaemon:
		v.handleDaemonNotification(ev.Data)
	case desktop.EventReconnecting:
		if v.status != nil {
			v.status.ShowReconnecting()
		}
	case desktop.EventReconnected:
		lost := extractLostSessions(ev.Data)
		if v.status != nil {
			v.status.ShowReconnected(lost)
		}
		if err := v.Refresh(); err == nil {
			v.rebuildPanes(true)
		}
	case desktop.EventDisconnected:
		if v.status != nil {
			v.status.ShowDisconnected()
		}
	}
}

func (v *WorkspaceView) handleFrameEvent(data any) {
	var sid string
	var frame deskports.Frame
	switch f := data.(type) {
	case desktop.Frame:
		sid, frame = f.SessionID, f.Frame
	case *desktop.Frame:
		if f == nil {
			return
		}
		sid, frame = f.SessionID, f.Frame
	default:
		return
	}
	if term := v.Terminal(sid); term != nil {
		term.SetFrame(frame)
		return
	}
	v.mu.RLock()
	agentSID := v.agentViewSessionID
	agentTerm := v.agentViewTerm
	extra := v.extraFrameHandler
	v.mu.RUnlock()
	if agentSID != "" && agentSID == sid && agentTerm != nil {
		agentTerm.SetFrame(frame)
		return
	}
	if extra != nil {
		extra(sid, frame)
	}
}

func (v *WorkspaceView) handleDaemonNotification(data any) {
	var n desktop.Notification
	switch x := data.(type) {
	case desktop.Notification:
		n = x
	case *desktop.Notification:
		if x == nil {
			return
		}
		n = *x
	default:
		return
	}

	if n.Method == "notification.posted" {
		var p notificationPayload
		if err := json.Unmarshal(n.Params, &p); err == nil && v.status != nil {
			v.status.ShowNotice(p.Title, p.Body)
		}
		return
	}

	if isTreeNotification(n.Method) {
		_ = v.Refresh()
	}
	v.mu.RLock()
	cb := v.onDaemonNotify
	v.mu.RUnlock()
	if cb != nil {
		cb(n.Method, n.Params)
	}
}

func isTreeNotification(method string) bool {
	return strings.HasPrefix(method, "workspace.") ||
		strings.HasPrefix(method, "tab.") ||
		strings.HasPrefix(method, "pane.") ||
		method == "layout.updated"
}

func (v *WorkspaceView) rebuildTree() {
	v.mu.RLock()
	snap := v.snap
	focusedWS := v.focusedWorkspaceID
	v.mu.RUnlock()

	tabsByWS := make(map[string]int, len(snap.Workspaces))
	firstCWDByWS := make(map[string]string, len(snap.Workspaces))
	tabToWS := make(map[string]string, len(snap.Tabs))
	for _, tab := range snap.Tabs {
		if tab.ClosedAt != nil {
			continue
		}
		tabsByWS[tab.WorkspaceID]++
		tabToWS[tab.ID] = tab.WorkspaceID
	}
	for _, p := range snap.Panes {
		wsID := tabToWS[p.TabID]
		if wsID != "" && firstCWDByWS[wsID] == "" && strings.TrimSpace(p.CWD) != "" {
			firstCWDByWS[wsID] = p.CWD
		}
	}

	items := make([]fyne.CanvasObject, 0, len(snap.Workspaces)*2+2)
	summaries := make([]string, 0, len(snap.Workspaces))

	for _, ws := range snap.Workspaces {
		if ws.ClosedAt != nil {
			continue
		}
		summary := formatWorkspaceSummary(ws)
		summaries = append(summaries, summary)

		wsID := ws.ID
		currentLabel := ws.Label
		displayName := SanitizeLine(ws.Label, 28)
		if displayName == "" {
			if dir := firstCWDByWS[wsID]; dir != "" {
				if base := filepath.Base(dir); base != "" && base != "." && base != "/" {
					displayName = SanitizeLine(base, 24)
				}
			}
		}
		if displayName == "" {
			displayName = ws.ID
		}
		nTabs := tabsByWS[wsID]
		var tabSuffix string
		if nTabs == 1 {
			tabSuffix = v.tr("ws.tabs_singular")
		} else {
			tabSuffix = fmt.Sprintf(v.tr("ws.tabs_plural"), nTabs)
		}
		btnText := fmt.Sprintf("%s · %s", displayName, tabSuffix)
		if ws.AttentionState != "" && ws.AttentionState != stateIdle && ws.AttentionState != stateUnknown {
			btnText += " [" + SanitizeLine(ws.AttentionState, 16) + "]"
		}

		wsBtn := widget.NewButton(btnText, func() {
			_ = v.FocusWorkspace(wsID)
		})
		wsBtn.Alignment = widget.ButtonAlignLeading
		if wsID == focusedWS {
			wsBtn.Importance = widget.HighImportance
		}

		var menuBtn *widget.Button
		menuBtn = widget.NewButton("⋮", func() {
			v.showWorkspaceMenu(wsID, currentLabel, displayName, menuBtn)
		})
		menuBtn.Importance = widget.LowImportance

		items = append(items, container.NewBorder(nil, nil, nil, menuBtn, wsBtn))
	}

	addWsBtn := widget.NewButton(v.tr("ws.new_workspace"), func() {
		v.showNewWorkspaceDialog()
	})
	addWsBtn.Importance = widget.MediumImportance
	items = append(items, widget.NewSeparator(), addWsBtn)

	v.mu.Lock()
	v.workspaceSummaries = summaries
	v.mu.Unlock()

	v.treeBox.Objects = items
	v.treeBox.Refresh()
}

func (v *WorkspaceView) showWorkspaceMenu(wsID, currentLabel, displayName string, anchor fyne.CanvasObject) {
	v.mu.RLock()
	win := v.window
	v.mu.RUnlock()
	if win == nil {
		return
	}
	menu := fyne.NewMenu("",
		fyne.NewMenuItem(v.tr("ws.new_tab"), func() {
			_ = v.CreateTabInWorkspace(wsID, "")
		}),
		fyne.NewMenuItem(v.tr("ws.rename"), func() {
			v.showRenameWorkspaceDialog(wsID, currentLabel)
		}),
		fyne.NewMenuItem(v.tr("ws.close"), func() {
			v.confirmSafeClose(
				v.tr("ws.close_confirm_title"),
				fmt.Sprintf(v.tr("ws.close_confirm_body"), displayName),
				func() { _ = v.CloseWorkspace(wsID) },
			)
		}),
	)
	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(anchor)
	pos.Y += anchor.Size().Height
	widget.ShowPopUpMenuAtPosition(menu, win.Canvas(), pos)
}

func (v *WorkspaceView) showRenameWorkspaceDialog(wsID, currentLabel string) {
	v.mu.RLock()
	win := v.window
	v.mu.RUnlock()
	if win == nil {
		return
	}
	entry := widget.NewEntry()
	entry.SetText(currentLabel)
	d := dialog.NewForm(
		v.tr("ws.rename_title"),
		v.tr("settings.apply"),
		v.tr("about.close"),
		[]*widget.FormItem{widget.NewFormItem(v.tr("ws.label"), entry)},
		func(ok bool) {
			if ok {
				_ = v.RenameWorkspace(wsID, strings.TrimSpace(entry.Text))
			}
		},
		win,
	)
	d.Resize(fyne.NewSize(360, 150))
	d.Show()
}

func (v *WorkspaceView) showNewWorkspaceDialog() {
	v.mu.RLock()
	win := v.window
	v.mu.RUnlock()
	if win == nil {
		_ = v.CreateWorkspace("")
		return
	}
	cwdEntry := widget.NewEntry()
	cwdEntry.SetText(v.homeDir)
	cwdEntry.SetPlaceHolder(v.homeDir)
	labelEntry := widget.NewEntry()
	labelEntry.SetPlaceHolder("e.g. backend, docs")
	d := dialog.NewForm(
		v.tr("ws.new_workspace_title"),
		v.tr("ws.new_workspace"),
		v.tr("about.close"),
		[]*widget.FormItem{
			widget.NewFormItem(v.tr("ws.folder_path"), cwdEntry),
			widget.NewFormItem(v.tr("ws.label"), labelEntry),
		},
		func(ok bool) {
			if ok {
				_ = v.CreateWorkspaceWithLabel(cwdEntry.Text, labelEntry.Text)
			}
		},
		win,
	)
	d.Resize(fyne.NewSize(420, 190))
	d.Show()
}

// WorkspaceTabs returns all open tabs belonging to workspaceID in snapshot order.
func (v *WorkspaceView) WorkspaceTabs(workspaceID string) []TabInfo {
	v.mu.RLock()
	defer v.mu.RUnlock()
	var out []TabInfo
	for _, t := range v.snap.Tabs {
		if t.ClosedAt == nil && (workspaceID == "" || t.WorkspaceID == workspaceID) {
			out = append(out, t)
		}
	}
	return out
}

// CreateTab creates a new terminal tab in the currently focused workspace (REQ-DSK-018).
func (v *WorkspaceView) CreateTab(label string) error {
	return v.CreateTabInWorkspace(v.FocusedWorkspaceID(), label)
}

// CreateTabInWorkspace creates a new terminal tab in workspaceID and focuses it (REQ-DSK-018).
func (v *WorkspaceView) CreateTabInWorkspace(workspaceID, label string) error {
	if v.bridge == nil || workspaceID == "" {
		return nil
	}
	tabID, err := v.bridge.CreateTab(workspaceID, label)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	if tabID != "" {
		v.mu.Lock()
		v.focusedWorkspaceID = workspaceID
		v.focusedTabID = tabID
		v.mu.Unlock()
	}
	return v.Refresh()
}

// RenameTab renames tabID via the daemon and refreshes the tab bar (REQ-DSK-018).
func (v *WorkspaceView) RenameTab(tabID, label string) error {
	if v.bridge == nil || tabID == "" {
		return nil
	}
	if err := v.bridge.RenameTab(tabID, label); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	return v.Refresh()
}

// RenameWorkspace renames workspaceID via the daemon and refreshes the workspace rail (REQ-DSK-018).
func (v *WorkspaceView) RenameWorkspace(workspaceID, label string) error {
	if v.bridge == nil || workspaceID == "" {
		return nil
	}
	if err := v.bridge.RenameWorkspace(workspaceID, label); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	return v.Refresh()
}

// CloseWorkspace closes workspaceID via the daemon and refreshes the workspace rail (REQ-DSK-018).
func (v *WorkspaceView) CloseWorkspace(workspaceID string) error {
	if v.bridge == nil || workspaceID == "" {
		return nil
	}
	if err := v.bridge.CloseWorkspace(workspaceID); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	return v.Refresh()
}

// CycleTab switches to the next (+1) or previous (-1) open tab of the active workspace (REQ-DSK-018).
func (v *WorkspaceView) CycleTab(delta int) {
	tabs := v.WorkspaceTabs(v.FocusedWorkspaceID())
	if len(tabs) <= 1 {
		return
	}
	cur := v.FocusedTabID()
	idx := 0
	for i, t := range tabs {
		if t.ID == cur {
			idx = i
			break
		}
	}
	next := (idx + delta) % len(tabs)
	if next < 0 {
		next += len(tabs)
	}
	v.FocusTab(tabs[next].ID)
}

// FocusTabByIndex switches to the 1-based open tab index (Alt+1..Alt+9) of the active workspace.
func (v *WorkspaceView) FocusTabByIndex(oneBased int) {
	if oneBased < 1 {
		return
	}
	tabs := v.WorkspaceTabs(v.FocusedWorkspaceID())
	if oneBased > len(tabs) {
		return
	}
	v.FocusTab(tabs[oneBased-1].ID)
}

// SplitFocusedPane splits the currently focused pane horizontally ("right") or vertically ("down").
func (v *WorkspaceView) SplitFocusedPane(direction string) {
	if paneID := v.FocusedPaneID(); paneID != "" {
		v.splitPane(paneID, direction)
	}
}

func (v *WorkspaceView) rebuildPanes(forceReattach bool) {
	v.mu.RLock()
	snap := v.snap
	focusedTab := v.focusedTabID
	focusedPane := v.focusedPaneID
	agentActive := v.agentViewActive
	agentTID := v.agentViewThreadID
	agentTitle := v.agentViewTitle
	agentSID := v.agentViewSessionID
	agentTaken := v.agentViewTakenOver
	agentTerm := v.agentViewTerm
	takeOverCB := v.onAgentTakeOver
	handBackCB := v.onAgentHandBack
	v.mu.RUnlock()

	if agentActive && agentSID != "" && agentTerm != nil {
		if forceReattach && v.bridge != nil {
			_ = v.bridge.Attach(agentSID, defaultAttachCols, defaultAttachRows)
		}
		label := "Agent Terminal"
		if clean := SanitizeLine(agentTitle, 48); clean != "" {
			label += " · " + clean
		}
		var ctrlBtn *widget.Button
		if agentTaken {
			label += " · Taken Over"
			ctrlBtn = widget.NewButton(v.tr("threads.hand_back"), func() {
				if handBackCB != nil {
					_ = handBackCB(agentTID)
				}
			})
		} else {
			label += " · Read-Only"
			ctrlBtn = widget.NewButton(v.tr("threads.take_over"), func() {
				if takeOverCB != nil {
					_ = takeOverCB(agentTID)
				}
			})
		}
		backBtn := widget.NewButton("×", func() {
			v.HideAgentTerminal()
		})
		backBtn.Importance = widget.LowImportance
		focusBar := canvas.NewRectangle(colorAccent)
		focusBar.SetMinSize(fyne.NewSize(0, 3))
		hdr := container.NewVBox(
			focusBar,
			container.NewBorder(nil, nil, nil, container.NewHBox(ctrlBtn, backBtn), widget.NewLabelWithStyle(label, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})),
		)
		agentRoot := container.NewBorder(hdr, nil, nil, nil, agentTerm)
		v.mu.Lock()
		v.panesRoot = agentRoot
		v.mu.Unlock()
		v.panesHost.Objects = []fyne.CanvasObject{agentRoot}
		v.panesHost.Refresh()
		return
	}

	var activeLayout *LayoutInfo
	for i := range snap.Layouts {
		if snap.Layouts[i].TabID == focusedTab {
			activeLayout = &snap.Layouts[i]
			break
		}
	}

	panesByID := make(map[string]PaneInfo, len(snap.Panes))
	for _, p := range snap.Panes {
		panesByID[p.ID] = p
	}

	keepSessions := make(map[string]bool)
	newTracked := make([]trackedSplit, 0, 4)
	newFocusBars := make(map[string]*canvas.Rectangle, len(snap.Panes))
	var rootObj fyne.CanvasObject

	if activeLayout == nil || activeLayout.Root == nil {
		rootObj = container.NewCenter(widget.NewLabel("No tab. Create a workspace."))
	} else {
		if _, ok := panesByID[focusedPane]; !ok {
			focusedPane = activeLayout.FocusedPaneID
			v.mu.Lock()
			v.focusedPaneID = focusedPane
			v.mu.Unlock()
		}
		rootObj = v.buildLayoutNode(activeLayout.Root, panesByID, keepSessions, forceReattach, focusedPane, &newTracked, newFocusBars)
	}

	// Detach sessions that are no longer visible in the active tab.
	var toDetach []string
	v.mu.Lock()
	for sid := range v.attached {
		if !keepSessions[sid] {
			toDetach = append(toDetach, sid)
			delete(v.attached, sid)
			delete(v.terminals, sid)
		}
	}
	v.panesRoot = rootObj
	v.trackedSplits = newTracked
	v.paneFocusBars = newFocusBars
	v.mu.Unlock()

	slices.Sort(toDetach)
	for _, sid := range toDetach {
		if v.bridge != nil {
			_ = v.bridge.Detach(sid)
		}
	}

	v.panesHost.Objects = []fyne.CanvasObject{rootObj}
	v.panesHost.Refresh()
}

func firstLeafPaneID(node *LayoutNode) string {
	if node == nil {
		return ""
	}
	if node.Type == nodeTypeSplit {
		if id := firstLeafPaneID(node.First); id != "" {
			return id
		}
		return firstLeafPaneID(node.Second)
	}
	return node.PaneID
}

func (v *WorkspaceView) buildLayoutNode(
	node *LayoutNode,
	panes map[string]PaneInfo,
	keep map[string]bool,
	forceReattach bool,
	focusedPane string,
	tracked *[]trackedSplit,
	focusBars map[string]*canvas.Rectangle,
) fyne.CanvasObject {
	if node == nil {
		return container.NewCenter(widget.NewLabel(""))
	}
	if node.Type == nodeTypeSplit {
		first := v.buildLayoutNode(node.First, panes, keep, forceReattach, focusedPane, tracked, focusBars)
		second := v.buildLayoutNode(node.Second, panes, keep, forceReattach, focusedPane, tracked, focusBars)
		var split *container.Split
		if node.Direction == dirDown {
			split = container.NewVSplit(first, second)
		} else {
			split = container.NewHSplit(first, second)
		}
		ratio := clampRatio(node.Ratio)
		split.SetOffset(ratio)
		if pid := firstLeafPaneID(node.First); pid != "" && tracked != nil {
			*tracked = append(*tracked, trackedSplit{split: split, paneID: pid, lastOffset: ratio})
		}
		return split
	}

	p, ok := panes[node.PaneID]
	paneID := node.PaneID
	isFocused := paneID == focusedPane
	title := paneID
	if ok {
		if lbl := SanitizeLine(p.Label, 40); lbl != "" {
			title = lbl
		}
		if cwd := SanitizeLine(p.CWD, 60); cwd != "" {
			title += "  " + cwd
		}
		if p.DetectedAgent != nil && p.DetectedAgent.Name != "" {
			title += " [" + SanitizeLine(p.DetectedAgent.Name, 24) + "]"
		}
		if p.AttentionState != "" && p.AttentionState != stateUnknown && p.AttentionState != stateIdle {
			title += " · " + SanitizeLine(p.AttentionState, 24)
		}
		if badge := FormatPaneProgressBadge(p.ProgressState, p.ProgressPercent); badge != "" {
			title += " · " + badge
		}
	}

	headLabel := widget.NewLabel(title)
	controls := make([]fyne.CanvasObject, 0, 8)
	if ok && len(p.ListeningPorts) > 0 {
		shown := min(len(p.ListeningPorts), 4)
		for i := 0; i < shown; i++ {
			portNum := p.ListeningPorts[i]
			pBtn := widget.NewButton(fmt.Sprintf(":%d", portNum), func() {
				_, _ = v.HandlePortBadgeClick(paneID, portNum)
			})
			controls = append(controls, pBtn)
		}
		if extra := len(p.ListeningPorts) - shown; extra > 0 {
			controls = append(controls, widget.NewLabel(fmt.Sprintf("+%d", extra)))
		}
	}
	splitRight := widget.NewButton("⇥ "+v.tr("term.split_h"), func() { v.splitPane(paneID, dirRight) })
	splitDown := widget.NewButton("⇣ "+v.tr("term.split_v"), func() { v.splitPane(paneID, dirDown) })
	closeBtn := widget.NewButton("×", func() { v.ClosePane(paneID) })
	controls = append(controls, splitRight, splitDown, closeBtn)
	headerRow := container.NewBorder(nil, nil, nil, container.NewHBox(controls...), headLabel)

	focusColor := color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0x60}
	if isFocused {
		focusColor = colorAccent
	}
	focusBar := canvas.NewRectangle(focusColor)
	focusBar.SetMinSize(fyne.NewSize(0, 3))
	if focusBars != nil {
		focusBars[paneID] = focusBar
	}
	headerParts := []fyne.CanvasObject{focusBar, headerRow}
	if ok {
		if bar := buildPaneProgressStrip(p.ProgressState, p.ProgressPercent); bar != nil {
			headerParts = append(headerParts, bar)
		}
	}
	header := fyne.CanvasObject(container.NewVBox(headerParts...))

	var body fyne.CanvasObject
	if ok && p.SessionID != "" {
		keep[p.SessionID] = true
		term := v.ensureTerminal(paneID, p.SessionID, forceReattach)
		body = term
	} else {
		body = container.NewCenter(widget.NewLabel("no session"))
	}

	return container.NewBorder(header, nil, nil, nil, body)
}

func (v *WorkspaceView) ensureTerminal(paneID, sessionID string, forceReattach bool) *Terminal {
	v.mu.Lock()
	term := v.terminals[sessionID]
	alreadyAttached := v.attached[sessionID]
	if term == nil {
		term = NewTerminal(TerminalConfig{
			SessionID: sessionID,
			OnInput: func(sid, data string) {
				if v.bridge != nil {
					if err := v.bridge.Input(sid, data); err != nil && v.status != nil {
						v.status.ShowError(err)
					}
				}
			},
			OnResize: func(sid string, cols, rows int) {
				if v.bridge != nil {
					_ = v.bridge.Resize(sid, cols, rows)
				}
			},
			OnScroll: func(sid string, delta int) {
				if sc, ok := v.bridge.(sessionScroller); ok {
					_ = sc.Scroll(sid, delta)
				}
			},
			OnFocus: func() {
				v.FocusPane(paneID)
			},
		})
		v.terminals[sessionID] = term
	}
	needAttach := !alreadyAttached || forceReattach
	v.attached[sessionID] = true
	v.mu.Unlock()

	if needAttach && v.bridge != nil {
		if err := v.bridge.Attach(sessionID, defaultAttachCols, defaultAttachRows); err != nil && v.status != nil {
			v.status.ShowError(err)
		}
	}
	return term
}

func (v *WorkspaceView) splitPane(paneID, direction string) {
	if v.bridge == nil {
		return
	}
	if err := callJSON(v.bridge, "pane.split", map[string]string{paramPaneID: paneID, "direction": direction}, nil); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return
	}
	_ = v.Refresh()
}

// FormatPaneProgressBadge formats a compact OSC 9;4 progress indicator for a pane header (REQ-DSK-013).
func FormatPaneProgressBadge(state string, pct *int) string {
	switch state {
	case "normal":
		if pct != nil {
			return fmt.Sprintf("%d%%", *pct)
		}
		return "0%"
	case "error":
		if pct != nil {
			return fmt.Sprintf("!%d%%", *pct)
		}
		return "!err"
	case progressIndeterminate:
		return "⏳"
	case progressPaused:
		if pct != nil {
			return fmt.Sprintf("⏸%d%%", *pct)
		}
		return "⏸"
	default:
		return ""
	}
}

func buildPaneProgressStrip(state string, pct *int) fyne.CanvasObject {
	if state == "" || state == "none" {
		return nil
	}
	fillColor := colorAccent
	switch state {
	case "error":
		fillColor = color.NRGBA{R: 0xF8, G: 0x71, B: 0x71, A: 0xFF}
	case progressPaused:
		fillColor = color.NRGBA{R: 0xFB, G: 0xBF, B: 0x24, A: 0xFF}
	}
	bar := canvas.NewRectangle(fillColor)
	bar.SetMinSize(fyne.NewSize(0, 3))
	if state == progressIndeterminate || pct == nil {
		return bar
	}
	clamped := *pct
	if clamped < 0 {
		clamped = 0
	}
	if clamped > 100 {
		clamped = 100
	}
	if clamped == 100 {
		return bar
	}
	track := canvas.NewRectangle(color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0x80})
	track.SetMinSize(fyne.NewSize(0, 3))
	split := container.NewHSplit(bar, track)
	ratio := float64(clamped) / 100.0
	if ratio < 0.02 {
		ratio = 0.02
	}
	split.SetOffset(ratio)
	return split
}

// IsPaneBusy reports whether paneID has a running OSC 133 command block, active OSC 9;4
// progress, working attention state, or an actively running associated thread (REQ-DSK-014).
func (v *WorkspaceView) IsPaneBusy(paneID string) bool {
	v.mu.RLock()
	var pane *PaneInfo
	for i := range v.snap.Panes {
		if v.snap.Panes[i].ID == paneID {
			cp := v.snap.Panes[i]
			pane = &cp
			break
		}
	}
	threadChecker := v.isThreadRunning
	v.mu.RUnlock()

	if pane == nil {
		return false
	}
	if pane.AttentionState == stateWorking || pane.ProgressState == "normal" || pane.ProgressState == progressIndeterminate {
		return true
	}
	if pane.ThreadID != "" && threadChecker != nil && threadChecker(pane.ThreadID) {
		return true
	}
	if pane.SessionID != "" && v.bridge != nil {
		var resp blockListResponse
		if err := callJSON(v.bridge, "block.list", map[string]any{
			paramSessionID: pane.SessionID,
			paramLimit:     1,
		}, &resp); err == nil && len(resp.Items) > 0 {
			st := resp.Items[0].State
			if st == stateRunning || st == "interactive" {
				return true
			}
		}
	}
	return false
}

// IsTabBusy reports whether any live pane inside tabID is currently busy (REQ-DSK-014).
func (v *WorkspaceView) IsTabBusy(tabID string) bool {
	v.mu.RLock()
	var paneIDs []string
	for _, p := range v.snap.Panes {
		if p.TabID == tabID {
			paneIDs = append(paneIDs, p.ID)
		}
	}
	v.mu.RUnlock()
	for _, pid := range paneIDs {
		if v.IsPaneBusy(pid) {
			return true
		}
	}
	return false
}

// ClosePane closes paneID, prompting for explicit confirmation first when a command or
// associated thread is actively running (REQ-DSK-014).
func (v *WorkspaceView) ClosePane(paneID string) {
	if !v.IsPaneBusy(paneID) {
		v.closePaneNow(paneID)
		return
	}
	v.confirmSafeClose(
		"Close active pane?",
		"This pane has a running command or active agent thread. Close it anyway?",
		func() { v.closePaneNow(paneID) },
	)
}

// CloseTab closes tabID, prompting for explicit confirmation first when any pane in the tab
// has a running command or active agent thread (REQ-DSK-014).
func (v *WorkspaceView) CloseTab(tabID string) {
	if !v.IsTabBusy(tabID) {
		v.closeTabNow(tabID)
		return
	}
	v.confirmSafeClose(
		"Close active tab?",
		"One or more panes in this tab have a running command or active agent thread. Close it anyway?",
		func() { v.closeTabNow(tabID) },
	)
}

func (v *WorkspaceView) confirmSafeClose(title, body string, onConfirm func()) {
	v.mu.RLock()
	cb := v.confirmClose
	win := v.window
	v.mu.RUnlock()
	if cb != nil {
		cb(title, body, onConfirm)
		return
	}
	if win != nil {
		dialog.ShowConfirm(title, body, func(ok bool) {
			if ok && onConfirm != nil {
				onConfirm()
			}
		}, win)
		return
	}
	// Headless fallback with no window or confirm handler: refuse unsafe close silently.
}

func (v *WorkspaceView) closePaneNow(paneID string) {
	if v.bridge == nil {
		return
	}
	if err := callJSON(v.bridge, "pane.close", map[string]string{paramPaneID: paneID}, nil); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return
	}
	_ = v.Refresh()
}

func (v *WorkspaceView) closeTabNow(tabID string) {
	if v.bridge == nil {
		return
	}
	if err := callJSON(v.bridge, "tab.close", map[string]string{"tab_id": tabID}, nil); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return
	}
	_ = v.Refresh()
}

func (v *WorkspaceView) focusedCWD() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	for _, p := range v.snap.Panes {
		if p.ID == v.focusedPaneID && p.CWD != "" {
			return p.CWD
		}
	}
	if v.homeDir != "" {
		return v.homeDir
	}
	return "/"
}

func formatWorkspaceSummary(ws WorkspaceInfo) string {
	name := SanitizeLine(ws.Label, 40)
	if name == "" {
		name = ws.ID
	}
	if ws.AttentionState != "" && ws.AttentionState != stateIdle && ws.AttentionState != stateUnknown {
		return name + " [" + SanitizeLine(ws.AttentionState, 24) + "]"
	}
	return name
}

// CreateWorkspace creates a new workspace at cwd (expanding leading "~/" against homeDir,
// falling back to homeDir or focused pane CWD when empty) and refreshes the tree (DD-024).
func (v *WorkspaceView) CreateWorkspace(cwd string) error {
	return v.CreateWorkspaceWithLabel(cwd, "")
}

// CreateWorkspaceWithLabel creates a new workspace at cwd with an optional human label (REQ-DSK-018).
func (v *WorkspaceView) CreateWorkspaceWithLabel(cwd, label string) error {
	if v.bridge == nil {
		return nil
	}
	dir := expandHomePath(cwd, v.homeDir)
	if dir == "" {
		dir = v.homeDir
		if dir == "" {
			dir = v.focusedCWD()
		}
	}
	params := map[string]string{paramCWD: dir}
	if l := strings.TrimSpace(label); l != "" {
		params["label"] = l
	}
	if err := callJSON(v.bridge, "workspace.create", params, nil); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.mu.Lock()
	v.agentViewActive = false
	v.focusedTabID = ""
	v.focusedPaneID = ""
	v.mu.Unlock()
	return v.Refresh()
}

// expandHomePath expands a leading "~", "~/", or "~\\" against homeDir (cross-platform).
func expandHomePath(raw, homeDir string) string {
	p := strings.TrimSpace(raw)
	if p == "" || homeDir == "" {
		return p
	}
	if p == "~" {
		return homeDir
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(homeDir, p[2:])
	}
	return p
}

func hasTab(tabs []TabInfo, id string) bool {
	if id == "" {
		return false
	}
	for _, t := range tabs {
		if t.ID == id {
			return true
		}
	}
	return false
}

func hasWorkspace(workspaces []WorkspaceInfo, id string) bool {
	for _, ws := range workspaces {
		if ws.ID == id && ws.ClosedAt == nil {
			return true
		}
	}
	return false
}

func clampRatio(r float64) float64 {
	if r <= 0 || math.IsNaN(r) || math.IsInf(r, 0) {
		return defaultSplitRatio
	}
	if r < minSplitRatio {
		return minSplitRatio
	}
	if r > maxSplitRatio {
		return maxSplitRatio
	}
	return r
}

func extractLostSessions(data any) []string {
	m, ok := data.(map[string]any)
	if !ok {
		return nil
	}
	switch raw := m["lost"].(type) {
	case []string:
		return raw
	case []any:
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}
