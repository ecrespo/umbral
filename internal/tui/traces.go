package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

// tracesView is the Trace Inspector & Annotator overlay inside the agent panel (alt+t,
// REQ-TRC-002).
type tracesView struct {
	items    []ports.TraceTurn
	selected int
	detail   *ports.TraceDetail
	loading  bool
	note     string
}

type (
	tracesLoadedMsg struct {
		items []ports.TraceTurn
		err   error
	}
	traceDetailLoadedMsg struct {
		detail ports.TraceDetail
		err    error
	}
	traceAnnotatedMsg struct {
		ann ports.TraceAnnotation
		err error
	}
)

// TracesViewOpen reports whether the TUI Trace Inspector overlay is open.
func (m *Model) TracesViewOpen() bool { return m.agent.traces != nil }

func (m *Model) openTracesView() tea.Cmd {
	m.agent.trust = nil
	m.agent.providers = nil
	m.agent.models = nil
	m.agent.usage = nil
	m.agent.about = nil
	m.agent.extensions = nil
	m.agent.traces = &tracesView{loading: true}
	return m.loadTracesCmd()
}

func (m *Model) closeTracesView() {
	m.agent.traces = nil
}

func (m *Model) loadTracesCmd() tea.Cmd {
	daemon := m.daemon
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		items, err := daemon.TraceList(ctx, 25)
		return tracesLoadedMsg{items: items, err: err}
	}
}

func (m *Model) loadTraceDetailCmd(traceID string) tea.Cmd {
	daemon := m.daemon
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		det, err := daemon.TraceGet(ctx, traceID)
		return traceDetailLoadedMsg{detail: det, err: err}
	}
}

func (m *Model) annotateTraceCmd(traceID, label string, score float64) tea.Cmd {
	daemon := m.daemon
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		s := score
		ann, err := daemon.TraceAnnotate(ctx, traceID, label, &s, "")
		return traceAnnotatedMsg{ann: ann, err: err}
	}
}

func (m *Model) tracesLoaded(msg tracesLoadedMsg) {
	tv := m.agent.traces
	if tv == nil {
		return
	}
	tv.loading = false
	if msg.err != nil {
		tv.note = "trace list failed: " + oneLine(msg.err.Error())
		return
	}
	tv.items = msg.items
	if tv.selected >= len(tv.items) {
		tv.selected = max(len(tv.items)-1, 0)
	}
}

func (m *Model) traceDetailLoaded(msg traceDetailLoadedMsg) {
	tv := m.agent.traces
	if tv == nil {
		return
	}
	if msg.err != nil {
		tv.note = "trace get failed: " + oneLine(msg.err.Error())
		return
	}
	d := msg.detail
	tv.detail = &d
}

func (m *Model) traceAnnotated(msg traceAnnotatedMsg) tea.Cmd {
	tv := m.agent.traces
	if tv == nil {
		return nil
	}
	if msg.err != nil {
		tv.note = "annotate failed: " + oneLine(msg.err.Error())
		return nil
	}
	tv.note = fmt.Sprintf("annotated %s as %s", msg.ann.TraceID, msg.ann.Label)
	return m.loadTraceDetailCmd(msg.ann.TraceID)
}

func (m *Model) currentTrace() (ports.TraceTurn, bool) {
	tv := m.agent.traces
	if tv == nil || len(tv.items) == 0 || tv.selected < 0 || tv.selected >= len(tv.items) {
		return ports.TraceTurn{}, false
	}
	return tv.items[tv.selected], true
}

func (m *Model) handleTracesKey(msg tea.KeyPressMsg) tea.Cmd {
	tv := m.agent.traces
	if tv == nil {
		return nil
	}
	switch msg.String() {
	case keyEsc, keyAltT:
		m.closeTracesView()
		return nil
	case keyUp, "k":
		if tv.selected > 0 {
			tv.selected--
		}
		return nil
	case keyDown, "j":
		if tv.selected+1 < len(tv.items) {
			tv.selected++
		}
		return nil
	case keyEnter:
		if cur, ok := m.currentTrace(); ok {
			return m.loadTraceDetailCmd(cur.TraceID)
		}
		return nil
	case "p":
		if cur, ok := m.currentTrace(); ok {
			return m.annotateTraceCmd(cur.TraceID, "pass", 1.0)
		}
		return nil
	case "f":
		if cur, ok := m.currentTrace(); ok {
			return m.annotateTraceCmd(cur.TraceID, "fail", 0.0)
		}
		return nil
	case "r":
		tv.loading = true
		return m.loadTracesCmd()
	}
	return nil
}

func (m *Model) renderTracesLines(width, room int) []string {
	tv := m.agent.traces
	if tv == nil {
		return nil
	}
	lines := []string{
		truncate("Traces Inspector  [j/k:move enter:inspect p:pass f:fail r:refresh esc:close]", width),
	}
	if tv.note != "" {
		lines = append(lines, truncate("  "+sanitize(tv.note), width))
	}
	if tv.loading {
		lines = append(lines, "  loading traces...")
	} else if len(tv.items) == 0 {
		lines = append(lines, "  no local traces recorded")
	} else {
		for i, t := range tv.items {
			cursor := "  "
			if i == tv.selected {
				cursor = "> "
			}
			row := fmt.Sprintf("%s%s  %s (%s)  steps=%d  $%.4f",
				cursor, sanitize(t.TurnID), sanitize(t.Status), sanitize(t.StopReason), t.Steps, float64(t.CostMicroUSD)/1_000_000)
			lines = append(lines, truncate(row, width))
		}
	}
	if tv.detail != nil {
		lines = append(lines, truncate("  --- Trace "+sanitize(tv.detail.Turn.TraceID)+" ---", width))
		for _, sp := range tv.detail.Spans {
			lines = append(lines, truncate(fmt.Sprintf("    [%s] %s (%s)", sanitize(sp.Kind), sanitize(sp.Name), sanitize(sp.Status)), width))
		}
		for _, ann := range tv.detail.Annotations {
			lines = append(lines, truncate(fmt.Sprintf("    @%s %s", sanitize(ann.Label), sanitize(ann.Comment)), width))
		}
	}
	if len(lines) > room && room > 0 {
		lines = lines[:room]
	}
	return lines
}
