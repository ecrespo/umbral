package fyneapp

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

const (
	paramWorktreeID     = "worktree_id"
	worktreeStateActive = "active"
	landingBannerTitle  = "Warning: landing will run files in this diff"
)

// WorktreeInfo is one entry returned by `worktree.list` (API §5.41).
type WorktreeInfo struct {
	ID       string `json:"id"`
	Branch   string `json:"branch"`
	State    string `json:"state"`
	ThreadID string `json:"thread_id"`
}

type worktreeListResponse struct {
	Items []WorktreeInfo `json:"items"`
}

// WorktreeDiff is the payload returned by `worktree.diff` and `worktree.reject_hunks`.
type WorktreeDiff struct {
	Revision string           `json:"revision"`
	Files    []DiffFile       `json:"files"`
	Warnings []LandingWarning `json:"warnings"`
}

type worktreeCard struct {
	info     WorktreeInfo
	revision string
	warnings []LandingWarning
	banner   string
	picker   *HunkPicker
	diffBox  *fyne.Container
}

// WorktreesView renders workspace worktrees with per-hunk diff review (REQ-DSK-002),
// git hook / fsmonitor landing warnings (REQ-WT-003, T-HRD-41), and Merge/Discard actions.
type WorktreesView struct {
	bridge BridgeClient
	status *StatusBar
	window fyne.Window

	mu          sync.RWMutex
	workspaceID string
	items       []WorktreeInfo
	cards       map[string]*worktreeCard
	confirmFn   func(title, msg string) bool

	content *fyne.Container
	scroll  *container.Scroll
}

// NewWorktreesView constructs the Worktrees review side-panel view over bridge.
func NewWorktreesView(bridge BridgeClient, status *StatusBar) *WorktreesView {
	content := container.NewVBox(widget.NewLabel("No worktrees."))
	return &WorktreesView{
		bridge:  bridge,
		status:  status,
		cards:   make(map[string]*worktreeCard),
		content: content,
		scroll:  container.NewVScroll(content),
	}
}

// SetWindow attaches the parent Fyne window for interactive Merge/Discard confirmation dialogs.
func (v *WorktreesView) SetWindow(w fyne.Window) {
	v.mu.Lock()
	v.window = w
	v.mu.Unlock()
}

// SetConfirm overrides interactive confirmation prompts (used by headless TDD tests).
func (v *WorktreesView) SetConfirm(fn func(title, msg string) bool) {
	v.mu.Lock()
	v.confirmFn = fn
	v.mu.Unlock()
}

// Object returns the scrollable Worktrees widget.
func (v *WorktreesView) Object() fyne.CanvasObject { return v.scroll }

// Worktrees returns the last loaded list of worktrees.
func (v *WorktreesView) Worktrees() []WorktreeInfo {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]WorktreeInfo, len(v.items))
	copy(out, v.items)
	return out
}

// Revision returns the currently loaded diff revision for worktreeID, or "".
func (v *WorktreesView) Revision(worktreeID string) string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if c := v.cards[worktreeID]; c != nil {
		return c.revision
	}
	return ""
}

// Warnings returns the current landing warnings for worktreeID.
func (v *WorktreesView) Warnings(worktreeID string) []LandingWarning {
	v.mu.RLock()
	defer v.mu.RUnlock()
	c := v.cards[worktreeID]
	if c == nil || len(c.warnings) == 0 {
		return nil
	}
	out := make([]LandingWarning, len(c.warnings))
	copy(out, c.warnings)
	return out
}

// BannerText returns the landing warning banner text rendered for worktreeID, or "".
func (v *WorktreesView) BannerText(worktreeID string) string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if c := v.cards[worktreeID]; c != nil {
		return c.banner
	}
	return ""
}

