package fyneapp

import (
	"fmt"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

const (
	searchModeFind   = "find"
	searchModeBlocks = "blocks"
)

// SearchMatch represents one scrollback or block output match in TerminalSearchBar (REQ-DSK-013).
type SearchMatch struct {
	BlockID string
	Line    int
	Snippet string
}

type blockSearchResponse struct {
	Items []struct {
		BlockID string `json:"block_id"`
		ID      string `json:"id"`
		Command string `json:"command"`
		Snippet string `json:"snippet"`
	} `json:"items"`
}

// TerminalSearchBar provides a non-intrusive scrollback search bar (Ctrl+Shift+F), OSC 133
// block-to-block jump strip (Ctrl+Shift+Up/Down), and 1-click "Send to Agent" action
// attaching `@block:<id>` to the active thread composer (REQ-DSK-013, DD-035).
type TerminalSearchBar struct {
	bridge         BridgeClient
	status         *StatusBar
	focusedSession func() string
	visibleText    func() string
	onSendBlock    func(blockID, command string)
	window         fyne.Window

	mu           sync.RWMutex
	visible      bool
	mode         string
	query        string
	matches      []SearchMatch
	matchIdx     int
	blocks       []blockListItem
	blockIdx     int
	entry        *paletteSearchEntry
	summaryLabel *widget.Label
	sendAgentBtn *widget.Button
	bar          *fyne.Container
	root         *fyne.Container
}

// NewTerminalSearchBar creates the collapsible search & OSC 133 block navigation strip.
func NewTerminalSearchBar(
	bridge BridgeClient,
	status *StatusBar,
	focusedSession func() string,
	visibleText func() string,
	onSendBlock func(blockID, command string),
) *TerminalSearchBar {
	b := &TerminalSearchBar{
		bridge:         bridge,
		status:         status,
		focusedSession: focusedSession,
		visibleText:    visibleText,
		onSendBlock:    onSendBlock,
		mode:           searchModeFind,
		blockIdx:       -1,
	}

	b.entry = newPaletteSearchEntry(
		func(delta int) {
			if delta < 0 {
				b.Prev()
			} else {
				b.Next()
			}
		},
		func() { b.Next() },
		func() { b.Close() },
	)
	b.entry.SetPlaceHolder("Search terminal & block output… (Enter next, Esc close)")
	b.entry.OnChanged = func(q string) {
		b.Search(q)
	}

	b.summaryLabel = widget.NewLabel("")
	prevBtn := widget.NewButton("↑ Prev", func() { b.Prev() })
	nextBtn := widget.NewButton("↓ Next", func() { b.Next() })
	b.sendAgentBtn = widget.NewButton("Send to Agent", func() { b.SendSelectedBlockToAgent() })
	b.sendAgentBtn.Importance = widget.HighImportance
	closeBtn := widget.NewButton("×", func() { b.Close() })

	controls := container.NewHBox(b.summaryLabel, prevBtn, nextBtn, b.sendAgentBtn, closeBtn)
	b.bar = container.NewBorder(nil, nil, nil, controls, b.entry)
	b.root = container.NewVBox(b.bar)
	b.root.Hide()
	return b
}

// SetWindow attaches the host window so opening search focuses the search entry.
func (b *TerminalSearchBar) SetWindow(w fyne.Window) {
	b.mu.Lock()
	b.window = w
	b.mu.Unlock()
}

// Object returns the top-level collapsible bar object to dock above the panes container.
func (b *TerminalSearchBar) Object() fyne.CanvasObject { return b.root }

// Visible reports whether the search/block bar is currently shown.
func (b *TerminalSearchBar) Visible() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.visible
}

// OpenSearch opens the scrollback search bar and focuses its text input (Ctrl+Shift+F).
func (b *TerminalSearchBar) OpenSearch() {
	b.mu.Lock()
	b.visible = true
	b.mode = searchModeFind
	win := b.window
	b.mu.Unlock()

	b.entry.Show()
	b.root.Show()
	b.refreshControls()
	if win != nil {
		win.Canvas().Focus(b.entry)
	}
}

