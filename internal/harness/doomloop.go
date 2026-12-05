package harness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/ecrespo/umbral/internal/harness/domain"
	"github.com/ecrespo/umbral/internal/harness/ports"
)

// DoomLoopMiddleware detects repeated identical or 2-step oscillating tool calls within a
// sliding window: it injects one structured corrective directive first, and if thrashing
// persists it aborts the turn with stop_reason = doom_loop (REQ-HRN-002).
type DoomLoopMiddleware struct {
	ports.BaseMiddleware
	threshold int
	window    int

	mu    sync.Mutex
	turns map[string]*doomState
}

type doomState struct {
	history []string
	nudged  bool
}

// NewDoomLoopMiddleware builds a DoomLoopMiddleware with the given threshold and window.
// Threshold <= 0 disables detection.
func NewDoomLoopMiddleware(threshold, window int) *DoomLoopMiddleware {
	if window <= 0 {
		window = domain.DefaultDoomLoopWindow
	}
	return &DoomLoopMiddleware{
		threshold: threshold,
		window:    window,
		turns:     make(map[string]*doomState),
	}
}

// Name implements ports.Middleware.
func (*DoomLoopMiddleware) Name() string { return "doom_loop" }

// BeforeTurn resets sliding-window tracking for the incoming turn.
func (m *DoomLoopMiddleware) BeforeTurn(_ context.Context, tc *domain.TurnContext) error {
	if tc == nil || tc.TurnID == "" {
		return nil
	}
	m.mu.Lock()
	m.turns[tc.TurnID] = &doomState{}
	m.mu.Unlock()
	return nil
}

// AfterTool records the normalized call fingerprint and detects cycles or A↔B oscillation.
func (m *DoomLoopMiddleware) AfterTool(_ context.Context, ev *domain.ToolEvent) error {
	if m.threshold <= 0 || ev == nil || ev.Turn == nil {
		return nil
	}
	fp := toolFingerprint(ev.Tool, ev.ArgsJSON, ev.Status, ev.Error)

	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.turns[ev.Turn.TurnID]
	if st == nil {
		st = &doomState{}
		m.turns[ev.Turn.TurnID] = st
	}
	st.history = append(st.history, fp)
	if len(st.history) > m.window {
		st.history = st.history[len(st.history)-m.window:]
	}

	if !hasCycle(st.history, m.threshold) {
		return nil
	}
	if !st.nudged {
		st.nudged = true
		// Clear half the window so the agent gets a clean chance to change strategy.
		st.history = st.history[len(st.history)/2:]
		ev.InjectedDirective = fmt.Sprintf(
			"Doom-loop guard: you repeated %q with equivalent arguments/outcome %d times. "+
				"Stop repeating this call; inspect the root cause differently, try an alternative approach, "+
				"or explain the blocker concisely to the user.",
			ev.Tool, m.threshold,
		)
		return nil
	}
	ev.AbortStopReason = domain.StopDoomLoop
	return nil
}

func hasCycle(hist []string, threshold int) bool {
	if len(hist) < threshold {
		return false
	}
	// 1. Same fingerprint appearing >= threshold times in the sliding window.
	counts := make(map[string]int, len(hist))
	for _, h := range hist {
		counts[h]++
		if counts[h] >= threshold {
			return true
		}
	}
	// 2. 2-step oscillation (A, B, A, B, ...) repeated threshold times across 2*threshold tail.
	if len(hist) >= 2*threshold {
		tail := hist[len(hist)-2*threshold:]
		a, b := tail[0], tail[1]
		if a != b {
			oscillating := true
			for i := 0; i < len(tail); i += 2 {
				if tail[i] != a || tail[i+1] != b {
					oscillating = false
					break
				}
			}
			if oscillating {
				return true
			}
		}
	}
	return false
}

func toolFingerprint(tool, argsJSON, status, errMsg string) string {
	canonArgs := strings.TrimSpace(argsJSON)
	var parsed any
	if canonArgs != "" && json.Unmarshal([]byte(canonArgs), &parsed) == nil {
		if b, err := json.Marshal(parsed); err == nil {
			canonArgs = string(b)
		}
	}
	// Normalize error line so transient line numbers/timestamps don't hide identical loops.
	errHead, _, _ := strings.Cut(strings.TrimSpace(errMsg), "\n")
	sum := sha256.Sum256([]byte(tool + "|" + canonArgs + "|" + status + "|" + errHead))
	return hex.EncodeToString(sum[:8])
}
