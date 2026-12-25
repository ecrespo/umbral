package fantasyconv_test

import (
	"context"
	"testing"

	"charm.land/fantasy"
	fgoogle "charm.land/fantasy/providers/google"

	"github.com/ecrespo/umbral/internal/llmgw/adapters/fantasyconv"
	"github.com/ecrespo/umbral/internal/llmgw/domain"
)

type fakeLanguageModel struct {
	gotCall fantasy.Call
	parts   []fantasy.StreamPart
}

func (f *fakeLanguageModel) Generate(context.Context, fantasy.Call) (*fantasy.Response, error) {
	return nil, nil
}

func (f *fakeLanguageModel) Stream(_ context.Context, call fantasy.Call) (fantasy.StreamResponse, error) {
	f.gotCall = call
	return func(yield func(fantasy.StreamPart) bool) {
		for _, p := range f.parts {
			if !yield(p) {
				return
			}
		}
	}, nil
}

func (f *fakeLanguageModel) GenerateObject(context.Context, fantasy.ObjectCall) (*fantasy.ObjectResponse, error) {
	return nil, nil
}

func (f *fakeLanguageModel) StreamObject(context.Context, fantasy.ObjectCall) (fantasy.ObjectStreamResponse, error) {
	return nil, nil
}

func (f *fakeLanguageModel) Provider() string { return "google" }
func (f *fakeLanguageModel) Model() string    { return "gemini-4-hydrogen" }

func TestStreamEmitsProgressOnToolInputAndReasoningStart_REQ_LLM_003(t *testing.T) {
	t.Parallel()

	lm := &fakeLanguageModel{
		parts: []fantasy.StreamPart{
			{Type: fantasy.StreamPartTypeReasoningStart, ID: "r1"},
			{Type: fantasy.StreamPartTypeToolInputStart, ID: "tc1", ToolCallName: "write_file"},
			{Type: fantasy.StreamPartTypeToolInputDelta, ID: "tc1", Delta: `{"path":"a.html"}`},
			{Type: fantasy.StreamPartTypeToolCall, ID: "tc1", ToolCallName: "write_file", ToolCallInput: `{"path":"a.html"}`},
			{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonToolCalls},
		},
	}
	inc := true
	opts := fantasy.ProviderOptions{
		fgoogle.Name: &fgoogle.ProviderOptions{
			ThinkingConfig: &fgoogle.ThinkingConfig{IncludeThoughts: &inc},
		},
	}
	seq, err := fantasyconv.StreamWithOptions(t.Context(), "gemini", lm, domain.Request{
		Model:    "gemini-4-hydrogen",
		Messages: []domain.Message{{Role: domain.RoleUser, Text: "build deck"}},
	}, opts)
	if err != nil {
		t.Fatalf("StreamWithOptions: %v", err)
	}
	var kinds []domain.EventKind
	for ev, err := range seq {
		if err != nil {
			t.Fatalf("stream err: %v", err)
		}
		kinds = append(kinds, ev.Kind)
	}
	if len(kinds) == 0 || kinds[0] != domain.EventStreamProgress {
		t.Fatalf("first event kinds = %v, want leading %q", kinds, domain.EventStreamProgress)
	}
	if lm.gotCall.ProviderOptions[fgoogle.Name] == nil {
		t.Fatalf("ProviderOptions were not forwarded to fantasy.Call")
	}
}
