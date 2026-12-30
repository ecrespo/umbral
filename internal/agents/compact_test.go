package agents

import (
	"errors"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	harnessdomain "github.com/ecrespo/umbral/internal/harness/domain"
)

func TestManualCompactSummarizesAndPersistsCheckpoint_REQ_CTX_004(t *testing.T) {
	t.Parallel()

	r := newRig(t, answer("Summary: moved 42 PDFs; remaining README updates in Cloud_DevOps."), answer("continuing now"))
	r.rt.cfg.HarnessProfile = harnessdomain.DefaultProfile()
	th := r.thread(t, domain.CreateParams{Model: "gemini/gemini-3.1-flash-lite"})
	for range 6 {
		r.store.messages = append(r.store.messages,
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_old", Role: domain.RoleUser, Content: strings.Repeat("classify pdf ", 40)},
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_old", Role: domain.RoleAssistant, Content: strings.Repeat("moved file ", 40)},
		)
	}

	res, err := r.rt.Compact(t.Context(), ports.CompactParams{
		ThreadID: th.ID,
		Focus:    "keep remaining README list",
	})
	if err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if !res.Compacted || res.BeforeTokens <= res.AfterTokens || res.AfterTokens <= 0 {
		t.Fatalf("unexpected CompactResult: %+v", res)
	}
	if !strings.Contains(res.SummaryPreview, "moved 42 PDFs") {
		t.Fatalf("SummaryPreview = %q", res.SummaryPreview)
	}

	// Verify focus was passed to the summarizing prompt.
	reqs := r.models.requests()
	if len(reqs) != 1 || !strings.Contains(reqs[0].Request.System, "keep remaining README list") {
		t.Fatalf("expected focus in summarizer system prompt: %+v", reqs)
	}

	// Verify RoleSystemNote was persisted and context.compacted was published after it.
	msgs, _ := r.store.Messages(t.Context(), th.ID)
	last := msgs[len(msgs)-1]
	if last.Role != domain.RoleSystemNote || !strings.Contains(last.Content, "moved 42 PDFs") {
		t.Fatalf("expected RoleSystemNote persisted at tail, got %+v", last)
	}
	var compactedEv *ports.ContextCompacted
	for _, ev := range r.bus.events() {
		if c, ok := ev.(ports.ContextCompacted); ok {
			compactedEv = &c
		}
	}
	if compactedEv == nil || compactedEv.ThreadID != th.ID || compactedEv.BeforeTokens != res.BeforeTokens || compactedEv.AfterTokens != res.AfterTokens {
		t.Fatalf("context.compacted event = %+v, want matching %+v", compactedEv, res)
	}

	// Compacting immediately again (0 messages after checkpoint) is a no-op with compacted=false.
	again, err := r.rt.Compact(t.Context(), ports.CompactParams{ThreadID: th.ID})
	if err != nil {
		t.Fatalf("second Compact: %v", err)
	}
	if again.Compacted || again.BeforeTokens != again.AfterTokens {
		t.Fatalf("expected second Compact to be a no-op, got %+v", again)
	}

	// Next turn reuses the persisted checkpoint without re-sending pre-checkpoint messages.
	_, end := r.send(t, th.ID, "update Cloud_DevOps README", "")
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop = %s, want end_turn", end.StopReason)
	}
	reqs = r.models.requests()
	if len(reqs) != 2 {
		t.Fatalf("expected 2 total model calls (1 compact + 1 next turn), got %d", len(reqs))
	}
	nextMsgs := reqs[1].Request.Messages
	if len(nextMsgs) != 2 || !strings.Contains(nextMsgs[0].Text, "moved 42 PDFs") || nextMsgs[1].Text != "update Cloud_DevOps README" {
		t.Fatalf("next turn messages = %+v, want [checkpoint, user]", nextMsgs)
	}
}

