package fantasyconv

import (
	"bytes"
	"testing"

	"charm.land/fantasy"

	"github.com/ecrespo/umbral/internal/llmgw/domain"
)

func TestMultimodalMediaForwardingToFantasyFileParts_REQ_LLM_012(t *testing.T) {
	wav := []byte("RIFF\x24\x00\x00\x00WAVEfmt ")
	mp4 := []byte("\x00\x00\x00\x14ftypisom\x00\x00\x02\x00")
	req := domain.Request{
		Messages: []domain.Message{
			{
				Role: domain.RoleUser,
				Text: "Summarize audio and video",
				Media: []domain.MediaPart{
					{Kind: "audio", Filename: "voice.wav", MediaType: "audio/wav", Data: wav},
					{Kind: "video", Filename: "clip.mp4", MediaType: "video/mp4", Data: mp4},
				},
			},
		},
	}

	call := Call(req)
	if len(call.Prompt) != 1 {
		t.Fatalf("len(call.Prompt) = %d, want 1", len(call.Prompt))
	}
	var gotFiles []fantasy.FilePart
	for _, part := range call.Prompt[0].Content {
		if fp, ok := part.(fantasy.FilePart); ok {
			gotFiles = append(gotFiles, fp)
		}
	}
	if len(gotFiles) != 2 {
		t.Fatalf("got %d FileParts, want 2", len(gotFiles))
	}
	if gotFiles[0].MediaType != "audio/wav" || !bytes.Equal(gotFiles[0].Data, wav) || gotFiles[0].Filename != "voice.wav" {
		t.Fatalf("audio FilePart = %+v", gotFiles[0])
	}
	if gotFiles[1].MediaType != "video/mp4" || !bytes.Equal(gotFiles[1].Data, mp4) || gotFiles[1].Filename != "clip.mp4" {
		t.Fatalf("video FilePart = %+v", gotFiles[1])
	}

	// Capability disclosure checks.
	if ok, _ := domain.ProviderSupportsMedia("google/gemini-2.5-pro", "audio", "audio/wav"); !ok {
		t.Fatal("expected google/gemini to support audio/wav")
	}
	if ok, _ := domain.ProviderSupportsMedia("gemini/gemini-2.5-flash", "video", "video/mp4"); !ok {
		t.Fatal("expected gemini to support video/mp4")
	}
	if ok, _ := domain.ProviderSupportsMedia("openai/gpt-4o-audio-preview", "audio", "audio/wav"); !ok {
		t.Fatal("expected openai to support audio/wav")
	}
	if ok, hint := domain.ProviderSupportsMedia("anthropic/claude-sonnet-4", "audio", "audio/wav"); ok || hint == "" {
		t.Fatalf("expected anthropic audio refusal with hint, got ok=%v hint=%q", ok, hint)
	}
	if ok, hint := domain.ProviderSupportsMedia("openai/gpt-4o", "video", "video/mp4"); ok || hint == "" {
		t.Fatalf("expected openai video refusal with hint, got ok=%v hint=%q", ok, hint)
	}
	if ok, hint := domain.ProviderSupportsMedia("ollama/qwen3:8b", "audio", "audio/wav"); ok || hint == "" {
		t.Fatalf("expected ollama audio refusal with hint, got ok=%v hint=%q", ok, hint)
	}
}
