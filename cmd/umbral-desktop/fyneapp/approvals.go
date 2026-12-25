package fyneapp

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

type approvalItem struct {
	ID              string     `json:"id"`
	ThreadID        string     `json:"thread_id"`
	Tool            string     `json:"tool"`
	Risk            string     `json:"risk"`
	Reason          string     `json:"reason"`
	Summary         string     `json:"summary"`
	Diff            string     `json:"diff"`
	HunksSelectable bool       `json:"hunks_selectable"`
	Hunks           []DiffFile `json:"hunks"`
}

type approvalListResponse struct {
	Items []approvalItem `json:"items"`
}

type approvalCard struct {
	item   approvalItem
	picker *HunkPicker
}

// ApprovalsView renders pending approval requests with per-hunk selection (REQ-DSK-002).
type ApprovalsView struct {
	bridge BridgeClient
	status *StatusBar

	mu      sync.RWMutex
	cards   map[string]*approvalCard
	order   []string
	onBadge func(count int)

	content *fyne.Container
	scroll  *container.Scroll
}

// NewApprovalsView constructs the Approvals side-panel view over bridge.
func NewApprovalsView(bridge BridgeClient, status *StatusBar) *ApprovalsView {
	content := container.NewVBox(widget.NewLabel("Nothing waits for you."))
	return &ApprovalsView{
		bridge:  bridge,
		status:  status,
		cards:   make(map[string]*approvalCard),
		content: content,
		scroll:  container.NewVScroll(content),
	}
}

// SetOnBadge registers a callback notified whenever the pending approvals count changes.
func (v *ApprovalsView) SetOnBadge(fn func(count int)) {
	v.mu.Lock()
	v.onBadge = fn
	v.mu.Unlock()
}

// Object returns the scrollable Approvals widget.
func (v *ApprovalsView) Object() fyne.CanvasObject { return v.scroll }

// PendingCount returns the number of currently pending approvals.
func (v *ApprovalsView) PendingCount() int {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return len(v.order)
}

