package fyneapp

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

const statusDeleted = "deleted"

// WorktreeFileEntry is one path entry returned by `worktree.files` (REQ-DSK-003).
type WorktreeFileEntry struct {
	Path   string `json:"path"`
	Status string `json:"status"`
}

type worktreeFilesResponse struct {
	Items     []WorktreeFileEntry `json:"items"`
	Truncated bool                `json:"truncated"`
}

type worktreeReadResponse struct {
	Path      string  `json:"path"`
	Content   *string `json:"content"`
	SHA256    string  `json:"sha256"`
	SizeBytes int64   `json:"size_bytes"`
	Editable  bool    `json:"editable"`
	Binary    bool    `json:"binary"`
}

type worktreeWriteResponse struct {
	SHA256 string `json:"sha256"`
}

// FilesView displays the active thread's worktree as a hierarchical file tree with changed-file
// badges and an inline read-only/editable editor using optimistic sha256 locking (REQ-DSK-003).
type FilesView struct {
	bridge BridgeClient
	status *StatusBar

	mu         sync.RWMutex
	worktreeID string
	branch     string
	truncated  bool
	children   map[string][]string
	isDir      map[string]bool
	fileStatus map[string]string
	openPath   string
	editable   bool
	sha256     string

	headerLbl   *widget.Label
	truncLbl    *widget.Label
	tree        *widget.Tree
	fileTitle   *widget.Label
	fileMeta    *widget.Label
	editor      *widget.Entry
	saveBtn     *widget.Button
	placeholder *widget.Label
	root        fyne.CanvasObject
}

// NewFilesView constructs the Files tree + editor side-panel view over bridge.
func NewFilesView(bridge BridgeClient, status *StatusBar) *FilesView {
	v := &FilesView{
		bridge:      bridge,
		status:      status,
		children:    make(map[string][]string),
		isDir:       make(map[string]bool),
		fileStatus:  make(map[string]string),
		headerLbl:   widget.NewLabelWithStyle("No active worktree.", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		truncLbl:    widget.NewLabel(""),
		fileTitle:   widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		fileMeta:    widget.NewLabel(""),
		editor:      widget.NewMultiLineEntry(),
		placeholder: widget.NewLabel("Select a file to inspect."),
	}
	v.truncLbl.Hide()
	v.editor.TextStyle = fyne.TextStyle{Monospace: true}
	v.editor.Disable()
	v.saveBtn = widget.NewButton("Save", func() { _ = v.Save() })
	v.saveBtn.Hide()

	v.tree = widget.NewTree(
		func(uid widget.TreeNodeID) []widget.TreeNodeID {
			return v.TreeChildren(uid)
		},
		func(uid widget.TreeNodeID) bool {
			return v.isBranch(uid)
		},
		func(_ bool) fyne.CanvasObject {
			return widget.NewLabel("")
		},
		func(uid widget.TreeNodeID, _ bool, obj fyne.CanvasObject) {
			if lbl, ok := obj.(*widget.Label); ok {
				lbl.SetText(v.FileLabel(uid))
			}
		},
	)
	v.tree.OnSelected = func(uid widget.TreeNodeID) {
		if !v.isBranch(uid) {
			_ = v.OpenFile(uid)
		}
	}

	top := container.NewVBox(v.headerLbl, v.truncLbl)
	treePane := container.NewBorder(top, nil, nil, nil, v.tree)
	editorHead := container.NewVBox(v.fileTitle, v.fileMeta, v.placeholder)
	editorPane := container.NewBorder(editorHead, v.saveBtn, nil, nil, v.editor)

	split := container.NewVSplit(treePane, editorPane)
	split.SetOffset(0.45)
	v.root = split
	return v
}

// Object returns the top-level Files widget.
func (v *FilesView) Object() fyne.CanvasObject { return v.root }

// ActiveWorktreeID returns the worktree ID whose files are currently shown.
func (v *FilesView) ActiveWorktreeID() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.worktreeID
}

