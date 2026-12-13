package fyneapp

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

const (
	contextGridRows = 10
	contextGridCols = 30
	contextCellStep = float32(13)
	contextDotSize  = float32(7)
)

// InspectActiveThreadContext calls `thread.context` (API §5.60, REQ-CTX-008) on the currently
// open thread and, when showDialog is true and a window is attached, displays the visual
// Context Usage modal with its proportional dot grid, category legend, and loaded file lists.
func (v *ThreadsView) InspectActiveThreadContext(showDialog bool) (desktop.ContextUsageView, error) {
	tid := v.ActiveThreadID()
	if tid == "" || v.bridge == nil {
		return desktop.ContextUsageView{}, nil
	}
	data, err := v.bridge.ThreadContext(tid)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return desktop.ContextUsageView{}, err
	}
	if !showDialog {
		return data, nil
	}
	v.mu.RLock()
	win := v.win
	v.mu.RUnlock()
	if win == nil {
		return data, nil
	}
	v.showContextUsageModal(win, tid, data)
	return data, nil
}

func (v *ThreadsView) showContextUsageModal(win fyne.Window, threadID string, initial desktop.ContextUsageView) {
	holder := container.NewStack()
	var d dialog.Dialog

	var rebuild func(data desktop.ContextUsageView)
	rebuild = func(data desktop.ContextUsageView) {
		v.mu.RLock()
		jumpFn := v.onJumpWorktree
		v.mu.RUnlock()
		var jumpCb func(string)
		if jumpFn != nil {
			jumpCb = func(wtID string) {
				if d != nil {
					d.Hide()
				}
				jumpFn(wtID)
			}
		}
		body := BuildContextUsageContentWithActions(
			data,
			func() {
				go func() {
					if _, err := v.CompactActiveThread(""); err == nil {
						if fresh, fErr := v.bridge.ThreadContext(threadID); fErr == nil {
							fyne.Do(func() { rebuild(fresh) })
						}
					}
				}()
			},
			func() {
				if fresh, fErr := v.bridge.ThreadContext(threadID); fErr == nil {
					fyne.Do(func() { rebuild(fresh) })
				}
			},
			jumpCb,
		)
		if roots, iErr := v.bridge.IndexStatus(""); iErr == nil && len(roots) > 0 {
			r := roots[0]
			idxLbl := widget.NewLabel(fmt.Sprintf("Semantic Index (/index): %s · %s · %d files · %d chunks (%s)",
				SanitizeLine(r.State, 16), SanitizeLine(r.Mode, 16), r.FileCount, r.ChunkCount, SanitizeLine(r.RootPath, 80)))
			idxLbl.Wrapping = fyne.TextWrapWord
			body = container.NewBorder(nil, container.NewPadded(idxLbl), nil, nil, body)
		}
		holder.Objects = []fyne.CanvasObject{body}
		holder.Refresh()
	}

	fyne.Do(func() {
		rebuild(initial)
		d = dialog.NewCustom("Context Usage", "Close", holder, win)
		d.Resize(fyne.NewSize(860, 560))
		d.Show()
	})
}

// BuildContextUsageContent renders the visual Context Usage inspector body: proportional
// color-coded dot/hollow-square grid on the left, model/auto-compact summary and category
// breakdown on the right, and scrollable loaded skill, rules, and workspace file lists below
// (DD-037, REQ-CTX-008).
func BuildContextUsageContent(data desktop.ContextUsageView, onCompact, onRefresh func()) fyne.CanvasObject {
	return BuildContextUsageContentWithActions(data, onCompact, onRefresh, nil)
}

