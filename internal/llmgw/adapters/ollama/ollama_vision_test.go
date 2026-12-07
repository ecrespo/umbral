package ollama

import (
	"encoding/base64"
	"testing"

	"github.com/ecrespo/umbral/internal/llmgw/domain"
)

func TestOllamaEncodesMultimodalImagesBase64_REQ_LLM_011(t *testing.T) {
	t.Parallel()

	p := &Provider{cfg: Config{ID: "ollama"}}
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3, 4}
	req, err := p.request(domain.Request{
		Model:  "llava:latest",
		Vision: true,
		Messages: []domain.Message{
			{
				Role: domain.RoleUser,
				Text: "Describe this UI",
				Images: []domain.ImagePart{
					{Filename: "ui.png", MediaType: "image/png", Data: pngBytes},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("Provider.request: %v", err)
	}
	if len(req.Messages) != 1 || len(req.Messages[0].Images) != 1 {
		t.Fatalf("ollama messages = %+v, want 1 message with 1 base64 image", req.Messages)
	}
	wantB64 := base64.StdEncoding.EncodeToString(pngBytes)
	if req.Messages[0].Images[0] != wantB64 {
		t.Fatalf("ollama image = %q, want %q", req.Messages[0].Images[0], wantB64)
	}
}
