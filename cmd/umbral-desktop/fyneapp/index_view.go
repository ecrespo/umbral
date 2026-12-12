package fyneapp

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

const cmdIndex = "/index"

// IndexView renders Umbral Desktop's local hybrid semantic code index modal (DD-040, REQ-IDX-006).
type IndexView struct {
	bridge BridgeClient
	status *StatusBar

	mu        sync.RWMutex
	rootPath  string
	roots     []desktop.IndexRootStatusView
	lastMode  string
	hits      []desktop.IndexSearchHitView
	statusMsg string

	rootEntry  *widget.Entry
	queryEntry *widget.Entry
	statusLbl  *widget.Label
	rootsBox   *fyne.Container
	hitsBox    *fyne.Container
	content    fyne.CanvasObject
}

// NewIndexView builds the Desktop Semantic Index modal view.
func NewIndexView(b BridgeClient, status *StatusBar) *IndexView {
	cwd, _ := os.Getwd()
	v := &IndexView{
		bridge:   b,
		status:   status,
		rootPath: cwd,
	}
	v.rootEntry = widget.NewEntry()
	v.rootEntry.SetPlaceHolder("Workspace / repository root path")
	v.rootEntry.SetText(cwd)
	v.rootEntry.OnChanged = func(s string) {
		v.mu.Lock()
		v.rootPath = strings.TrimSpace(s)
		v.mu.Unlock()
	}

	v.queryEntry = widget.NewEntry()
	v.queryEntry.SetPlaceHolder("Search concepts, architecture, or symbols…")
	v.queryEntry.OnSubmitted = func(q string) {
		go func() { _, _ = v.Search(q) }()
	}

	v.statusLbl = widget.NewLabel("Ready — click Build to index this workspace locally.")
	v.statusLbl.Wrapping = fyne.TextWrapWord
	v.rootsBox = container.NewVBox()
	v.hitsBox = container.NewVBox()

	buildBtn := widget.NewButton("Build", func() {
		go func() { _, _ = v.Build(false) }()
	})
	buildBtn.Importance = widget.HighImportance
	rebuildBtn := widget.NewButton("Rebuild", func() {
		go func() { _, _ = v.Build(true) }()
	})
	clearBtn := widget.NewButton("Clear", func() {
		go func() { _, _ = v.Clear() }()
	})
	refreshBtn := widget.NewButton("Refresh", func() {
		go func() { _ = v.Refresh() }()
	})
	searchBtn := widget.NewButton("Search", func() {
		go func() { _, _ = v.Search(v.queryEntry.Text) }()
	})

	top := container.NewVBox(
		widget.NewLabelWithStyle("Repository Root", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		v.rootEntry,
		container.NewHBox(buildBtn, rebuildBtn, clearBtn, refreshBtn),
		v.statusLbl,
		widget.NewSeparator(),
		widget.NewLabelWithStyle("Indexed Roots", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		v.rootsBox,
		widget.NewSeparator(),
		widget.NewLabelWithStyle("Hybrid Semantic Search", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		container.NewBorder(nil, nil, nil, searchBtn, v.queryEntry),
	)
	v.content = container.NewBorder(top, nil, nil, nil, container.NewVScroll(v.hitsBox))
	return v
}

// SetRootPath updates the default workspace root shown in the modal.
func (v *IndexView) SetRootPath(p string) {
	p = strings.TrimSpace(p)
	if p == "" {
		return
	}
	v.mu.Lock()
	v.rootPath = p
	v.mu.Unlock()
	fyne.Do(func() { v.rootEntry.SetText(p) })
}

// Roots returns a snapshot of the loaded indexed roots.
func (v *IndexView) Roots() []desktop.IndexRootStatusView {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]desktop.IndexRootStatusView, len(v.roots))
	copy(out, v.roots)
	return out
}

// Hits returns a snapshot of the last search hits.
func (v *IndexView) Hits() []desktop.IndexSearchHitView {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]desktop.IndexSearchHitView, len(v.hits))
	copy(out, v.hits)
	return out
}

// Mode returns the retrieval mode (`hybrid` or `lexical_only`) from the last search.
func (v *IndexView) Mode() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.lastMode
}

