package fyneapp_test

import (
	"encoding/json"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestThreadsViewTracksWorkspaceAttention_REQ_ORC_003(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	fb := newFakeBridge()
	fb.threadsFn = func(wsID string) ([]desktop.ThreadRow, error) {
		if wsID != "w1" {
			return nil, nil
		}
		return []desktop.ThreadRow{
			{
				ID:         "thr_1",
				Title:      "Refactor parser",
				State:      "awaiting_approval",
				Attention:  "blocked",
				Mode:       "full-auto",
				WorktreeID: "wtr_1",
				Queued:     true,
				Pending:    2,
			},
			{
				ID:        "thr_2",
				Title:     "Explain error",
				State:     "idle",
				Attention: "idle",
				Mode:      "ask",
			},
		}, nil
	}

	var focusedPayloads []string
	var sentClientMsgID string
	fb.handlers["thread.get"] = func(params json.RawMessage) (json.RawMessage, error) {
		var req struct {
			Cursor string `json:"cursor"`
		}
		_ = json.Unmarshal(params, &req)
		if req.Cursor == "" {
			return json.RawMessage(`{
				"id":"thr_1","title":"Refactor parser","state":"running","attention_state":"working",
				"mode":"full-auto","sandbox":"confined",
				"messages":[{"role":"user","content":"page1"}],
				"next_cursor":"cur_2"
			}`), nil
		}
		return json.RawMessage(`{
			"id":"thr_1","title":"Refactor parser","state":"running","attention_state":"working",
			"mode":"full-auto","sandbox":"confined",
			"messages":[{"role":"assistant","content":[{"text":"page2"}]}],
			"next_cursor":null
		}`), nil
	}
	fb.handlers["thread.focus"] = func(params json.RawMessage) (json.RawMessage, error) {
		focusedPayloads = append(focusedPayloads, string(params))
		return json.RawMessage(`{}`), nil
	}
	fb.handlers["thread.send"] = func(params json.RawMessage) (json.RawMessage, error) {
		var req struct {
			ThreadID    string `json:"thread_id"`
			Text        string `json:"text"`
			ClientMsgID string `json:"client_msg_id"`
		}
		_ = json.Unmarshal(params, &req)
		if req.ThreadID != "thr_1" || req.Text != "run tests" {
			t.Errorf("unexpected thread.send params: %+v", req)
		}
		sentClientMsgID = req.ClientMsgID
		return json.RawMessage(`{"turn_id":"trn_1"}`), nil
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(fb, sb)
	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("Refresh(w1) error: %v", err)
	}

	rows := tv.Rows()
	if len(rows) != 2 {
		t.Fatalf("Rows() len = %d, want 2", len(rows))
	}
	summary := fyneapp.FormatThreadMeta(rows[0])
	for _, want := range []string{"blocked", "queued", "wtr_1", "2 approvals", "full-auto"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("FormatThreadMeta(rows[0]) = %q, missing %q", summary, want)
		}
	}

	// OpenThread follows pagination cursor, focuses the thread, and builds confinement disclosure.
	if err := tv.OpenThread("thr_1"); err != nil {
		t.Fatalf("OpenThread(thr_1) error: %v", err)
	}
	if tv.ActiveThreadID() != "thr_1" {
		t.Fatalf("ActiveThreadID() = %q, want thr_1", tv.ActiveThreadID())
	}
	msgs := tv.Messages()
	if len(msgs) != 2 || msgs[0].Text != "page1" || msgs[1].Text != "page2" {
		t.Fatalf("Messages() = %+v, want page1 + page2 across 2 pages", msgs)
	}
	if !strings.Contains(tv.ConfinementNotice(), "The kernel confines its shell") {
		t.Fatalf("ConfinementNotice() = %q, want full-auto confined notice (REQ-SBX-006)", tv.ConfinementNotice())
	}

	// Verify all four sandbox/egress disclosure variants (REQ-SBX-003, REQ-SBX-006).
	if got := fyneapp.BuildConfinementNotice(fyneapp.ThreadDetail{Sandbox: "unconfined"}); !strings.Contains(got, "unconfined") {
		t.Fatalf("full-auto unconfined notice = %q", got)
	}
	if got := fyneapp.BuildConfinementNotice(fyneapp.ThreadDetail{Agent: "opencode", EgressVisibility: "confined"}); !strings.Contains(got, "behind Umbral's relay") {
		t.Fatalf("relay confined notice = %q", got)
	}
	if got := fyneapp.BuildConfinementNotice(fyneapp.ThreadDetail{Agent: "opencode", EgressVisibility: "unobserved", Sandbox: "unconfined"}); !strings.Contains(got, "runs unconfined") {
		t.Fatalf("hosted unconfined notice = %q", got)
	}

	// SendPrompt generates a 26-char client_msg_id; Cancel calls thread.cancel; LeaveThread unfocuses.
	if err := tv.SendPrompt("run tests"); err != nil {
		t.Fatalf("SendPrompt() error: %v", err)
	}
	if len(sentClientMsgID) != 26 {
		t.Fatalf("client_msg_id = %q (len %d), want 26-char ULID", sentClientMsgID, len(sentClientMsgID))
	}
	if err := tv.Cancel(); err != nil {
		t.Fatalf("Cancel() error: %v", err)
	}
	if fb.callCount("thread.cancel") != 1 {
		t.Fatalf("thread.cancel calls = %d, want 1", fb.callCount("thread.cancel"))
	}

	tv.LeaveThread()
	if tv.ActiveThreadID() != "" {
		t.Fatalf("ActiveThreadID() after LeaveThread = %q, want empty", tv.ActiveThreadID())
	}
	if len(focusedPayloads) != 2 || !strings.Contains(focusedPayloads[0], `"thr_1"`) || !strings.Contains(focusedPayloads[1], `null`) {
		t.Fatalf("thread.focus payloads = %v, want focus thr_1 then focus null", focusedPayloads)
	}
}

