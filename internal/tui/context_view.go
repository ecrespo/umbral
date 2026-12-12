package tui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

const (
	keyAltC                 = "alt+c"
	statusCompactingContext = "compacting context…"
)

type contextUsageView struct {
	loading      bool
	err          error
	data         ports.ContextUsage
	indexSummary string
	scroll       int
}

type contextUsageLoadedMsg struct {
	threadID string
	data     ports.ContextUsage
	err      error
}

type contextIndexLoadedMsg struct {
	summary string
}

// ContextUsageOpen reports whether the Umbral Code Context Usage overlay is open (REQ-CTX-008).
func (m *Model) ContextUsageOpen() bool { return m.agent.contextUsage != nil }

func (m *Model) openContextUsageView() tea.Cmd {
	m.agent.trust = nil
	m.agent.providers = nil
	m.agent.traces = nil
	m.agent.models = nil
	m.agent.extensions = nil
	m.agent.usage = nil
	m.agent.contextPicker = nil
	m.agent.about = nil
	m.agent.palette = nil
	m.agent.activity = nil
	m.agent.sshTarget = nil
	m.agent.agentsMgr = nil
	m.agent.hooksMgr = nil
	m.agent.indexView = nil
	m.agent.onboarding = nil
	m.agent.settingsView = nil

	if m.agent.threadID == "" {
		m.agent.contextUsage = &contextUsageView{
			err: errors.New("no active thread yet — send a message or select a thread first"),
		}
		return nil
	}
	m.agent.contextUsage = &contextUsageView{loading: true}
	return tea.Batch(m.inspectContextCmd(m.agent.threadID), m.loadContextIndexSummaryCmd())
}

func (m *Model) loadContextIndexSummaryCmd() tea.Cmd {
	cli, ok := m.daemon.(ports.IndexClient)
	if !ok {
		return nil
	}
	root := m.activeRepoRoot()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		roots, err := cli.IndexStatus(ctx, root)
		if err != nil || len(roots) == 0 {
			return contextIndexLoadedMsg{}
		}
		r := roots[0]
		return contextIndexLoadedMsg{
			summary: fmt.Sprintf("%s · %s · %d files · %d chunks", r.State, r.Mode, r.FileCount, r.ChunkCount),
		}
	}
}

func (m *Model) contextIndexLoaded(msg contextIndexLoadedMsg) {
	if m.agent.contextUsage != nil {
		m.agent.contextUsage.indexSummary = msg.summary
	}
}

