package fyneapp

import (
	"fmt"
	"sort"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

const (
	railModeWorkspaces = "workspaces"
	railModeActivity   = "activity"
	activityBlocked    = "blocked"
	activityDone       = "done"
)

// ActivityEntry represents one live thread or pane surfaced in Desktop Activity Mode (REQ-DSK-015, DD-036).
type ActivityEntry struct {
	Kind        string // "thread" or "pane"
	ID          string
	TabID       string
	Title       string
	Subtitle    string
	Attention   string
	UrgencyRank int
	Run         func()
}

// LeftRailView wraps the left sidebar with a `Workspaces | Activity` mode switcher (REQ-DSK-015).
type LeftRailView struct {
	workspace    *WorkspaceView
	threads      *ThreadsView
	onOpenThread func(threadID string)
	onFocusPane  func(tabID, paneID string)

	mu            sync.RWMutex
	mode          string
	entries       []ActivityEntry
	wsBtn         *widget.Button
	actBtn        *widget.Button
	actListBox    *fyne.Container
	actScroll     *container.Scroll
	bodyStack     *fyne.Container
	workspacesObj fyne.CanvasObject
	root          fyne.CanvasObject
}

// NewLeftRailView constructs the `Workspaces | Activity` left rail over ws and tv (REQ-DSK-015).
func NewLeftRailView(
	ws *WorkspaceView,
	tv *ThreadsView,
	onOpenThread func(threadID string),
	onFocusPane func(tabID, paneID string),
) *LeftRailView {
	r := &LeftRailView{
		workspace:    ws,
		threads:      tv,
		onOpenThread: onOpenThread,
		onFocusPane:  onFocusPane,
		mode:         railModeWorkspaces,
		actListBox:   container.NewVBox(),
	}
	r.actScroll = container.NewVScroll(r.actListBox)
	if ws != nil {
		r.workspacesObj = ws.TreeObject()
	} else {
		r.workspacesObj = container.NewVBox()
	}

	r.wsBtn = widget.NewButton("Workspaces", func() { r.SetMode(railModeWorkspaces) })
	r.actBtn = widget.NewButton("Activity", func() { r.SetMode(railModeActivity) })
	toggleBar := container.NewGridWithColumns(2, r.wsBtn, r.actBtn)

	r.bodyStack = container.NewStack(r.workspacesObj)
	r.root = container.NewBorder(toggleBar, nil, nil, nil, r.bodyStack)
	r.syncToggleButtons()
	return r
}

// Object returns the top-level left-rail widget.
func (r *LeftRailView) Object() fyne.CanvasObject { return r.root }

// Mode returns the current left-rail mode ("workspaces" or "activity").
func (r *LeftRailView) Mode() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.mode
}

// Entries returns a copy of the urgency-sorted Activity entries.
func (r *LeftRailView) Entries() []ActivityEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ActivityEntry, len(r.entries))
	copy(out, r.entries)
	return out
}

// SetMode switches the left rail between "workspaces" and "activity" (REQ-DSK-015).
func (r *LeftRailView) SetMode(mode string) {
	if mode != railModeActivity {
		mode = railModeWorkspaces
	}
	r.mu.Lock()
	r.mode = mode
	r.mu.Unlock()

	if mode == railModeActivity {
		r.Refresh()
		r.bodyStack.Objects = []fyne.CanvasObject{r.actScroll}
	} else {
		r.bodyStack.Objects = []fyne.CanvasObject{r.workspacesObj}
	}
	r.syncToggleButtons()
	r.bodyStack.Refresh()
}

// Refresh rebuilds the urgency-sorted Activity list from live threads and panes (`blocked` →
// `working` → unread `done`) and updates the Activity button badge (REQ-DSK-015).
func (r *LeftRailView) Refresh() {
	var entries []ActivityEntry
	if r.threads != nil {
		entries = append(entries, r.collectThreadEntries(r.threads.Rows())...)
	}
	if r.workspace != nil {
		entries = append(entries, r.collectPaneEntries(r.workspace.Snapshot())...)
	}

	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].UrgencyRank != entries[j].UrgencyRank {
			return entries[i].UrgencyRank < entries[j].UrgencyRank
		}
		if entries[i].Kind != entries[j].Kind {
			return entries[i].Kind == kindThread
		}
		return entries[i].ID < entries[j].ID
	})

	blockedCount := 0
	for _, e := range entries {
		if e.Attention == activityBlocked {
			blockedCount++
		}
	}

	r.mu.Lock()
	r.entries = entries
	r.mu.Unlock()

	r.renderActivityList(entries)
	r.updateActivityBadge(blockedCount, len(entries))
}

// FocusEntry runs the 1-click focus callback for entry index (preserving unsent chat drafts).
func (r *LeftRailView) FocusEntry(index int) bool {
	r.mu.RLock()
	if index < 0 || index >= len(r.entries) {
		r.mu.RUnlock()
		return false
	}
	fn := r.entries[index].Run
	r.mu.RUnlock()
	if fn != nil {
		fn()
	}
	return true
}

