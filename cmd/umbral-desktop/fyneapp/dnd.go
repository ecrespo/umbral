package fyneapp

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const (
	dropTargetComposer = "composer"
	dropTargetTerminal = "terminal"
)

// DropTargetContext describes the live window geometry and focus state when an OS drag-and-drop
// event arrives. Fyne's GLFW DropCallback reports the last cached pointer position rather than
// live compositor drop coordinates on Wayland, so ResolveDropTarget combines actual panel bounds,
// focus state, and dropped media kinds (REQ-DSK-016, REQ-DSK-023).
type DropTargetContext struct {
	DropX            float32
	WindowWidth      float32
	SidePanelX       float32
	ThreadsTabActive bool
	ComposerFocused  bool
	TerminalFocused  bool
	StaleCoordsOS    bool
	Paths            []string
}

// ResolveDropTarget decides whether dropped paths belong to the chat composer or the focused
// local terminal pane.
func ResolveDropTarget(ctx DropTargetContext) string {
	boundaryX := ctx.SidePanelX
	if boundaryX <= 0 && ctx.WindowWidth > 0 {
		boundaryX = ctx.WindowWidth * 0.65
	}
	if boundaryX > 0 && ctx.DropX >= boundaryX {
		return dropTargetComposer
	}
	if ctx.ThreadsTabActive && ctx.ComposerFocused {
		return dropTargetComposer
	}
	if ctx.StaleCoordsOS && ctx.ThreadsTabActive {
		if !ctx.TerminalFocused {
			return dropTargetComposer
		}
		if len(ctx.Paths) > 0 && allMediaDroppedPaths(ctx.Paths) {
			return dropTargetComposer
		}
	}
	return dropTargetTerminal
}

func allMediaDroppedPaths(paths []string) bool {
	for _, p := range paths {
		switch ClassifyDroppedPath(p) {
		case ctxKindImage, ctxKindAudio, ctxKindVideo:
		default:
			return false
		}
	}
	return len(paths) > 0
}

func isWaylandSession() bool {
	return os.Getenv("WAYLAND_DISPLAY") != ""
}

// ShellEscapePath wraps a local path in POSIX single quotes so dropping files onto a local
// terminal pane never triggers shell expansion or control-character injection (REQ-DSK-016).
func ShellEscapePath(raw string) string {
	clean := SanitizeLine(raw, 1024)
	if clean == "" {
		return ""
	}
	return "'" + strings.ReplaceAll(clean, "'", `'\''`) + "'"
}

// ClassifyDroppedPath determines whether localPath is a folder, image, audio, video, or
// regular file (REQ-DSK-016, REQ-DSK-023).
func ClassifyDroppedPath(localPath string) string {
	if info, err := os.Stat(localPath); err == nil && info.IsDir() {
		return ctxKindFolder
	}
	switch strings.ToLower(filepath.Ext(localPath)) {
	case extPNG, extJPG, ".jpeg", extGIF, extWebP, ".bmp", ".svg":
		return ctxKindImage
	case extWAV, ".mp3", ".ogg", ".flac", ".m4a", ".aac", ".opus":
		return ctxKindAudio
	case ".mp4", extWebM, ".mov", ".mkv":
		return ctxKindVideo
	default:
		return ctxKindFile
	}
}

// HandleDroppedPaths routes dragged local file/folder/image paths either to the chat
// composer (attaching context chips, with 1-by-1 folder write confirmation) or to the
// focused local terminal pane as shell-escaped text (REQ-DSK-016, DD-036).
func HandleDroppedPaths(
	paths []string,
	target string,
	ws *WorkspaceView,
	tv *ThreadsView,
	sshHost string,
	onConfirmFolderWrite func(path string, decide func(approveWrite bool)),
) (attached int, inserted string, err error) {
	cleaned := make([]string, 0, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p != "" {
			cleaned = append(cleaned, p)
		}
	}
	if len(cleaned) == 0 {
		return 0, "", nil
	}

	if target == dropTargetTerminal {
		if strings.TrimSpace(sshHost) != "" {
			return 0, "", errors.New("cannot drop local paths directly into a remote SSH terminal")
		}
		if ws == nil || ws.bridge == nil {
			return 0, "", errors.New("no focused local terminal")
		}
		sid := ws.FocusedSessionID()
		if sid == "" {
			return 0, "", errors.New("no active terminal session")
		}
		escaped := make([]string, 0, len(cleaned))
		for _, p := range cleaned {
			if q := ShellEscapePath(p); q != "" {
				escaped = append(escaped, q)
			}
		}
		payload := strings.Join(escaped, " ")
		if err := ws.bridge.Input(sid, payload); err != nil {
			return 0, "", err
		}
		return len(escaped), payload, nil
	}

	if tv == nil {
		return 0, "", errors.New("threads view unavailable")
	}
	for _, p := range cleaned {
		kind := ClassifyDroppedPath(p)
		if kind == ctxKindFolder {
			folderPath := p
			if onConfirmFolderWrite != nil {
				onConfirmFolderWrite(folderPath, func(approveWrite bool) {
					_, _ = tv.AttachWorkspaceFolder(folderPath, approveWrite)
				})
				attached++
				continue
			}
			if _, attachErr := tv.AttachWorkspaceFolder(folderPath, false); attachErr != nil {
				return attached, "", attachErr
			}
			attached++
			continue
		}
		if attachErr := tv.AddPendingAttachment(kind, p); attachErr != nil {
			return attached, "", attachErr
		}
		attached++
	}
	return attached, "", nil
}
