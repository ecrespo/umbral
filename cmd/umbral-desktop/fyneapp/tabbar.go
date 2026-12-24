package fyneapp

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// TerminalTabBar renders a persistent horizontal terminal tab strip above the active pane area
// so users can create, switch, rename, close, and split terminal tabs even when the left
// workspace sidebar is collapsed (DD-042, REQ-DSK-018, REQ-DSK-019).
type TerminalTabBar struct {
	ws   *WorkspaceView
	i18n *Translator

	mu        sync.RWMutex
	win       fyne.Window
	tabLabels []string

	tabsBox    *fyne.Container
	tabsScroll *container.Scroll
	newTabBtn  *widget.Button
	splitHBtn  *widget.Button
	splitVBtn  *widget.Button
	root       *fyne.Container
}

// NewTerminalTabBar constructs the horizontal terminal tab bar wired to ws.
func NewTerminalTabBar(ws *WorkspaceView, tr *Translator) *TerminalTabBar {
	if tr == nil {
		tr = NewTranslator(langEN)
	}
	tb := &TerminalTabBar{
		ws:      ws,
		i18n:    tr,
		tabsBox: container.NewHBox(),
	}
	tb.tabsScroll = container.NewHScroll(tb.tabsBox)
	tb.newTabBtn = widget.NewButton(tr.T("term.new_tab"), func() {
		_ = tb.CreateTab("")
	})
	tb.splitHBtn = widget.NewButton("⇥ "+tr.T("term.split_h"), func() {
		if tb.ws != nil {
			tb.ws.SplitFocusedPane(dirRight)
		}
	})
	tb.splitVBtn = widget.NewButton("⇣ "+tr.T("term.split_v"), func() {
		if tb.ws != nil {
			tb.ws.SplitFocusedPane(dirDown)
		}
	})
	actions := container.NewHBox(tb.newTabBtn, tb.splitHBtn, tb.splitVBtn)
	tb.root = container.NewBorder(nil, widget.NewSeparator(), nil, actions, tb.tabsScroll)
	tb.Sync()
	return tb
}

// Object returns the root canvas object placed above the split pane host.
func (tb *TerminalTabBar) Object() fyne.CanvasObject { return tb.root }

// SetWindow attaches the host window used for rename dialogs.
func (tb *TerminalTabBar) SetWindow(w fyne.Window) {
	tb.mu.Lock()
	tb.win = w
	tb.mu.Unlock()
}

// ApplyLabels refreshes localized action button labels.
func (tb *TerminalTabBar) ApplyLabels(tr *Translator) {
	if tr == nil {
		return
	}
	tb.mu.Lock()
	tb.i18n = tr
	tb.mu.Unlock()
	tb.newTabBtn.SetText(tr.T("term.new_tab"))
	tb.splitHBtn.SetText("⇥ " + tr.T("term.split_h"))
	tb.splitVBtn.SetText("⇣ " + tr.T("term.split_v"))
	tb.Sync()
}

// TabLabels returns the currently rendered tab button labels (used by tests and diagnostics).
func (tb *TerminalTabBar) TabLabels() []string {
	tb.mu.RLock()
	defer tb.mu.RUnlock()
	out := make([]string, len(tb.tabLabels))
	copy(out, tb.tabLabels)
	return out
}

// CreateTab creates a new terminal tab in the active workspace.
func (tb *TerminalTabBar) CreateTab(label string) error {
	if tb.ws == nil {
		return nil
	}
	return tb.ws.CreateTab(label)
}

// RenameActiveTab renames the currently focused terminal tab.
func (tb *TerminalTabBar) RenameActiveTab(label string) error {
	if tb.ws == nil {
		return nil
	}
	tabID := tb.ws.FocusedTabID()
	if tabID == "" {
		return nil
	}
	return tb.ws.RenameTab(tabID, label)
}

// CycleTab switches to the next (+1) or previous (-1) open tab of the active workspace.
func (tb *TerminalTabBar) CycleTab(delta int) {
	if tb.ws != nil {
		tb.ws.CycleTab(delta)
	}
}

// FocusTabByIndex switches to the 1-based open tab index (Alt+1..Alt+9) of the active workspace.
func (tb *TerminalTabBar) FocusTabByIndex(oneBased int) {
	if tb.ws != nil {
		tb.ws.FocusTabByIndex(oneBased)
	}
}

// CloseActiveTab closes the currently focused terminal tab (honoring REQ-DSK-014 safe-close).
func (tb *TerminalTabBar) CloseActiveTab() {
	if tb.ws == nil {
		return
	}
	if tabID := tb.ws.FocusedTabID(); tabID != "" {
		tb.ws.CloseTab(tabID)
	}
}

