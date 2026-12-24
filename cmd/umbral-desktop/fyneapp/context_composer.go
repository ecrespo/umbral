package fyneapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

const (
	ctxKindFolder = "folder"
	ctxKindFile   = "file"
	ctxKindImage  = "image"
	ctxKindAudio  = "audio"
	ctxKindVideo  = "video"
	ctxKindDir    = "dir"
)

// PendingAttachment represents one per-message file, image, or folder attachment queued in
// the composer before SendPrompt submits it on `thread.send` (REQ-DSK-009).
type PendingAttachment struct {
	Kind  string `json:"kind"`
	Ref   string `json:"ref"`
	Label string `json:"label"`
}

// SetWindow attaches the host Fyne window so native file/folder pickers, popup menus, and
// 1-by-1 folder write-approval dialogs can be displayed.
func (v *ThreadsView) SetWindow(w fyne.Window) {
	v.mu.Lock()
	v.win = w
	v.mu.Unlock()
}

// SetTranslator wires the i18n translator for localized `+ Add Context` labels (REQ-DSK-007, REQ-DSK-009).
func (v *ThreadsView) SetTranslator(tr *Translator) {
	v.mu.Lock()
	v.i18n = tr
	v.mu.Unlock()
	v.ApplyLabels(tr)
}

func (v *ThreadsView) tr(key, fallback string) string {
	v.mu.RLock()
	tr := v.i18n
	v.mu.RUnlock()
	if tr == nil {
		return fallback
	}
	val := tr.T(key)
	if val == key {
		return fallback
	}
	return val
}

// ApplyLabels updates localized composer button text after a language change.
func (v *ThreadsView) ApplyLabels(tr *Translator) {
	v.mu.Lock()
	if tr != nil {
		v.i18n = tr
	}
	btn := v.addContextBtn
	v.mu.Unlock()
	if btn != nil {
		label := v.tr("context.add_btn", "+ Add Context")
		fyne.Do(func() {
			btn.SetText(label)
		})
	}
	v.refreshTargetButton()
}

// AddContextMenuLabels returns the localized `+ Add Context` menu options
// (Files, Folder, Images, Audio, Video, @ Mentions, / Actions) for rendering and UI verification.
func (v *ThreadsView) AddContextMenuLabels() []string {
	return []string{
		v.tr("context.files", "Files"),
		v.tr("context.folder", "Folder (Repository)"),
		v.tr("context.images", "Images"),
		v.tr("context.audio", "Audio"),
		v.tr("context.video", "Video"),
		v.tr("context.mentions", "@ Mentions"),
		v.tr("context.actions", "/ Actions"),
	}
}

// WorkspaceContextItems returns a copy of the persistent workspace folders, files, and images.
func (v *ThreadsView) WorkspaceContextItems() []desktop.WorkspaceContextItemView {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]desktop.WorkspaceContextItemView, len(v.workspaceContext))
	copy(out, v.workspaceContext)
	return out
}

// PendingAttachments returns a copy of the per-message attachments queued for the next send.
func (v *ThreadsView) PendingAttachments() []PendingAttachment {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]PendingAttachment, len(v.pendingAttachments))
	copy(out, v.pendingAttachments)
	return out
}

// RefreshWorkspaceContext reloads persistent context items for the active workspace.
func (v *ThreadsView) RefreshWorkspaceContext() error {
	v.mu.RLock()
	wsID := v.workspaceID
	v.mu.RUnlock()
	return v.refreshWorkspaceContext(wsID)
}

func (v *ThreadsView) refreshWorkspaceContext(workspaceID string) error {
	if workspaceID == "" || v.bridge == nil {
		v.mu.Lock()
		v.workspaceContext = nil
		v.mu.Unlock()
		v.renderContextChips()
		return nil
	}
	items, err := v.bridge.WorkspaceContextList(workspaceID)
	if err != nil {
		return err
	}
	v.mu.Lock()
	if v.workspaceID == workspaceID {
		v.workspaceContext = items
	}
	v.mu.Unlock()
	v.renderContextChips()
	return nil
}

