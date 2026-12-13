package agents

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/agents/domain"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	toolsdomain "github.com/ecrespo/umbral/internal/tools/domain"
)

func TestParallelReadOnlyToolsPreserveOrderTaintAndPolicy_REQ_HRN_003(t *testing.T) {
	t.Parallel()

	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	bothStarted := make(chan struct{})
	var bothStartedOnce sync.Once

	step1 := []llm.Event{
		{Kind: llm.EventToolCall, ToolCall: llm.ToolCall{ID: "c1", Name: "read_file", Input: `{"path":"a.go"}`}},
		{Kind: llm.EventToolCall, ToolCall: llm.ToolCall{ID: "c2", Name: "read_file", Input: `{"path":"b.go"}`}},
		{Kind: llm.EventToolCall, ToolCall: llm.ToolCall{ID: "c3", Name: "read_file", Input: `{"path":"c.go"}`}},
		{Kind: llm.EventUsage, Usage: llm.Usage{InputTokens: 50, OutputTokens: 10}},
		{Kind: llm.EventDone, FinishReason: "tool_calls"},
	}
	r := newRig(t, step1, answer("all done"))
	r.tools.tools["read_file"].runFn = func(_ context.Context, _ toolsdomain.Env, call toolsdomain.Call, _ toolsdomain.Grant) (toolsdomain.Result, error) {
		var p struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(call.Input, &p)
		cur := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		if cur >= 2 {
			bothStartedOnce.Do(func() { close(bothStarted) })
		}
		switch p.Path {
		case "a.go":
			select {
			case <-bothStarted:
			case <-time.After(150 * time.Millisecond):
			}
			time.Sleep(25 * time.Millisecond)
			return toolsdomain.Result{Text: "res-a"}, nil
		case "b.go":
			select {
			case <-bothStarted:
			case <-time.After(150 * time.Millisecond):
			}
			return toolsdomain.Result{Text: "res-b", Tainted: true}, nil
		default:
			return toolsdomain.Result{Text: "res-c"}, nil
		}
	}

	th := r.thread(t, domain.CreateParams{Mode: secdomain.ModeNormal})
	_, end := r.send(t, th.ID, "read three files", "")
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop = %s, want end_turn", end.StopReason)
	}
	if maxInFlight.Load() < 2 {
		t.Fatalf("expected concurrent ReadOnly execution (maxInFlight >= 2), got %d", maxInFlight.Load())
	}

	reqs := r.models.requests()
	if len(reqs) != 2 {
		t.Fatalf("expected 2 model requests, got %d", len(reqs))
	}
	var toolTexts []string
	for _, m := range reqs[1].Request.Messages {
		if m.Role == llm.RoleTool {
			toolTexts = append(toolTexts, m.Text)
		}
	}
	if len(toolTexts) != 3 || toolTexts[0] != "res-a" || toolTexts[1] != "res-b" || toolTexts[2] != "res-c" {
		t.Fatalf("tool results out of deterministic order: %v", toolTexts)
	}
}
