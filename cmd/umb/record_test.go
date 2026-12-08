package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestUmbRecordCLI_REQ_REC_003(t *testing.T) {
	rec := map[string]any{
		"id":              "rec_01TEST00000000000000000001",
		"kind":            "combined",
		"session_id":      "ses_1",
		"thread_id":       "thr_1",
		"title":           "cli demo",
		"state":           "recording",
		"cols":            100,
		"rows":            30,
		"capture_input":   false,
		"started_at":      1700000000000,
		"duration_ms":     2500,
		"bytes_written":   512,
		"event_count":     5,
		"redaction_count": 1,
	}
	stopped := map[string]any{
		"id":              "rec_01TEST00000000000000000001",
		"kind":            "combined",
		"state":           "stopped",
		"duration_ms":     3000,
		"bytes_written":   640,
		"redaction_count": 1,
	}
	socket := serveFakeDaemon(t, map[string]any{
		"recording.start":  map[string]any{"recording": rec},
		"recording.list":   map[string]any{"items": []any{rec}},
		"recording.show":   map[string]any{"recording": rec},
		"recording.get":    map[string]any{"recording": rec},
		"recording.stop":   map[string]any{"recording": stopped},
		"recording.export": map[string]any{"recording_id": "rec_01TEST00000000000000000001", "format": "markdown", "content": "# cli demo\n", "bytes": 11, "sha256": "deadbeef"},
		"recording.delete": map[string]any{"deleted": true},
	})

	runCLI := func(args ...string) string {
		t.Helper()
		var out, errBuf bytes.Buffer
		full := append(args, "--socket", socket, "--no-autostart")
		if code := run(full, &out, &errBuf); code != exitOK {
			t.Fatalf("umb %v exit=%d stderr=%q", args, code, errBuf.String())
		}
		return out.String()
	}

	if got := runCLI("record", "start", "--session", "ses_1", "--thread", "thr_1", "--title", "cli demo"); !strings.Contains(got, "rec_01TEST") {
		t.Fatalf("record start: %q", got)
	}
	if got := runCLI("record", "list"); !strings.Contains(got, "rec_01TEST") || !strings.Contains(got, "cli demo") {
		t.Fatalf("record list: %q", got)
	}
	if got := runCLI("record", "export", "rec_01TEST00000000000000000001", "--format", "markdown"); !strings.Contains(got, "# cli demo") {
		t.Fatalf("record export: %q", got)
	}
	if got := runCLI("record", "stop", "rec_01TEST00000000000000000001"); !strings.Contains(got, "stopped") {
		t.Fatalf("record stop: %q", got)
	}
	if got := runCLI("record", "delete", "rec_01TEST00000000000000000001"); !strings.Contains(got, "deleted") {
		t.Fatalf("record delete: %q", got)
	}
}