// HandleWorkspaceContextChanged handles `workspace.context_changed` daemon notifications
// so chips stay synchronized live across Desktop, TUI, and CLI (REQ-WS-009, REQ-DSK-009).
func (v *ThreadsView) HandleWorkspaceContextChanged(raw json.RawMessage) {
	var ev struct {
		WorkspaceID string `json:"workspace_id"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		return
	}
	v.mu.RLock()
	wsID := v.workspaceID
	v.mu.RUnlock()
	if ev.WorkspaceID != "" && wsID != "" && ev.WorkspaceID != wsID {
		return
	}
	_ = v.refreshWorkspaceContext(wsID)
}

// AttachWorkspaceFolder attaches a folder to the current workspace as read-only first,
// and only grants write_approved=true when approveWrite is explicitly confirmed 1-by-1
// (REQ-WS-009, REQ-DSK-009).
func (v *ThreadsView) AttachWorkspaceFolder(path string, approveWrite bool) (desktop.WorkspaceContextItemView, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return desktop.WorkspaceContextItemView{}, errors.New("folder path cannot be empty")
	}
	v.mu.RLock()
	wsID := v.workspaceID
	v.mu.RUnlock()
	if wsID == "" {
		return desktop.WorkspaceContextItemView{}, errors.New("no workspace is focused")
	}
	if v.bridge == nil {
		return desktop.WorkspaceContextItemView{}, errors.New("not connected to daemon")
	}
	cleanPath := filepath.Clean(path)
	findExisting := func() (desktop.WorkspaceContextItemView, bool) {
		v.mu.RLock()
		defer v.mu.RUnlock()
		for _, it := range v.workspaceContext {
			if it.Kind == ctxKindFolder && filepath.Clean(it.Path) == cleanPath {
				return it, true
			}
		}
		return desktop.WorkspaceContextItemView{}, false
	}
	handleExisting := func(existing desktop.WorkspaceContextItemView) (desktop.WorkspaceContextItemView, error) {
		if approveWrite && !existing.WriteApproved {
			updated, err := v.bridge.WorkspaceContextSetWriteApproved(wsID, existing.ID, true)
			if err != nil {
				if v.status != nil {
					v.status.ShowError(err)
				}
				return existing, err
			}
			existing = updated
			_ = v.refreshWorkspaceContext(wsID)
		}
		if v.status != nil {
			badge := "[RO]"
			if existing.WriteApproved {
				badge = "[RW]"
			}
			label := SanitizeLine(existing.Label, 40)
			if label == "" {
				label = SanitizeLine(filepath.Base(existing.Path), 40)
			}
			v.status.SetStatus(fmt.Sprintf("Folder already attached: %s %s", label, badge))
		}
		return existing, nil
	}
	if existing, ok := findExisting(); ok {
		return handleExisting(existing)
	}
	// Always attach read-only first; write permission is granted explicitly 1-by-1.
	item, err := v.bridge.WorkspaceContextAdd(wsID, ctxKindFolder, path, filepath.Base(path), false)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			_ = v.refreshWorkspaceContext(wsID)
			if existing, ok := findExisting(); ok {
				return handleExisting(existing)
			}
		}
		if v.status != nil {
			v.status.ShowError(err)
		}
		return desktop.WorkspaceContextItemView{}, err
	}
	if approveWrite {
		updated, err := v.bridge.WorkspaceContextSetWriteApproved(wsID, item.ID, true)
		if err != nil {
			if v.status != nil {
				v.status.ShowError(err)
			}
			_ = v.refreshWorkspaceContext(wsID)
			return item, err
		}
		item = updated
	}
	if v.status != nil {
		v.status.ClearError()
	}
	_ = v.refreshWorkspaceContext(wsID)
	return item, nil
}

// ToggleFolderWriteApproved flips the 1-by-1 write_approved permission on an attached folder chip.
func (v *ThreadsView) ToggleFolderWriteApproved(id string) error {
	v.mu.RLock()
	wsID := v.workspaceID
	var found *desktop.WorkspaceContextItemView
	for i := range v.workspaceContext {
		if v.workspaceContext[i].ID == id {
			cp := v.workspaceContext[i]
			found = &cp
			break
		}
	}
	v.mu.RUnlock()
	if wsID == "" || v.bridge == nil || found == nil {
		return errors.New("workspace folder not found")
	}
	if found.Kind != ctxKindFolder {
		return errors.New("write approval only applies to folders")
	}
	if _, err := v.bridge.WorkspaceContextSetWriteApproved(wsID, id, !found.WriteApproved); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	return v.refreshWorkspaceContext(wsID)
}

// RemoveWorkspaceContext removes a persistent workspace folder, file, or image chip.
func (v *ThreadsView) RemoveWorkspaceContext(id string) error {
	v.mu.RLock()
	wsID := v.workspaceID
	v.mu.RUnlock()
	if wsID == "" || v.bridge == nil || id == "" {
		return nil
	}
	if _, err := v.bridge.WorkspaceContextRemove(wsID, id); err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	return v.refreshWorkspaceContext(wsID)
}

// AddPendingAttachment queues a per-message file, image, or dir attachment chip for the next send.
func (v *ThreadsView) AddPendingAttachment(kind, path string) error {
	kind = strings.TrimSpace(kind)
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("attachment path cannot be empty")
	}
	switch kind {
	case ctxKindFile, ctxKindImage, ctxKindAudio, ctxKindVideo, ctxKindDir:
	default:
		return fmt.Errorf("unsupported attachment kind %q", kind)
	}
	v.mu.Lock()
	for _, existing := range v.pendingAttachments {
		if existing.Kind == kind && existing.Ref == path {
			v.mu.Unlock()
			return nil
		}
	}
	v.pendingAttachments = append(v.pendingAttachments, PendingAttachment{
		Kind:  kind,
		Ref:   path,
		Label: SanitizeLine(filepath.Base(path), 40),
	})
	v.mu.Unlock()
	v.renderContextChips()
	return nil
}

// RemovePendingAttachment removes one queued per-message attachment chip by index.
func (v *ThreadsView) RemovePendingAttachment(index int) {
	v.mu.Lock()
	if index >= 0 && index < len(v.pendingAttachments) {
		v.pendingAttachments = append(v.pendingAttachments[:index], v.pendingAttachments[index+1:]...)
	}
	v.mu.Unlock()
	v.renderContextChips()
}

// ClearPendingAttachments removes all queued per-message attachments.
func (v *ThreadsView) ClearPendingAttachments() {
	v.mu.Lock()
	v.pendingAttachments = nil
	v.mu.Unlock()
	v.renderContextChips()
}

func (v *ThreadsView) showAddContextMenu() {
	v.mu.RLock()
	win := v.win
	btn := v.addContextBtn
	v.mu.RUnlock()
	if win == nil {
		return
	}
	labels := v.AddContextMenuLabels()
	menu := fyne.NewMenu(v.tr("context.menu_title", "Add Context"),
		fyne.NewMenuItem(labels[0], func() { v.openFilePicker(ctxKindFile) }),
		fyne.NewMenuItem(labels[1], func() { v.openFolderPicker() }),
		fyne.NewMenuItem(labels[2], func() { v.openFilePicker(ctxKindImage) }),
		fyne.NewMenuItem(labels[3], func() { v.openFilePicker(ctxKindAudio) }),
		fyne.NewMenuItem(labels[4], func() { v.openFilePicker(ctxKindVideo) }),
		fyne.NewMenuItem(labels[5], func() { v.showMentionsPicker() }),
		fyne.NewMenuItem(labels[6], func() { v.showActionsMenu() }),
	)
	pos := fyne.NewPos(16, 16)
	if btn != nil {
		pos = fyne.CurrentApp().Driver().AbsolutePositionForObject(btn)
	}
	widget.ShowPopUpMenuAtPosition(menu, win.Canvas(), pos)
}

func (v *ThreadsView) openFolderPicker() {
	v.mu.RLock()
	win := v.win
	wsID := v.workspaceID
	v.mu.RUnlock()
	if win == nil || wsID == "" || v.bridge == nil {
		return
	}
	d := dialog.NewFolderOpen(func(uri fyne.ListableURI, err error) {
		if err != nil || uri == nil {
			return
		}
		folderPath := uri.Path()
		// Attach as read-only first, then prompt 1-by-1 for explicit write approval.
		item, addErr := v.AttachWorkspaceFolder(folderPath, false)
		if addErr != nil || item.WriteApproved {
			return
		}
		body := fmt.Sprintf(
			v.tr("context.approve_body", "Allow the agent to edit files and run write commands inside this folder?\n\n%s\n\nDeclining attaches it read-only (you can toggle [RO]/[RW] on its chip at any time)."),
			SanitizeLine(item.Path, 160),
		)
		confirm := dialog.NewConfirm(
			v.tr("context.approve_title", "Folder Write Permission"),
			body,
			func(approved bool) {
				if approved {
					_ = v.ToggleFolderWriteApproved(item.ID)
				}
			},
			win,
		)
		confirm.SetConfirmText(v.tr("context.allow_write", "Approve Write (RW)"))
		confirm.SetDismissText(v.tr("context.keep_readonly", "Keep Read-Only (RO)"))
		confirm.Show()
	}, win)
	d.Show()
}

func (v *ThreadsView) openFilePicker(kind string) {
	v.mu.RLock()
	win := v.win
	v.mu.RUnlock()
	if win == nil {
		return
	}
	d := dialog.NewFileOpen(func(rc fyne.URIReadCloser, err error) {
		if err != nil || rc == nil {
			return
		}
		filePath := rc.URI().Path()
		_ = rc.Close()
		_ = v.AddPendingAttachment(kind, filePath)
	}, win)
	switch kind {
	case ctxKindImage:
		d.SetFilter(storage.NewExtensionFileFilter([]string{extPNG, extJPG, ".jpeg", extWebP, extGIF}))
	case ctxKindAudio:
		d.SetFilter(storage.NewExtensionFileFilter([]string{extWAV, ".mp3", ".ogg", ".flac", ".m4a", extWebM}))
	case ctxKindVideo:
		d.SetFilter(storage.NewExtensionFileFilter([]string{".mp4", extWebM, ".mov"}))
	}
	d.Show()
}

func (v *ThreadsView) showMentionsPicker() {
	v.mu.RLock()
	win := v.win
	btn := v.addContextBtn
	items := make([]desktop.WorkspaceContextItemView, len(v.workspaceContext))
	copy(items, v.workspaceContext)
	v.mu.RUnlock()
	if win == nil {
		return
	}
	if len(items) == 0 {
		fyne.Do(func() {
			v.promptEntry.SetText(v.promptEntry.Text + "@")
		})
		return
	}
	menuItems := make([]*fyne.MenuItem, 0, len(items))
	for _, it := range items {
		path := it.Path
		label := fmt.Sprintf("@%s (%s)", SanitizeLine(it.Label, 32), it.Kind)
		menuItems = append(menuItems, fyne.NewMenuItem(label, func() {
			fyne.Do(func() {
				cur := v.promptEntry.Text
				if cur != "" && !strings.HasSuffix(cur, " ") {
					cur += " "
				}
				v.promptEntry.SetText(cur + "@" + path + " ")
			})
		}))
	}
	pos := fyne.NewPos(16, 16)
	if btn != nil {
		pos = fyne.CurrentApp().Driver().AbsolutePositionForObject(btn)
	}
	widget.ShowPopUpMenuAtPosition(fyne.NewMenu("@ Mentions", menuItems...), win.Canvas(), pos)
}

func (v *ThreadsView) showActionsMenu() {
	v.mu.RLock()
	win := v.win
	btn := v.addContextBtn
	v.mu.RUnlock()
	if win == nil {
		return
	}
	setPrompt := func(prefix string) {
		fyne.Do(func() {
			v.promptEntry.SetText(prefix)
		})
	}
	items := []*fyne.MenuItem{
		fyne.NewMenuItem("/context — Inspect context window usage breakdown", func() {
			_, _ = v.InspectActiveThreadContext(true)
		}),
		fyne.NewMenuItem("/compact — Compact session context into a checkpoint", func() {
			setPrompt("/compact ")
		}),
		fyne.NewMenuItem("/update-deps — Update dependencies across attached repos", func() {
			setPrompt("Update dependencies across all attached workspace repositories, adapt any breaking API changes, and verify all tests pass.")
		}),
		fyne.NewMenuItem("/test-all — Run tests across all attached repos", func() {
			setPrompt("Run the test suite in every attached workspace repository and report any failures.")
		}),
		fyne.NewMenuItem("/review — Review changes across attached repos", func() {
			setPrompt("Review git status and recent changes across all attached workspace repositories.")
		}),
		fyne.NewMenuItem("/clear-context — Clear queued message attachments", func() {
			v.ClearPendingAttachments()
		}),
	}
	if v.bridge != nil {
		if skills, err := v.bridge.Skills(); err == nil {
			var skillItems []*fyne.MenuItem
			for _, sk := range skills {
				if !sk.Enabled {
					continue
				}
				skName := sk.Name
				skillItems = append(skillItems, fyne.NewMenuItem("/skill "+SanitizeLine(skName, 40), func() {
					setPrompt("Load the skill `" + skName + "` using `skill_load` and apply its guidance to this request: ")
				}))
			}
			if len(skillItems) > 0 {
				items = append(items, fyne.NewMenuItemSeparator())
				items = append(items, skillItems...)
			}
		}
	}
	menu := fyne.NewMenu("/ Actions", items...)
	pos := fyne.NewPos(16, 16)
	if btn != nil {
		pos = fyne.CurrentApp().Driver().AbsolutePositionForObject(btn)
	}
	widget.ShowPopUpMenuAtPosition(menu, win.Canvas(), pos)
}

func (v *ThreadsView) renderContextChips() {
	if v.chipsBox == nil {
		return
	}
	v.mu.RLock()
	wsItems := make([]desktop.WorkspaceContextItemView, len(v.workspaceContext))
	copy(wsItems, v.workspaceContext)
	pending := make([]PendingAttachment, len(v.pendingAttachments))
	copy(pending, v.pendingAttachments)
	v.mu.RUnlock()

	fyne.Do(func() {
		chips := make([]fyne.CanvasObject, 0, len(wsItems)+len(pending))
		for _, it := range wsItems {
			id := it.ID
			label := SanitizeLine(it.Label, 22)
			if label == "" {
				label = SanitizeLine(filepath.Base(it.Path), 22)
			}
			switch it.Kind {
			case ctxKindFolder:
				badge := "[RO]"
				if it.WriteApproved {
					badge = "[RW]"
				}
				toggleBtn := widget.NewButton("📁 "+label+" "+badge, func() {
					_ = v.ToggleFolderWriteApproved(id)
				})
				toggleBtn.Importance = widget.LowImportance
				rmBtn := widget.NewButton("×", func() {
					_ = v.RemoveWorkspaceContext(id)
				})
				rmBtn.Importance = widget.LowImportance
				chips = append(chips, container.NewHBox(toggleBtn, rmBtn))
			case ctxKindImage:
				imgPath := it.Path
				chips = append(chips, newImageChipThumbnail(imgPath, label, func() {
					_ = v.RemoveWorkspaceContext(id)
				}))
			default:
				rmBtn := widget.NewButton("📄 "+label+" ×", func() {
					_ = v.RemoveWorkspaceContext(id)
				})
				rmBtn.Importance = widget.LowImportance
				chips = append(chips, rmBtn)
			}
		}
		for idx, att := range pending {
			i := idx
			switch att.Kind {
			case ctxKindImage:
				chips = append(chips, newImageChipThumbnail(att.Ref, SanitizeLine(att.Label, 22), func() {
					v.RemovePendingAttachment(i)
				}))
				continue
			case ctxKindAudio:
				audioPath := att.Ref
				durStr := ""
				if d := ProbeMediaDuration(audioPath); d > 0 {
					durStr = " (" + FormatMediaDuration(d) + ")"
				}
				baseLbl := SanitizeLine(att.Label, 18) + durStr
				playBtn := widget.NewButtonWithIcon(baseLbl, theme.MediaPlayIcon(), nil)
				playBtn.Importance = widget.MediumImportance
				playBtn.OnTapped = func() {
					v.toggleInlineAudioPreview(audioPath, playBtn, baseLbl)
				}
				rmBtn := widget.NewButtonWithIcon("", theme.CancelIcon(), func() {
					v.RemovePendingAttachment(i)
				})
				rmBtn.Importance = widget.LowImportance
				chips = append(chips, container.NewHBox(playBtn, rmBtn))
				continue
			case ctxKindVideo:
				rmBtn := widget.NewButton("🎬 "+SanitizeLine(att.Label, 22)+" ×", func() {
					v.RemovePendingAttachment(i)
				})
				rmBtn.Importance = widget.LowImportance
				chips = append(chips, rmBtn)
				continue
			}
			icon := "📎 "
			if att.Kind == ctxKindDir {
				icon = "📁 "
			}
			rmBtn := widget.NewButton(icon+SanitizeLine(att.Label, 22)+" ×", func() {
				v.RemovePendingAttachment(i)
			})
			rmBtn.Importance = widget.LowImportance
			chips = append(chips, rmBtn)
		}
		v.chipsBox.Objects = chips
		if len(chips) > 0 {
			v.chipsBox.Show()
		} else {
			v.chipsBox.Hide()
		}
		v.chipsBox.Refresh()
		if v.detailBottom != nil {
			v.detailBottom.Refresh()
		}
		if v.detailView != nil {
			v.detailView.Refresh()
		}
	})
}

func newImageChipThumbnail(path, fallbackLabel string, onRemove func()) fyne.CanvasObject {
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		img := canvas.NewImageFromFile(path)
		img.FillMode = canvas.ImageFillContain
		img.ScaleMode = canvas.ImageScaleSmooth
		img.SetMinSize(fyne.NewSize(56, 40))

		rmBtn := widget.NewButton("×", onRemove)
		rmBtn.Importance = widget.LowImportance
		return container.NewHBox(img, rmBtn)
	}
	rmBtn := widget.NewButton("🖼 "+fallbackLabel+" ×", onRemove)
	rmBtn.Importance = widget.LowImportance
	return rmBtn
}
