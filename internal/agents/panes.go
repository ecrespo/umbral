package agents

import (
	"context"
	"fmt"
	"strings"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
)

var _ ports.ThreadPaneOps = (*Runtime)(nil)

func (r *Runtime) paneStore() (ports.ThreadPaneStore, error) {
	ps, ok := r.cfg.Store.(ports.ThreadPaneStore)
	if !ok {
		return nil, fmt.Errorf("%w: thread pane bindings are not supported by this store", domain.ErrValidation)
	}
	return ps, nil
}

// ListBoundPanes returns all open user terminal panes linked to threadID (DD-042, REQ-ORC-006).
func (r *Runtime) ListBoundPanes(ctx context.Context, threadID string) ([]domain.BoundPane, error) {
	ps, err := r.paneStore()
	if err != nil {
		return nil, err
	}
	return ps.ListBoundPanes(ctx, threadID)
}

// AttachPanes links one or more open terminal panes to threadID and emits `thread.panes_changed` (REQ-ORC-006).
func (r *Runtime) AttachPanes(ctx context.Context, threadID string, paneIDs []string, primaryPaneID string) ([]domain.BoundPane, error) {
	ps, err := r.paneStore()
	if err != nil {
		return nil, err
	}
	panes, err := ps.AttachPanes(ctx, threadID, paneIDs, primaryPaneID, r.now())
	if err != nil {
		return nil, err
	}
	r.publishBoundPanes(threadID, panes)
	return panes, nil
}

// DetachPanes unlinks one or more terminal panes from threadID and emits `thread.panes_changed` (REQ-ORC-006).
func (r *Runtime) DetachPanes(ctx context.Context, threadID string, paneIDs []string) ([]domain.BoundPane, error) {
	ps, err := r.paneStore()
	if err != nil {
		return nil, err
	}
	panes, err := ps.DetachPanes(ctx, threadID, paneIDs)
	if err != nil {
		return nil, err
	}
	r.publishBoundPanes(threadID, panes)
	return panes, nil
}

// RebindMovedPane updates `thread_panes` rows when a pane moves and gets a new structural ID (REQ-WS-007, REQ-ORC-006).
func (r *Runtime) RebindMovedPane(ctx context.Context, oldPaneID, newPaneID string) {
	ps, ok := r.cfg.Store.(ports.ThreadPaneStore)
	if !ok {
		return
	}
	affected, err := ps.RebindPane(ctx, oldPaneID, newPaneID)
	if err != nil {
		return
	}
	for _, tid := range affected {
		if panes, lerr := ps.ListBoundPanes(ctx, tid); lerr == nil {
			r.publishBoundPanes(tid, panes)
		}
	}
}

// PurgeClosedPane cleans up `thread_panes` rows when a pane is soft-closed and notifies clients.
func (r *Runtime) PurgeClosedPane(ctx context.Context, paneID string) {
	type purger interface {
		PurgeClosedPane(ctx context.Context, paneID string) ([]string, error)
	}
	p, ok := r.cfg.Store.(purger)
	if !ok {
		return
	}
	affected, err := p.PurgeClosedPane(ctx, paneID)
	if err != nil {
		return
	}
	ps, ok := r.cfg.Store.(ports.ThreadPaneStore)
	if !ok {
		return
	}
	for _, tid := range affected {
		if panes, lerr := ps.ListBoundPanes(ctx, tid); lerr == nil {
			r.publishBoundPanes(tid, panes)
		}
	}
}

// ListThreadsFiltered lists non-ephemeral threads filtered by optional workspace, tab, or bound pane (REQ-ORC-006).
func (r *Runtime) ListThreadsFiltered(ctx context.Context, workspaceID, tabID, paneID string) ([]domain.Thread, error) {
	if strings.TrimSpace(workspaceID) == "" && strings.TrimSpace(tabID) == "" && strings.TrimSpace(paneID) == "" {
		return r.List(ctx)
	}
	ps, err := r.paneStore()
	if err != nil {
		return r.List(ctx)
	}
	threads, err := ps.ThreadsFiltered(ctx, workspaceID, tabID, paneID)
	for i := range threads {
		threads[i] = r.withStall(threads[i])
	}
	return threads, err
}

// DeleteThread safely deletes a non-running thread and emits `thread.deleted` (REQ-ORC-007).
func (r *Runtime) DeleteThread(ctx context.Context, threadID string) (bool, error) {
	ps, err := r.paneStore()
	if err != nil {
		return false, err
	}
	lock := r.threadLock(threadID)
	lock.Lock()
	defer lock.Unlock()

	if err := ps.DeleteThreadCascade(ctx, threadID); err != nil {
		return false, err
	}
	r.cleanupThreadArtifactsDir(threadID)
	r.publish(ports.ThreadDeleted{ThreadID: threadID})
	return true, nil
}

func (r *Runtime) publishBoundPanes(threadID string, panes []domain.BoundPane) {
	ids := make([]string, 0, len(panes))
	for _, bp := range panes {
		ids = append(ids, bp.PaneID)
	}
	r.publish(ports.ThreadPanesChanged{ThreadID: threadID, PaneIDs: ids})
}

func (r *Runtime) maybeAutoTitle(ctx context.Context, thread *domain.Thread, prompt string) {
	if strings.TrimSpace(thread.Title) != "" {
		return
	}
	ps, ok := r.cfg.Store.(ports.ThreadPaneStore)
	if !ok {
		return
	}
	title := domain.DeriveAutoTitle(prompt)
	if title == "" {
		return
	}
	changed, err := ps.SetTitleIfEmpty(ctx, thread.ID, title, r.now())
	if err != nil || !changed {
		return
	}
	thread.Title = title
	if updated, err := r.cfg.Store.Thread(ctx, thread.ID); err == nil {
		r.publish(ports.ThreadUpdated{Thread: updated})
	} else {
		r.publish(ports.ThreadUpdated{Thread: *thread})
	}
}
