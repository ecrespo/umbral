package agents

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
)

const prefixArtifact = "art_"

func (r *Runtime) artifactStore() (ports.ArtifactStore, error) {
	as, ok := r.cfg.Store.(ports.ArtifactStore)
	if !ok {
		return nil, fmt.Errorf("%w: artifact storage is not available", domain.ErrValidation)
	}
	return as, nil
}

func (r *Runtime) artifactsBaseDir() string {
	if strings.TrimSpace(r.cfg.ArtifactsDir) != "" {
		return r.cfg.ArtifactsDir
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "umbral", "artifacts")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".local", "share", "umbral", "artifacts")
	}
	return filepath.Join(os.TempDir(), "umbral-artifacts")
}

// ListArtifacts returns all downloadable deliverables persisted on threadID (DD-043, REQ-AGT-020).
func (r *Runtime) ListArtifacts(ctx context.Context, threadID string) ([]domain.Artifact, error) {
	if _, err := r.cfg.Store.Thread(ctx, threadID); err != nil {
		return nil, err
	}
	as, err := r.artifactStore()
	if err != nil {
		return nil, err
	}
	return as.ListArtifacts(ctx, threadID)
}

// PublishArtifact validates path confinement (CWD, active worktree, or attached workspace
// folders; rejecting escapes, out-of-root symlinks, and protected directories), copies the
// regular file into `$XDG_DATA_HOME/umbral/artifacts/<thread_id>/` (mode 0600) with SHA-256
// verification, persists the row in `thread_artifacts`, and emits `thread.artifact_created`
// (DD-043, REQ-AGT-020).
func (r *Runtime) PublishArtifact(ctx context.Context, p ports.PublishArtifactParams) (domain.Artifact, error) {
	as, err := r.artifactStore()
	if err != nil {
		return domain.Artifact{}, err
	}
	th, err := r.cfg.Store.Thread(ctx, p.ThreadID)
	if err != nil {
		return domain.Artifact{}, err
	}
	existing, err := as.ListArtifacts(ctx, th.ID)
	if err != nil {
		return domain.Artifact{}, err
	}
	if len(existing) >= domain.MaxThreadArtifacts {
		return domain.Artifact{}, fmt.Errorf("%w: thread %s reached maximum %d published artifacts", domain.ErrValidation, th.ID, domain.MaxThreadArtifacts)
	}

	rawPath := strings.TrimSpace(p.Path)
	if rawPath == "" || strings.ContainsRune(rawPath, '\x00') {
		return domain.Artifact{}, fmt.Errorf("%w: artifact path is required", domain.ErrValidation)
	}
	explicitKind, ok := domain.ParseArtifactKind(p.Kind)
	if !ok {
		return domain.Artifact{}, fmt.Errorf("%w: unsupported artifact kind %q", domain.ErrValidation, p.Kind)
	}

	place, err := r.place(ctx, th)
	if err != nil {
		return domain.Artifact{}, err
	}
	baseCWD := place.Cwd
	if baseCWD == "" {
		baseCWD = th.Cwd
	}
	candidate := rawPath
	if !filepath.IsAbs(candidate) {
		if baseCWD == "" {
			return domain.Artifact{}, fmt.Errorf("%w: thread has no working directory", domain.ErrValidation)
		}
		candidate = filepath.Join(baseCWD, candidate)
	}
	candidate = filepath.Clean(candidate)

	realSrc, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return domain.Artifact{}, fmt.Errorf("%w: artifact source %q: %w", domain.ErrValidation, rawPath, err)
	}
	realSrc = filepath.Clean(realSrc)

	allowedRoots := r.allowedArtifactRoots(ctx, th, baseCWD)
	if !pathInAnyRoot(realSrc, allowedRoots) {
		return domain.Artifact{}, fmt.Errorf("%w: artifact source %q escapes allowed workspace roots", domain.ErrPermissionDenied, rawPath)
	}
	for _, prot := range protectedArtifactDirs(r.artifactsBaseDir()) {
		if pathWithinRoot(realSrc, prot) {
			return domain.Artifact{}, fmt.Errorf("%w: artifact source %q targets a protected directory", domain.ErrPermissionDenied, rawPath)
		}
	}

	info, err := os.Stat(realSrc)
	if err != nil {
		return domain.Artifact{}, fmt.Errorf("%w: stat artifact source: %w", domain.ErrValidation, err)
	}
	if !info.Mode().IsRegular() {
		return domain.Artifact{}, fmt.Errorf("%w: artifact source %q must be a regular file", domain.ErrValidation, rawPath)
	}
	if info.Size() > domain.MaxArtifactBytes {
		return domain.Artifact{}, fmt.Errorf("%w: artifact exceeds %d MiB limit", domain.ErrValidation, domain.MaxArtifactBytes>>20)
	}

	artID := r.cfg.NewID(prefixArtifact)
	safeName := sanitizeArtifactFilename(filepath.Base(realSrc))
	title := sanitizeArtifactTitle(p.Title)
	if title == "" {
		title = safeName
	}

	destDir := filepath.Join(r.artifactsBaseDir(), th.ID)
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return domain.Artifact{}, fmt.Errorf("agents: create artifact directory: %w", err)
	}
	destPath := filepath.Join(destDir, artID+"-"+safeName)
	tmpPath := destPath + ".tmp"

	written, digest, head, err := copyArtifactFile(realSrc, tmpPath, domain.MaxArtifactBytes)
	if err != nil {
		_ = os.Remove(tmpPath)
		return domain.Artifact{}, err
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return domain.Artifact{}, fmt.Errorf("agents: finalize artifact file: %w", err)
	}

	mimeType := detectArtifactMIME(safeName, head)
	kind := explicitKind
	if kind == "" {
		kind = inferArtifactKind(safeName, mimeType)
	}

	art := domain.Artifact{
		ID:          artID,
		ThreadID:    th.ID,
		MessageID:   p.MessageID,
		Title:       title,
		Kind:        kind,
		MimeType:    mimeType,
		Filename:    safeName,
		StoragePath: destPath,
		SourcePath:  realSrc,
		Bytes:       written,
		SHA256:      digest,
		CreatedAt:   r.now(),
	}
	if err := as.InsertArtifact(ctx, art); err != nil {
		_ = os.Remove(destPath)
		return domain.Artifact{}, err
	}
	r.publish(ports.ThreadArtifactCreated{ThreadID: th.ID, Artifact: art})
	return art, nil
}

