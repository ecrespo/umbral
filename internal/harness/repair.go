package harness

import (
	"context"
	"fmt"
	"sync"

	"github.com/ecrespo/umbral/internal/harness/domain"
	"github.com/ecrespo/umbral/internal/harness/ports"
)

// ToolRepairMiddleware implements bounded sliding-window tool-call repair: it allows up to
// consecutiveMax consecutive invalid tool calls and perTurnMax total invalid calls per turn,
// resetting the consecutive counter whenever any valid tool call succeeds (REQ-HRN-003).
type ToolRepairMiddleware struct {
	ports.BaseMiddleware
	consecutiveMax int
	perTurnMax     int

	mu    sync.Mutex
	turns map[string]*repairState
}

type repairState struct {
	consecutive int
	total       int
}

// NewToolRepairMiddleware builds a sliding-window repair middleware.
func NewToolRepairMiddleware(consecutiveMax, perTurnMax int) *ToolRepairMiddleware {
	if consecutiveMax <= 0 {
		consecutiveMax = domain.DefaultToolRepairConsecutive
	}
	if perTurnMax < consecutiveMax {
		perTurnMax = max(domain.DefaultToolRepairPerTurn, consecutiveMax)
	}
	return &ToolRepairMiddleware{
		consecutiveMax: consecutiveMax,
		perTurnMax:     perTurnMax,
		turns:          make(map[string]*repairState),
	}
}

// Name implements ports.Middleware.
func (*ToolRepairMiddleware) Name() string { return "tool_repair" }

// BeforeTurn resets counters for the incoming turn.
func (m *ToolRepairMiddleware) BeforeTurn(_ context.Context, tc *domain.TurnContext) error {
	if tc == nil || tc.TurnID == "" {
		return nil
	}
	m.mu.Lock()
	m.turns[tc.TurnID] = &repairState{}
	m.mu.Unlock()
	return nil
}

// AfterTool tracks invalid-arg events and injects repair guidance or aborts on budget exhaustion.
func (m *ToolRepairMiddleware) AfterTool(_ context.Context, ev *domain.ToolEvent) error {
	if ev == nil || ev.Turn == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.turns[ev.Turn.TurnID]
	if st == nil {
		st = &repairState{}
		m.turns[ev.Turn.TurnID] = st
	}
	if !ev.InvalidArgs {
		if ev.Status == "ok" {
			st.consecutive = 0
		}
		return nil
	}

	st.consecutive++
	st.total++
	if st.consecutive > m.consecutiveMax || st.total > m.perTurnMax {
		ev.AbortStopReason = "tool_error"
		return nil
	}
	ev.InjectedDirective = fmt.Sprintf(
		"Tool call repair (%d/%d consecutive, %d/%d turn): %s failed validation (%s). "+
			"Re-emit a single valid JSON object matching %s's input schema.",
		st.consecutive, m.consecutiveMax, st.total, m.perTurnMax, ev.Tool, ev.Error, ev.Tool,
	)
	return nil
}