// Refresh loads `index.status` from the daemon.
func (v *IndexView) Refresh() error {
	if v.bridge == nil {
		return nil
	}
	roots, err := v.bridge.IndexStatus("")
	if err != nil {
		v.setStatus("Error: " + err.Error())
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.mu.Lock()
	v.roots = roots
	v.mu.Unlock()
	v.renderRoots()
	return nil
}

// Build triggers incremental (`force=false`) or full (`force=true`) indexing via `index.build`.
func (v *IndexView) Build(force bool) (desktop.IndexBuildStatsView, error) {
	if v.bridge == nil {
		return desktop.IndexBuildStatsView{}, nil
	}
	v.mu.RLock()
	root := v.rootPath
	v.mu.RUnlock()
	v.setStatus("Indexing " + SanitizeLine(root, 120) + "…")
	stats, err := v.bridge.IndexBuild(root, force)
	if err != nil {
		v.setStatus("Build failed: " + err.Error())
		if v.status != nil {
			v.status.ShowError(err)
		}
		return desktop.IndexBuildStatsView{}, err
	}
	v.setStatus(fmt.Sprintf("Indexed (%s): %d files, %d chunks (+%d ~%d -%d skip=%d, %dms)",
		SanitizeLine(stats.Root.Mode, 20), stats.Root.FileCount, stats.Root.ChunkCount,
		stats.FilesAdded, stats.FilesUpdated, stats.FilesRemoved, stats.FilesSkipped, stats.DurationMs))
	_ = v.Refresh()
	return stats, nil
}

// Search executes `index.search` for the active root and displays ranked hits.
func (v *IndexView) Search(query string) (desktop.IndexSearchResultView, error) {
	if v.bridge == nil {
		return desktop.IndexSearchResultView{}, nil
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return desktop.IndexSearchResultView{}, nil
	}
	v.mu.RLock()
	root := v.rootPath
	v.mu.RUnlock()
	res, err := v.bridge.IndexSearch(root, query, 12)
	if err != nil {
		v.setStatus("Search failed: " + err.Error())
		if v.status != nil {
			v.status.ShowError(err)
		}
		return desktop.IndexSearchResultView{}, err
	}
	v.mu.Lock()
	v.lastMode = res.Mode
	v.hits = res.Hits
	v.mu.Unlock()
	v.setStatus(fmt.Sprintf("Found %d hits (%s)", len(res.Hits), SanitizeLine(res.Mode, 24)))
	v.renderHits()
	return res, nil
}

// Clear removes all indexed chunks for the active root via `index.clear`.
func (v *IndexView) Clear() (bool, error) {
	if v.bridge == nil {
		return false, nil
	}
	v.mu.RLock()
	root := v.rootPath
	v.mu.RUnlock()
	deleted, err := v.bridge.IndexClear(root)
	if err != nil {
		v.setStatus("Clear failed: " + err.Error())
		if v.status != nil {
			v.status.ShowError(err)
		}
		return false, err
	}
	v.mu.Lock()
	v.hits = nil
	v.mu.Unlock()
	if deleted {
		v.setStatus("Cleared semantic index for " + SanitizeLine(root, 120))
	} else {
		v.setStatus("No semantic index found for " + SanitizeLine(root, 120))
	}
	v.renderHits()
	_ = v.Refresh()
	return deleted, nil
}

// ShowModal opens the Semantic Index view in a Fyne dialog.
func (v *IndexView) ShowModal(win fyne.Window) {
	if win == nil {
		return
	}
	go func() { _ = v.Refresh() }()
	fyne.Do(func() {
		d := dialog.NewCustom("Local Semantic Code Index (/index)", "Close", v.content, win)
		d.Resize(fyne.NewSize(780, 560))
		d.Show()
	})
}

func (v *IndexView) setStatus(msg string) {
	v.mu.Lock()
	v.statusMsg = msg
	v.mu.Unlock()
	fyne.Do(func() { v.statusLbl.SetText(msg) })
}

func (v *IndexView) renderRoots() {
	roots := v.Roots()
	fyne.Do(func() {
		objs := make([]fyne.CanvasObject, 0, max(len(roots), 1))
		if len(roots) == 0 {
			objs = append(objs, widget.NewLabel("No indexed repositories yet."))
		}
		for _, r := range roots {
			model := SanitizeLine(r.EmbedModel, 40)
			if model == "" {
				model = "lexical_only"
			}
			line := fmt.Sprintf("• %s  [%s · %s · %d files · %d chunks · %s]",
				SanitizeLine(r.RootPath, 100), SanitizeLine(r.State, 16), SanitizeLine(r.Mode, 16),
				r.FileCount, r.ChunkCount, model)
			lbl := widget.NewLabel(line)
			lbl.Wrapping = fyne.TextWrapWord
			objs = append(objs, lbl)
		}
		v.rootsBox.Objects = objs
		v.rootsBox.Refresh()
	})
}

func (v *IndexView) renderHits() {
	hits := v.Hits()
	fyne.Do(func() {
		objs := make([]fyne.CanvasObject, 0, max(len(hits), 1))
		if len(hits) == 0 {
			objs = append(objs, widget.NewLabel("No search hits."))
		}
		for i, h := range hits {
			meta := SanitizeLine(h.Kind, 16)
			if h.Symbol != "" {
				meta = SanitizeLine(h.Symbol, 48) + ", " + meta
			}
			hdr := widget.NewLabelWithStyle(
				fmt.Sprintf("[%d] %s:%d-%d (%s) score=%.4f", i+1, SanitizeLine(h.Path, 120), h.StartLine, h.EndLine, meta, h.Score),
				fyne.TextAlignLeading,
				fyne.TextStyle{Bold: true},
			)
			snip := widget.NewLabel(SanitizeLine(h.Snippet, 220))
			snip.Wrapping = fyne.TextWrapWord
			objs = append(objs, container.NewVBox(hdr, snip))
		}
		v.hitsBox.Objects = objs
		v.hitsBox.Refresh()
	})
}