// Close hides the bar and clears active search highlights.
func (b *TerminalSearchBar) Close() {
	b.mu.Lock()
	b.visible = false
	b.mu.Unlock()
	b.root.Hide()
}

// Search runs a case-insensitive search against the focused terminal screen and daemon
// `block.search` history for the focused session (REQ-DSK-013).
func (b *TerminalSearchBar) Search(query string) []SearchMatch {
	q := strings.TrimSpace(query)
	var matches []SearchMatch
	if q != "" {
		lowerQ := strings.ToLower(q)
		if b.visibleText != nil {
			for i, line := range strings.Split(b.visibleText(), "\n") {
				if strings.Contains(strings.ToLower(line), lowerQ) {
					matches = append(matches, SearchMatch{
						Line:    i + 1,
						Snippet: SanitizeLine(line, 100),
					})
				}
			}
		}
		if b.bridge != nil && b.focusedSession != nil {
			if sid := b.focusedSession(); sid != "" {
				var resp blockSearchResponse
				if err := callJSON(b.bridge, "block.search", map[string]any{
					paramSessionID: sid,
					"query":        q,
					paramLimit:     25,
				}, &resp); err == nil {
					for _, it := range resp.Items {
						bid := it.BlockID
						if bid == "" {
							bid = it.ID
						}
						snip := SanitizeLine(it.Snippet, 100)
						if snip == "" {
							snip = SanitizeLine(it.Command, 100)
						}
						matches = append(matches, SearchMatch{
							BlockID: bid,
							Snippet: snip,
						})
					}
				}
			}
		}
	}

	b.mu.Lock()
	b.mode = searchModeFind
	b.query = q
	b.matches = matches
	b.matchIdx = 0
	b.mu.Unlock()

	b.refreshControls()
	return matches
}

// Matches returns a copy of the current search matches.
func (b *TerminalSearchBar) Matches() []SearchMatch {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]SearchMatch, len(b.matches))
	copy(out, b.matches)
	return out
}

// CurrentMatchIndex returns the 0-based index of the active search match.
func (b *TerminalSearchBar) CurrentMatchIndex() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.matchIdx
}

// JumpBlock steps between OSC 133 command blocks in the focused pane (delta -1 = older/up,
// +1 = newer/down) and reveals the bar with 1-click "Send to Agent" (REQ-DSK-013).
func (b *TerminalSearchBar) JumpBlock(delta int) *BlockRow {
	var sid string
	if b.focusedSession != nil {
		sid = b.focusedSession()
	}
	if sid != "" && b.bridge != nil {
		var resp blockListResponse
		if err := callJSON(b.bridge, "block.list", map[string]any{
			paramSessionID: sid,
			paramLimit:     blockListLimit,
		}, &resp); err == nil {
			b.mu.Lock()
			b.blocks = resp.Items
			b.mu.Unlock()
		}
	}

	b.mu.Lock()
	b.visible = true
	b.mode = searchModeBlocks
	n := len(b.blocks)
	var chosen *BlockRow
	if n > 0 {
		if b.blockIdx < 0 || b.blockIdx >= n {
			b.blockIdx = 0
		} else {
			// blocks are newest-first: Up (-1) moves to older (index+1), Down (+1) to newer (index-1).
			if delta < 0 {
				b.blockIdx = (b.blockIdx + 1) % n
			} else if delta > 0 {
				b.blockIdx = (b.blockIdx - 1 + n) % n
			}
		}
		it := b.blocks[b.blockIdx]
		chosen = &BlockRow{
			ID:      it.ID,
			Command: SanitizeLine(it.Command, maxCommandRunes),
			Meta:    formatBlockMeta(it),
		}
	}
	b.mu.Unlock()

	b.entry.Hide()
	b.root.Show()
	b.refreshControls()
	return chosen
}

// SelectedBlockID returns the block ID currently targeted by block navigation or search match.
func (b *TerminalSearchBar) SelectedBlockID() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.mode == searchModeBlocks && b.blockIdx >= 0 && b.blockIdx < len(b.blocks) {
		return b.blocks[b.blockIdx].ID
	}
	if b.mode == searchModeFind && b.matchIdx >= 0 && b.matchIdx < len(b.matches) {
		return b.matches[b.matchIdx].BlockID
	}
	return ""
}

