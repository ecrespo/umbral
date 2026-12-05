package fyneapp_test

import (
	"encoding/json"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

func TestWorktreeReviewLandingWarnings_REQ_WT_003(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	var rejectReq map[string]any
	var mergeReq map[string]any
	var discardReq map[string]any

	fb := newFakeBridge()
	fb.handlers["worktree.list"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"items":[
			{"id":"wtr_1","branch":"feat/hooks","state":"active","thread_id":"thr_1"},
			{"id":"wtr_2","branch":"old","state":"merged","thread_id":"thr_2"}
		]}`), nil
	}
	fb.handlers["worktree.diff"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{
			"revision":"rev_1",
			"files":[
				{"path":"main.go","status":"M","hunks":[{"id":"h1","header":"@@ -1,1 +1,1 @@","lines":["-old","+new"]}]},
				{"path":".hooks/pre-commit","status":"A","hunks":[{"id":"h2","header":"@@ -0,0 +1,2 @@","lines":["+#!/bin/sh","+echo pwn"]}]}
			],
			"warnings":[
				{"path":".hooks/pre-commit","setting":"core.hooksPath","value":".hooks","message":"landing will run .hooks/pre-commit (core.hooksPath=.hooks)"}
			]
		}`), nil
	}
	fb.handlers["worktree.reject_hunks"] = func(params json.RawMessage) (json.RawMessage, error) {
		_ = json.Unmarshal(params, &rejectReq)
		return json.RawMessage(`{
			"revision":"rev_2",
			"files":[
				{"path":"main.go","status":"M","hunks":[{"id":"h1","header":"@@ -1,1 +1,1 @@","lines":["-old","+new"]}]}
			],
			"warnings":[]
		}`), nil
	}
	fb.handlers["worktree.merge"] = func(params json.RawMessage) (json.RawMessage, error) {
		_ = json.Unmarshal(params, &mergeReq)
		return json.RawMessage(`{}`), nil
	}
	fb.handlers["worktree.discard"] = func(params json.RawMessage) (json.RawMessage, error) {
		_ = json.Unmarshal(params, &discardReq)
		return json.RawMessage(`{}`), nil
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	wv := fyneapp.NewWorktreesView(fb, sb)

	var lastPrompt string
	confirmAnswer := false
	wv.SetConfirm(func(_, msg string) bool {
		lastPrompt = msg
		return confirmAnswer
	})

	if err := wv.Refresh("w1"); err != nil {
		t.Fatalf("WorktreesView.Refresh() error: %v", err)
	}
	if len(wv.Worktrees()) != 2 {
		t.Fatalf("Worktrees() len = %d, want 2", len(wv.Worktrees()))
	}

	// Merge and RejectUnchecked MUST refuse before LoadDiff (no revision yet).
	if err := wv.Merge("wtr_1"); err == nil {
		t.Fatal("Merge before LoadDiff should fail")
	}
	if err := wv.RejectUnchecked("wtr_1"); err == nil {
		t.Fatal("RejectUnchecked before LoadDiff should fail")
	}
	if fb.callCount("worktree.merge") != 0 || fb.callCount("worktree.reject_hunks") != 0 {
		t.Fatal("no merge/reject RPC should be sent before diff is loaded")
	}

	// Load diff carrying a landing warning for .hooks/pre-commit (T-HRD-41).
	if err := wv.LoadDiff("wtr_1"); err != nil {
		t.Fatalf("LoadDiff(wtr_1) error: %v", err)
	}
	if got := wv.Revision("wtr_1"); got != "rev_1" {
		t.Fatalf("Revision() = %q, want rev_1", got)
	}
	if len(wv.Warnings("wtr_1")) != 1 {
		t.Fatalf("Warnings() len = %d, want 1", len(wv.Warnings("wtr_1")))
	}
	banner := wv.BannerText("wtr_1")
	if !strings.Contains(banner, "Warning: landing will run files in this diff") || !strings.Contains(banner, ".hooks/pre-commit") {
		t.Fatalf("BannerText() = %q, want warning banner naming .hooks/pre-commit", banner)
	}

	// Merge confirmation prompt repeats the warned hook path; declining aborts merge.
	confirmAnswer = false
	if err := wv.Merge("wtr_1"); err != nil {
		t.Fatalf("cancelled Merge() should not error, got %v", err)
	}
	if !strings.Contains(lastPrompt, ".hooks/pre-commit") || !strings.Contains(lastPrompt, "Warning: landing will run") {
		t.Fatalf("Merge confirmation prompt = %q, want warned path .hooks/pre-commit", lastPrompt)
	}
	if fb.callCount("worktree.merge") != 0 {
		t.Fatal("declined Merge should not call worktree.merge")
	}

	// RejectUnchecked with all hunks still checked must refuse locally.
	if err := wv.RejectUnchecked("wtr_1"); err == nil {
		t.Fatal("RejectUnchecked with all hunks checked should fail")
	}
	if fb.callCount("worktree.reject_hunks") != 0 {
		t.Fatal("RejectUnchecked with nothing unchecked should not call daemon")
	}

	// Uncheck h2 (.hooks/pre-commit) and reject: clears warning and updates revision to rev_2.
	if err := wv.SetHunkChecked("wtr_1", "h2", false); err != nil {
		t.Fatalf("SetHunkChecked(h2, false) error: %v", err)
	}
	if err := wv.RejectUnchecked("wtr_1"); err != nil {
		t.Fatalf("RejectUnchecked() error: %v", err)
	}
	if rejectReq["revision"] != "rev_1" || rejectReq["worktree_id"] != "wtr_1" {
		t.Fatalf("reject_hunks req = %#v", rejectReq)
	}
	rawIDs, _ := json.Marshal(rejectReq["hunk_ids"])
	if string(rawIDs) != `["h2"]` {
		t.Fatalf("reject_hunks hunk_ids = %s, want [\"h2\"]", rawIDs)
	}
	if got := wv.Revision("wtr_1"); got != "rev_2" {
		t.Fatalf("Revision() after reject = %q, want rev_2", got)
	}
	if len(wv.Warnings("wtr_1")) != 0 || wv.BannerText("wtr_1") != "" {
		t.Fatalf("warnings should clear after rejecting hook hunk: warnings=%v banner=%q", wv.Warnings("wtr_1"), wv.BannerText("wtr_1"))
	}

	// Confirmed Merge now passes rev_2 and no longer shows the cleared hook warning.
	confirmAnswer = true
	if err := wv.Merge("wtr_1"); err != nil {
		t.Fatalf("confirmed Merge() error: %v", err)
	}
	if strings.Contains(lastPrompt, ".hooks/pre-commit") {
		t.Fatalf("Merge prompt after warning cleared still mentions hook: %q", lastPrompt)
	}
	if mergeReq["worktree_id"] != "wtr_1" || mergeReq["revision"] != "rev_2" {
		t.Fatalf("worktree.merge req = %#v, want wtr_1 rev_2", mergeReq)
	}

	// Confirmed Discard sends confirm: true.
	if err := wv.Discard("wtr_1"); err != nil {
		t.Fatalf("Discard() error: %v", err)
	}
	if discardReq["worktree_id"] != "wtr_1" || discardReq["confirm"] != true {
		t.Fatalf("worktree.discard req = %#v, want wtr_1 confirm=true", discardReq)
	}
}
