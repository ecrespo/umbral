package fyneapp

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	fynedesktop "fyne.io/fyne/v2/driver/desktop"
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
	app            fyne.App
	window         fyne.Window
	aboutVersion   string
	aboutDialog    dialog.Dialog
	aboutContent   fyne.CanvasObject
	aboutOpen      bool
	recBridge      BridgeClient
	recHomeDir     string
	activeRecID    string
	activeRecStart int64
	recDialog      dialog.Dialog
	recDialogOpen  bool
	theme          *UmbralTheme
	i18n           *Translator
	prefs          desktop.Prefs
	savePrefs      func(desktop.Prefs) error
	status         *StatusBar
	workspace      *WorkspaceView
	threads        *ThreadsView
	approvals      *ApprovalsView
	worktrees      *WorktreesView
	files          *FilesView
	mcp            *MCPView
	skills         *SkillsView
	agents         *AgentsView
	hooks          *HooksView
	providers      *ProvidersView
	traces         *TracesView
	usage          *UsageView
	blocks         *BlocksView
	settings       *SettingsView
	sideTabs       *container.AppTabs
	threadsTab     *container.TabItem
	worktreesTab   *container.TabItem
	filesTab       *container.TabItem
	mcpTab         *container.TabItem
	skillsTab      *container.TabItem
	agentsTab      *container.TabItem
	hooksTab       *container.TabItem
	providersTab   *container.TabItem
	usageTab       *container.TabItem
	tracesTab      *container.TabItem
	blocksTab      *container.TabItem
	settingsTab    *container.TabItem
	approvalsCount int
	mcpCount       int
	hooksHeldCount int
	mainSplit      *container.Split
	centerRight    *container.Split
	sidebarBody    *fyne.Container
	sidebarOffset  float64
	leftRail       *LeftRailView
	tabBar         *TerminalTabBar
	palette        *CommandPalette
	termSearch     *TerminalSearchBar
	indexView      *IndexView
	onboarding     *OnboardingWizard
	root           fyne.CanvasObject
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

// AgentsView returns the mounted Agents & Subagents management panel (REQ-DSK-017).
func (s *Shell) AgentsView() *AgentsView { return s.agents }

// HooksView returns the mounted Declarative Lifecycle Hooks panel (REQ-DSK-017).
func (s *Shell) HooksView() *HooksView { return s.hooks }

// SelectAgentsTab switches the right-hand panel to the Agents tab and refreshes profiles.
func (s *Shell) SelectAgentsTab() {
	if s.sideTabs != nil && s.agentsTab != nil {
		s.sideTabs.Select(s.agentsTab)
	}
	if s.agents != nil {
		repo := ""
		if s.workspace != nil {
			repo = s.workspace.focusedCWD()
		}
		_ = s.agents.Refresh(repo)
	}
}

// SelectHooksTab switches the right-hand panel to the Hooks tab and refreshes hooks.
func (s *Shell) SelectHooksTab() {
	if s.sideTabs != nil && s.hooksTab != nil {
		s.sideTabs.Select(s.hooksTab)
	}
	if s.hooks != nil {
		repo := ""
		if s.workspace != nil {
			repo = s.workspace.focusedCWD()
		}
		_ = s.hooks.Refresh(repo)
	}
}

// SelectSettingsTab switches the right-hand sidebar to the Settings tab and refreshes config (REQ-CFG-006).
func (s *Shell) SelectSettingsTab() {
	if s.sideTabs != nil && s.settingsTab != nil {
		s.sideTabs.Select(s.settingsTab)
	}
	if s.settings != nil {
		go func() {
			_ = s.settings.LoadFullConfig()
			_ = s.settings.RefreshHistory()
		}()
	}
}

// OpenIndexModal opens the Local Semantic Code Index modal seeded with the focused workspace directory (REQ-IDX-006).
func (s *Shell) OpenIndexModal() {
	if s.indexView == nil {
		return
	}
	if s.workspace != nil {
		if cwd := s.workspace.focusedCWD(); cwd != "" {
			s.indexView.SetRootPath(cwd)
		}
	}
	s.indexView.ShowModal(s.window)
}

// OnboardingWizard returns the Desktop Onboarding Wizard controller (REQ-ONB-001).
func (s *Shell) OnboardingWizard() *OnboardingWizard { return s.onboarding }

// OpenOnboardingModal displays the 5-step Onboarding Wizard modal (REQ-ONB-001).
func (s *Shell) OpenOnboardingModal() {
	if s.onboarding == nil {
		return
	}
	s.onboarding.ShowModal(s.window)
}

// MaybeShowOnboarding queries the daemon for first-run onboarding status and opens the
// Onboarding modal automatically when `needs_onboarding` is true (REQ-ONB-001, REQ-ONB-003).
func (s *Shell) MaybeShowOnboarding() {
	if s.onboarding == nil {
		return
	}
	if _, err := s.onboarding.Load(); err != nil {
		return
	}
	if s.onboarding.NeedsOnboarding() {
		s.onboarding.ShowModal(s.window)
	}
}

// ProvidersView returns the mounted Providers & Auth side panel, or nil in standalone shell mode.
func (s *Shell) ProvidersView() *ProvidersView { return s.providers }

// TracesView returns the mounted Traces & Evals side panel, or nil in standalone shell mode.
func (s *Shell) TracesView() *TracesView { return s.traces }