// Next moves to the next search match or newer OSC 133 block.
func (b *TerminalSearchBar) Next() {
	b.mu.Lock()
	mode := b.mode
	if mode == searchModeFind && len(b.matches) > 0 {
		b.matchIdx = (b.matchIdx + 1) % len(b.matches)
		b.mu.Unlock()
		b.refreshControls()
		return
	}
	b.mu.Unlock()
	if mode == searchModeBlocks {
		b.JumpBlock(+1)
	}
}

// Prev moves to the previous search match or older OSC 133 block.
func (b *TerminalSearchBar) Prev() {
	b.mu.Lock()
	mode := b.mode
	if mode == searchModeFind && len(b.matches) > 0 {
		b.matchIdx = (b.matchIdx - 1 + len(b.matches)) % len(b.matches)
		b.mu.Unlock()
		b.refreshControls()
		return
	}
	b.mu.Unlock()
	if mode == searchModeBlocks {
		b.JumpBlock(-1)
	}
}

// SendSelectedBlockToAgent attaches `@block:<id>` for the currently selected block/match into
// the active thread composer (REQ-DSK-013).
func (b *TerminalSearchBar) SendSelectedBlockToAgent() bool {
	b.mu.RLock()
	var bid, cmd string
	if b.mode == searchModeBlocks && b.blockIdx >= 0 && b.blockIdx < len(b.blocks) {
		bid = b.blocks[b.blockIdx].ID
		cmd = SanitizeLine(b.blocks[b.blockIdx].Command, 60)
	} else if b.mode == searchModeFind && b.matchIdx >= 0 && b.matchIdx < len(b.matches) {
		bid = b.matches[b.matchIdx].BlockID
		cmd = b.matches[b.matchIdx].Snippet
	}
	cb := b.onSendBlock
	b.mu.RUnlock()

	if bid == "" || cb == nil {
		return false
	}
	cb(bid, cmd)
	return true
}

func (b *TerminalSearchBar) refreshControls() {
	b.mu.RLock()
	mode := b.mode
	q := b.query
	matches := b.matches
	mIdx := b.matchIdx
	blocks := b.blocks
	bIdx := b.blockIdx
	b.mu.RUnlock()

	var text string
	hasBlock := false
	if mode == searchModeBlocks {
		if len(blocks) == 0 || bIdx < 0 || bIdx >= len(blocks) {
			text = "No OSC 133 blocks recorded in this pane"
		} else {
			it := blocks[bIdx]
			cmd := SanitizeLine(it.Command, 48)
			if cmd == "" {
				cmd = "(no command)"
			}
			text = fmt.Sprintf("Block %d/%d · %s · %s", bIdx+1, len(blocks), cmd, formatBlockMeta(it))
			hasBlock = it.ID != ""
		}
	} else {
		if q == "" {
			text = "Type to search"
		} else if len(matches) == 0 {
			text = "0 matches"
		} else {
			cur := matches[mIdx]
			if cur.Snippet != "" {
				text = fmt.Sprintf("%d/%d · %s", mIdx+1, len(matches), SanitizeLine(cur.Snippet, 48))
			} else {
				text = fmt.Sprintf("%d/%d", mIdx+1, len(matches))
			}
			hasBlock = cur.BlockID != ""
		}
	}

	b.summaryLabel.SetText(text)
	if hasBlock {
		b.sendAgentBtn.Enable()
		b.sendAgentBtn.Show()
	} else {
		b.sendAgentBtn.Hide()
	}
	b.bar.Refresh()
}

func formatBlockMeta(it blockListItem) string {
	parts := make([]string, 0, 2)
	if st := SanitizeLine(it.State, 24); st != "" {
		parts = append(parts, st)
	}
	if it.ExitCode != nil {
		parts = append(parts, fmt.Sprintf("exit %d", *it.ExitCode))
	}
	return strings.Join(parts, " · ")
}
