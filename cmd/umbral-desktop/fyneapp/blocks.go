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
	blockListLimit  = 50
	maxCommandRunes = 120
)

// BlockRow is one sanitized command block displayed in the Blocks panel.
type BlockRow struct {
	ID      string
	Command string
	Meta    string
}

type blockListItem struct {
	ID       string `json:"id"`
	Command  string `json:"command"`
	State    string `json:"state"`
	ExitCode *int   `json:"exit_code"`
	CWD      string `json:"cwd"`
}

type blockListResponse struct {
	Items []blockListItem `json:"items"`
}

type blockGetResponse struct {
	OutputPlain string `json:"output_plain"`
}

// BlocksView displays command blocks for the focused terminal session with sanitized
// single-line titles (REQ-TUI-001 / T-HRD-38 parity) and expandable plain output.
type BlocksView struct {
	bridge BridgeClient
	status *StatusBar

	mu           sync.RWMutex
	items        []BlockRow
	selectedID   string
	selectedCmd  string
	onSendAgent  func(blockID, command string)
	output       string
	listBox      *fyne.Container
	outputBox    *widget.Label
	sendAgentBtn *widget.Button
	root         fyne.CanvasObject
}

// NewBlocksView constructs the Blocks side-panel view over bridge.
func NewBlocksView(bridge BridgeClient, status *StatusBar) *BlocksView {
	listBox := container.NewVBox(widget.NewLabel("No pane."))
	outputBox := widget.NewLabel("")
	outputBox.Wrapping = fyne.TextWrapWord

	bv := &BlocksView{
		bridge:    bridge,
		status:    status,
		listBox:   listBox,
		outputBox: outputBox,
	}
	bv.sendAgentBtn = widget.NewButton("Send to Agent", func() {
		bv.mu.RLock()
		bid, cmd, cb := bv.selectedID, bv.selectedCmd, bv.onSendAgent
		bv.mu.RUnlock()
		if bid != "" && cb != nil {
			cb(bid, cmd)
		}
	})
	bv.sendAgentBtn.Importance = widget.HighImportance
	bv.sendAgentBtn.Disable()

	detail := container.NewBorder(container.NewHBox(bv.sendAgentBtn), nil, nil, nil, container.NewVScroll(outputBox))
	split := container.NewVSplit(container.NewVScroll(listBox), detail)
	split.SetOffset(0.6)
	bv.root = split
	return bv
}

// SetOnSendToAgent wires the 1-click "Send to Agent" action for a selected block (REQ-DSK-013).
func (b *BlocksView) SetOnSendToAgent(fn func(blockID, command string)) {
	b.mu.Lock()
	b.onSendAgent = fn
	b.mu.Unlock()
}

// Object returns the top-level widget for embedding in the side panel.
func (b *BlocksView) Object() fyne.CanvasObject { return b.root }

// Items returns the currently loaded sanitized block rows.
func (b *BlocksView) Items() []BlockRow {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]BlockRow, len(b.items))
	copy(out, b.items)
	return out
}

// Refresh fetches up to 50 recent command blocks for sessionID.
func (b *BlocksView) Refresh(sessionID string) error {
	if sessionID == "" {
		b.mu.Lock()
		b.items = nil
		b.mu.Unlock()
		b.listBox.Objects = []fyne.CanvasObject{widget.NewLabel("No pane.")}
		b.listBox.Refresh()
		return nil
	}
	if b.bridge == nil {
		return nil
	}

	var resp blockListResponse
	if err := callJSON(b.bridge, "block.list", map[string]any{
		paramSessionID: sessionID,
		paramLimit:     blockListLimit,
	}, &resp); err != nil {
		if b.status != nil {
			b.status.ShowError(err)
		}
		return err
	}

	rows := make([]BlockRow, 0, len(resp.Items))
	objs := make([]fyne.CanvasObject, 0, len(resp.Items)*2)
	for _, it := range resp.Items {
		cmd := SanitizeLine(it.Command, maxCommandRunes)
		if cmd == "" {
			cmd = "(no command)"
		}
		metaParts := make([]string, 0, 3)
		if st := SanitizeLine(it.State, 32); st != "" {
			metaParts = append(metaParts, st)
		}
		if it.ExitCode != nil {
			metaParts = append(metaParts, fmt.Sprintf("exit %d", *it.ExitCode))
		}
		if cwd := SanitizeLine(it.CWD, 80); cwd != "" {
			metaParts = append(metaParts, cwd)
		}
		meta := strings.Join(metaParts, " · ")

		row := BlockRow{ID: it.ID, Command: cmd, Meta: meta}
		rows = append(rows, row)

		blockID := it.ID
		btn := widget.NewButton(cmd, func() {
			_, _ = b.SelectBlock(blockID)
		})
		btn.Alignment = widget.ButtonAlignLeading
		objs = append(objs, btn, widget.NewLabel(meta))
	}
	if len(objs) == 0 {
		objs = append(objs, widget.NewLabel("No blocks recorded yet."))
	}

	b.mu.Lock()
	b.items = rows
	b.mu.Unlock()

	b.listBox.Objects = objs
	b.listBox.Refresh()
	return nil
}

// SelectBlock loads the plain output of blockID via block.get and displays it sanitized.
func (b *BlocksView) SelectBlock(blockID string) (string, error) {
	if b.bridge == nil {
		return "", nil
	}
	var resp blockGetResponse
	if err := callJSON(b.bridge, "block.get", map[string]string{
		"block_id": blockID,
		"include":  "plain",
	}, &resp); err != nil {
		if b.status != nil {
			b.status.ShowError(err)
		}
		return "", err
	}
	clean := SanitizeMultiline(resp.OutputPlain)
	b.mu.Lock()
	b.output = clean
	b.selectedID = blockID
	b.selectedCmd = ""
	for _, it := range b.items {
		if it.ID == blockID {
			b.selectedCmd = it.Command
			break
		}
	}
	b.mu.Unlock()
	if b.sendAgentBtn != nil {
		b.sendAgentBtn.Enable()
	}
	b.outputBox.SetText(clean)
	return clean, nil
}
