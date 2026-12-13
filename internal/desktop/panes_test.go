package desktop

import (
	"context"
	"encoding/json"
	"testing"
)

func TestThreadRowIncludesBindingAndPinMetadata_REQ_ORC_006(t *testing.T) {
	t.Parallel()
	ws := "w1"
	agentSid := "ses_agent_1"
	rows := threadRows(
		[]snapshotThread{
			{
				ID:             "thr_1",
				WorkspaceID:    &ws,
				Title:          "Fix tabs",
				State:          "idle",
				Attention:      "idle",
				Mode:           "normal",
				Pinned:         true,
				BoundPaneIDs:   []string{"w1:p1", "w1:p2"},
				AgentSessionID: &agentSid,
				CreatedAt:      1000,
				UpdatedAt:      2000,
			},
		},
		[]pendingApproval{{ThreadID: "thr_1"}},
		"w1",
	)
	if len(rows) != 1 {
		t.Fatalf("rows len = %d, want 1", len(rows))
	}
	got := rows[0]
	if !got.Pinned || len(got.BoundPaneIDs) != 2 || got.AgentSessionID != "ses_agent_1" || got.UpdatedAt != 2000 || got.Pending != 1 {
		t.Fatalf("unexpected row = %+v", got)
	}
}

func TestBoundPaneViewJSONRoundTrip_REQ_ORC_006(t *testing.T) {
	t.Parallel()
	raw := `{"pane_id":"w1:p2","tab_id":"w1:t1","workspace_id":"w1","session_id":"ses_2","label":"logs","cwd":"/tmp","role":"primary","attention_state":"idle","created_at":42}`
	var bp BoundPaneView
	if err := json.Unmarshal([]byte(raw), &bp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if bp.PaneID != "w1:p2" || bp.Role != "primary" || bp.SessionID != "ses_2" {
		t.Fatalf("bp = %+v", bp)
	}
	_ = context.Background()
}