// Truncated reports whether worktree.files truncated the listing.
func (v *FilesView) Truncated() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.truncated
}

// TreeChildren returns sorted child node IDs under uid ("" for root), directories first.
func (v *FilesView) TreeChildren(uid string) []string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	src := v.children[uid]
	out := make([]string, len(src))
	copy(out, src)
	return out
}

// FileLabel returns the display label for a directory or file node (with [M]/[A]/[D] badges).
func (v *FilesView) FileLabel(uid string) string {
	v.mu.RLock()
	dir := v.isDir[uid]
	st := v.fileStatus[uid]
	v.mu.RUnlock()

	base := SanitizeLine(path.Base(uid), 120)
	if dir {
		return base + "/"
	}
	if st != "" {
		return fmt.Sprintf("[%s] %s", strings.ToUpper(st[:1]), base)
	}
	return base
}

// OpenPath returns the currently opened file path inside the worktree.
func (v *FilesView) OpenPath() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.openPath
}

// IsEditable reports whether the currently opened file can be edited and saved.
func (v *FilesView) IsEditable() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.editable
}

// CurrentSHA256 returns the optimistic-lock digest held for the currently opened file.
func (v *FilesView) CurrentSHA256() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.sha256
}

// EditorContent returns the current text in the inline editor.
func (v *FilesView) EditorContent() string {
	return v.editor.Text
}

// SetEditorContent updates the inline editor text.
func (v *FilesView) SetEditorContent(text string) {
	v.editor.SetText(text)
}

// Refresh loads the active worktree for (workspaceID, activeThreadID) and builds its file tree.
func (v *FilesView) Refresh(workspaceID, activeThreadID string) error {
	if v.bridge == nil {
		return nil
	}
	params := map[string]string{}
	if workspaceID != "" {
		params["workspace_id"] = workspaceID
	}
	var list worktreeListResponse
	if err := callJSON(v.bridge, "worktree.list", params, &list); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}

	var chosen *WorktreeInfo
	for i := range list.Items {
		if list.Items[i].State != worktreeStateActive {
			continue
		}
		if chosen == nil {
			chosen = &list.Items[i]
		}
		if activeThreadID != "" && list.Items[i].ThreadID == activeThreadID {
			chosen = &list.Items[i]
			break
		}
	}

	if chosen == nil {
		v.mu.Lock()
		v.worktreeID = ""
		v.branch = ""
		v.truncated = false
		v.children = make(map[string][]string)
		v.isDir = make(map[string]bool)
		v.fileStatus = make(map[string]string)
		v.mu.Unlock()
		v.headerLbl.SetText("No active worktree.")
		v.truncLbl.Hide()
		v.tree.Refresh()
		return nil
	}

	var resp worktreeFilesResponse
	if err := callJSON(v.bridge, "worktree.files", map[string]string{paramWorktreeID: chosen.ID}, &resp); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}

	children, isDir, fileStatus := buildFileTreeIndex(resp.Items)
	title := SanitizeLine(chosen.Branch, 80)
	if title == "" {
		title = chosen.ID
	}

	v.mu.Lock()
	v.worktreeID = chosen.ID
	v.branch = title
	v.truncated = resp.Truncated
	v.children = children
	v.isDir = isDir
	v.fileStatus = fileStatus
	v.mu.Unlock()

	v.headerLbl.SetText(title)
	if resp.Truncated {
		v.truncLbl.SetText("Only the first files are listed.")
		v.truncLbl.Show()
	} else {
		v.truncLbl.Hide()
	}
	v.tree.Refresh()
	return nil
}

