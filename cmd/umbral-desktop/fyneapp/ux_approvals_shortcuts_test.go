package fyneapp_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	fynedesktop "fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestDesktopPromptCtrlEnterSubmitsAndClearsError_REQ_DSK_009(t *testing.T) {
	a := test.NewTempApp(t)

	var sentTexts []string
	br := newFakeBridge()
	br.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"id":"thr_key","title":"shortcuts","mode":"normal","state":"idle","cwd":"/tmp","messages":[]}`), nil
	}
	br.handlers["thread.focus"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}
	br.handlers["thread.send"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(raw, &p)
		sentTexts = append(sentTexts, p.Text)
		return json.RawMessage(`{"turn_id":"trn_1"}`), nil
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	sb.SetStatus("model: gemini/gemini-3.1-flash-lite")
	sb.ShowError(errors.New("stale error"))
	if !strings.Contains(sb.StatusText(), "stale error") {
		t.Fatalf("expected error in status bar, got %q", sb.StatusText())
	}

	tv := fyneapp.NewThreadsView(br, sb)
	if err := tv.OpenThread("thr_key"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}
	tv.SetPromptText("hello via ctrl+enter")
	tv.PromptEntry().TypedShortcut(&fynedesktop.CustomShortcut{
		KeyName:  fyne.KeyReturn,
		Modifier: fyne.KeyModifierControl,
	})
	if len(sentTexts) != 1 || sentTexts[0] != "hello via ctrl+enter" {
		t.Fatalf("Ctrl+Enter sent %v, want [hello via ctrl+enter]", sentTexts)
	}
	if tv.PromptText() != "" {
		t.Fatalf("prompt should clear after Ctrl+Enter send, got %q", tv.PromptText())
	}
	if strings.Contains(sb.StatusText(), "error:") {
		t.Fatalf("stale error should clear after successful send, got %q", sb.StatusText())
	}
	if sb.StatusText() != "model: gemini/gemini-3.1-flash-lite" {
		t.Fatalf("expected restored normal status, got %q", sb.StatusText())
	}

	// Super+Enter (Cmd+Enter on macOS) also submits.
	tv.SetPromptText("hello via cmd+enter")
	tv.PromptEntry().TypedShortcut(&fynedesktop.CustomShortcut{
		KeyName:  fyne.KeyReturn,
		Modifier: fyne.KeyModifierSuper,
	})
	if len(sentTexts) != 2 || sentTexts[1] != "hello via cmd+enter" {
		t.Fatalf("Cmd+Enter sent %v", sentTexts)
	}
	_ = a
}

func TestDesktopAttachDuplicateFolderIsIdempotent_REQ_DSK_009(t *testing.T) {
	_ = test.NewTempApp(t)

	br := newFakeBridge()
	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(br, sb)
	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	item1, err := tv.AttachWorkspaceFolder("/tmp/books", true)
	if err != nil {
		t.Fatalf("first AttachWorkspaceFolder: %v", err)
	}
	if !item1.WriteApproved {
		t.Fatalf("expected WriteApproved=true, got %+v", item1)
	}
	// Re-attaching the same folder succeeds idempotently with a friendly status notice (no error).
	item2, err := tv.AttachWorkspaceFolder("/tmp/books", false)
	if err != nil {
		t.Fatalf("second AttachWorkspaceFolder should be idempotent, got %v", err)
	}
	if item2.ID != item1.ID || !item2.WriteApproved {
		t.Fatalf("expected existing item returned unchanged, got %+v", item2)
	}
	if strings.Contains(sb.StatusText(), "error:") || !strings.Contains(sb.StatusText(), "Folder already attached") {
		t.Fatalf("unexpected status text: %q", sb.StatusText())
	}
}

func TestDesktopInlineHunkApprovalAndOtherThreadStrip_REQ_DSK_002(t *testing.T) {
	a := test.NewTempApp(t)

	var responded map[string]any
	br := newFakeBridge()
	br.threadsFn = func(string) ([]desktop.ThreadRow, error) {
		return []desktop.ThreadRow{
			{ID: "thr_a", Title: "Alpha", State: "idle"},
			{ID: "thr_b", Title: "Deploy API", State: "awaiting_approval"},
			{ID: "thr_c", Title: "Docs Sync", State: "awaiting_approval"},
		}, nil
	}
	br.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"focused":{"workspace_id":"w1"},"workspaces":[{"id":"w1","label":"work"}]}`), nil
	}
	br.handlers["thread.get"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			ThreadID string `json:"thread_id"`
		}
		_ = json.Unmarshal(raw, &p)
		return json.RawMessage(`{"id":"` + p.ThreadID + `","title":"Alpha","mode":"normal","state":"idle","cwd":"/tmp","messages":[]}`), nil
	}
	br.handlers["thread.focus"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}
	br.handlers["approval.list"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"items":[]}`), nil
	}
	br.handlers["approval.respond"] = func(raw json.RawMessage) (json.RawMessage, error) {
		_ = json.Unmarshal(raw, &responded)
		return json.RawMessage(`{}`), nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	w.Resize(fyne.NewSize(1280, 720))
	shell.MountWorkspace(w, br, t.TempDir())

	// Approvals tab is no longer mounted in sideTabs.
	for _, title := range shell.TabTitles() {
		if strings.HasPrefix(title, "Approvals") {
			t.Fatalf("Approvals tab should be removed, tabs=%v", shell.TabTitles())
		}
	}

	tv := shell.ThreadsView()
	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if err := tv.OpenThread("thr_a"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	// 1. Inline approval with selectable hunks for the open thread (REQ-DSK-002).
	tv.HandleApprovalRequested(json.RawMessage(`{
		"id":"apr_hunks",
		"thread_id":"thr_a",
		"tool":"edit_file",
		"risk":"WriteFS",
		"summary":"main.go",
		"hunks_selectable":true,
		"hunks":[{
			"path":"main.go",
			"hunks":[
				{"id":"h1","header":"@@ -1,2 +1,2 @@","lines":["-old1","+new1"]},
				{"id":"h2","header":"@@ -10,2 +10,2 @@","lines":["-old2","+new2"]}
			]
		}]
	}`))
	if !strings.Contains(strings.Join(shell.TabTitles(), ","), "Threads (⚠ 1)") {
		t.Fatalf("expected Threads (⚠ 1) badge, got tabs=%v", shell.TabTitles())
	}
	if err := tv.SetInlineHunkChecked("apr_hunks", "h2", false); err != nil {
		t.Fatalf("SetInlineHunkChecked(h2, false): %v", err)
	}
	// Approve for thread refuses partial hunk selection.
	if err := tv.RespondApproval("apr_hunks", "approve", "thread"); err == nil {
		t.Fatal("expected RespondApproval(thread) to refuse partial hunk selection")
	}
	// Approve once with zero checked hunks refuses locally.
	if err := tv.SetInlineHunkChecked("apr_hunks", "h1", false); err != nil {
		t.Fatalf("SetInlineHunkChecked(h1, false): %v", err)
	}
	if err := tv.RespondApproval("apr_hunks", "approve", "once"); err == nil {
		t.Fatal("expected RespondApproval(once) with 0 checked hunks to fail locally")
	}
	// Re-check h1 and approve once -> sends hunks: ["h1"].
	if err := tv.SetInlineHunkChecked("apr_hunks", "h1", true); err != nil {
		t.Fatalf("SetInlineHunkChecked(h1, true): %v", err)
	}
	if err := tv.RespondApproval("apr_hunks", "approve", "once"); err != nil {
		t.Fatalf("RespondApproval(once): %v", err)
	}
	hunksSent, _ := responded["hunks"].([]any)
	if len(hunksSent) != 1 || hunksSent[0] != "h1" {
		t.Fatalf("expected hunks=[\"h1\"] sent to approval.respond, got %v", responded)
	}

	// 2. Another thread (thr_b) requests approval -> contextual single-line strip + Threads (⚠ 1) badge.
	tv.HandleApprovalRequested(json.RawMessage(`{
		"id":"apr_b",
		"thread_id":"thr_b",
		"tool":"run_command",
		"risk":"Exec",
		"summary":"deploy.sh"
	}`))
	if got := tv.OtherPendingApprovals(); len(got) != 1 || got[0] != "thr_b" {
		t.Fatalf("OtherPendingApprovals = %v, want [thr_b]", got)
	}
	if !strings.Contains(strings.Join(shell.TabTitles(), ","), "Threads (⚠ 1)") {
		t.Fatalf("expected Threads (⚠ 1) badge for other-thread approval, got %v", shell.TabTitles())
	}
	var placed []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	foundOpen := false
	for _, p := range placed {
		if btn, ok := p.obj.(*widget.Button); ok && btn.Text == "Open →" {
			foundOpen = true
			break
		}
	}
	if !foundOpen {
		t.Fatal("expected 'Open →' button in other-thread approval strip")
	}

	// 3. A second other thread (thr_c) triggers collapsible multi-thread strip.
	tv.HandleApprovalRequested(json.RawMessage(`{
		"id":"apr_c",
		"thread_id":"thr_c",
		"tool":"write_file",
		"risk":"WriteFS",
		"summary":"README.md"
	}`))
	if !strings.Contains(strings.Join(shell.TabTitles(), ","), "Threads (⚠ 2)") {
		t.Fatalf("expected Threads (⚠ 2) badge, got %v", shell.TabTitles())
	}
	placed = nil
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	foundShow := false
	for _, p := range placed {
		if btn, ok := p.obj.(*widget.Button); ok && btn.Text == "▾ Show" {
			foundShow = true
			break
		}
	}
	if !foundShow {
		t.Fatal("expected collapsible '▾ Show' button when 2 other threads await approval")
	}
	tv.ToggleOtherApprovalsExpanded()
	placed = nil
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	openBtns := 0
	for _, p := range placed {
		if btn, ok := p.obj.(*widget.Button); ok && btn.Text == "Open →" {
			openBtns++
		}
	}
	if openBtns != 2 {
		t.Fatalf("expected 2 'Open →' buttons after expanding strip, got %d", openBtns)
	}
}

func TestExpiredAndSteeredApprovalsNeverStickInChat_REQ_AGT_004(t *testing.T) {
	a := test.NewTempApp(t)

	var (
		cancelledCount int
		deniedIDs      []string
		daemonPending  = []map[string]any{}
	)
	br := newFakeBridge()
	br.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"id":"thr_main","title":"Books","mode":"normal","state":"running","cwd":"/tmp","messages":[]}`), nil
	}
	br.handlers["thread.focus"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}
	br.handlers["thread.cancel"] = func(json.RawMessage) (json.RawMessage, error) {
		cancelledCount++
		return json.RawMessage(`{}`), nil
	}
	br.handlers["approval.list"] = func(json.RawMessage) (json.RawMessage, error) {
		raw, _ := json.Marshal(map[string]any{"items": daemonPending})
		return raw, nil
	}
	br.handlers["approval.respond"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			ID       string `json:"approval_id"`
			Decision string `json:"decision"`
		}
		_ = json.Unmarshal(raw, &p)
		if p.ID == "apr_expired" {
			return nil, errors.New("CONFLICT: a turn is running: approval apr_expired is already expired")
		}
		if p.Decision == "deny" {
			deniedIDs = append(deniedIDs, p.ID)
		}
		return json.RawMessage(`{}`), nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	shell.MountWorkspace(w, br, t.TempDir())
	tv := shell.ThreadsView()
	if err := tv.OpenThread("thr_main"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	// 1. Clicking Approve or Deny on an already-expired approval reconciles and clears the card + badge.
	tv.HandleApprovalRequested(json.RawMessage(`{"id":"apr_expired","thread_id":"thr_main","tool":"run_command","risk":"Exec","reason":"policy","summary":"python3 -c 'print(1)'"}`))
	if !strings.Contains(strings.Join(shell.TabTitles(), ","), "Threads (⚠ 1)") {
		t.Fatalf("expected Threads (⚠ 1), got %v", shell.TabTitles())
	}
	if err := tv.RespondApproval("apr_expired", "approve", "once"); err != nil {
		t.Fatalf("RespondApproval on expired approval should reconcile cleanly, got error: %v", err)
	}
	if strings.Contains(strings.Join(shell.TabTitles(), ","), "⚠") {
		t.Fatalf("expected badge cleared after expired approval reconciled, got %v", shell.TabTitles())
	}

	// 2. thread.attention_changed (working) clears stale approvals on the active thread.
	tv.HandleApprovalRequested(json.RawMessage(`{"id":"apr_attn","thread_id":"thr_main","tool":"run_command","risk":"Exec","summary":"ls"}`))
	tv.HandleAttentionChanged(json.RawMessage(`{"thread_id":"thr_main","attention_state":"working"}`))
	if strings.Contains(strings.Join(shell.TabTitles(), ","), "⚠") {
		t.Fatalf("expected attention_changed(working) to clear stale approval, got %v", shell.TabTitles())
	}

	// 3. thread.turn_finished on a background subagent clears its other-thread approval & badge.
	tv.HandleApprovalRequested(json.RawMessage(`{"id":"apr_sub","thread_id":"thr_subagent","tool":"run_command","risk":"Exec","summary":"ls"}`))
	if got := tv.OtherPendingApprovals(); len(got) != 1 || got[0] != "thr_subagent" {
		t.Fatalf("OtherPendingApprovals = %v, want [thr_subagent]", got)
	}
	tv.HandleTurnFinished(json.RawMessage(`{"thread_id":"thr_subagent","stop_reason":"end_turn"}`))
	if got := tv.OtherPendingApprovals(); len(got) != 0 {
		t.Fatalf("expected subagent turn_finished to clear other-thread approval, got %v", got)
	}

	// 4. Steering (`SteerNow`) while an approval is pending cancels the paused turn and clears the card.
	tv.HandleApprovalRequested(json.RawMessage(`{"id":"apr_steer","thread_id":"thr_main","tool":"run_command","risk":"Exec","summary":"ls"}`))
	if err := tv.SteerNow("please skip that and move on"); err != nil {
		t.Fatalf("SteerNow while approval pending: %v", err)
	}
	if cancelledCount == 0 {
		t.Fatal("expected SteerNow while approval pending to cancel active turn")
	}
	if strings.Contains(strings.Join(shell.TabTitles(), ","), "⚠") {
		t.Fatalf("expected SteerNow to clear pending approval card, got %v", shell.TabTitles())
	}

	// 4b. Sending a new prompt directly (`SendPrompt`) when the daemon accepts it clears any stale card.
	tv.HandleApprovalRequested(json.RawMessage(`{"id":"apr_stale_send","thread_id":"thr_main","tool":"run_command","risk":"Exec","summary":"ls"}`))
	if err := tv.SendPrompt("fresh message"); err != nil {
		t.Fatalf("SendPrompt: %v", err)
	}
	if strings.Contains(strings.Join(shell.TabTitles(), ","), "⚠") {
		t.Fatalf("expected SendPrompt success to clear stale approval card, got %v", shell.TabTitles())
	}

	// 5. DismissApproval (× button): clears expired card silently; denies still-pending card safely (Art. 5).
	daemonPending = nil
	tv.HandleApprovalRequested(json.RawMessage(`{"id":"apr_gone","thread_id":"thr_main","tool":"run_command","risk":"Exec","summary":"ls"}`))
	if err := tv.DismissApproval("apr_gone"); err != nil {
		t.Fatalf("DismissApproval(expired): %v", err)
	}
	if len(deniedIDs) != 0 {
		t.Fatalf("expected no deny RPC for already-gone approval, got %v", deniedIDs)
	}
	daemonPending = []map[string]any{{"id": "apr_live", "thread_id": "thr_main", "tool": "run_command", "risk": "Exec", "summary": "ls"}}
	tv.HandleApprovalRequested(json.RawMessage(`{"id":"apr_live","thread_id":"thr_main","tool":"run_command","risk":"Exec","summary":"ls"}`))
	if err := tv.DismissApproval("apr_live"); err != nil {
		t.Fatalf("DismissApproval(live): %v", err)
	}
	if len(deniedIDs) != 1 || deniedIDs[0] != "apr_live" {
		t.Fatalf("expected DismissApproval on live approval to safely deny it, got %v", deniedIDs)
	}
}

