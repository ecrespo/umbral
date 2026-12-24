package fyneapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

type threadArtifactCreatedEvent struct {
	ThreadID string                     `json:"thread_id"`
	Artifact desktop.ThreadArtifactView `json:"artifact"`
}

// ArtifactKindBadge returns a human-readable icon + label badge for an artifact kind (REQ-DSK-024).
func ArtifactKindBadge(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "presentation":
		return "📊 Presentation"
	case "document":
		return "📄 Document"
	case "diagram":
		return "📐 Diagram"
	case "spreadsheet":
		return "📈 Spreadsheet"
	case ctxKindImage:
		return "🖼 Image"
	case ctxKindAudio:
		return "🎵 Audio"
	case ctxKindVideo:
		return "🎬 Video"
	default:
		return "📦 File"
	}
}

func defaultArtifactsRootDir() string {
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "umbral", "artifacts")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".local", "share", "umbral", "artifacts")
	}
	return filepath.Join(os.TempDir(), "umbral-artifacts")
}

// ValidateArtifactOpenPath verifies that storagePath resolves via symlinks strictly inside
// artifactsRoot and names a regular file before Desktop launches the host OS handler
// (Constitution Art. 5, DD-043, REQ-DSK-024).
func ValidateArtifactOpenPath(storagePath, artifactsRoot string) error {
	storagePath = strings.TrimSpace(storagePath)
	if storagePath == "" {
		return errors.New("artifact has no storage path")
	}
	if strings.TrimSpace(artifactsRoot) == "" {
		artifactsRoot = defaultArtifactsRootDir()
	}
	realRoot, err := filepath.EvalSymlinks(artifactsRoot)
	if err != nil {
		realRoot = filepath.Clean(artifactsRoot)
	}
	realPath, err := filepath.EvalSymlinks(storagePath)
	if err != nil {
		return fmt.Errorf("artifact file is unavailable: %w", err)
	}
	rel, err := filepath.Rel(realRoot, realPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("refusing to open artifact outside %s", realRoot)
	}
	info, err := os.Stat(realPath)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("artifact path is not a regular file")
	}
	return nil
}

// BuildArtifactCard renders an interactive card for one published deliverable with kind badge,
// title, filename, MIME/size metadata, inline media preview when applicable, and Open /
// Download (Save as…) actions (DD-043, REQ-DSK-024).
func BuildArtifactCard(art desktop.ThreadArtifactView, win fyne.Window, player *AudioPlayer, status *StatusBar, artifactsRoot string) fyne.CanvasObject {
	title := SanitizeLine(art.Title, 80)
	if title == "" {
		title = SanitizeLine(art.Filename, 80)
	}
	badge := ArtifactKindBadge(art.Kind)
	hdr := widget.NewLabelWithStyle(fmt.Sprintf("%s · %s", badge, title), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	hdr.Wrapping = fyne.TextWrapWord

	meta := fmt.Sprintf("%s · %s · %s",
		SanitizeLine(art.Filename, 64),
		SanitizeLine(art.MimeType, 48),
		formatHumanBytes(art.Bytes),
	)
	metaLbl := widget.NewLabel(meta)
	metaLbl.Wrapping = fyne.TextWrapWord

	storagePath := art.StoragePath
	suggestedName := art.Filename
	if suggestedName == "" {
		suggestedName = filepath.Base(storagePath)
	}

	openBtn := widget.NewButton("Open", func() {
		if err := ValidateArtifactOpenPath(storagePath, artifactsRoot); err != nil {
			if status != nil {
				status.ShowError(err)
			}
			return
		}
		if err := OpenLocalPathWithOS(storagePath); err != nil && status != nil {
			status.ShowError(err)
		}
	})
	downloadBtn := widget.NewButton("Download / Save as…", func() {
		ShowSaveFileDialog(win, storagePath, suggestedName, status)
	})
	downloadBtn.Importance = widget.HighImportance

	items := []fyne.CanvasObject{hdr, metaLbl}
	switch strings.ToLower(strings.TrimSpace(art.Kind)) {
	case ctxKindImage:
		items = append(items, BuildChatImageThumbnail(storagePath, title, func() {
			ShowImageLightbox(win, storagePath, title, status)
		}))
	case ctxKindAudio:
		items = append(items, BuildChatAudioCard(storagePath, title, player, win, status))
	case ctxKindVideo:
		items = append(items, BuildChatVideoCard(storagePath, title, win, status))
	}
	items = append(items, container.NewHBox(openBtn, downloadBtn))
	return container.NewVBox(items...)
}

// ActiveArtifacts returns a copy of the deliverables published on the currently open thread.
func (v *ThreadsView) ActiveArtifacts() []desktop.ThreadArtifactView {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]desktop.ThreadArtifactView, len(v.activeArtifacts))
	copy(out, v.activeArtifacts)
	return out
}

// SetArtifactsRoot overrides the trusted artifacts root directory for unit testing.
func (v *ThreadsView) SetArtifactsRoot(dir string) {
	v.mu.Lock()
	v.artifactsRoot = dir
	v.mu.Unlock()
}

// ToggleArtifactsExpanded toggles the collapsible Artifacts (N) tray in the thread header.
func (v *ThreadsView) ToggleArtifactsExpanded() {
	v.mu.Lock()
	v.artifactsExpanded = !v.artifactsExpanded
	v.mu.Unlock()
	v.renderDetail()
}

// HandleArtifactCreated updates the active thread's deliverable list and chat cards live when
// `thread.artifact_created` arrives from the daemon (DD-043, REQ-DSK-024).
func (v *ThreadsView) HandleArtifactCreated(raw json.RawMessage) {
	var ev threadArtifactCreatedEvent
	if err := json.Unmarshal(raw, &ev); err != nil || ev.ThreadID == "" || ev.Artifact.ID == "" {
		return
	}
	v.mu.Lock()
	if v.activeThreadID != ev.ThreadID {
		v.mu.Unlock()
		return
	}
	replaced := false
	for i := range v.activeArtifacts {
		if v.activeArtifacts[i].ID == ev.Artifact.ID {
			v.activeArtifacts[i] = ev.Artifact
			replaced = true
			break
		}
	}
	if !replaced {
		v.activeArtifacts = append(v.activeArtifacts, ev.Artifact)
	}
	v.mu.Unlock()

	if v.status != nil {
		v.status.SetStatus("Artifact ready: " + SanitizeLine(ev.Artifact.Title, 64))
	}
	runOnUI(v.renderDetail)
}