// UsageView returns the mounted Token Usage side panel, or nil in standalone shell mode.
func (s *Shell) UsageView() *UsageView { return s.usage }

// BlocksView returns the mounted blocks side panel, or nil in standalone shell mode.
func (s *Shell) BlocksView() *BlocksView { return s.blocks }

// SettingsView returns the mounted Settings side panel, or nil in standalone shell mode.
func (s *Shell) SettingsView() *SettingsView { return s.settings }

// Translator returns the active UI translator for the shell.
func (s *Shell) Translator() *Translator { return s.i18n }

// CommandPalette returns the desktop Command Palette controller (REQ-DSK-012).
func (s *Shell) CommandPalette() *CommandPalette { return s.palette }

// TerminalSearchBar returns the desktop scrollback search & OSC 133 block strip (REQ-DSK-013).
func (s *Shell) TerminalSearchBar() *TerminalSearchBar { return s.termSearch }

// LeftRail returns the `Workspaces | Activity` left rail controller (REQ-DSK-015).
func (s *Shell) LeftRail() *LeftRailView { return s.leftRail }

// TabBar returns the horizontal terminal tab bar rendered above the center pane area (REQ-DSK-018).
func (s *Shell) TabBar() *TerminalTabBar { return s.tabBar }

// OpenCommandPalette builds fresh entries from live workspaces, tabs, panes, threads, and
// built-in actions and displays the Command Palette overlay (REQ-DSK-012).
func (s *Shell) OpenCommandPalette() {
	if s.palette == nil {
		s.palette = NewCommandPalette()
	}
	items := s.buildPaletteItems()
	s.palette.Open(s.window, "Command Palette", "", items)
}