func TestMaxStepsShowsContinueCardAndUpdatesStatusBar_REQ_AGT_008(t *testing.T) {
	a := test.NewTempApp(t)

	var sentPrompts []string
	br := newFakeBridge()
	br.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"id":"thr_ms","title":"Books","mode":"auto-edit","state":"running","cwd":"/tmp","messages":[]}`), nil
	}
	br.handlers["thread.focus"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}
	br.handlers["approval.list"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"items":[]}`), nil
	}
	br.handlers["thread.send"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(raw, &p)
		sentPrompts = append(sentPrompts, p.Text)
		return json.RawMessage(`{"turn_id":"trn_2"}`), nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	shell.MountWorkspace(w, br, t.TempDir())
	tv := shell.ThreadsView()
	if err := tv.OpenThread("thr_ms"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	// Simulate a stale status message left from auto-fork, then end the turn with max_steps.
	shell.StatusBar().SetStatus("Auto-forked (1/3) — continuing with fresh budget")
	tv.HandleTurnFinished(json.RawMessage(`{"thread_id":"thr_ms","stop_reason":"max_steps"}`))

	if got := shell.StatusBar().StatusText(); !strings.Contains(got, "step limit") {
		t.Fatalf("status bar stayed stale (%q), want step limit notice", got)
	}
	var placed []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	foundContinue := false
	for _, p := range placed {
		if btn, ok := p.obj.(*widget.Button); ok && btn.Text == "Continue" {
			foundContinue = true
			break
		}
	}
	if !foundContinue {
		t.Fatal("expected inline 'Continue' button after max_steps turn end")
	}

	if err := tv.ContinueAfterMaxSteps(); err != nil {
		t.Fatalf("ContinueAfterMaxSteps: %v", err)
	}
	if len(sentPrompts) != 1 || !strings.Contains(sentPrompts[0], "Continue seamlessly") {
		t.Fatalf("ContinueAfterMaxSteps sent %v", sentPrompts)
	}

	// Normal end_turn updates status bar to "Turn completed".
	tv.HandleTurnFinished(json.RawMessage(`{"thread_id":"thr_ms","stop_reason":"end_turn"}`))
	if got := shell.StatusBar().StatusText(); !strings.Contains(got, "Turn completed") {
		t.Fatalf("status bar after end_turn = %q, want 'Turn completed'", got)
	}
}

func TestDesktopInlineHunkApprovalButtonsStayVisibleWithoutNestedScrollClip_REQ_DSK_002(t *testing.T) {
	a := test.NewTempApp(t)
	br := newFakeBridge()
	br.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"id":"thr_hp","title":"hunks","mode":"normal","state":"running","cwd":"/tmp/repo","messages":[]}`), nil
	}
	br.handlers["thread.focus"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}
	br.handlers["approval.list"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"items":[]}`), nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	w.Resize(fyne.NewSize(1280, 800))
	shell.MountWorkspace(w, br, t.TempDir())
	tv := shell.ThreadsView()
	if err := tv.OpenThread("thr_hp"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}
	tv.HandleApprovalRequested(json.RawMessage(`{
		"id":"apr_hp1","thread_id":"thr_hp","tool":"write_file","risk":"WriteFS",
		"reason":"policy","summary":"/tmp/repo/calc.go","hunks_selectable":true,
		"hunks":[{
			"path":"calc.go","status":"modified",
			"hunks":[
				{"id":"h1","header":"@@ -1,6 +1,6 @@","lines":[" package qacalc","-// old add","+// new add"," func Add(a, b int) int {","\treturn a + b"," }"]},
				{"id":"h2","header":"@@ -18,7 +18,7 @@","lines":[" // footer","-// old mul","+// new mul"," func Multiply(a, b int) int {","\treturn a * b"," }"]}
			]
		}]
	}`))
	w.Resize(fyne.NewSize(1280, 800))

	// Locate Approve once and ensure the outer approvalArea is tall enough to show it unclipped.
	var placed []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	var approveBtn placedObject
	foundApprove := false
	for _, p := range placed {
		if btn, ok := p.obj.(*widget.Button); ok && btn.Text == "Approve once" {
			approveBtn = p
			foundApprove = true
			break
		}
	}
	if !foundApprove {
		t.Fatal("expected inline 'Approve once' button")
	}
	// Find the composer's Send button to prove Approve once sits strictly above it with zero overlap/clip.
	var sendBtn placedObject
	for _, p := range placed {
		if btn, ok := p.obj.(*widget.Button); ok && btn.Text == "Send" {
			sendBtn = p
			break
		}
	}
	if sendBtn.obj == nil {
		t.Fatal("expected composer Send button")
	}
	if approveBtn.pos.Y+approveBtn.obj.Size().Height > sendBtn.pos.Y {
		t.Fatalf("Approve once bottom (%.1f) clipped behind/below composer Send top (%.1f)",
			approveBtn.pos.Y+approveBtn.obj.Size().Height, sendBtn.pos.Y)
	}
}

