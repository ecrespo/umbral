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
