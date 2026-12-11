package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ecrespo/umbral/internal/bus"
	intports "github.com/ecrespo/umbral/internal/integrations/ports"
	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/store"
	wsdomain "github.com/ecrespo/umbral/internal/workspaces/domain"
)

type stubOSCPanes struct {
	panes map[string]wsdomain.Pane
}

func (s *stubOSCPanes) GetPane(_ context.Context, id string) (wsdomain.Pane, error) {
	p, ok := s.panes[id]
	if !ok {
		return wsdomain.Pane{}, wsdomain.ErrNotFound
	}
	return p, nil
}

func (s *stubOSCPanes) Snapshot(_ context.Context) (wsdomain.Snapshot, error) {
	out := wsdomain.Snapshot{
		Workspaces: []wsdomain.Workspace{{ID: "w1", RollupState: wsdomain.AttentionIdle}},
	}
	for _, p := range s.panes {
		out.Panes = append(out.Panes, p)
	}
	return out, nil
}

type stubBlockedNotifier struct {
	notices []intports.BlockedNotice
}

func (n *stubBlockedNotifier) NotifyBlocked(_ context.Context, notice intports.BlockedNotice) {
	n.notices = append(n.notices, notice)
}

func TestOSC7501UpdatesPaneAuthorityWithoutOverridingOwnAgent_REQ_INT_007(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := store.Open(ctx, store.Options{Path: filepath.Join(t.TempDir(), "umbral.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	// Seed minimal workspace/tab/panes rows so reportstore foreign keys (if any) stay valid.
	_, err = db.DB().ExecContext(ctx, `
		INSERT INTO workspaces (id, label, cwd, order_index, created_at) VALUES ('w1', 'main', '/tmp', 0, 1);
		INSERT INTO tabs (id, workspace_id, label, order_index, created_at) VALUES ('w1:t1', 'w1', 'shell', 0, 1);
		INSERT INTO panes (id, tab_id, label, cwd, order_index, created_at) VALUES
			('w1:p1', 'w1:t1', 'shell', '/tmp', 0, 1),
			('w1:p2', 'w1:t1', 'agent', '/tmp', 1, 1);
	`)
	if err != nil {
		t.Fatal(err)
	}

	b := bus.New()
	panes := &stubOSCPanes{
		panes: map[string]wsdomain.Pane{
			"w1:p1": {ID: "w1:p1", WorkspaceID: "w1", SessionID: "ses_1", AttentionState: wsdomain.AttentionIdle},
			"w1:p2": {ID: "w1:p2", WorkspaceID: "w1", SessionID: "ses_2", ThreadID: "thr_own", AttentionState: wsdomain.AttentionWorking, StateSource: wsdomain.SourceAgent},
		},
	}
	notifier := &stubBlockedNotifier{}
	var announced []string
	integ, err := newIntegrations(ctx, db, b, panes, notifier, nil, func(_ context.Context, sid string) {
		announced = append(announced, sid)
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Plain shell pane accepts OSC 7501 working report under source osc:7501.
	applyOSC7501(ctx, panes, integ, sessports.SessionProgramStatus{
		SessionID: "ses_1",
		Status:    sessdomain.ProgramStatus{State: "working", Message: "compiling", Agent: "cargo"},
	}, nil)
	var gotSource, gotState, gotMsg string
	if err := db.DB().QueryRowContext(ctx,
		`SELECT source, state, message FROM pane_state_reports WHERE pane_id = 'w1:p1'`).
		Scan(&gotSource, &gotState, &gotMsg); err != nil {
		t.Fatalf("expected osc:7501 report stored: %v", err)
	}
	if gotSource != osc7501Source || gotState != "working" || gotMsg != "compiling" {
		t.Fatalf("stored = (%q, %q, %q), want (%q, working, compiling)", gotSource, gotState, gotMsg, osc7501Source)
	}

	// 2. OSC 7501 error maps to blocked.
	applyOSC7501(ctx, panes, integ, sessports.SessionProgramStatus{
		SessionID: "ses_1",
		Status:    sessdomain.ProgramStatus{State: "error", Message: "tests failed"},
	}, nil)
	if err := db.DB().QueryRowContext(ctx,
		`SELECT state FROM pane_state_reports WHERE pane_id = 'w1:p1' AND source = ?`, osc7501Source).
		Scan(&gotState); err != nil {
		t.Fatal(err)
	}
	if gotState != "blocked" {
		t.Fatalf("error state stored as %q, want blocked", gotState)
	}

	// 3. OSC 7501 clear releases the osc:7501 authority.
	applyOSC7501(ctx, panes, integ, sessports.SessionProgramStatus{
		SessionID: "ses_1",
		Status:    sessdomain.ProgramStatus{Clear: true},
	}, nil)
	var remaining int
	if err := db.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pane_state_reports WHERE pane_id = 'w1:p1' AND source = ?`, osc7501Source).
		Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("expected osc:7501 report released, found %d rows", remaining)
	}

	// 4. Pane hosting Umbral's own agent thread MUST NOT be overridden by OSC 7501 (REQ-INT-006/007).
	applyOSC7501(ctx, panes, integ, sessports.SessionProgramStatus{
		SessionID: "ses_2",
		Status:    sessdomain.ProgramStatus{State: "idle", Message: "spoofed"},
	}, nil)
	if err := db.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pane_state_reports WHERE pane_id = 'w1:p2'`).
		Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("own-agent pane must reject osc:7501 override, found %d rows", remaining)
	}
	_ = announced
}
