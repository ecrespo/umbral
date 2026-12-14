package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUmbThreadArtifactsAndMediaCLI_REQ_CLI_014(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	artSrc := filepath.Join(dir, "art_01DECK-deck.html")
	wantBody := []byte("<html><body><h1>Quarterly Slides</h1></body></html>")
	if err := os.WriteFile(artSrc, wantBody, 0o600); err != nil {
		t.Fatal(err)
	}
	wavFile := filepath.Join(dir, "voice.wav")
	if err := os.WriteFile(wavFile, []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 0o600); err != nil {
		t.Fatal(err)
	}
	mp4File := filepath.Join(dir, "demo.mp4")
	if err := os.WriteFile(mp4File, []byte("\x00\x00\x00\x14ftypisom\x00\x00\x02\x00"), 0o600); err != nil {
		t.Fatal(err)
	}

	var gotSendAtts []any
	d := serveRecordingDaemon(t, map[string]fakeReply{
		"thread.artifacts.list": func(map[string]any) (any, string) {
			return map[string]any{
				"thread_id": "thr_art9",
				"artifacts": []any{
					map[string]any{
						"id":           "art_01DECK",
						"thread_id":    "thr_art9",
						"title":        "Quarterly\x1b[31m Slides",
						"kind":         "presentation",
						"mime_type":    "text/html",
						"filename":     "deck.html",
						"storage_path": artSrc,
						"bytes":        len(wantBody),
						"sha256":       "deadbeef",
						"created_at":   1700000000000,
					},
				},
			}, ""
		},
		"thread.send": func(p map[string]any) (any, string) {
			gotSendAtts, _ = p["attachments"].([]any)
			return map[string]any{"turn_id": "trn_1", "message_id": "msg_1"}, ""
		},
	})

	sock := []string{"--socket", d.socket, "--no-autostart"}
	runCLI := func(args ...string) (int, string, string) {
		t.Helper()
		var out, errBuf bytes.Buffer
		full := append(args, sock...)
		code := run(full, &out, &errBuf)
		return code, out.String(), errBuf.String()
	}

	// 1. `umb thread artifacts list` sanitizes ANSI escape sequences (REQ-SEC-035).
	code, out, errOut := runCLI("thread", "artifacts", "list", "thr_art9")
	if code != exitOK {
		t.Fatalf("artifacts list exited %d: %s", code, errOut)
	}
	if strings.Contains(out, "\x1b[") || !strings.Contains(out, "art_01DECK") || !strings.Contains(out, "presentation") {
		t.Fatalf("artifacts list output = %q", out)
	}

	// 2. `umb thread artifacts list --json` returns valid JSON.
	code, out, errOut = runCLI("thread", "artifacts", "list", "thr_art9", "--json")
	if code != exitOK {
		t.Fatalf("artifacts list --json exited %d: %s", code, errOut)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v (%s)", err, out)
	}

	// 3. `umb thread artifacts export` copies artifact bytes cleanly to --out.
	exported := filepath.Join(dir, "exported", "deck.html")
	code, out, errOut = runCLI("thread", "artifacts", "export", "thr_art9", "art_01DECK", "--out", exported)
	if code != exitOK || !strings.Contains(out, exported) {
		t.Fatalf("artifacts export exited %d (out=%q): %s", code, out, errOut)
	}
	gotBytes, err := os.ReadFile(exported)
	if err != nil || !bytes.Equal(gotBytes, wantBody) {
		t.Fatalf("exported bytes mismatch: err=%v got=%q", err, string(gotBytes))
	}

	// 4. `umb thread send --audio --video` attaches both media kinds.
	code, _, errOut = runCLI("thread", "send", "thr_art9", "--audio", wavFile, "--video", mp4File, "review media")
	if code != exitOK {
		t.Fatalf("thread send --audio --video exited %d: %s", code, errOut)
	}
	if len(gotSendAtts) != 2 {
		t.Fatalf("sent attachments = %+v, want 2", gotSendAtts)
	}
}
