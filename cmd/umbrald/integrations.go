package main

import (
	"context"
	"errors"
	"log/slog"

	agentsports "github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/integrations"
	"github.com/ecrespo/umbral/internal/integrations/adapters/reportstore"
	intdomain "github.com/ecrespo/umbral/internal/integrations/domain"
	intports "github.com/ecrespo/umbral/internal/integrations/ports"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/store"
)

// osc7501Source is the integration source name used for native OSC 7501 Program Status
// reports emitted by processes inside managed PTYs (REQ-INT-007, DD-035).
const osc7501Source = "osc:7501"

// stateEvents are the events after which a pane's effective state may have moved without a
// report: Umbral's own detection (DD-012). Every one is published after its row is written
// (DD-007), so the refresh they trigger reads the new state.
var stateEvents = []bus.Kind{
	sessports.KindBlockStarted,
	sessports.KindBlockUpdated,
	sessports.KindBlockClosed,
	sessports.KindSessionIntegration,
	sessports.KindSessionExited,
	agentsports.KindAttentionChanged,
}

// newIntegrations builds the integration surface (T-F1-25) over the workspace tree, which
// resolves each pane's state, and starts following the events of the authorities it may not
// import. It refreshes once before returning, so what it remembers as told starts as the
// tree restored, before any client connects.
func newIntegrations(
	ctx context.Context,
	db *store.Store,
	b *bus.Bus,
	panes intports.Panes,
	notifier intports.Notifier,
	rateLimited func(),
	announceSession func(context.Context, string),
	logger *slog.Logger,
) (*integrations.Service, error) {
	reports, err := reportstore.New(db)
	if err != nil {
		return nil, err
	}
	service, err := integrations.New(integrations.Config{
		Store: reports, Metadata: reports, Panes: panes, Notifier: notifier, Bus: b, Logger: logger,
		RateLimited: rateLimited,
	})
	if err != nil {
		return nil, err
	}
	sub := b.SubscribeBuffered(bus.DefaultBuffer, stateEvents...)
	if err := service.Refresh(ctx); err != nil {
		sub.Close()
		return nil, err
	}
	go func() {
		defer sub.Close()
		service.Follow(ctx, sub)
	}()

	oscSub := b.SubscribeBuffered(bus.DefaultBuffer, sessports.KindSessionProgramStatus, sessports.KindSessionProgress)
	go func() {
		defer oscSub.Close()
		followOSCStatus(ctx, oscSub, panes, service, announceSession, logger)
	}()
	return service, nil
}

// followOSCStatus translates native PTY OSC 7501 program status events into `osc:7501`
// integration reports (REQ-INT-007) and triggers `pane.updated` for OSC 9;4 progress
// updates (REQ-INT-008).
func followOSCStatus(
	ctx context.Context,
	sub *bus.Subscription,
	panes intports.Panes,
	integ *integrations.Service,
	announceSession func(context.Context, string),
	logger *slog.Logger,
) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-sub.C():
			if !ok {
				return
			}
			switch e := ev.(type) {
			case sessports.SessionProgramStatus:
				applyOSC7501(ctx, panes, integ, e, logger)
			case sessports.SessionProgress:
				if announceSession != nil {
					announceSession(ctx, e.SessionID)
				}
			}
		}
	}
}

func applyOSC7501(
	ctx context.Context,
	panes intports.Panes,
	integ *integrations.Service,
	ev sessports.SessionProgramStatus,
	logger *slog.Logger,
) {
	paneID := findPaneBySession(ctx, panes, ev.SessionID)
	if paneID == "" {
		return
	}
	if ev.Status.Clear {
		if err := integ.ReleaseState(ctx, paneID, osc7501Source); err != nil && logger != nil && ctx.Err() == nil {
			logger.Warn("osc7501: release state failed", slog.String("pane_id", paneID), slog.Any("error", err))
		}
		return
	}
	state, ok := mapOSC7501State(ev.Status.State)
	if !ok {
		return
	}
	err := integ.ReportState(ctx, intdomain.Report{
		PaneID:  paneID,
		Source:  osc7501Source,
		Agent:   ev.Status.Agent,
		State:   state,
		Message: ev.Status.Message,
	})
	// REQ-INT-006 / REQ-INT-007: Umbral's own agent owns thread panes; never override it.
	if err != nil && !errors.Is(err, intdomain.ErrPermissionDenied) && logger != nil && ctx.Err() == nil {
		logger.Warn("osc7501: report state failed", slog.String("pane_id", paneID), slog.Any("error", err))
	}
}

func mapOSC7501State(raw string) (intdomain.State, bool) {
	switch raw {
	case "idle":
		return intdomain.StateIdle, true
	case "working":
		return intdomain.StateWorking, true
	case "blocked", "error":
		return intdomain.StateBlocked, true
	case "done":
		return intdomain.StateDone, true
	default:
		return "", false
	}
}

func findPaneBySession(ctx context.Context, panes intports.Panes, sessionID string) string {
	if panes == nil || sessionID == "" {
		return ""
	}
	snap, err := panes.Snapshot(ctx)
	if err != nil {
		return ""
	}
	for _, p := range snap.Panes {
		if p.SessionID == sessionID && p.ClosedAt == nil {
			return p.ID
		}
	}
	return ""
}
