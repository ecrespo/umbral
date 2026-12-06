package fyneapp

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

// AppID is the desktop application's reverse-DNS identifier matching the `.desktop` file,
// Wayland `app_id`, and X11 `WM_CLASS` (REQ-PKG-004).
const AppID = "io.github.ecrespo.Umbral"

const (
	defaultWindowWidth  float32 = 1280
	defaultWindowHeight float32 = 800
)

// DefaultWindowSize returns the initial size of the main Umbral window.
func DefaultWindowSize() fyne.Size {
	return fyne.NewSize(defaultWindowWidth, defaultWindowHeight)
}

// ConfigureApp installs Umbral's theme (applying persisted `[desktop]` prefs when available)
// and verified branding kit icon on a Fyne app.
func ConfigureApp(a fyne.App) *UmbralTheme {
	th := NewUmbralTheme()
	if prefs, err := desktop.LoadPrefs(); err == nil {
		_ = th.ApplyPrefs(prefs)
	}
	a.Settings().SetTheme(th)
	a.SetIcon(AppIcon())
	return th
}

// Shell holds the top-level chrome and primary views of the Umbral desktop window.
type Shell struct {
	status    *StatusBar
	workspace *WorkspaceView
	threads   *ThreadsView
	approvals *ApprovalsView
	worktrees *WorktreesView
	files     *FilesView
	mcp       *MCPView
	skills    *SkillsView
	providers *ProvidersView
	traces    *TracesView
	usage     *UsageView
	blocks    *BlocksView
	root      fyne.CanvasObject
}

// StatusBar returns the window's top status bar.
func (s *Shell) StatusBar() *StatusBar { return s.status }

// WorkspaceView returns the mounted workspace/split controller, or nil in standalone shell mode.
func (s *Shell) WorkspaceView() *WorkspaceView { return s.workspace }

// ThreadsView returns the mounted Threads side panel, or nil in standalone shell mode.
func (s *Shell) ThreadsView() *ThreadsView { return s.threads }

// ApprovalsView returns the mounted Approvals side panel, or nil in standalone shell mode.
func (s *Shell) ApprovalsView() *ApprovalsView { return s.approvals }

// WorktreesView returns the mounted Worktrees review side panel, or nil in standalone shell mode.
func (s *Shell) WorktreesView() *WorktreesView { return s.worktrees }

// FilesView returns the mounted Files tree/editor side panel, or nil in standalone shell mode.
func (s *Shell) FilesView() *FilesView { return s.files }

// MCPView returns the mounted MCP servers side panel, or nil in standalone shell mode.
func (s *Shell) MCPView() *MCPView { return s.mcp }

// SkillsView returns the mounted Skills side panel, or nil in standalone shell mode.
func (s *Shell) SkillsView() *SkillsView { return s.skills }

// ProvidersView returns the mounted Providers & Auth side panel, or nil in standalone shell mode.
func (s *Shell) ProvidersView() *ProvidersView { return s.providers }

// TracesView returns the mounted Traces & Evals side panel, or nil in standalone shell mode.
func (s *Shell) TracesView() *TracesView { return s.traces }

// UsageView returns the mounted Token Usage side panel, or nil in standalone shell mode.
func (s *Shell) UsageView() *UsageView { return s.usage }

// BlocksView returns the mounted blocks side panel, or nil in standalone shell mode.
func (s *Shell) BlocksView() *BlocksView { return s.blocks }

// VersionText returns the version text displayed in the top bar.
func (s *Shell) VersionText() string { return s.status.VersionText() }

// StatusText returns the status message displayed in the top bar.
func (s *Shell) StatusText() string { return s.status.StatusText() }

// SetStatus updates the top bar status message. Must be called on Fyne's UI thread.
func (s *Shell) SetStatus(msg string) {
	s.status.SetStatus(msg)
}

// NewShellWindow constructs the main Umbral window and chrome without starting the event loop.
func NewShellWindow(a fyne.App, version string) (fyne.Window, *Shell) {
	w := a.NewWindow("Umbral")
	w.SetIcon(AppIcon())
	w.Resize(DefaultWindowSize())

	status := NewStatusBar(version)
	body := container.NewCenter(widget.NewLabel("Umbral Fyne shell"))
	root := container.NewBorder(status.Object(), nil, nil, nil, body)
	w.SetContent(root)

	return w, &Shell{
		status: status,
		root:   root,
	}
}

