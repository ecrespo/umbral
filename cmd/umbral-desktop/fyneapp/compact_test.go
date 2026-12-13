package fyneapp_test

import (
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestDesktopSlashCompactAndNotification_REQ_CTX_004(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	var compactedID, compactedFocus string
	sendCalled := false
	br := &fakeBridge{
		handlers: map[string]func(json.RawMessage) (json.RawMessage, error){
			"thread.get": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{
					"id":"thr_cmp",
					"title":"books",
					"mode":"normal",
					"state":"idle",
					"attention_state":"idle",
					"cwd":"/tmp/books",
					"budget_tokens":400000,
					"tokens_used":409000,
					"messages":[{"id":"m1","role":"user","content":"classify"}]
				}`), nil
			},
			"thread.focus": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			},
			"thread.send": func(json.RawMessage) (json.RawMessage, error) {
				sendCalled = true
				return json.RawMessage(`{"turn_id":"trn_1"}`), nil
			},
		},
		compactThreadFn: func(threadID, focus string) (desktop.CompactResultView, error) {
			compactedID = threadID
			compactedFocus = focus
			return desktop.CompactResultView{
				BeforeTokens:   42000,
				AfterTokens:    2000,
				Compacted:      true,
				SummaryPreview: "kept file paths",
			}, nil
		},
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(br, sb)
	if err := tv.OpenThread("thr_cmp"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	// Budget banner should include the Compact button alongside +400k tokens and Fork thread.
	var placed []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	foundCompactBtn := false
	for _, p := range placed {
		if btn, ok := p.obj.(*widget.Button); ok && btn.Text == "Compact" {
			foundCompactBtn = true
			break
		}
	}
	if !foundCompactBtn {
		t.Fatal("expected Compact button in budget banner")
	}

	// Sending `/compact <focus>` intercepts the slash command and calls thread.compact instead of thread.send.
	if err := tv.SendPrompt("/compact keep remaining READMEs"); err != nil {
		t.Fatalf("SendPrompt(/compact): %v", err)
	}
	if sendCalled {
		t.Fatal("thread.send must not be called for /compact")
	}
	if compactedID != "thr_cmp" || compactedFocus != "keep remaining READMEs" {
		t.Fatalf("CompactThread got (%q, %q), want (thr_cmp, keep remaining READMEs)", compactedID, compactedFocus)
	}
	msgs := tv.Messages()
	last := msgs[len(msgs)-1]
	if last.Role != "status" || !strings.Contains(last.Text, "Context compacted: 42k → 2k tokens") {
		t.Fatalf("expected compaction status message, got %+v", last)
	}

	// Duplicate live notification for the same compaction does not append a duplicate line.
	beforeLen := len(msgs)
	tv.HandleContextCompacted(json.RawMessage(`{"thread_id":"thr_cmp","before_tokens":42000,"after_tokens":2000}`))
	if got := len(tv.Messages()); got != beforeLen {
		t.Fatalf("expected deduped notification, messages grew from %d to %d", beforeLen, got)
	}

	// A new automatic compaction notification appends its own status line.
	tv.HandleContextCompacted(json.RawMessage(`{"thread_id":"thr_cmp","before_tokens":55000,"after_tokens":3000}`))
	msgs = tv.Messages()
	if len(msgs) != beforeLen+1 || !strings.Contains(msgs[len(msgs)-1].Text, "55k → 3k tokens") {
		t.Fatalf("expected auto compaction status note, got %+v", msgs)
	}
}

func TestCompactActiveThreadMarshalsUIAndDeduplicatesConcurrentClicks_REQ_CTX_004(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	var rpcCalls atomic.Int32
	gate := make(chan struct{})
	br := &fakeBridge{
		handlers: map[string]func(json.RawMessage) (json.RawMessage, error){
			"thread.get": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{
					"id":"thr_bg",
					"title":"books",
					"mode":"normal",
					"state":"idle",
					"attention_state":"idle",
					"cwd":"/tmp/books",
					"budget_tokens":400000,
					"tokens_used":405000,
					"messages":[{"id":"m1","role":"user","content":"classify"}]
				}`), nil
			},
			"thread.focus": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			},
		},
		compactThreadFn: func(string, string) (desktop.CompactResultView, error) {
			rpcCalls.Add(1)
			<-gate
			return desktop.CompactResultView{
				BeforeTokens: 38000,
				AfterTokens:  2100,
				Compacted:    true,
			}, nil
		},
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(br, sb)
	if err := tv.OpenThread("thr_bg"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	// Simulate rapid repeated clicks from background goroutines: only one RPC runs, and
	// StatusBar + renderDetail marshal onto Fyne's UI thread without racing or freezing.
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = tv.CompactActiveThread("")
		}()
	}
	time.Sleep(30 * time.Millisecond)
	// While compaction is in flight, an inline progress note is shown in chat.
	inFlightMsgs := tv.Messages()
	if len(inFlightMsgs) == 0 || !strings.Contains(inFlightMsgs[len(inFlightMsgs)-1].Text, "Compacting context") {
		t.Fatalf("expected inline 'Compacting context' progress row while in flight, got %+v", inFlightMsgs)
	}
	close(gate)
	wg.Wait()

	if got := rpcCalls.Load(); got != 1 {
		t.Fatalf("concurrent CompactActiveThread calls ran %d RPCs, want 1", got)
	}
	if !strings.Contains(sb.StatusText(), "Context compacted: 38k → 2k tokens") {
		t.Fatalf("unexpected status text after background compaction: %q", sb.StatusText())
	}
	// After completion, the temporary progress note is replaced by the compacted summary note.
	finalMsgs := tv.Messages()
	for _, m := range finalMsgs {
		if strings.Contains(m.Text, "Compacting context") {
			t.Fatalf("transient progress message should be removed after completion: %+v", finalMsgs)
		}
	}
	if !strings.Contains(finalMsgs[len(finalMsgs)-1].Text, "Context compacted: 38k → 2k tokens") {
		t.Fatalf("expected final compacted summary note, got %+v", finalMsgs)
	}
}

