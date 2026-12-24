package agents

import (
	"errors"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
)

func TestMultimodalMediaForwardingAndUnsupportedModelDisclosure_REQ_LLM_012(t *testing.T) {
	wav := make([]byte, 44)
	copy(wav[0:4], "RIFF")
	copy(wav[8:12], "WAVE")
	copy(wav[12:16], "fmt ")

	mp4 := make([]byte, 24)
	mp4[3] = 20
	copy(mp4[4:8], "ftyp")
	copy(mp4[8:12], "isom")

	// 1. Unsupported model (anthropic for audio) fails fast before invoking the model stream.
	rAnthropic := newRig(t, answer("should never run"))
	thAnthropic := rAnthropic.thread(t, domain.CreateParams{Model: "anthropic/claude-sonnet-4"})
	_, err := rAnthropic.rt.Send(t.Context(), ports.SendParams{
		ThreadID: thAnthropic.ID,
		Text:     "Transcribe this voice note",
		Attachments: []ports.AttachmentRef{
			{Kind: "audio", Ref: "voice.wav", Data: wav, MimeType: "audio/wav"},
		},
	})
	if !errors.Is(err, domain.ErrValidation) || !strings.Contains(err.Error(), "does not support audio") {
		t.Fatalf("anthropic audio send err = %v, want ErrValidation disclosing unsupported audio", err)
	}
	if len(rAnthropic.models.calls) != 0 {
		t.Fatalf("model was called %d times on unsupported audio, want 0", len(rAnthropic.models.calls))
	}

	// 2. Supported multimodal model (gemini) receives both audio and video MediaParts.
	rGemini := newRig(t, answer("Heard your note and saw the video."))
	thGemini := rGemini.thread(t, domain.CreateParams{Model: "google/gemini-2.5-pro"})
	if _, err := rGemini.rt.Send(t.Context(), ports.SendParams{
		ThreadID: thGemini.ID,
		Text:     "Review both attachments",
		Attachments: []ports.AttachmentRef{
			{Kind: "audio", Ref: "voice.wav", Data: wav, MimeType: "audio/wav"},
			{Kind: "video", Ref: "demo.mp4", Data: mp4, MimeType: "video/mp4"},
		},
	}); err != nil {
		t.Fatalf("Send(gemini audio+video): %v", err)
	}
	end := rGemini.finished(t)
	if end.StopReason != domain.StopEndTurn {
		t.Fatalf("stop = %s, want end_turn", end.StopReason)
	}
	calls := rGemini.models.calls
	if len(calls) != 1 {
		t.Fatalf("gemini calls = %d, want 1", len(calls))
	}
	msgs := calls[0].Request.Messages
	if len(msgs) == 0 || len(msgs[len(msgs)-1].Media) != 2 {
		t.Fatalf("last user message Media = %+v, want 2 parts (audio + video)", msgs)
	}
	gotMedia := msgs[len(msgs)-1].Media
	if gotMedia[0].Kind != "audio" || gotMedia[0].MediaType != "audio/wav" {
		t.Fatalf("gotMedia[0] = %+v", gotMedia[0])
	}
	if gotMedia[1].Kind != "video" || gotMedia[1].MediaType != "video/mp4" {
		t.Fatalf("gotMedia[1] = %+v", gotMedia[1])
	}
}