func (r *LeftRailView) collectThreadEntries(rows []desktop.ThreadRow) []ActivityEntry {
	var out []ActivityEntry
	for _, thr := range rows {
		att := normalizeActivityAttention(thr.Attention, thr.State)
		rank, ok := activityUrgencyRank(att)
		if !ok {
			continue
		}
		thrID := thr.ID
		title := SanitizeLine(thr.Title, 44)
		if title == "" {
			title = thrID
		}
		sub := kindThread
		if thr.Agent != "" {
			sub = SanitizeLine(thr.Agent, 24)
		} else if thr.Mode != "" {
			sub = SanitizeLine(thr.Mode, 24)
		}
		out = append(out, ActivityEntry{
			Kind:        kindThread,
			ID:          thrID,
			Title:       title,
			Subtitle:    sub,
			Attention:   att,
			UrgencyRank: rank,
			Run: func() {
				if r.onOpenThread != nil {
					r.onOpenThread(thrID)
				}
			},
		})
	}
	return out
}

func (r *LeftRailView) collectPaneEntries(snap Snapshot) []ActivityEntry {
	var out []ActivityEntry
	for _, p := range snap.Panes {
		rank, ok := activityUrgencyRank(p.AttentionState)
		if !ok {
			continue
		}
		tabID := p.TabID
		paneID := p.ID
		title := SanitizeLine(p.Label, 40)
		if title == "" {
			title = paneID
		}
		sub := SanitizeLine(p.StateSource, 28)
		if p.DetectedAgent != nil && p.DetectedAgent.Name != "" {
			sub = SanitizeLine(p.DetectedAgent.Name, 24)
		}
		if sub == "" {
			sub = SanitizeLine(p.CWD, 36)
		}
		out = append(out, ActivityEntry{
			Kind:        "pane",
			ID:          paneID,
			TabID:       tabID,
			Title:       title,
			Subtitle:    sub,
			Attention:   p.AttentionState,
			UrgencyRank: rank,
			Run: func() {
				if r.onFocusPane != nil {
					r.onFocusPane(tabID, paneID)
				}
			},
		})
	}
	return out
}

func (r *LeftRailView) renderActivityList(entries []ActivityEntry) {
	if r.actListBox == nil {
		return
	}
	if len(entries) == 0 {
		r.actListBox.Objects = []fyne.CanvasObject{
			widget.NewLabel("All quiet — no blocked, working, or unread items."),
		}
		r.actListBox.Refresh()
		return
	}

	objs := make([]fyne.CanvasObject, 0, len(entries)+6)
	lastGroup := ""
	for i, e := range entries {
		if e.Attention != lastGroup {
			lastGroup = e.Attention
			objs = append(objs, widget.NewLabelWithStyle(activityGroupHeading(lastGroup), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
		}
		label := fmt.Sprintf("%s %s", activityIcon(e.Attention), e.Title)
		if e.Subtitle != "" {
			label += " · " + e.Subtitle
		}
		idx := i
		btn := widget.NewButton(label, func() { _ = r.FocusEntry(idx) })
		btn.Alignment = widget.ButtonAlignLeading
		if e.Attention == activityBlocked {
			btn.Importance = widget.DangerImportance
		}
		objs = append(objs, btn)
	}
	r.actListBox.Objects = objs
	r.actListBox.Refresh()
}

func (r *LeftRailView) syncToggleButtons() {
	if r.wsBtn == nil || r.actBtn == nil {
		return
	}
	if r.Mode() == railModeActivity {
		r.wsBtn.Importance = widget.MediumImportance
		r.actBtn.Importance = widget.HighImportance
	} else {
		r.wsBtn.Importance = widget.HighImportance
		r.actBtn.Importance = widget.MediumImportance
	}
	r.wsBtn.Refresh()
	r.actBtn.Refresh()
}

func (r *LeftRailView) updateActivityBadge(blocked, total int) {
	if r.actBtn == nil {
		return
	}
	switch {
	case blocked > 0:
		r.actBtn.SetText(fmt.Sprintf("Activity (⚠ %d)", blocked))
	case total > 0:
		r.actBtn.SetText(fmt.Sprintf("Activity (%d)", total))
	default:
		r.actBtn.SetText("Activity")
	}
}

func normalizeActivityAttention(attention, state string) string {
	switch attention {
	case activityBlocked, stateWorking, activityDone:
		return attention
	}
	if state == stateRunning {
		return stateWorking
	}
	if state == stateAwaitingApproval {
		return activityBlocked
	}
	return attention
}

func activityUrgencyRank(att string) (int, bool) {
	switch att {
	case activityBlocked:
		return 0, true
	case stateWorking:
		return 1, true
	case activityDone:
		return 2, true
	default:
		return 9, false
	}
}

func activityIcon(att string) string {
	switch att {
	case activityBlocked:
		return "⚠"
	case stateWorking:
		return "●"
	case activityDone:
		return "✓"
	default:
		return "·"
	}
}

func activityGroupHeading(att string) string {
	switch att {
	case activityBlocked:
		return "⚠ Blocked — Needs Attention"
	case stateWorking:
		return "● Working"
	case activityDone:
		return "✓ Done — Unread"
	default:
		return att
	}
}