func TestApprovalHunkSelection_REQ_DSK_002(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	var responses []map[string]any
	fb := newFakeBridge()
	fb.handlers["approval.list"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"items":[{
			"id":"apr_1",
			"tool":"edit_file",
			"risk":"WriteFS",
			"reason":"edit main.go",
			"summary":"apply 3 hunks",
			"hunks_selectable":true,
			"hunks":[{
				"path":"main.go",
				"status":"M",
				"hunks":[
					{"id":"h1","header":"@@ -1,2 +1,2 @@","lines":["-a","+b"]},
					{"id":"h2","header":"@@ -10,2 +10,2 @@","lines":["-c","+d"]},
					{"id":"h3","header":"@@ -20,2 +20,2 @@","lines":["-e","+f"]}
				]
			}]
		}]}`), nil
	}
	fb.handlers["approval.respond"] = func(params json.RawMessage) (json.RawMessage, error) {
		var m map[string]any
		_ = json.Unmarshal(params, &m)
		responses = append(responses, m)
		return json.RawMessage(`{}`), nil
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	av := fyneapp.NewApprovalsView(fb, sb)
	if err := av.Refresh(); err != nil {
		t.Fatalf("ApprovalsView.Refresh() error: %v", err)
	}
	if av.PendingCount() != 1 {
		t.Fatalf("PendingCount() = %d, want 1", av.PendingCount())
	}

	// Uncheck h2: ApproveForThread MUST refuse without calling approval.respond.
	if err := av.SetHunkChecked("apr_1", "h2", false); err != nil {
		t.Fatalf("SetHunkChecked(h2, false) error: %v", err)
	}
	if err := av.ApproveForThread("apr_1"); err == nil {
		t.Fatal("ApproveForThread with unchecked hunk should return an error")
	}
	if len(responses) != 0 {
		t.Fatalf("expected 0 approval.respond calls after partial ApproveForThread refusal, got %d", len(responses))
	}

	// ApproveOnce with h1+h3 checked MUST send hunks: ["h1", "h3"].
	if err := av.ApproveOnce("apr_1"); err != nil {
		t.Fatalf("ApproveOnce with subset error: %v", err)
	}
	if len(responses) != 1 {
		t.Fatalf("approval.respond count = %d, want 1", len(responses))
	}
	got := responses[0]
	if got["decision"] != "approve" || got["scope"] != "once" {
		t.Fatalf("partial approve payload = %#v", got)
	}
	rawHunks, _ := json.Marshal(got["hunks"])
	if string(rawHunks) != `["h1","h3"]` {
		t.Fatalf("partial approve hunks = %s, want [\"h1\",\"h3\"]", rawHunks)
	}

	// Uncheck every hunk: ApproveOnce MUST refuse without calling approval.respond.
	_ = av.Refresh()
	_ = av.SetHunkChecked("apr_1", "h1", false)
	_ = av.SetHunkChecked("apr_1", "h2", false)
	_ = av.SetHunkChecked("apr_1", "h3", false)
	if err := av.ApproveOnce("apr_1"); err == nil {
		t.Fatal("ApproveOnce with zero hunks checked should return an error")
	}
	if len(responses) != 1 {
		t.Fatalf("approval.respond count = %d, want still 1", len(responses))
	}

	// Re-check all hunks: ApproveForThread succeeds without a hunks field.
	_ = av.SetHunkChecked("apr_1", "h1", true)
	_ = av.SetHunkChecked("apr_1", "h2", true)
	_ = av.SetHunkChecked("apr_1", "h3", true)
	if err := av.ApproveForThread("apr_1"); err != nil {
		t.Fatalf("ApproveForThread(all checked) error: %v", err)
	}
	if len(responses) != 2 || responses[1]["scope"] != "thread" {
		t.Fatalf("thread approve payload = %#v", responses)
	}
	if _, hasHunks := responses[1]["hunks"]; hasHunks {
		t.Fatalf("ApproveForThread should omit hunks field, got %#v", responses[1])
	}

	// Deny sends decision=deny, scope=once.
	if err := av.Deny("apr_1"); err != nil {
		t.Fatalf("Deny() error: %v", err)
	}
	if len(responses) != 3 || responses[2]["decision"] != "deny" || responses[2]["scope"] != "once" {
		t.Fatalf("deny payload = %#v", responses)
	}
}

func TestFyneRendersLivePlanStripAndSubagentChildren_REQ_HRN_006(t *testing.T) {
	testApp := test.NewApp()
	defer testApp.Quit()

	rows := []desktop.ThreadRow{
		{
			ID: "thr_parent", Title: "Main task", State: "running", Attention: "working", Mode: "normal",
			Plan: []desktop.PlanStep{
				{ID: "s1", Title: "Read files", Status: "done"},
				{ID: "s2", Title: "Patch bug", Status: "in_progress"},
			},
		},
		{
			ID: "thr_child", Title: "subagent: audit", State: "idle", Attention: "done", Mode: "ask",
			ParentThreadID: "thr_parent",
		},
	}
	fb := newFakeBridge()
	fb.threadsFn = func(_ string) ([]desktop.ThreadRow, error) { return rows, nil }
	fb.handlers["thread.get"] = func(_ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{
			"id":"thr_parent","title":"Main task","state":"running","attention_state":"working",
			"mode":"normal","model":"ollama/qwen3","plan":[
				{"id":"s1","title":"Read files","status":"done"},
				{"id":"s2","title":"Patch bug","status":"in_progress"}
			],
			"messages":[{"role":"user","content":"fix it"}]
		}`), nil
	}
	fb.handlers["thread.focus"] = func(_ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(fb, sb)
	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	// Verify child thread metadata includes subagent parent and parent metadata includes plan progress.
	parentMeta := fyneapp.FormatThreadMeta(rows[0])
	if !strings.Contains(parentMeta, "plan 1/2") {
		t.Fatalf("expected parent meta to show plan 1/2, got %q", parentMeta)
	}
	childMeta := fyneapp.FormatThreadMeta(rows[1])
	if !strings.Contains(childMeta, "subagent of thr_parent") {
		t.Fatalf("expected child meta to show subagent link, got %q", childMeta)
	}

	if err := tv.OpenThread("thr_parent"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}
	if len(tv.Plan()) != 2 || tv.Plan()[1].Status != "in_progress" {
		t.Fatalf("expected initial plan hydrated, got %+v", tv.Plan())
	}

	// Simulate live thread.plan_updated notification.
	tv.HandlePlanUpdated(json.RawMessage(`{
		"thread_id":"thr_parent",
		"steps":[
			{"id":"s1","title":"Read files","status":"done"},
			{"id":"s2","title":"Patch bug","status":"done"},
			{"id":"s3","title":"Run tests","status":"in_progress"}
		]
	}`))
	gotPlan := tv.Plan()
	if len(gotPlan) != 3 || gotPlan[1].Status != "done" || gotPlan[2].Status != "in_progress" {
		t.Fatalf("expected live plan update applied, got %+v", gotPlan)
	}
}
