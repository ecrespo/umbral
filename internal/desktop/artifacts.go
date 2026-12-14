package desktop

import (
	"context"
	"fmt"
)

// ThreadArtifactView represents one persistent downloadable deliverable returned by
// `thread.artifacts.list` or `thread.get` (API v1.84 §5.66, DD-043, REQ-DSK-024).
type ThreadArtifactView struct {
	ID          string `json:"id"`
	ThreadID    string `json:"thread_id"`
	MessageID   string `json:"message_id,omitempty"`
	Title       string `json:"title"`
	Kind        string `json:"kind"`
	MimeType    string `json:"mime_type"`
	Filename    string `json:"filename"`
	StoragePath string `json:"storage_path"`
	SourcePath  string `json:"source_path,omitempty"`
	Bytes       int64  `json:"bytes"`
	SHA256      string `json:"sha256"`
	CreatedAt   int64  `json:"created_at"`
}

// ThreadArtifactsList lists all downloadable deliverables published on threadID (REQ-AGT-020, REQ-DSK-024).
func (b *Bridge) ThreadArtifactsList(threadID string) ([]ThreadArtifactView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		ThreadID  string               `json:"thread_id"`
		Artifacts []ThreadArtifactView `json:"artifacts"`
	}
	if err := b.stream.Call(ctx, "thread.artifacts.list", map[string]any{paramThreadID: threadID}, &out); err != nil {
		return nil, fmt.Errorf("desktop: thread.artifacts.list: %w", err)
	}
	return out.Artifacts, nil
}