// Sync rebuilds the horizontal tab strip from WorkspaceView's latest snapshot.
func (tb *TerminalTabBar) Sync() {
	if tb.ws == nil {
		return
	}
	snap := tb.ws.Snapshot()
	activeWS := tb.ws.FocusedWorkspaceID()
	activeTab := tb.ws.FocusedTabID()
	agentActive, _, agentTitle, agentSID, _ := tb.ws.AgentTerminalState()

	panesByTab := make(map[string][]PaneInfo)
	for _, p := range snap.Panes {
		panesByTab[p.TabID] = append(panesByTab[p.TabID], p)
	}

	var items []fyne.CanvasObject
	var labels []string
	tabNum := 0
	for _, tab := range snap.Tabs {
		if tab.ClosedAt != nil || (activeWS != "" && tab.WorkspaceID != activeWS) {
			continue
		}
		tabNum++
		title := formatTabTitle(tab, panesByTab[tab.ID], tabNum)
		labels = append(labels, title)

		tabID := tab.ID
		currentLabel := tab.Label
		isActive := !agentActive && tab.ID == activeTab

		btn := widget.NewButton(title, func() {
			tb.ws.FocusTab(tabID)
		})
		if isActive {
			btn.Importance = widget.HighImportance
		}

		closeBtn := widget.NewButton("×", func() {
			tb.ws.CloseTab(tabID)
		})
		closeBtn.Importance = widget.LowImportance

		if isActive {
			renameBtn := widget.NewButton("✎", func() {
				tb.showRenameDialog(tabID, currentLabel)
			})
			renameBtn.Importance = widget.LowImportance
			items = append(items, container.NewHBox(btn, renameBtn, closeBtn))
		} else {
			items = append(items, container.NewHBox(btn, closeBtn))
		}
	}

	if agentSID != "" {
		agentLbl := "Agent"
		if clean := SanitizeLine(agentTitle, 20); clean != "" {
			agentLbl = "Agent: " + clean
		}
		agentBtn := widget.NewButton(agentLbl, func() {
			tb.ws.FocusAgentTerminal()
		})
		if agentActive {
			agentBtn.Importance = widget.HighImportance
		}
		items = append(items, agentBtn)
	}

	tb.mu.Lock()
	tb.tabLabels = labels
	tb.mu.Unlock()

	tb.tabsBox.Objects = items
	tb.tabsBox.Refresh()
}

func (tb *TerminalTabBar) showRenameDialog(tabID, current string) {
	tb.mu.RLock()
	win := tb.win
	tr := tb.i18n
	tb.mu.RUnlock()
	if win == nil || tb.ws == nil {
		return
	}
	entry := widget.NewEntry()
	entry.SetText(current)
	entry.SetPlaceHolder(tr.T("term.rename_tab_prompt"))
	d := dialog.NewForm(
		tr.T("term.rename_tab"),
		tr.T("settings.apply"),
		tr.T("about.close"),
		[]*widget.FormItem{widget.NewFormItem(tr.T("term.rename_tab_prompt"), entry)},
		func(ok bool) {
			if ok {
				_ = tb.ws.RenameTab(tabID, strings.TrimSpace(entry.Text))
			}
		},
		win,
	)
	d.Resize(fyne.NewSize(360, 150))
	d.Show()
}

func formatTabTitle(tab TabInfo, panes []PaneInfo, idx int) string {
	base := SanitizeLine(tab.Label, 28)
	if base == "" {
		for _, p := range panes {
			if lbl := SanitizeLine(p.Label, 24); lbl != "" {
				base = lbl
				break
			}
			if cwd := strings.TrimSpace(p.CWD); cwd != "" {
				if b := filepath.Base(cwd); b != "" && b != "." && b != "/" {
					base = SanitizeLine(b, 24)
					break
				}
			}
		}
	}
	if base == "" {
		base = fmt.Sprintf("Tab %d", idx)
	}
	if len(panes) > 1 {
		base += fmt.Sprintf(" (%d)", len(panes))
	}
	// Surface attention or OSC 9;4 progress badge if any pane in the tab is active.
	var attention string
	var progress string
	for _, p := range panes {
		if p.AttentionState == activityBlocked {
			attention = "⚠"
			break
		}
		if p.AttentionState == stateWorking && attention == "" {
			attention = "●"
		}
		if progress == "" {
			progress = FormatPaneProgressBadge(p.ProgressState, p.ProgressPercent)
		}
	}
	if attention != "" {
		base = attention + " " + base
	}
	if progress != "" {
		base += " · " + progress
	}
	return base
}