func (s *Shell) buildPaletteItems() []PaletteItem {
	var items []PaletteItem
	items = append(items,
		PaletteItem{
			ID: "action.sidebar", Category: catView, Title: "Toggle Workspace Sidebar", Shortcut: "Ctrl+B",
			Run: func() { _ = s.ToggleSidebar() },
		},
		PaletteItem{
			ID: "action.tab.new", Category: catTerminal, Title: "New Terminal Tab", Shortcut: "Ctrl+Shift+T",
			Run: func() {
				if s.workspace != nil {
					_ = s.workspace.CreateTab("")
				}
			},
		},
		PaletteItem{
			ID: "action.tab.close", Category: catTerminal, Title: "Close Active Terminal Tab", Shortcut: "Ctrl+Shift+W",
			Run: func() {
				if s.tabBar != nil {
					s.tabBar.CloseActiveTab()
				}
			},
		},
		PaletteItem{
			ID: "action.split.h", Category: catTerminal, Title: "Split Pane Horizontally (Right)", Shortcut: "Ctrl+Shift+D",
			Run: func() {
				if s.workspace != nil {
					s.workspace.SplitFocusedPane(dirRight)
				}
			},
		},
		PaletteItem{
			ID: "action.split.v", Category: catTerminal, Title: "Split Pane Vertically (Down)", Shortcut: "Ctrl+Shift+E",
			Run: func() {
				if s.workspace != nil {
					s.workspace.SplitFocusedPane(dirDown)
				}
			},
		},
		PaletteItem{
			ID: "action.pane.close", Category: catTerminal, Title: "Close Active Pane",
			Run: func() {
				if s.workspace != nil {
					if pid := s.workspace.FocusedPaneID(); pid != "" {
						s.workspace.ClosePane(pid)
					}
				}
			},
		},
		PaletteItem{
			ID: "action.search", Category: catTerminal, Title: "Search Terminal Scrollback", Shortcut: "Ctrl+Shift+F",
			Run: func() {
				if s.termSearch != nil {
					s.termSearch.OpenSearch()
				}
			},
		},
		PaletteItem{
			ID: "action.block.prev", Category: catTerminal, Title: "Jump to Previous OSC 133 Block", Shortcut: "Ctrl+Shift+Up",
			Run: func() {
				if s.termSearch != nil {
					s.termSearch.JumpBlock(-1)
				}
			},
		},
		PaletteItem{
			ID: "action.block.next", Category: catTerminal, Title: "Jump to Next OSC 133 Block", Shortcut: "Ctrl+Shift+Down",
			Run: func() {
				if s.termSearch != nil {
					s.termSearch.JumpBlock(+1)
				}
			},
		},
		PaletteItem{
			ID: "action.context", Category: catAgent, Title: "Inspect Context Usage", Subtitle: cmdContext, Shortcut: cmdContext,
			Run: func() {
				if s.threads != nil && s.threads.ActiveThreadID() != "" {
					_, _ = s.threads.InspectActiveThreadContext(true)
				}
			},
		},
		PaletteItem{
			ID: "action.compact", Category: catAgent, Title: "Compact Active Thread Context", Subtitle: cmdCompact, Shortcut: cmdCompact,
			Run: func() {
				if s.threads != nil && s.threads.ActiveThreadID() != "" {
					go func() {
						_, _ = s.threads.CompactActiveThread("")
					}()
				}
			},
		},
		PaletteItem{
			ID: "action.agents", Category: catAgent, Title: "Manage Agent & Subagent Profiles", Subtitle: cmdAgents, Shortcut: cmdAgents,
			Run: func() { s.SelectAgentsTab() },
		},
		PaletteItem{
			ID: "action.hooks", Category: catAgent, Title: "Manage Declarative Lifecycle Hooks", Subtitle: cmdHooks, Shortcut: cmdHooks,
			Run: func() { s.SelectHooksTab() },
		},
		PaletteItem{
			ID: "action.index", Category: catAgent, Title: "Local Semantic Code Index (Build / Search / Clear)", Subtitle: cmdIndex, Shortcut: cmdIndex,
			Run: func() { s.OpenIndexModal() },
		},
		PaletteItem{
			ID: "action.settings", Category: catView, Title: "Settings (config.toml & models.toml)", Subtitle: cmdSettings, Shortcut: cmdSettings,
			Run: func() { s.SelectSettingsTab() },
		},
		PaletteItem{
			ID: "action.onboarding", Category: catView, Title: "Run Setup Wizard (Onboarding)", Subtitle: cmdOnboarding, Shortcut: cmdOnboarding,
			Run: func() { s.OpenOnboardingModal() },
		},
		PaletteItem{
			ID: "action.recording", Category: "Recording", Title: "Start / Stop Session Recording", Shortcut: recStartLabel,
			Run: func() { _ = s.ToggleRecording() },
		},
		PaletteItem{
			ID: "action.activity", Category: catView, Title: "Switch Left Rail: Activity Mode",
			Run: func() {
				if s.leftRail != nil {
					s.leftRail.SetMode(railModeActivity)
				}
			},
		},
		PaletteItem{
			ID: "action.workspaces", Category: catView, Title: "Switch Left Rail: Workspaces Tree",
			Run: func() {
				if s.leftRail != nil {
					s.leftRail.SetMode(railModeWorkspaces)
				}
			},
		},
		PaletteItem{
			ID: "action.inspector", Category: catTerminal, Title: "Terminal & Protocol Inspector", Shortcut: "Ctrl+Shift+I",
			Run: func() { s.ShowTerminalInspector() },
		},
		PaletteItem{
			ID: "action.about", Category: "Help", Title: "About Umbral",
			Run: func() { s.ShowAboutDialog() },
		},
	)

	if s.sideTabs != nil {
		for _, ti := range s.sideTabs.Items {
			tabItem := ti
			items = append(items, PaletteItem{
				ID: "tab." + tabItem.Text, Category: "Panel", Title: "Open " + tabItem.Text,
				Run: func() { s.sideTabs.Select(tabItem) },
			})
		}
	}

	if s.settings != nil {
		for _, preset := range ThemePresetNames() {
			themeName := preset
			items = append(items, PaletteItem{
				ID: "theme." + themeName, Category: "Theme", Title: "Switch Theme: " + themeName,
				Run: func() { _ = s.settings.SetTheme(themeName) },
			})
		}
	}

	if s.workspace != nil {
		snap := s.workspace.Snapshot()
		for _, ws := range snap.Workspaces {
			if ws.ClosedAt != nil {
				continue
			}
			wsID := ws.ID
			title := SanitizeLine(ws.Label, 48)
			if title == "" {
				title = wsID
			}
			items = append(items, PaletteItem{
				ID: "ws." + wsID, Category: "Workspace", Title: title, Subtitle: wsID,
				Run: func() {
					if s.workspace != nil && s.workspace.bridge != nil {
						_ = callJSON(s.workspace.bridge, "workspace.focus", map[string]string{paramWorkspaceID: wsID}, nil)
						_ = s.workspace.Refresh()
					}
				},
			})
		}
		for _, tab := range snap.Tabs {
			if tab.ClosedAt != nil {
				continue
			}
			tabID := tab.ID
			title := SanitizeLine(tab.Label, 48)
			if title == "" {
				title = tabID
			}
			items = append(items, PaletteItem{
				ID: "tab." + tabID, Category: "Tab", Title: title, Subtitle: tab.WorkspaceID,
				Run: func() { s.workspace.FocusTab(tabID) },
			})
		}
		for _, pane := range snap.Panes {
			paneID := pane.ID
			title := SanitizeLine(pane.Label, 48)
			if title == "" {
				title = paneID
			}
			items = append(items, PaletteItem{
				ID: "pane." + paneID, Category: "Pane", Title: title, Subtitle: SanitizeLine(pane.CWD, 48),
				Run: func() { s.workspace.FocusPane(paneID) },
			})
		}
	}

	if s.threads != nil {
		for _, thr := range s.threads.Rows() {
			thrID := thr.ID
			title := SanitizeLine(thr.Title, 48)
			if title == "" {
				title = thrID
			}
			items = append(items, PaletteItem{
				ID: "thread." + thrID, Category: "Thread", Title: title, Subtitle: thr.Attention,
				Run: func() {
					if s.sideTabs != nil && s.threadsTab != nil {
						s.sideTabs.Select(s.threadsTab)
					}
					_ = s.threads.OpenThread(thrID)
				},
			})
		}
	}
	return items
}

// SetSavePrefs replaces the persistence writer used by Settings and sidebar toggle (for tests).
func (s *Shell) SetSavePrefs(fn func(desktop.Prefs) error) {
	if fn == nil {
		s.savePrefs = desktop.SavePrefs
	} else {
		s.savePrefs = fn
	}
	if s.settings != nil {
		s.settings.SetSavePrefs(s.savePrefs)
	}
}

