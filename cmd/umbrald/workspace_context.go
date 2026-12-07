package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/ecrespo/umbral/internal/api"
	"github.com/ecrespo/umbral/internal/store"
)

const (
	maxWorkspaceImageBytes = 10 << 20 // 10 MiB per image (REQ-CTX-007)
	maxWorkspaceFileBytes  = 16 << 20 // 16 MiB metadata cap for persisted file pointers
	wctxFieldPath          = "path"
	wctxFieldKind          = "kind"
)

type workspaceContextAPI struct {
	db            *store.Store
	protectedDirs []string
}

func newWorkspaceContextAPI(db *store.Store, settingsPath, dbPath, socketPath string) *workspaceContextAPI {
	homeDir, _ := os.UserHomeDir()
	return &workspaceContextAPI{
		db:            db,
		protectedDirs: protectedWriteDirs(settingsPath, dbPath, socketPath, homeDir),
	}
}

func toAPIWorkspaceContextItem(it store.WorkspaceContextItem) api.WorkspaceContextItem {
	return api.WorkspaceContextItem{
		ID:            it.ID,
		WorkspaceID:   it.WorkspaceID,
		Kind:          it.Kind,
		Path:          it.Path,
		Label:         it.Label,
		MimeType:      it.MimeType,
		SizeBytes:     it.Bytes,
		WriteApproved: it.WriteApproved,
		CreatedAt:     it.CreatedAt,
	}
}

func (w *workspaceContextAPI) List(ctx context.Context, workspaceID string) ([]api.WorkspaceContextItem, error) {
	items, err := w.db.ListWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]api.WorkspaceContextItem, len(items))
	for i, it := range items {
		out[i] = toAPIWorkspaceContextItem(it)
	}
	return out, nil
}

func (w *workspaceContextAPI) Add(ctx context.Context, req api.WorkspaceContextAddParams) (api.WorkspaceContextItem, error) {
	rawPath := strings.TrimSpace(req.Path)
	if rawPath == "" {
		return api.WorkspaceContextItem{}, api.ValidationError("path is required", api.ErrorField{Field: wctxFieldPath, Issue: "required"})
	}
	absPath, err := filepath.Abs(rawPath)
	if err != nil {
		return api.WorkspaceContextItem{}, api.ValidationError("invalid path", api.ErrorField{Field: wctxFieldPath, Issue: err.Error()})
	}
	resolved, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return api.WorkspaceContextItem{}, api.ValidationError("path does not exist", api.ErrorField{Field: wctxFieldPath, Issue: "does not exist"})
	}
	resolved = filepath.Clean(resolved)

	if isFilesystemRoot(resolved) {
		return api.WorkspaceContextItem{}, api.ValidationError("filesystem root cannot be attached as workspace context", api.ErrorField{Field: wctxFieldPath, Issue: "filesystem root is forbidden"})
	}
	for _, prot := range w.protectedDirs {
		if pathWithinDir(resolved, prot) {
			return api.WorkspaceContextItem{}, api.ValidationError("protected path cannot be attached as workspace context", api.ErrorField{Field: wctxFieldPath, Issue: "protected directory"})
		}
	}

	info, err := os.Stat(resolved)
	if err != nil {
		return api.WorkspaceContextItem{}, api.ValidationError("cannot inspect path", api.ErrorField{Field: wctxFieldPath, Issue: err.Error()})
	}

	var (
		mimeType  string
		sizeBytes int64
	)
	switch req.Kind {
	case store.WorkspaceContextKindFolder:
		if !info.IsDir() {
			return api.WorkspaceContextItem{}, api.ValidationError("folder path must be a directory", api.ErrorField{Field: wctxFieldPath, Issue: "not a directory"})
		}
	case store.WorkspaceContextKindFile:
		if !info.Mode().IsRegular() {
			return api.WorkspaceContextItem{}, api.ValidationError("file path must be a regular file", api.ErrorField{Field: wctxFieldPath, Issue: "not a regular file"})
		}
		if info.Size() > maxWorkspaceFileBytes {
			return api.WorkspaceContextItem{}, api.ValidationError("file exceeds maximum attachable size", api.ErrorField{Field: wctxFieldPath, Issue: "too large"})
		}
		sizeBytes = info.Size()
	case store.WorkspaceContextKindImage:
		if !info.Mode().IsRegular() {
			return api.WorkspaceContextItem{}, api.ValidationError("image path must be a regular file", api.ErrorField{Field: wctxFieldPath, Issue: "not a regular file"})
		}
		if info.Size() <= 0 || info.Size() > maxWorkspaceImageBytes {
			return api.WorkspaceContextItem{}, api.ValidationError("image size must be between 1 byte and 10 MiB", api.ErrorField{Field: wctxFieldPath, Issue: "invalid image size"})
		}
		sniffed, err := sniffAllowedImageMIME(resolved)
		if err != nil {
			return api.WorkspaceContextItem{}, api.ValidationError(err.Error(), api.ErrorField{Field: wctxFieldPath, Issue: "unsupported image type"})
		}
		mimeType = sniffed
		sizeBytes = info.Size()
	default:
		return api.WorkspaceContextItem{}, api.ValidationError("kind must be folder, file, or image", api.ErrorField{Field: wctxFieldKind, Issue: "invalid kind"})
	}

	label := strings.TrimSpace(req.Label)
	if label == "" {
		label = filepath.Base(resolved)
	}

	stored, err := w.db.AddWorkspaceContext(ctx, store.WorkspaceContextItem{
		WorkspaceID:   req.WorkspaceID,
		Kind:          req.Kind,
		Path:          resolved,
		Label:         label,
		MimeType:      mimeType,
		Bytes:         sizeBytes,
		WriteApproved: req.Kind == store.WorkspaceContextKindFolder && req.WriteApproved,
	})
	if err != nil {
		if errors.Is(err, store.ErrWorkspaceContextDuplicate) {
			return api.WorkspaceContextItem{}, api.ValidationError("item is already attached to this workspace", api.ErrorField{Field: wctxFieldPath, Issue: "duplicate"})
		}
		if strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
			return api.WorkspaceContextItem{}, fmt.Errorf("%w: workspace %s", api.ErrNotFound, req.WorkspaceID)
		}
		return api.WorkspaceContextItem{}, err
	}
	return toAPIWorkspaceContextItem(stored), nil
}

