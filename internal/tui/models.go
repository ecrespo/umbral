package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

// modelsView is the interactive Provider → Model picker overlay inside the agent panel
// (`alt+m`, REQ-AGT-010, REQ-LLM-002). Users switch providers with left/right/tab and pick
// any discovered model for that provider with up/down + enter.
const providerFilterAll = "all"

type modelsView struct {
	items         []ports.ModelInfo
	providers     []string // ["all", "gemini", "ollama", ...]
	providerIdx   int
	selected      int
	loading       bool
	note          string
	initialFilter string
}

type (
	modelsLoadedMsg struct {
		items []ports.ModelInfo
		err   error
	}
	defaultModelLoadedMsg struct {
		model string
	}
	modelSelectedMsg struct {
		model string
		err   error
	}
)

// ModelsViewOpen reports whether the Provider & Model picker overlay is currently open.
func (m *Model) ModelsViewOpen() bool { return m.agent.models != nil }

// SelectedModel reports the active provider/model string (e.g. "ollama/gpt-oss:20b").
func (m *Model) SelectedModel() string { return m.selectedModel }

func (m *Model) openModelsView(filterProvider string) tea.Cmd {
	m.agent.trust = nil
	m.agent.providers = nil
	m.agent.traces = nil
	m.agent.extensions = nil
	m.agent.usage = nil
	m.agent.about = nil
	m.agent.models = &modelsView{
		loading:       true,
		initialFilter: filterProvider,
	}
	return m.loadModelsCmd(false)
}

func (m *Model) closeModelsView() {
	m.agent.models = nil
}

