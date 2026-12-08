package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestUmbUsagePrintsHumanAndJSON_REQ_OBS_006(t *testing.T) {
	t.Parallel()

	payload := map[string]any{
		"period":   "7d",
		"since_ms": 1700000000000,
		"total":    map[string]any{"calls": 3, "ok_calls": 2, "error_calls": 1, "in_tokens": 5000, "out_tokens": 1200, "cost_micro_usd": 12500},
		"by_provider": []map[string]any{
			{"provider": "gemini", "calls": 2, "ok_calls": 2, "error_calls": 0, "in_tokens": 3000, "out_tokens": 800, "cost_micro_usd": 12500},
			{"provider": "ollama", "calls": 1, "ok_calls": 0, "error_calls": 1, "in_tokens": 2000, "out_tokens": 400, "cost_micro_usd": 0},
		},
		"by_model": []map[string]any{
			{"provider": "gemini", "model_id": "gemini/gemini-2.5-flash", "calls": 2, "ok_calls": 2, "error_calls": 0, "in_tokens": 3000, "out_tokens": 800, "cost_micro_usd": 12500},
		},
	}
	socket := serveFakeDaemon(t, map[string]any{"usage.summary": payload})

	var stdout, stderr bytes.Buffer
	if code := run([]string{"usage", "--period", "7d", "--socket", socket, "--no-autostart"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit=%d stderr=%q", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"usage (7d):", "gemini", "ollama", "gemini/gemini-2.5-flash", "$0.0125"} {
		if !strings.Contains(out, want) {
			t.Errorf("umb usage output missing %q:\n%s", want, out)
		}
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"usage", "--json", "--socket", socket, "--no-autostart"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("json exit=%d stderr=%q", code, stderr.String())
	}
	var got usageSummaryResult
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode json: %v (%q)", err, stdout.String())
	}
	if got.Period != "7d" || got.Total.Calls != 3 || len(got.ByProvider) != 2 {
		t.Fatalf("unexpected json result: %+v", got)
	}
}