// Refresh fetches worktrees for workspaceID (or all worktrees when empty) and rebuilds cards.
func (v *WorktreesView) Refresh(workspaceID string) error {
	if v.bridge == nil {
		return nil
	}
	params := map[string]string{}
	if workspaceID != "" {
		params["workspace_id"] = workspaceID
	}
	var resp worktreeListResponse
	if err := callJSON(v.bridge, "worktree.list", params, &resp); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}

	cards := make(map[string]*worktreeCard, len(resp.Items))
	objs := make([]fyne.CanvasObject, 0, len(resp.Items)*4)
	if len(resp.Items) == 0 {
		objs = append(objs, widget.NewLabel("No worktrees."))
	}

	for _, wt := range resp.Items {
		diffBox := container.NewVBox()
		card := &worktreeCard{info: wt, diffBox: diffBox}
		cards[wt.ID] = card

		title := SanitizeLine(wt.Branch, 80)
		if title == "" {
			title = wt.ID
		}
		objs = append(objs, widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
		meta := strings.Join(nonEmpty(wt.State, wt.ThreadID), " · ")
		objs = append(objs, widget.NewLabel(meta))

		if wt.State == worktreeStateActive {
			wtID := wt.ID
			actions := container.NewHBox(
				widget.NewButton("Diff", func() { _ = v.LoadDiff(wtID) }),
				widget.NewButton("Reject unchecked", func() { _ = v.RejectUnchecked(wtID) }),
				widget.NewButton("Merge", func() { v.mergeInteractive(wtID) }),
				widget.NewButton("Discard", func() { v.discardInteractive(wtID) }),
			)
			objs = append(objs, actions, diffBox)
		}
		objs = append(objs, widget.NewSeparator())
	}

	v.mu.Lock()
	v.workspaceID = workspaceID
	v.items = resp.Items
	v.cards = cards
	v.mu.Unlock()

	v.content.Objects = objs
	v.content.Refresh()
	return nil
}

// LoadDiff calls worktree.diff for worktreeID and renders its hunks and landing warnings.
func (v *WorktreesView) LoadDiff(worktreeID string) error {
	if v.bridge == nil {
		return nil
	}
	v.mu.RLock()
	card := v.cards[worktreeID]
	v.mu.RUnlock()
	if card == nil {
		return fmt.Errorf("unknown worktree %q", worktreeID)
	}

	var diff WorktreeDiff
	if err := callJSON(v.bridge, "worktree.diff", map[string]string{paramWorktreeID: worktreeID}, &diff); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.applyDiff(card, diff)
	return nil
}

// SetHunkChecked toggles a single hunk checkbox inside worktreeID's rendered diff.
func (v *WorktreesView) SetHunkChecked(worktreeID, hunkID string, checked bool) error {
	v.mu.RLock()
	card := v.cards[worktreeID]
	v.mu.RUnlock()
	if card == nil || card.picker == nil {
		return fmt.Errorf("worktree %q has no diff loaded", worktreeID)
	}
	return card.picker.SetChecked(hunkID, checked)
}

// RejectUnchecked sends worktree.reject_hunks with the loaded revision and unchecked hunk IDs,
// updating the displayed diff, revision, and landing warnings from the response (REQ-DSK-002).
func (v *WorktreesView) RejectUnchecked(worktreeID string) error {
	v.mu.RLock()
	card := v.cards[worktreeID]
	var rev string
	var picker *HunkPicker
	if card != nil {
		rev = card.revision
		picker = card.picker
	}
	v.mu.RUnlock()

	if card == nil {
		return fmt.Errorf("unknown worktree %q", worktreeID)
	}
	if rev == "" || picker == nil {
		err := errors.New("show the diff before rejecting hunks")
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	unchecked := picker.UncheckedIDs()
	if len(unchecked) == 0 {
		err := errors.New("every hunk is checked: nothing to reject")
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}

	var updated WorktreeDiff
	if err := callJSON(v.bridge, "worktree.reject_hunks", map[string]any{
		paramWorktreeID: worktreeID,
		"revision":      rev,
		"hunk_ids":      unchecked,
	}, &updated); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.applyDiff(card, updated)
	return nil
}

// MergePrompt builds the confirmation prompt for landing worktreeID, repeating every warned
// hook or fsmonitor path from the loaded diff (REQ-WT-003, T-HRD-41).
func (v *WorktreesView) MergePrompt(worktreeID string) (string, error) {
	v.mu.RLock()
	card := v.cards[worktreeID]
	var rev string
	var info WorktreeInfo
	var warnings []LandingWarning
	if card != nil {
		rev = card.revision
		info = card.info
		warnings = append([]LandingWarning(nil), card.warnings...)
	}
	v.mu.RUnlock()

	if card == nil {
		return "", fmt.Errorf("unknown worktree %q", worktreeID)
	}
	if rev == "" {
		return "", errors.New("show the diff before merging")
	}

	name := SanitizeLine(info.Branch, 80)
	if name == "" {
		name = info.ID
	}
	prompt := fmt.Sprintf("Merge %s as shown in its diff?", name)
	if len(warnings) > 0 {
		seen := make(map[string]bool, len(warnings))
		paths := make([]string, 0, len(warnings))
		for _, w := range warnings {
			p := SanitizeLine(w.Path, 160)
			if p != "" && !seen[p] {
				seen[p] = true
				paths = append(paths, p)
			}
		}
		prompt += "\n\nWarning: landing will run " + strings.Join(paths, ", ") + "."
	}
	return prompt, nil
}

// Merge confirms landing with the user (via Confirm hook) and calls worktree.merge with the
// diff revision (REQ-WT-003, REQ-WT-004).
func (v *WorktreesView) Merge(worktreeID string) error {
	prompt, err := v.MergePrompt(worktreeID)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	rev := v.Revision(worktreeID)

	v.mu.RLock()
	confirm := v.confirmFn
	v.mu.RUnlock()
	if confirm != nil && !confirm("Merge worktree", prompt) {
		return nil
	}
	return v.doMerge(worktreeID, rev)
}

// Discard confirms disposal and calls worktree.discard with confirm=true.
func (v *WorktreesView) Discard(worktreeID string) error {
	v.mu.RLock()
	confirm := v.confirmFn
	v.mu.RUnlock()
	if confirm != nil && !confirm("Discard worktree", "Discard this worktree and its changes?") {
		return nil
	}
	return v.doDiscard(worktreeID)
}

func (v *WorktreesView) mergeInteractive(worktreeID string) {
	prompt, err := v.MergePrompt(worktreeID)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return
	}
	rev := v.Revision(worktreeID)

	v.mu.RLock()
	confirm := v.confirmFn
	win := v.window
	v.mu.RUnlock()

	if confirm != nil {
		if confirm("Merge worktree", prompt) {
			_ = v.doMerge(worktreeID, rev)
		}
		return
	}
	if win != nil {
		dialog.ShowConfirm("Merge worktree", prompt, func(ok bool) {
			if ok {
				_ = v.doMerge(worktreeID, rev)
			}
		}, win)
		return
	}
	_ = v.doMerge(worktreeID, rev)
}