// BuildContextUsageContentWithActions extends BuildContextUsageContent with an optional
// worktree jump callback for delegated subagents (REQ-AGP-006, REQ-DSK-017).
func BuildContextUsageContentWithActions(data desktop.ContextUsageView, onCompact, onRefresh func(), onJumpWorktree func(worktreeID string)) fyne.CanvasObject {
	grid := newContextDotGrid(data.Categories, data.WindowTokens, contextGridRows, contextGridCols)

	model := SanitizeLine(data.Model, 80)
	if model == "" {
		model = SanitizeLine(data.ModelClass, 40)
	}
	if model == "" {
		model = "default"
	}
	modelLbl := widget.NewLabelWithStyle(
		fmt.Sprintf("%s · %s/%s tokens (%.1f%%)",
			model, formatTokenCount(data.UsedTokens), formatTokenCount(data.WindowTokens), data.UsedPercent),
		fyne.TextAlignLeading,
		fyne.TextStyle{Bold: true},
	)
	acText := fmt.Sprintf("Auto-compact at server default (%s · %.1f%%)",
		formatTokenCount(data.AutoCompactTokens), data.AutoCompactPercent)
	if data.AutoCompactConfigured {
		acText = fmt.Sprintf("Auto-compact at %s tokens (%.1f%%)",
			formatTokenCount(data.AutoCompactTokens), data.AutoCompactPercent)
	}
	acLbl := widget.NewLabel(acText)
	overrideLbl := widget.NewLabel("Override: [agents] compact_threshold_tokens in config.toml · /compact")
	overrideLbl.Wrapping = fyne.TextWrapWord

	catHdr := widget.NewLabelWithStyle("Token usage by category", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	catRows := make([]fyne.CanvasObject, 0, len(data.Categories)+5)
	catRows = append(catRows, modelLbl)
	if data.AgentProfile != "" {
		catRows = append(catRows, widget.NewLabel("Agent profile: "+SanitizeLine(data.AgentProfile, 60)))
	}
	catRows = append(catRows, acLbl, overrideLbl, catHdr)
	for _, cat := range data.Categories {
		catRows = append(catRows, newContextLegendRow(cat))
	}
	rightCol := container.NewVBox(catRows...)

	topSection := container.NewHBox(
		container.NewPadded(grid),
		container.NewPadded(rightCol),
	)

	fileObjs := make([]fyne.CanvasObject, 0, len(data.SkillFiles)+len(data.SystemFiles)+len(data.WorkspaceFiles)+6)
	if len(data.SkillFiles) > 0 {
		fileObjs = append(fileObjs, widget.NewLabelWithStyle("Skill files · /skill", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
		for _, f := range data.SkillFiles {
			lbl := widget.NewLabel(fmt.Sprintf("└ %s: %s tokens", SanitizeLine(f.Path, 140), formatTokenCount(f.Tokens)))
			lbl.Wrapping = fyne.TextWrapWord
			fileObjs = append(fileObjs, lbl)
		}
	}
	if len(data.SystemFiles) > 0 {
		fileObjs = append(fileObjs, widget.NewLabelWithStyle("System files · auto-loaded", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
		for _, f := range data.SystemFiles {
			extra := ""
			if f.Detail != "" {
				extra = " (" + SanitizeLine(f.Detail, 60) + ")"
			}
			lbl := widget.NewLabel(fmt.Sprintf("└ %s: %s tokens%s", SanitizeLine(f.Path, 140), formatTokenCount(f.Tokens), extra))
			lbl.Wrapping = fyne.TextWrapWord
			fileObjs = append(fileObjs, lbl)
		}
	}
	if len(data.WorkspaceFiles) > 0 {
		fileObjs = append(fileObjs, widget.NewLabelWithStyle("Workspace files · attached", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
		for _, f := range data.WorkspaceFiles {
			tag := ""
			if f.Detail != "" {
				tag = " [" + SanitizeLine(f.Detail, 30) + "]"
			}
			lbl := widget.NewLabel(fmt.Sprintf("└ %s%s: %s tokens", SanitizeLine(f.Path, 140), tag, formatTokenCount(f.Tokens)))
			lbl.Wrapping = fyne.TextWrapWord
			fileObjs = append(fileObjs, lbl)
		}
	}
	if len(data.Subagents) > 0 {
		fileObjs = append(fileObjs, widget.NewLabelWithStyle("Subagents · delegated (REQ-AGP-006)", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
		for _, s := range data.Subagents {
			sub := s
			modelStr := SanitizeLine(sub.Model, 60)
			if modelStr == "" {
				modelStr = "default"
			}
			summary := fmt.Sprintf("└ %s (%s) · %s · %s tokens",
				SanitizeLine(sub.AgentProfile, 40), SanitizeLine(sub.State, 20), modelStr, formatTokenCount(sub.TokensUsed))
			if sub.WorktreeID != "" {
				summary += " · wt:" + SanitizeLine(sub.WorktreeID, 32)
			}
			lbl := widget.NewLabel(summary)
			lbl.Wrapping = fyne.TextWrapWord
			if sub.WorktreeID != "" && onJumpWorktree != nil {
				wtID := sub.WorktreeID
				jumpBtn := widget.NewButton("Inspect Worktree", func() { onJumpWorktree(wtID) })
				fileObjs = append(fileObjs, container.NewBorder(nil, nil, nil, jumpBtn, lbl))
			} else {
				fileObjs = append(fileObjs, lbl)
			}
		}
	}
	if len(fileObjs) == 0 {
		fileObjs = append(fileObjs, widget.NewLabel("No skill, rules, or workspace files loaded."))
	}

	bodyBox := container.NewVBox(
		topSection,
		widget.NewSeparator(),
		container.NewVBox(fileObjs...),
	)
	scroll := container.NewVScroll(bodyBox)

	actions := container.NewHBox()
	if onCompact != nil {
		compactBtn := widget.NewButton("Compact now", onCompact)
		compactBtn.Importance = widget.HighImportance
		actions.Add(compactBtn)
	}
	if onRefresh != nil {
		actions.Add(widget.NewButton("Refresh", onRefresh))
	}
	if len(actions.Objects) == 0 {
		return scroll
	}
	return container.NewBorder(nil, container.NewPadded(actions), nil, nil, scroll)
}

func newContextLegendRow(cat desktop.ContextCategoryView) fyne.CanvasObject {
	swatch := newContextSwatch(cat.Key)
	text := fmt.Sprintf("%s: %s tokens (%.1f%%)", SanitizeLine(cat.Label, 40), formatTokenCount(cat.Tokens), cat.Percent)
	return container.NewHBox(swatch, widget.NewLabel(text))
}

func newContextSwatch(key string) fyne.CanvasObject {
	if key == "free_space" {
		r := canvas.NewRectangle(color.Transparent)
		r.StrokeColor = contextCategoryColor(key)
		r.StrokeWidth = 1.2
		r.SetMinSize(fyne.NewSize(9, 9))
		return container.NewCenter(r)
	}
	c := canvas.NewCircle(contextCategoryColor(key))
	c.Resize(fyne.NewSize(8, 8))
	return container.NewGridWrap(fyne.NewSize(10, 10), container.NewCenter(c))
}

// contextDotGrid renders the proportional matrix of colored dots (used categories) and
// hollow squares (free space) matching the visual Context Usage grid (REQ-CTX-008).
type contextDotGrid struct {
	widget.BaseWidget
	rows  int
	cols  int
	cells []string // category keys, length rows*cols
}

func newContextDotGrid(cats []desktop.ContextCategoryView, windowTokens int64, rows, cols int) *contextDotGrid {
	g := &contextDotGrid{
		rows:  rows,
		cols:  cols,
		cells: ComputeContextGridCells(cats, windowTokens, rows*cols),
	}
	g.ExtendBaseWidget(g)
	return g
}

// ComputeContextGridCells allocates proportional grid cells for every non-zero context category
// followed by free_space squares (REQ-CTX-008).
func ComputeContextGridCells(cats []desktop.ContextCategoryView, windowTokens int64, total int) []string {
	if total <= 0 {
		return nil
	}
	order := []string{
		"system_prompt", "system_tools", "rules", "workspace", "skills", "mcp_tools",
		"compaction_summary", "user_messages", "agent_responses", "tool_calls",
	}
	byKey := make(map[string]desktop.ContextCategoryView, len(cats))
	for _, c := range cats {
		byKey[c.Key] = c
	}
	cells := make([]string, 0, total)
	for _, key := range order {
		c, ok := byKey[key]
		if !ok || c.Tokens <= 0 || windowTokens <= 0 {
			continue
		}
		n := int(math.Round(float64(c.Tokens) * float64(total) / float64(windowTokens)))
		if n < 1 {
			n = 1
		}
		for range n {
			if len(cells) >= total {
				break
			}
			cells = append(cells, key)
		}
	}
	for len(cells) < total {
		cells = append(cells, "free_space")
	}
	return cells
}

func (g *contextDotGrid) CreateRenderer() fyne.WidgetRenderer {
	objs := make([]fyne.CanvasObject, len(g.cells))
	for i, key := range g.cells {
		if key == "free_space" {
			rect := canvas.NewRectangle(color.Transparent)
			rect.StrokeColor = contextCategoryColor(key)
			rect.StrokeWidth = 1.0
			objs[i] = rect
		} else {
			objs[i] = canvas.NewCircle(contextCategoryColor(key))
		}
	}
	return &contextDotGridRenderer{grid: g, objs: objs}
}

type contextDotGridRenderer struct {
	grid *contextDotGrid
	objs []fyne.CanvasObject
}

func (r *contextDotGridRenderer) MinSize() fyne.Size {
	return fyne.NewSize(float32(r.grid.cols)*contextCellStep, float32(r.grid.rows)*contextCellStep)
}

func (r *contextDotGridRenderer) Layout(_ fyne.Size) {
	offset := (contextCellStep - contextDotSize) / 2
	for i, obj := range r.objs {
		row := i / r.grid.cols
		col := i % r.grid.cols
		obj.Move(fyne.NewPos(float32(col)*contextCellStep+offset, float32(row)*contextCellStep+offset))
		obj.Resize(fyne.NewSize(contextDotSize, contextDotSize))
	}
}

func (r *contextDotGridRenderer) Refresh() {
	for i, obj := range r.objs {
		if i < len(r.grid.cells) {
			key := r.grid.cells[i]
			switch c := obj.(type) {
			case *canvas.Circle:
				c.FillColor = contextCategoryColor(key)
				c.Refresh()
			case *canvas.Rectangle:
				c.StrokeColor = contextCategoryColor(key)
				c.Refresh()
			}
		}
	}
}

func (r *contextDotGridRenderer) Objects() []fyne.CanvasObject { return r.objs }
func (r *contextDotGridRenderer) Destroy()                     {}

func contextCategoryColor(key string) color.NRGBA {
	switch key {
	case "user_messages":
		return color.NRGBA{R: 0x60, G: 0xA5, B: 0xFA, A: 0xFF} // blue
	case "agent_responses":
		return color.NRGBA{R: 0x34, G: 0xD3, B: 0x99, A: 0xFF} // emerald green
	case "tool_calls":
		return color.NRGBA{R: 0xFB, G: 0xBF, B: 0x24, A: 0xFF} // amber
	case "system_prompt":
		return color.NRGBA{R: 0x94, G: 0xA3, B: 0xB8, A: 0xFF} // slate
	case "system_tools":
		return color.NRGBA{R: 0x81, G: 0x8C, B: 0xF8, A: 0xFF} // indigo
	case "rules":
		return color.NRGBA{R: 0xC0, G: 0x84, B: 0xFC, A: 0xFF} // purple
	case "workspace":
		return color.NRGBA{R: 0x38, G: 0xBD, B: 0xF8, A: 0xFF} // cyan
	case "skills":
		return color.NRGBA{R: 0xA7, G: 0x8B, B: 0xFA, A: 0xFF} // violet
	case "mcp_tools":
		return color.NRGBA{R: 0x2D, G: 0xD4, B: 0xBF, A: 0xFF} // teal
	case "compaction_summary":
		return color.NRGBA{R: 0xFF, G: 0xC6, B: 0x5A, A: 0xFF} // umbral gold
	default:
		return color.NRGBA{R: 0x52, G: 0x5A, B: 0x70, A: 0xFF} // hollow free square
	}
}

// FormatContextUsageSummary returns a plain-text summary of ContextUsageView for diagnostics and tests.
func FormatContextUsageSummary(data desktop.ContextUsageView) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s · %s/%s tokens (%.1f%%)\n", data.Model, formatTokenCount(data.UsedTokens), formatTokenCount(data.WindowTokens), data.UsedPercent)
	for _, c := range data.Categories {
		fmt.Fprintf(&b, "%s: %s (%.1f%%)\n", c.Label, formatTokenCount(c.Tokens), c.Percent)
	}
	return b.String()
}