// TabTitles returns the currently displayed titles of all right-hand panel tabs.
func (s *Shell) TabTitles() []string {
	if s.sideTabs == nil {
		return nil
	}
	out := make([]string, 0, len(s.sideTabs.Items))
	for _, item := range s.sideTabs.Items {
		out = append(out, item.Text)
	}
	return out
}

// SidebarCollapsed reports whether the left workspace sidebar is currently hidden (REQ-DSK-008).
func (s *Shell) SidebarCollapsed() bool {
	return s.prefs.SidebarCollapsed
}

// IsLeftTreeVisible reports whether the left workspace split containing the workspace tree is
// currently rendered inside the main body container.
func (s *Shell) IsLeftTreeVisible() bool {
	if s.sidebarBody == nil || s.mainSplit == nil || len(s.sidebarBody.Objects) == 0 {
		return false
	}
	return s.sidebarBody.Objects[0] == s.mainSplit
}

// ToggleSidebar flips the left workspace sidebar between hidden and expanded states and persists
// the state in `config.toml` (REQ-DSK-008).
func (s *Shell) ToggleSidebar() error {
	return s.SetSidebarCollapsed(!s.prefs.SidebarCollapsed)
}

// SetSidebarCollapsed sets whether the left workspace sidebar is hidden, updates the layout
// immediately, and persists `sidebar_collapsed` in `config.toml` (REQ-DSK-008).
func (s *Shell) SetSidebarCollapsed(collapsed bool) error {
	if s.settings != nil {
		s.prefs = s.settings.Prefs()
	}
	if collapsed && s.mainSplit != nil && s.mainSplit.Offset > 0.05 && s.mainSplit.Offset < 0.8 {
		s.sidebarOffset = s.mainSplit.Offset
	}
	s.prefs.SidebarCollapsed = collapsed
	if s.settings != nil {
		s.settings.SyncPrefs(s.prefs)
	}
	s.applySidebarLayout()
	if s.savePrefs != nil {
		if err := s.savePrefs(s.prefs); err != nil {
			if s.status != nil {
				s.status.ShowError(err)
			}
			return err
		}
	}
	return nil
}

func (s *Shell) applySidebarLayout() {
	if s.status != nil {
		s.status.SetSidebarCollapsed(s.prefs.SidebarCollapsed)
	}
	if s.sidebarBody == nil || s.mainSplit == nil || s.centerRight == nil {
		return
	}
	if s.prefs.SidebarCollapsed {
		s.sidebarBody.Objects = []fyne.CanvasObject{s.centerRight}
	} else {
		if s.sidebarOffset > 0.05 {
			s.mainSplit.SetOffset(s.sidebarOffset)
		}
		s.sidebarBody.Objects = []fyne.CanvasObject{s.mainSplit}
	}
	s.sidebarBody.Refresh()
}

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

	prefs, err := desktop.LoadPrefs()
	if err != nil {
		prefs = desktop.DefaultPrefs()
	}
	var th *UmbralTheme
	if existing, ok := a.Settings().Theme().(*UmbralTheme); ok {
		th = existing
	} else {
		th = NewUmbralTheme()
		_ = th.ApplyPrefs(prefs)
	}
	tr := NewTranslator(prefs.Language)

	status := NewStatusBar(version)
	body := container.NewCenter(widget.NewLabel("Umbral Fyne shell"))
	root := container.NewBorder(status.Object(), nil, nil, nil, body)
	w.SetContent(root)

	shell := &Shell{
		app:          a,
		window:       w,
		aboutVersion: version,
		theme:        th,
		i18n:         tr,
		prefs:        prefs,
		savePrefs:    desktop.SavePrefs,
		status:       status,
		root:         root,
	}
	status.BindAbout(shell.ShowAboutDialog)
	return w, shell
}

