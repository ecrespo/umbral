package fantasyconv

import (
	"bytes"
	"testing"

	"charm.land/fantasy"

	"github.com/ecrespo/umbral/internal/llmgw/domain"
)

func TestFantasyConvEncodesMultimodalImageParts_REQ_LLM_011(t *testing.T) {
	t.Parallel()

	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
	call := Call(domain.Request{
		Model:  "claude-sonnet-4",
		System: "You are a helpful assistant.",
		Vision: true,
		Messages: []domain.Message{
			{
				Role: domain.RoleUser,
				Text: "What error is shown in this screenshot?",
				Images: []domain.ImagePart{
					{Filename: "err.png", MediaType: "image/png", Data: pngBytes},
				},
			},
		},
	})

	if len(call.Prompt) != 2 {
		t.Fatalf("len(call.Prompt) = %d, want 2 (system + user)", len(call.Prompt))
	}
	userMsg := call.Prompt[1]
	if userMsg.Role != fantasy.MessageRoleUser {
		t.Fatalf("userMsg.Role = %q, want user", userMsg.Role)
	}
	var foundText, foundFile bool
	for _, part := range userMsg.Content {
		switch p := part.(type) {
		case fantasy.TextPart:
			if p.Text == "What error is shown in this screenshot?" {
				foundText = true
			}
		case fantasy.FilePart:
			if p.Filename == "err.png" && p.MediaType == "image/png" && bytes.Equal(p.Data, pngBytes) {
				foundFile = true
			}
		}
	}
	if !foundText || !foundFile {
		t.Fatalf("encoded user parts missing text=%v file=%v; content=%#v", foundText, foundFile, userMsg.Content)
	}
}