func (w *workspaceContextAPI) Remove(ctx context.Context, workspaceID, id string) (bool, error) {
	return w.db.RemoveWorkspaceContext(ctx, workspaceID, id)
}

func (w *workspaceContextAPI) Clear(ctx context.Context, workspaceID, kind string) (int, error) {
	n, err := w.db.ClearWorkspaceContext(ctx, workspaceID, kind)
	if errors.Is(err, store.ErrWorkspaceContextInvalidKind) {
		return 0, api.ValidationError(err.Error(), api.ErrorField{Field: wctxFieldKind, Issue: "invalid kind"})
	}
	return n, err
}

func (w *workspaceContextAPI) SetWriteApproved(ctx context.Context, workspaceID, id string, approved bool) (api.WorkspaceContextItem, error) {
	stored, err := w.db.SetWorkspaceContextWriteApproved(ctx, workspaceID, id, approved)
	if err != nil {
		if errors.Is(err, store.ErrWorkspaceContextNotFound) {
			return api.WorkspaceContextItem{}, fmt.Errorf("%w: %s", api.ErrNotFound, id)
		}
		if errors.Is(err, store.ErrWorkspaceContextNotFolder) {
			return api.WorkspaceContextItem{}, api.ValidationError(err.Error(), api.ErrorField{Field: "id", Issue: "not a folder"})
		}
		return api.WorkspaceContextItem{}, err
	}
	return toAPIWorkspaceContextItem(stored), nil
}

func isFilesystemRoot(p string) bool {
	cleaned := filepath.Clean(p)
	return filepath.Dir(cleaned) == cleaned
}

func pathWithinDir(target, dir string) bool {
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func sniffAllowedImageMIME(path string) (string, error) {
	f, err := os.Open(path) // #nosec G304 -- user-selected path already canonicalized & checked against protectedWriteDirs
	if err != nil {
		return "", fmt.Errorf("cannot read image file: %w", err)
	}
	defer func() { _ = f.Close() }()

	var hdr [512]byte
	n, err := io.ReadFull(f, hdr[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", fmt.Errorf("cannot sniff image header: %w", err)
	}
	sample := hdr[:n]
	if bytes.Contains(bytes.ToLower(sample), []byte("<svg")) {
		return "", errors.New("SVG images are not allowed")
	}
	mime := http.DetectContentType(sample)
	switch mime {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return mime, nil
	default:
		return "", fmt.Errorf("unsupported image MIME type %q (allowed: png, jpeg, webp, gif)", mime)
	}
}