func TestLiveTokenCounterProactive60PercentBannerAndToolPreview_REQ_CTX_004(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	br := &fakeBridge{
		handlers: map[string]func(json.RawMessage) (json.RawMessage, error){
			"thread.get": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{
					"id":"thr_live",
					"title":"books",
					"mode":"normal",
					"state":"running",
					"attention_state":"working",
					"cwd":"/tmp/books",
					"budget_tokens":400000,
					"tokens_used":0,
					"messages":[{"id":"m1","role":"user","content":"classify"}]
				}`), nil
			},
			"thread.focus": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			},
		},
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(br, sb)
	if err := tv.OpenThread("thr_live"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	// 1. Live tool call preserves the command preview even after completion ("exit 0").
	tv.HandleToolCall(json.RawMessage(`{"id":"tc_live_1","thread_id":"thr_live","tool":"run_command","status":"running","args":{"command":"python3 -c \"print(1)\""}}`))
	tv.HandleToolCall(json.RawMessage(`{"id":"tc_live_1","thread_id":"thr_live","tool":"run_command","status":"ok","result_summary":"exit 0"}`))
	msgs := tv.Messages()
	last := msgs[len(msgs)-1].Text
	if !strings.Contains(last, "run_command [ok] — exit 0") || !strings.Contains(last, `python3 -c "print(1)"`) {
		t.Fatalf("expected completed tool row to keep command preview, got %q", last)
	}

	// 2. Below 70% (200k / 400k = 50%): live header updates, no proactive banner yet.
	tv.HandleThreadUpdated(json.RawMessage(`{"id":"thr_live","state":"running","budget_tokens":400000,"tokens_used":200000}`))
	var placed []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	sawLiveHeader, sawWarnBanner := false, false
	for _, p := range placed {
		if lbl, ok := p.obj.(*widget.Label); ok {
			if strings.Contains(lbl.Text, "200k / 400k tok (50%)") {
				sawLiveHeader = true
			}
			if strings.Contains(lbl.Text, "Budget at") {
				sawWarnBanner = true
			}
		}
	}
	if !sawLiveHeader || sawWarnBanner {
		t.Fatalf("at 50%%: sawLiveHeader=%v sawWarnBanner=%v, want true/false", sawLiveHeader, sawWarnBanner)
	}

	// 3. Crossing 70% while running (288k / 400k = 72%): live header shows 72%, Fork is offered
	// immediately, and Compact clearly indicates `(when idle)` while disabled.
	tv.HandleThreadUpdated(json.RawMessage(`{"id":"thr_live","state":"running","budget_tokens":400000,"tokens_used":288000}`))
	placed = nil
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	sawLive72, sawWarn72, sawCompactIdleHint, sawFork := false, false, false, false
	for _, p := range placed {
		switch obj := p.obj.(type) {
		case *widget.Label:
			if strings.Contains(obj.Text, "288k / 400k tok (72%)") {
				sawLive72 = true
			}
			if strings.Contains(obj.Text, "Budget at 72%") {
				sawWarn72 = true
			}
		case *widget.Button:
			if obj.Text == "Compact (when idle)" && obj.Disabled() {
				sawCompactIdleHint = true
			}
			if obj.Text == "Fork thread" {
				sawFork = true
			}
		}
	}
	if !sawLive72 || !sawWarn72 || !sawCompactIdleHint || !sawFork {
		t.Fatalf("at 72%% running: sawLive72=%v sawWarn72=%v sawCompactIdleHint=%v sawFork=%v, want all true",
			sawLive72, sawWarn72, sawCompactIdleHint, sawFork)
	}

	// 4. Once the turn becomes idle, the Compact button enables cleanly.
	tv.HandleThreadUpdated(json.RawMessage(`{"id":"thr_live","state":"idle","budget_tokens":400000,"tokens_used":288000}`))
	placed = nil
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	sawEnabledCompact := false
	for _, p := range placed {
		if btn, ok := p.obj.(*widget.Button); ok && btn.Text == "Compact" && !btn.Disabled() {
			sawEnabledCompact = true
		}
	}
	if !sawEnabledCompact {
		t.Fatal("expected enabled Compact button once thread returns to idle")
	}
}

func TestDesktopApprovalPrefixButtonExcludesDeleteCommandsAndShowsFullAutoOnWorktree_REQ_AGT_004(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	var responded map[string]any
	br := &fakeBridge{
		handlers: map[string]func(json.RawMessage) (json.RawMessage, error){
			"thread.get": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{
					"id":"thr_ap",
					"title":"books",
					"mode":"normal",
					"state":"awaiting_approval",
					"attention_state":"blocked",
					"cwd":"/tmp/books",
					"worktree_id":"wtr_1",
					"budget_tokens":400000,
					"tokens_used":5000,
					"messages":[]
				}`), nil
			},
			"thread.focus": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			},
			"approval.respond": func(raw json.RawMessage) (json.RawMessage, error) {
				_ = json.Unmarshal(raw, &responded)
				return json.RawMessage(`{}`), nil
			},
		},
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(br, sb)
	if err := tv.OpenThread("thr_ap"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	// 1. Worktree-backed thread exposes full-auto in Mode selector.
	var placed []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	sawFullAuto := false
	for _, p := range placed {
		if sel, ok := p.obj.(*widget.Select); ok {
			for _, opt := range sel.Options {
				if opt == "full-auto" {
					sawFullAuto = true
				}
			}
		}
	}
	if !sawFullAuto {
		t.Fatal("expected full-auto option in Mode selector when worktree_id is set")
	}

	// 2. Safe python3 command offers ONLY `Approve "python3 *" for thread` (no redundant plain
	// `Approve for thread` button) and sends pattern on tap.
	tv.HandleApprovalRequested(json.RawMessage(`{"id":"apr_py","thread_id":"thr_ap","tool":"run_command","risk":"Exec","reason":"policy","summary":"python3 -c \"import os; print(1)\""}`))
	placed = nil
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	var prefixBtn *widget.Button
	for _, p := range placed {
		if btn, ok := p.obj.(*widget.Button); ok {
			if btn.Text == "Approve for thread" {
				t.Fatal(`expected redundant "Approve for thread" button to be replaced by single prefix button`)
			}
			if btn.Text == `Approve "python3 *" for thread` {
				prefixBtn = btn
			}
		}
	}
	if prefixBtn == nil {
		t.Fatal(`expected Approve "python3 *" for thread button on safe python3 command`)
	}
	prefixBtn.OnTapped()
	if responded["pattern"] != "python3 *" || responded["scope"] != "thread" || responded["decision"] != "approve" {
		t.Fatalf("approval.respond payload = %+v, want pattern='python3 *' scope='thread'", responded)
	}

	// 3. Delete commands (`rm` or `python3` calling `os.remove`) NEVER show any thread-approval button.
	tv.HandleApprovalRequested(json.RawMessage(`{"id":"apr_rm","thread_id":"thr_ap","tool":"run_command","risk":"Exec","reason":"policy","summary":"rm old.pdf"}`))
	tv.HandleApprovalRequested(json.RawMessage(`{"id":"apr_pyrm","thread_id":"thr_ap","tool":"run_command","risk":"Exec","reason":"policy","summary":"python3 -c \"import os; os.remove('old.pdf')\""}`))
	placed = nil
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	for _, p := range placed {
		if btn, ok := p.obj.(*widget.Button); ok && (strings.Contains(btn.Text, `*" for thread`) || btn.Text == "Approve for thread") {
			t.Fatalf("delete approval must NOT offer thread auto-approval button, got %q", btn.Text)
		}
	}
}