func TestDesktopCreateThreadWithWorktreeToggleSendsWorktreeParam_REQ_WT_001(t *testing.T) {
	_ = test.NewTempApp(t)

	var gotParams map[string]any
	refuse := false
	br := newFakeBridge()
	br.handlers["thread.create"] = func(raw json.RawMessage) (json.RawMessage, error) {
		_ = json.Unmarshal(raw, &gotParams)
		if refuse {
			return json.RawMessage(`{"id":"thr_wt2","worktree_refused":{"reason":"not_a_repo","message":"directory is not a git repository"}}`), nil
		}
		return json.RawMessage(`{"id":"thr_wt1","worktree_id":"wtr_1"}`), nil
	}
	br.handlers["thread.get"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			ThreadID string `json:"thread_id"`
		}
		_ = json.Unmarshal(raw, &p)
		return json.RawMessage(`{"id":"` + p.ThreadID + `","title":"wt","mode":"normal","state":"idle","cwd":"/tmp/repo","messages":[]}`), nil
	}
	br.handlers["thread.focus"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(br, sb)
	tv.SetCreateWithWorktree(true)
	if !tv.CreateWithWorktree() {
		t.Fatal("expected CreateWithWorktree() == true")
	}
	if err := tv.CreateThread("/tmp/repo", "normal"); err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	if wt, ok := gotParams["worktree"].(bool); !ok || !wt {
		t.Fatalf("thread.create params = %+v, want worktree=true", gotParams)
	}

	// Refusal surfaces cleanly in status bar instead of silently dropping worktree.
	refuse = true
	if err := tv.CreateThread("/tmp/not-git", "normal"); err != nil {
		t.Fatalf("CreateThread refused: %v", err)
	}
	if got := sb.StatusText(); !strings.Contains(got, "not a git repository") {
		t.Fatalf("expected worktree refusal notice in status bar, got %q", got)
	}
}