func (r *Runtime) cleanupThreadArtifactsDir(threadID string) {
	if threadID == "" || strings.ContainsAny(threadID, `/\`) {
		return
	}
	dir := filepath.Join(r.artifactsBaseDir(), threadID)
	_ = os.RemoveAll(dir)
}

func (r *Runtime) allowedArtifactRoots(ctx context.Context, th domain.Thread, activeCWD string) []string {
	var roots []string
	addRoot := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if realP, err := filepath.EvalSymlinks(p); err == nil {
			p = realP
		}
		p = filepath.Clean(p)
		for _, existing := range roots {
			if existing == p {
				return
			}
		}
		roots = append(roots, p)
	}
	addRoot(activeCWD)
	addRoot(th.Cwd)
	if r.cfg.WorkspaceContext != nil && th.WorkspaceID != "" {
		if items, err := r.cfg.WorkspaceContext.ListWorkspaceContext(ctx, th.WorkspaceID); err == nil {
			for _, it := range items {
				if it.Kind == "folder" && it.Path != "" {
					addRoot(it.Path)
				}
			}
		}
	}
	return roots
}

func protectedArtifactDirs(artifactsBase string) []string {
	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		if realP, err := filepath.EvalSymlinks(p); err == nil {
			p = realP
		}
		out = append(out, filepath.Clean(p))
	}
	add(artifactsBase)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add(filepath.Join(home, ".ssh"))
		add(filepath.Join(home, ".gnupg"))
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		add(filepath.Join(cfgDir, "umbral"))
	}
	if xdgCfg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdgCfg != "" {
		add(filepath.Join(xdgCfg, "umbral"))
	}
	if xdgData := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdgData != "" {
		add(filepath.Join(xdgData, "umbral"))
	}
	return out
}

func pathInAnyRoot(path string, roots []string) bool {
	for _, root := range roots {
		if pathWithinRoot(path, root) {
			return true
		}
	}
	return false
}

func copyArtifactFile(src, dst string, maxBytes int64) (int64, string, []byte, error) {
	in, err := os.Open(src) //nolint:gosec // src is validated and confined to allowed workspace roots
	if err != nil {
		return 0, "", nil, fmt.Errorf("%w: open artifact source: %w", domain.ErrValidation, err)
	}
	defer func() { _ = in.Close() }()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) //nolint:gosec // dst is daemon-owned path under artifacts dir
	if err != nil {
		return 0, "", nil, fmt.Errorf("agents: create artifact file: %w", err)
	}
	h := sha256.New()
	var head []byte
	buf := make([]byte, 32<<10)
	var total int64
	for {
		n, rerr := in.Read(buf)
		if n > 0 {
			total += int64(n)
			if total > maxBytes {
				_ = out.Close()
				return 0, "", nil, fmt.Errorf("%w: artifact exceeds %d MiB limit", domain.ErrValidation, maxBytes>>20)
			}
			chunk := buf[:n]
			if len(head) < 512 {
				need := min(512-len(head), len(chunk))
				head = append(head, chunk[:need]...)
			}
			if _, werr := out.Write(chunk); werr != nil {
				_ = out.Close()
				return 0, "", nil, fmt.Errorf("agents: write artifact copy: %w", werr)
			}
			_, _ = h.Write(chunk)
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			_ = out.Close()
			return 0, "", nil, fmt.Errorf("agents: read artifact source: %w", rerr)
		}
	}
	if err := out.Close(); err != nil {
		return 0, "", nil, fmt.Errorf("agents: close artifact copy: %w", err)
	}
	return total, hex.EncodeToString(h.Sum(nil)), head, nil
}

func sanitizeArtifactFilename(raw string) string {
	raw = filepath.Base(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte('_')
		default:
			b.WriteByte('_')
		}
	}
	s := strings.Trim(b.String(), "._")
	if s == "" {
		return "artifact.bin"
	}
	if len(s) > 120 {
		ext := filepath.Ext(s)
		if len(ext) < 16 {
			s = s[:120-len(ext)] + ext
		} else {
			s = s[:120]
		}
	}
	return s
}

func sanitizeArtifactTitle(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if unicode.IsControl(r) {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	s := strings.Join(strings.Fields(b.String()), " ")
	runes := []rune(s)
	if len(runes) > 120 {
		s = string(runes[:120])
	}
	return s
}

func detectArtifactMIME(filename string, head []byte) string {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".md", ".markdown":
		return "text/markdown"
	case ".csv":
		return "text/csv"
	case ".svg":
		return "image/svg+xml"
	case ".pdf":
		return "application/pdf"
	case ".html", ".htm":
		return "text/html"
	case ".wav":
		return "audio/wav"
	case ".mp3":
		return "audio/mpeg"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	}
	if byExt := mime.TypeByExtension(ext); byExt != "" {
		if idx := strings.IndexByte(byExt, ';'); idx > 0 {
			byExt = strings.TrimSpace(byExt[:idx])
		}
		return byExt
	}
	if len(head) > 0 {
		detected := http.DetectContentType(head)
		if idx := strings.IndexByte(detected, ';'); idx > 0 {
			detected = strings.TrimSpace(detected[:idx])
		}
		return detected
	}
	return "application/octet-stream"
}

func inferArtifactKind(filename, mimeType string) domain.ArtifactKind {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".pptx", ".ppt", ".key", ".odp":
		return domain.ArtifactKindPresentation
	case ".md", ".markdown", ".pdf", ".docx", ".doc", ".txt", ".html", ".htm":
		return domain.ArtifactKindDocument
	case ".svg", ".mmd", ".drawio", ".excalidraw":
		return domain.ArtifactKindDiagram
	case ".csv", ".tsv", ".xlsx", ".xls", ".ods":
		return domain.ArtifactKindSpreadsheet
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return domain.ArtifactKindImage
	case ".wav", ".mp3", ".ogg", ".flac", ".m4a":
		return domain.ArtifactKindAudio
	case ".mp4", ".webm", ".mov":
		return domain.ArtifactKindVideo
	}
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return domain.ArtifactKindImage
	case strings.HasPrefix(mimeType, "audio/"):
		return domain.ArtifactKindAudio
	case strings.HasPrefix(mimeType, "video/"):
		return domain.ArtifactKindVideo
	default:
		return domain.ArtifactKindFile
	}
}
