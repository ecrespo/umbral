package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ecrespo/umbral/internal/harness/domain"
	"github.com/ecrespo/umbral/internal/harness/ports"
)

// FileOffloadStore persists large tool outputs locally under <root>/<threadID>/<callID>.txt
// with mode 0600 (REQ-HRN-004, Art. 4/5).
type FileOffloadStore struct {
	root string
}

// NewFileOffloadStore creates a local artifact store rooted at dir.
func NewFileOffloadStore(dir string) *FileOffloadStore {
	return &FileOffloadStore{root: dir}
}

// Save writes content to disk and returns the durable artifact path reference.
func (s *FileOffloadStore) Save(_ context.Context, threadID, callID, content string) (string, error) {
	safeThread := sanitizePathToken(threadID)
	safeCall := sanitizePathToken(callID)
	dir := filepath.Join(s.root, safeThread)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("harness offload: mkdir %s: %w", dir, err)
	}
	full := filepath.Join(dir, safeCall+".txt")
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		return "", fmt.Errorf("harness offload: write %s: %w", full, err)
	}
	return full, nil
}

func sanitizePathToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "unknown"
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// OffloadMiddleware intercepts oversized tool results, writes the full payload to a durable
// local artifact via OffloadStore, records ev.OffloadRef, and replaces ev.ResultText with a
// compact head/tail preview + pointer so context stays lean (REQ-HRN-004).
type OffloadMiddleware struct {
	ports.BaseMiddleware
	store          ports.OffloadStore
	thresholdBytes int
	previewBytes   int
}

// NewOffloadMiddleware constructs an OffloadMiddleware. Threshold <= 0 disables offloading.
func NewOffloadMiddleware(store ports.OffloadStore, thresholdBytes int) *OffloadMiddleware {
	return &OffloadMiddleware{
		store:          store,
		thresholdBytes: thresholdBytes,
		previewBytes:   512,
	}
}

// Name implements ports.Middleware.
func (*OffloadMiddleware) Name() string { return "offload" }

// AfterTool offloads ev.ResultText when it exceeds thresholdBytes.
func (m *OffloadMiddleware) AfterTool(ctx context.Context, ev *domain.ToolEvent) error {
	if m.store == nil || m.thresholdBytes <= 0 || ev == nil || ev.Turn == nil {
		return nil
	}
	if len(ev.ResultText) <= m.thresholdBytes {
		return nil
	}
	ref, err := m.store.Save(ctx, ev.Turn.ThreadID, ev.CallID, ev.ResultText)
	if err != nil {
		return nil //nolint:nilerr // offload failure must never lose tool output or abort the turn
	}
	total := len(ev.ResultText)
	head := ev.ResultText
	tail := ""
	if total > 2*m.previewBytes {
		head = ev.ResultText[:m.previewBytes]
		tail = ev.ResultText[total-m.previewBytes:]
	}
	ev.OffloadRef = ref
	ev.ResultText = fmt.Sprintf(
		"[offloaded %d bytes to %s — inspect with read_file]\n--- head ---\n%s\n--- tail ---\n%s",
		total, ref, strings.TrimSpace(head), strings.TrimSpace(tail),
	)
	return nil
}
