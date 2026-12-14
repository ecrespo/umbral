package builtin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

type fakeArtifactPublisher struct {
	req ports.PublishArtifactRequest
	out ports.PublishedArtifact
	err error
}

func (f *fakeArtifactPublisher) PublishArtifact(_ context.Context, req ports.PublishArtifactRequest) (ports.PublishedArtifact, error) {
	f.req = req
	return f.out, f.err
}

func TestPublishArtifactBuiltInTool_REQ_AGT_020(t *testing.T) {
	pub := &fakeArtifactPublisher{
		out: ports.PublishedArtifact{
			ID:       "art_01TEST",
			ThreadID: "thr_1",
			Title:    "Architecture Deck",
			Kind:     "presentation",
			MimeType: "text/html",
			Filename: "deck.html",
			Bytes:    2048,
			SHA256:   "abc123",
		},
	}
	tool := publishArtifactTool{pub: pub}
	if spec := tool.Spec(); spec.Name != "publish_artifact" {
		t.Fatalf("spec.Name = %q", spec.Name)
	}
	in := json.RawMessage(`{"path":"slides/deck.html","title":"Architecture Deck","kind":"presentation"}`)
	env := domain.Env{ThreadID: "thr_1", Cwd: "/repo"}

	act, err := tool.Action(env, in)
	if err != nil || act.Tool != "publish_artifact" || act.Target != "slides/deck.html" {
		t.Fatalf("Action = (%+v, %v)", act, err)
	}
	if sum := tool.Summary(in); !strings.Contains(sum, "Architecture Deck") {
		t.Fatalf("Summary = %q", sum)
	}
	res, err := tool.Run(t.Context(), env, in)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if pub.req.ThreadID != "thr_1" || pub.req.Path != "slides/deck.html" || pub.req.Kind != "presentation" {
		t.Fatalf("publisher received %+v", pub.req)
	}
	if !strings.Contains(res.Text, `"art_01TEST"`) || !strings.Contains(res.Summary, "Architecture Deck") {
		t.Fatalf("result = %+v", res)
	}
}
