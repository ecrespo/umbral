package fyneapp

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

const maxPaletteVisibleRows = 12

// PaletteItem is one executable entry in the Desktop Command Palette (REQ-DSK-012, DD-035).
type PaletteItem struct {
	ID       string
	Category string
	Title    string
	Subtitle string
	Shortcut string
	Run      func()
}

// FuzzyMatch reports whether query matches text case-insensitively as a prefix, substring, or
// ordered character subsequence, returning a higher score for tighter matches.
func FuzzyMatch(query, text string) (int, bool) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 1, true
	}
	t := strings.ToLower(text)
	if t == "" {
		return 0, false
	}
	if strings.HasPrefix(t, q) {
		return 1000 - len(t), true
	}
	if idx := strings.Index(t, q); idx >= 0 {
		return 500 - idx, true
	}
	// Ordered subsequence match across runes.
	qr := []rune(q)
	tr := []rune(t)
	qi := 0
	score := 100
	lastMatch := -1
	for ti, r := range tr {
		if qi < len(qr) && r == qr[qi] {
			if lastMatch >= 0 && ti == lastMatch+1 {
				score += 15
			}
			lastMatch = ti
			qi++
		}
	}
	if qi < len(qr) {
		return 0, false
	}
	return score - (len(tr) - len(qr)), true
}

// paletteSearchEntry intercepts Up/Down/Enter/Esc so the Command Palette is 100% keyboard-driven.
type paletteSearchEntry struct {
	widget.Entry
	onMove   func(delta int)
	onSubmit func()
	onEscape func()
}

func newPaletteSearchEntry(onMove func(int), onSubmit, onEscape func()) *paletteSearchEntry {
	e := &paletteSearchEntry{onMove: onMove, onSubmit: onSubmit, onEscape: onEscape}
	e.ExtendBaseWidget(e)
	return e
}

func (e *paletteSearchEntry) TypedKey(ev *fyne.KeyEvent) {
	switch ev.Name {
	case fyne.KeyDown:
		if e.onMove != nil {
			e.onMove(+1)
		}
		return
	case fyne.KeyUp:
		if e.onMove != nil {
			e.onMove(-1)
		}
		return
	case fyne.KeyReturn, fyne.KeyEnter:
		if e.onSubmit != nil {
			e.onSubmit()
		}
		return
	case fyne.KeyEscape:
		if e.onEscape != nil {
			e.onEscape()
		}
		return
	}
	e.Entry.TypedKey(ev)
}

// CommandPalette manages the fuzzy Command Palette modal overlay in umbral-desktop (REQ-DSK-012).
type CommandPalette struct {
	mu       sync.RWMutex
	open     bool
	query    string
	all      []PaletteItem
	filtered []PaletteItem
	selected int
	dlg      dialog.Dialog
	entry    *paletteSearchEntry
	listBox  *fyne.Container
}

// NewCommandPalette creates a reusable CommandPalette controller.
func NewCommandPalette() *CommandPalette {
	return &CommandPalette{}
}

// IsOpen reports whether the Command Palette dialog is currently displayed.
func (p *CommandPalette) IsOpen() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.open
}

// Filtered returns a copy of the currently matching palette items in ranked order.
func (p *CommandPalette) Filtered() []PaletteItem {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]PaletteItem, len(p.filtered))
	copy(out, p.filtered)
	return out
}

// SelectedIndex returns the currently highlighted item index.
func (p *CommandPalette) SelectedIndex() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.selected
}

// Open populates items and shows the modal Command Palette on win.
func (p *CommandPalette) Open(win fyne.Window, title, placeholder string, items []PaletteItem) {
	p.Close()

	listBox := container.NewVBox()
	entry := newPaletteSearchEntry(
		func(delta int) { p.MoveSelection(delta) },
		func() { _ = p.ExecuteSelected() },
		func() { p.Close() },
	)
	if placeholder == "" {
		placeholder = "Type a command, workspace, tab, pane, or thread…"
	}
	entry.SetPlaceHolder(placeholder)
	entry.OnChanged = func(text string) {
		p.SetQuery(text)
	}

	cp := make([]PaletteItem, len(items))
	copy(cp, items)

	p.mu.Lock()
	p.all = cp
	p.query = ""
	p.selected = 0
	p.entry = entry
	p.listBox = listBox
	p.open = true
	p.filterLocked()
	p.mu.Unlock()

	p.renderList()

	if win == nil {
		return
	}
	scroll := container.NewVScroll(listBox)
	scroll.SetMinSize(fyne.NewSize(560, 320))
	body := container.NewBorder(entry, nil, nil, nil, scroll)
	if title == "" {
		title = "Command Palette"
	}
	d := dialog.NewCustom(title, "Close", body, win)
	d.SetOnClosed(func() {
		p.mu.Lock()
		p.open = false
		p.dlg = nil
		p.mu.Unlock()
	})
	d.Resize(fyne.NewSize(620, 440))

	p.mu.Lock()
	p.dlg = d
	p.mu.Unlock()

	d.Show()
	win.Canvas().Focus(entry)
}

