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
	close(gate)
	wg.Wait()

	if got := rpcCalls.Load(); got != 1 {
		t.Fatalf("concurrent CompactActiveThread calls ran %d RPCs, want 1", got)
	}
	if !strings.Contains(sb.StatusText(), "Context compacted: 38k → 2k tokens") {
		t.Fatalf("unexpected status text after background compaction: %q", sb.StatusText())
	}
}
