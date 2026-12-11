package sessions

import (
	"testing"

	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/sessions/ports"
)

func TestOSC94CoalescesAndPopulatesPaneProgress_REQ_INT_008(t *testing.T) {
	t.Parallel()

	b := bus.New()
	sub := b.SubscribeBuffered(64, ports.KindSessionProgress)
	defer sub.Close()

	svc := &Service{
		cfg:  Config{Bus: b},
		live: map[string]*liveSession{},
	}
	live := &liveSession{
		session: domain.Session{ID: "ses_prog"},
	}
	svc.live["ses_prog"] = live

	// Emit a rapid burst of 15 normal percentage ticks within <100ms.
	events := make([]domain.Event, 0, 15)
	for pct := 1; pct <= 15; pct++ {
		events = append(events, domain.Event{
			Kind:     domain.EventProgress,
			Progress: domain.Progress{State: domain.ProgressNormal, Percent: pct * 5},
		})
	}
	svc.noteOSCStatus(live, events)

	// LiveProgress must always return the exact latest value (75%).
	st, pct, ok := svc.LiveProgress("ses_prog")
	if !ok || st != "normal" || pct != 75 {
		t.Fatalf("LiveProgress = (%q, %d, %v), want (normal, 75, true)", st, pct, ok)
	}

	// Only 1 coalesced bus event should have been emitted for the burst (≤10 Hz ceiling).
	var got []ports.SessionProgress
	for {
		select {
		case ev := <-sub.C():
			got = append(got, ev.(ports.SessionProgress))
		default:
			goto drained1
		}
	}
drained1:
	if len(got) != 1 {
		t.Fatalf("burst emitted %d progress events, want 1 coalesced event", len(got))
	}

	// State transitions (normal -> error -> none) must emit immediately without waiting 100ms.
	svc.noteOSCStatus(live, []domain.Event{
		{Kind: domain.EventProgress, Progress: domain.Progress{State: domain.ProgressError, Percent: 80}},
		{Kind: domain.EventProgress, Progress: domain.Progress{State: domain.ProgressNone, Percent: 0}},
	})
	var transitions []ports.SessionProgress
	for {
		select {
		case ev := <-sub.C():
			transitions = append(transitions, ev.(ports.SessionProgress))
		default:
			goto drained2
		}
	}
drained2:
	if len(transitions) != 2 || transitions[0].Progress.State != domain.ProgressError || transitions[1].Progress.State != domain.ProgressNone {
		t.Fatalf("state transitions = %+v, want [error, none]", transitions)
	}

	// Cleared progress reports ok=false.
	if st, pct, ok := svc.LiveProgress("ses_prog"); ok || st != "" || pct != 0 {
		t.Fatalf("after clear LiveProgress = (%q, %d, %v), want ('', 0, false)", st, pct, ok)
	}
}