func (v *WorktreesView) discardInteractive(worktreeID string) {
	const msg = "Discard this worktree and its changes?"
	v.mu.RLock()
	confirm := v.confirmFn
	win := v.window
	v.mu.RUnlock()

	if confirm != nil {
		if confirm("Discard worktree", msg) {
			_ = v.doDiscard(worktreeID)
		}
		return
	}
	if win != nil {
		dialog.ShowConfirm("Discard worktree", msg, func(ok bool) {
			if ok {
				_ = v.doDiscard(worktreeID)
			}
		}, win)
		return
	}
	_ = v.doDiscard(worktreeID)
}

func (v *WorktreesView) doMerge(worktreeID, revision string) error {
	if v.bridge == nil {
		return nil
	}
	if err := callJSON(v.bridge, "worktree.merge", map[string]string{
		paramWorktreeID: worktreeID,
		"revision":      revision,
	}, nil); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.mu.RLock()
	wsID := v.workspaceID
	v.mu.RUnlock()
	return v.Refresh(wsID)
}

func (v *WorktreesView) doDiscard(worktreeID string) error {
	if v.bridge == nil {
		return nil
	}
	if err := callJSON(v.bridge, "worktree.discard", map[string]any{
		paramWorktreeID: worktreeID,
		"confirm":       true,
	}, nil); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.mu.RLock()
	wsID := v.workspaceID
	v.mu.RUnlock()
	return v.Refresh(wsID)
}

func (v *WorktreesView) applyDiff(card *worktreeCard, diff WorktreeDiff) {
	picker := NewHunkPicker(diff.Files, diff.Warnings)
	objs := make([]fyne.CanvasObject, 0, 2+len(diff.Warnings))
	banner := formatLandingBanner(diff.Warnings)
	if banner != "" {
		bLbl := widget.NewLabelWithStyle(banner, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		bLbl.Wrapping = fyne.TextWrapWord
		objs = append(objs, bLbl)
	}
	objs = append(objs, picker.Object())

	v.mu.Lock()
	card.revision = diff.Revision
	card.warnings = append([]LandingWarning(nil), diff.Warnings...)
	card.banner = banner
	card.picker = picker
	v.mu.Unlock()

	card.diffBox.Objects = objs
	card.diffBox.Refresh()
}

func formatLandingBanner(warnings []LandingWarning) string {
	if len(warnings) == 0 {
		return ""
	}
	lines := make([]string, 0, 1+len(warnings))
	lines = append(lines, landingBannerTitle)
	for _, w := range warnings {
		msg := w.Message
		if msg == "" {
			msg = fmt.Sprintf("landing will run %s (%s=%s)", w.Path, w.Setting, w.Value)
		}
		lines = append(lines, SanitizeLine(msg, 220))
	}
	return strings.Join(lines, "\n")
}
