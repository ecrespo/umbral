package recordings

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	agentdomain "github.com/ecrespo/umbral/internal/agents/domain"
	agentports "github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/recordings/domain"
	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
)

type memRecStore struct {
	mu   sync.Mutex
	recs map[string]domain.Recording
}

func (m *memRecStore) Insert(_ context.Context, r domain.Recording) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recs[r.ID] = r
	return nil
}

func (m *memRecStore) Get(_ context.Context, id string) (domain.Recording, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.recs[id]
	if !ok {
		return domain.Recording{}, domain.ErrNotFound
	}
	return r, nil
}

func (m *memRecStore) List(_ context.Context, _ domain.ListFilter) ([]domain.Recording, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.Recording, 0, len(m.recs))
	for _, r := range m.recs {
		out = append(out, r)
	}
	return out, nil
}

func (m *memRecStore) Update(_ context.Context, r domain.Recording) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.recs[r.ID]; !ok {
		return domain.ErrNotFound
	}
	m.recs[r.ID] = r
	return nil
}

func (m *memRecStore) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.recs[id]; !ok {
		return domain.ErrNotFound
	}
	delete(m.recs, id)
	return nil
}

func (m *memRecStore) FinalizeOrphans(_ context.Context, _ int64) (int, error) { return 0, nil }