// OpenFile fetches filePath via worktree.read_file and loads it read-only or editable (REQ-DSK-003).
func (v *FilesView) OpenFile(filePath string) error {
	v.mu.RLock()
	wtID := v.worktreeID
	st := v.fileStatus[filePath]
	v.mu.RUnlock()

	if wtID == "" {
		return errors.New("no active worktree")
	}
	if st == statusDeleted {
		return fmt.Errorf("file %q is deleted", filePath)
	}
	if v.bridge == nil {
		return nil
	}

	var resp worktreeReadResponse
	if err := callJSON(v.bridge, "worktree.read_file", map[string]string{
		paramWorktreeID: wtID,
		"path":          filePath,
	}, &resp); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}

	v.fileTitle.SetText(SanitizeLine(filePath, 160))
	access := "read-only"
	if resp.Editable && resp.Content != nil {
		access = "editable"
	}
	v.fileMeta.SetText(fmt.Sprintf("%d bytes · %s", resp.SizeBytes, access))

	if resp.Content == nil {
		msg := "This file is not shown."
		if resp.Binary {
			msg = "A binary file is not shown."
		}
		v.mu.Lock()
		v.openPath = filePath
		v.editable = false
		v.sha256 = ""
		v.mu.Unlock()

		v.placeholder.SetText(msg)
		v.placeholder.Show()
		v.editor.SetText("")
		v.editor.Disable()
		v.saveBtn.Hide()
		return nil
	}

	v.mu.Lock()
	v.openPath = filePath
	v.editable = resp.Editable
	v.sha256 = resp.SHA256
	v.mu.Unlock()

	v.placeholder.Hide()
	v.editor.SetText(*resp.Content)
	if resp.Editable {
		v.editor.Enable()
		v.saveBtn.Show()
	} else {
		v.editor.Disable()
		v.saveBtn.Hide()
	}
	return nil
}

// Save writes the inline editor content back via worktree.write_file using expected_sha256.
func (v *FilesView) Save() error {
	v.mu.RLock()
	wtID := v.worktreeID
	filePath := v.openPath
	editable := v.editable
	sha := v.sha256
	v.mu.RUnlock()

	if wtID == "" || filePath == "" {
		return errors.New("no file is open")
	}
	if !editable {
		err := fmt.Errorf("file %q is read-only", filePath)
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	if v.bridge == nil {
		return nil
	}

	var resp worktreeWriteResponse
	if err := callJSON(v.bridge, "worktree.write_file", map[string]any{
		paramWorktreeID:   wtID,
		"path":            filePath,
		"content":         v.editor.Text,
		"expected_sha256": sha,
	}, &resp); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}

	v.mu.Lock()
	v.sha256 = resp.SHA256
	v.mu.Unlock()

	if v.status != nil {
		v.status.SetStatus("Saved " + filePath + ".")
	}
	return nil
}

func (v *FilesView) isBranch(uid string) bool {
	if uid == "" {
		return true
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.isDir[uid]
}

func buildFileTreeIndex(items []WorktreeFileEntry) (map[string][]string, map[string]bool, map[string]string) {
	childSet := make(map[string]map[string]bool)
	isDir := make(map[string]bool)
	fileStatus := make(map[string]string)

	addChild := func(parent, child string) {
		if childSet[parent] == nil {
			childSet[parent] = make(map[string]bool)
		}
		childSet[parent][child] = true
	}

	for _, it := range items {
		clean := strings.TrimPrefix(path.Clean(it.Path), "/")
		if clean == "" || clean == "." {
			continue
		}
		fileStatus[clean] = it.Status
		parts := strings.Split(clean, "/")
		parent := ""
		for i := range len(parts) - 1 {
			dir := parts[i]
			if parent != "" {
				dir = parent + "/" + parts[i]
			}
			isDir[dir] = true
			addChild(parent, dir)
			parent = dir
		}
		addChild(parent, clean)
	}

	children := make(map[string][]string, len(childSet))
	for parent, set := range childSet {
		list := make([]string, 0, len(set))
		for c := range set {
			list = append(list, c)
		}
		slices.SortFunc(list, func(a, b string) int {
			da, db := isDir[a], isDir[b]
			if da != db {
				if da {
					return -1
				}
				return 1
			}
			return strings.Compare(a, b)
		})
		children[parent] = list
	}
	return children, isDir, fileStatus
}
