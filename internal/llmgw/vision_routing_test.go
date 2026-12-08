package llmgw

import (
	"context"
	"errors"
	"testing"

	"github.com/ecrespo/umbral/internal/llmgw/domain"
)

// TestMultimodalImageEncodingAndVisionRouting_REQ_LLM_011 verifies that requests carrying
// Message.Images automatically require Vision capability, refuse non-vision models with
// no_vision rather than silently dropping images, respect router.offline, and route to a
// vision-capable candidate (T-MW-06, REQ-LLM-011).
func TestMultimodalImageEncodingAndVisionRouting_REQ_LLM_011(t *testing.T) {
	t.Parallel()

	p := &streamProvider{id: "p", local: false, scripts: map[string]script{"vision-pro": {events: answer}}}
	noVision := model("p", "text-only")
	noVision.Caps.Vision = false
	withVision := model("p", "vision-pro")
	withVision.Caps.Vision = true

	imgReq := domain.Request{
		Messages: []domain.Message{
			{
				Role: domain.RoleUser,
				Text: "Check this screenshot",
				Images: []domain.ImagePart{
					{Filename: "s.png", MediaType: "image/png", Data: []byte{0x89, 'P', 'N', 'G'}},
				},
			},
		},
	}

	// 1. Even if caller did not explicitly set Request.Vision, NeedsOf detects Message.Images.
	n := NeedsOf(imgReq)
	if !n.Vision {
		t.Fatal("NeedsOf did not infer Vision=true from Message.Images")
	}

	// 2. When only non-vision models exist, routing fails clearly rather than silently dropping images.
	rNone := newRig(t, false, map[string][]string{"code": {"p/text-only"}},
		[]*streamProvider{p}, []domain.Model{noVision})
	if _, err := rNone.router.Stream(context.Background(), Call{Class: "code", Request: imgReq}); !errors.Is(err, domain.ErrNoCandidate) {
		t.Fatalf("vision request with only text-only model: err = %v, want ErrNoCandidate", err)
	}
	rtNone, err := rNone.router.Route(context.Background(), RouteQuery{Class: "code", Needs: n})
	if err != nil || reasonOf(rtNone, "p/text-only") != ReasonNoVision {
		t.Fatalf("route reason = %q, err = %v; want %q", reasonOf(rtNone, "p/text-only"), err, ReasonNoVision)
	}

	// 3. When both exist, router skips text-only and picks vision-pro.
	rBoth := newRig(t, false, map[string][]string{"code": {"p/text-only", "p/vision-pro"}},
		[]*streamProvider{p}, []domain.Model{noVision, withVision})
	text, err := collect(t, rBoth.router, Call{Class: "code", Request: imgReq})
	if err != nil || text != "hello" {
		t.Fatalf("collect with vision candidate: text=%q err=%v", text, err)
	}
	if p.called() != 1 || p.requests[0].Model != "vision-pro" {
		t.Fatalf("calls = %d, reqs = %+v; want vision-pro", p.called(), p.requests)
	}
	if len(p.requests[0].Messages) != 1 || len(p.requests[0].Messages[0].Images) != 1 {
		t.Fatalf("image parts were not forwarded to provider: %+v", p.requests[0].Messages)
	}

	// 4. router.offline blocks remote vision models.
	rOffline := newRig(t, true, map[string][]string{"code": {"p/vision-pro"}},
		[]*streamProvider{p}, []domain.Model{withVision})
	if _, err := rOffline.router.Stream(context.Background(), Call{Class: "code", Request: imgReq}); !errors.Is(err, domain.ErrNoCandidate) {
		t.Fatalf("offline vision request to remote model: err = %v, want ErrNoCandidate", err)
	}
}