// Refresh loads pending approvals from approval.list and rebuilds their cards.
func (v *ApprovalsView) Refresh() error {
	if v.bridge == nil {
		return nil
	}
	var resp approvalListResponse
	if err := callJSON(v.bridge, "approval.list", nil, &resp); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}

	cards := make(map[string]*approvalCard, len(resp.Items))
	order := make([]string, 0, len(resp.Items))
	objs := make([]fyne.CanvasObject, 0, len(resp.Items)*5)

	if len(resp.Items) == 0 {
		objs = append(objs, widget.NewLabel("Nothing waits for you."))
	}

	for _, it := range resp.Items {
		card := &approvalCard{item: it}
		if it.HunksSelectable && len(it.Hunks) > 0 {
			card.picker = NewHunkPicker(it.Hunks, nil)
		}
		cards[it.ID] = card
		order = append(order, it.ID)

		title := fmt.Sprintf("%s · %s", SanitizeLine(it.Tool, 64), SanitizeLine(it.Risk, 32))
		objs = append(objs, widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
		if it.Reason != "" {
			r := widget.NewLabel(SanitizeLine(it.Reason, 200))
			r.Wrapping = fyne.TextWrapWord
			objs = append(objs, r)
		}
		if it.Summary != "" {
			s := widget.NewLabelWithStyle(SanitizeMultiline(it.Summary), fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
			s.Wrapping = fyne.TextWrapWord
			objs = append(objs, s)
		}
		if card.picker != nil {
			objs = append(objs, card.picker.Object())
		} else if it.Diff != "" {
			d := widget.NewLabelWithStyle(SanitizeMultiline(it.Diff), fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
			d.Wrapping = fyne.TextWrapWord
			objs = append(objs, d)
		}

		aprID := it.ID
		actionBtns := []fyne.CanvasObject{
			widget.NewButton("Approve once", func() { _ = v.ApproveOnce(aprID) }),
		}
		if it.Risk == "Exec" {
			if it.Reason != "destructive" && !strings.HasPrefix(it.Reason, "[SSH:") && !strings.HasPrefix(it.Summary, "[SSH:") && !desktop.IsDeleteExecCommand(it.Summary) {
				if prefix := desktop.SafeExecApprovalPrefix(it.Summary); prefix != "" {
					p := prefix
					actionBtns = append(actionBtns, widget.NewButton(fmt.Sprintf("Approve %q for thread", p), func() {
						_ = v.ApproveForThreadPrefix(aprID, p)
					}))
				} else {
					actionBtns = append(actionBtns, widget.NewButton("Approve for thread", func() { _ = v.ApproveForThread(aprID) }))
				}
			}
		} else {
			actionBtns = append(actionBtns, widget.NewButton("Approve for thread", func() { _ = v.ApproveForThread(aprID) }))
		}
		actionBtns = append(actionBtns, widget.NewButton("Deny", func() { _ = v.Deny(aprID) }))
		actions := container.NewHBox(actionBtns...)
		objs = append(objs, actions, widget.NewSeparator())
	}

	v.mu.Lock()
	v.cards = cards
	v.order = order
	onBadge := v.onBadge
	v.mu.Unlock()

	if onBadge != nil {
		onBadge(len(order))
	}
	v.content.Objects = objs
	v.content.Refresh()
	return nil
}

// SetHunkChecked toggles a single hunk checkbox inside approvalID.
func (v *ApprovalsView) SetHunkChecked(approvalID, hunkID string, checked bool) error {
	v.mu.RLock()
	card := v.cards[approvalID]
	v.mu.RUnlock()
	if card == nil || card.picker == nil {
		return fmt.Errorf("approval %q has no selectable hunks", approvalID)
	}
	return card.picker.SetChecked(hunkID, checked)
}

// ApproveOnce responds with decision="approve", scope="once". When a subset of selectable hunks
// is checked, it passes the checked hunk IDs; zero checked hunks is refused locally (REQ-DSK-002).
func (v *ApprovalsView) ApproveOnce(approvalID string) error {
	v.mu.RLock()
	card := v.cards[approvalID]
	v.mu.RUnlock()
	if card == nil {
		return fmt.Errorf("unknown approval %q", approvalID)
	}
	var hunks []string
	if card.picker != nil {
		chosen := card.picker.CheckedIDs()
		if len(chosen) == 0 {
			err := errors.New("no hunk is checked: deny the call instead")
			if v.status != nil {
				v.status.ShowError(err)
			}
			return err
		}
		if len(chosen) < card.picker.Total() {
			hunks = chosen
		}
	}
	return v.respond(approvalID, "approve", "once", hunks, "")
}

// ApproveForThread responds with decision="approve", scope="thread". Remembered rules approve
// whole calls only, so any unchecked hunk is refused locally (REQ-DSK-002).
func (v *ApprovalsView) ApproveForThread(approvalID string) error {
	v.mu.RLock()
	card := v.cards[approvalID]
	v.mu.RUnlock()
	if card == nil {
		return fmt.Errorf("unknown approval %q", approvalID)
	}
	if card.picker != nil && len(card.picker.CheckedIDs()) < card.picker.Total() {
		err := errors.New("a rule approves a whole call: check every hunk, or approve once")
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	return v.respond(approvalID, "approve", "thread", nil, "")
}

// ApproveForThreadPrefix responds with decision="approve", scope="thread", and a validated
// `<binary> *` prefix pattern for non-delete Exec commands (API §5.25).
func (v *ApprovalsView) ApproveForThreadPrefix(approvalID, pattern string) error {
	return v.respond(approvalID, "approve", "thread", nil, pattern)
}

// Deny responds with decision="deny", scope="once".
func (v *ApprovalsView) Deny(approvalID string) error {
	v.mu.RLock()
	card := v.cards[approvalID]
	v.mu.RUnlock()
	if card == nil {
		return fmt.Errorf("unknown approval %q", approvalID)
	}
	return v.respond(approvalID, "deny", "once", nil, "")
}

func (v *ApprovalsView) respond(approvalID, decision, scope string, hunks []string, pattern string) error {
	if v.bridge == nil {
		return nil
	}
	params := map[string]any{
		"approval_id": approvalID,
		"decision":    decision,
		"scope":       scope,
	}
	if len(hunks) > 0 {
		params["hunks"] = hunks
	}
	if p := strings.TrimSpace(pattern); p != "" {
		params["pattern"] = p
	}
	if err := callJSON(v.bridge, "approval.respond", params, nil); err != nil {
		if isStaleApprovalError(err) {
			if v.status != nil {
				v.status.ClearError()
				v.status.SetStatus("Approval already expired or resolved — refreshed")
			}
			return v.Refresh()
		}
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	if v.status != nil {
		v.status.ClearError()
	}
	return v.Refresh()
}
