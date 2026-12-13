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

	// 2. Below 60% (100k / 400k = 25%): live header updates, no proactive banner yet.
	tv.HandleThreadUpdated(json.RawMessage(`{"id":"thr_live","state":"running","budget_tokens":400000,"tokens_used":100000}`))
	var placed []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	sawLiveHeader, sawWarnBanner := false, false
	for _, p := range placed {
		if lbl, ok := p.obj.(*widget.Label); ok {
			if strings.Contains(lbl.Text, "100k / 400k tok (25%)") {
				sawLiveHeader = true
			}
			if strings.Contains(lbl.Text, "Context at") {
				sawWarnBanner = true
			}
		}
	}
	if !sawLiveHeader || sawWarnBanner {
		t.Fatalf("at 25%%: sawLiveHeader=%v sawWarnBanner=%v, want true/false", sawLiveHeader, sawWarnBanner)
	}

	// 3. Crossing 60% while running (248k / 400k = 62%): live header shows 62%, Fork is offered
	// immediately, and Compact clearly indicates `(when idle)` while disabled.
	tv.HandleThreadUpdated(json.RawMessage(`{"id":"thr_live","state":"running","budget_tokens":400000,"tokens_used":248000}`))
	placed = nil
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	sawLive62, sawWarn62, sawCompactIdleHint, sawFork := false, false, false, false
	for _, p := range placed {
		switch obj := p.obj.(type) {
		case *widget.Label:
			if strings.Contains(obj.Text, "248k / 400k tok (62%)") {
				sawLive62 = true
			}
			if strings.Contains(obj.Text, "Context at 62%") {
				sawWarn62 = true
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
	if !sawLive62 || !sawWarn62 || !sawCompactIdleHint || !sawFork {
		t.Fatalf("at 62%% running: sawLive62=%v sawWarn62=%v sawCompactIdleHint=%v sawFork=%v, want all true",
			sawLive62, sawWarn62, sawCompactIdleHint, sawFork)
	}

	// 4. Once the turn becomes idle, the Compact button enables cleanly.
	tv.HandleThreadUpdated(json.RawMessage(`{"id":"thr_live","state":"idle","budget_tokens":400000,"tokens_used":248000}`))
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