func TestAutoForkOnBudgetCompactsForksAndContinuesUpToSafetyCap_REQ_HRN_008(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	var mu sync.Mutex
	var events []string
	var sentPrompts []string
	forkCount := 0

	br := &fakeBridge{
		handlers: map[string]func(json.RawMessage) (json.RawMessage, error){
			"thread.get": func(raw json.RawMessage) (json.RawMessage, error) {
				var req struct {
					ThreadID string `json:"thread_id"`
				}
				_ = json.Unmarshal(raw, &req)
				switch req.ThreadID {
				case "thr_root":
					return json.RawMessage(`{
						"id":"thr_root",
						"title":"books",
						"mode":"auto-edit",
						"state":"running",
						"attention_state":"working",
						"cwd":"/tmp/books",
						"budget_tokens":400000,
						"tokens_used":403000,
						"messages":[{"id":"m1","role":"user","content":"classify books"}]
					}`), nil
				default:
					return json.RawMessage(`{
						"id":"` + req.ThreadID + `",
						"title":"fork: books",
						"parent_thread_id":"thr_root",
						"mode":"auto-edit",
						"state":"idle",
						"attention_state":"idle",
						"cwd":"/tmp/books",
						"budget_tokens":400000,
						"tokens_used":0,
						"messages":[{"id":"m_cp","role":"system_note","content":"COMPLETED: scanned 923 PDFs.\nNEXT ACTION: move DuckDB PDF."}]
					}`), nil
				}
			},
			"thread.focus": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			},
			"thread.send": func(raw json.RawMessage) (json.RawMessage, error) {
				var req struct {
					ThreadID string `json:"thread_id"`
					Text     string `json:"text"`
				}
				_ = json.Unmarshal(raw, &req)
				mu.Lock()
				events = append(events, "send:"+req.ThreadID)
				sentPrompts = append(sentPrompts, req.Text)
				mu.Unlock()
				return json.RawMessage(`{"turn_id":"trn_cont"}`), nil
			},
		},
		compactThreadFn: func(threadID, _ string) (desktop.CompactResultView, error) {
			mu.Lock()
			events = append(events, "compact:"+threadID)
			mu.Unlock()
			return desktop.CompactResultView{
				BeforeTokens: 8000,
				AfterTokens:  420,
				Compacted:    true,
			}, nil
		},
		forkThreadFn: func(threadID string) (string, error) {
			mu.Lock()
			forkCount++
			child := "thr_child_" + string(rune('0'+forkCount))
			events = append(events, "fork:"+threadID+"->"+child)
			mu.Unlock()
			return child, nil
		},
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(br, sb)
	if err := tv.OpenThread("thr_root"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	waitForActive := func(want string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if tv.ActiveThreadID() == want && !tv.IsAutoForking() {
				mu.Lock()
				nSent := len(sentPrompts)
				nForks := forkCount
				mu.Unlock()
				if nSent >= nForks {
					return
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for active thread %q (got %q, autoForking=%v)", want, tv.ActiveThreadID(), tv.IsAutoForking())
	}

	// 1st budget hit: compacts thr_root -> forks thr_child_1 -> opens -> auto-continues.
	tv.HandleTurnFinished(json.RawMessage(`{"thread_id":"thr_root","stop_reason":"budget"}`))
	waitForActive("thr_child_1")

	mu.Lock()
	gotEvents := append([]string(nil), events...)
	gotPrompt := sentPrompts[0]
	mu.Unlock()
	wantPrefix := []string{"compact:thr_root", "fork:thr_root->thr_child_1", "send:thr_child_1"}
	if len(gotEvents) < 3 || gotEvents[0] != wantPrefix[0] || gotEvents[1] != wantPrefix[1] || gotEvents[2] != wantPrefix[2] {
		t.Fatalf("unexpected auto-fork event sequence: %v, want %v", gotEvents, wantPrefix)
	}
	if !strings.Contains(gotPrompt, "NEXT ACTION") {
		t.Fatalf("expected continuation prompt to reference NEXT ACTION, got %q", gotPrompt)
	}
	// Verify compacted summary checkpoint and clean status continuation row (not fake user prompt)
	// are visible in the forked child transcript, and header reads "forked from" (not "subagent of").
	sawSummary, sawAutoContStatus := false, false
	for _, m := range tv.Messages() {
		if strings.Contains(m.Text, "scanned 923 PDFs") {
			sawSummary = true
		}
		if m.Role == "status" && strings.Contains(m.Text, "Auto-continuing from compacted summary") {
			sawAutoContStatus = true
		}
		if m.Role == "user" && strings.Contains(m.Text, "Continue seamlessly") {
			t.Fatalf("auto-fork continuation should render as status row, not raw user message: %+v", m)
		}
	}
	if !sawSummary || !sawAutoContStatus {
		t.Fatalf("expected summary (%v) and auto-continuing status (%v) in forked child chat, got %+v", sawSummary, sawAutoContStatus, tv.Messages())
	}
	var placedFork []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placedFork)
	sawForkedFrom := false
	for _, p := range placedFork {
		if lbl, ok := p.obj.(*widget.Label); ok {
			if strings.Contains(lbl.Text, "subagent of thr_root") {
				t.Fatalf("forked thread header should say 'forked from', not 'subagent of': %q", lbl.Text)
			}
			if strings.Contains(lbl.Text, "forked from thr_root") {
				sawForkedFrom = true
			}
		}
	}
	if !sawForkedFrom {
		t.Fatal("expected 'forked from thr_root' in forked thread metadata header")
	}

	// 2nd and 3rd budget hits continue up to the 3/3 safety cap.
	tv.HandleTurnFinished(json.RawMessage(`{"thread_id":"thr_child_1","stop_reason":"budget"}`))
	waitForActive("thr_child_2")
	tv.HandleTurnFinished(json.RawMessage(`{"thread_id":"thr_child_2","stop_reason":"budget"}`))
	waitForActive("thr_child_3")

	// 4th budget hit MUST stop at the safety cap (no 4th fork, preventing infinite spend).
	tv.HandleTurnFinished(json.RawMessage(`{"thread_id":"thr_child_3","stop_reason":"budget"}`))
	time.Sleep(80 * time.Millisecond)
	mu.Lock()
	gotForks := forkCount
	mu.Unlock()
	if gotForks != 3 || tv.ActiveThreadID() != "thr_child_3" {
		t.Fatalf("expected auto-fork safety cap at 3 forks on thr_child_3, got forks=%d active=%q", gotForks, tv.ActiveThreadID())
	}

	// Disabling auto-fork prevents automatic continuation even at depth 0.
	tv.SetAutoForkOnBudget(false)
	if err := tv.OpenThread("thr_root"); err != nil {
		t.Fatalf("re-open thr_root: %v", err)
	}
	tv.HandleTurnFinished(json.RawMessage(`{"thread_id":"thr_root","stop_reason":"budget"}`))
	time.Sleep(80 * time.Millisecond)
	mu.Lock()
	gotForks = forkCount
	mu.Unlock()
	if gotForks != 3 || tv.ActiveThreadID() != "thr_root" {
		t.Fatalf("expected disabled auto-fork to stay on thr_root with 3 total forks, got forks=%d active=%q", gotForks, tv.ActiveThreadID())
	}
}