func (m *Model) inspectContextCmd(threadID string) tea.Cmd {
	insp, ok := m.daemon.(ports.ThreadContextInspector)
	if !ok {
		return func() tea.Msg {
			return contextUsageLoadedMsg{threadID: threadID, err: errors.New("daemon client does not support thread.context")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		data, err := insp.InspectThreadContext(ctx, threadID)
		return contextUsageLoadedMsg{threadID: threadID, data: data, err: err}
	}
}

func (m *Model) contextUsageLoaded(msg contextUsageLoadedMsg) {
	cv := m.agent.contextUsage
	if cv == nil {
		return
	}
	cv.loading = false
	cv.err = msg.err
	cv.data = msg.data
}

func (m *Model) handleContextUsageKey(msg tea.KeyPressMsg) tea.Cmd {
	cv := m.agent.contextUsage
	if cv == nil {
		return nil
	}
	switch msg.String() {
	case keyEsc, "q", keyAltC:
		m.agent.contextUsage = nil
		return nil
	case "r":
		if m.agent.threadID != "" {
			cv.loading = true
			cv.err = nil
			return m.inspectContextCmd(m.agent.threadID)
		}
		return nil
	case "c":
		if m.agent.threadID != "" && !m.agent.running && m.agent.queued == nil {
			m.status = statusCompactingContext
			return m.compactThreadCmd(m.agent.threadID, "")
		}
		return nil
	case "down", "j":
		cv.scroll++
		return nil
	case "up", "k":
		if cv.scroll > 0 {
			cv.scroll--
		}
		return nil
	}
	return nil
}

func (m *Model) renderContextUsageLines(width, height int) []string {
	cv := m.agent.contextUsage
	if cv == nil {
		return nil
	}
	rich := m.richChrome
	paint := func(code, s string) string {
		if !rich {
			return s
		}
		return code + s + sgrReset
	}

	lines := []string{
		paint(sgrBold+fgWhite, "└ Context Usage"),
		"",
	}
	if cv.loading {
		lines = append(lines, paint(fgMuted, "  Inspecting context window…"))
		lines = append(lines, "", paint(fgMuted, "  [Esc] Close"))
		return fitLines(lines, height)
	}
	if cv.err != nil {
		lines = append(lines, "  "+oneLine(cv.err.Error()))
		lines = append(lines, "", paint(fgMuted, "  [r] Retry   [Esc] Close"))
		return fitLines(lines, height)
	}

	d := cv.data
	gridCols := 25
	gridRows := 10
	if width >= 100 {
		gridCols = 30
	} else if width < 64 {
		gridCols = 18
		gridRows = 6
	}
	gridLines := buildContextDotGrid(d.Categories, d.WindowTokens, gridRows, gridCols, rich)
	legendLines := buildContextLegendLines(d, rich)

	// Side-by-side when wide enough; stacked on narrower panels.
	gridVisualWidth := gridCols * 2
	if width >= gridVisualWidth+40 {
		maxRows := max(len(gridLines), len(legendLines))
		for i := range maxRows {
			left := strings.Repeat(" ", gridVisualWidth)
			if i < len(gridLines) {
				left = gridLines[i]
			}
			right := ""
			if i < len(legendLines) {
				right = legendLines[i]
			}
			lines = append(lines, left+"   "+right)
		}
	} else {
		lines = append(lines, gridLines...)
		lines = append(lines, "")
		lines = append(lines, legendLines...)
	}

	// File breakdown sections.
	var fileLines []string
	if len(d.SkillFiles) > 0 {
		fileLines = append(fileLines, "", paint(sgrBold+fgWhite, "Skill files · /skill"))
		for _, f := range d.SkillFiles {
			fileLines = append(fileLines, fmt.Sprintf("  └ %s: %s tokens", oneLine(f.Path), formatShortTokens(f.Tokens)))
		}
	}
	if len(d.SystemFiles) > 0 {
		fileLines = append(fileLines, "", paint(sgrBold+fgWhite, "System files · auto-loaded"))
		for _, f := range d.SystemFiles {
			extra := ""
			if f.Detail != "" {
				extra = " (" + oneLine(f.Detail) + ")"
			}
			fileLines = append(fileLines, fmt.Sprintf("  └ %s: %s tokens%s", oneLine(f.Path), formatShortTokens(f.Tokens), extra))
		}
	}
	if len(d.WorkspaceFiles) > 0 {
		fileLines = append(fileLines, "", paint(sgrBold+fgWhite, "Workspace files · attached"))
		for _, f := range d.WorkspaceFiles {
			tag := ""
			if f.Detail != "" {
				tag = " [" + oneLine(f.Detail) + "]"
			}
			fileLines = append(fileLines, fmt.Sprintf("  └ %s%s: %s tokens", oneLine(f.Path), tag, formatShortTokens(f.Tokens)))
		}
	}
	if len(d.Subagents) > 0 {
		fileLines = append(fileLines, "", paint(sgrBold+fgWhite, "Subagents · delegated (REQ-AGP-006)"))
		for _, s := range d.Subagents {
			wt := ""
			if s.WorktreeID != "" {
				wt = " · wt:" + oneLine(s.WorktreeID)
			}
			modelStr := oneLine(s.Model)
			if modelStr == "" {
				modelStr = "default"
			}
			fileLines = append(fileLines, fmt.Sprintf("  └ %s (%s) · %s · %s tokens%s",
				oneLine(s.AgentProfile), oneLine(s.State), modelStr, formatShortTokens(s.TokensUsed), wt))
		}
	}

	if cv.indexSummary != "" {
		fileLines = append(fileLines, "", paint(sgrBold+fgWhite, "Semantic Index · /index"))
		fileLines = append(fileLines, "  └ "+oneLine(cv.indexSummary))
	}

	all := append(lines, fileLines...)
	footer := paint(fgMuted, "[c] Compact now   [r] Refresh   [↑/↓] Scroll   [Esc] Close")

	bodyRoom := max(height-2, 1)
	maxScroll := max(len(all)-bodyRoom, 0)
	if cv.scroll > maxScroll {
		cv.scroll = maxScroll
	}
	visible := all[cv.scroll:]
	if len(visible) > bodyRoom {
		visible = visible[:bodyRoom]
	}
	out := make([]string, 0, len(visible)+2)
	out = append(out, visible...)
	out = append(out, "", footer)
	return out
}

func buildContextLegendLines(d ports.ContextUsage, rich bool) []string {
	paint := func(code, s string) string {
		if !rich {
			return s
		}
		return code + s + sgrReset
	}
	model := d.Model
	if model == "" {
		model = d.ModelClass
	}
	if model == "" {
		model = "default"
	}
	acLine := fmt.Sprintf("Auto-compact at server default (%s · %.1f%%)",
		formatShortTokens(d.AutoCompactTokens), d.AutoCompactPercent)
	if d.AutoCompactConfigured {
		acLine = fmt.Sprintf("Auto-compact at %s tokens (%.1f%%)",
			formatShortTokens(d.AutoCompactTokens), d.AutoCompactPercent)
	}
	out := make([]string, 0, 5+len(d.Categories))
	out = append(out,
		paint(sgrBold+fgText, fmt.Sprintf("%s · %s/%s tokens (%.1f%%)",
			oneLine(model), formatShortTokens(d.UsedTokens), formatShortTokens(d.WindowTokens), d.UsedPercent)),
	)
	if d.AgentProfile != "" {
		out = append(out, paint(fgCyan, "Agent profile: "+oneLine(d.AgentProfile)))
	}
	out = append(out,
		acLine,
		paint(fgMuted, "Override: [agents] compact_threshold_tokens · /compact"),
		paint(sgrBold+fgWhite, "Token usage by category"),
	)
	for _, cat := range d.Categories {
		glyph := contextCategoryGlyph(cat.Key, rich)
		out = append(out, fmt.Sprintf("%s %s: %s tokens (%.1f%%)",
			glyph, cat.Label, formatShortTokens(cat.Tokens), cat.Percent))
	}
	return out
}

func buildContextDotGrid(cats []ports.ContextCategory, windowTokens int64, rows, cols int, rich bool) []string {
	totalCells := rows * cols
	if totalCells <= 0 {
		return nil
	}
	order := []string{
		"system_prompt", "system_tools", "rules", "workspace", "skills", "mcp_tools",
		"compaction_summary", "user_messages", "agent_responses", "tool_calls",
	}
	byKey := make(map[string]ports.ContextCategory, len(cats))
	for _, c := range cats {
		byKey[c.Key] = c
	}

	cells := make([]string, 0, totalCells)
	for _, key := range order {
		c, ok := byKey[key]
		if !ok || c.Tokens <= 0 || windowTokens <= 0 {
			continue
		}
		n := int(math.Round(float64(c.Tokens) * float64(totalCells) / float64(windowTokens)))
		if n < 1 {
			n = 1
		}
		glyph := contextCategoryGlyph(key, rich)
		for range n {
			if len(cells) >= totalCells {
				break
			}
			cells = append(cells, glyph)
		}
	}
	freeGlyph := contextCategoryGlyph("free_space", rich)
	for len(cells) < totalCells {
		cells = append(cells, freeGlyph)
	}

	lines := make([]string, 0, rows)
	for r := range rows {
		var b strings.Builder
		for c := range cols {
			if c > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(cells[r*cols+c])
		}
		lines = append(lines, b.String())
	}
	return lines
}

func contextCategoryGlyph(key string, rich bool) string {
	glyph := "●"
	var color string
	switch key {
	case "user_messages":
		color = "\x1b[38;2;96;165;250m" // #60A5FA blue
	case "agent_responses":
		color = fgGreen
	case "tool_calls":
		color = fgAmber
	case "system_prompt":
		color = fgMuted
	case "system_tools":
		color = fgIndigo
	case "rules":
		color = "\x1b[38;2;192;132;252m" // #C084FC purple
	case "workspace":
		color = fgCyan
	case "skills":
		color = fgArch
	case "mcp_tools":
		color = "\x1b[38;2;45;212;191m" // #2DD4BF teal
	case "compaction_summary":
		color = fgGold
	default:
		glyph = "□"
		color = fgDiv
	}
	if !rich {
		return glyph
	}
	return color + glyph + sgrReset
}

func formatShortTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000.0)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000.0)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func fitLines(lines []string, height int) []string {
	if height > 0 && len(lines) > height {
		return lines[:height]
	}
	return lines
}
