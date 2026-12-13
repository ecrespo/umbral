package fyneapp

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
	deskports "github.com/ecrespo/umbral/internal/desktop/ports"
)

const (
	scopeWorkspace  = "workspace"
	scopeTab        = "tab"
	scopePane       = "pane"
	cmdTerminals    = "/terminals"
	rolePrimary     = "primary"
	paramIncMsgs    = "include_messages"
	groupKeyPinned  = "pinned"
	groupKeyToday   = "today"
	groupKeyYest    = "yesterday"
	groupKeyPrev7   = "prev7"
	groupKeyPrev30  = "prev30"
	groupKeyOlder   = "older"
	i18nGroupPinned = "threads.group_pinned"
	i18nGroupToday  = "threads.group_today"
	i18nGroupYest   = "threads.group_yesterday"
	i18nGroupPrev7  = "threads.group_prev7"
	i18nGroupPrev30 = "threads.group_prev30"
	i18nGroupOlder  = "threads.group_older"
)

// PaneOption describes one open user terminal pane across any tab of the active workspace
// for the multi-select Bind Terminals picker (DD-042, REQ-DSK-020).
type PaneOption struct {
	PaneID   string
	TabID    string
	TabLabel string
	Label    string
	CWD      string
}

// ThreadDisplayGroup is one chronological or pinned section in the Threads list (REQ-DSK-021).
type ThreadDisplayGroup struct {
	Key   string
	Label string
	Rows  []desktop.ThreadRow
}

// GroupThreadsForDisplay partitions threads into a Pinned section at the top (outside date
// grouping) followed by non-empty chronological execution-date groups (Today, Yesterday,
// Previous 7 Days, Previous 30 Days, Older), sorted newest-first within each group (REQ-DSK-021).
func GroupThreadsForDisplay(rows []desktop.ThreadRow, now time.Time, tr *Translator) []ThreadDisplayGroup {
	if tr == nil {
		tr = NewTranslator(langEN)
	}
	if now.IsZero() {
		now = time.Now()
	}
	loc := now.Location()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	yesterdayStart := todayStart.AddDate(0, 0, -1)
	prev7Start := todayStart.AddDate(0, 0, -7)
	prev30Start := todayStart.AddDate(0, 0, -30)

	buckets := map[string][]desktop.ThreadRow{
		groupKeyPinned: nil,
		groupKeyToday:  nil,
		groupKeyYest:   nil,
		groupKeyPrev7:  nil,
		groupKeyPrev30: nil,
		groupKeyOlder:  nil,
	}

	for _, r := range rows {
		if r.Pinned {
			buckets[groupKeyPinned] = append(buckets[groupKeyPinned], r)
			continue
		}
		ts := r.UpdatedAt
		if ts <= 0 {
			ts = r.CreatedAt
		}
		if ts <= 0 {
			buckets[groupKeyToday] = append(buckets[groupKeyToday], r)
			continue
		}
		t := time.UnixMilli(ts).In(loc)
		switch {
		case !t.Before(todayStart):
			buckets[groupKeyToday] = append(buckets[groupKeyToday], r)
		case !t.Before(yesterdayStart):
			buckets[groupKeyYest] = append(buckets[groupKeyYest], r)
		case !t.Before(prev7Start):
			buckets[groupKeyPrev7] = append(buckets[groupKeyPrev7], r)
		case !t.Before(prev30Start):
			buckets[groupKeyPrev30] = append(buckets[groupKeyPrev30], r)
		default:
			buckets[groupKeyOlder] = append(buckets[groupKeyOlder], r)
		}
	}

	order := []struct {
		key  string
		i18n string
	}{
		{groupKeyPinned, i18nGroupPinned},
		{groupKeyToday, i18nGroupToday},
		{groupKeyYest, i18nGroupYest},
		{groupKeyPrev7, i18nGroupPrev7},
		{groupKeyPrev30, i18nGroupPrev30},
		{groupKeyOlder, i18nGroupOlder},
	}

	out := make([]ThreadDisplayGroup, 0, len(order))
	for _, spec := range order {
		groupRows := buckets[spec.key]
		if len(groupRows) == 0 {
			continue
		}
		sort.SliceStable(groupRows, func(i, j int) bool {
			ti, tj := groupRows[i].UpdatedAt, groupRows[j].UpdatedAt
			if ti == 0 {
				ti = groupRows[i].CreatedAt
			}
			if tj == 0 {
				tj = groupRows[j].CreatedAt
			}
			if ti != tj {
				return ti > tj
			}
			return groupRows[i].ID > groupRows[j].ID
		})
		out = append(out, ThreadDisplayGroup{
			Key:   spec.key,
			Label: tr.T(spec.i18n),
			Rows:  groupRows,
		})
	}
	return out
}