// MountWorkspace wires the 3-column workspace shell (sidebar | split panes | side panel) to bridge.
func (s *Shell) MountWorkspace(w fyne.Window, bridge BridgeClient, homeDir string) {
	s.recBridge = bridge
	s.recHomeDir = homeDir
	if s.status != nil {
		s.status.BindRecording(func() { _ = s.ToggleRecording() }, s.ShowRecordingsDialog)
		s.syncRecordingChrome()
	}
	ws := NewWorkspaceView(bridge, s.status, homeDir)
	tv := NewThreadsView(bridge, s.status)
	av := NewApprovalsView(bridge, s.status)
	wv := NewWorktreesView(bridge, s.status)
	wv.SetWindow(w)
	fv := NewFilesView(bridge, s.status)
	mv := NewMCPView(bridge, s.status)
	sv := NewSkillsView(bridge, s.status)
	agv := NewAgentsView(bridge, s.status)
	hkv := NewHooksView(bridge, s.status)
	pv := NewProvidersView(bridge, s.status)
	trv := NewTracesView(bridge, s.status)
	uv := NewUsageView(bridge, s.status)
	bv := NewBlocksView(bridge, s.status)

	tv.SetWindow(w)
	tv.SetTranslator(s.i18n)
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
		if tv.ActiveThreadID() == "" && tv.ScopeFilter() != scopeWorkspace {
			_ = tv.Refresh(ws.FocusedWorkspaceID())
		}
	})
	tv.SetPaneProviders(
		ws.FocusedTabID,
		ws.FocusedPaneID,
		ws.WorkspacePaneOptions,
		func(tabID, paneID string) {
			if tabID != "" {
				ws.FocusTab(tabID)
			}
			if paneID != "" {
				ws.FocusPane(paneID)
			}
		},
		ws.RefreshPaneHeaders,
	)
	ws.SetAgentControlHandlers(
		func(_ string) error { return tv.TakeOverActiveThread() },
		func(_ string) error { return tv.HandBackActiveThread() },
	)
	tv.SetAgentTerminalHandlers(
		ws.SetAgentTerminal,
		ws.ClearAgentTerminal,
		ws.SetAgentTakenOver,
		ws.UpdateAgentTerminalTitle,
	)
	ws.SetExtraFrameHandler(tv.HandleFrame)
	ws.SetOnDaemonNotification(func(method string, params []byte) {
		switch method {
		case "thread.delta":
			tv.HandleDelta(params)
		case "thread.tool_call":
			tv.HandleToolCall(params)
		case "thread.plan_updated":
			tv.HandlePlanUpdated(params)
		case "context.compacted":
			tv.HandleContextCompacted(params)
		case "thread.turn_finished":
			tv.HandleTurnFinished(params)
			_ = av.Refresh()
			if tv.ActiveThreadID() == "" {
				_ = tv.Refresh(ws.FocusedWorkspaceID())
			}
		case "thread.auto_continued":
			tv.HandleAutoContinued(params)
		case "thread.attention_changed":
			tv.HandleAttentionChanged(params)
			_ = av.Refresh()
			if tv.ActiveThreadID() == "" {
				_ = tv.Refresh(ws.FocusedWorkspaceID())
			}
		case "thread.updated":
			tv.HandleThreadUpdated(params)
		case "thread.deleted":
			tv.HandleThreadDeleted(params)
		case "thread.panes_changed":
			tv.HandleThreadPanesChanged(params)
		case "thread.artifact_created":
			tv.HandleArtifactCreated(params)
		case "approval.requested":
			_ = av.Refresh()
			tv.HandleApprovalRequested(params)
		case "mcp.server_state":
			mv.HandleServerState(params)
		case "skill.changed":
			_ = sv.Refresh()
		case "agent.profile.changed":
			_ = agv.Refresh(ws.focusedCWD())
		case "hook.changed":
			_ = hkv.Refresh(ws.focusedCWD())
		case "workspace.context_changed":
			tv.HandleWorkspaceContextChanged(params)
		case "recording.state_changed":
			s.HandleRecordingStateChanged(params)
		}
	})

	usageTab := container.NewTabItem(s.i18n.T("tab.usage"), uv.Object())
	threadsTab := container.NewTabItem(s.i18n.T("tab.threads"), tv.Object())
	worktreesTab := container.NewTabItem(s.i18n.T("tab.worktrees"), wv.Object())
	filesTab := container.NewTabItem(s.i18n.T("tab.files"), fv.Object())
	mcpTab := container.NewTabItem(s.i18n.T("tab.mcp"), mv.Object())
	skillsTab := container.NewTabItem(s.i18n.T("tab.skills"), sv.Object())
	agentsTab := container.NewTabItem(s.i18n.T("tab.agents"), agv.Object())
	hooksTab := container.NewTabItem(s.i18n.T("tab.hooks"), hkv.Object())
	providersTab := container.NewTabItem(s.i18n.T("tab.providers"), pv.Object())
	tracesTab := container.NewTabItem(s.i18n.T("tab.traces"), trv.Object())
	blocksTab := container.NewTabItem(s.i18n.T("tab.blocks"), bv.Object())

	setv := NewSettingsView(
		s.theme,
		s.i18n,
		s.status,
		s.prefs,
		s.savePrefs,
		func() {
			if s.app != nil && s.theme != nil {
				s.app.Settings().SetTheme(s.theme)
			}
		},
		func() {
			s.applyLabels()
		},
	)
	setv.SetBridge(bridge)
	settingsTab := container.NewTabItem(s.i18n.T("tab.settings"), setv.Object())

	sideTabs := container.NewAppTabs(
		threadsTab,
		worktreesTab,
		filesTab,
		mcpTab,
		skillsTab,
		agentsTab,
		hooksTab,
		providersTab,
		usageTab,
		tracesTab,
		blocksTab,
		settingsTab,
	)
	agv.SetActiveThreadProvider(tv.ActiveThreadID)
	hkv.SetOnHeldBadge(func(count int) {
		s.hooksHeldCount = count
		s.updateTabBadges()
	})
	tv.SetOnOpenAgents(func() { s.SelectAgentsTab() })
	tv.SetOnOpenHooks(func() { s.SelectHooksTab() })
	s.indexView = NewIndexView(bridge, s.status)
	s.onboarding = NewOnboardingWizard(bridge, setv, s.i18n, s.status, func(_ desktop.OnboardingCompleteView) {
		go func() {
			_ = setv.LoadFullConfig()
			_ = pv.Refresh()
			_ = tv.RefreshModels(true)
		}()
	})
	setv.SetOnRunOnboarding(func() { s.OpenOnboardingModal() })
	setv.SetOnAutoContinueChanged(tv.SetDaemonAutoContinue)
	tv.SetOnOpenIndex(func() { s.OpenIndexModal() })
	tv.SetOnOpenSettings(func() { s.SelectSettingsTab() })
	tv.SetOnOpenOnboarding(func() { s.OpenOnboardingModal() })
	tv.SetOnJumpWorktree(func(_ string) {
		if sideTabs != nil && worktreesTab != nil {
			sideTabs.Select(worktreesTab)
		}
		_ = wv.Refresh(ws.FocusedWorkspaceID())
	})
	tv.SetOnApprovalsCount(func(count int) {
		s.approvalsCount = count
		s.updateTabBadges()
	})
	av.SetOnBadge(func(count int) {
		s.approvalsCount = count
		s.updateTabBadges()
	})
	mv.SetOnBadge(func(count int) {
		s.mcpCount = count
		s.updateTabBadges()
	})
	sideTabs.OnSelected = func(ti *container.TabItem) {
		switch ti {
		case threadsTab:
			if tv.ActiveThreadID() != "" {
				tv.RefreshApprovals()
			} else {
				_ = tv.Refresh(ws.FocusedWorkspaceID())
				_ = tv.RefreshModels(false)
				tv.RefreshApprovals()
			}
		case worktreesTab:
			_ = wv.Refresh(ws.FocusedWorkspaceID())
		case filesTab:
			_ = fv.Refresh(ws.FocusedWorkspaceID(), tv.ActiveThreadID())
		case mcpTab:
			_ = mv.Refresh()
		case skillsTab:
			_ = sv.Refresh()
		case agentsTab:
			_ = agv.Refresh(ws.focusedCWD())
		case hooksTab:
			_ = hkv.Refresh(ws.focusedCWD())
		case providersTab:
			_ = pv.Refresh()
		case usageTab:
			_ = uv.Refresh()
		case tracesTab:
			_ = trv.Refresh()
		case blocksTab:
			_ = bv.Refresh(ws.FocusedSessionID())
		case settingsTab:
			_ = setv.RefreshHistory()
		}
	}

	sendBlockToAgent := func(blockID, cmd string) {
		if sideTabs != nil && threadsTab != nil {
			sideTabs.Select(threadsTab)
		}
		tv.AttachBlockMention(blockID, cmd)
	}
	bv.SetOnSendToAgent(sendBlockToAgent)
	ws.SetWindow(w)
	ws.SetTranslator(s.i18n)
	ws.SetThreadRunningChecker(tv.IsThreadRunning)
	ws.SetSSHHostProvider(func() string {
		target := tv.ExecutionTarget()
		if host, ok := strings.CutPrefix(target, "ssh:"); ok {
			return host
		}
		return ""
	})

	leftRail := NewLeftRailView(
		ws,
		tv,
		func(threadID string) {
			if sideTabs != nil && threadsTab != nil {
				sideTabs.Select(threadsTab)
			}
			_ = tv.OpenThread(threadID)
		},
		func(tabID, paneID string) {
			if tabID != "" {
				ws.FocusTab(tabID)
			}
			if paneID != "" {
				ws.FocusPane(paneID)
			}
		},
	)

	termSearch := NewTerminalSearchBar(
		bridge,
		s.status,
		ws.FocusedSessionID,
		ws.FocusedTerminalPlainText,
		sendBlockToAgent,
	)
	termSearch.SetWindow(w)
	tabBar := NewTerminalTabBar(ws, s.i18n)
	tabBar.SetWindow(w)
	ws.SetOnTabsChanged(tabBar.Sync)
	centerTop := container.NewVBox(tabBar.Object(), termSearch.Object())
	centerPaneArea := container.NewBorder(centerTop, nil, nil, nil, ws.PanesObject())

	centerRight := container.NewHSplit(centerPaneArea, sideTabs)
	centerRight.SetOffset(0.72)

	mainSplit := container.NewHSplit(leftRail.Object(), centerRight)
	mainSplit.SetOffset(0.16)

	sidebarBody := container.NewStack(mainSplit)
	root := container.NewBorder(s.status.Object(), nil, nil, nil, sidebarBody)
	s.workspace = ws
	s.threads = tv
	s.approvals = av
	s.worktrees = wv
	s.files = fv
	s.mcp = mv
	s.skills = sv
	s.agents = agv
	s.hooks = hkv
	s.providers = pv
	s.traces = trv
	s.usage = uv
	s.blocks = bv
	s.settings = setv
	s.sideTabs = sideTabs
	s.threadsTab = threadsTab
	s.worktreesTab = worktreesTab
	s.filesTab = filesTab
	s.mcpTab = mcpTab
	s.skillsTab = skillsTab
	s.agentsTab = agentsTab
	s.hooksTab = hooksTab
	s.providersTab = providersTab
	s.usageTab = usageTab
	s.tracesTab = tracesTab
	s.blocksTab = blocksTab
	s.settingsTab = settingsTab
	s.mainSplit = mainSplit
	s.centerRight = centerRight
	s.sidebarBody = sidebarBody
	s.sidebarOffset = 0.16
	s.leftRail = leftRail
	s.tabBar = tabBar
	s.palette = NewCommandPalette()
	s.termSearch = termSearch
	s.root = root

	s.status.BindSidebarToggle(func() {
		_ = s.ToggleSidebar()
	})
	w.Canvas().AddShortcut(
		&fynedesktop.CustomShortcut{KeyName: fyne.KeyB, Modifier: fyne.KeyModifierShortcutDefault},
		func(_ fyne.Shortcut) {
			_ = s.ToggleSidebar()
		},
	)
	// REQ-DSK-012: Command Palette (Ctrl+K / Ctrl+Shift+P, Cmd on macOS).
	w.Canvas().AddShortcut(
		&fynedesktop.CustomShortcut{KeyName: fyne.KeyK, Modifier: fyne.KeyModifierShortcutDefault},
		func(_ fyne.Shortcut) { s.OpenCommandPalette() },
	)
	w.Canvas().AddShortcut(
		&fynedesktop.CustomShortcut{KeyName: fyne.KeyP, Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift},
		func(_ fyne.Shortcut) { s.OpenCommandPalette() },
	)
	// REQ-DSK-013: Scrollback search (Ctrl+Shift+F) and OSC 133 jump-to-prompt (Ctrl+Shift+Up/Down).
	w.Canvas().AddShortcut(
		&fynedesktop.CustomShortcut{KeyName: fyne.KeyF, Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift},
		func(_ fyne.Shortcut) {
			if s.termSearch != nil {
				s.termSearch.OpenSearch()
			}
		},
	)
	w.Canvas().AddShortcut(
		&fynedesktop.CustomShortcut{KeyName: fyne.KeyUp, Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift},
		func(_ fyne.Shortcut) {
			if s.termSearch != nil {
				s.termSearch.JumpBlock(-1)
			}
		},
	)
	w.Canvas().AddShortcut(
		&fynedesktop.CustomShortcut{KeyName: fyne.KeyDown, Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift},
		func(_ fyne.Shortcut) {
			if s.termSearch != nil {
				s.termSearch.JumpBlock(+1)
			}
		},
	)
	// REQ-DSK-018: Terminal tab shortcuts (Ctrl+Shift+T new, Ctrl+Shift+W close,
	// Ctrl+Tab / Ctrl+Shift+Tab cycle, Alt+1..Alt+9 direct jump).
	w.Canvas().AddShortcut(
		&fynedesktop.CustomShortcut{KeyName: fyne.KeyT, Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift},
		func(_ fyne.Shortcut) { _ = ws.CreateTab("") },
	)
	w.Canvas().AddShortcut(
		&fynedesktop.CustomShortcut{KeyName: fyne.KeyW, Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift},
		func(_ fyne.Shortcut) { tabBar.CloseActiveTab() },
	)
	w.Canvas().AddShortcut(
		&fynedesktop.CustomShortcut{KeyName: fyne.KeyTab, Modifier: fyne.KeyModifierControl},
		func(_ fyne.Shortcut) { ws.CycleTab(+1) },
	)
	w.Canvas().AddShortcut(
		&fynedesktop.CustomShortcut{KeyName: fyne.KeyTab, Modifier: fyne.KeyModifierControl | fyne.KeyModifierShift},
		func(_ fyne.Shortcut) { ws.CycleTab(-1) },
	)
	for i, key := range []fyne.KeyName{
		fyne.Key1, fyne.Key2, fyne.Key3, fyne.Key4, fyne.Key5,
		fyne.Key6, fyne.Key7, fyne.Key8, fyne.Key9,
	} {
		idx := i + 1
		w.Canvas().AddShortcut(
			&fynedesktop.CustomShortcut{KeyName: key, Modifier: fyne.KeyModifierAlt},
			func(_ fyne.Shortcut) { ws.FocusTabByIndex(idx) },
		)
	}
	// REQ-DSK-019: Horizontal & vertical split shortcuts (Ctrl+Shift+D / Ctrl+Shift+E)
	// and spatial split focus navigation (Ctrl+Alt+Arrows).
	w.Canvas().AddShortcut(
		&fynedesktop.CustomShortcut{KeyName: fyne.KeyD, Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift},
		func(_ fyne.Shortcut) { ws.SplitFocusedPane(dirRight) },
	)
	w.Canvas().AddShortcut(
		&fynedesktop.CustomShortcut{KeyName: fyne.KeyE, Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift},
		func(_ fyne.Shortcut) { ws.SplitFocusedPane(dirDown) },
	)
	for dir, key := range map[string]fyne.KeyName{
		"left":   fyne.KeyLeft,
		dirRight: fyne.KeyRight,
		"up":     fyne.KeyUp,
		dirDown:  fyne.KeyDown,
	} {
		d := dir
		w.Canvas().AddShortcut(
			&fynedesktop.CustomShortcut{KeyName: key, Modifier: fyne.KeyModifierControl | fyne.KeyModifierAlt},
			func(_ fyne.Shortcut) { ws.FocusAdjacentPane(d) },
		)
	}
	// REQ-DSK-016: Read-only Terminal & Protocol Inspector modal (Ctrl+Shift+I).
	w.Canvas().AddShortcut(
		&fynedesktop.CustomShortcut{KeyName: fyne.KeyI, Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift},
		func(_ fyne.Shortcut) { s.ShowTerminalInspector() },
	)
	// REQ-DSK-016: Window Drag & Drop (local files/folders/images -> composer or local terminal).
	w.SetOnDropped(func(pos fyne.Position, uris []fyne.URI) {
		paths := make([]string, 0, len(uris))
		for _, u := range uris {
			if u != nil && u.Path() != "" {
				paths = append(paths, u.Path())
			}
		}
		var sidePanelX float32
		if s.sideTabs != nil && fyne.CurrentApp() != nil && fyne.CurrentApp().Driver() != nil {
			sidePanelX = fyne.CurrentApp().Driver().AbsolutePositionForObject(s.sideTabs).X
		}
		focused := w.Canvas().Focused()
		_, composerFocused := focused.(*promptEntry)
		_, terminalFocused := focused.(*Terminal)
		threadsTabActive := s.sideTabs != nil && s.threadsTab != nil && s.sideTabs.Selected() == s.threadsTab
		target := ResolveDropTarget(DropTargetContext{
			DropX:            pos.X,
			WindowWidth:      w.Canvas().Size().Width,
			SidePanelX:       sidePanelX,
			ThreadsTabActive: threadsTabActive,
			ComposerFocused:  composerFocused,
			TerminalFocused:  terminalFocused,
			StaleCoordsOS:    isWaylandSession(),
			Paths:            paths,
		})
		sshHost := ""
		if h, ok := strings.CutPrefix(tv.ExecutionTarget(), "ssh:"); ok {
			sshHost = h
		}
		attached, _, err := HandleDroppedPaths(paths, target, ws, tv, sshHost, func(folderPath string, decide func(approveWrite bool)) {
			d := dialog.NewConfirm(
				s.i18n.T("context.approve_title"),
				fmt.Sprintf(s.i18n.T("context.approve_body"), folderPath),
				decide,
				w,
			)
			d.SetConfirmText(s.i18n.T("context.allow_write"))
			d.SetDismissText(s.i18n.T("context.keep_readonly"))
			d.Show()
		})
		if err != nil {
			if s.status != nil {
				s.status.ShowError(err)
			}
			return
		}
		if attached > 0 && target == dropTargetComposer {
			if s.status != nil {
				if attached == 1 {
					s.status.SetStatus("Attached 1 item to chat")
				} else {
					s.status.SetStatus(fmt.Sprintf("Attached %d items to chat", attached))
				}
			}
			if focusable, ok := tv.PromptEntry().(fyne.Focusable); ok {
				w.Canvas().Focus(focusable)
			}
		}
	})

	s.applySidebarLayout()
	s.applyLabels()
	w.SetContent(root)
}

