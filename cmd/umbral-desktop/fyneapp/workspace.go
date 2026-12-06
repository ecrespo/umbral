package fyneapp

import (
	"encoding/json"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

const (
	defaultSplitRatio = 0.5
	minSplitRatio     = 0.1
	maxSplitRatio     = 0.9
	defaultAttachCols = 80
	defaultAttachRows = 24
	paramPaneID       = "pane_id"
	paramCWD          = "cwd"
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
	ID             string         `json:"id"`
	TabID          string         `json:"tab_id"`
	SessionID      string         `json:"session_id"`
	Label          string         `json:"label"`
	CWD            string         `json:"cwd"`
	AttentionState string         `json:"attention_state"`
	DetectedAgent  *DetectedAgent `json:"detected_agent"`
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
	onDaemonNotify     func(method string, params []byte)

	treeBox    *fyne.Container
	treeScroll *container.Scroll
	panesHost  *fyne.Container
}

// NewWorkspaceView builds the workspace tree and split-pane container over bridge.
func NewWorkspaceView(bridge BridgeClient, status *StatusBar, homeDir string) *WorkspaceView {
	treeBox := container.NewVBox()
	panesHost := container.NewStack(container.NewCenter(widget.NewLabel("No tab. Create a workspace.")))
	return &WorkspaceView{
		bridge:     bridge,
		status:     status,
		homeDir:    homeDir,
		terminals:  make(map[string]*Terminal),
		attached:   make(map[string]bool),
		treeBox:    treeBox,
		treeScroll: container.NewVScroll(treeBox),
		panesHost:  panesHost,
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

// SetOnDaemonNotification registers a listener for daemon notifications (threads, approvals, MCP).
func (v *WorkspaceView) SetOnDaemonNotification(fn func(method string, params []byte)) {
	v.mu.Lock()
	v.onDaemonNotify = fn
	v.mu.Unlock()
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
	curWS := v.focusedWorkspaceID
	wsCB := v.onWorkspaceFocus
	v.mu.Unlock()

	v.rebuildTree()
	v.rebuildPanes(false)
	if wsCB != nil && curWS != "" && curWS != prevWS {
		wsCB(curWS)
	}
}

// FocusTab switches the visible tab, notifies the daemon, and detaches sessions left behind.
func (v *WorkspaceView) FocusTab(tabID string) {
	v.mu.Lock()
	prevWS := v.focusedWorkspaceID
	v.focusedTabID = tabID
	for _, t := range v.snap.Tabs {
		if t.ID == tabID {
			v.focusedWorkspaceID = t.WorkspaceID
			break
		}
	}
	curWS := v.focusedWorkspaceID
	wsCB := v.onWorkspaceFocus
	v.mu.Unlock()

	v.rebuildTree()
	v.rebuildPanes(false)
	if v.bridge != nil {
		if err := callJSON(v.bridge, "tab.focus", map[string]string{"tab_id": tabID}, nil); err != nil && v.status != nil {
			v.status.ShowError(err)
		}
	}
	if wsCB != nil && curWS != "" && curWS != prevWS {
		wsCB(curWS)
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
	cb := v.onPaneFocus
	v.mu.Unlock()

	if v.bridge != nil {
		_ = callJSON(v.bridge, "pane.focus", map[string]string{paramPaneID: paneID}, nil)
	}
	if cb != nil {
		cb(paneID, sessionID)
	}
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
	switch f := data.(type) {
	case desktop.Frame:
		if term := v.Terminal(f.SessionID); term != nil {
			term.SetFrame(f.Frame)
		}
	case *desktop.Frame:
		if f != nil {
			if term := v.Terminal(f.SessionID); term != nil {
				term.SetFrame(f.Frame)
			}
		}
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
	focusedTab := v.focusedTabID
	v.mu.RUnlock()

	items := make([]fyne.CanvasObject, 0, len(snap.Workspaces)*3+2)
	summaries := make([]string, 0, len(snap.Workspaces))

	for _, ws := range snap.Workspaces {
		if ws.ClosedAt != nil {
			continue
		}
		label := formatWorkspaceSummary(ws)
		summaries = append(summaries, label)

		wsID := ws.ID
		wsBtn := widget.NewButton(label, func() {
			if v.bridge != nil {
				if err := callJSON(v.bridge, "workspace.focus", map[string]string{"workspace_id": wsID}, nil); err != nil && v.status != nil {
					v.status.ShowError(err)
					return
				}
				_ = v.Refresh()
			}
		})
		wsBtn.Alignment = widget.ButtonAlignLeading
		items = append(items, wsBtn)

		for _, tab := range snap.Tabs {
			if tab.WorkspaceID != ws.ID || tab.ClosedAt != nil {
				continue
			}
			tabLabel := SanitizeLine(tab.Label, 40)
			if tabLabel == "" {
				tabLabel = tab.ID
			}
			if tab.ID == focusedTab {
				tabLabel = "▸ " + tabLabel
			} else {
				tabLabel = "  " + tabLabel
			}
			tabID := tab.ID
			tabBtn := widget.NewButton(tabLabel, func() {
				v.FocusTab(tabID)
			})
			tabBtn.Alignment = widget.ButtonAlignLeading
			items = append(items, tabBtn)
		}

		addTabBtn := widget.NewButton("+ tab", func() {
			if v.bridge != nil {
				if err := callJSON(v.bridge, "tab.create", map[string]string{"workspace_id": wsID}, nil); err != nil && v.status != nil {
					v.status.ShowError(err)
					return
				}
				_ = v.Refresh()
			}
		})
		items = append(items, addTabBtn, widget.NewSeparator())
	}

	wsCwdEntry := widget.NewEntry()
	wsCwdEntry.SetPlaceHolder("cwd (default: " + v.homeDir + ")")
	addWsBtn := widget.NewButton("+ workspace", func() {
		_ = v.CreateWorkspace(wsCwdEntry.Text)
	})
	items = append(items, wsCwdEntry, addWsBtn)

	v.mu.Lock()
	v.workspaceSummaries = summaries
	v.mu.Unlock()

	v.treeBox.Objects = items
	v.treeBox.Refresh()
}

func (v *WorkspaceView) rebuildPanes(forceReattach bool) {
	v.mu.RLock()
	snap := v.snap
	focusedTab := v.focusedTabID
	focusedPane := v.focusedPaneID
	v.mu.RUnlock()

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
		rootObj = v.buildLayoutNode(activeLayout.Root, panesByID, keepSessions, forceReattach)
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

func (v *WorkspaceView) buildLayoutNode(
	node *LayoutNode,
	panes map[string]PaneInfo,
	keep map[string]bool,
	forceReattach bool,
) fyne.CanvasObject {
	if node == nil {
		return container.NewCenter(widget.NewLabel(""))
	}
	if node.Type == "split" {
		first := v.buildLayoutNode(node.First, panes, keep, forceReattach)
		second := v.buildLayoutNode(node.Second, panes, keep, forceReattach)
		var split *container.Split
		if node.Direction == "down" {
			split = container.NewVSplit(first, second)
		} else {
			split = container.NewHSplit(first, second)
		}
		split.SetOffset(clampRatio(node.Ratio))
		return split
	}

	p, ok := panes[node.PaneID]
	paneID := node.PaneID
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
		if p.AttentionState != "" && p.AttentionState != "unknown" && p.AttentionState != stateIdle {
			title += " · " + SanitizeLine(p.AttentionState, 24)
		}
	}

	headLabel := widget.NewLabel(title)
	splitRight := widget.NewButton("⇥", func() { v.splitPane(paneID, "right") })
	splitDown := widget.NewButton("⇣", func() { v.splitPane(paneID, "down") })
	closeBtn := widget.NewButton("×", func() { v.closePane(paneID) })
	header := container.NewBorder(nil, nil, nil, container.NewHBox(splitRight, splitDown, closeBtn), headLabel)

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

func (v *WorkspaceView) closePane(paneID string) {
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
	if ws.AttentionState != "" && ws.AttentionState != stateIdle && ws.AttentionState != "unknown" {
		return name + " [" + SanitizeLine(ws.AttentionState, 24) + "]"
	}
	return name
}

// CreateWorkspace creates a new workspace at cwd (expanding leading "~/" against homeDir,
// falling back to homeDir or focused pane CWD when empty) and refreshes the tree (DD-024).
func (v *WorkspaceView) CreateWorkspace(cwd string) error {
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
	if err := callJSON(v.bridge, "workspace.create", map[string]string{paramCWD: dir}, nil); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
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