func shortThreadID(id string) string {
	if len(id) <= 14 {
		return id
	}
	return id[:10] + "…" + id[len(id)-4:]
}

func (v *ThreadsView) trThread(key string) string {
	v.mu.RLock()
	tr := v.i18n
	v.mu.RUnlock()
	if tr == nil {
		return NewTranslator(langEN).T(key)
	}
	return tr.T(key)
}

// SetPaneProviders wires workspace tab/pane introspection and jump callbacks into ThreadsView (REQ-DSK-020).
func (v *ThreadsView) SetPaneProviders(
	focusedTab func() string,
	focusedPane func() string,
	listAllPanes func() []PaneOption,
	onJumpPane func(tabID, paneID string),
	onBindingsChanged func(),
) {
	v.mu.Lock()
	v.focusedTabProvider = focusedTab
	v.focusedPaneProvider = focusedPane
	v.listAllPanesProvider = listAllPanes
	v.onJumpPane = onJumpPane
	v.onBindingsChanged = onBindingsChanged
	v.mu.Unlock()
}

// ScopeFilter returns the active thread list scope filter ("workspace", "tab", or "pane").
func (v *ThreadsView) ScopeFilter() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.scopeFilter == "" {
		return scopeWorkspace
	}
	return v.scopeFilter
}

// SetScopeFilter updates the thread list scope filter and refreshes the visible threads (REQ-DSK-020).
func (v *ThreadsView) SetScopeFilter(scope string) error {
	switch scope {
	case scopeWorkspace, scopeTab, scopePane:
	default:
		scope = scopeWorkspace
	}
	v.mu.Lock()
	v.scopeFilter = scope
	wsID := v.workspaceID
	v.mu.Unlock()
	return v.Refresh(wsID)
}

// GroupedRows returns the currently loaded thread rows grouped into Pinned + execution-date sections (REQ-DSK-021).
func (v *ThreadsView) GroupedRows(now time.Time) []ThreadDisplayGroup {
	v.mu.RLock()
	rows := append([]desktop.ThreadRow(nil), v.rows...)
	tr := v.i18n
	v.mu.RUnlock()
	return GroupThreadsForDisplay(rows, now, tr)
}

// BoundPanes returns the user terminal panes currently bound to the open thread (REQ-DSK-020).
func (v *ThreadsView) BoundPanes() []desktop.BoundPaneView {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return append([]desktop.BoundPaneView(nil), v.boundPanes...)
}

