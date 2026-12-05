package fyneapp

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// DiffFile is one file entry in an approval's `hunks` or `worktree.diff`'s `files` (REQ-DSK-002).
type DiffFile struct {
	Path   string     `json:"path"`
	Status string     `json:"status"`
	Hunks  []DiffHunk `json:"hunks"`
}

// DiffHunk is one selectable unified diff hunk.
type DiffHunk struct {
	ID     string   `json:"id"`
	Header string   `json:"header"`
	Lines  []string `json:"lines"`
}

// LandingWarning flags an added or modified file under git core.hooksPath or core.fsmonitor (T-HRD-41).
type LandingWarning struct {
	Path    string `json:"path"`
	Setting string `json:"setting"`
	Value   string `json:"value"`
	Message string `json:"message"`
}

type hunkEntry struct {
	id    string
	check *widget.Check
}

// HunkPicker renders diff files and selectable hunk checkboxes (all checked by default) for
// both Approvals (REQ-DSK-002) and Worktree review (REQ-WT-003 / T-HRD-41).
type HunkPicker struct {
	root    fyne.CanvasObject
	entries []hunkEntry
	byID    map[string]*widget.Check
}

// NewHunkPicker builds a picker over files, attaching any matching landing warnings under each
// offending file header.
func NewHunkPicker(files []DiffFile, warnings []LandingWarning) *HunkPicker {
	warned := make(map[string][]LandingWarning)
	for _, w := range warnings {
		warned[w.Path] = append(warned[w.Path], w)
	}

	box := container.NewVBox()
	entries := make([]hunkEntry, 0)
	byID := make(map[string]*widget.Check)

	for _, f := range files {
		header := SanitizeLine(strings.TrimSpace(f.Status+" "+f.Path), 160)
		box.Add(widget.NewLabelWithStyle(header, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))

		for _, w := range warned[f.Path] {
			msg := w.Message
			if msg == "" {
				msg = fmt.Sprintf("landing will run %s (%s=%s)", w.Path, w.Setting, w.Value)
			}
			warnLbl := widget.NewLabel("WARNING: " + SanitizeLine(msg, 200))
			warnLbl.Wrapping = fyne.TextWrapWord
			box.Add(warnLbl)
		}

		if len(f.Hunks) == 0 {
			box.Add(widget.NewLabel("no hunks to choose: a binary file or a mode change"))
			continue
		}
		for _, h := range f.Hunks {
			chk := widget.NewCheck(SanitizeLine(h.Header, 120), nil)
			chk.Checked = true
			entries = append(entries, hunkEntry{id: h.ID, check: chk})
			byID[h.ID] = chk

			diffText := SanitizeMultiline(strings.Join(h.Lines, "\n"))
			diffLbl := widget.NewLabelWithStyle(diffText, fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
			diffLbl.Wrapping = fyne.TextWrapWord
			box.Add(chk)
			box.Add(diffLbl)
		}
	}

	return &HunkPicker{
		root:    box,
		entries: entries,
		byID:    byID,
	}
}

// Object returns the picker's canvas object.
func (p *HunkPicker) Object() fyne.CanvasObject { return p.root }

// Total returns the total number of selectable hunks.
func (p *HunkPicker) Total() int { return len(p.entries) }

// CheckedIDs returns the IDs of all currently checked hunks in display order.
func (p *HunkPicker) CheckedIDs() []string {
	out := make([]string, 0, len(p.entries))
	for _, e := range p.entries {
		if e.check.Checked {
			out = append(out, e.id)
		}
	}
	return out
}

// UncheckedIDs returns the IDs of all currently unchecked hunks in display order.
func (p *HunkPicker) UncheckedIDs() []string {
	out := make([]string, 0, len(p.entries))
	for _, e := range p.entries {
		if !e.check.Checked {
			out = append(out, e.id)
		}
	}
	return out
}

// SetChecked toggles one hunk checkbox by ID.
func (p *HunkPicker) SetChecked(hunkID string, checked bool) error {
	chk, ok := p.byID[hunkID]
	if !ok {
		return fmt.Errorf("unknown hunk %q", hunkID)
	}
	chk.SetChecked(checked)
	return nil
}