func (m *Model) loadModelsCmd(refresh bool) tea.Cmd {
	sel, ok := m.daemon.(ports.ModelSelector)
	if !ok {
		return func() tea.Msg {
			return modelsLoadedMsg{err: fmt.Errorf("model selection is not supported by this daemon")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		items, err := sel.Models(ctx, refresh)
		return modelsLoadedMsg{items: items, err: err}
	}
}

func (m *Model) loadDefaultModelCmd() tea.Cmd {
	sel, ok := m.daemon.(ports.ModelSelector)
	if !ok {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		model, err := sel.DefaultModel(ctx)
		if err != nil {
			return defaultModelLoadedMsg{}
		}
		return defaultModelLoadedMsg{model: model}
	}
}

func (m *Model) setThreadModelCmd(threadID, model string) tea.Cmd {
	sel, ok := m.daemon.(ports.ModelSelector)
	if !ok {
		return func() tea.Msg { return modelSelectedMsg{model: model} }
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := sel.SetThreadModel(ctx, threadID, model)
		return modelSelectedMsg{model: model, err: err}
	}
}

func (m *Model) defaultModelLoaded(msg defaultModelLoadedMsg) {
	if msg.model != "" && m.selectedModel == "" {
		m.selectedModel = msg.model
	}
}

func (m *Model) modelsLoaded(msg modelsLoadedMsg) {
	mv := m.agent.models
	if mv == nil {
		return
	}
	mv.loading = false
	if msg.err != nil {
		mv.note = "model list failed: " + oneLine(msg.err.Error())
		return
	}
	mv.items = append([]ports.ModelInfo(nil), msg.items...)
	sort.Slice(mv.items, func(i, j int) bool {
		if mv.items[i].Provider != mv.items[j].Provider {
			return mv.items[i].Provider < mv.items[j].Provider
		}
		return mv.items[i].ID < mv.items[j].ID
	})

	seen := map[string]bool{}
	var provs []string
	for _, it := range mv.items {
		p := it.Provider
		if p == "" {
			p, _ = splitProviderModel(it.ID)
		}
		if p != "" && !seen[p] {
			seen[p] = true
			provs = append(provs, p)
		}
	}
	sort.Strings(provs)
	mv.providers = append([]string{providerFilterAll}, provs...)

	if mv.initialFilter != "" {
		for i, p := range mv.providers {
			if p == mv.initialFilter {
				mv.providerIdx = i
				break
			}
		}
		mv.initialFilter = ""
	}
	if mv.providerIdx >= len(mv.providers) {
		mv.providerIdx = 0
	}
	mv.selectActiveOrFirst(m.selectedModel)
}

func (mv *modelsView) activeProvider() string {
	if len(mv.providers) == 0 || mv.providerIdx < 0 || mv.providerIdx >= len(mv.providers) {
		return providerFilterAll
	}
	return mv.providers[mv.providerIdx]
}

func (mv *modelsView) filtered() []ports.ModelInfo {
	prov := mv.activeProvider()
	if prov == providerFilterAll {
		return mv.items
	}
	out := make([]ports.ModelInfo, 0, len(mv.items))
	for _, it := range mv.items {
		p := it.Provider
		if p == "" {
			p, _ = splitProviderModel(it.ID)
		}
		if p == prov {
			out = append(out, it)
		}
	}
	return out
}

func (mv *modelsView) selectActiveOrFirst(activeModel string) {
	list := mv.filtered()
	if len(list) == 0 {
		mv.selected = 0
		return
	}
	for i, it := range list {
		if it.ID == activeModel {
			mv.selected = i
			return
		}
	}
	if mv.selected >= len(list) {
		mv.selected = 0
	}
}

func (m *Model) modelSelected(msg modelSelectedMsg) {
	if msg.err != nil {
		if m.agent.models != nil {
			m.agent.models.note = "switch failed: " + oneLine(msg.err.Error())
		} else {
			m.status = "model switch failed: " + oneLine(msg.err.Error())
		}
		return
	}
	m.selectedModel = msg.model
	m.modelUserSelected = true
	m.saveRepoModel(m.sessionStartCWD(), msg.model)
	m.closeModelsView()
	m.status = "active model: " + msg.model
}

func (m *Model) handleModelsKey(msg tea.KeyPressMsg) tea.Cmd {
	mv := m.agent.models
	if mv == nil {
		return nil
	}
	list := mv.filtered()
	switch msg.String() {
	case keyEsc, keyAltM:
		m.closeModelsView()
		return nil
	case keyLeft, "h", "shift+tab":
		if len(mv.providers) > 1 {
			mv.providerIdx = (mv.providerIdx - 1 + len(mv.providers)) % len(mv.providers)
			mv.selected = 0
			mv.selectActiveOrFirst(m.selectedModel)
		}
		return nil
	case keyRight, "l", keyTab:
		if len(mv.providers) > 1 {
			mv.providerIdx = (mv.providerIdx + 1) % len(mv.providers)
			mv.selected = 0
			mv.selectActiveOrFirst(m.selectedModel)
		}
		return nil
	case keyUp, "k":
		if mv.selected > 0 {
			mv.selected--
		}
		return nil
	case keyDown, "j":
		if mv.selected+1 < len(list) {
			mv.selected++
		}
		return nil
	case "r":
		mv.loading = true
		mv.note = "refreshing models…"
		return m.loadModelsCmd(true)
	case keyEnter:
		if len(list) == 0 || mv.selected < 0 || mv.selected >= len(list) {
			return nil
		}
		chosen := list[mv.selected].ID
		if m.agent.threadID != "" {
			mv.note = "switching to " + chosen + "…"
			return m.setThreadModelCmd(m.agent.threadID, chosen)
		}
		m.selectedModel = chosen
		m.modelUserSelected = true
		m.saveRepoModel(m.sessionStartCWD(), chosen)
		m.closeModelsView()
		m.status = "active model: " + chosen
		return nil
	}
	return nil
}

func (m *Model) renderModelsLines(width, room int) []string {
	mv := m.agent.models
	if mv == nil || room <= 0 {
		return nil
	}
	var lines []string
	lines = append(lines, truncate("models & providers (alt+m)", width))
	if m.selectedModel != "" {
		lines = append(lines, truncate("active: "+oneLine(m.selectedModel), width))
	}

	// Provider filter tabs.
	if len(mv.providers) > 0 {
		var pTabs strings.Builder
		pTabs.WriteString("provider: ")
		for i, p := range mv.providers {
			if i > 0 {
				pTabs.WriteByte(' ')
			}
			if i == mv.providerIdx {
				pTabs.WriteString("[" + p + "]")
			} else {
				pTabs.WriteString(p)
			}
		}
		lines = append(lines, wrap(pTabs.String(), width)...)
	}

	if mv.loading {
		lines = append(lines, "loading discovered models…")
	} else {
		list := mv.filtered()
		if len(list) == 0 {
			lines = append(lines, "no models for provider "+mv.activeProvider())
		} else {
			footerCount := 1
			if mv.note != "" {
				footerCount++
			}
			listRoom := max(room-len(lines)-footerCount, 1)
			start := 0
			if mv.selected >= listRoom {
				start = mv.selected - listRoom + 1
			}
			end := min(start+listRoom, len(list))
			for i := start; i < end; i++ {
				it := list[i]
				cursor := "  "
				if i == mv.selected {
					cursor = "> "
				}
				star := " "
				if it.ID == m.selectedModel {
					star = "*"
				}
				loc := "rem"
				if it.Local {
					loc = "loc"
				}
				ctxTag := formatCtxWindow(it.ContextWindow)
				row := fmt.Sprintf("%s%s %s [%s %s]", cursor, star, oneLine(it.ID), loc, ctxTag)
				lines = append(lines, truncate(row, width))
			}
		}
	}
	if mv.note != "" {
		lines = append(lines, wrap(sanitize(mv.note), width)...)
	}
	lines = append(lines, truncate("←/→ provider · ↑/↓ model · enter use · r refresh · esc close", width))
	if len(lines) > room {
		lines = lines[:room]
	}
	return lines
}

func splitProviderModel(id string) (provider, model string) {
	if i := strings.IndexByte(id, '/'); i > 0 {
		return id[:i], id[i+1:]
	}
	return "", id
}

func formatCtxWindow(tokens int64) string {
	switch {
	case tokens >= 1_000_000:
		return fmt.Sprintf("%dM", tokens/1_000_000)
	case tokens >= 1_000:
		return fmt.Sprintf("%dk", tokens/1_000)
	case tokens > 0:
		return fmt.Sprintf("%d", tokens)
	default:
		return "?"
	}
}