// IsPaneBoundToActiveThread reports whether paneID is currently bound to the open thread.
func (v *ThreadsView) IsPaneBoundToActiveThread(paneID string) bool {
	if paneID == "" {
		return false
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.activeThreadID == "" {
		return false
	}
	for _, bp := range v.boundPanes {
		if bp.PaneID == paneID {
			return true
		}
	}
	return false
}

// TogglePinThread pins or unpins threadID via `thread.update` and refreshes the list (REQ-DSK-021).
func (v *ThreadsView) TogglePinThread(threadID string) error {
	if v.bridge == nil || threadID == "" {
		return nil
	}
	v.mu.RLock()
	currentlyPinned := false
	for _, r := range v.rows {
		if r.ID == threadID {
			currentlyPinned = r.Pinned
			break
		}
	}
	if v.activeThreadID == threadID {
		currentlyPinned = v.activeDetail.Pinned
	}
	v.mu.RUnlock()

	next := !currentlyPinned
	if err := v.bridge.SetThreadPinned(threadID, next); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.mu.Lock()
	for i := range v.rows {
		if v.rows[i].ID == threadID {
			v.rows[i].Pinned = next
		}
	}
	if v.activeThreadID == threadID {
		v.activeDetail.Pinned = next
	}
	active := v.activeThreadID
	v.mu.Unlock()
	if active == "" {
		v.renderList()
	} else {
		v.renderDetail()
	}
	return nil
}

// RenameThread updates threadID's display title via `thread.update` (REQ-DSK-021).
func (v *ThreadsView) RenameThread(threadID, title string) error {
	if v.bridge == nil || threadID == "" {
		return nil
	}
	title = strings.TrimSpace(title)
	if err := v.bridge.RenameThread(threadID, title); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.mu.Lock()
	for i := range v.rows {
		if v.rows[i].ID == threadID {
			v.rows[i].Title = title
		}
	}
	if v.activeThreadID == threadID {
		v.activeDetail.Title = title
	}
	active := v.activeThreadID
	v.mu.Unlock()
	if active == "" {
		v.renderList()
	} else {
		v.renderDetail()
	}
	return nil
}

// DeleteThread permanently deletes threadID via `thread.delete` and updates the list/detail (REQ-DSK-021).
func (v *ThreadsView) DeleteThread(threadID string) error {
	if v.bridge == nil || threadID == "" {
		return nil
	}
	if err := v.bridge.DeleteThread(threadID); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.removeThreadLocal(threadID)
	return nil
}

func (v *ThreadsView) removeThreadLocal(threadID string) {
	v.mu.Lock()
	kept := make([]desktop.ThreadRow, 0, len(v.rows))
	for _, r := range v.rows {
		if r.ID != threadID {
			kept = append(kept, r)
		}
	}
	v.rows = kept
	wasActive := v.activeThreadID == threadID
	v.mu.Unlock()
	if wasActive {
		v.detachAgentTerminal()
		v.mu.Lock()
		v.activeThreadID = ""
		v.boundPanes = nil
		v.mu.Unlock()
	}
	v.renderList()
}

// AttachPanesToActiveThread links paneIDs to the currently open thread (REQ-DSK-020).
func (v *ThreadsView) AttachPanesToActiveThread(paneIDs []string, primaryPaneID string) error {
	tid := v.ActiveThreadID()
	if v.bridge == nil || tid == "" || len(paneIDs) == 0 {
		return nil
	}
	panes, err := v.bridge.ThreadPanesAttach(tid, paneIDs, primaryPaneID)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.applyBoundPanes(tid, panes)
	return nil
}

// DetachPanesFromActiveThread unlinks paneIDs from the currently open thread (REQ-DSK-020).
func (v *ThreadsView) DetachPanesFromActiveThread(paneIDs []string) error {
	tid := v.ActiveThreadID()
	if v.bridge == nil || tid == "" || len(paneIDs) == 0 {
		return nil
	}
	panes, err := v.bridge.ThreadPanesDetach(tid, paneIDs)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.applyBoundPanes(tid, panes)
	return nil
}

// TogglePaneLinkForActiveThread toggles binding paneID to the currently open thread (REQ-DSK-020).
func (v *ThreadsView) TogglePaneLinkForActiveThread(paneID string) error {
	if paneID == "" || v.ActiveThreadID() == "" {
		return nil
	}
	if v.IsPaneBoundToActiveThread(paneID) {
		return v.DetachPanesFromActiveThread([]string{paneID})
	}
	return v.AttachPanesToActiveThread([]string{paneID}, "")
}

func (v *ThreadsView) applyBoundPanes(threadID string, panes []desktop.BoundPaneView) {
	ids := make([]string, 0, len(panes))
	for _, bp := range panes {
		ids = append(ids, bp.PaneID)
	}
	v.mu.Lock()
	if v.activeThreadID == threadID {
		v.boundPanes = append([]desktop.BoundPaneView(nil), panes...)
		v.activeDetail.BoundPaneIDs = ids
	}
	for i := range v.rows {
		if v.rows[i].ID == threadID {
			v.rows[i].BoundPaneIDs = ids
		}
	}
	cb := v.onBindingsChanged
	active := v.activeThreadID
	v.mu.Unlock()
	switch active {
	case threadID:
		v.renderDetail()
	case "":
		v.renderList()
	}
	if cb != nil {
		cb()
	}
}

func (v *ThreadsView) loadBoundPanesForThread(threadID string) {
	if v.bridge == nil || threadID == "" {
		return
	}
	panes, err := v.bridge.ThreadPanesList(threadID)
	if err != nil {
		return
	}
	v.mu.Lock()
	if v.activeThreadID == threadID {
		v.boundPanes = panes
		ids := make([]string, 0, len(panes))
		for _, bp := range panes {
			ids = append(ids, bp.PaneID)
		}
		v.activeDetail.BoundPaneIDs = ids
	}
	cb := v.onBindingsChanged
	v.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// HandleThreadUpdated processes live `thread.updated` notifications (dynamic auto-title, pin, rename, agent PTY).
func (v *ThreadsView) HandleThreadUpdated(raw json.RawMessage) {
	var p struct {
		Thread struct {
			ID             string   `json:"id"`
			Title          string   `json:"title"`
			State          string   `json:"state"`
			AttentionState string   `json:"attention_state"`
			Pinned         bool     `json:"pinned"`
			BoundPaneIDs   []string `json:"bound_pane_ids"`
			AgentSessionID *string  `json:"agent_session_id"`
			UpdatedAt      int64    `json:"updated_at"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.Thread.ID == "" {
		return
	}
	agentSID := ""
	if p.Thread.AgentSessionID != nil {
		agentSID = *p.Thread.AgentSessionID
	}
	v.mu.Lock()
	for i := range v.rows {
		if v.rows[i].ID == p.Thread.ID {
			v.rows[i].Title = p.Thread.Title
			v.rows[i].Pinned = p.Thread.Pinned
			if p.Thread.State != "" {
				v.rows[i].State = p.Thread.State
			}
			if p.Thread.AttentionState != "" {
				v.rows[i].Attention = p.Thread.AttentionState
			}
			if p.Thread.UpdatedAt > 0 {
				v.rows[i].UpdatedAt = p.Thread.UpdatedAt
			}
			if p.Thread.BoundPaneIDs != nil {
				v.rows[i].BoundPaneIDs = append([]string(nil), p.Thread.BoundPaneIDs...)
			}
			if agentSID != "" {
				v.rows[i].AgentSessionID = agentSID
			}
		}
	}
	active := v.activeThreadID
	if active == p.Thread.ID {
		v.activeDetail.Title = p.Thread.Title
		v.activeDetail.Pinned = p.Thread.Pinned
		if agentSID != "" {
			v.activeDetail.AgentSessionID = agentSID
		}
	}
	v.mu.Unlock()
	switch active {
	case p.Thread.ID:
		v.renderDetail()
	case "":
		v.renderList()
	}
}

// HandleThreadDeleted processes live `thread.deleted` notifications (REQ-ORC-007, REQ-DSK-021).
func (v *ThreadsView) HandleThreadDeleted(raw json.RawMessage) {
	var p struct {
		ThreadID string `json:"thread_id"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.ThreadID == "" {
		return
	}
	v.removeThreadLocal(p.ThreadID)
}

// HandleThreadPanesChanged processes live `thread.panes_changed` notifications (REQ-ORC-006, REQ-DSK-020).
func (v *ThreadsView) HandleThreadPanesChanged(raw json.RawMessage) {
	var p struct {
		ThreadID string   `json:"thread_id"`
		PaneIDs  []string `json:"pane_ids"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.ThreadID == "" {
		return
	}
	v.mu.Lock()
	for i := range v.rows {
		if v.rows[i].ID == p.ThreadID {
			v.rows[i].BoundPaneIDs = append([]string(nil), p.PaneIDs...)
		}
	}
	active := v.activeThreadID
	v.mu.Unlock()
	switch active {
	case p.ThreadID:
		v.loadBoundPanesForThread(p.ThreadID)
		v.renderDetail()
	case "":
		v.renderList()
	}
}

// showThreadRowMenu displays the ⋮ actions menu (Pin/Unpin, Rename, Delete) for a thread row (REQ-DSK-021).
func (v *ThreadsView) showThreadRowMenu(row desktop.ThreadRow, anchor fyne.CanvasObject) {
	v.mu.RLock()
	win := v.win
	v.mu.RUnlock()
	if win == nil {
		return
	}
	pinLabel := v.trThread("threads.pin")
	if row.Pinned {
		pinLabel = v.trThread("threads.unpin")
	}
	display := SanitizeLine(row.Title, 48)
	if display == "" {
		display = row.ID
	}
	menu := fyne.NewMenu("",
		fyne.NewMenuItem(pinLabel, func() {
			_ = v.TogglePinThread(row.ID)
		}),
		fyne.NewMenuItem(v.trThread("threads.rename"), func() {
			v.showRenameThreadDialog(row.ID, row.Title)
		}),
		fyne.NewMenuItem(v.trThread("threads.delete"), func() {
			dialog.ShowConfirm(
				v.trThread("threads.delete_title"),
				fmt.Sprintf(v.trThread("threads.delete_body"), display),
				func(ok bool) {
					if ok {
						_ = v.DeleteThread(row.ID)
					}
				},
				win,
			)
		}),
	)
	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(anchor)
	pos.Y += anchor.Size().Height
	widget.ShowPopUpMenuAtPosition(menu, win.Canvas(), pos)
}

func (v *ThreadsView) showRenameThreadDialog(threadID, currentTitle string) {
	v.mu.RLock()
	win := v.win
	v.mu.RUnlock()
	if win == nil {
		return
	}
	entry := widget.NewEntry()
	entry.SetText(currentTitle)
	d := dialog.NewForm(
		v.trThread("threads.rename_title"),
		v.trThread("settings.apply"),
		v.trThread("about.close"),
		[]*widget.FormItem{widget.NewFormItem(v.trThread("threads.rename"), entry)},
		func(ok bool) {
			if ok {
				_ = v.RenameThread(threadID, entry.Text)
			}
		},
		win,
	)
	d.Resize(fyne.NewSize(360, 150))
	d.Show()
}

// buildBoundTerminalsStrip renders clickable bound terminal chips and `+ Link Terminal` (REQ-DSK-020).
func (v *ThreadsView) buildBoundTerminalsStrip(bound []desktop.BoundPaneView) fyne.CanvasObject {
	chips := make([]fyne.CanvasObject, 0, len(bound)+1)
	for _, bp := range bound {
		paneID := bp.PaneID
		tabID := bp.TabID
		label := paneID
		if bp.Label != "" {
			label = fmt.Sprintf("%s (%s)", SanitizeLine(bp.Label, 18), paneID)
		}
		if bp.Role == rolePrimary {
			label += " ★"
		}
		jumpBtn := widget.NewButton("🖥 "+label, func() {
			v.mu.RLock()
			jump := v.onJumpPane
			v.mu.RUnlock()
			if jump != nil {
				jump(tabID, paneID)
			}
		})
		detachBtn := widget.NewButton("×", func() {
			_ = v.DetachPanesFromActiveThread([]string{paneID})
		})
		detachBtn.Importance = widget.LowImportance
		chips = append(chips, container.NewHBox(jumpBtn, detachBtn))
	}
	linkBtn := widget.NewButton(v.trThread("threads.link_terminal"), func() {
		v.showLinkTerminalsDialog()
	})
	chips = append(chips, linkBtn)
	return container.NewHScroll(container.NewHBox(chips...))
}

func (v *ThreadsView) showLinkTerminalsDialog() {
	v.mu.RLock()
	win := v.win
	listFn := v.listAllPanesProvider
	bound := append([]desktop.BoundPaneView(nil), v.boundPanes...)
	v.mu.RUnlock()
	if win == nil || listFn == nil {
		return
	}
	allPanes := listFn()
	currentlyBound := make(map[string]bool, len(bound))
	for _, bp := range bound {
		currentlyBound[bp.PaneID] = true
	}
	selected := make(map[string]bool, len(bound))
	for k, val := range currentlyBound {
		selected[k] = val
	}

	box := container.NewVBox()
	if len(allPanes) == 0 {
		box.Add(widget.NewLabel("No open terminal panes in this workspace."))
	}
	for _, opt := range allPanes {
		pid := opt.PaneID
		desc := pid
		if opt.TabLabel != "" {
			desc = opt.TabLabel + " · " + pid
		}
		if opt.Label != "" && opt.Label != pid {
			desc += " · " + SanitizeLine(opt.Label, 24)
		}
		if opt.CWD != "" {
			desc += " (" + SanitizeLine(opt.CWD, 32) + ")"
		}
		chk := widget.NewCheck(desc, nil)
		chk.SetChecked(selected[pid])
		chk.OnChanged = func(on bool) {
			selected[pid] = on
		}
		box.Add(chk)
	}
	sc := container.NewVScroll(box)
	sc.SetMinSize(fyne.NewSize(420, 220))
	d := dialog.NewCustomConfirm(
		v.trThread("threads.link_terminal"),
		v.trThread("settings.apply"),
		v.trThread("about.close"),
		sc,
		func(ok bool) {
			if !ok {
				return
			}
			var toAttach, toDetach []string
			for _, opt := range allPanes {
				was := currentlyBound[opt.PaneID]
				now := selected[opt.PaneID]
				if now && !was {
					toAttach = append(toAttach, opt.PaneID)
				} else if !now && was {
					toDetach = append(toDetach, opt.PaneID)
				}
			}
			if len(toAttach) > 0 {
				_ = v.AttachPanesToActiveThread(toAttach, "")
			}
			if len(toDetach) > 0 {
				_ = v.DetachPanesFromActiveThread(toDetach)
			}
		},
		win,
	)
	d.Show()
}

// --- Live Agent Terminal Split Viewer (DD-042, REQ-DSK-020, REQ-FTU-002) ---

// AgentTerminalVisible reports whether the live Agent Terminal split panel is currently shown.
func (v *ThreadsView) AgentTerminalVisible() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.agentTermVisible
}

// AgentTerminalSessionID returns the PTY session ID currently attached in the Agent Terminal viewer.
func (v *ThreadsView) AgentTerminalSessionID() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.agentTermSessionID
}

// ToggleAgentTerminal shows or hides the live Agent Terminal split viewer for the open thread.
func (v *ThreadsView) ToggleAgentTerminal() {
	v.mu.Lock()
	wantShow := !v.agentTermVisible
	v.agentTermVisible = wantShow
	v.agentTermDismissed = !wantShow
	v.mu.Unlock()
	if !wantShow {
		v.detachAgentTerminal()
	} else {
		v.ensureAgentTerminalAttached()
	}
	v.renderDetail()
}

// TakeOverActiveThread hands interactive keyboard control of the agent's PTY to the user (REQ-FTU-002).
func (v *ThreadsView) TakeOverActiveThread() error {
	tid := v.ActiveThreadID()
	if v.bridge == nil || tid == "" {
		return nil
	}
	if err := v.bridge.TakeOverThread(tid); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.mu.Lock()
	v.agentTermTakenOver = true
	v.mu.Unlock()
	v.renderDetail()
	return nil
}

// HandBackActiveThread returns PTY control back to the agent (REQ-FTU-002).
func (v *ThreadsView) HandBackActiveThread() error {
	tid := v.ActiveThreadID()
	if v.bridge == nil || tid == "" {
		return nil
	}
	if err := v.bridge.HandBackThread(tid); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.mu.Lock()
	v.agentTermTakenOver = false
	v.mu.Unlock()
	v.renderDetail()
	return nil
}

// HandleFrame routes live VT frames for the open thread's Agent PTY into the split terminal viewer.
func (v *ThreadsView) HandleFrame(sessionID string, frame deskports.Frame) bool {
	v.mu.RLock()
	sid := v.agentTermSessionID
	term := v.agentTerm
	v.mu.RUnlock()
	if sid == "" || sid != sessionID || term == nil {
		return false
	}
	term.SetFrame(frame)
	return true
}

func (v *ThreadsView) ensureAgentTerminalAttached() {
	v.mu.Lock()
	sid := v.activeDetail.AgentSessionID
	prevSID := v.agentTermSessionID
	if sid == "" {
		v.mu.Unlock()
		return
	}
	if sid == prevSID && v.agentTerm != nil {
		v.mu.Unlock()
		return
	}
	oldSID := prevSID
	term := NewTerminal(TerminalConfig{
		SessionID: sid,
		OnInput: func(s, data string) {
			v.mu.RLock()
			taken := v.agentTermTakenOver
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
	})
	v.agentTerm = term
	v.agentTermSessionID = sid
	v.mu.Unlock()

	if oldSID != "" && oldSID != sid && v.bridge != nil {
		_ = v.bridge.Detach(oldSID)
	}
	if v.bridge != nil {
		_ = v.bridge.Attach(sid, defaultAttachCols, 12)
	}
}

func (v *ThreadsView) detachAgentTerminal() {
	v.mu.Lock()
	sid := v.agentTermSessionID
	v.agentTermSessionID = ""
	v.agentTerm = nil
	v.agentTermTakenOver = false
	v.mu.Unlock()
	if sid != "" && v.bridge != nil {
		_ = v.bridge.Detach(sid)
	}
}

func (v *ThreadsView) refreshAgentSessionForActiveThread() {
	tid := v.ActiveThreadID()
	if tid == "" || v.bridge == nil {
		return
	}
	var resp threadGetResponse
	if err := callJSON(v.bridge, "thread.get", map[string]any{paramThreadID: tid, paramIncMsgs: false}, &resp); err != nil {
		return
	}
	if resp.AgentSessionID == "" {
		return
	}
	v.mu.Lock()
	if v.activeThreadID == tid {
		v.activeDetail.AgentSessionID = resp.AgentSessionID
		if !v.agentTermDismissed {
			v.agentTermVisible = true
		}
	}
	show := v.agentTermVisible
	v.mu.Unlock()
	if show {
		v.ensureAgentTerminalAttached()
	}
}

func (v *ThreadsView) buildAgentTerminalPanel() fyne.CanvasObject {
	v.mu.RLock()
	visible := v.agentTermVisible
	sid := v.activeDetail.AgentSessionID
	taken := v.agentTermTakenOver
	term := v.agentTerm
	v.mu.RUnlock()
	if !visible {
		return nil
	}
	statusText := "🖥 " + v.trThread("threads.agent_terminal") + " · Read-Only"
	var ctrlBtn *widget.Button
	if taken {
		statusText = "🖥 " + v.trThread("threads.agent_terminal") + " · Taken Over"
		ctrlBtn = widget.NewButton(v.trThread("threads.hand_back"), func() {
			_ = v.HandBackActiveThread()
		})
	} else {
		ctrlBtn = widget.NewButton(v.trThread("threads.take_over"), func() {
			_ = v.TakeOverActiveThread()
		})
	}
	hideBtn := widget.NewButton("×", func() {
		v.ToggleAgentTerminal()
	})
	hideBtn.Importance = widget.LowImportance
	hdr := container.NewBorder(nil, nil, nil, container.NewHBox(ctrlBtn, hideBtn), widget.NewLabelWithStyle(statusText, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))

	var body fyne.CanvasObject
	if sid != "" && term != nil {
		body = term
	} else {
		body = container.NewCenter(widget.NewLabel("Agent terminal starts automatically when the agent executes a command."))
	}
	return container.NewBorder(container.NewVBox(widget.NewSeparator(), hdr), nil, nil, nil, body)
}
