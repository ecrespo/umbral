package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

type indexOverlayView struct {
	rootPath     string
	loading      bool
	building     bool
	searching    bool
	inputMode    bool
	queryInput   string
	err          error
	notice       string
	roots        []ports.IndexRootStatus
	searchResult *ports.IndexSearchResult
	selected     int
}

type (
	indexStatusLoadedMsg struct {
		roots []ports.IndexRootStatus
		err   error
	}
	indexBuiltMsg struct {
		stats ports.IndexBuildStats
		err   error
	}
	indexSearchLoadedMsg struct {
		res ports.IndexSearchResult
		err error
	}
	indexClearedMsg struct {
		deleted bool
		err     error
	}
)

// IndexOverlayOpen reports whether the `/index` semantic index overlay is open (REQ-IDX-006).
func (m *Model) IndexOverlayOpen() bool { return m.agent.indexView != nil }

func (m *Model) openIndexView() tea.Cmd {
	m.closeAllAgentOverlays()
	root := m.activeRepoRoot()
	m.agent.indexView = &indexOverlayView{
		rootPath: root,
		loading:  true,
	}
	return m.loadIndexStatusCmd("")
}

func (m *Model) loadIndexStatusCmd(rootPath string) tea.Cmd {
	cli, ok := m.daemon.(ports.IndexClient)
	if !ok {
		return func() tea.Msg {
			return indexStatusLoadedMsg{err: errors.New("daemon client does not support index.*")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		roots, err := cli.IndexStatus(ctx, rootPath)
		return indexStatusLoadedMsg{roots: roots, err: err}
	}
}

func (m *Model) buildIndexCmd(rootPath string, force bool) tea.Cmd {
	cli, ok := m.daemon.(ports.IndexClient)
	if !ok {
		return func() tea.Msg {
			return indexBuiltMsg{err: errors.New("daemon client does not support index.*")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		stats, err := cli.IndexBuild(ctx, rootPath, force)
		return indexBuiltMsg{stats: stats, err: err}
	}
}

func (m *Model) searchIndexCmd(rootPath, query string) tea.Cmd {
	cli, ok := m.daemon.(ports.IndexClient)
	if !ok {
		return func() tea.Msg {
			return indexSearchLoadedMsg{err: errors.New("daemon client does not support index.*")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := cli.IndexSearch(ctx, rootPath, query, 10)
		return indexSearchLoadedMsg{res: res, err: err}
	}
}

func (m *Model) clearIndexCmd(rootPath string) tea.Cmd {
	cli, ok := m.daemon.(ports.IndexClient)
	if !ok {
		return func() tea.Msg {
			return indexClearedMsg{err: errors.New("daemon client does not support index.*")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		deleted, err := cli.IndexClear(ctx, rootPath)
		return indexClearedMsg{deleted: deleted, err: err}
	}
}

func (m *Model) indexStatusLoaded(msg indexStatusLoadedMsg) {
	v := m.agent.indexView
	if v == nil {
		return
	}
	v.loading = false
	v.err = msg.err
	v.roots = msg.roots
}

func (m *Model) indexBuilt(msg indexBuiltMsg) tea.Cmd {
	v := m.agent.indexView
	if v == nil {
		return nil
	}
	v.building = false
	if msg.err != nil {
		v.err = msg.err
		return nil
	}
	v.err = nil
	v.notice = fmt.Sprintf("indexed (%s): %d files, %d chunks (+%d ~%d -%d skip=%d, %dms)",
		msg.stats.Root.Mode, msg.stats.Root.FileCount, msg.stats.Root.ChunkCount,
		msg.stats.FilesAdded, msg.stats.FilesUpdated, msg.stats.FilesRemoved, msg.stats.FilesSkipped, msg.stats.DurationMs)
	return m.loadIndexStatusCmd("")
}

func (m *Model) indexSearchLoaded(msg indexSearchLoadedMsg) {
	v := m.agent.indexView
	if v == nil {
		return
	}
	v.searching = false
	if msg.err != nil {
		v.err = msg.err
		return
	}
	v.err = nil
	res := msg.res
	v.searchResult = &res
	v.selected = 0
}

func (m *Model) indexCleared(msg indexClearedMsg) tea.Cmd {
	v := m.agent.indexView
	if v == nil {
		return nil
	}
	v.loading = false
	if msg.err != nil {
		v.err = msg.err
		return nil
	}
	v.err = nil
	v.searchResult = nil
	if msg.deleted {
		v.notice = "index cleared"
	} else {
		v.notice = "no index existed for this workspace"
	}
	return m.loadIndexStatusCmd("")
}

func (m *Model) handleIndexViewKey(msg tea.KeyPressMsg) tea.Cmd {
	v := m.agent.indexView
	if v == nil {
		return nil
	}
	key := msg.String()
	if v.inputMode {
		switch key {
		case keyEsc:
			v.inputMode = false
			return nil
		case keyEnter:
			v.inputMode = false
			q := strings.TrimSpace(v.queryInput)
			if q == "" {
				return nil
			}
			v.searching = true
			v.err = nil
			return m.searchIndexCmd(v.rootPath, q)
		case keyBackspace:
			if len(v.queryInput) > 0 {
				r := []rune(v.queryInput)
				v.queryInput = string(r[:len(r)-1])
			}
			return nil
		default:
			if msg.Text != "" {
				v.queryInput += msg.Text
			}
			return nil
		}
	}

	switch key {
	case keyEsc, "q":
		m.agent.indexView = nil
		return nil
	case "r":
		v.loading = true
		v.err = nil
		return m.loadIndexStatusCmd("")
	case "b":
		v.building = true
		v.err = nil
		v.notice = "indexing workspace…"
		return m.buildIndexCmd(v.rootPath, false)
	case "B":
		v.building = true
		v.err = nil
		v.notice = "rebuilding workspace index…"
		return m.buildIndexCmd(v.rootPath, true)
	case "/":
		v.inputMode = true
		v.err = nil
		return nil
	case "c":
		v.loading = true
		v.err = nil
		return m.clearIndexCmd(v.rootPath)
	case keyDown, "j":
		if v.searchResult != nil && v.selected+1 < len(v.searchResult.Hits) {
			v.selected++
		}
		return nil
	case keyUp, "k":
		if v.selected > 0 {
			v.selected--
		}
		return nil
	}
	return nil
}

func (m *Model) renderIndexViewLines(width, height int) []string {
	v := m.agent.indexView
	if v == nil {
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
		paint(sgrBold+fgWhite, "└ Local Semantic Code Index (/index)"),
		paint(fgMuted, "  Active root: "+oneLine(v.rootPath)),
		"",
	}
	if v.loading {
		lines = append(lines, paint(fgMuted, "  Loading index status…"))
	} else if v.building {
		lines = append(lines, paint(fgMuted, "  Building local semantic index…"))
	}
	if v.err != nil {
		lines = append(lines, "  Error: "+oneLine(v.err.Error()))
	}
	if v.notice != "" {
		lines = append(lines, "  "+oneLine(v.notice))
	}

	if len(v.roots) == 0 && !v.loading {
		lines = append(lines, paint(fgMuted, "  No indexed repositories yet. Press [b] to build an index for this workspace."))
	} else {
		for _, r := range v.roots {
			model := r.EmbedModel
			if model == "" {
				model = "lexical_only"
			}
			lines = append(lines, fmt.Sprintf("  • %s  [%s · %s · %d files · %d chunks · %s]",
				oneLine(r.RootPath), oneLine(r.State), oneLine(r.Mode), r.FileCount, r.ChunkCount, oneLine(model)))
		}
	}

	if v.inputMode {
		lines = append(lines, "", paint(sgrBold+fgWhite, "  Search query: ")+oneLine(v.queryInput)+"█")
	} else if v.searching {
		lines = append(lines, "", paint(fgMuted, "  Searching index…"))
	} else if v.searchResult != nil {
		lines = append(lines, "", paint(sgrBold+fgWhite, fmt.Sprintf("  Search results (%s, %d hits):", oneLine(v.searchResult.Mode), len(v.searchResult.Hits))))
		if len(v.searchResult.Hits) == 0 {
			lines = append(lines, paint(fgMuted, "    no matching chunks"))
		}
		for i, h := range v.searchResult.Hits {
			prefix := "    "
			if i == v.selected {
				prefix = "  ▸ "
			}
			meta := oneLine(h.Kind)
			if h.Symbol != "" {
				meta = oneLine(h.Symbol) + ", " + meta
			}
			header := fmt.Sprintf("%s%s:%d-%d (%s) %.4f", prefix, oneLine(h.Path), h.StartLine, h.EndLine, meta, h.Score)
			if width > 4 && len(header) > width {
				header = header[:width-1] + "…"
			}
			lines = append(lines, header)
		}
	}

	footer := paint(fgMuted, "[b] Build  [B] Rebuild  [/] Search  [c] Clear  [r] Refresh  [Esc] Close")
	if v.inputMode {
		footer = paint(fgMuted, "[Enter] Run search  [Esc] Cancel query")
	}
	room := max(height-2, 1)
	if len(lines) > room {
		lines = lines[:room]
	}
	lines = append(lines, "", footer)
	return fitLines(lines, height)
}
