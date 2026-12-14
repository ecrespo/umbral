package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

// publishArtifactTool is the confined `publish_artifact` built-in tool (DD-043, REQ-AGT-020).
// It copies a deliverable file created inside the thread's allowed workspace/worktree roots
// into `$XDG_DATA_HOME/umbral/artifacts/<thread_id>/`, records its metadata and SHA-256 digest
// in `thread_artifacts`, and emits `thread.artifact_created` so clients render downloadable cards.
type publishArtifactTool struct {
	pub ports.ArtifactPublisher
}

type publishArtifactInput struct {
	Path        string `json:"path"`
	Title       string `json:"title,omitempty"`
	Kind        string `json:"kind,omitempty"`
	Description string `json:"description,omitempty"`
}

const artifactFieldKind = "kind"

func (publishArtifactTool) Spec() domain.Spec {
	return domain.Spec{
		Name:        "publish_artifact",
		Description: "Publish a generated deliverable file (presentation HTML/PPTX/PDF, report, diagram SVG/PNG, spreadsheet CSV/XLSX, audio, or video) from the workspace so it appears as an interactive Open/Download card in the user's chat.",
		Risk:        secdomain.RiskReadOnly,
		InputSchema: object([]string{"path"}, map[string]any{
			"path": map[string]any{
				kType:        tString,
				kDescription: "Path to the regular file to publish (relative to thread cwd or within an attached workspace root).",
			},
			"title": map[string]any{
				kType:        tString,
				kDescription: "Optional human-readable title displayed on the artifact card.",
			},
			artifactFieldKind: map[string]any{
				kType:        tString,
				kEnum:        []string{"presentation", "document", "diagram", "spreadsheet", "image", "audio", "video", "file"},
				kDescription: "Optional deliverable category; inferred from extension/MIME when omitted.",
			},
			"description": map[string]any{
				kType:        tString,
				kDescription: "Optional short note describing the deliverable.",
			},
		}),
	}
}

func (publishArtifactTool) Action(env domain.Env, input json.RawMessage) (secdomain.Action, error) {
	var p publishArtifactInput
	if err := decode(input, &p); err != nil {
		return secdomain.Action{}, err
	}
	if strings.TrimSpace(p.Path) == "" {
		return secdomain.Action{}, fmt.Errorf("%w: path is required", domain.ErrInvalidInput)
	}
	return secdomain.Action{
		ThreadID:  env.ThreadID,
		Tool:      "publish_artifact",
		Risk:      secdomain.RiskReadOnly,
		Target:    strings.TrimSpace(p.Path),
		Cwd:       env.Cwd,
		WriteRoot: env.WriteRoot,
	}, nil
}

func (publishArtifactTool) Summary(input json.RawMessage) string {
	var p publishArtifactInput
	_ = json.Unmarshal(input, &p)
	if p.Title != "" {
		return fmt.Sprintf("publish_artifact %s (%s)", strings.TrimSpace(p.Title), strings.TrimSpace(p.Path))
	}
	return "publish_artifact " + strings.TrimSpace(p.Path)
}

func (t publishArtifactTool) Run(ctx context.Context, env domain.Env, input json.RawMessage) (domain.Result, error) {
	if t.pub == nil {
		return domain.Result{}, errors.New("publish_artifact: artifact publisher is not configured")
	}
	var p publishArtifactInput
	if err := decode(input, &p); err != nil {
		return domain.Result{}, err
	}
	if strings.TrimSpace(p.Path) == "" {
		return domain.Result{}, fmt.Errorf("%w: path is required", domain.ErrInvalidInput)
	}
	art, err := t.pub.PublishArtifact(ctx, ports.PublishArtifactRequest{
		ThreadID: env.ThreadID,
		Path:     strings.TrimSpace(p.Path),
		Title:    strings.TrimSpace(p.Title),
		Kind:     strings.TrimSpace(p.Kind),
	})
	if err != nil {
		return domain.Result{}, err
	}
	payload, _ := json.Marshal(map[string]any{
		"id":        art.ID,
		"title":     art.Title,
		"kind":      art.Kind,
		"filename":  art.Filename,
		"mime_type": art.MimeType,
		"bytes":     art.Bytes,
		"sha256":    art.SHA256,
	})
	return domain.Result{
		Text:    string(payload),
		Summary: fmt.Sprintf("published %s (%s, %d B)", art.Title, art.Kind, art.Bytes),
	}, nil
}