func TestThreadListShowsApprovalWarningAndDraftIndicators_REQ_DSK_002(t *testing.T) {
	_ = test.NewTempApp(t)

	rows := []desktop.ThreadRow{
		{ID: "thr_apr1", Title: "Create alpha.txt", State: "awaiting_approval", Attention: "blocked", Pending: 1},
		{ID: "thr_apr2", Title: "Run deploy", State: "awaiting_approval", Attention: "blocked", Pending: 2},
		{ID: "thr_draft_untitled", Title: "", State: "idle", Attention: "idle"},
		{ID: "thr_draft_titled", Title: "Refactor auth", State: "idle", Attention: "idle"},
		{ID: "thr_live", Title: "Background build", State: "running", Attention: "working"},
	}

	br := newFakeBridge()
	br.threadsFn = func(string) ([]desktop.ThreadRow, error) {
		out := make([]desktop.ThreadRow, len(rows))
		copy(out, rows)
		return out, nil
	}
	br.handlers["thread.get"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			ThreadID string `json:"thread_id"`
		}
		_ = json.Unmarshal(raw, &p)
		title := ""
		for _, r := range rows {
			if r.ID == p.ThreadID {
				title = r.Title
			}
		}
		return json.RawMessage(`{"id":"` + p.ThreadID + `","title":"` + title + `","mode":"normal","state":"idle","cwd":"/tmp","messages":[]}`), nil
	}
	br.handlers["thread.focus"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}
	br.handlers["approval.list"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"items":[]}`), nil
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(br, sb)
	tv.SetHomeDir(t.TempDir())
	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	// Save unsent drafts on both an untitled and a titled thread, then return to list.
	if err := tv.OpenThread("thr_draft_untitled"); err != nil {
		t.Fatalf("OpenThread untitled: %v", err)
	}
	tv.SetPromptText("Prueba de tercer thread.")
	tv.LeaveThread()

	if err := tv.OpenThread("thr_draft_titled"); err != nil {
		t.Fatalf("OpenThread titled: %v", err)
	}
	tv.SetPromptText("Continue OAuth cleanup")
	tv.LeaveThread()

	findButton := func(substr string) *widget.Button {
		var placed []placedObject
		collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
		for _, p := range placed {
			if btn, ok := p.obj.(*widget.Button); ok && strings.Contains(btn.Text, substr) {
				return btn
			}
		}
		return nil
	}
	hasLabel := func(substr string) bool {
		var placed []placedObject
		collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
		for _, p := range placed {
			if lbl, ok := p.obj.(*widget.Label); ok && strings.Contains(lbl.Text, substr) {
				return true
			}
		}
		return false
	}

	// 1. Rows awaiting approval show ⚠ prefix (and count when >1) with WarningImportance.
	btnApr1 := findButton("Create alpha.txt")
	if btnApr1 == nil {
		t.Fatal("missing button for thr_apr1")
	}
	if !strings.HasPrefix(btnApr1.Text, "⚠ ") || btnApr1.Importance != widget.WarningImportance {
		t.Fatalf("thr_apr1 button = (%q, importance=%v), want prefix '⚠ ' and WarningImportance", btnApr1.Text, btnApr1.Importance)
	}

	btnApr2 := findButton("Run deploy")
	if btnApr2 == nil {
		t.Fatal("missing button for thr_apr2")
	}
	if !strings.HasPrefix(btnApr2.Text, "⚠ (2) ") || btnApr2.Importance != widget.WarningImportance {
		t.Fatalf("thr_apr2 button = (%q, importance=%v), want prefix '⚠ (2) ' and WarningImportance", btnApr2.Text, btnApr2.Importance)
	}

	// 2. Draft rows show ✎ [Draft] badge; untitled draft shows draft preview instead of raw ULID.
	btnUntitled := findButton("Prueba de tercer thread.")
	if btnUntitled == nil || !strings.HasPrefix(btnUntitled.Text, "✎ [Draft] ") {
		var got string
		if btnUntitled != nil {
			got = btnUntitled.Text
		}
		t.Fatalf("untitled draft button = %q, want '✎ [Draft] Prueba de tercer thread.'", got)
	}
	btnTitled := findButton("Refactor auth")
	if btnTitled == nil || !strings.HasPrefix(btnTitled.Text, "✎ [Draft] ") {
		var got string
		if btnTitled != nil {
			got = btnTitled.Text
		}
		t.Fatalf("titled draft button = %q, want prefix '✎ [Draft] '", got)
	}
	if !hasLabel("· draft") {
		t.Fatal("expected '· draft' metadata label for draft thread rows")
	}

	// 3. Spanish localization uses ✎ [Borrador] and '· borrador'.
	tr := fyneapp.NewTranslator("es")
	tv.SetTranslator(tr)
	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("Refresh es: %v", err)
	}
	btnEs := findButton("Refactor auth")
	if btnEs == nil || !strings.HasPrefix(btnEs.Text, "✎ [Borrador] ") {
		var got string
		if btnEs != nil {
			got = btnEs.Text
		}
		t.Fatalf("Spanish draft button = %q, want prefix '✎ [Borrador] '", got)
	}
	if !hasLabel("· borrador") {
		t.Fatal("expected '· borrador' metadata label in Spanish")
	}

	// 4. Live approval.requested while viewing the list adds ⚠ + WarningImportance immediately,
	// and thread.attention_changed(working) clears it.
	btnLiveBefore := findButton("Background build")
	if btnLiveBefore == nil || strings.HasPrefix(btnLiveBefore.Text, "⚠") || btnLiveBefore.Importance == widget.WarningImportance {
		t.Fatalf("thr_live should not have warning before approval, got (%v)", btnLiveBefore)
	}
	tv.HandleApprovalRequested(json.RawMessage(`{
		"id":"apr_live_1",
		"thread_id":"thr_live",
		"tool":"run_command",
		"risk":"Exec",
		"summary":"make test"
	}`))
	btnLiveAfter := findButton("Background build")
	if btnLiveAfter == nil || !strings.HasPrefix(btnLiveAfter.Text, "⚠ ") || btnLiveAfter.Importance != widget.WarningImportance {
		t.Fatalf("thr_live should update live with ⚠ + WarningImportance, got (%v)", btnLiveAfter)
	}
	tv.HandleAttentionChanged(json.RawMessage(`{"thread_id":"thr_live","attention_state":"working"}`))
	btnLiveCleared := findButton("Background build")
	if btnLiveCleared == nil || strings.HasPrefix(btnLiveCleared.Text, "⚠") || btnLiveCleared.Importance == widget.WarningImportance {
		t.Fatalf("thr_live should clear ⚠ after leaving blocked state, got (%v)", btnLiveCleared)
	}
}