// MountWorkspace wires the 3-column workspace shell (sidebar | split panes | side panel) to bridge.
func (s *Shell) MountWorkspace(w fyne.Window, bridge BridgeClient, homeDir string) {
	ws := NewWorkspaceView(bridge, s.status, homeDir)
	tv := NewThreadsView(bridge, s.status)
	av := NewApprovalsView(bridge, s.status)
	wv := NewWorktreesView(bridge, s.status)
	wv.SetWindow(w)
	fv := NewFilesView(bridge, s.status)
	mv := NewMCPView(bridge, s.status)
	sv := NewSkillsView(bridge, s.status)
	pv := NewProvidersView(bridge, s.status)
	trv := NewTracesView(bridge, s.status)
	uv := NewUsageView(bridge, s.status)
	bv := NewBlocksView(bridge, s.status)

	tv.SetHomeDir(homeDir)
	tv.SetCWDProvider(func() string { return ws.focusedCWD() })
	tv.SetOnApprovalChange(func() {
		_ = av.Refresh()
	})
	ws.SetOnWorkspaceFocus(func(wsID string) {
		_ = tv.Refresh(wsID)
	})
	ws.SetOnPaneFocus(func(_, sessionID string) {
		_ = bv.Refresh(sessionID)
	})
	ws.SetOnDaemonNotification(func(method string, params []byte) {
		switch method {
		case "thread.delta":
			tv.HandleDelta(params)
		case "thread.tool_call":
			tv.HandleToolCall(params)
		case "thread.plan_updated":
			tv.HandlePlanUpdated(params)
		case "thread.turn_finished":
			tv.HandleTurnFinished(params)
			if tv.ActiveThreadID() == "" {
				_ = tv.Refresh(ws.FocusedWorkspaceID())
			}
		case "thread.attention_changed":
			if tv.ActiveThreadID() == "" {
				_ = tv.Refresh(ws.FocusedWorkspaceID())
			}
		case "approval.requested":
			_ = av.Refresh()
			tv.HandleApprovalRequested(params)
		case "mcp.server_state":
			mv.HandleServerState(params)
		case "skill.changed":
			_ = sv.Refresh()
		}
	})

	approvalsTab := container.NewTabItem("Approvals", av.Object())
	worktreesTab := container.NewTabItem("Worktrees", wv.Object())
	filesTab := container.NewTabItem("Files", fv.Object())
	mcpTab := container.NewTabItem("MCP", mv.Object())
	skillsTab := container.NewTabItem("Skills", sv.Object())
	providersTab := container.NewTabItem("Providers", pv.Object())
	tracesTab := container.NewTabItem("Traces & Evals", trv.Object())
	usageTab := container.NewTabItem("Usage", uv.Object())
	sideTabs := container.NewAppTabs(
		container.NewTabItem("Threads", tv.Object()),
		approvalsTab,
		worktreesTab,
		filesTab,
		mcpTab,
		skillsTab,
		providersTab,
		usageTab,
		tracesTab,
		container.NewTabItem("Blocks", bv.Object()),
	)
	av.SetOnBadge(func(count int) {
		if count > 0 {
			approvalsTab.Text = fmt.Sprintf("Approvals (%d)", count)
		} else {
			approvalsTab.Text = "Approvals"
		}
		sideTabs.Refresh()
	})
	mv.SetOnBadge(func(count int) {
		if count > 0 {
			mcpTab.Text = fmt.Sprintf("MCP (%d)", count)
		} else {
			mcpTab.Text = "MCP"
		}
		sideTabs.Refresh()
	})
	sideTabs.OnSelected = func(ti *container.TabItem) {
		switch {
		case ti.Text == "Threads":
			if tv.ActiveThreadID() != "" {
				tv.RefreshApprovals()
			} else {
				_ = tv.Refresh(ws.FocusedWorkspaceID())
				_ = tv.RefreshModels(false)
			}
		case ti == approvalsTab:
			_ = av.Refresh()
		case ti == worktreesTab:
			_ = wv.Refresh(ws.FocusedWorkspaceID())
		case ti == filesTab:
			_ = fv.Refresh(ws.FocusedWorkspaceID(), tv.ActiveThreadID())
		case ti == mcpTab:
			_ = mv.Refresh()
		case ti == skillsTab:
			_ = sv.Refresh()
		case ti == providersTab:
			_ = pv.Refresh()
		case ti == usageTab:
			_ = uv.Refresh()
		case ti.Text == "Blocks":
			_ = bv.Refresh(ws.FocusedSessionID())
		}
	}

	centerRight := container.NewHSplit(ws.PanesObject(), sideTabs)
	centerRight.SetOffset(0.72)

	mainSplit := container.NewHSplit(ws.TreeObject(), centerRight)
	mainSplit.SetOffset(0.16)

	root := container.NewBorder(s.status.Object(), nil, nil, nil, mainSplit)
	s.workspace = ws
	s.threads = tv
	s.approvals = av
	s.worktrees = wv
	s.files = fv
	s.mcp = mv
	s.skills = sv
	s.providers = pv
	s.traces = trv
	s.usage = uv
	s.blocks = bv
	s.root = root
	w.SetContent(root)
}