func TestManualCompactValidationAndConflict_REQ_CTX_004(t *testing.T) {
	t.Parallel()

	r := newRig(t)
	if _, err := r.rt.Compact(t.Context(), ports.CompactParams{}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("empty thread_id: got %v, want ErrValidation", err)
	}
	if _, err := r.rt.Compact(t.Context(), ports.CompactParams{ThreadID: "thr_missing"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing thread: got %v, want ErrNotFound", err)
	}

	th := r.thread(t, domain.CreateParams{})
	if _, err := r.rt.Compact(t.Context(), ports.CompactParams{ThreadID: th.ID, Focus: strings.Repeat("x", MaxCompactFocusChars+1)}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("oversized focus: got %v, want ErrValidation", err)
	}

	// Running thread returns ErrConflict.
	r.store.mu.Lock()
	running := r.store.threads[th.ID]
	running.State = domain.StateRunning
	r.store.threads[th.ID] = running
	r.store.mu.Unlock()
	if _, err := r.rt.Compact(t.Context(), ports.CompactParams{ThreadID: th.ID}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("running thread: got %v, want ErrConflict", err)
	}
}

func TestManualCompactAllowedWhenBudgetExceeded_REQ_CTX_004(t *testing.T) {
	t.Parallel()

	r := newRig(t, answer("compact summary even at budget cap"))
	th := r.thread(t, domain.CreateParams{BudgetTokens: 1000})
	r.store.mu.Lock()
	spent := r.store.threads[th.ID]
	spent.TokensUsed = 1200 // already past budget
	r.store.threads[th.ID] = spent
	r.store.mu.Unlock()
	for range 4 {
		r.store.messages = append(r.store.messages,
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_1", Role: domain.RoleUser, Content: strings.Repeat("a", 300)},
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_1", Role: domain.RoleAssistant, Content: strings.Repeat("b", 300)},
		)
	}
	res, err := r.rt.Compact(t.Context(), ports.CompactParams{ThreadID: th.ID})
	if err != nil {
		t.Fatalf("Compact at budget cap should succeed, got %v", err)
	}
	if !res.Compacted {
		t.Fatalf("expected compacted=true, got %+v", res)
	}
}

func TestManualCompactFoldsPostCheckpointMessagesEvenBelowFour_REQ_CTX_004(t *testing.T) {
	t.Parallel()

	r := newRig(t, answer("COMPLETED: scanned + moved.\nNEXT ACTION: update README."))
	th := r.thread(t, domain.CreateParams{BudgetTokens: 1000})
	r.store.mu.Lock()
	r.store.messages = append(r.store.messages,
		domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_1", Role: domain.RoleSystemNote, Content: "COMPLETED: scanned.\nNEXT ACTION: move."},
		domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_2", Role: domain.RoleAssistant, Content: "moved the pdf"},
	)
	r.store.mu.Unlock()

	res, err := r.rt.Compact(t.Context(), ports.CompactParams{ThreadID: th.ID})
	if err != nil {
		t.Fatalf("Compact with 1 post-checkpoint msg failed: %v", err)
	}
	if !res.Compacted {
		t.Fatalf("expected post-checkpoint message to be folded into updated summary, got %+v", res)
	}
}

// TestCompactDisablesReasoningAndExtendsTimeoutForLocalModels_REQ_CTX_004 verifies that
// compaction requests disable thinking (`Reasoning: "off"`) so local Ollama reasoning models
// do not spend their timeout thinking, and grant local models a longer summary timeout than
// the 25s remote fast budget.
func TestCompactDisablesReasoningAndExtendsTimeoutForLocalModels_REQ_CTX_004(t *testing.T) {
	t.Parallel()

	r := newRig(t, answer("USER GOAL: upgrade repo\nCOMPLETED: phase 1\nNEXT ACTION: phase 2"))
	r.models.local = true
	th := r.thread(t, domain.CreateParams{Model: "ollama/qwen4:35b-a3b"})
	r.store.mu.Lock()
	for range 4 {
		r.store.messages = append(r.store.messages,
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_1", Role: domain.RoleUser, Content: strings.Repeat("audit ", 80)},
			domain.Message{ID: newID("msg"), ThreadID: th.ID, TurnID: "trn_1", Role: domain.RoleAssistant, Content: strings.Repeat("found ", 80)},
		)
	}
	r.store.mu.Unlock()

	if _, err := r.rt.Compact(t.Context(), ports.CompactParams{ThreadID: th.ID}); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	reqs := r.models.requests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %d, want 1", len(reqs))
	}
	if reqs[0].Request.Reasoning != "off" {
		t.Fatalf("compaction Reasoning = %q, want %q", reqs[0].Request.Reasoning, "off")
	}
	if localSummaryTimeout <= fastSummaryTimeout {
		t.Fatalf("localSummaryTimeout (%v) must exceed fastSummaryTimeout (%v)", localSummaryTimeout, fastSummaryTimeout)
	}
}