func (s *Shell) updateTabBadges() {
	if s.threadsTab != nil {
		base := s.i18n.T("tab.threads")
		if s.approvalsCount > 0 {
			s.threadsTab.Text = fmt.Sprintf("%s (⚠ %d)", base, s.approvalsCount)
		} else {
			s.threadsTab.Text = base
		}
	}
	if s.mcpTab != nil {
		base := s.i18n.T("tab.mcp")
		if s.mcpCount > 0 {
			s.mcpTab.Text = fmt.Sprintf("%s (%d)", base, s.mcpCount)
		} else {
			s.mcpTab.Text = base
		}
	}
	if s.hooksTab != nil {
		base := s.i18n.T("tab.hooks")
		if s.hooksHeldCount > 0 {
			s.hooksTab.Text = fmt.Sprintf("%s (%d)", base, s.hooksHeldCount)
		} else {
			s.hooksTab.Text = base
		}
	}
	if s.sideTabs != nil {
		s.sideTabs.Refresh()
	}
}

func (s *Shell) applyLabels() {
	if s.i18n == nil {
		return
	}
	if s.threadsTab != nil {
		s.threadsTab.Text = s.i18n.T("tab.threads")
	}
	if s.worktreesTab != nil {
		s.worktreesTab.Text = s.i18n.T("tab.worktrees")
	}
	if s.filesTab != nil {
		s.filesTab.Text = s.i18n.T("tab.files")
	}
	if s.skillsTab != nil {
		s.skillsTab.Text = s.i18n.T("tab.skills")
	}
	if s.agentsTab != nil {
		s.agentsTab.Text = s.i18n.T("tab.agents")
	}
	if s.hooksTab != nil {
		s.hooksTab.Text = s.i18n.T("tab.hooks")
	}
	if s.providersTab != nil {
		s.providersTab.Text = s.i18n.T("tab.providers")
	}
	if s.usageTab != nil {
		s.usageTab.Text = s.i18n.T("tab.usage")
	}
	if s.tracesTab != nil {
		s.tracesTab.Text = s.i18n.T("tab.traces")
	}
	if s.blocksTab != nil {
		s.blocksTab.Text = s.i18n.T("tab.blocks")
	}
	if s.settingsTab != nil {
		s.settingsTab.Text = s.i18n.T("tab.settings")
	}
	if s.threads != nil {
		s.threads.ApplyLabels(s.i18n)
	}
	if s.usage != nil {
		s.usage.ApplyLabels(s.i18n)
	}
	if s.settings != nil {
		s.settings.ApplyLabels(s.i18n)
	}
	if s.tabBar != nil {
		s.tabBar.ApplyLabels(s.i18n)
	}
	if s.workspace != nil {
		s.workspace.SetTranslator(s.i18n)
	}
	s.syncRecordingChrome()
	s.updateTabBadges()
}