// Close hides the Command Palette if open.
func (p *CommandPalette) Close() {
	p.mu.Lock()
	d := p.dlg
	p.open = false
	p.dlg = nil
	p.mu.Unlock()
	if d != nil {
		d.Hide()
	}
}

// SetQuery updates the fuzzy filter query and refreshes the rendered items.
func (p *CommandPalette) SetQuery(q string) {
	p.mu.Lock()
	p.query = q
	p.selected = 0
	p.filterLocked()
	p.mu.Unlock()
	p.renderList()
}

// MoveSelection shifts the highlighted item by delta, wrapping around the filtered list.
func (p *CommandPalette) MoveSelection(delta int) {
	p.mu.Lock()
	n := len(p.filtered)
	if n > 0 {
		p.selected = (p.selected + delta) % n
		if p.selected < 0 {
			p.selected += n
		}
	}
	p.mu.Unlock()
	p.renderList()
}

// ExecuteSelected closes the palette and runs the highlighted item's callback.
func (p *CommandPalette) ExecuteSelected() bool {
	p.mu.RLock()
	idx := p.selected
	p.mu.RUnlock()
	return p.Execute(idx)
}

// Execute closes the palette and runs the item at index in Filtered().
func (p *CommandPalette) Execute(index int) bool {
	p.mu.RLock()
	if index < 0 || index >= len(p.filtered) {
		p.mu.RUnlock()
		return false
	}
	fn := p.filtered[index].Run
	p.mu.RUnlock()

	p.Close()
	if fn != nil {
		fn()
	}
	return true
}

func (p *CommandPalette) filterLocked() {
	type scored struct {
		item  PaletteItem
		score int
		order int
	}
	matches := make([]scored, 0, len(p.all))
	for i, it := range p.all {
		haystack := strings.TrimSpace(it.Category + " " + it.Title + " " + it.Subtitle + " " + it.Shortcut)
		if sc, ok := FuzzyMatch(p.query, haystack); ok {
			matches = append(matches, scored{item: it, score: sc, order: i})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].order < matches[j].order
	})
	out := make([]PaletteItem, 0, len(matches))
	for _, m := range matches {
		out = append(out, m.item)
	}
	p.filtered = out
	if p.selected >= len(p.filtered) {
		p.selected = 0
	}
}

func (p *CommandPalette) renderList() {
	p.mu.RLock()
	box := p.listBox
	items := make([]PaletteItem, len(p.filtered))
	copy(items, p.filtered)
	sel := p.selected
	p.mu.RUnlock()
	if box == nil {
		return
	}

	objs := make([]fyne.CanvasObject, 0, min(len(items), maxPaletteVisibleRows)+1)
	if len(items) == 0 {
		objs = append(objs, widget.NewLabel("No matching commands."))
	} else {
		limit := min(len(items), maxPaletteVisibleRows)
		for i := 0; i < limit; i++ {
			it := items[i]
			label := formatPaletteLabel(it, i == sel)
			idx := i
			btn := widget.NewButton(label, func() {
				_ = p.Execute(idx)
			})
			btn.Alignment = widget.ButtonAlignLeading
			if i == sel {
				btn.Importance = widget.HighImportance
			}
			objs = append(objs, btn)
		}
	}
	box.Objects = objs
	box.Refresh()
}

func formatPaletteLabel(it PaletteItem, selected bool) string {
	prefix := "  "
	if selected {
		prefix = "▸ "
	}
	parts := make([]string, 0, 4)
	if cat := SanitizeLine(it.Category, 20); cat != "" {
		parts = append(parts, "["+cat+"]")
	}
	parts = append(parts, SanitizeLine(it.Title, 64))
	if sub := SanitizeLine(it.Subtitle, 48); sub != "" {
		parts = append(parts, "— "+sub)
	}
	if sc := SanitizeLine(it.Shortcut, 24); sc != "" {
		parts = append(parts, fmt.Sprintf("(%s)", sc))
	}
	return prefix + strings.Join(parts, " ")
}