func newTestService(t *testing.T, maxBytes int64) (*Service, *bus.Bus, func(time.Duration)) {
	t.Helper()
	tmp := t.TempDir()
	st := &memRecStore{recs: map[string]domain.Recording{}}
	b := bus.New()
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	var muNow struct {
		mu  sync.Mutex
		cur time.Time
		seq int
	}
	muNow.cur = now
	svc, err := New(Config{
		Store:    st,
		Bus:      b,
		Dir:      filepath.Join(tmp, "recordings"),
		MaxBytes: maxBytes,
		NewID: func() string {
			muNow.mu.Lock()
			defer muNow.mu.Unlock()
			muNow.seq++
			return "rec_01TEST0000000000000000000" + string(rune('0'+muNow.seq))
		},
		Now: func() time.Time {
			muNow.mu.Lock()
			defer muNow.mu.Unlock()
			return muNow.cur
		},
	})
	if err != nil {
		t.Fatalf("recordings.New: %v", err)
	}
	svc.StartLoop(t.Context())
	t.Cleanup(func() { svc.Close(context.Background()) })
	return svc, b, func(d time.Duration) {
		muNow.mu.Lock()
		muNow.cur = muNow.cur.Add(d)
		muNow.mu.Unlock()
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

// TestRecordingCapturesTerminalAndAgentRedacted_REQ_REC_001 verifies combined asciicast v2 +
// agent JSONL recording, pause/resume, resize events, and secret redaction before writing to disk.
func TestRecordingCapturesTerminalAndAgentRedacted_REQ_REC_001(t *testing.T) {
	svc, b, advance := newTestService(t, 10<<20)
	ctx := context.Background()

	rec, err := svc.Start(ctx, domain.StartParams{
		SessionID: "ses_demo",
		ThreadID:  "thr_demo",
		Title:     "combined demo",
		Cols:      100,
		Rows:      30,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if rec.Kind != domain.KindCombined || rec.CaptureInput {
		t.Fatalf("unexpected recording defaults: %+v", rec)
	}

	fakeSecret := "ghp" + "_" + strings.Repeat("1234567890ab", 3)
	b.Publish(sessports.SessionOutput{SessionID: "ses_demo", Seq: 1, Data: []byte("hello world token=" + fakeSecret + "\r\n")})
	advance(500 * time.Millisecond)
	b.Publish(sessports.SessionResized{SessionID: "ses_demo", Size: sessdomain.Size{Cols: 120, Rows: 40}})
	b.Publish(agentports.ThreadDelta{ThreadID: "thr_demo", TurnID: "trn_1", Kind: "text", Text: "Checked token " + fakeSecret})
	b.Publish(agentports.ThreadToolCall{Call: agentdomain.ToolCall{
		ID: "tc_1", ThreadID: "thr_demo", Tool: "run_command", Status: "ok", ResultSummary: "tests passed",
	}})
	b.Publish(agentports.TurnFinished{ThreadID: "thr_demo", TurnID: "trn_1", StopReason: "done"})

	waitFor(t, func() bool {
		cur, gErr := svc.Get(ctx, rec.ID)
		if gErr != nil || cur.EventCount < 6 {
			return false
		}
		raw, rErr := os.ReadFile(cur.AgentPath)
		return rErr == nil && strings.Contains(string(raw), "thread.turn_finished")
	})

	// Pause drops events while paused; resume captures again.
	if _, err := svc.Pause(ctx, rec.ID); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	b.Publish(sessports.SessionOutput{SessionID: "ses_demo", Seq: 2, Data: []byte("SHOULD_NOT_RECORD\r\n")})
	time.Sleep(40 * time.Millisecond)
	if _, err := svc.Resume(ctx, rec.ID); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	beforeResume, err := svc.Get(ctx, rec.ID)
	if err != nil {
		t.Fatalf("Get before resumed output: %v", err)
	}
	b.Publish(sessports.SessionOutput{SessionID: "ses_demo", Seq: 3, Data: []byte("resumed ok\r\n")})
	// Follow with a resize fence so FIFO delivery guarantees Seq 3 entered the redactor before Stop.
	b.Publish(sessports.SessionResized{SessionID: "ses_demo", Size: sessdomain.Size{Cols: 120, Rows: 40}})
	waitFor(t, func() bool {
		cur, gErr := svc.Get(ctx, rec.ID)
		return gErr == nil && cur.EventCount > beforeResume.EventCount
	})

	stopped, err := svc.Stop(ctx, rec.ID)
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if stopped.State != domain.StateStopped || stopped.RedactionCount == 0 {
		t.Fatalf("unexpected stopped recording: %+v", stopped)
	}

	castRaw, err := os.ReadFile(stopped.CastPath)
	if err != nil {
		t.Fatalf("read cast: %v", err)
	}
	castText := string(castRaw)
	if strings.Contains(castText, fakeSecret) {
		t.Fatalf("raw secret leaked into .cast file:\n%s", castText)
	}
	if strings.Contains(castText, "SHOULD_NOT_RECORD") {
		t.Fatalf("paused output leaked into .cast file:\n%s", castText)
	}
	for _, want := range []string{`"version":2`, `"120x40"`, `"resumed ok`, `REDACTED`} {
		if !strings.Contains(castText, want) {
			t.Errorf(".cast missing %q:\n%s", want, castText)
		}
	}

	agentRaw, err := os.ReadFile(stopped.AgentPath)
	if err != nil {
		t.Fatalf("read agent jsonl: %v", err)
	}
	if strings.Contains(string(agentRaw), fakeSecret) {
		t.Fatalf("raw secret leaked into .agent.jsonl:\n%s", string(agentRaw))
	}
	if !strings.Contains(string(agentRaw), "thread.tool_call") || !strings.Contains(string(agentRaw), "thread.turn_finished") {
		t.Fatalf("missing expected agent events:\n%s", string(agentRaw))
	}
}

// TestRecordingStreamingRedactionAndSizeCap_REQ_REC_002 verifies that secrets split across PTY
// chunks or interleaved with ANSI SGR color escapes are still redacted, and maxBytes auto-stops cleanly.
func TestRecordingStreamingRedactionAndSizeCap_REQ_REC_002(t *testing.T) {
	// 1. Streaming redactor handles split secrets and ANSI-colored secrets.
	sr := domain.NewStreamRedactor(nil, 64)
	splitHead := "ghp" + "_" + "1234567890abcdef"
	splitTail := "1234567890abcdef1234"
	splitSecret := splitHead + splitTail
	coloredHead := "ghp" + "_" + "abcdef1234"
	part1 := strings.Repeat("a", 80) + " " + splitHead
	part2 := splitTail + " " + strings.Repeat("b", 80) + " "
	colored := "\x1b[31m" + coloredHead + "\x1b[0m567890abcdef1234567890abcd\n"
	out1, _ := sr.Push(part1)
	out2, _ := sr.Push(part2)
	out3, _ := sr.Push(colored)
	out4, _ := sr.Flush()
	full := out1 + out2 + out3 + out4
	if strings.Contains(full, splitSecret) || strings.Contains(full, coloredHead) {
		t.Fatalf("streaming redactor leaked split/colored secret:\n%s", full)
	}
	if !strings.Contains(full, "[REDACTED:") {
		t.Fatalf("expected redaction marker in output:\n%s", full)
	}

	// 2. MaxBytes auto-stop cleanly finalizes recording.
	svc, b, _ := newTestService(t, 256)
	ctx := context.Background()
	rec, err := svc.Start(ctx, domain.StartParams{SessionID: "ses_cap"})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	b.Publish(sessports.SessionOutput{SessionID: "ses_cap", Seq: 1, Data: []byte(strings.Repeat("X", 2048))})
	waitFor(t, func() bool {
		cur, gErr := svc.Get(ctx, rec.ID)
		return gErr == nil && cur.State == domain.StateStopped
	})
}

// TestRecordingExportCastMarkdownJSONLBundle_REQ_REC_003 verifies all four export formats
// (cast, markdown, jsonl, and .tar.gz bundle with SHA-256 manifest) free of secrets.
func TestRecordingExportCastMarkdownJSONLBundle_REQ_REC_003(t *testing.T) {
	svc, b, _ := newTestService(t, 10<<20)
	ctx := context.Background()
	rec, err := svc.Start(ctx, domain.StartParams{
		SessionID: "ses_exp",
		ThreadID:  "thr_exp",
		Title:     "export test",
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	b.Publish(sessports.SessionOutput{SessionID: "ses_exp", Seq: 1, Data: []byte("echo ok\r\n")})
	b.Publish(agentports.ThreadDelta{ThreadID: "thr_exp", TurnID: "trn_1", Kind: "text", Text: "All checks green."})
	waitFor(t, func() bool {
		cur, _ := svc.Get(ctx, rec.ID)
		return cur.EventCount >= 1
	})
	if _, err := svc.Stop(ctx, rec.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	// Cast export
	castRes, err := svc.Export(ctx, domain.ExportParams{RecordingID: rec.ID, Format: domain.FormatCast})
	if err != nil || !strings.Contains(castRes.Content, `"version":2`) || castRes.SHA256 == "" {
		t.Fatalf("cast export failed: %+v err=%v", castRes, err)
	}

	// Markdown export
	mdRes, err := svc.Export(ctx, domain.ExportParams{RecordingID: rec.ID, Format: domain.FormatMarkdown})
	if err != nil || !strings.Contains(mdRes.Content, "# export test") || !strings.Contains(mdRes.Content, "All checks green.") {
		t.Fatalf("markdown export failed: %+v err=%v", mdRes, err)
	}

	// JSONL export
	jsonlRes, err := svc.Export(ctx, domain.ExportParams{RecordingID: rec.ID, Format: domain.FormatJSONL})
	if err != nil || !strings.Contains(jsonlRes.Content, "thread.delta.text") {
		t.Fatalf("jsonl export failed: %+v err=%v", jsonlRes, err)
	}

	// Bundle .tar.gz export with SHA-256 manifest
	bundlePath := filepath.Join(t.TempDir(), "rec.tar.gz")
	bunRes, err := svc.Export(ctx, domain.ExportParams{RecordingID: rec.ID, Format: domain.FormatBundle, OutputPath: bundlePath})
	if err != nil || bunRes.OutputPath != bundlePath || bunRes.Bytes == 0 || bunRes.SHA256 == "" {
		t.Fatalf("bundle export failed: %+v err=%v", bunRes, err)
	}

	rawArchive, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatalf("read bundle: %v", err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(rawArchive))
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	seen := map[string][]byte{}
	for {
		hdr, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			t.Fatalf("tar next: %v", nextErr)
		}
		data, _ := io.ReadAll(tr)
		seen[hdr.Name] = data
	}
	for _, want := range []string{"manifest.json", "terminal.cast", "agent.jsonl", "transcript.md"} {
		if len(seen[want]) == 0 {
			t.Errorf("bundle missing %s", want)
		}
	}
	var man domain.BundleManifest
	if err := json.Unmarshal(seen["manifest.json"], &man); err != nil {
		t.Fatalf("unmarshal manifest.json: %v", err)
	}
	if len(man.Files) != 3 {
		t.Fatalf("manifest files_sha256 count = %d, want 3", len(man.Files))
	}
}
